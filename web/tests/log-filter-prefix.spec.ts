import { test, expect } from "./isolated-service";

const admin = "foundation-test-admin-" + "a".repeat(32);
const upstream = "foundation-test-upstream-a-" + "b".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };

test("请求 ID 前缀定位、时间范围与紧凑筛选在桌面和手机可用", async ({ page, request }, info) => {
  const response = await request.post("/v1/chat/completions", {
    headers: { Authorization: `Bearer ${upstream}`, "Content-Type": "application/json" },
    data: "{",
  });
  expect(response.status()).toBe(400);
  const id = (await response.json()).request_id as string;
  expect(id).toMatch(/^[a-f0-9]{32}$/);
  await expect.poll(async () => {
    const r = await request.get(`/api/admin/logs?id=${id}`, { headers });
    expect(r.status()).toBe(200);
    return (await r.json()).data.items.length;
  }).toBe(1);
  await page.goto("/admin/#logs");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  const form = page.locator(".log-filters");
  await expect(form.locator('label').filter({has: page.getByLabel("日志请求 ID", {exact: true})}).getByText("前缀匹配", {exact: true})).toBeVisible();
  const input = page.getByLabel("日志请求 ID", { exact: true });
  await input.fill(` ${id.slice(0, 8).toUpperCase()} `);
  const filtered = page.waitForResponse(r => new URL(r.url()).pathname === "/api/admin/live/logs" && new URL(r.url()).searchParams.has("id"));
  await input.press("Enter");
  expect((await filtered).status()).toBe(200);
  await expect(page.locator(".request-row")).toHaveCount(1);
  await page.getByRole("button", { name: "详情", exact: true }).click();
  const detail = page.getByRole("dialog", { name: "请求详情", exact: true });
  await expect(detail.getByText(id, { exact: true })).toBeVisible();
  await detail.getByRole("button", { name: "关闭弹窗", exact: true }).click();
  const start = page.getByLabel("日志开始时间", { exact: true });
  const end = page.getByLabel("日志结束时间", { exact: true });
  await expect(start).toBeVisible();
  await expect(end).toBeVisible();
  await start.fill(new Date(Date.now() - 3600_000).toISOString().slice(0, 16));
  await end.fill(new Date(Date.now() + 3600_000).toISOString().slice(0, 16));
  const timed = page.waitForResponse(r => {
    const u = new URL(r.url());
    return u.pathname === "/api/admin/live/logs" && u.searchParams.has("from") && u.searchParams.has("to");
  });
  await page.getByRole("button", { name: "筛选", exact: true }).click();
  expect((await timed).status()).toBe(200);
  await expect(page.locator(".request-row")).toHaveCount(1);
  await page.setViewportSize({ width: 1600, height: 1000 });
  await expect(page.getByLabel("Silvermoon 请求 ID", { exact: true })).toBeVisible();
  await expect(form.locator('input, select, .log-filter-actions button')).toHaveCount(12);
  const top = await form.locator('input, select, .log-filter-actions button').evaluateAll(nodes => nodes.map(n => Math.round(n.getBoundingClientRect().top)));
  expect(new Set(top).size).toBe(1);
  for (const [label, max] of [["请求来源", 100], ["日志协议", 100], ["日志结果", 120]] as const) {
    expect(await page.getByLabel(label, { exact: true }).evaluate(el => el.getBoundingClientRect().width)).toBeLessThanOrEqual(max);
  }
  expect(await form.locator('.log-time-range').evaluate(el => el.getBoundingClientRect().width)).toBeGreaterThanOrEqual(380);
  for (const width of [1920, 1699, 1600, 1440, 1280, 1100, 942, 768, 390]) {
    await page.setViewportSize({ width, height: 1000 });
    expect(await form.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
    for (const field of [start, end]) {
      await expect(field).toBeVisible();
      expect(await field.evaluate(el => {
        const r = el.getBoundingClientRect();
        return r.left >= 0 && r.right <= document.documentElement.clientWidth && r.width >= 150;
      })).toBe(true);
    }
    if ([1920, 1600, 390].includes(width)) await page.screenshot({ path: info.outputPath(`log-filter-${width}.png`), fullPage: true, animations: "disabled" });
  }
  await start.fill("");
  await end.fill(new Date(Date.now() - 7200_000).toISOString().slice(0, 16));
  await page.getByRole("button", { name: "筛选", exact: true }).click();
  await expect(page.getByText("暂无请求记录。", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "重置筛选", exact: true }).click();
  await expect(input).toHaveValue("");
  await expect(start).toHaveValue("");
  await expect(end).toHaveValue("");
  await expect(page.locator(".request-row")).toHaveCount(1);
});
