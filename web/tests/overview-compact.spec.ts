import { expect, test } from "./isolated-service";

const admin = "foundation-test-admin-" + "a".repeat(32);
test.use({ hasTouch: true });

test("概览折线的准确提示、紧凑单行请求与动态、窄屏及空数据", async ({ page }, info) => {
  // Deterministic UI edge cases over the real isolated server; not a statistics computation test.
  const start = Date.parse("2026-12-11T00:00:00Z");
  let empty = false;
  let smallCounts = false;
  await page.route("**/api/admin/live/overview?*", async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const data = body.data;
    const count = new URL(route.request().url()).searchParams.get("range") === "7d" ? 28 : 24;
    data.window_seconds = count === 28 ? 21600 : 3600;
    data.from = new Date(start).toISOString();
    data.to = new Date(start + count * data.window_seconds * 1000).toISOString();
    data.minutes = Array.from({ length: count }, (_, i) => ({
      ...data.totals,
      minute: new Date(start + i * data.window_seconds * 1000).toISOString(),
      requests: empty ? 0 : i === 0 ? (smallCounts ? 10 : 100) : i === count - 1 && !smallCounts ? 17 : 0,
      success: empty ? 0 : i === 0 ? (smallCounts ? 7 : 70) : i === count - 1 && !smallCounts ? 12 : 0,
    }));
    data.key_pool_known = true;
    data.channels = [
      { ...data.totals, id: "channel-overview", name: "【测试】故障渠道 · 503/429", enabled: true, keys: 2, available: 0, unknown: 2, requests: 10, success: 3, attempts: 11, attempt_failed: 8, first_response_ms: 5872, known_first: 1 },
      { ...data.totals, id: "channel-long", name: "一个特别长的渠道名称需要省略而不允许把表格的数据折成两行模型测试专用", enabled: false, keys: 2, available: 0, unknown: 2, requests: 0, success: 0, attempts: 0, attempt_failed: 0, first_response_ms: 0, known_first: 0 },
    ];
    data.totals.requests = empty ? 0 : smallCounts ? 10 : 117;
    data.totals.success = empty ? 0 : smallCounts ? 7 : 82;
    await route.fulfill({ response, json: body });
  });
  await page.route("**/api/admin/live/logs?limit=6*", (route) => route.fulfill({ json: { data: {
    items: [{
      id: "overview-request-id-hidden-1234567890", started_at: new Date(start).toISOString(),
      model: "a-very-long-model-name-should-remain-on-one-line", protocol: "openai_chat",
      channel_id: "channel-overview", channel_name: "一个特别长的渠道名称需要省略避免挤到后面的执行结果列", key_id: "key-long-id", key_name: "Key 01",
      result: "success", status: 200, attempts: 1, duration_ms: 123, source: "model_test",
    }],
  } } }));
  const activity = "很长的模型名称用于验证最近动态在桌面和手机均保持单行并可查看完整名称";
  await page.route("**/api/admin/live/audits?limit=20", (route) => route.fulfill({ json: { data: {
    items: Array.from({ length: 20 }, (_, i) => ({ id: i + 1, created_at: new Date(start).toISOString(),
      action: "model.update", entity_id: "model-id", entity_name: activity })),
  } } }));
  await page.goto("/admin/#overview");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  const buckets = page.locator(".trend-bucket");
  const tooltip = page.getByRole("tooltip");
  await expect(buckets).toHaveCount(24);
  await expect(page.locator(".trend-line")).toHaveCount(3);
  await buckets.first().hover();
  await expect(tooltip).toContainText("100 次");
  await expect(tooltip).toContainText("70 次");
  await expect(tooltip).toContainText("30 次");
  await buckets.nth(1).hover();
  await expect(tooltip.locator("b")).toHaveText(["0 次", "0 次", "0 次"]);
  await buckets.last().focus();
  await page.getByRole("heading", { name: "请求趋势", exact: true }).hover();
  await expect(tooltip.locator("b")).toHaveText(["17 次", "12 次", "5 次"]);
  await page.keyboard.press("Escape");
  await expect(tooltip).toHaveCount(0);

  const requests = page.locator(".overview-requests");
  await expect(requests.getByRole("columnheader", { name: "时间", exact: true })).toBeVisible();
  await expect(requests.locator(".request-id small")).toHaveCount(0);
  await expect(requests.getByText("请求 ID", { exact: false })).toHaveCount(0);
  const checkDensity = async () => {
    const row = requests.locator("tbody tr").first();
    expect((await row.boundingBox())!.height).toBeLessThanOrEqual(40);
    for (const cell of await row.locator("td").all()) {
      expect(await cell.evaluate((el) => getComputedStyle(el).whiteSpace)).toBe("nowrap");
    }
    for (const name of [".compact-request-model", ".compact-request-channel"]) {
      const label = row.locator(name);
      const cell = (await label.locator("..").boundingBox())!;
      const box = (await label.boundingBox())!;
      expect(box.x + box.width).toBeLessThanOrEqual(cell.x + cell.width);
      expect(await label.getAttribute("title")).toBeTruthy();
    }
    const event = page.locator(".overview-activity .log-event").first();
    expect((await event.boundingBox())!.height).toBeLessThanOrEqual(36);
    const text = await event.locator("strong").boundingBox();
    const time = await event.locator("time").boundingBox();
    expect(Math.abs(text!.y + text!.height / 2 - time!.y - time!.height / 2)).toBeLessThanOrEqual(1);
    expect(await event.locator("strong").getAttribute("title")).toContain(activity);
    expect(await event.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  };
  const checkChannelTable = async () => {
    const cells = page.locator(".overview-channels th, .overview-channels td");
    expect(await cells.evaluateAll(items => items.every(el => getComputedStyle(el).whiteSpace === "nowrap"))).toBe(true);
    for (const row of await page.locator(".overview-channels tbody tr").all()) expect((await row.boundingBox())!.height).toBeLessThanOrEqual(40);
    for (const heading of await page.locator(".overview-bottom > .card > .section-heading").all()) expect((await heading.boundingBox())!.height).toBeLessThanOrEqual(40);
    const title = (await page.locator(".overview-channels .section-heading h2").boundingBox())!;
    const hint = (await page.locator(".overview-channels .section-heading > .hint").boundingBox())!;
    expect(title.x + title.width).toBeLessThanOrEqual(hint.x);
  };
  await checkDensity();
  await checkChannelTable();
  await expect(page.locator(".trend-help, .overview-trend .usage-summary")).toHaveCount(0);
  await expect(page.locator(".trend-legend [title]")).toHaveAttribute("title", "未成功包含失败、拒绝、取消和超时");
  await page.locator(".trend-legend [title]").hover();
  for (const width of [1440, 1680, 1920]) {
    await page.setViewportSize({ width, height: 1000 });
    await checkChannelTable();
    const metrics = await page.locator(".overview-metric").evaluateAll(items => items.map(e => e.getBoundingClientRect().height));
    expect(metrics.every(h => h <= 124)).toBe(true);
    for (const pair of [[".overview-trend", ".overview-activity"], ...(width === 1920 ? [[".overview-channels", ".overview-requests"]] : [])]) {
      const left = (await page.locator(pair[0]).boundingBox())!;
      const right = (await page.locator(pair[1]).boundingBox())!;
      expect(Math.abs(left.y - right.y)).toBeLessThanOrEqual(1);
      expect(Math.abs(left.y + left.height - right.y - right.height)).toBeLessThanOrEqual(1);
    }
  }
  await page.getByRole("button", { name: "筛选渠道 一个特别长的渠道名称需要省略而不允许把表格的数据折成两行模型测试专用", exact: true }).click();
  await expect(page.locator(".overview-requests .filter-chip")).toBeVisible();
  await checkChannelTable();
  await page.locator(".overview-requests .filter-chip").click();
  await expect(page.locator(".overview-requests .filter-chip")).toHaveCount(0);
  await expect(page.locator(".log-event")).toHaveCount(6);
  await page.locator(".overview-activity").getByRole("button", { name: "全部" }).click();
  await expect(page.locator(".log-event")).toHaveCount(20);
  expect(await page.locator(".overview-event-list").evaluate(el => el.clientHeight <= 260 && el.scrollHeight > el.clientHeight)).toBe(true);
  await page.locator(".overview-activity").getByRole("button", { name: "收起" }).click();
  await expect(page.locator(".log-event")).toHaveCount(6);
  await page.getByRole("button", { name: "最近 7 天", exact: true }).click();
  await expect(buckets).toHaveCount(28);
  await expect(page.getByText("每点 6 小时", { exact: true })).toBeVisible();
  await buckets.last().hover();
  await expect(tooltip.locator("b")).toHaveText(["17 次", "12 次", "5 次"]);
  await page.screenshot({ path: info.outputPath("overview-desktop.png"), fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await checkDensity();
  await checkChannelTable();
  await buckets.last().tap();
  await expect(tooltip).toBeVisible();
  const chartBox = (await page.locator(".request-trend-chart").boundingBox())!;
  const tipBox = (await tooltip.boundingBox())!;
  expect(tipBox.x).toBeGreaterThanOrEqual(chartBox.x);
  expect(tipBox.x + tipBox.width).toBeLessThanOrEqual(chartBox.x + chartBox.width);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await page.screenshot({ path: info.outputPath("overview-mobile.png"), fullPage: true });
  smallCounts = true;
  await page.getByRole("button", { name: "刷新概览", exact: true }).click();
  await expect(buckets.first()).toHaveAccessibleName(/总请求 10 次/);
  expect((await page.locator(".trend-y-tick").allTextContents()).every((n) => /^\d+$/.test(n))).toBe(true);
  empty = true;
  await page.getByRole("button", { name: "刷新概览", exact: true }).click();
  await expect(page.getByText("暂无请求数据。", { exact: true })).toBeVisible();
  await expect(page.locator(".request-trend-chart")).toHaveCount(0);
});
