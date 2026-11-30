import {
  test,
  expect,
  type APIRequestContext,
  type Page,
} from "@playwright/test";
const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function draft(request: APIRequestContext) {
  return (await (await request.get("/api/admin/draft", { headers })).json())
    .data;
}
async function login(page: Page, section: string) {
  await page.goto(`/admin/#${section}`);
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(
    page.getByRole("heading", {
      name: section === "releases" ? "草稿与发布" : "系统设置",
      exact: true,
    }),
  ).toBeVisible();
}
async function seed(request: APIRequestContext) {
  let d = await draft(request);
  let r = await request.post("/api/admin/channels", {
    headers,
    data: {
      draft_revision: d.revision,
      name: "publication-channel",
      adapter: "newapi",
      base_url: "https://example.test",
      enabled: true,
      protocols: ["openai_chat"],
      timeouts: {},
      error_rules: [],
      header_set: { "User-Agent": "published-agent" },
      header_remove: [],
      ip_rewrite: {
        enabled: true,
        headers: ["X-Real-IP"],
        addresses: ["192.0.2.200"],
      },
    },
  });
  expect(r.status()).toBe(200);
  d = (await r.json()).data;
  const ch = d.config.channels.at(-1).id;
  r = await request.post("/api/admin/keys/import", {
    headers,
    data: {
      draft_revision: d.revision,
      channel_id: ch,
      format: "lines",
      content: "publication-key-a\npublication-key-b",
    },
  });
  expect(r.status()).toBe(200);
  const key = (await r.json()).data.items[0].key_id;
  d = await draft(request);
  r = await request.post("/api/admin/models", {
    headers,
    data: {
      draft_revision: d.revision,
      public_name: "publish-ui-model",
      channel_id: ch,
      protocols: ["openai_chat"],
      routing_strategy: "weighted",
      routes: [
        {
          target_route_id: "",
          downstream_name: "target-a",
          enabled: true,
          weight: 3,
        },
        {
          target_route_id: "",
          downstream_name: "target-b",
          enabled: true,
          weight: 1,
        },
      ],
      price: {
        billing_type: "token",
        input_usd_per_million: "2",
        output_usd_per_million: "10",
        cache_read_usd_per_million: "0.2",
        cache_write_usd_per_million: "2.5",
        usd_per_request: null,
        free_confirmed: false,
      },
    },
  });
  expect(r.status()).toBe(200);
  return { key, model: (await r.json()).data.config.models.at(-1).id };
}

