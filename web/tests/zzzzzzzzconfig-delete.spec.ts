import {saveModelMapping,closeModelEditor} from "./model-editor-helpers";
import { test, expect, type APIRequestContext, type Page } from "./isolated-service";
// Each scenario gets its own service/database, including destructive cases.
const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function read(r: APIRequestContext, path = "live/draft") {
  const response = await r.get(`/api/admin/${path}`, { headers });
  expect(response.status()).toBe(200);
  return (await response.json()).data;
}
async function write(r: APIRequestContext, path: string, data: unknown, method = "POST", status = 200) {
  const response = await r.fetch(`/api/admin/${path}`, { headers, method, data });
  expect(response.status(), await response.text()).toBe(status);
  return (await response.json()).data;
}
async function setup(r: APIRequestContext, name: string, withModel = true, withKey = false) {
  let d = await read(r);
  d = await write(r, "live/channels", { draft_revision: d.revision, name, adapter: "newapi", base_url: "https://example.test", enabled: true, protocols: ["openai_chat"], timeouts: {}, error_rules: [] });
  const ch = d.config.channels.at(-1);
  let key: string | undefined, model: any;
  if (withKey) {
    const imported = await write(r, "live/keys/import", { draft_revision: d.revision, channel_id: ch.id, format: "single", content: `delete-test-secret-${name}` });
    key = imported.items[0].key_id;
    d = await read(r);
  }
  if (withModel) {
    d = await write(r, "live/models", { draft_revision: d.revision, public_name: `${name}-model`, channel_id: ch.id, protocols: ["openai_chat"], routing_strategy: "round_robin", routes: [{ target_route_id: "", downstream_name: "target", enabled: true, weight: 1 }], price: { billing_type: "token", input_usd_per_million: "1", output_usd_per_million: "2", cache_read_usd_per_million: null, cache_write_usd_per_million: null, usd_per_request: null, free_confirmed: false } });
    model = d.config.models.at(-1);
  }
  return { ch, model, key };
}
async function login(page: Page, section: string) {
  await page.goto(`/admin/#${section}`);
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
}

async function navigate(page: Page, section: "models" | "channels") {
  const menu = page.getByRole("button", { name: "打开导航", exact: true });
  if (await menu.isVisible()) await menu.click();
  await page.getByRole("link", { name: section === "models" ? "模型与报价" : "渠道管理", exact: true }).click();
  await expect(page.getByLabel(section === "models" ? "搜索模型" : "搜索渠道", { exact: true })).toBeVisible();
}

