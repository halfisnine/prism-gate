import {saveModelMapping,closeModelEditor} from "./model-editor-helpers";
import { createServer } from "node:http";
import { test, expect, type APIRequestContext } from "./isolated-service";

const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function live(request: APIRequestContext) {
  return (await (await request.get("/api/admin/live/draft", { headers })).json()).data;
}
async function write(request: APIRequestContext, path: string, data: unknown, method = "POST") {
  const response = await request.fetch(`/api/admin/live/${path}`, { headers, method, data });
  expect(response.status(), await response.text()).toBe(200);
  return (await response.json()).data;
}

test("渠道同名追加：首次未定价、公共配置保留、候选拨测不保存、重复跳过与409保留", async ({ page, request }, info) => {
  test.setTimeout(60000);
  const seen: string[] = [];
  const provider = createServer((req, res) => {
    if(req.method === "GET") {res.setHeader("Content-Type","application/json"); res.end(JSON.stringify({data:[{id:"target-b"},{id:"target-extra"}]}));return;}
    let raw = "";
    req.on("data", chunk => raw += chunk);
    req.on("end", () => {
      const body = JSON.parse(raw); seen.push(body.model);
      res.setHeader("Content-Type", "application/json");
      res.end(JSON.stringify({ model: body.model, choices: [{ message: { content: `merged:${body.model}` }, finish_reason: "stop" }] }));
    });
  });
  await new Promise<void>(resolve => provider.listen(0, "127.0.0.1", resolve));
  const address = provider.address(); if (!address || typeof address === "string") throw Error("listen");
  try {
    let d = await live(request);
    const channels: string[] = [];
    for (const name of ["append-ui-A", "append-ui-B"]) {
      d = await write(request, "channels", { draft_revision: d.revision, name, adapter: "newapi", base_url: `http://127.0.0.1:${address.port}`, enabled: true, protocols: ["openai_chat"], timeouts: {}, error_rules: [] });
      const id = d.config.channels.at(-1).id; channels.push(id);
      await write(request, "keys/import", { draft_revision: d.revision, channel_id: id, format: "single", content: `local-${name}` });
      d = await live(request);
    }
    await page.goto("/admin/#channels");
    await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
    await page.getByRole("button", { name: "登录", exact: true }).click();
    const card = (name: string) => page.locator("section.channel-group").filter({ hasText: name });
    const attach = async (channel: string) => {
      await card(channel).getByRole("button", { name: "挂载模型", exact: true }).click();
      return page.getByRole("dialog", { name: "新增模型映射", exact: true });
    };
    let editor = await attach("append-ui-A");
    await editor.getByRole("tab",{name:/^定价/}).click();
    await expect(editor.getByRole("switch", { name: "配置定价", exact: true })).not.toBeChecked();
    await editor.getByRole("tab",{name:/^目标映射/}).click();
    await editor.getByLabel("对外模型名称", { exact: true }).fill("append-ui-public");
    await editor.getByLabel("渠道1目标模型1", { exact: true }).fill("target-a");
    await saveModelMapping(editor);await closeModelEditor(editor);
    d = await live(request);
    const first = d.config.models.find((m: any) => m.public_name === "append-ui-public");
    expect(d.config.prices.some((p: any) => p.model_id === first.id)).toBe(false);
    // Establish first shared settings and a disabled target. A different last model guards candidate identity.
    const price = { billing_type: "token", input_usd_per_million: "1.25", output_usd_per_million: "5", cache_read_usd_per_million: null, cache_write_usd_per_million: null, usd_per_request: null, free_confirmed: false };
    const { id: _modelID, legacy_association_id:_legacy, pricing_mapping_fingerprint:_fingerprint, repricing_required:_review, ...firstInput } = first;
    d = await write(request, `models/${first.id}`, { ...firstInput, draft_revision: d.revision, display_name: "首次配置", channel_strategy: "weighted", pricing_enabled: true, price, channel_bindings: first.channel_bindings.map((b: any) => ({ ...b, weight: 7, routing_strategy: "priority", routes: [...b.routes, { target_route_id: "", downstream_name: "disabled-target", enabled: false, weight: 9 }] })) }, "PATCH");
    d = await write(request, "models", { draft_revision: d.revision, public_name: "append-unrelated-last", protocols: ["openai_chat"], channel_id: channels[0], routing_strategy: "round_robin", routes: [{ downstream_name: "wrong-last", weight: 1, enabled: true }] });
    const original = d.config.models.find((m: any) => m.id === first.id);
    // Reload the view so form + CAS snapshot include the concurrent setup writes.
    await page.reload();
    editor = await attach("append-ui-B");
    await editor.getByLabel("对外模型名称", { exact: true }).fill(first.public_name);
    await expect(editor.getByRole("status")).toContainText("将追加到已有模型");
    await expect(editor.getByRole("switch", { name: "配置定价", exact: true })).toHaveCount(0);
    await expect(editor).toContainText("保留已有定价");
    await editor.getByRole("button",{name:"添加目标模型",exact:true}).click();
    const beforeDiscovery=await live(request);
    await editor.getByRole("button",{name:"批量发现添加",exact:true}).click();
    const discovery=page.getByRole("dialog",{name:"下游模型发现",exact:true});
    await discovery.getByRole("button",{name:/拉取下游模型|刷新模型/}).click();
    await discovery.getByLabel("选择发现模型 target-b",{exact:true}).check();
    await discovery.getByRole("button",{name:"将所选加入目标路由",exact:true}).click();
    await expect(discovery).toHaveCount(0);
    await expect(editor.getByLabel("渠道1目标模型1",{exact:true})).toHaveValue("target-b");
    await expect(editor.getByLabel("渠道1目标模型2",{exact:true})).toHaveValue("");
    await editor.locator(".append-target-field").last().getByRole("button",{name:"移除",exact:true}).click();
    expect(await live(request)).toEqual(beforeDiscovery);
    expect(await editor.getByLabel("渠道1目标模型1",{exact:true}).evaluate(e=>e.getBoundingClientRect().height)).toBeLessThanOrEqual(32);
    await page.screenshot({ path: info.outputPath("append-desktop.png"), fullPage: true });
    const beforeProbe = await live(request);
    await editor.getByRole("button", { name: "测试本次编辑", exact: true }).click();
    const probe = page.getByRole("dialog", { name: "对外模型测试", exact: true });
    await probe.getByLabel("响应方式", { exact: true }).selectOption("json");
    await probe.getByRole("button", { name: "开始测试", exact: true }).click();
    await expect(probe.locator(".test-answer")).toContainText("merged:");
    expect(seen).toHaveLength(1); expect(["target-a", "target-b"]).toContain(seen[0]);
    expect(await live(request)).toEqual(beforeProbe);
    await probe.getByRole("button", { name: "关闭", exact: true }).click();
    await editor.getByRole("button", { name: "保存并生效", exact: true }).click();
    await expect(editor).toHaveCount(0);
    d = await live(request);
    let merged = d.config.models.find((m: any) => m.id === first.id);
    expect(d.config.models.filter((m: any) => m.public_name === first.public_name)).toHaveLength(1);
    expect({ ...merged, pricing_mapping_fingerprint:original.pricing_mapping_fingerprint, channel_bindings: original.channel_bindings }).toEqual(original);
    expect(merged.channel_bindings[0]).toEqual(original.channel_bindings[0]);
    expect(merged.channel_bindings[1]).toMatchObject({ channel_id: channels[1], weight: 1, routing_strategy: "round_robin", routes: [{ downstream_name: "target-b", weight: 1 }] });
    expect(d.config.prices).toEqual(beforeProbe.config.prices);
    // Same channel: priority stays intact, duplicate disabled target stays disabled, new target goes last.
    editor = await attach("append-ui-A");
    await editor.getByLabel("对外模型名称", { exact: true }).fill(first.public_name);
    await expect(editor).toContainText("保留原优先级");
    await editor.getByLabel("渠道1目标模型1", { exact: true }).fill("disabled-target");
    const duplicate = await live(request);
    await editor.getByRole("button", { name: "保存并生效", exact: true }).click(); await expect(editor).toHaveCount(0);
    expect(await live(request)).toEqual(duplicate);
    editor = await attach("append-ui-A");
    await editor.getByLabel("对外模型名称", { exact: true }).fill(first.public_name);
    await editor.getByLabel("渠道1目标模型1", { exact: true }).fill("target-last");
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await editor.evaluate(e => e.scrollWidth <= e.clientWidth)).toBe(true);
    await page.screenshot({ path: info.outputPath("append-mobile.png"), fullPage: true });
    await editor.getByRole("button", { name: "保存并生效", exact: true }).click(); await expect(editor).toHaveCount(0);
    d = await live(request); merged = d.config.models.find((m: any) => m.id === first.id);
    expect(merged.channel_bindings[0].routes.slice(0, 2)).toEqual(original.channel_bindings[0].routes);
    expect(merged.channel_bindings[0].routes[2]).toMatchObject({ downstream_name: "target-last", weight: 1 });
    // Real stale CAS: preserve input and do not partially append. Cancel remains write-free.
    editor = await attach("append-ui-A");
    await editor.getByLabel("对外模型名称", { exact: true }).fill(first.public_name);
    await editor.getByLabel("渠道1目标模型1", { exact: true }).fill("retained-on-conflict");
    const ch = d.config.channels.find((c: any) => c.id === channels[0]);
    await write(request, `channels/${ch.id}`, { name: "append-ui-A-concurrent", adapter: ch.adapter, base_url: ch.base_url, enabled: ch.enabled, protocols: ch.protocols, timeouts: ch.timeouts, error_rules: ch.error_rules, draft_revision: d.revision }, "PATCH");
    const concurrent = await live(request);
    await editor.getByRole("button", { name: "保存并生效", exact: true }).click();
    await expect(editor.getByRole("alert")).toBeVisible();
    await expect(editor.getByLabel("渠道1目标模型1", { exact: true })).toHaveValue("retained-on-conflict");
    expect(await live(request)).toEqual(concurrent);
    await editor.getByRole("button", { name: "取消", exact: true }).click();
    expect(await live(request)).toEqual(concurrent);
  } finally { await new Promise<void>((resolve, reject) => provider.close(e => e ? reject(e) : resolve())); }
});
