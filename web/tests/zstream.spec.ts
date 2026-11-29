import { test, expect } from "@playwright/test";
import { createServer } from "node:http";
const admin = "foundation-test-admin-" + "a".repeat(32),
  upstream = "foundation-test-upstream-a-" + "b".repeat(32),
  headers = { Authorization: `Bearer ${admin}` };
test("原生流式协议的真实日志、提交状态与渠道能力沿用既有页面", async ({
  page,
  request,
}, info) => {
  const server = createServer((req, res) => {
    req.resume();
    req.on("end", () => {
      const messages = req.url?.includes("/messages");
      const responses = req.url?.includes("/responses");
      res.setHeader("content-type", "text/event-stream");
      const start = responses
        ? `event: response.created\ndata: {"type":"response.created","response":{"id":"browser-response"}}\n\n`
        : messages
          ? `event: message_start\ndata: {"type":"message_start","message":{"id":"browser-message"}}\n\n`
          : `data: {"candidates":[{"content":{"parts":[{"text":"你好"}]}}]}\n\n`;
      const error = responses
        ? `event: error\ndata: {"type":"error","code":"provider_error","message":"browser-responses-failed","sequence_number":1}\n\n`
        : messages
          ? `event: error\ndata: {"type":"error","error":{"type":"api_error","message":"browser-messages-failed"}}\n\n`
          : `data: {"error":{"code":500,"status":"INTERNAL","message":"browser-gemini-failed"}}\n\n`;
      res.write(start);
      res.end(error + "data: [DONE]\n\n");
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const a = server.address();
  if (!a || typeof a === "string") throw Error("listen failed");
  const read = async (path: string) =>
    (await (await request.get(`/api/admin/${path}`, { headers })).json()).data;
  const post = async (path: string, data: unknown) => {
    const r = await request.post(`/api/admin/${path}`, { headers, data });
    expect(r.status()).toBe(200);
    return (await r.json()).data;
  };
  try {
    let d = await read("draft");
    const runtime = await read("runtime");
    d = await post("draft/discard", {
      expected_draft_revision: d.revision,
      expected_active_version: runtime.active_version_id,
    });
    const protocols = [
      "openai_chat",
      "anthropic_messages",
      "gemini",
      "openai_responses",
    ];
    d = await post("channels", {
      draft_revision: d.revision,
      name: "stream-browser-channel",
      adapter: "newapi",
      base_url: `http://127.0.0.1:${a.port}`,
      enabled: true,
      protocols,
      timeouts: {},
      error_rules: [],
    });
    const ch = d.config.channels.at(-1).id;
    await post("keys/import", {
      draft_revision: d.revision,
      channel_id: ch,
      format: "single",
      content: "stream-browser-key",
    });
    d = await read("draft");
    d = await post("models", {
      draft_revision: d.revision,
      public_name: "zstream-public",
      channel_id: ch,
      protocols,
      routing_strategy: "round_robin",
      routes: [
        {
          target_route_id: "",
          downstream_name: "zstream-target",
          enabled: true,
          weight: 1,
        },
      ],
      price: {
        billing_type: "token",
        input_usd_per_million: "1",
        output_usd_per_million: "2",
        cache_read_usd_per_million: "0",
        cache_write_usd_per_million: "0",
        usd_per_request: null,
        free_confirmed: false,
      },
    });
    await post("draft/publish", {
      expected_draft_revision: d.revision,
      expected_active_version: runtime.active_version_id,
      note: "stream browser fixture",
    });
    for (const p of ["messages", "gemini", "responses"]) {
      const path =
        p === "responses"
          ? "/v1/responses"
          : p === "messages"
            ? "/v1/messages"
            : "/v1beta/models/zstream-public:streamGenerateContent?alt=sse";
      const r = await request.post(path, {
        headers: { "x-api-key": upstream },
        data:
          p !== "gemini"
            ? { model: "zstream-public", stream: true }
            : { contents: [] },
      });
      expect(r.status()).toBe(200);
      expect(await r.text()).not.toContain("[DONE]");
    }
    // Publish an account-routing change; the old ID must fail locally and be visible in logs.
    d = await read("draft");
    const current = d.config.channels.find((c: { id: string }) => c.id === ch);
    d = await (
      await request.patch(`/api/admin/channels/${ch}`, {
        headers,
        data: {
          draft_revision: d.revision,
          name: current.name,
          adapter: current.adapter,
          base_url: current.base_url,
          enabled: true,
          protocols,
          timeouts: {},
          error_rules: [],
          header_set: { "OpenAI-Project": "different-browser-account" },
          header_remove: [],
        },
      })
    )
      .json()
      .then((v) => v.data);
    expect(d).toBeTruthy();
    await post("draft/publish", {
      expected_draft_revision: d.revision,
      expected_active_version: (await read("runtime")).active_version_id,
      note: "change route identity",
    });
    const continuation = await request.post("/v1/responses", {
      headers: { Authorization: `Bearer ${upstream}` },
      data: {
        model: "zstream-public",
        previous_response_id: "browser-response",
      },
    });
    expect(continuation.status()).toBe(409);
    expect(await continuation.text()).toContain("conversation_route_changed");
    await expect
      .poll(async () => (await read("logs?model=zstream-public")).items.length)
      .toBe(4);
    await page.goto("/admin/#logs");
    await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
    await page.getByRole("button", { name: "登录", exact: true }).click();
    await page
      .getByLabel("日志模型名称", { exact: true })
      .fill("zstream-public");
    await page.getByRole("button", { name: "筛选", exact: true }).click();
    const rows = page.locator(".request-table tbody tr");
    await expect(rows).toHaveCount(4);
    await expect(rows.nth(0)).toContainText("Responses");
    await expect(rows.nth(1)).toContainText("Responses");
    await expect(rows.nth(2)).toContainText("Gemini");
    await expect(rows.nth(3)).toContainText("Messages");
    await rows
      .nth(1)
      .getByRole("button", { name: "详情", exact: true })
      .click();
    const dialog = page.getByRole("dialog", { name: "请求详情", exact: true });
    await expect(dialog).toContainText("SSE已提交");
    await expect(dialog).toContainText("是（提交后不重放）");
    await dialog
      .getByRole("button", { name: "对上游响应", exact: true })
      .click();
    await expect(dialog.locator(".log-code")).toContainText(
      "browser-responses-failed",
    );
    await dialog.locator(".dialog-body").evaluate((n) => n.scrollTo(0, 0));
    await page.screenshot({
      path: info.outputPath("stream-logs-desktop.png"),
      animations: "disabled",
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await dialog.locator(".dialog-body").evaluate((n) => n.scrollTo(0, 0));
    await page.screenshot({
      path: info.outputPath("stream-logs-mobile.png"),
      animations: "disabled",
    });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(390);
    await dialog.getByRole("button", { name: "关闭弹窗", exact: true }).click();
    await page.setViewportSize({ width: 1440, height: 1000 });
    await rows
      .nth(0)
      .getByRole("button", { name: "详情", exact: true })
      .click();
    await expect(dialog).toContainText("409");
    await dialog
      .getByRole("button", { name: "对上游响应", exact: true })
      .click();
    await expect(dialog.locator(".log-code")).toContainText(
      "conversation_route_changed",
    );
    await dialog.getByRole("button", { name: "关闭弹窗", exact: true }).click();
    await page.getByRole("link", { name: "渠道管理", exact: true }).click();
    const row = page
      .locator(".channel-group")
      .filter({ hasText: "stream-browser-channel" });
    await row
      .getByRole("button", { name: "配置与 Key 池", exact: true })
      .click();
    await page
      .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
      .getByRole("button", { name: "基本配置", exact: true })
      .click();
    const editor = page.getByRole("dialog");
    await expect(
      editor.getByLabel("Claude Messages", { exact: true }),
    ).toBeChecked();
    await expect(editor.getByLabel("Gemini", { exact: true })).toBeChecked();
    await expect(editor.getByLabel("Responses", { exact: true })).toBeChecked();
  } finally {
    await new Promise<void>((resolve, reject) =>
      server.close((e) => (e ? reject(e) : resolve())),
    );
  }
});
