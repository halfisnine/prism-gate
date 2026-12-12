import { test, expect, type APIRequestContext } from "./isolated-service";
import {saveModelMapping, saveModelPricing, closeModelEditor} from "./model-editor-helpers";
import { createServer } from "node:http";
const admin = "foundation-test-admin-" + "a".repeat(32), headers = { Authorization: `Bearer ${admin}` };
async function read(r: APIRequestContext, path: string) { const response = await r.get(`/api/admin/${path}`, { headers }); expect(response.status()).toBe(200); return (await response.json()).data; }
async function write(r: APIRequestContext, path: string, data: unknown, method = "POST") { const response = await r.fetch(`/api/admin/${path}`, { method, headers, data }); expect(response.status(), `${path}: ${await response.text()}`).toBe(200); return (await response.json()).data; }
test("保存即生效、编辑内容拨测、旧草稿隔离、中文变更与恢复、390px", async ({ page, request }, info) => {
  test.setTimeout(90000);
  const seen: string[] = [];
  const provider = createServer((req, res) => { if (req.method === "GET") {res.setHeader("Content-Type", "application/json"); res.end(JSON.stringify({data:[{id:"saved-target"}]})); return;} let body = ""; req.on("data", c => body += c); req.on("end", () => { seen.push(body); res.setHeader("Content-Type", "application/json"); res.end(JSON.stringify({ choices: [{ message: { content: "本地测试回答" }, finish_reason: "stop" }], usage: { prompt_tokens: 3, completion_tokens: 4 } })); }); });
  await new Promise<void>(r => provider.listen(0, "127.0.0.1", r)); const address = provider.address(); if (!address || typeof address === "string") throw Error("listen");
  try {
    let d = await read(request, "live/draft");
    d = await write(request, "live/channels", { draft_revision: d.revision, name: "即刻生效测试渠道", adapter: "newapi", base_url: `http://127.0.0.1:${address.port}`, enabled: true, protocols: ["openai_chat"], timeouts: {}, error_rules: [] });
    const ch = d.config.channels.at(-1).id;
    await write(request, "live/keys/import", { draft_revision: d.revision, channel_id: ch, format: "single", content: "live-ui-local-only-key" }); d = await read(request, "live/draft");
    d = await write(request, "live/models", { draft_revision: d.revision, public_name: "live-ui-model", protocols: ["openai_chat"], channel_bindings: [{ association_id: "", channel_id: ch, enabled: true, weight: 1, routing_strategy: "round_robin", routes: [{ target_route_id: "", downstream_name: "saved-target", enabled: true, weight: 1 }] }], channel_strategy: "round_robin", price: { currency: "CNY", billing_type: "token", input_usd_per_million: "1", output_usd_per_million: "2", cache_read_usd_per_million: null, cache_write_usd_per_million: null, usd_per_request: null, free_confirmed: false } });
    const model = d.config.models.at(-1), initialVersion = d.revision;
    // Preserve a real legacy edit; the formal app must keep reading active data.
    const legacy = await read(request, "draft");
    await write(request, "channels/" + ch, { draft_revision: legacy.revision, name: "旧草稿不得上线", adapter: "newapi", base_url: `http://127.0.0.1:${address.port}`, enabled: true, protocols: ["openai_chat"], timeouts: {}, error_rules: [] }, "PATCH");
    const pendingBefore = await read(request, "draft");
    await page.goto("/admin/#models"); await page.getByLabel("管理员 Key", { exact: true }).fill(admin); await page.getByRole("button", { name: "登录", exact: true }).click();
    await expect(page.getByRole("link", { name: "配置变更记录", exact: true })).toBeVisible(); await expect(page.getByRole("link", { name: "草稿与发布", exact: true })).toHaveCount(0);
    await page.getByLabel("搜索模型", { exact: true }).fill("live-ui-model"); await page.getByRole("button", { name: "编辑", exact: true }).click();
    const editor = page.getByRole("dialog", { name: "编辑模型与报价", exact: true });
    await editor.getByLabel("渠道1目标模型1", { exact: true }).fill("unsaved-candidate-target");
    await editor.getByRole("button", { name: "测试本次编辑", exact: true }).click();
    const probe = page.getByRole("dialog", { name: "对外模型测试", exact: true });
    await probe.getByLabel("响应方式", { exact: true }).selectOption("json");
    await expect(probe).toContainText("测试本次编辑内容"); expect(seen).toHaveLength(0);
    await probe.getByRole("button", { name: "开始测试", exact: true }).click(); await expect(probe.locator(".test-answer")).toContainText("本地测试回答");
    expect(JSON.parse(seen[0]).model).toBe("unsaved-candidate-target"); expect((await read(request, "live/draft")).revision).toBe(initialVersion);
    await expect(probe.getByLabel("拨测结果")).toContainText("本次编辑");
    await probe.getByRole("button", { name: "查看请求详情", exact: true }).click(); const log = page.getByRole("dialog", { name: "请求详情", exact: true }); await expect(log).toContainText("本次编辑"); await log.getByRole("button", { name: "关闭弹窗", exact: true }).click();
    await probe.getByRole("button", { name: "关闭", exact: true }).click();
    // Pricing validation preserves both tabs. Each save commits only its own tab.
    await editor.getByRole('tab', {name:/^定价/}).click();
    await editor.getByLabel('模型输入报价', {exact:true}).fill('');
    await editor.getByRole('button', {name:'保存定价并生效',exact:true}).click();
    await expect(editor.getByRole('alert')).toBeVisible();
    expect((await read(request, 'live/draft')).revision).toBe(initialVersion);
    await editor.getByLabel('模型输入报价', {exact:true}).fill('3');
    await editor.getByRole('tab', {name:/^目标映射/}).click();
    await expect(editor.getByLabel('渠道1目标模型1',{exact:true})).toHaveValue('unsaved-candidate-target');
    await saveModelMapping(editor);
    const mapped = await read(request, 'live/draft'), mappingVersion = mapped.revision;
    expect(mappingVersion).toBeGreaterThan(initialVersion);
    expect(mapped.config.models.find((m:any)=>m.id===model.id).channel_bindings[0].routes[0].downstream_name).toBe('unsaved-candidate-target');
    expect(mapped.config.prices.find((p:any)=>p.model_id===model.id).input_usd_per_million).toBe('1');
    await saveModelPricing(editor); await closeModelEditor(editor);
    d = await read(request, 'live/draft');
    expect(d.revision).toBeGreaterThan(mappingVersion);
    expect(d.config.prices.find((p:any)=>p.model_id===model.id).input_usd_per_million).toBe('3');
    const {reference_pricing: savedReference, ...pricedMapping}=d.config.models.find((m:any)=>m.id===model.id);
    expect(pricedMapping).toEqual(mapped.config.models.find((m:any)=>m.id===model.id));
    expect(savedReference).toEqual({billing_type:'token',multiplier:'1',targets:mapped.config.models.find((m:any)=>m.id===model.id).channel_bindings.flatMap((b:any)=>b.routes.map((r:any)=>({association_id:b.association_id,target_id:r.target_route_id,enabled:false,weight:'1'})))});
    expect(d.config.channels.find((c:any)=>c.id===ch).name).toBe('即刻生效测试渠道');
    expect((await read(request, 'draft')).config).toEqual(pendingBefore.config);
    await page.getByRole("button", { name: "测试模型 live-ui-model", exact: true }).click(); await expect(probe).toContainText("测试当前生效配置"); await probe.getByLabel("响应方式", {exact:true}).selectOption("json"); await probe.getByRole("button", { name: "开始测试", exact: true }).click(); await expect(probe.locator(".test-answer")).toContainText("本地测试回答"); expect(JSON.parse(seen[1]).model).toBe("unsaved-candidate-target"); await probe.getByRole("button", { name: "关闭", exact: true }).click();
    await page.getByRole("link", { name: "配置变更记录", exact: true }).click(); await expect(page.getByRole("heading", { name: "配置变更记录", exact: true }).first()).toBeVisible(); await expect(page.locator(".history-legacy")).toContainText("旧的未发布改动已保留"); await expect(page.locator(".release-table tbody tr").filter({hasText:`记录 v${mappingVersion} `})).toContainText("渠道与目标路由");
    await page.locator(".release-table tbody tr").first().getByRole("button", { name: "查看变更", exact: true }).click(); const detail = page.getByRole("dialog", { name: `配置变更 · v${d.revision}`, exact: true }); await expect(detail).toContainText("输入报价"); await expect(detail.locator(".config-preview")).not.toBeVisible();
    await page.screenshot({ path: info.outputPath("history-desktop.png") }); await page.setViewportSize({ width: 390, height: 844 }); expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390); await page.screenshot({ path: info.outputPath("history-mobile.png") }); await detail.getByRole("button", { name: "关闭", exact: true }).click(); await page.setViewportSize({ width: 1440, height: 1000 });
    const mappingRow=page.locator('.release-table tbody tr').filter({hasText:`记录 v${mappingVersion} `});
    await mappingRow.getByRole('button',{name:'查看变更',exact:true}).click();
    const mappingDetail=page.getByRole('dialog',{name:`配置变更 · v${mappingVersion}`,exact:true});
    await expect(mappingDetail).toContainText('unsaved-candidate-target');
    await mappingDetail.getByRole('button',{name:'关闭',exact:true}).click();
    const historyRow = page.locator(".release-table tbody tr").filter({ hasText: `记录 v${initialVersion} ` }); await historyRow.getByRole("button", { name: "恢复此配置", exact: true }).click(); const restore = page.getByRole("dialog", { name: "恢复历史配置", exact: true }); const restoring=page.waitForResponse(r=>r.url().endsWith("/history/restore")&&r.request().method()==="POST"); await restore.getByRole("button", { name: "确认恢复并生效", exact: true }).click(); const restored=await restoring; expect(restored.request().postDataJSON().expected_version).toBe(d.revision); expect(restored.status(), await restored.text()).toBe(200); await expect(restore).toHaveCount(0); d = await read(request, "live/draft"); expect(d.config.models.find((m: any) => m.id === model.id).channel_bindings[0].routes[0].downstream_name).toBe("saved-target"); expect((await read(request, "draft")).config).toEqual(pendingBefore.config);
  } finally { await new Promise<void>((resolve, reject) => provider.close(e => e ? reject(e) : resolve())); }
});

