import { test, expect, type APIRequestContext } from "./isolated-service";
const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function api(request: APIRequestContext, path: string, body?: unknown, method = body ? "POST" : "GET") {
  const response = await request.fetch(`/api/admin/live/${path}`, { headers, method, ...(body === undefined ? {} : { data: body }) });
  expect(response.status(), path).toBe(200);
  return (await response.json()).data;
}

test("审计中文名称、改名删除历史、紧凑按钮记录及分页", async ({ page, request }, info) => {
  let draft = await api(request, "draft");
  for (let i = 0; i < 6; i++) {
    const settings = structuredClone(draft.config.settings);
    settings.timeouts.total_seconds = 1300 + i;
    draft = await api(request, "draft", { draft_revision: draft.revision, settings }, "PATCH");
  }
  const input = { name: "审计原渠道", adapter: "newapi", base_url: "http://127.0.0.1:1", enabled: true, protocols: ["openai_chat"], timeouts: {}, error_rules: [] };
  draft = await api(request, "channels", { draft_revision: draft.revision, ...input, initial_keys: [{ name: "审计原 Key", credential: "audit-browser-local-only-" + "k".repeat(32) }] });
  const channel = draft.config.channels.find((c: { name: string }) => c.name === input.name);
  const key = draft.config.keys.find((k: { channel_id: string }) => k.channel_id === channel.id);
  draft = await api(request, "models", { draft_revision: draft.revision, public_name: "audit-readable-model", display_name: "审计演示模型", channel_id: channel.id, protocols: ["openai_chat"], routing_strategy: "round_robin", routes: [{ downstream_name: "mock-audit", enabled: true, weight: 1 }], pricing_enabled: false });
  const model = draft.config.models.find((m: { public_name: string }) => m.public_name === "audit-readable-model");
  const state = (await api(request, "keys")).items.find((k: { id: string }) => k.id === key.id);
  await api(request, "keys/state", { enabled: false, items: [{ key_id: key.id, expected_revision: state.state_revision }] });
  draft = await api(request, "channels/" + channel.id, { draft_revision: draft.revision, ...input, name: "审计新渠道" }, "PATCH");
  draft = await api(request, "keys/" + key.id, { draft_revision: draft.revision, name: "审计新 Key", note: "renamed" }, "PATCH");
  draft = await api(request, "models/" + model.id, { draft_revision: draft.revision }, "DELETE");
  await api(request, "channels/" + channel.id, { draft_revision: draft.revision }, "DELETE");
  const audits = await api(request, "audits?limit=20");
  const disabled = audits.items.find((a: { action: string; entity_id: string }) => a.action === "key.disable" && a.entity_id === key.id);
  expect(disabled.entity_name).toBe("审计原 Key");
  expect(audits.items.find((a: { action: string; entity_id: string }) => a.action === "channel.delete" && a.entity_id === channel.id).entity_name).toBe("审计新渠道");
  expect(audits.items.find((a: { entity_id: string }) => a.entity_id === model.id).entity_name).toContain("audit-readable-model");

  await page.goto("/admin/#runtime");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  const card = page.getByRole("region", { name: "操作审计", exact: true });
  const load = card.getByRole("button", { name: "读取最近20条操作", exact: true });
  await load.click();
  await expect(card.locator("tbody tr")).toHaveCount(20);
  const row = card.locator(`tr[data-audit-id="${disabled.id}"]`);
  await expect(row).toContainText("停用 Key");
  await expect(row).toContainText("审计原 Key");
  expect(await row.innerText()).not.toContain(key.id);
  expect(await row.innerText()).not.toContain("key.disable");
  expect((await load.boundingBox())!.height).toBeLessThanOrEqual(30);
  expect((await row.boundingBox())!.height).toBeLessThanOrEqual(38);
  await card.screenshot({ path: info.outputPath("audit-names-desktop.png") });
  await row.getByText("标识", { exact: true }).click();
  await expect(row.locator("details")).toContainText(key.id);
  await expect(row.locator("details")).toContainText("key.disable");
  await row.getByText("标识", { exact: true }).click();
  const currentAudits = await api(request, "audits?limit=20");
  const older = await api(request, "audits?limit=20&cursor=" + currentAudits.next_cursor);
  await card.getByRole("button", { name: "下一页", exact: true }).click();
  await expect(card.locator("tbody tr").first()).toHaveAttribute("data-audit-id", String(older.items[0].id));
  await load.click();
  await expect(card.locator("tbody tr")).toHaveCount(20);
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await card.screenshot({ path: info.outputPath("audit-names-mobile.png") });
});