test("模型列表删除：取消无变更、未保存报价保护、并发冲突、立即生效与历史保留", async ({ page, request }, info) => {
  const { ch, model } = await setup(request, "delete-model");
  const before = await read(request), pendingBase = await read(request, "draft");
  await write(request, "channels", { draft_revision: pendingBase.revision, name: "delete-pending-only-channel", adapter: "newapi", base_url: ch.base_url, enabled: true, protocols: ["openai_chat"], timeouts: {}, error_rules: [] });
  const legacy = await read(request, "draft");
  await login(page, "models");
  await page.getByLabel("搜索模型", { exact: true }).fill(model.public_name);
  const button = page.getByRole("button", { name: `删除模型 ${model.public_name}`, exact: true });
  await button.click();
  const dialog = page.getByRole("dialog", { name: "删除模型与报价", exact: true });
  await expect(dialog).toContainText("对应报价");
  expect((await dialog.boundingBox())!.width).toBeLessThanOrEqual(560);
  await dialog.getByRole("button", { name: "取消", exact: true }).click();
  expect(await read(request)).toEqual(before);
  await page.getByRole("button", { name: `编辑报价 ${model.public_name}`, exact: true }).click();
  await page.getByLabel(`${model.public_name} 输入报价`, { exact: true }).fill("3");
  await button.click();
  await expect(dialog).not.toBeVisible();
  await expect(page.getByText("请先保存或放弃行内未保存的报价，再进行此操作。")).toBeVisible();
  await page.getByRole("button", { name: "放弃修改", exact: true }).click();
  await button.click();
  await setup(request, "delete-concurrent", false);
  const afterConcurrent = await read(request);
  await dialog.getByRole("button", { name: "确认删除", exact: true }).click();
  await expect(dialog.getByRole("alert")).toContainText("本次未删除");
  expect(await read(request)).toEqual(afterConcurrent);
  await dialog.getByRole("button", { name: "取消", exact: true }).click();
  await page.getByRole("button", { name: "刷新", exact: true }).click();
  await button.click();
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await dialog.evaluate(e => e.scrollWidth <= e.clientWidth)).toBe(true);
  await page.screenshot({ path: info.outputPath("model-delete-mobile.png") });
  await dialog.getByRole("button", { name: "确认删除", exact: true }).click();
  await expect(dialog).not.toBeVisible();
  await expect(button).toHaveCount(0);
  const after = await read(request);
  expect(after.revision).toBeGreaterThan(afterConcurrent.revision);
  expect(after.config.models.some((m: any) => m.id === model.id)).toBe(false);
  expect(after.config.prices.some((p: any) => p.model_id === model.id)).toBe(false);
  expect(after.config.channels.some((c: any) => c.id === ch.id)).toBe(true);
  expect((await read(request, "draft")).config).toEqual(legacy.config);
  const old = await read(request, `live/releases/${before.revision}`);
  expect(JSON.stringify(old)).toContain(model.id);
  await page.reload();
  await expect(button).toHaveCount(0);
});