test("渠道未保存内容拨测、保存冲突保留输入及390px", async ({ page, request }, info) => {
  test.setTimeout(60000); const seen: string[] = [];
  const provider = createServer((req, res) => { let body = ""; req.on("data", c => body += c); req.on("end", () => { seen.push(String(req.headers["x-edit-test"])); res.setHeader("Content-Type", "application/json"); res.end(JSON.stringify({ choices: [{ message: { content: "渠道候选已验证" }, finish_reason: "stop" }] })); }); });
  await new Promise<void>(r => provider.listen(0, "127.0.0.1", r)); const address = provider.address(); if (!address || typeof address === "string") throw Error("listen");
  try {
    let d = await read(request, "live/draft"); d = await write(request, "live/channels", { draft_revision: d.revision, name: "渠道候选验证", adapter: "newapi", base_url: "http://127.0.0.1:1", enabled: true, protocols: ["openai_chat"], timeouts: {}, error_rules: [] }); const ch = d.config.channels.at(-1).id;
    await write(request, "live/keys/import", { draft_revision: d.revision, channel_id: ch, format: "single", content: "channel-candidate-local-only" }); d = await read(request, "live/draft"); const initial = d.revision;
    await page.goto("/admin/#channels"); await page.getByLabel("管理员 Key", { exact: true }).fill(admin); await page.getByRole("button", { name: "登录", exact: true }).click(); await page.getByLabel("搜索渠道", { exact: true }).fill("渠道候选验证"); await page.locator(".channel-group").filter({hasText:"渠道候选验证"}).getByRole("button", { name: "渠道设置", exact: true }).click();
    const editor = page.getByRole("dialog", { name: "渠道配置与凭据池", exact: true }); await editor.getByRole("button", { name: "基本配置", exact: true }).click(); await editor.getByLabel("Base URL", { exact: true }).fill(`http://127.0.0.1:${address.port}`); await editor.getByRole("button", { name: "请求头与 IP", exact: true }).click(); await editor.getByLabel("新增或覆盖请求头", { exact: true }).fill("X-Edit-Test: candidate-header");
    await editor.getByRole("button", { name: "测试本次编辑", exact: true }).click(); const choice = page.getByRole("dialog", { name: "选择拨测 Key", exact: true }); await choice.locator(".target-probe-key").first().click(); const probe = page.getByRole("dialog", { name: "Key 拨测", exact: true });
    await probe.getByLabel("响应方式", { exact: true }).selectOption("json"); await probe.getByLabel("拨测下游模型", { exact: true }).fill("local-target"); await probe.getByLabel("响应方式", {exact:true}).selectOption("json"); expect(seen).toHaveLength(0); await probe.getByRole("button", { name: "开始拨测", exact: true }).click(); await expect(probe.locator(".test-answer")).toContainText("渠道候选已验证"); expect(seen).toEqual(["candidate-header"]); expect((await read(request, "live/draft")).revision).toBe(initial); await expect(probe.getByLabel("拨测结果")).toContainText("本次编辑");
    await page.setViewportSize({ width: 390, height: 844 }); expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390); await page.screenshot({ path: info.outputPath("channel-candidate-mobile.png") }); await page.setViewportSize({ width: 1440, height: 1000 }); await probe.getByRole("button", { name: "关闭", exact: true }).click(); await choice.getByRole("button", { name: "取消", exact: true }).click();
    // Another administrator saves while this form remains open.
    const current = await read(request, "live/draft"), channel = current.config.channels.find((c: any) => c.id === ch);
    await write(request, `live/channels/${ch}`, { ...channel, id: undefined, route_identity_id: undefined, draft_revision: current.revision, name: "另一个管理员已保存", ip_rewrite: { enabled: false, headers: [], addresses: [] } }, "PATCH");
    await editor.getByRole("button", { name: "保存并生效", exact: true }).click(); await expect(editor.getByRole("alert")).toContainText("输入已保留"); await editor.getByRole("button", { name: "基本配置", exact: true }).click(); await expect(editor.getByLabel("Base URL", { exact: true })).toHaveValue(`http://127.0.0.1:${address.port}`); expect((await read(request, "live/draft")).config.channels.find((c: any) => c.id === ch).name).toBe("另一个管理员已保存");
  } finally { await new Promise<void>((resolve, reject) => provider.close(e => e ? reject(e) : resolve())); }
});
