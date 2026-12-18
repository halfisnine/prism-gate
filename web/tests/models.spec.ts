import {saveModelMapping,saveModelPricing,closeModelEditor} from "./model-editor-helpers";
import {
  test,
  expect,
  type APIRequestContext,
  type Page,
} from "./isolated-service";
const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function draft(request: APIRequestContext) {
  return (await (await request.get("/api/admin/live/draft", { headers })).json())
    .data;
}
async function channel(request: APIRequestContext, name: string, protocols = ["openai_chat", "anthropic_messages"]) {
  const d = await draft(request);
  const response = await request.post("/api/admin/live/channels", {
    headers,
    data: {
      draft_revision: d.revision,
      name,
      adapter: "newapi",
      base_url: "https://example.test",
      enabled: true,
      protocols,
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
  const response = await request.post("/api/admin/live/models", {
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

async function footerAction(page: Page, name: string) {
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
  await editor.getByRole("tab",{name:/^定价/}).click();
  await editor.getByRole("switch", { name: "配置定价", exact: true }).check();
  await editor.getByLabel("添加报价项", {exact:true}).selectOption("cache_read");
  await editor.getByLabel("添加报价项", {exact:true}).selectOption("cache_write");
  for (const [label, v] of [
    ["输入", "2"],
    ["输出", "10"],
    ["缓存读", "0.2"],
    ["缓存写·普通", "2.5"],
  ])
    await editor.getByLabel(`模型${label}报价`, { exact: true }).fill(v);
  await saveModelMapping(editor);await saveModelPricing(editor);await closeModelEditor(editor);
  await page
    .getByRole("button", { name: "编辑报价 ui-main", exact: true })
    .click();
  await expect(
    page.getByLabel("ui-main 输入报价", { exact: true }),
  ).toHaveValue("2");
  const row = page
    .locator(".pricing-workbench-table tbody tr")
    .filter({ hasText: "ui-main" });
  await expect(row.locator(".model-route-tally")).toHaveCount(0);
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
  await footerAction(page, "批量改价");
  await expect(page.locator(".pricing-page").getByRole("alert")).toContainText(
    "先保存或放弃",
  );
  await expect(
    page.getByRole("dialog", { name: "批量改价" }),
  ).not.toBeVisible();
  await page.getByRole("button", { name: "保存并生效" }).click();
  await expect(row.getByText("未保存", { exact: true })).not.toBeVisible();
  await page.getByLabel("选择报价模型 ui-main", { exact: true }).check();
  await page.getByLabel("选择报价模型 ui-call", { exact: true }).check();
  await footerAction(page, "批量改价");
  const batch = page.getByRole("dialog", { name: "批量改价" });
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
    batch.getByRole("button", { name: "保存并生效" }),
  ).toBeDisabled();
  await expect(batch.locator(".batch-explanation")).not.toBeVisible();
  await batch.getByRole("button", { name: "计算预览" }).click();
  await expect(batch).toContainText("没有实际修改");
  await batch.getByRole("button", { name: "取消", exact: true }).click();
  expect((await draft(request)).revision).toBe(before.revision);
  await footerAction(page, "批量改价");
  await batch
    .getByLabel("调整哪项报价", { exact: true })
    .selectOption("input_usd_per_million");
  await batch.getByLabel("怎么调整", { exact: true }).selectOption("multiply");
  await batch.getByLabel("批量数值", { exact: true }).fill("3");
  await batch.getByRole("button", { name: "计算预览" }).click();
  await batch.getByRole("button", { name: "保存并生效" }).click();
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
  await saveModelMapping(updatedEditor);await closeModelEditor(updatedEditor);
  await expect(row.locator(".model-topology-chip")).toContainText("1 目标");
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
      .getByText("已选", { exact: false })
      .filter({ hasText: "筛选外 1 个" }),
  ).toBeVisible();
  await page.getByLabel("搜索模型", { exact: true }).fill("");
  await page.getByLabel("选择渠道", { exact: true }).selectOption(ch);
  await expect(page.getByRole("button", { name: /批量改价/ })).toHaveCount(0);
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
  await page.getByRole("button", { name: "保存并生效" }).click();
  await expect(page.getByRole("alert")).toContainText("最多9位小数");
  await page.getByLabel("conflict-model 输入报价", { exact: true }).fill("7");
  const d = await draft(request);
  await request.patch("/api/admin/live/draft", {
    headers,
    data: { draft_revision: d.revision, settings: {...d.config.settings,timeouts:{...d.config.settings.timeouts,total_seconds:d.config.settings.timeouts.total_seconds+1}} },
  });
  await page.getByRole("button", { name: "保存并生效" }).click();
  await expect(page.getByRole("alert")).toContainText("生效配置已被其他操作修改");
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
  await footerAction(page, "批量改价");
  const batch = page.getByRole("dialog", { name: "批量改价" });
  await batch.getByLabel("调整哪项报价", { exact: true }).selectOption("all");
  await batch.getByLabel("怎么调整", { exact: true }).selectOption("set");
  await batch.getByLabel("批量数值", { exact: true }).fill("0");
  await batch.getByLabel("对本次产生的全0报价明确确认为免费").check();
  await batch.getByRole("button", { name: "计算预览" }).click();
  await expect(
    batch.locator(".batch-preview-table tbody tr td:nth-child(2) div"),
  ).toHaveCount(6);
  await page.screenshot({
    path: testInfo.outputPath("batch-mobile.png"),
    fullPage: true,
  });
  await batch.getByRole("button", { name: "保存并生效" }).click();
  await expect(batch).not.toBeVisible();
  const d = await draft(request);
  const price = d.config.prices.find((p: any) => p.model_id === id);
  expect(price.free_confirmed).toBe(true);
  expect([
    price.input_usd_per_million,
    price.output_usd_per_million,
    price.cache_read_usd_per_million,
    price.cache_write_usd_per_million,
    price.cache_write_1h_usd_per_million,
    price.cache_write_12h_usd_per_million,
  ]).toEqual(["0", "0", "0", "0", "0", "0"]);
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
  await editor.getByLabel("渠道1目标模型2",{exact:true}).press("Escape");
  await editor
    .getByRole("button", { name: "关联另一个渠道", exact: true })
    .click();
  await editor.getByLabel("绑定渠道2", { exact: true }).selectOption(b);
  await editor.getByLabel("渠道2目标模型1", { exact: true }).fill("mc-native");
  await editor.getByRole("tab",{name:/^定价/}).click();
  await editor.getByRole("switch", { name: "配置定价", exact: true }).check();
  await editor.getByLabel("添加报价项", {exact:true}).selectOption("cache_read");
  await editor.getByLabel("添加报价项", {exact:true}).selectOption("cache_write");
  for (const [label, value] of [
    ["输入", "2"],
    ["输出", "8"],
    ["缓存读", "0.2"],
    ["缓存写·普通", "2.5"],
  ])
    await editor.getByLabel(`模型${label}报价`, { exact: true }).fill(value);
  await saveModelMapping(editor);await saveModelPricing(editor);await closeModelEditor(editor);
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
  await page.getByRole("button", { name: "展开模型渠道 mc-channel-B", exact: true }).click();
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
      await request.get(`/api/admin/live/models?channel_id=${b}`, { headers })
    ).json()
  ).data;
  expect(filtered.items.some((m: any) => m.public_name === "mc-public")).toBe(
    true,
  );
});

test("小眼睛单模型映射矩阵、三层比例、协议过滤与工具栏对齐", async ({
  page,
  request,
}, info) => {
  const a = await channel(request, "newapi"),
    b = await channel(request, "kiro2cc");
  // Channel B is Chat-only; protocol switching must recompute the preview.
  let d = await draft(request);
  const base = d.config.channels.find((c: any) => c.id === b);
  const patched = await request.patch(`/api/admin/live/channels/${b}`, {
    headers,
    data: {
      draft_revision: d.revision,
      name: base.name,
      adapter: base.adapter,
      base_url: base.base_url,
      enabled: true,
      protocols: ["openai_chat"],
      timeouts: {},
      error_rules: [],
    },
  });
  expect(patched.status()).toBe(200);
  d = await draft(request);
  const res = await request.post("/api/admin/live/models", {
    headers,
    data: {
      draft_revision: d.revision,
      public_name: "gpt-4o",
      protocols: ["openai_chat", "anthropic_messages"],
      channel_strategy: "weighted",
      channel_bindings: [
        {
          association_id: "",
          channel_id: a,
          enabled: true,
          weight: 7,
          routing_strategy: "weighted",
          routes: [
            {
              target_route_id: "",
              downstream_name: "gpt-4o-2024-08-06",
              enabled: true,
              weight: 3,
            },
            {
              target_route_id: "",
              downstream_name: "gpt-4o-latest",
              enabled: true,
              weight: 1,
            },
          ],
        },
        {
          association_id: "",
          channel_id: b,
          enabled: true,
          weight: 3,
          routing_strategy: "round_robin",
          routes: [
            {
              target_route_id: "",
              downstream_name: "gpt-4o-direct",
              enabled: true,
              weight: 1,
            },
          ],
        },
      ],
      price: {
        billing_type: "token",
        input_usd_per_million: "2.5",
        output_usd_per_million: "10",
        cache_read_usd_per_million: "0.2",
        cache_write_usd_per_million: "2.5",
        free_confirmed: false,
      },
    },
  });
  expect(res.status()).toBe(200);
  await login(page);
  await page.getByLabel("搜索模型", { exact: true }).fill("gpt-4o");
  const row = page
    .locator(".model-summary-table tbody tr")
    .filter({ hasText: "gpt-4o" });
  await expect(row).toHaveCount(1);
  await expect(
    page.getByRole("button", { name: "拓扑矩阵", exact: true }),
  ).toHaveCount(0);
  await expect(page.getByText("更多操作", { exact: true })).toHaveCount(0);
  const bounds = await page
    .locator(
      ".model-toolbar-right input,.model-toolbar-right >select,.model-toolbar-right >button",
    )
    .evaluateAll((nodes) =>
      nodes.map((el) => {
        const r = el.getBoundingClientRect();
        return { height: r.height, center: r.y + r.height / 2 };
      }),
    );
  expect(bounds).toHaveLength(6);
  expect(bounds.every((r) => r.height === 32)).toBe(true);
  expect(
    Math.max(...bounds.map((r) => r.center)) -
      Math.min(...bounds.map((r) => r.center)),
  ).toBeLessThan(1);
  const before = await draft(request);
  await row.getByRole("button", { name: "路由预览", exact: true }).click();
  const preview = page.getByRole("dialog", {
    name: "路由分配预览",
    exact: true,
  });
  await expect(preview).not.toContainText("N:M Topology Matrix");
  await expect(preview.locator(".route-channel-row")).toHaveCount(2);
  await expect(preview.locator(".route-strategy-badge").first()).toHaveText(
    "权重负载 70%",
  );
  await expect(preview.locator(".route-target-line").first()).toContainText(
    "75%",
  );
  expect(
    await preview.locator(".route-combined-share").allTextContents(),
  ).toEqual(["52.5%", "17.5%", "30.0%"]);
  await expect(preview.locator(".route-unified-price")).toContainText(
    "输入 2.5 / 输出 10 美元/百万 Token",
  );
  const styles = await preview.evaluate((el) => ({
    width: getComputedStyle(el).width,
    titleSize: getComputedStyle(el.querySelector("h2")).fontSize,
    titleWeight: getComputedStyle(el.querySelector("h2")).fontWeight,
    header: getComputedStyle(el.querySelector(".dialog-heading"))
      .backgroundColor,
  }));
  expect(styles).toEqual({
    width: "1120px",
    titleSize: "22px",
    titleWeight: "700",
    header: "rgb(239, 244, 255)",
  });
  await preview.screenshot({
    path: info.outputPath("model-route-reference-desktop.png"),
    animations: "disabled",
  });
  await preview
    .getByLabel("预览协议", { exact: true })
    .selectOption("anthropic_messages");
  expect(
    await preview.locator(".route-combined-share").allTextContents(),
  ).toEqual(["75.0%", "25.0%", "0.0%"]);
  await expect(preview.locator(".route-channel-row").last()).toContainText(
    "协议不匹配",
  );
  await preview
    .getByLabel("预览协议", { exact: true })
    .selectOption("openai_chat");
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await preview.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
    true,
  );
  expect(
    await preview
      .locator(".dialog-body")
      .evaluate((el) => el.scrollWidth <= el.clientWidth),
  ).toBe(true);
  await preview.screenshot({
    path: info.outputPath("model-route-reference-mobile.png"),
    animations: "disabled",
  });
  await preview.getByRole("button", { name: "关闭", exact: true }).click();
  expect((await draft(request)).revision).toBe(before.revision);
  await page.screenshot({
    path: info.outputPath("models-toolbar-mobile.png"),
    fullPage: true,
    animations: "disabled",
  });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.screenshot({
    path: info.outputPath("models-toolbar-desktop.png"),
    fullPage: true,
    animations: "disabled",
  });
});

