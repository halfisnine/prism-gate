import { test, expect, type APIRequestContext } from "./isolated-service";
import { createServer } from "node:http";

const admin = "foundation-test-admin-" + "a".repeat(32);
const upstream = "foundation-test-upstream-a-" + "b".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };

async function api(request: APIRequestContext, path: string, body?: unknown, method = body ? "POST" : "GET") {
  const response = await request.fetch(`/api/admin/live/${path}`, { method, headers, ...(body === undefined ? {} : { data: body }) });
  expect(response.status(), path).toBe(200);
  return (await response.json()).data;
}

test("请求日志使用历史名称，技术 ID 折叠，删除实体后仍可查看", async ({ page, request }, info) => {
  const provider = createServer((_req, res) => {
    res.setHeader("Content-Type", "application/json");
    res.end(JSON.stringify({ choices: [{ message: { content: "local log name check" } }], usage: { prompt_tokens: 12, completion_tokens: 8 } }));
  });
  await new Promise<void>((resolve) => provider.listen(0, "127.0.0.1", resolve));
  try {
    const url = `http://127.0.0.1:${(provider.address() as { port: number }).port}`;
    let draft = await api(request, "draft");
    const channelInput = { name: "历史渠道名称", adapter: "newapi", base_url: url, enabled: true, protocols: ["openai_chat"], timeouts: {}, error_rules: [] };
    draft = await api(request, "channels", { draft_revision: draft.revision, ...channelInput, initial_keys: [{ credential: "local-log-ui-key-" + "k".repeat(32), name: "历史 Key 名称" }] });
    const channel = draft.config.channels.find((c: { name: string }) => c.name === channelInput.name);
    const key = draft.config.keys.find((k: { channel_id: string }) => k.channel_id === channel.id);
    draft = await api(request, "models", { draft_revision: draft.revision, public_name: "historical-log-name-test", channel_id: channel.id, protocols: ["openai_chat"], routing_strategy: "round_robin", routes: [{ downstream_name: "readable-target", enabled: true, weight: 1 }], pricing_enabled: false });
    const model = draft.config.models.find((m: { public_name: string }) => m.public_name === "historical-log-name-test");
    const response = await request.post("/v1/chat/completions", { headers: { Authorization: `Bearer ${upstream}` }, data: { model: model.public_name, messages: [{ role: "user", content: "test" }] } });
    expect(response.status()).toBe(200);
    await expect.poll(async () => (await api(request, "logs?model=" + model.public_name)).items.length).toBe(1);
    const original = (await api(request, "logs?model=" + model.public_name)).items[0];
    expect(original.channel_name).toBe("历史渠道名称");
    expect(original.key_name).toBe("历史 Key 名称");

    draft = await api(request, "channels/" + channel.id, { draft_revision: draft.revision, ...channelInput, name: "改名后的渠道" }, "PATCH");
    draft = await api(request, "keys/" + key.id, { draft_revision: draft.revision, name: "改名后的 Key", note: "renamed" }, "PATCH");
    // Remove only this test's entities. Historical names must survive deletion.
    draft = await api(request, "models/" + model.id, { draft_revision: draft.revision }, "DELETE");
    await api(request, "channels/" + channel.id, { draft_revision: draft.revision }, "DELETE");
    expect((await api(request, "logs?model=" + model.public_name)).items[0]).toEqual(original);

    await page.goto("/admin/#logs");
    await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
    await page.getByRole("button", { name: "登录", exact: true }).click();
    await page.getByLabel("日志模型名称", { exact: true }).fill(model.public_name);
    await page.getByRole("button", { name: "筛选", exact: true }).click();
    const row = page.locator(".request-row").first();
    await expect(row).toContainText("历史渠道名称");
    await expect(row).toContainText("历史 Key 名称");
    const keyOption = page.getByLabel("日志Key", { exact: true }).locator(`option[value="${key.id}"]`);
    await expect(keyOption).toContainText("历史 Key 名称");
    await row.getByRole("button", { name: "详情", exact: true }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog.locator(".log-route-meta")).toContainText("历史渠道名称");
    await expect(dialog.locator(".log-route-meta")).toContainText("历史 Key 名称");
    const visibleMetadata = await dialog.locator(".log-route-meta").innerText();
    expect(visibleMetadata).not.toContain(channel.id);
    expect(visibleMetadata).not.toContain(key.id);
    const attempt = dialog.locator(".trace-attempt").first();
    await expect(attempt).toContainText("历史渠道名称");
    await expect(attempt).toContainText("历史 Key 名称");
    await expect(attempt).not.toContainText(channel.id);
    await expect(attempt).not.toContainText(key.id);
    await expect(dialog).not.toContainText("改名后的渠道");
    await expect(dialog).not.toContainText("改名后的 Key");
    await page.screenshot({ path: info.outputPath("log-names-desktop.png"), fullPage: true });
    await dialog.getByText("技术标识（排障时展开）", { exact: true }).click();
    await expect(dialog.locator(".log-route-meta details")).toContainText(channel.id);
    await expect(dialog.locator(".log-route-meta details")).toContainText(key.id);
    await dialog.getByText("技术标识（排障时展开）", { exact: true }).click();
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(dialog).toBeVisible();
    expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    await page.screenshot({ path: info.outputPath("log-names-mobile.png"), fullPage: true });
    await page.setViewportSize({ width: 1440, height: 1000 });
    await dialog.getByRole("button", { name: "关闭弹窗", exact: true }).click();
    await page.getByRole("link", { name: "运行概览", exact: true }).click();
    const compactRow = page.locator(".request-row").filter({ hasText: model.public_name }).first();
    await expect(compactRow).toContainText("历史渠道名称");
    await expect(compactRow).toContainText("历史 Key 名称");
  } finally {
    await new Promise<void>((resolve) => provider.close(() => resolve()));
  }
});
