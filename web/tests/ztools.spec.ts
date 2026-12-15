import { saveModelMapping, saveModelPricing, closeModelEditor } from './model-editor-helpers';
import {
  test,
  expect,
  type APIRequestContext,
  type Page,
} from "./isolated-service";
import { createServer } from "node:http";
const admin = "foundation-test-admin-" + "a".repeat(32),
  headers = { Authorization: `Bearer ${admin}` };
async function read(request: APIRequestContext, path: string) {
  return (await (await request.get(`/api/admin/live/${path}`, { headers })).json())
    .data;
}
async function post(request: APIRequestContext, path: string, data: unknown) {
  const r = await request.post(`/api/admin/live/${path}`, { headers, data });
  expect(r.status()).toBe(200);
  return (await r.json()).data;
}
async function login(page: Page, section: string) {
  await page.goto(`/admin/#${section}`);
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
}
test("真实模型发现选择、失败手填、冲突保留及活动同步预览", async ({
  page,
  request,
}, info) => {
  let fail = false,
    calls = 0;
  const server = createServer((req, res) => {
    calls++;
    req.resume();
    req.on("end", () => {
      res.setHeader("content-type", "application/json");
      if (fail) {
        res.writeHead(404);
        res.end('{"error":"no discovery"}');
      } else {
        res.end(
          JSON.stringify({
            data: ["discover-a", "discover-b"].map((id) => ({
              id,
              supported_endpoint_types: ["openai"],
            })),
          }),
        );
      }
    });
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  const a = server.address();
  if (!a || typeof a === "string") throw Error("listen");
  try {
    let d = await read(request, "draft");
    let runtime = await read(request, "runtime");

    d = await post(request, "channels", {
      draft_revision: d.revision,
      name: "模型发现测试",
      adapter: "newapi",
      base_url: `http://127.0.0.1:${a.port}`,
      enabled: true,
      protocols: ["openai_chat"],
      timeouts: {},
      error_rules: [],
    });
    const ch = d.config.channels.at(-1).id;
    await post(request, "keys/import", {
      draft_revision: d.revision,
      channel_id: ch,
      format: "single",
      content: "tools-browser-key",
    });
    await login(page, "models");
    const before = await read(request, "draft");
    await page.getByRole("button", { name: /按渠道聚合巡检/ }).click();
    await page.getByRole("button", { name: `发现渠道模型 ${d.config.channels.at(-1).name}`, exact: true }).click();
    const discovery = page.getByRole("dialog", { name: "下游模型发现" });
    expect(calls).toBe(0);
    await discovery.getByRole("button", { name: /拉取下游模型|刷新模型/ }).click();
    await discovery
      .getByLabel("选择发现模型 discover-a", { exact: true })
      .check();
    await expect(discovery.getByLabel("所选发现模型名")).toHaveValue(
      "discover-a",
    );
    expect((await read(request, "draft")).revision).toBe(before.revision);
    await discovery.getByRole("button", { name: "关闭", exact: true }).click();
    await page.getByRole("button", { name: /按对外模型透视/ }).click();
    await page.getByRole("link", { name: "模型与报价", exact: true }).click();
    await page.getByRole("button", { name: "新增模型", exact: true }).click();
    let editor = page.locator(".model-composer-dialog");
    await editor
      .getByLabel("对外模型名称", { exact: true })
      .fill("tools-public");
    await editor.getByLabel("绑定渠道1", { exact: true }).selectOption(ch);
    await editor.getByRole("button", { name: "批量发现添加" }).click();
    await discovery.getByRole("button", { name: /拉取下游模型|刷新模型/ }).click();
    for (const name of ["discover-a", "discover-b"])
      await discovery
        .getByLabel(`选择发现模型 ${name}`, { exact: true })
        .check();
    await discovery.getByRole("button", { name: "将所选加入目标路由" }).click();
    await expect(
      editor.getByLabel("渠道1目标模型1", { exact: true }),
    ).toHaveValue("discover-a");
    await expect(
      editor.getByLabel("渠道1目标模型2", { exact: true }),
    ).toHaveValue("discover-b");
    await saveModelMapping(editor);
    await editor.getByRole("tab", {name:/^定价/}).click();
    await editor.getByRole("switch", { name: "配置定价", exact: true }).check();
    for (const [field, value] of [
      ["输入", "2"],
      ["输出", "10"],
      ["缓存读", "0.2"],
      ["缓存写·普通", "2.5"],
    ]) {
      if (field === "缓存读" || field === "缓存写·普通")
        await editor.getByLabel("添加报价项", {exact: true})
          .selectOption(field === "缓存读" ? "cache_read" : "cache_write");
      await editor.getByLabel(`模型${field}报价`, { exact: true }).fill(value);
    }
    await saveModelPricing(editor);
    await closeModelEditor(editor);
    d = await read(request, "draft");
    expect(
      d.config.models
        .find((m: any) => m.public_name === "tools-public")
        .channel_bindings[0].routes.map((r: any) => r.downstream_name),
    ).toEqual(["discover-a", "discover-b"]);
    const price = d.config.prices.find(
      (p: any) => p.model_id === d.config.models.at(-1).id,
    );
    expect(price).toMatchObject({
      input_usd_per_million: "2",
      output_usd_per_million: "10",
      cache_read_usd_per_million: "0.2",
      cache_write_usd_per_million: "2.5",
    });

    // New editor loads fresh draft; failed discovery leaves manual entry and prices intact.
    async function refreshModels() {
      await Promise.all([
        page.waitForResponse(
          (r) => r.url().includes("/api/admin/live/models?") && r.status() === 200,
        ),
        page.getByRole("button", { name: "刷新", exact: true }).click(),
      ]);
    }
    await refreshModels();
    const modelRow = page
      .locator(".pricing-workbench-table tbody tr")
      .filter({ hasText: "tools-public" });
    await modelRow.getByRole("button", { name: "编辑", exact: true }).click();
    const edit = page.getByRole("dialog", { name: "编辑模型与报价" });
    fail = true;
    await edit.getByRole("button", { name: "批量发现添加" }).click();
    await discovery.getByRole("button", { name: /拉取下游模型|刷新模型/ }).click();
    await expect(discovery.getByRole("alert")).toContainText("手工填写");
    await discovery.getByRole("button", { name: "关闭", exact: true }).click();
    await edit
      .getByLabel("渠道1目标模型1", { exact: true })
      .fill("manual-after-failure");
    // Change revision outside the page; discovery and save expose 409 without losing inputs.
    d = await read(request, "draft");
    const changed = await request.patch("/api/admin/live/draft", {
      headers,
      data: { draft_revision: d.revision, settings: {...d.config.settings,timeouts:{...d.config.settings.timeouts,total_seconds:d.config.settings.timeouts.total_seconds+1}} },
    });
    expect(changed.status()).toBe(200);
    await edit.getByRole("button", { name: "批量发现添加" }).click();
    await discovery.getByRole("button", { name: /拉取下游模型|刷新模型/ }).click();
    await expect(discovery.getByRole("alert")).toContainText("配置已被修改");
    await discovery.getByRole("button", { name: "关闭", exact: true }).click();
    await edit.getByRole("button", { name: "保存并生效" }).click();
    await expect(edit.getByRole("alert")).toContainText("生效配置已被其他操作修改");
    await expect(
      edit.getByLabel("渠道1目标模型1", { exact: true }),
    ).toHaveValue("manual-after-failure");
    page.once("dialog", d=>d.accept());
    await edit.getByRole("button", { name: "取消", exact: true }).click();
    await refreshModels();
    await modelRow.getByRole("button", { name: "编辑", exact: true }).click();
    await edit
      .getByLabel("渠道1目标模型1", { exact: true })
      .fill("manual-after-failure");
    await saveModelMapping(edit);
    await closeModelEditor(edit);
    expect(
      (await read(request, "draft")).config.prices.find(
        (p: any) => p.model_id === price.model_id,
      ),
    ).toEqual(price);
    await refreshModels();
    // Saving also schedules a debounced list refresh. Let it settle before opening another tool.
    await page.waitForLoadState("networkidle");
    await page.getByRole("button", { name: "报价同步预览", exact: true }).click();
    const preview = page.getByRole("dialog", { name: "报价同步预览" });
    await expect(preview).toContainText("tools-public");
    await expect(preview).toContainText('"billing_mode": "tiered_expr"');
    await expect(preview).toContainText("p * 2 + c * 10");
    await expect(preview).not.toContainText("manual-after-failure");
    await expect(preview).not.toContainText("discover-a");
    await page.screenshot({
      path: info.outputPath("catalog-desktop.png"),
      fullPage: true,
    });
    await page.setViewportSize({ width: 390, height: 844 });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(390);
    await page.screenshot({
      path: info.outputPath("catalog-mobile.png"),
      fullPage: true,
    });
  } finally {
    await new Promise<void>((resolve, reject) =>
      server.close((e) => (e ? reject(e) : resolve())),
    );
  }
});
test("显式Key拨测读取真实成功与错误且停用状态不变", async ({
  page,
  request,
}, info) => {
  let fail = false,
    calls = 0;
  const server = createServer((req, res) => {
    if (req.method === "GET") { res.setHeader("content-type", "application/json"); res.end('{"data":[{"id":"test-model"}]}'); return; }
    calls++;
    let body = "";
    req.on("data", (c) => (body += c));
    req.on("end", () => {
      expect(JSON.parse(body).max_tokens).toBe(64);
      res.setHeader("content-type", "application/json");
      if (fail) {
        res.writeHead(403);
        res.end(
          JSON.stringify({
            error: {
              message:
                "browser-probe-error " +
                "x".repeat(6000) +
                " end-of-original-error",
              type: "provider_error",
            },
          }),
        );
      } else res.end('{"choices":[{"message":{"content":"OK"}}]}');
    });
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  const a = server.address();
  if (!a || typeof a === "string") throw Error("listen");
  try {
    let d = await read(request, "draft");
    d = await post(request, "channels", {
      draft_revision: d.revision,
      name: "拨测测试渠道",
      adapter: "newapi",
      base_url: `http://127.0.0.1:${a.port}`,
      enabled: true,
      protocols: ["openai_chat"],
      timeouts: {},
      error_rules: [],
    });
    const ch = d.config.channels.at(-1).id;
    await post(request, "keys/import", {
      draft_revision: d.revision,
      channel_id: ch,
      format: "single",
      content: "probe-browser-key",
    });
    let keys = (await read(request, `keys?channel_id=${ch}`)).items;
    const id = keys[0].id;
    await post(request, "keys/state", {
      enabled: false,
      items: [{ key_id: id, expected_revision: keys[0].state_revision }],
    });
    await login(page, "keys");
    const row = page
      .locator(".key-card-list > .key-card")
      .filter({ hasText: "拨测测试渠道" });
    await row.getByRole("button", { name: /^拨测 / }).click();
    const probe = page.getByRole("dialog", { name: "Key 拨测" });
    await probe.getByLabel("响应方式", { exact: true }).selectOption("json");
    expect(calls).toBe(0);
    await probe.getByLabel("拨测下游模型", { exact: true }).fill("test-model");
    await probe.getByLabel("响应方式", { exact: true }).selectOption("json");
    await probe.getByRole("button", { name: "开始拨测" }).click();
    await expect(probe.getByLabel("拨测结果")).toContainText("拨测成功");
    fail = true;
    await probe.getByRole("button", { name: "新对话", exact: true }).click();
    await probe.getByLabel("测试内容", {exact:true}).fill("再次测试");
    await probe.getByRole("button", { name: "开始拨测" }).click();
    await expect(probe.getByLabel("拨测结果")).toContainText(
      "browser-probe-error",
    );
    await expect(probe.getByLabel("拨测结果")).toContainText("HTTP 403");
    await expect(probe.locator("pre.log-code").first()).toContainText(
      "end-of-original-error",
    );
    expect(await probe.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
      true,
    );
    expect(
      await probe
        .locator(".dialog-body")
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
    ).toBe(true);
    expect(
      await probe
        .locator("pre.log-code").first()
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
    ).toBe(true);
    const controlHeights = await probe
      .locator(".form-grid input, .form-grid select, .dialog-footer button")
      .evaluateAll((nodes) =>
        nodes.map((el) => el.getBoundingClientRect().height),
      );
    expect(controlHeights).toEqual([34, 34, 32]);
    expect(calls).toBe(2);
    keys = (await read(request, `keys?channel_id=${ch}`)).items;
    expect(keys[0].enabled).toBe(false);
    await page.screenshot({
      path: info.outputPath("probe-desktop.png"),
      fullPage: true,
    });
    await page.setViewportSize({ width: 390, height: 844 });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(390);
    expect(await probe.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
      true,
    );
    expect(
      await probe
        .locator(".dialog-body")
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
    ).toBe(true);
    expect(
      await probe
        .locator("pre.log-code").first()
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
    ).toBe(true);
    await page.screenshot({
      path: info.outputPath("probe-mobile.png"),
      fullPage: true,
    });
  } finally {
    await new Promise<void>((resolve, reject) =>
      server.close((e) => (e ? reject(e) : resolve())),
    );
  }
});
