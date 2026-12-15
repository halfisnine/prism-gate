import { test, expect, type APIRequestContext } from "./isolated-service";
import { createServer, type ServerResponse } from "node:http";

const admin = "foundation-test-admin-" + "a".repeat(32), headers = { Authorization: `Bearer ${admin}` };
async function read(r: APIRequestContext, path: string) {
  const response = await r.get(`/api/admin/live/${path}`, { headers }); expect(response.status()).toBe(200); return (await response.json()).data;
}
async function write(r: APIRequestContext, path: string, data: unknown) {
  const response = await r.post(`/api/admin/live/${path}`, { headers, data }); expect(response.status()).toBe(200); return (await response.json()).data;
}

for (const kind of ["channel", "model"] as const) test(`${kind} 流式对话：实时显示、多轮、停止、关闭清空、日志、移动端`, async ({ page, request }, info) => {
  test.setTimeout(60000);
  const seen: { messages: { role: string; content: string }[]; stream: boolean }[] = [];
  let complete: (() => void) | undefined, held: ServerResponse | undefined, cancellations = 0;
  const server = createServer((req, res) => {
    if (req.method === "GET") { res.setHeader("Content-Type", "application/json"); res.end('{"data":[{"id":"native-chat"}]}'); return; }
    let raw = "";
    req.on("data", c => raw += c);
    req.on("end", () => {
      const body = JSON.parse(raw); seen.push(body);
      if (!body.stream) {
        res.setHeader("Content-Type","application/json");
        res.end(JSON.stringify({choices:[{message:{content:"未完成的非流式回答",reasoning_content:"非流式思考"},finish_reason:"length"}]}));
        return;
      }
      res.setHeader("Content-Type", "text/event-stream");
      res.write(`data: ${JSON.stringify({ choices: [{ delta: { reasoning_content: "服务商公开返回的测试思考" } }] })}\r\n\r\n`);
      // Split within a UTF-8 character and between SSE frame CR/LF bytes.
      const chunk = Buffer.from(`data: ${JSON.stringify({ choices: [{ delta: { content: "## 实时回答\n- 第一段 <script>window.probeBad=1</script>" } }] })}\r\n\r\n`);
      const split = chunk.indexOf(Buffer.from("第")) + 1;
      res.write(chunk.subarray(0, split)); res.write(chunk.subarray(split));
      held = res;
      res.on("close", () => { if (!res.writableEnded) cancellations++; });
      complete = () => {
        res.write(`data: ${JSON.stringify({ choices: [{ delta: { content: "\n- 第二段" } }] })}\n\n`);
        res.write('data: {"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":8}}\n\n');
        res.end('data: [DONE]\n\n');
      };
    });
  });
  await new Promise<void>(resolve => server.listen(0, "127.0.0.1", resolve));
  const address = server.address(); if (!address || typeof address === "string") throw Error("listen");
  try {
    let d = await read(request, "draft");
    d = await write(request, "channels", { draft_revision: d.revision, name: `对话拨测-${kind}`, adapter: "newapi", base_url: `http://127.0.0.1:${address.port}`, enabled: true, protocols: ["openai_chat"], timeouts: {}, error_rules: [] });
    const ch = d.config.channels.at(-1).id;
    await write(request, "keys/import", { draft_revision: d.revision, channel_id: ch, format: "single", content: `probe-chat-${kind}`, name: "对话拨测Key" });
    d = await read(request, "draft");
    d = await write(request, "models", { draft_revision: d.revision, public_name: `chat-${kind}`, channel_id: ch, protocols: ["openai_chat"], routing_strategy: "round_robin", routes: [{ target_route_id: "", downstream_name: "native-chat", enabled: true, weight: 1 }], price: { billing_type: "token", input_usd_per_million: "1", output_usd_per_million: "2", cache_read_usd_per_million: null, cache_write_usd_per_million: null, usd_per_request: null, free_confirmed: false } });
    const before = await read(request, "overview");
    await page.goto(`/admin/#${kind === "channel" ? "channels" : "models"}`);
    await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
    await page.getByRole("button", { name: "登录", exact: true }).click();
    async function open() {
      if (kind === "channel") {
        await page.getByRole("button", { name: `测试渠道 对话拨测-${kind}`, exact: true }).click();
        await page.getByRole("dialog", { name: "选择拨测 Key", exact: true }).locator(".target-probe-key").first().click();
      } else {
        await page.getByLabel("搜索模型", { exact: true }).fill(`chat-${kind}`);
        await page.getByRole("button", { name: `测试模型 chat-${kind}`, exact: true }).click();
      }
    }
    await open();
    const modal = page.getByRole("dialog", { name: kind === "channel" ? "Key 拨测" : "对外模型测试", exact: true });
    if (kind === "channel") await modal.getByLabel("拨测下游模型", { exact: true }).fill("native-chat");
    const send = modal.getByRole("button", { name: kind === "channel" ? "开始拨测" : "开始测试", exact: true });
    await expect(modal.getByLabel("响应方式", { exact: true })).toHaveValue("stream");
    await modal.getByLabel("测试内容", { exact: true }).fill("第一问"); await send.click();
    await expect(modal.locator(".test-answer")).toContainText("第一段");
    await expect(modal.locator(".test-answer")).not.toContainText("第二段");
    await expect(modal.getByRole("button", { name: "停止生成", exact: true })).toBeVisible();
    expect(await page.evaluate(() => Reflect.get(window, "probeBad"))).toBeUndefined();
    expect(seen[0].messages).toEqual([{ role: "user", content: "第一问" }]);
    complete!();
    await expect(modal.getByLabel("拨测结果")).toContainText("拨测成功");
    await expect(modal.getByLabel("拨测结果")).toContainText("12 / 8");
    await expect(modal.locator(".test-answer ul li")).toHaveCount(2);
    await expect(modal.locator(".probe-reasoning")).toHaveCount(1);
    await modal.getByLabel("测试内容", { exact: true }).fill("请继续"); await send.click();
    await expect.poll(() => seen.length).toBe(2);
    expect(seen[1].messages.map(m => m.role)).toEqual(["user", "assistant", "user"]);
    expect(seen[1].messages[1].content).toContain("第二段");
    await expect(modal.locator(".test-answer").last()).toContainText("第一段"); complete!();
    await expect(modal.getByLabel("拨测结果")).toHaveCount(2);
    await page.screenshot({ path: info.outputPath(`${kind}-chat-desktop.png`) });
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await modal.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
    await page.screenshot({ path: info.outputPath(`${kind}-chat-mobile.png`) });
    await modal.getByLabel("拨测结果").last().getByRole("button", { name: "查看请求详情", exact: true }).click();
    const detail = page.getByRole("dialog", { name: "请求详情", exact: true });
    await expect(detail).toContainText(kind === "channel" ? "渠道测试" : "模型测试");
    await detail.getByRole("button", { name: "关闭弹窗", exact: true }).click();
    await page.setViewportSize({ width: 1440, height: 1000 });
    await modal.getByLabel("响应方式",{exact:true}).selectOption("json");
    await modal.getByLabel("测试内容",{exact:true}).fill("非流式达到上限");await send.click();
    await expect(modal.getByLabel("拨测结果").last()).toContainText("incomplete_response");
    await expect(modal.locator(".probe-reasoning").last()).toContainText("非流式思考");
    await modal.getByLabel("响应方式",{exact:true}).selectOption("stream");
    await modal.getByLabel("测试内容", { exact: true }).fill("停止这一轮"); await send.click();
    await expect(modal.locator(".test-answer").last()).toContainText("第一段");
    await modal.getByRole("button", { name: "停止生成", exact: true }).click();
    await expect(modal).toContainText("已停止生成"); await expect.poll(() => cancellations).toBe(1);
    await modal.locator(".probe-chat-round").last().getByRole("button",{name:"查看请求详情",exact:true}).click();
    await expect(detail).toBeVisible();await detail.getByRole("button",{name:"关闭弹窗",exact:true}).click();
    await modal.getByLabel("测试内容", { exact: true }).fill("关闭这一轮"); await send.click();
    await expect.poll(() => seen.length).toBe(5);
    expect(seen[4].messages.map(m => m.content)).not.toContain("停止这一轮");
    expect(seen[4].messages.map(m => m.content)).not.toContain("非流式达到上限");
    expect(seen[4].messages.map(m => m.content)).not.toContain("非流式思考");
    await expect(modal.locator(".test-answer").last()).toContainText("第一段");
    await modal.getByRole("button", { name: "关闭", exact: true }).click();
    await expect.poll(() => cancellations).toBe(2);
    if (kind === "channel") await page.getByRole("dialog", { name: "选择拨测 Key", exact: true }).getByRole("button", { name: "取消", exact: true }).click();
    await open(); await expect(modal.locator(".probe-chat-round")).toHaveCount(0);
    const after = await read(request, "overview"); expect(after.totals).toEqual(before.totals);
    await expect.poll(async () => (await read(request, `logs?source=${kind}_test&channel_id=${ch}`)).items.length).toBe(5);
  } finally {
    held?.destroy(); server.closeAllConnections(); await new Promise<void>(resolve => server.close(() => resolve()));
  }
});
