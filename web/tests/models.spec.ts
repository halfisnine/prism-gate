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
async function channel(request: APIRequestContext, name: string) {
  const d = await draft(request);
  const response = await request.post("/api/admin/channels", {
    headers,
    data: {
      draft_revision: d.revision,
      name,
      adapter: "newapi",
      base_url: "https://example.test",
      enabled: true,
      protocols: ["openai_chat", "anthropic_messages"],
      timeouts: {},
      error_rules: [],
    },
  });
  expect(response.status()).toBe(200);
  return (await response.json()).data.config.channels.at(-1).id as string;
}
async function model(
  request: APIRequestContext,
  ch: string,
  name: string,
  billing = "token",
) {
  const d = await draft(request);
  const response = await request.post("/api/admin/models", {
    headers,
    data: {
      draft_revision: d.revision,
      public_name: name,
      channel_id: ch,
      protocols: ["openai_chat"],
      routing_strategy: "weighted",
      routes: [
        {
          target_route_id: "",
          downstream_name: name + "-target",
          enabled: true,
          weight: 1,
        },
      ],
      price: {
        billing_type: billing,
        input_usd_per_million: "2",
        output_usd_per_million: "10",
        cache_read_usd_per_million: "0.2",
        cache_write_usd_per_million: "2.5",
        usd_per_request: "0.1",
        free_confirmed: false,
      },
    },
  });
  expect(response.status()).toBe(200);
  return (await response.json()).data.config.models.at(-1).id as string;
}
async function login(page: Page) {
  await page.goto("/admin/#models");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "模型与报价", exact: true }),
  ).toBeVisible();
}

async function openMore(page: Page) {
  const more = page.locator(".model-more-actions");
  if (!(await more.evaluate((e) => (e as HTMLDetailsElement).open)))
    await more.locator("summary").click();
}
async function moreAction(page: Page, name: string) {
  await openMore(page);
  await page.getByRole("button", { name: new RegExp(name) }).click();
}

