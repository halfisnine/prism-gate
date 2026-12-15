import { test, expect, type APIRequestContext, type Page } from "./isolated-service";
const admin = "foundation-test-admin-" + "a".repeat(32), headers = { Authorization: `Bearer ${admin}` };
test.use({ timezoneId: "Asia/Shanghai" });
async function read(r: APIRequestContext, path: string) { const res = await r.get("/api/admin/live/" + path, { headers }); expect(res.status()).toBe(200); return (await res.json()).data; }
async function seed(r: APIRequestContext, count: number) { for (let i = 0; i < count; i++) expect((await r.post("/api/admin/live/session", { headers })).status()).toBe(200); }
async function login(page: Page) { await page.goto("/admin/#runtime"); await page.getByLabel("管理员 Key", { exact: true }).fill(admin); await page.getByRole("button", { name: "登录", exact: true }).click(); }
const local = (date: Date) => new Date(date.getTime() + 8 * 3600000).toISOString().slice(0, 19);

test("审计三页往返、操作与本地时间组合筛选、重置及紧凑单行", async ({ page, request }, info) => {
  test.setTimeout(60000);
  await seed(request, 45);
  let draft = await read(request, "draft");
  for (let i = 0; i < 2; i++) {
    const res = await request.patch("/api/admin/live/draft", { headers, data: { draft_revision: draft.revision, settings: { ...draft.config.settings, timeouts: { ...draft.config.settings.timeouts, total_seconds: 1400 + i } } } });
    expect(res.status()).toBe(200); draft = (await res.json()).data;
  }
  await login(page);
  const card = page.getByRole("region", { name: "操作审计", exact: true }), rows = card.locator("tbody tr"), nav = card.getByRole("navigation", { name: "审计分页" });
  await card.getByRole("button", { name: "读取最近20条操作", exact: true }).click();
  const all = (await read(request, "audits?limit=100")).items;
  const ids = () => rows.evaluateAll(es => es.map(e => Number(e.getAttribute("data-audit-id"))));
  await expect.poll(ids).toEqual(all.slice(0, 20).map((a: any) => a.id));
  await expect(nav).toContainText("第 1 页 · 本页 20 条"); await expect(nav.getByRole("button", { name: "上一页", exact: true })).toBeDisabled();
  await nav.getByRole("button", { name: "下一页", exact: true }).click(); await expect.poll(ids).toEqual(all.slice(20, 40).map((a: any) => a.id));
  await nav.getByRole("button", { name: "上一页", exact: true }).click(); await expect.poll(ids).toEqual(all.slice(0, 20).map((a: any) => a.id));
  await nav.getByRole("button", { name: "下一页", exact: true }).click(); await expect(nav).toContainText("第 2 页");
  await nav.getByRole("button", { name: "下一页", exact: true }).click(); await expect.poll(ids).toEqual(all.slice(40).map((a: any) => a.id)); await expect(nav.getByRole("button", { name: "下一页", exact: true })).toBeDisabled();
  await nav.getByRole("button", { name: "首页", exact: true }).click(); await expect(nav).toContainText("第 1 页");

  const from = new Date(Math.floor(Date.now() / 1000) * 1000 - 3600000), to = new Date(from.getTime() + 7200000);
  await card.getByLabel("审计操作", { exact: true }).selectOption("admin.login");
  await card.getByLabel("审计开始时间").fill(local(from)); await card.getByLabel("审计结束时间").fill(local(to));
  const filtered = page.waitForResponse(r => { const u = new URL(r.url()); return u.pathname.endsWith("/audits") && u.searchParams.get("action") === "admin.login"; });
  await card.getByRole("button", { name: "筛选", exact: true }).click();
  const response = await filtered, query = new URL(response.url()); expect(response.status()).toBe(200); expect(query.searchParams.get("from")).toBe(from.toISOString()); expect(query.searchParams.get("to")).toBe(to.toISOString()); expect(query.searchParams.has("cursor")).toBe(false);
  const logins = all.filter((a: any) => a.action === "admin.login"); await expect.poll(ids).toEqual(logins.slice(0, 20).map((a: any) => a.id));
  // Editing a condition does not silently change the active paginated query.
  await card.getByLabel("审计操作").selectOption("settings.update");
  await nav.getByRole("button", { name: "下一页", exact: true }).click(); await expect.poll(ids).toEqual(logins.slice(20, 40).map((a: any) => a.id));
  await card.getByRole("button", { name: "筛选", exact: true }).click(); await expect.poll(ids).toEqual(all.filter((a: any) => a.action === "settings.update").map((a: any) => a.id)); await expect(nav).toContainText("第 1 页 · 本页 2 条");
  await card.getByRole("button", { name: "重置", exact: true }).click(); await expect.poll(ids).toEqual(all.slice(0, 20).map((a: any) => a.id));
  await expect(card.getByLabel("审计操作")).toHaveValue(""); await expect(card.getByLabel("审计开始时间")).toHaveValue(""); await expect(card.getByLabel("审计结束时间")).toHaveValue("");
  for (const width of [1440, 942, 390]) {
    await page.setViewportSize({ width, height: 1000 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    expect(await rows.locator("td").evaluateAll(es => es.every(e => getComputedStyle(e).whiteSpace === "nowrap"))).toBe(true);
    const action = card.getByLabel("审计操作"), box = await action.boundingBox(); expect(box!.height).toBeLessThanOrEqual(32);
    await card.screenshot({ path: info.outputPath(`audit-query-${width}.png`) });
  }
  expect(await read(request, "draft")).toEqual(draft);
});

test("审计翻页及筛选失败保留原结果与输入，可重试；非法时间及空结果", async ({ page, request }) => {
  await seed(request, 25); const before = await read(request, "draft"); await login(page);
  const card = page.getByRole("region", { name: "操作审计", exact: true }), nav = card.getByRole("navigation", { name: "审计分页" }), rows = card.locator("tbody tr");
  await card.getByRole("button", { name: "读取最近20条操作", exact: true }).click(); await expect(rows).toHaveCount(20);
  const first = await rows.first().getAttribute("data-audit-id");
  await page.route("**/api/admin/live/audits?**", r => r.fulfill({ status: 503, json: { error: { message: "审计查询暂时失败" } } }));
  await nav.getByRole("button", { name: "下一页", exact: true }).click(); await expect(card.getByRole("alert")).toContainText("审计查询暂时失败"); await expect(nav).toContainText("第 1 页"); await expect(rows.first()).toHaveAttribute("data-audit-id", first!);
  await page.unroute("**/api/admin/live/audits?**"); await nav.getByRole("button", { name: "下一页", exact: true }).click(); await expect(nav).toContainText("第 2 页 · 本页 6 条");
  const second = await rows.first().getAttribute("data-audit-id");
  await page.route("**/api/admin/live/audits?**", r => r.abort()); await card.getByLabel("审计操作").selectOption("channel.delete"); await card.getByRole("button", { name: "筛选", exact: true }).click(); await expect(card.getByRole("alert")).toBeVisible();
  await expect(card.getByLabel("审计操作")).toHaveValue("channel.delete"); await expect(nav).toContainText("第 2 页"); await expect(rows.first()).toHaveAttribute("data-audit-id", second!);
  await page.unroute("**/api/admin/live/audits?**"); await card.getByRole("button", { name: "筛选", exact: true }).click(); await expect(card.getByText("没有符合条件的操作记录。", { exact: true })).toBeVisible(); await expect(nav).toContainText("第 1 页 · 本页 0 条");
  await expect(nav.getByRole("button", { name: "上一页", exact: true })).toBeDisabled(); await expect(nav.getByRole("button", { name: "下一页", exact: true })).toBeDisabled();
  let queries = 0; page.on("request", r => { if (r.url().includes("/audits?")) queries++; });
  await card.getByLabel("审计开始时间").fill("2026-12-16T12:00:00"); await card.getByLabel("审计结束时间").fill("2026-12-15T12:00:00"); await card.getByRole("button", { name: "筛选", exact: true }).click(); await expect(card.getByRole("alert")).toContainText("开始时间不能晚于结束时间"); expect(queries).toBe(0);
  expect(await read(request, "draft")).toEqual(before);
});
