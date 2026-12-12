import {saveModelMapping,closeModelEditor} from "./model-editor-helpers";
import { createServer } from "node:http";
import { test, expect, type APIRequestContext } from "./isolated-service";
const admin = "foundation-test-admin-" + "a".repeat(32),
  headers = { Authorization: `Bearer ${admin}` };
async function read(r: APIRequestContext, p: string) {
  const response = await r.get("/api/admin/live/" + p, { headers });
  expect(response.status()).toBe(200);
  return (await response.json()).data;
}
async function write(
  r: APIRequestContext,
  p: string,
  data: unknown,
  method = "POST",
) {
  const response = await r.fetch("/api/admin/live/" + p, { headers, method, data });
  expect(response.status(), await response.text()).toBe(200);
  return (await response.json()).data;
}
test("三图视觉基线：模型摘要、宽弹窗及渠道拓扑，真实别名保存与移动布局", async ({
  page,
  request,
}, info) => {
  test.setTimeout(60000);
  let d = await read(request, "draft");
  const ids: string[] = [];
  for (const name of ["newapi", "kiro2cc", "anthropic-direct", "azure-relay"]) {
    d = await write(request, "channels", {
      draft_revision: d.revision,
      name,
      adapter: "newapi",
      base_url: `https://${name}.example.test/v1`,
      enabled: true,
      protocols: ["openai_chat", "openai_responses"],
      timeouts: {},
      error_rules: [],
    });
    ids.push(d.config.channels.at(-1).id);
    await write(request, "keys/import", {
      draft_revision: d.revision,
      channel_id: ids.at(-1),
      format: "lines",
      content: `reference-${name}-key-1\nreference-${name}-key-2`,
    });
    d = await read(request, "draft");
  }
  for (const [public_name, display_name] of [
    ["reference-gpt-4o", "GPT-4o 旗舰（智能聚合）"],
    ["reference-gpt-4o-mini", "轻量高效模型"],
  ]) {
    d = await write(request, "models", {
      draft_revision: d.revision,
      public_name,
      display_name,
      protocols: ["openai_chat", "openai_responses"],
      channel_strategy: "weighted",
      channel_bindings: ids
        .slice(0, public_name === "reference-gpt-4o" ? 2 : 1)
        .map((channel_id, i) => ({
          association_id: "",
          channel_id,
          enabled: true,
          weight: i === 0 ? 70 : 30,
          routing_strategy: "weighted",
          routes: (i === 0
            ? [public_name + "-2024-08-06", public_name + "-latest"]
            : [public_name + "-direct"]
          ).map((downstream_name, j) => ({
            target_route_id: "",
            downstream_name,
            enabled: true,
            weight: j === 0 ? 3 : 1,
          })),
        })),
      price: {
        billing_type: "token",
        input_usd_per_million: "2.5",
        output_usd_per_million: "10",
        cache_read_usd_per_million: "0.25",
        cache_write_usd_per_million: "2.5",
      },
    });
  }
  await page.setViewportSize({ width: 2270, height: 1136 });
  await page.goto("/admin/#models");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByLabel("搜索模型", { exact: true }).fill("reference-gpt-4o");
  await expect(
    page
      .locator(".model-summary-table tbody tr")
      .filter({ hasText: "GPT-4o 旗舰" }),
  ).toBeVisible();
  await page.evaluate(() =>
    Promise.all([
      document.fonts.load("13px PrismInter"),
      document.fonts.load("13px PrismMono"),
    ]),
  );
  const capture = async (name: string) => {
    const dialog = page.getByRole("dialog", { name: "编辑模型与报价" });
    const target = (await dialog.isVisible()) ? dialog : page;
    await page.evaluate(() => window.scrollTo(0, 0));
    await target.screenshot({
      path: info.outputPath(name + ".png"),
      animations: "disabled",
    });
  };
  const row = page
    .locator(".model-summary-table tbody tr")
    .filter({ hasText: "GPT-4o 旗舰" });
  await expect(row.locator(".model-topology-chip").first()).toContainText(
    "70.0%",
  );
  await expect(
    row.getByRole("button", { name: "编辑报价 reference-gpt-4o", exact: true }),
  ).toContainText("输入 2.5 / 输出 10 美元/百万 Token");
  await capture("01-public-models-desktop");
  await row.getByRole("button", { name: "编辑", exact: true }).click();
  const editor = page.getByRole("dialog", { name: "编辑模型与报价" });
  await expect(editor.getByLabel("显示友好别名")).toHaveValue(
    "GPT-4o 旗舰（智能聚合）",
  );
  await expect(editor.locator(".binding-card")).toHaveCount(2);
  await expect(editor.getByRole("note")).toContainText("previous_response_id");
  await expect(editor.locator(".dialog-heading h2")).toHaveCSS("font-size", "18px");
  await expect(editor.locator(":scope > .dialog-body")).toHaveCSS("padding", "14px 20px");
  for (const label of ["对外模型名称", "显示友好别名"]) {
    expect((await editor.getByLabel(label, { exact: true }).boundingBox())!.height).toBeLessThanOrEqual(34);
  }
  expect((await editor.locator(".model-protocol-trigger").boundingBox())!.height).toBe(34);
  const firstCard = editor.locator(".binding-card").first();
  await firstCard.screenshot({path:info.outputPath("composer-card-density.png")});
  const cardLayout = await firstCard.evaluate(el => [...el.children].map(n => ({class:n.className,height:n.getBoundingClientRect().height})));
  expect((await firstCard.boundingBox())!.height, JSON.stringify(cardLayout)).toBeLessThanOrEqual(270);
  for (const row of await firstCard.locator(".binding-target-table tbody tr").all()) {
    expect((await row.boundingBox())!.height).toBeLessThanOrEqual(40);
  }
  for (const button of await firstCard.locator(".binding-add-actions button").all()) {
    expect((await button.boundingBox())!.height).toBe(30);
  }
  expect((await editor.getByRole("button", { name: "关联另一个渠道", exact: true }).boundingBox())!.height).toBeLessThanOrEqual(34);
  expect((await editor.locator("#model-mapping-panel > .dialog-footer").boundingBox())!.height).toBeLessThanOrEqual(50);
  const centers = await firstCard.locator(".binding-card-head > *").evaluateAll(nodes => nodes.map(n => { const r=n.getBoundingClientRect(); return r.y + r.height/2; }));
  expect(Math.max(...centers) - Math.min(...centers)).toBeLessThanOrEqual(1);
  await editor.getByRole("tab",{name:/^定价/}).click();
  const billing = editor.locator(".composer-billing-type");
  const labelBox = (await billing.locator("span").boundingBox())!;
  const selectBox = (await billing.locator("select").boundingBox())!;
  expect(selectBox.x - labelBox.x - labelBox.width).toBeGreaterThanOrEqual(8);
  expect(Math.abs(selectBox.y + selectBox.height/2 - labelBox.y - labelBox.height/2)).toBeLessThanOrEqual(1);
  await editor.getByRole("tab",{name:/^目标映射/}).click();
  await capture("02-model-composer-desktop");
  await editor
    .getByRole("button", { name: "拨测 渠道1目标模型1", exact: true })
    .click();
  const keyChoice = page.getByRole("dialog", {
    name: "选择拨测 Key",
    exact: true,
  });
  await expect(keyChoice.locator(".target-probe-key")).toHaveCount(2);
  await keyChoice.locator(".target-probe-key").first().click();
  const probe = page.getByRole("dialog", { name: "Key 拨测", exact: true });
    await probe.getByLabel("响应方式", { exact: true }).selectOption("json");
  await expect(probe.getByLabel("拨测下游模型", { exact: true })).toHaveValue(
    "reference-gpt-4o-2024-08-06",
  );
  await probe.getByRole("button", { name: "关闭", exact: true }).click();
  await keyChoice.getByRole("button", { name: "取消", exact: true }).click();
  await expect(editor.getByLabel("显示友好别名")).toHaveValue(
    "GPT-4o 旗舰（智能聚合）",
  );
  await editor.getByLabel("显示友好别名").fill("GPT-4o 新别名");
  await editor.getByLabel("渠道关联权重1").fill("30");
  await expect(editor.locator(".binding-card").first()).toContainText("50.0%");
  await editor.getByLabel("渠道1路由1权重").fill("1");
  await expect(
    editor.locator(".binding-card").first().locator(".target-share").first(),
  ).toContainText("50.0%");
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  expect(await editor.evaluate(e => e.scrollWidth <= e.clientWidth)).toBe(true);
  await capture("04-model-composer-mobile");
  await firstCard.scrollIntoViewIfNeeded();
  expect(await firstCard.evaluate(e => e.scrollWidth <= e.clientWidth)).toBe(true);
  await capture("04b-model-channels-mobile");
  await saveModelMapping(editor);await closeModelEditor(editor);
  d = await read(request, "draft");
  const saved = d.config.models.find((m: any) => m.public_name === "reference-gpt-4o");
  expect(saved.display_name).toBe("GPT-4o 新别名");
  expect(saved.channel_bindings[0].weight).toBe(30);
  await page.setViewportSize({ width: 2270, height: 1136 });
  await page.getByRole("button", { name: /按渠道聚合巡检/ }).click();
  await capture("03-channels-desktop");
  const group = page
    .locator(".model-channel-groups .channel-group")
    .filter({ hasText: "newapi.example.test" });
  await expect(group.locator(".inspection-model-card")).toHaveCount(2);
  await expect(group.locator(".inspection-channel-detail")).not.toBeVisible();
  const toggle = group.getByRole("button", { name: "展开模型渠道 newapi", exact: true });
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(toggle.locator("svg")).toHaveCSS("transform", "none");
  await toggle.click();
  await expect(group.locator(".inspection-channel-detail")).toBeVisible();
  await toggle.click();
  await expect(group.locator(".inspection-channel-detail")).not.toBeVisible();
  await toggle.click();
  await expect(group.locator(".inspection-channel-detail")).toBeVisible();
  await group
    .getByRole("button", { name: "编排渠道 newapi", exact: true })
    .click();
  const picker = page.getByRole("dialog", { name: "选择要编排的对外模型" });
  await picker.getByRole("button", { name: "reference-gpt-4o", exact: true }).click();
  await expect(editor.getByLabel("显示友好别名")).toHaveValue("GPT-4o 新别名");
  await editor.getByRole("button", { name: "取消", exact: true }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await capture("05-channels-mobile");
  await page.getByRole("button", { name: /按对外模型透视/ }).click();
  await capture("06-public-models-mobile");
  await expect(page.locator(".model-design-banner").getByRole("button", { name: "下游模型发现", exact: true })).toHaveCount(0);
});

test("模型编排目标拨测：明确选Key、真实结果、失败不改状态及外层输入保留", async ({
  page,
  request,
}) => {
  let calls = 0, discoveries = 0,
    failure = false;
  const seen: string[] = [];
  const server = createServer((req, res) => {
    if (req.method === "GET") {
      discoveries++;
      res.setHeader("Content-Type", "application/json");
      res.end(JSON.stringify({data:[{id:"saved-target"}]}));
      return;
    }
    calls++;
    let body = "";
    req.on("data", (c) => (body += c));
    req.on("end", () => {
      seen.push(JSON.parse(body).model);
      res.setHeader("Content-Type", "application/json");
      if (failure) {
        res.writeHead(429);
        res.end('{"error":{"message":"explicit-probe-limit"}}');
      } else res.end('{"choices":[{"message":{"content":"OK"}}]}');
    });
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  const address = server.address();
  if (!address || typeof address === "string") throw Error("listen");
  try {
    let d = await read(request, "draft");
    d = await write(request, "channels", {
      draft_revision: d.revision,
      name: "target-probe",
      adapter: "newapi",
      base_url: `http://127.0.0.1:${address.port}`,
      enabled: true,
      protocols: ["openai_chat"],
      timeouts: {},
      error_rules: [],
    });
    const ch = d.config.channels.at(-1).id;
    await write(request, "keys/import", {
      draft_revision: d.revision,
      channel_id: ch,
      format: "single",
      content: "target-probe-fixture",
    });
    d = await read(request, "draft");
    await write(request, "models", {
      draft_revision: d.revision,
      public_name: "probe-model",
      price: {billing_type: "token", input_usd_per_million: "1", output_usd_per_million: "2"},
      channel_id: ch,
      protocols: ["openai_chat"],
      routing_strategy: "round_robin",
      routes: [
        {
          target_route_id: "",
          downstream_name: "saved-target",
          enabled: true,
          weight: 1,
        },
      ],
    });
    const before = await read(request, "draft"),
      keyBefore = await read(request, `keys?channel_id=${ch}`);
    await page.goto("/admin/#models");
    await page.getByLabel("管理员 Key").fill(admin);
    await page.getByRole("button", { name: "登录", exact: true }).click();
    await page.getByLabel("搜索模型", { exact: true }).fill("probe-model");
    await page
      .locator(".model-summary-table tbody tr")
      .filter({ hasText: "probe-model" })
      .getByRole("button", { name: "编辑", exact: true })
      .click();
    const editor = page.getByRole("dialog", {
      name: "编辑模型与报价",
      exact: true,
    });
    await editor
      .getByLabel("渠道1目标模型1", { exact: true })
      .fill("unsaved-probe-target");
    await editor
      .getByRole("button", { name: "拨测 渠道1目标模型1", exact: true })
      .click();
    const choice = page.getByRole("dialog", {
      name: "选择拨测 Key",
      exact: true,
    });
    await choice.locator(".target-probe-key").first().click();
    const probe = page.getByRole("dialog", { name: "Key 拨测", exact: true });
    await probe.getByLabel("响应方式", { exact: true }).selectOption("json");
    await expect(probe.getByLabel("拨测下游模型", { exact: true })).toHaveValue(
      "unsaved-probe-target",
    );
    await expect.poll(() => discoveries).toBe(1);
    expect(calls).toBe(0);
    await probe.getByRole("button", { name: "开始拨测", exact: true }).click();
    await expect(probe.getByLabel("拨测结果")).toContainText("拨测成功");
    failure = true;
    await probe.getByRole("button", { name: "新对话", exact: true }).click();
    await probe.getByLabel("测试内容", {exact:true}).fill("再次测试");
    await probe.getByRole("button", { name: "开始拨测", exact: true }).click();
    await expect(probe.getByLabel("拨测结果")).toContainText(
      "explicit-probe-limit",
    );
    expect(calls).toBe(2);
    expect(seen).toEqual(["unsaved-probe-target", "unsaved-probe-target"]);
    await probe.getByRole("button", { name: "关闭", exact: true }).click();
    await choice.getByRole("button", { name: "取消", exact: true }).click();
    await expect(
      editor.getByLabel("渠道1目标模型1", { exact: true }),
    ).toHaveValue("unsaved-probe-target");
    page.once("dialog",d=>d.accept());await editor.getByRole("button", { name: "取消", exact: true }).click();
    expect((await read(request, "draft")).revision).toBe(before.revision);
    const keyAfter = await read(request, `keys?channel_id=${ch}`);
    expect(
      keyAfter.items.map((k: any) => [k.enabled, k.state_revision]),
    ).toEqual(keyBefore.items.map((k: any) => [k.enabled, k.state_revision]));
  } finally {
    await new Promise<void>((r, j) => server.close((e) => (e ? j(e) : r())));
  }
});