test("模型报价真实保存、紧凑表格、未保存保护与精确批量预览", async ({
  page,
  request,
}, testInfo) => {
  const ch = await channel(request, "报价测试渠道");
  await model(request, ch, "ui-other");
  const callID = await model(request, ch, "ui-call", "request");
  await login(page);
  await page.getByRole("button", { name: "新增模型", exact: true }).click();
  const editor = page.getByRole("dialog", { name: "新增模型映射" });
  await editor.getByLabel("对外模型名称", { exact: true }).fill("ui-main");
  await editor.getByLabel("绑定渠道1", { exact: true }).selectOption(ch);
  await editor
    .getByLabel("渠道1目标模型1", { exact: true })
    .fill("target-primary");
  await editor.getByRole("button", { name: "添加目标模型" }).click();
  await editor
    .getByLabel("渠道1目标模型2", { exact: true })
    .fill("target-backup");
  await editor.getByRole("button", { name: "按权重", exact: true }).click();
  await editor.getByLabel("渠道1路由1权重", { exact: true }).fill("3");
  for (const [label, v] of [
    ["输入", "2"],
    ["输出", "10"],
    ["缓存读", "0.2"],
    ["缓存写", "2.5"],
  ])
    await editor.getByLabel(`模型${label}报价`, { exact: true }).fill(v);
  await editor.getByRole("button", { name: "保存模型草稿" }).click();
  await expect(editor).not.toBeVisible();
  await page
    .getByRole("button", { name: "编辑报价 ui-main", exact: true })
    .click();
  await expect(
    page.getByLabel("ui-main 输入报价", { exact: true }),
  ).toHaveValue("2");
  const row = page
    .locator(".pricing-workbench-table tbody tr")
    .filter({ hasText: "ui-main" });
  await expect(row.locator(".model-route-tally")).toContainText("2 / 2");
  await expect(row).not.toContainText("target-primary");
  await expect(row).not.toContainText("OpenAI");
  const boxes = await row
    .locator(".inline-price")
    .evaluateAll((nodes) => nodes.map((n) => n.getBoundingClientRect().y));
  expect(boxes).toHaveLength(4);
  expect(new Set(boxes).size).toBe(2);
  const actions = await row
    .locator(".pricing-row-actions button")
    .evaluateAll((nodes) => nodes.map((n) => n.getBoundingClientRect().y));
  expect(new Set(actions).size).toBe(1);
  await row.getByRole("button", { name: "路由预览" }).click();
  await expect(
    page.getByRole("dialog", { name: "路由分配预览" }),
  ).toContainText("75.0%");
  await page.getByRole("button", { name: "关闭", exact: true }).click();
  await page.getByLabel("ui-main 输入报价", { exact: true }).fill("0.1");
  await page.getByRole("link", { name: "运行概览", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "模型与报价", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText("请先保存或放弃当前页面中的未保存修改，再离开页面。"),
  ).toBeVisible();
  await page.getByLabel("选择报价模型 ui-main", { exact: true }).check();
  await moreAction(page, "批量定价");
  await expect(page.locator(".pricing-page").getByRole("alert")).toContainText(
    "先保存或放弃",
  );
  await expect(
    page.getByRole("dialog", { name: "批量定价" }),
  ).not.toBeVisible();
  await page.getByRole("button", { name: "检查并保存草稿" }).click();
  await expect(row.getByText("未保存", { exact: true })).not.toBeVisible();
  await page.getByLabel("选择报价模型 ui-main", { exact: true }).check();
  await page.getByLabel("选择报价模型 ui-call", { exact: true }).check();
  await moreAction(page, "批量定价");
  const batch = page.getByRole("dialog", { name: "批量定价" });
  await batch
    .getByLabel("调整哪项报价", { exact: true })
    .selectOption("input_usd_per_million");
  await batch.getByLabel("怎么调整", { exact: true }).selectOption("multiply");
  await batch.getByLabel("批量数值", { exact: true }).fill("3");
  const before = await draft(request);
  await batch.getByRole("button", { name: "计算预览" }).click();
  await expect(batch.locator(".batch-explanation")).toContainText("0.1 → 0.3");
  await expect(batch).toContainText("计费方式不适用");
  expect((await draft(request)).revision).toBe(before.revision);
  await batch.getByLabel("批量选择 ui-main", { exact: true }).uncheck();
  await expect(
    batch.getByRole("button", { name: "保存批量草稿" }),
  ).toBeDisabled();
  await expect(batch.locator(".batch-explanation")).not.toBeVisible();
  await batch.getByRole("button", { name: "计算预览" }).click();
  await expect(batch).toContainText("没有实际修改");
  await batch.getByRole("button", { name: "取消", exact: true }).click();
  expect((await draft(request)).revision).toBe(before.revision);
  await moreAction(page, "批量定价");
  await batch
    .getByLabel("调整哪项报价", { exact: true })
    .selectOption("input_usd_per_million");
  await batch.getByLabel("怎么调整", { exact: true }).selectOption("multiply");
  await batch.getByLabel("批量数值", { exact: true }).fill("3");
  await batch.getByRole("button", { name: "计算预览" }).click();
  await batch.getByRole("button", { name: "保存批量草稿" }).click();
  await expect(batch).not.toBeVisible();
  await expect(
    page.getByLabel("ui-main 输入报价", { exact: true }),
  ).toHaveValue("0.3");
  const after = await draft(request);
  expect(
    after.config.prices.find((p: any) => p.model_id === callID).usd_per_request,
  ).toBe("0.1");
  await row.getByRole("button", { name: "编辑", exact: true }).click();
  const updatedEditor = page.getByRole("dialog", { name: "编辑模型与报价" });
  page.once("dialog", (dialog) => dialog.accept());
  await updatedEditor.getByLabel("渠道1路由2启用", { exact: true }).uncheck();
  await updatedEditor.getByLabel("渠道1路由1权重", { exact: true }).fill("5");
  await updatedEditor.getByRole("button", { name: "保存模型草稿" }).click();
  await expect(updatedEditor).not.toBeVisible();
  await expect(row.locator(".model-route-tally")).toContainText("1 / 2");
  const persisted = await draft(request);
  const mapped = persisted.config.models.find(
    (m: any) => m.public_name === "ui-main",
  );
  expect(
    mapped.channel_bindings[0].routes.map((r: any) => [r.enabled, r.weight]),
  ).toEqual([
    [true, 5],
    [false, 1],
  ]);
  await page.getByLabel("选择报价模型 ui-main", { exact: true }).check();
  await page.getByLabel("搜索模型", { exact: true }).fill("ui-other");
  await expect(
    page.getByLabel("ui-main 输入报价", { exact: true }),
  ).not.toBeVisible();
  await expect(
    page
      .getByText("已选择", { exact: false })
      .filter({ hasText: "筛选外 1 个" }),
  ).toBeVisible();
  await page.getByLabel("搜索模型", { exact: true }).fill("");
  await page.getByLabel("选择渠道", { exact: true }).selectOption(ch);
  await openMore(page);
  await expect(page.getByRole("button", { name: /批量定价/ })).toBeDisabled();
  await page.screenshot({
    path: testInfo.outputPath("models-desktop.png"),
    fullPage: true,
  });
});

test("报价409保留输入、非法精度拒绝、模型编辑取消无副作用", async ({
  page,
  request,
}) => {
  const ch = await channel(request, "冲突测试渠道");
  await model(request, ch, "conflict-model");
  await login(page);
  await page
    .getByRole("button", { name: "编辑报价 conflict-model", exact: true })
    .click();
  await expect(
    page.getByLabel("conflict-model 输入报价", { exact: true }),
  ).toHaveValue("2");
  await page
    .getByLabel("conflict-model 输入报价", { exact: true })
    .fill("0.1234567891");
  await page.getByRole("button", { name: "检查并保存草稿" }).click();
  await expect(page.getByRole("alert")).toContainText("最多9位小数");
  await page.getByLabel("conflict-model 输入报价", { exact: true }).fill("7");
  const d = await draft(request);
  await request.patch("/api/admin/draft", {
    headers,
    data: { draft_revision: d.revision, settings: d.config.settings },
  });
  await page.getByRole("button", { name: "检查并保存草稿" }).click();
  await expect(page.getByRole("alert")).toContainText("草稿已被其他操作修改");
  await expect(
    page.getByLabel("conflict-model 输入报价", { exact: true }),
  ).toHaveValue("7");
  await page.getByRole("button", { name: "放弃修改", exact: true }).click();
  await expect(
    page.getByLabel("conflict-model 输入报价", { exact: true }),
  ).toHaveValue("2");
  const row = page
    .locator(".pricing-workbench-table tbody tr")
    .filter({ hasText: "conflict-model" });
  await row.getByRole("button", { name: "编辑", exact: true }).click();
  const editor = page.getByRole("dialog", { name: "编辑模型与报价" });
  const before = await draft(request);
  await editor
    .getByLabel("渠道1目标模型1", { exact: true })
    .fill("unsaved-target");
  await editor.getByRole("button", { name: "取消", exact: true }).click();
  expect((await draft(request)).revision).toBe(before.revision);
});

test("手机渠道筛选同行、四价预览与免费确认真实保存", async ({
  page,
  request,
}, testInfo) => {
  const ch = await channel(request, "手机测试渠道");
  const id = await model(request, ch, "mobile-model");
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);
  await page.getByLabel("选择渠道", { exact: true }).selectOption(ch);
  await expect(
    page.getByLabel("选择报价模型 mobile-model", { exact: true }),
  ).toBeVisible();
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  const selector = page.getByLabel("选择渠道", { exact: true });
  await expect(selector).toBeVisible();
  await expect(selector).toBeInViewport();
  await expect(
    page.locator(".pricing-workspace-toolbar .field-label"),
  ).toBeHidden();
  await page.getByLabel("选择报价模型 mobile-model", { exact: true }).check();
  await moreAction(page, "批量定价");
  const batch = page.getByRole("dialog", { name: "批量定价" });
  await batch.getByLabel("调整哪项报价", { exact: true }).selectOption("all");
  await batch.getByLabel("怎么调整", { exact: true }).selectOption("set");
  await batch.getByLabel("批量数值", { exact: true }).fill("0");
  await batch.getByLabel("对本次产生的全0报价明确确认为免费").check();
  await batch.getByRole("button", { name: "计算预览" }).click();
  await expect(
    batch.locator(".batch-preview-table tbody tr td:nth-child(2) div"),
  ).toHaveCount(4);
  await page.screenshot({
    path: testInfo.outputPath("batch-mobile.png"),
    fullPage: true,
  });
  await batch.getByRole("button", { name: "保存批量草稿" }).click();
  await expect(batch).not.toBeVisible();
  const d = await draft(request);
  const price = d.config.prices.find((p: any) => p.model_id === id);
  expect(price.free_confirmed).toBe(true);
  expect([
    price.input_usd_per_million,
    price.output_usd_per_million,
    price.cache_read_usd_per_million,
    price.cache_write_usd_per_million,
  ]).toEqual(["0", "0", "0", "0"]);
});