test("模型协议多选下拉：两项摘要、加N、键盘收起和真实草稿保存", async ({page, request}, info) => {
  const ch = await channel(request, "protocol-select-channel", ["openai_chat", "openai_responses", "anthropic_messages", "gemini"]);
  const id = await model(request, ch, "protocol-select-model");
  await login(page);
  await page.getByLabel("搜索模型", {exact: true}).fill("protocol-select-model");
  const row = page.locator(".model-summary-table tbody tr").filter({hasText: "protocol-select-model"});
  await row.getByRole("button", {name: "编辑", exact: true}).click();
  const editor = page.getByRole("dialog", {name: "编辑模型与报价"});
  const trigger = editor.getByRole("button", {name: "上游支持协议（可多选）", exact: true});
  const menu = editor.getByRole("group", {name: "上游支持协议（可多选）", exact: true});
  const selected = editor.locator(".model-protocol-chip");
  const revision = (await draft(request)).revision;
  await expect(trigger).toHaveAttribute("aria-expanded", "false");
  await expect(selected).toHaveText(["OpenAI Chat"]);
  await trigger.focus();
  await trigger.press("Enter");
  await expect(menu.getByRole("checkbox")).toHaveCount(4);
  await menu.getByLabel("Responses", {exact: true}).check();
  await expect(selected).toHaveText(["OpenAI Chat", "Responses"]);
  await expect(editor.locator(".model-protocol-count")).toHaveCount(0);
  await menu.getByLabel("Claude Messages", {exact: true}).check();
  await expect(editor.locator(".model-protocol-count")).toHaveText("+1");
  await menu.getByLabel("Gemini", {exact: true}).check();
  await expect(selected).toHaveCount(2);
  await expect(editor.locator(".model-protocol-count")).toHaveText("+2");
  await menu.getByLabel("Gemini", {exact: true}).press("Escape");
  await expect(trigger).toBeFocused();
  await expect(menu).toHaveCount(0);
  await expect(editor).toBeVisible();
  await page.screenshot({path: info.outputPath("protocol-select-desktop.png")});
  await trigger.click();
  await expect(menu.getByLabel("Gemini", {exact: true})).toBeChecked();
  await editor.getByLabel("显示友好别名").click();
  await expect(trigger).toHaveAttribute("aria-expanded", "false");
  await trigger.click();
  await menu.getByLabel("Gemini", {exact:true}).focus();
  await menu.getByLabel("Gemini", {exact:true}).press("Tab");
  await expect(menu).toHaveCount(0);
  await trigger.click();
  await page.setViewportSize({width:390, height:844});
  await expect(menu).toBeVisible();
  expect(await editor.evaluate(e => e.scrollWidth <= e.clientWidth)).toBe(true);
  expect(await trigger.evaluate(e => e.scrollWidth <= e.clientWidth)).toBe(true);
  const box = (await menu.boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(390);
  await page.screenshot({path: info.outputPath("protocol-select-mobile.png")});
  // Empty selection can be edited; the server continues to enforce save validation.
  for (const label of ["OpenAI Chat", "Responses", "Claude Messages", "Gemini"]) await menu.getByLabel(label, {exact:true}).uncheck();
  await expect(trigger).toContainText("请选择协议");
  await expect(editor.locator(".model-protocol-count")).toHaveCount(0);
  for (const label of ["OpenAI Chat", "Responses", "Claude Messages", "Gemini"]) await menu.getByLabel(label, {exact:true}).check();
  await trigger.press("Escape");
  expect((await draft(request)).revision).toBe(revision);
  await saveModelMapping(editor);await closeModelEditor(editor);
  expect((await draft(request)).config.models.find((m: any) => m.id === id).protocols).toEqual(["openai_chat", "openai_responses", "anthropic_messages", "gemini"]);
  await row.getByRole("button", {name: "编辑", exact: true}).click();
  await expect(editor.locator(".model-protocol-count")).toHaveText("+2");
  await trigger.click();
  for (const label of ["OpenAI Chat", "Responses", "Claude Messages", "Gemini"]) await expect(menu.getByLabel(label, {exact:true})).toBeChecked();
  await menu.getByLabel("Gemini", {exact:true}).uncheck();
  await trigger.press("Escape");
  page.once("dialog", d => d.accept());
  await editor.getByRole("button", {name: "取消", exact: true}).click();
  expect((await draft(request)).config.models.find((m:any) => m.id === id).protocols).toHaveLength(4);
});

test("缓存报价独立开关：空值关闭、零价启用、保存重开及取消", async ({page, request}, info) => {
  const ch = await channel(request, "cache-toggle-channel");
  const id = await model(request, ch, "cache-toggle-model");
  const initial=await draft(request), existing=initial.config.models.find((m:any)=>m.id===id), old=initial.config.prices.find((p:any)=>p.model_id===id);
  const {model_id:_priceModel,...priceInput}=old;
  const converted=await request.patch(`/api/admin/live/models/${id}`,{headers,data:{draft_revision:initial.revision,public_name:existing.public_name,protocols:existing.protocols,channel_id:existing.channel_id,routing_strategy:existing.routing_strategy,routes:existing.routes,price:{...priceInput,currency:"CNY"}}});expect(converted.status()).toBe(200);
  await login(page);
  await page.getByLabel("搜索模型", {exact:true}).fill("cache-toggle-model");
  const row = page.locator(".model-summary-table tbody tr").filter({hasText:"cache-toggle-model"});
  const editor = page.getByRole("dialog", {name:"编辑模型与报价"});
  const readToggle = editor.getByRole("switch", {name:"启用缓存读报价",exact:true});
  const writeToggle = editor.getByRole("switch", {name:"启用缓存写·普通报价",exact:true});
  const readInput = editor.getByLabel("模型缓存读报价",{exact:true});
  const writeInput = editor.getByLabel("模型缓存写·普通报价",{exact:true});
  async function open() { await row.getByRole("button",{name:"编辑",exact:true}).click();await editor.getByRole("tab",{name:/^定价/}).click(); }
  async function save() { await saveModelPricing(editor);await closeModelEditor(editor); }
  async function price() { return (await draft(request)).config.prices.find((p:any)=>p.model_id === id); }
  await open();
  await expect(readToggle).toBeChecked();await expect(writeToggle).toBeChecked();
  await readToggle.uncheck();
  await expect(readInput).toBeDisabled();await expect(readInput).toHaveValue("");
  await expect(writeInput).toBeEnabled();await expect(writeInput).toHaveValue("2.5");
  await readToggle.check();await expect(readInput).toHaveValue("0.2");
  await readToggle.uncheck();
  await save();
  expect((await price()).cache_read_usd_per_million).toBeNull();
  expect((await price()).cache_write_usd_per_million).toBe("2.5");
  await open();await expect(readToggle).toHaveCount(0);await expect(readInput).toHaveCount(0);
  await editor.getByLabel("添加报价项",{exact:true}).selectOption("cache_read");
  const before = (await draft(request)).revision;
  await editor.getByRole("button",{name:"保存定价并生效",exact:true}).click();
  await expect(editor.getByRole("alert")).toContainText("请填写缓存读报价");
  expect((await draft(request)).revision).toBe(before);
  await readInput.fill("0");await writeToggle.uncheck();
  await editor.getByLabel("模型计费方式").selectOption("request");
  await editor.getByLabel("模型计费方式").selectOption("token");
  await expect(readToggle).toBeChecked();await expect(writeToggle).not.toBeChecked();
  await expect(readInput).toHaveValue("0");
  await editor.locator(".composer-pricing").screenshot({path:info.outputPath("cache-pricing-desktop.png")});
  await save();
  expect((await price()).cache_read_usd_per_million).toBe("0");
  expect((await price()).cache_write_usd_per_million).toBeNull();
  await open();await expect(readToggle).toBeChecked();await expect(writeToggle).toHaveCount(0);
  await readToggle.uncheck();await editor.getByLabel("添加报价项",{exact:true}).selectOption("cache_write");await writeInput.fill("1.234567891");
  await page.setViewportSize({width:390,height:844});
  await editor.locator(".composer-pricing").scrollIntoViewIfNeeded();
  expect(await editor.evaluate(e=>e.scrollWidth<=e.clientWidth)).toBe(true);
  await editor.screenshot({path:info.outputPath("cache-pricing-mobile.png")});
  page.once("dialog",d=>d.accept());await editor.getByRole("button",{name:"取消",exact:true}).click();
  expect((await price()).cache_read_usd_per_million).toBe("0");
  expect((await price()).cache_write_usd_per_million).toBeNull();
  await open();await readToggle.uncheck();await save();
  expect((await price()).cache_read_usd_per_million).toBeNull();
  expect((await price()).cache_write_usd_per_million).toBeNull();
});

test("编辑模型锁定打开时版本，晚到的列表刷新不得绕过真实409", async ({ page, request }, info) => {
  const name = `ui-editor-revision-race-${info.repeatEachIndex}`;
  const ch = await channel(request, `编辑版本保护渠道-${info.repeatEachIndex}`);
  const id = await model(request, ch, name);
  await login(page);
  const filtered = page.waitForResponse(r => r.url().includes("/api/admin/live/models?") && new URL(r.url()).searchParams.get("query") === name && r.status() === 200);
  await page.getByLabel("搜索模型", { exact: true }).fill(name);
  await filtered;
  const refresh = page.locator(".model-toolbar-right").getByRole("button", { name: "刷新", exact: true });
  await expect(refresh).toBeEnabled();
  const row = page.locator(".pricing-workbench-table tbody tr").filter({ hasText: name });
  const before = await draft(request);
  let release!: () => void, observed!: () => void;
  const gate = new Promise<void>(resolve => { release = resolve; });
  const pending = new Promise<void>(resolve => { observed = resolve; });
  const pattern = "**/api/admin/live/models?*";
  await page.route(pattern, async route => { observed(); await gate; await route.continue(); });
  try {
    // Hold a real list refresh until another administrator has saved a change.
    await refresh.click();
    await pending;
    await row.getByRole("button", { name: "编辑", exact: true }).click();
    const editor = page.getByRole("dialog", { name: "编辑模型与报价", exact: true });
    await editor.getByLabel("整次最多调用", { exact: true }).fill("4");
    const { id: _, legacy_association_id:_legacy, pricing_mapping_fingerprint:_fingerprint,repricing_required:_review, ...input } = before.config.models.find((m: any) => m.id === id);
    const { model_id: __, ...price } = before.config.prices.find((p: any) => p.model_id === id);
    const alias = "其他管理员刚刚保存的别名";
    const concurrent = await request.patch(`/api/admin/live/models/${id}`, {
      headers, data: { ...input, price, display_name: alias, draft_revision: before.revision },
    });
    expect(concurrent.status(), await concurrent.text()).toBe(200);
    const committed = (await concurrent.json()).data;
    release();
    // Seeing the new alias proves React applied the late list response.
    await expect(row).toContainText(alias);
    const saved = page.waitForResponse(r => r.url().endsWith(`/api/admin/live/models/${id}`) && r.request().method() === "PATCH");
    await editor.getByRole("button", { name: "保存并生效", exact: true }).click();
    const response = await saved;
    expect(response.status()).toBe(409);
    expect(response.request().postDataJSON().draft_revision).toBe(before.revision);
    await expect(editor.getByRole("alert")).toContainText("已被其他操作修改");
    await expect(editor.getByLabel("整次最多调用", { exact: true })).toHaveValue("4");
    expect(await draft(request)).toEqual(committed);
    await editor.getByRole("button", { name: "取消", exact: true }).click();
  } finally {
    release();
    await page.unroute(pattern);
  }
});

test('保存确认后列表仍在加载时重开使用最新协议，晚到结果不回退',async({page,request})=>{
 const name='ui-saved-protocol-snapshot';
 const ch=await channel(request,'保存快照渠道',['openai_chat','openai_responses','anthropic_messages','gemini']);
 const id=await model(request,ch,name);await login(page);
 const row=page.locator('.model-summary-table tbody tr').filter({hasText:name});await expect(row).toBeVisible();
 await expect(page.locator('.model-toolbar-right').getByRole('button',{name:'刷新',exact:true})).toBeEnabled();
 let release!:()=>void,observed!:()=>void;const gate=new Promise<void>(r=>release=r),started=new Promise<void>(r=>observed=r);
 const pattern='**/api/admin/live/models?*';
 await page.route(pattern,async route=>{const response=await route.fetch();observed();await gate;await route.fulfill({response});});
 try{
  await page.locator('.model-toolbar-right').getByRole('button',{name:'刷新',exact:true}).click();await started;
  await row.getByRole('button',{name:'编辑',exact:true}).click();
  const editor=page.getByRole('dialog',{name:'编辑模型与报价',exact:true});
  await editor.getByRole('button',{name:'上游支持协议（可多选）',exact:true}).click();
  const menu=editor.getByRole('group',{name:'上游支持协议（可多选）',exact:true});
  for(const label of ['Responses','Claude Messages','Gemini'])await menu.getByLabel(label,{exact:true}).check();
  await editor.getByRole('button',{name:'上游支持协议（可多选）',exact:true}).press('Escape');
  await saveModelMapping(editor);await closeModelEditor(editor);
  const saved=await draft(request);expect(saved.config.models.find((m:any)=>m.id===id).protocols).toHaveLength(4);
  await row.getByRole('button',{name:'编辑',exact:true}).click();await expect(editor.locator('.model-protocol-count')).toHaveText('+2');
  release();await page.unrouteAll({behavior:'wait'});
  await expect(page.locator('.model-toolbar-right').getByRole('button',{name:'刷新',exact:true})).toBeEnabled();
  await closeModelEditor(editor);await row.getByRole('button',{name:'编辑',exact:true}).click();await expect(editor.locator('.model-protocol-count')).toHaveText('+2');
  await closeModelEditor(editor);expect(await draft(request)).toEqual(saved);
 }finally{release();await page.unrouteAll({behavior:'wait'});}
});
