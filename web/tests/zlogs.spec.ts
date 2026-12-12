import {
  test,
  expect,
  type APIRequestContext,
  type Page,
} from "./isolated-service";
import { createServer } from "node:http";
const admin = "foundation-test-admin-" + "a".repeat(32),
  upstream = "foundation-test-upstream-a-" + "b".repeat(32),
  headers = { Authorization: `Bearer ${admin}` };
async function read(request: APIRequestContext, path: string) {
  const r = await request.get(`/api/admin/live/${path}`, { headers });
  expect(r.status()).toBe(200);
  return (await r.json()).data;
}
async function login(page: Page, section: string) {
  await page.goto(`/admin/#${section}`);
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
}
async function seed(request: APIRequestContext, url: string) {
  let d = await read(request, "draft");
  const runtime = await read(request, "runtime");
  let response;
  response = await request.post("/api/admin/live/channels", {
    headers,
    data: {
      draft_revision: d.revision,
      name: "logs-browser-channel",
      adapter: "newapi",
      base_url: url,
      enabled: true,
      protocols: ["openai_chat"],
      timeouts: {},
      error_rules: [],
    },
  });
  expect(response.status()).toBe(200);
  d = (await response.json()).data;
  const channel = d.config.channels.at(-1).id;
  response = await request.post("/api/admin/live/keys/import", {
    headers,
    data: {
      draft_revision: d.revision,
      channel_id: channel,
      format: "lines",
      content: "browser-log-a\nbrowser-log-b",
    },
  });
  expect(response.status()).toBe(200);
  d = await read(request, "draft");
  response = await request.post("/api/admin/live/models", {
    headers,
    data: {
      draft_revision: d.revision,
      public_name: "zlogs-model",
      channel_id: channel,
      protocols: ["openai_chat"],
      routing_strategy: "round_robin",
      routes: [
        {
          target_route_id: "",
          downstream_name: "zlogs-target",
          enabled: true,
          weight: 1,
        },
      ],
      price: {
        billing_type: "token",
        input_usd_per_million: "1",
        output_usd_per_million: "2",
        cache_read_usd_per_million: "0.1",
        cache_write_usd_per_million: "1",
        usd_per_request: null,
        free_confirmed: false,
      },
    },
  });
  expect(response.status()).toBe(200);
  d = (await response.json()).data;
  return channel;
}
test("真实日志重试链路、按需原值快照、历史规则测试与紧凑手机布局", async ({
  page,
  request,
}, info) => {
  let fail = false,
    calls = 0;
  const server = createServer((req, res) => {
    req.resume();
    req.on("end", () => {
      calls++;
      res.setHeader("content-type", "application/json");
      if (fail) {
        res.statusCode = 401;
        res.end(
          JSON.stringify({
            error: {
              code: "invalid_api_key",
              message:
                "<script>window.__log_xss=1</script> raw-auth-error $0.12",
            },
          }),
        );
        return;
      }
      if (req.headers.authorization === "Bearer browser-log-a") {
        res.statusCode = 403;
        res.end(
          JSON.stringify({
            error: {
              code: "insufficient_user_quota",
              message: "Insufficient user quota, remaining quota: $0.12",
            },
          }),
        );
        return;
      }
      res.end(
        JSON.stringify({
          choices: [
            { message: { content: "success-body-must-not-be-logged" } },
          ],
          usage: { prompt_tokens: 12, completion_tokens: 34 },
        }),
      );
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const address = server.address();
  if (!address || typeof address === "string") throw Error("listen failed");
  try {
    await seed(request, `http://127.0.0.1:${address.port}`);
    let response = await request.post(
      "/v1/chat/completions?trace=browser-original",
      {
        headers: { Authorization: `Bearer ${upstream}` },
        data: {
          model: "zlogs-model",
          messages: [{ role: "user", content: "failure-request-original" }],
        },
      },
    );
    expect(response.status()).toBe(200);
    await expect
      .poll(
        async () =>
          (await read(request, "logs?model=zlogs-model")).items.length,
      )
      .toBe(1);
    await login(page, "logs");
    await page.getByLabel("日志模型名称", { exact: true }).fill("zlogs-model");
    await page.getByRole("button", { name: "筛选", exact: true }).click();
    const rows = page.locator(".request-table tbody tr");
    await expect(rows).toHaveCount(1);
    // Summary supports both target and Key switching; the timeline names each actual action.
    await expect(rows.first()).toContainText("切换后成功");
    await expect(rows.first()).toContainText("zlogs-target");
    await expect(rows.first()).toContainText("HTTP 200");
    const captured = (await read(request, "logs?model=zlogs-model")).items[0];
    expect(captured.association_id).toBeTruthy();
    const downloadEvent = page.waitForEvent("download");
    await page
      .getByRole("button", { name: "导出本页 CSV", exact: true })
      .click();
    const download = await downloadEvent,
      stream = await download.createReadStream();
    if (!stream) throw Error("CSV download missing");
    let csv = "";
    for await (const part of stream) csv += part.toString();
    expect(csv).toContain(captured.id);
    expect(csv).toContain(captured.association_id);
    expect(csv).toContain("zlogs-target");
    expect(csv).toContain(captured.key_id);
    await page.getByRole("button", { name: "成功请求", exact: true }).click();
    await expect(rows).toHaveCount(1);
    await page.getByRole("button", { name: "筛选", exact: true }).click();
    await expect(
      page.getByRole("button", { name: "成功请求", exact: true }),
    ).toHaveClass(/selected/);
    await page.getByRole("button", { name: "失败请求", exact: true }).click();
    await page.locator(".log-advanced summary").click();
    await expect(page.getByLabel("日志结果", { exact: true })).toHaveValue(
      "failed",
    );
    await page.getByLabel("日志结果", { exact: true }).selectOption("error");
    await page.getByRole("button", { name: "筛选", exact: true }).click();
    await expect(
      page.getByRole("button", { name: "失败请求", exact: true }),
    ).toHaveClass(/selected/);
    await expect(page.getByLabel("日志结果", { exact: true })).toHaveValue(
      "error",
    );
    await page.locator(".log-advanced summary").click();
    await page.getByRole("button", { name: "全部请求", exact: true }).click();
    await page.screenshot({
      path: info.outputPath("logs-list-desktop.png"),
      fullPage: true,
      animations: "disabled",
    });

    await rows
      .first()
      .getByRole("button", { name: "详情", exact: true })
      .click();
    const dialog = page.getByRole("dialog", { name: "请求详情", exact: true });
    await expect(dialog).toContainText("明确欠费");
    await expect(dialog).toContainText("12 / 34");
    await expect(dialog.locator(".log-code")).toContainText(
      "remaining quota: $0.12",
    );
    const beforeQuota = await read(request, "draft"),
      beforeCalls = calls;
    await dialog
      .getByRole("button", { name: "带入欠费识别测试", exact: true })
      .click();
    await dialog
      .getByRole("button", { name: "执行欠费识别测试", exact: true })
      .click();
    await expect(
      dialog.getByLabel("欠费识别测试结果", { exact: true }),
    ).toContainText("账户余额不足");
    expect((await read(request, "draft")).revision).toBe(beforeQuota.revision);
    expect(calls).toBe(beforeCalls);
    await dialog.getByRole("button", { name: "实际出站", exact: true }).click();
    await expect(dialog.locator(".log-code")).toContainText("browser-log-a");
    await expect(dialog.locator(".log-code")).toContainText("zlogs-target");
    await dialog.getByRole("button", { name: /尝试 2 · HTTP 200/ }).click();
    await expect(dialog).toContainText("成功正文不保存");
    await expect(dialog.locator(".log-code")).toHaveCount(0);
    await dialog.getByRole("button", { name: "关闭弹窗", exact: true }).click();
    fail = true;
    response = await request.post("/v1/chat/completions", {
      headers: { Authorization: `Bearer ${upstream}` },
      data: { model: "zlogs-model" },
    });
    expect(response.status()).toBe(503);
    await expect
      .poll(
        async () =>
          (await read(request, "logs?model=zlogs-model")).items.length,
      )
      .toBe(2);
    await page.getByRole("button", { name: "刷新日志", exact: true }).click();
    await expect(rows).toHaveCount(2);
    await rows
      .first()
      .getByRole("button", { name: "详情", exact: true })
      .click();
    await expect(dialog.locator(".log-code")).toContainText(
      "<script>window.__log_xss=1</script>",
    );
    expect(
      await page.evaluate(() => (window as any).__log_xss),
    ).toBeUndefined();
    const before = await read(request, "draft"),
      callCount = calls,
      history = (await read(request, "logs?model=zlogs-model")).items[0];
    await dialog
      .getByRole("button", { name: "对上游响应", exact: true })
      .click();
    await expect(dialog.locator(".log-code")).toContainText(
      "upstream_response",
    );
    await expect(dialog).toContainText("downstream_auth");
    await dialog
      .getByRole("button", { name: "带入规则测试", exact: true })
      .click();
    await dialog
      .getByRole("button", { name: "执行规则测试", exact: true })
      .click();
    await expect(
      dialog.getByLabel("规则测试结果", { exact: true }),
    ).toContainText("下游鉴权失败");
    expect((await read(request, "draft")).revision).toBe(before.revision);
    expect(calls).toBe(callCount);
    expect((await read(request, "logs?model=zlogs-model")).items[0]).toEqual(
      history,
    );
    await page.getByRole("button", { name: "关闭测试", exact: true }).click();
    await expect(dialog).toBeVisible();
    await dialog
      .locator(".dialog-body")
      .evaluate((node) => node.scrollTo(0, 0));
    await page.screenshot({
      path: info.outputPath("logs-desktop.png"),
      animations: "disabled",
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await dialog
      .locator(".dialog-body")
      .evaluate((node) => node.scrollTo(0, 0));
    await page.screenshot({
      path: info.outputPath("logs-mobile.png"),
      animations: "disabled",
    });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(390);
    await dialog.getByRole("button", { name: "关闭弹窗", exact: true }).click();
    await page.screenshot({
      path: info.outputPath("logs-list-mobile.png"),
      fullPage: true,
      animations: "disabled",
    });
    await page.locator(".log-advanced summary").click();
    await page
      .getByLabel("日志开始时间", { exact: true })
      .fill("2026-11-28T10:00");
    await page.getByRole("button", { name: "重置筛选", exact: true }).click();
    await expect(page.getByLabel("日志开始时间", { exact: true })).toHaveValue(
      "",
    );
    await page.getByLabel("日志模型名称", { exact: true }).fill("absent-model");
    await page.getByRole("button", { name: "筛选", exact: true }).click();
    await expect(
      page.getByText("暂无请求记录。", { exact: true }),
    ).toBeVisible();
  } finally {
    await new Promise<void>((resolve, reject) =>
      server.close((e) => (e ? reject(e) : resolve())),
    );
  }
});
test("概览真实统计、手动与低频刷新、隐藏暂停及读取失败", async ({
  page,
  request,
}, info) => {
  // Seed this test's own real request; no dependence on the preceding logs test.
  const server = createServer((req, res) => {
    req.resume();
    req.on("end", () => {
      res.setHeader("content-type", "application/json");
      res.end(JSON.stringify({ choices: [{ message: { content: "overview" } }], usage: { prompt_tokens: 12, completion_tokens: 34 } }));
    });
  });
  await new Promise<void>(resolve => server.listen(0, "127.0.0.1", resolve));
  const address = server.address();
  if (!address || typeof address === "string") throw Error("listen failed");
  try {
    await seed(request, `http://127.0.0.1:${address.port}`);
    const response = await request.post("/v1/chat/completions", {
      headers: { Authorization: `Bearer ${upstream}` },
      data: { model: "zlogs-model", messages: [{ role: "user", content: "overview" }] },
    });
    expect(response.status()).toBe(200);
    await expect.poll(async () => (await read(request, "logs?model=zlogs-model")).items.length).toBe(1);
    await page.clock.install();
    let overviewCalls = 0;
    page.on("request", (r) => {
      if (r.url().includes("/api/admin/live/overview")) overviewCalls++;
    });
    await login(page, "overview");
    await expect(page.getByText("请求总量", { exact: true })).toBeVisible();
    const refresh = page.getByRole("button", { name: "刷新概览", exact: true });
    await expect(refresh).toBeEnabled();
    const before = overviewCalls;
    await page.clock.runFor(60001);
    expect(overviewCalls).toBe(before);
    await page.getByRole("button", { name: "最近 7 天", exact: true }).click();
    await expect(page.getByText("每点 6 小时", { exact: true })).toBeVisible();
    await expect(page.locator(".request-trend-chart .trend-bucket")).toHaveCount(28);
    await page.getByRole("button", { name: "最近 24 小时", exact: true }).click();
    await expect(page.getByText("每点 1 小时", { exact: true })).toBeVisible();
    await expect(refresh).toBeEnabled();
    await page.getByLabel("每 60 秒刷新").check();
    const automaticCount = overviewCalls;
    await page.clock.runFor(60001);
    await expect.poll(() => overviewCalls).toBeGreaterThan(automaticCount);
    await expect(refresh).toBeEnabled();
    await page.evaluate(() => {
      Object.defineProperty(document, "hidden", {
        configurable: true,
        get: () => true,
      });
      document.dispatchEvent(new Event("visibilitychange"));
    });
    const hiddenCount = overviewCalls;
    await page.clock.runFor(120001);
    expect(overviewCalls).toBe(hiddenCount);
    await page.evaluate(() => {
      Object.defineProperty(document, "hidden", {
        configurable: true,
        get: () => false,
      });
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await expect.poll(() => overviewCalls).toBeGreaterThan(hiddenCount);
    await expect(refresh).toBeEnabled();
    await expect(page.locator(".request-trend-chart")).toBeVisible();
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({
      path: info.outputPath("overview-desktop.png"),
      fullPage: true,
      animations: "disabled",
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({
      path: info.outputPath("overview-mobile.png"),
      fullPage: true,
      animations: "disabled",
    });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(390);
    await page.route("**/api/admin/live/overview?*", (route) =>
      route.fulfill({
        status: 503,
        contentType: "application/json",
        body: JSON.stringify({ error: { message: "统计读取失败" } }),
      }),
    );
    await page.route("**/api/admin/live/audits?limit=20", (route) =>
      route.fulfill({
        status: 503,
        contentType: "application/json",
        body: JSON.stringify({ error: { message: "审计读取失败" } }),
      }),
    );
    await page.clock.runFor(60001);
    await expect(page.getByRole("alert")).toContainText("统计读取失败");
    await expect(page.getByRole("alert")).toContainText("旧数据");
    await expect(
      page.getByText("最近动态读取失败；已有记录可能过期。", { exact: true }),
    ).toBeVisible();
    await expect(refresh).toBeEnabled();
    await page.unroute("**/api/admin/live/overview?*");
    await page.unroute("**/api/admin/live/audits?limit=20");
    await refresh.click();
    await expect(page.getByRole("alert")).toHaveCount(0);
    await expect(
      page.getByText("最近动态读取失败；已有记录可能过期。", { exact: true }),
    ).toHaveCount(0);
    await expect(refresh).toBeEnabled();
    await page.getByLabel("每 60 秒刷新").uncheck();
    const stopped = overviewCalls;
    await page.clock.runFor(120001);
    expect(overviewCalls).toBe(stopped);
  } finally {
    await new Promise<void>((resolve, reject) => server.close(e => e ? reject(e) : resolve()));
  }
});