test("多渠道关联、两层权重、双视角与统一报价真实持久化", async ({
  page,
  request,
}, info) => {
  const a = await channel(request, "mc-channel-A"),
    b = await channel(request, "mc-channel-B");
  await login(page);
  await page.getByRole("button", { name: "新增模型", exact: true }).click();
  const editor = page.getByRole("dialog", {
    name: "新增模型映射",
    exact: true,
  });
  await editor.getByLabel("对外模型名称", { exact: true }).fill("mc-public");
  await editor.getByLabel("绑定渠道1", { exact: true }).selectOption(a);
  await editor
    .getByRole("group", { name: "渠道调度策略", exact: true })
    .getByRole("button", { name: "按权重分流 (Weight-based)", exact: true })
    .click();
  await editor.getByLabel("渠道关联权重1", { exact: true }).fill("3");
  await editor.getByLabel("渠道1目标模型1", { exact: true }).fill("mc-native");
  await editor
    .getByRole("button", { name: "添加目标模型", exact: true })
    .click();
  await editor
    .getByLabel("渠道1目标模型2", { exact: true })
    .fill("mc-native-two");
  await editor
    .getByRole("button", { name: "关联另一个渠道", exact: true })
    .click();
  await editor.getByLabel("绑定渠道2", { exact: true }).selectOption(b);
  await editor.getByLabel("渠道2目标模型1", { exact: true }).fill("mc-native");
  for (const [label, value] of [
    ["输入", "2"],
    ["输出", "8"],
    ["缓存读", "0.2"],
    ["缓存写", "2.5"],
  ])
    await editor.getByLabel(`模型${label}报价`, { exact: true }).fill(value);
  await editor
    .getByRole("button", { name: "保存模型草稿", exact: true })
    .click();
  await expect(editor).not.toBeVisible();
  const d = await draft(request),
    m = d.config.models.find((m: any) => m.public_name === "mc-public");
  expect(m.channel_bindings.map((b: any) => b.channel_id)).toEqual([a, b]);
  expect(
    new Set(m.channel_bindings.map((b: any) => b.association_id)).size,
  ).toBe(2);
  expect(m.channel_bindings[0].routes).toHaveLength(2);
  expect(m.channel_bindings[1].routes[0].target_route_id).not.toBe(
    m.channel_bindings[0].routes[0].target_route_id,
  );
  expect(d.config.prices.filter((p: any) => p.model_id === m.id)).toHaveLength(
    1,
  );
  await page.getByLabel("搜索模型", { exact: true }).fill("mc-public");
  const row = page
    .locator(".pricing-workbench-table tbody tr")
    .filter({ hasText: "mc-public" });
  await expect(row).toContainText("mc-channel-A");
  await expect(row).toContainText("mc-channel-B");
  await row.getByRole("button", { name: "路由预览", exact: true }).click();
  await expect(
    page.getByRole("dialog", { name: "路由分配预览" }),
  ).toContainText("37.5%");
  await expect(
    page.getByRole("dialog", { name: "路由分配预览" }),
  ).toContainText("25.0%");
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "关闭", exact: true })
    .click();
  await page.screenshot({
    path: info.outputPath("multi-channel-models-desktop.png"),
    fullPage: true,
    animations: "disabled",
  });
  await page.getByRole("button", { name: /按渠道聚合巡检/ }).click();
  await expect(page.locator(".model-channel-groups")).toContainText(
    "mc-channel-A",
  );
  await expect(page.locator(".model-channel-groups")).toContainText(
    "mc-channel-B",
  );
  await page
    .locator(".model-channel-groups .channel-group")
    .filter({ hasText: "mc-channel-B" })
    .getByRole("button", { name: "编辑模型与路由", exact: true })
    .click();
  const edit = page.getByRole("dialog", {
    name: "编辑模型与报价",
    exact: true,
  });
  await expect(edit.locator(".binding-card")).toHaveCount(2);
  await expect(edit.getByLabel("渠道2目标模型1", { exact: true })).toHaveValue(
    "mc-native",
  );
  await page.setViewportSize({ width: 390, height: 844 });
  await page.screenshot({
    path: info.outputPath("multi-channel-editor-mobile.png"),
    fullPage: true,
    animations: "disabled",
  });
  await edit.getByRole("button", { name: "取消", exact: true }).click();
  expect((await draft(request)).revision).toBe(d.revision);
  const filtered = (
    await (
      await request.get(`/api/admin/models?channel_id=${b}`, { headers })
    ).json()
  ).data;
  expect(filtered.items.some((m: any) => m.public_name === "mc-public")).toBe(
    true,
  );
});