test("真实差异发布及历史回滚为新版本，停用状态保留", async ({
  page,
  request,
}, info) => {
  const ids = await seed(request);
  await login(page, "releases");
  await expect(page.locator(".diff-table")).toContainText("publish-ui-model");
  await page.screenshot({
    path: info.outputPath("releases-desktop.png"),
    fullPage: true,
    animations: "disabled",
  });
  await page.getByRole("button", { name: "检查并发布", exact: true }).click();
  const publish = page.getByRole("dialog", { name: "发布配置", exact: true });
  await publish
    .getByLabel("发布说明", { exact: true })
    .fill("浏览器发布完整配置");
  await publish.getByRole("button", { name: "确认发布", exact: true }).click();
  await expect(publish).not.toBeVisible();
  await expect(page.getByRole("status")).toContainText("已发布新版本 v2");
  let runtime = (
    await (await request.get("/api/admin/runtime", { headers })).json()
  ).data;
  expect(runtime.active_version_id).toBe(2);
  await expect(
    page.getByText("草稿与当前活动配置一致。", { exact: true }),
  ).toBeVisible();
  const stop = await request.post("/api/admin/keys/state", {
    headers,
    data: {
      enabled: false,
      items: [{ key_id: ids.key, expected_revision: 1 }],
    },
  });
  expect(stop.status()).toBe(200);
  let d = await draft(request);
  const added = await request.post("/api/admin/channels", {
    headers,
    data: {
      draft_revision: d.revision,
      name: "publication-secondary",
      adapter: "newapi",
      base_url: "https://second.example.test",
      enabled: true,
      protocols: ["openai_chat"],
      timeouts: {},
      error_rules: [],
    },
  });
  expect(added.status()).toBe(200);
  d = (await added.json()).data;
  const secondary = d.config.channels.at(-1).id;
  const modelPage = (
    await (
      await request.get("/api/admin/models?query=publish-ui-model", { headers })
    ).json()
  ).data;
  const source = modelPage.items.find((m: any) => m.id === ids.model);
  const mapped = await request.patch(`/api/admin/models/${ids.model}`, {
    headers,
    data: {
      draft_revision: d.revision,
      public_name: source.public_name,
      protocols: source.protocols,
      channel_strategy: "weighted",
      channel_bindings: [
        ...source.channel_bindings,
        {
          association_id: "",
          channel_id: secondary,
          enabled: true,
          weight: 1,
          routing_strategy: "round_robin",
          routes: [
            {
              target_route_id: "",
              downstream_name: "secondary-target",
              enabled: true,
              weight: 1,
            },
          ],
        },
      ],
    },
  });
  expect(mapped.status()).toBe(200);
  d = (await mapped.json()).data;
  let response = await request.patch("/api/admin/prices", {
    headers,
    data: {
      draft_revision: d.revision,
      items: [{ model_id: ids.model, values: { input_usd_per_million: "3" } }],
    },
  });
  expect(response.status()).toBe(200);
  await page.getByRole("button", { name: "刷新", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "检查并发布", exact: true }),
  ).toBeEnabled();
  const associationDiff = page
    .locator(".field-difference")
    .filter({ has: page.locator("summary", { hasText: "渠道关联与目标" }) });
  await associationDiff.locator("summary").click();
  await expect(associationDiff.locator(".after-value")).toContainText(
    "secondary-target",
  );
  const priceDiff = page
    .locator(".field-difference")
    .filter({ has: page.locator("summary", { hasText: "输入价" }) });
  await expect(priceDiff.locator(".before-value")).toContainText("2");
  await expect(priceDiff.locator(".after-value")).toContainText("3");
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.screenshot({
    path: info.outputPath("release-values-desktop.png"),
    fullPage: true,
    animations: "disabled",
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.screenshot({
    path: info.outputPath("release-values-mobile.png"),
    fullPage: true,
    animations: "disabled",
  });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.getByRole("button", { name: "检查并发布", exact: true }).click();
  await publish.getByRole("button", { name: "确认发布", exact: true }).click();
  await expect(page.getByRole("status")).toContainText("已发布新版本 v3");
  const versionTwo = page
    .locator(".release-table tbody tr")
    .filter({ has: page.getByRole("cell", { name: "v2", exact: true }) });
  await versionTwo
    .getByRole("button", { name: "回滚为新版本", exact: true })
    .click();
  const rollback = page.getByRole("dialog", {
    name: "回滚配置 v2",
    exact: true,
  });
  await rollback
    .getByRole("button", { name: "确认回滚并发布", exact: true })
    .click();
  await expect(rollback).not.toBeVisible();
  await expect(page.getByRole("status")).toContainText(
    "已发布新版本 v4，内容来自 v2",
  );
  d = await draft(request);
  expect(
    d.config.prices.find((p: any) => p.model_id === ids.model)
      .input_usd_per_million,
  ).toBe("2");
  const key = (
    await (await request.get("/api/admin/keys", { headers })).json()
  ).data.items.find((k: any) => k.id === ids.key);
  expect(key.enabled).toBe(false);
  expect(key.state_revision).toBe(2);
  const config = (
    await (await request.get("/api/admin/releases/4", { headers })).json()
  ).data.config;
  expect(
    config.channels.find((c: any) => c.name === "publication-channel")
      .ip_rewrite.bindings[ids.key],
  ).toBe("192.0.2.200");
  await page.getByRole("link", { name: "渠道管理", exact: true }).click();
  await page.locator(".channel-group").filter({ hasText: "publication-channel" }).getByRole("button", { name: "配置与 Key 池", exact: true }).click();
  await expect(
    page.locator(".key-card-list > .key-card").filter({ hasText: ids.key }),
  ).toContainText("已停用");
});

test("全局设置草稿、四分区、409保护与390px操作", async ({
  page,
  request,
}, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page, "settings");
  await expect(
    page.getByText("服务端保护上限：3600秒。", { exact: false }),
  ).toBeVisible();
  const before = await draft(request);
  await page.getByLabel("全局尝试策略", { exact: true }).selectOption("all");
  await page.getByLabel("全局请求总时长", { exact: true }).fill("950");
  await page.getByRole("button", { name: "保存设置草稿", exact: true }).click();
  await expect(
    page
      .getByText("已保存", { exact: false })
      .filter({ hasText: "草稿 revision" }),
  ).toBeVisible();
  const saved = await draft(request);
  expect(saved.config.settings.attempt_policy.mode).toBe("all");
  expect(saved.config.settings.timeouts.total_seconds).toBe(950);
  const active = (
    await (await request.get("/api/admin/runtime", { headers })).json()
  ).data.active_version_id;
  const live = (
    await (
      await request.get(`/api/admin/releases/${active}`, { headers })
    ).json()
  ).data.config;
  expect(live.settings.timeouts.total_seconds).toBe(
    before.config.settings.timeouts.total_seconds,
  );
  await page.getByLabel("全局请求总时长", { exact: true }).fill("960");
  const newer = await draft(request);
  const concurrent = await request.patch("/api/admin/draft", {
    headers,
    data: {
      draft_revision: newer.revision,
      settings: {
        ...newer.config.settings,
        timeouts: { ...newer.config.settings.timeouts, total_seconds: 951 },
      },
    },
  });
  expect(concurrent.status()).toBe(200);
  expect((await concurrent.json()).data.revision).toBe(newer.revision + 1);
  await page.getByRole("button", { name: "保存设置草稿", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("输入已保留");
  await expect(page.getByLabel("全局请求总时长", { exact: true })).toHaveValue(
    "960",
  );
  await page.getByRole("button", { name: "放弃修改", exact: true }).click();
  await page.getByRole("button", { name: "刷新", exact: true }).click();
  await page.getByRole("button", { name: "错误处理", exact: true }).click();
  await page.getByRole("tab", { name: "最终错误消息", exact: true }).click();
  await page.getByLabel("错误处理配置范围", { exact: true }).selectOption("");
  await expect(
    page.getByRole("heading", { name: "全局最终错误消息", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "日志与保留", exact: true }).click();
  await expect(
    page.getByText("有界保存请求/响应正文、原始错误和认证头原值", {
      exact: true,
    }),
  ).toBeVisible();
  await page.getByRole("button", { name: "接入与数据库", exact: true }).click();
  await expect(
    page.getByText("启动配置中固定两个上游槽位，与管理员凭证分离", {
      exact: true,
    }),
  ).toBeVisible();
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.screenshot({
    path: info.outputPath("settings-mobile.png"),
    fullPage: true,
    animations: "disabled",
  });
});

test("发布校验和409保留弹窗输入，放弃草稿恢复活动配置", async ({
  page,
  request,
}, info) => {
  let d = await draft(request);
  const model = d.config.models.find(
    (m: any) => m.public_name === "publish-ui-model",
  );
  let r = await request.patch("/api/admin/prices", {
    headers,
    data: {
      draft_revision: d.revision,
      items: [{ model_id: model.id, values: { output_usd_per_million: null } }],
    },
  });
  expect(r.status()).toBe(200);
  await login(page, "releases");
  const active = (
    await (await request.get("/api/admin/runtime", { headers })).json()
  ).data.active_version_id;
  await page.getByRole("button", { name: "检查并发布", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "发布配置", exact: true });
  await dialog.getByLabel("发布说明", { exact: true }).fill("失败保留说明");
  await dialog.getByRole("button", { name: "确认发布", exact: true }).click();
  await expect(dialog.getByRole("alert")).toContainText("报价不完整");
  await expect(dialog.getByLabel("发布说明", { exact: true })).toHaveValue(
    "失败保留说明",
  );
  d = await draft(request);
  r = await request.patch("/api/admin/prices", {
    headers,
    data: {
      draft_revision: d.revision,
      items: [{ model_id: model.id, values: { output_usd_per_million: "10" } }],
    },
  });
  expect(r.status()).toBe(200);
  await dialog.getByRole("button", { name: "确认发布", exact: true }).click();
  await expect(dialog.getByRole("alert")).toContainText("输入已保留");
  expect(
    (await (await request.get("/api/admin/runtime", { headers })).json()).data
      .active_version_id,
  ).toBe(active);
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.screenshot({
    path: info.outputPath("publish-conflict-mobile.png"),
    fullPage: true,
    animations: "disabled",
  });
  await dialog.getByRole("button", { name: "继续编辑", exact: true }).click();
  await page.getByRole("button", { name: "刷新", exact: true }).click();
  await page.getByRole("button", { name: "放弃草稿", exact: true }).click();
  const discard = page.getByRole("dialog", {
    name: "放弃全部草稿变更",
    exact: true,
  });
  await discard.getByRole("button", { name: "取消", exact: true }).click();
  expect((await draft(request)).revision).toBeGreaterThan(0);
  await page.getByRole("button", { name: "放弃草稿", exact: true }).click();
  await discard
    .getByRole("button", { name: "确认放弃全部变更", exact: true })
    .click();
  await expect(page.getByRole("status")).toContainText(
    "草稿已恢复为当前活动配置",
  );
  const restored = await draft(request);
  expect(restored.base_version_id).toBe(active);
  expect(restored.config.settings.timeouts.total_seconds).not.toBe(951);
});
