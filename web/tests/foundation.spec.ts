import { test, expect } from "@playwright/test";
const admin = "foundation-test-admin-" + "a".repeat(32);

test("真实管理员鉴权、空库读取、退出与刷新不保存凭证", async ({
  page,
  request,
}) => {
  const anonymous = await request.get("/api/admin/draft");
  expect(anonymous.status()).toBe(401);
  await page.goto("/admin/");
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
  await page.getByLabel("管理员 Key").fill("invalid-key");
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("凭证无效");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "运行概览", exact: true }),
  ).toBeVisible();
  const configResponse = await request.get("/api/admin/draft", {
    headers: { Authorization: `Bearer ${admin}` },
  });
  const body = await configResponse.json();
  expect(body.data.config.channels).toEqual([]);
  expect(body.data.config.keys).toEqual([]);
  expect(body.data.revision).toBe(1);
  await page.getByRole("link", { name: "渠道管理", exact: true }).click();
  await expect(
    page.getByText("暂无渠道，点击新增渠道开始配置。", { exact: true }),
  ).toBeVisible();
  expect(
    await page.evaluate(() => ({
      local: localStorage.length,
      session: sessionStorage.length,
    })),
  ).toEqual({ local: 0, session: 0 });
  await page.reload();
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
  await expect(page.getByLabel("管理员 Key")).toHaveValue("");
});

test("真实状态缓存、持久初始版本、手机导航与未实现接口", async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/admin/");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "运行概览", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "打开导航" }).click();
  await page.getByRole("link", { name: "系统状态", exact: true }).click();
  await expect(page.getByText("go1.26.10", { exact: true })).toBeVisible();
  await expect(
    page.getByText("是 · Chat / Responses / Messages / Gemini"),
  ).toBeVisible();
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  const headers = { Authorization: `Bearer ${admin}` };
  const first = await (
    await request.get("/api/admin/runtime", { headers })
  ).json();
  const second = await (
    await request.get("/api/admin/runtime", { headers })
  ).json();
  expect(first.data.sampled_at).toBe(second.data.sampled_at);
  expect(first.data.capabilities.inference).toBe(true);
  expect((await request.get("/readyz")).status()).toBe(200);
  const write = await request.post("/api/admin/draft/validate", {
    headers,
    data: {},
  });
  expect(write.status()).toBe(501);
  await page.getByRole("button", { name: "打开导航" }).click();
  await page.getByRole("link", { name: "草稿与发布", exact: true }).click();
  await expect(
    page.getByRole("cell", { name: "初始空配置", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "退出", exact: true }).click();
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
});

test("设置写入仅改草稿，事务审计可查，冲突和校验失败无副作用", async ({
  page,
  request,
}) => {
  const headers = { Authorization: `Bearer ${admin}` };
  const draft = (
    await (await request.get("/api/admin/draft", { headers })).json()
  ).data;
  const settings = {
    ...draft.config.settings,
    timeouts: { ...draft.config.settings.timeouts, total_seconds: 1200 },
  };
  const changed = await request.patch("/api/admin/draft", {
    headers,
    data: { draft_revision: draft.revision, settings },
  });
  expect(changed.status()).toBe(200);
  expect((await changed.json()).data.revision).toBe(draft.revision + 1);
  expect(
    (
      await request.patch("/api/admin/draft", {
        headers,
        data: { draft_revision: draft.revision, settings },
      })
    ).status(),
  ).toBe(409);
  expect(
    (
      await request.patch("/api/admin/draft", {
        headers,
        data: {
          draft_revision: draft.revision + 1,
          settings: {
            ...settings,
            timeouts: { ...settings.timeouts, total_seconds: 0 },
          },
        },
      })
    ).status(),
  ).toBe(422);
  const audits = (
    await (await request.get("/api/admin/audits", { headers })).json()
  ).data;
  expect(audits.items).toHaveLength(1);
  expect(audits.items[0].action).toBe("settings.update");
  const stamp = encodeURIComponent(audits.items[0].created_at);
  const exact = await request.get(
    `/api/admin/audits?from=${stamp}&to=${stamp}`,
    { headers },
  );
  expect(exact.status()).toBe(200);
  expect((await exact.json()).data.items).toHaveLength(1);
  expect(
    (
      await request.get("/api/admin/audits?from=bad-time", { headers })
    ).status(),
  ).toBe(400);
  const current = (
    await (await request.get("/api/admin/draft", { headers })).json()
  ).data;
  expect(current.revision).toBe(draft.revision + 1);
  expect(current.base_version_id).toBe(1);
  await page.goto("/admin/#settings");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(page.getByLabel("全局请求总时长", { exact: true })).toHaveValue(
    "1200",
  );
});