test("渠道删除：一次解绑及移除Key、取消/409保护、保留未关联模型并重挂", async ({ page, request }, info) => {
  const { ch: empty } = await setup(request, "delete-empty", false);
  const { ch, model, key } = await setup(request, "delete-channel", true, true);
  await login(page, "channels");
  await page.getByLabel("搜索渠道", { exact: true }).fill(empty.name);
  await page.getByRole("button", { name: `删除渠道 ${empty.name}`, exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "删除渠道", exact: true });
  await dialog.getByRole("button", { name: "确认删除", exact: true }).click();await expect(dialog).not.toBeVisible();
  await page.getByLabel("搜索渠道", { exact: true }).fill(ch.name);
  await page.getByRole("button", { name: `删除渠道 ${ch.name}`, exact: true }).click();
  await expect(dialog).toContainText(model.public_name);await expect(dialog).toContainText("1 个 Key");
  await expect(dialog).toContainText("保留为未关联渠道");await expect(dialog.getByRole("button", { name: "确认删除", exact: true })).toBeEnabled();
  const before=await read(request);await dialog.getByRole("button", { name: "取消", exact: true }).click();expect(await read(request)).toEqual(before);
  await page.getByRole("button", { name: "渠道设置", exact: true }).click();
  const editor=page.getByRole("dialog",{name:"渠道配置与凭据池",exact:true});
  await editor.getByRole("button",{name:"删除渠道",exact:true}).click();
  let d=await write(request,"live/channels",{draft_revision:before.revision,name:"cascade-remaining",adapter:"newapi",base_url:"https://example.test",enabled:true,protocols:["openai_chat"],timeouts:{},error_rules:[]});
  const remainingChannel=d.config.channels.at(-1);
  await dialog.getByRole("button",{name:"确认删除",exact:true}).click();await expect(dialog.getByRole("alert")).toContainText("本次未删除");expect(await read(request)).toEqual(d);
  await dialog.getByRole("button",{name:"取消",exact:true}).click();await editor.getByRole("button",{name:"返回渠道列表",exact:true}).click();
  await page.getByRole("button",{name:"刷新渠道",exact:true}).click();await page.getByRole("button",{name:"渠道设置",exact:true}).click();await editor.getByRole("button",{name:"删除渠道",exact:true}).click();
  await page.screenshot({path:info.outputPath("channel-cascade-desktop.png")});
  await page.setViewportSize({width:390,height:844});expect(await dialog.evaluate(e=>e.scrollWidth<=e.clientWidth)).toBe(true);await page.screenshot({path:info.outputPath("channel-cascade-mobile.png")});
  await dialog.getByRole("button",{name:"确认删除",exact:true}).click();await expect(editor).not.toBeVisible();
  const after=await read(request),retained=after.config.models.find((m:any)=>m.id===model.id);
  expect(after.config.channels.some((c:any)=>c.id===ch.id)).toBe(false);expect(after.config.keys.some((k:any)=>k.id===key)).toBe(false);
  expect(retained.routing_incomplete).toBe(true);expect(retained.channel_bindings??[]).toHaveLength(0);expect(retained.channel_id).toBe("");expect(after.config.prices).toEqual(d.config.prices);
  await navigate(page,"models");await page.getByLabel("搜索模型",{exact:true}).fill(model.public_name);
  const row=page.locator('.pricing-workbench-table tbody tr').filter({hasText:model.public_name});await expect(row).toContainText("未关联渠道");
  await row.getByRole("button",{name:"编辑",exact:true}).click();const modelEditor=page.getByRole("dialog",{name:"编辑模型与报价",exact:true});await expect(modelEditor.getByRole("status")).toContainText("暂不可调用");
  await saveModelMapping(modelEditor);await closeModelEditor(modelEditor);
  await navigate(page,"channels");await page.getByLabel("搜索渠道",{exact:true}).fill(remainingChannel.name);await page.locator("section.channel-group").filter({hasText:remainingChannel.name}).getByRole("button",{name:"挂载模型",exact:true}).click();
  const attachment=page.getByRole("dialog",{name:"新增模型映射",exact:true});await attachment.getByLabel("对外模型名称",{exact:true}).fill(model.public_name);await attachment.getByLabel("渠道1目标模型1",{exact:true}).fill("reattached");await attachment.getByRole("button",{name:"保存并生效",exact:true}).click();await expect(attachment).not.toBeVisible();
  d=await read(request);const reattached=d.config.models.find((m:any)=>m.id===model.id);expect(reattached.routing_incomplete??false).toBe(false);expect(reattached.channel_bindings[0].channel_id).toBe(remainingChannel.id);expect(d.config.prices).toEqual(after.config.prices);
});

test("编辑模型删除使用确认弹窗；请求失败保留配置与重试入口", async ({ page, request }) => {
  const { model } = await setup(request, "delete-editor");
  await login(page, "models");
  await page.getByLabel("搜索模型", { exact: true }).fill(model.public_name);
  await page.getByRole("button", { name: "编辑", exact: true }).click();
  const editor = page.getByRole("dialog", { name: "编辑模型与报价", exact: true });
  await editor.getByRole("button", { name: "删除模型", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "删除模型与报价", exact: true });
  const before = await read(request);
  await page.route(`**/api/admin/live/models/${model.id}`, async route => {
    if (route.request().method() === "DELETE") await route.fulfill({ status: 503, contentType: "application/json", body: JSON.stringify({ error: { message: "删除暂不可用，请重试" } }) });
    else await route.continue();
  });
  await dialog.getByRole("button", { name: "确认删除", exact: true }).click();
  await expect(dialog.getByRole("alert")).toContainText("删除暂不可用");
  expect(await read(request)).toEqual(before);
  await dialog.getByRole("button", { name: "取消", exact: true }).click();
  await expect(editor).toBeVisible();
  await page.unroute(`**/api/admin/live/models/${model.id}`);
  await editor.getByRole("button", { name: "删除模型", exact: true }).click();
  await dialog.getByRole("button", { name: "确认删除", exact: true }).click();
  await expect(editor).not.toBeVisible();
  expect((await read(request)).config.models.some((m: any) => m.id === model.id)).toBe(false);
});
