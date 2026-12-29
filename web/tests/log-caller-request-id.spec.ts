import { test, expect } from "./isolated-service";

const admin = "foundation-test-admin-" + "a".repeat(32);
const upstream = "foundation-test-upstream-a-" + "b".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };

test("Silvermoon请求ID精确筛选、分页、CSV、组合条件与重置", async ({ page, request }, info) => {
  const caller = "Silvermoon_ui-20261228.A1";
  const before = (await (await request.get("/api/admin/live/draft", { headers })).json()).data;
  // Real gateway capture and asynchronous persistence, with no supplier calls.
  for (let i = 0; i < 53; i++) {
    const response = await request.post("/v1/chat/completions", {
      headers: { Authorization: `Bearer ${upstream}`, "X-Silvermoon-Request-ID": i < 52 ? caller : caller + "-other", "X-Diagnostic-Trace-ID": caller },
      data: { model: `caller-model-${i}`, messages: [{ role: "user", content: "local caller filter test" }] },
    });
    expect(response.status()).toBe(404);
  }
  await expect.poll(async () => {
    const response = await request.get(`/api/admin/live/logs?source=all&limit=100&caller_request_id=${caller}`, { headers });
    expect(response.status()).toBe(200);
    return (await response.json()).data.items.length;
  }).toBe(52);
  await page.goto("/admin/#logs");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  const input = page.getByLabel("Silvermoon 请求 ID", { exact: true });
  const rows = page.locator(".request-row");
  await expect(rows).toHaveCount(50);
  const apply = async (value: string) => {
    const response = page.waitForResponse(r => {
      const u = new URL(r.url());
      return u.pathname === "/api/admin/live/logs" && u.searchParams.get("caller_request_id") === value && !u.searchParams.has("before");
    });
    await input.fill(value);
    await input.press("Enter");
    expect((await response).status()).toBe(200);
  };
  await apply(caller);
  await expect(rows).toHaveCount(50);
  await expect(rows.first()).toContainText("caller-model-51");
  const next = page.waitForResponse(r => {
    const u = new URL(r.url());
    return u.pathname === "/api/admin/live/logs" && u.searchParams.get("caller_request_id") === caller && u.searchParams.has("before");
  });
  await page.getByRole("button", { name: "下一页", exact: true }).click();
  expect((await next).status()).toBe(200);
  await expect(rows).toHaveCount(2);
  const downloading = page.waitForEvent("download");
  await page.getByRole("button", { name: "导出本页 CSV", exact: true }).click();
  const stream = await (await downloading).createReadStream();
  let csv = "";
  for await (const chunk of stream!) csv += chunk.toString();
  expect(csv).toContain("caller-model-0");
  expect(csv).toContain("caller-model-1");
  expect(csv).not.toContain("caller-model-52");
  expect(csv.trim().split("\r\n")).toHaveLength(3);
  await apply("Silvermoon_ui-20261228");
  await expect(page.getByText("暂无请求记录。", { exact: true })).toBeVisible();
  await apply(caller.toLowerCase());
  await expect(page.getByText("暂无请求记录。", { exact: true })).toBeVisible();
  await apply(" " + caller + " ");
  await expect(rows).toHaveCount(50);
  const gatewayID = await rows.first().locator(".request-id small").innerText();
  await page.getByLabel("日志请求 ID", { exact: true }).fill(gatewayID);
  await input.press("Enter");
  await expect(rows).toHaveCount(1);
  await page.getByLabel("日志协议", { exact: true }).selectOption("anthropic_messages");
  await input.press("Enter");
  await expect(page.getByText("暂无请求记录。", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "重置筛选", exact: true }).click();
  await expect(input).toHaveValue("");
  await expect(page.getByLabel("日志请求 ID", { exact: true })).toHaveValue("");
  await expect(rows).toHaveCount(50);
  for (const width of [1920, 1600, 1440, 390]) {
    await page.setViewportSize({ width, height: width === 390 ? 844 : 1000 });
    await expect(input).toBeVisible();
    expect(await page.locator(".log-filters").evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
    expect(await page.locator(".log-filter-label").evaluateAll(els => els.every(el => el.scrollWidth <= el.clientWidth + 1))).toBe(true);
    await page.screenshot({ path: info.outputPath(`log-caller-${width}.png`), fullPage: true });
  }
  const after = (await (await request.get("/api/admin/live/draft", { headers })).json()).data;
  expect(after).toEqual(before);
});
