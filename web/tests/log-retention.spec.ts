import { test, expect } from "./isolated-service";

const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };

test("管理员动态保留期：验证、保存重读、缩短确认、失败与冲突保留及日志同步", async ({ page, request }, info) => {
  const live = async () => {
    const r = await request.get("/api/admin/live/draft", { headers });
    expect(r.status()).toBe(200);
    return (await r.json()).data;
  };
  const initial = await live();
  await page.goto("/admin/#settings");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByRole("button", { name: "日志与保留", exact: true }).click();
  const days = page.getByLabel("请求日志保留天数", { exact: true });
  const save = page.getByRole("button", { name: "保存并生效", exact: true });
  const saved = async (status: number) => {
    const r = page.waitForResponse(r => new URL(r.url()).pathname === "/api/admin/live/draft" && r.request().method() === "PATCH");
    await save.click();
    expect((await r).status()).toBe(status);
  };
  await expect(days).toHaveValue("7");
  for (const invalid of ["0", "366", "1.5"]) {
    await days.fill(invalid);
    await save.click();
    await expect(page.getByRole("alert")).toContainText("1至365天的整数");
    expect((await live()).revision).toBe(initial.revision);
  }
  await days.fill("30");
  expect((await live()).revision).toBe(initial.revision);
  await saved(200);
  await expect(save).toBeDisabled();
  const thirty = await live();
  expect(thirty.config.settings.request_log_retention_days).toBe(30);
  expect(thirty.config.channels).toEqual(initial.config.channels);
  expect(thirty.config.models).toEqual(initial.config.models);
  await page.reload();
  await page.getByRole("button", { name: "日志与保留", exact: true }).click();
  await expect(days).toHaveValue("30");
  await expect(page.locator(".settings-content")).toContainText("保留 30 天");
  // Canceling the destructive reduction leaves both input and live policy intact.
  await days.fill("3");
  const canceled = page.waitForEvent("dialog");
  const click = save.click();
  const dialog = await canceled;
  expect(dialog.message()).toContain("清理后无法");
  await dialog.dismiss();await click;
  expect((await live()).revision).toBe(thirty.revision);
  await expect(days).toHaveValue("3");
  page.once("dialog", d => d.accept());
  await saved(200);
  await expect(save).toBeDisabled();
  expect((await live()).config.settings.request_log_retention_days).toBe(3);
  await days.fill("14");
  await page.route("**/api/admin/live/draft", route => route.request().method() === "PATCH" ? route.abort() : route.continue(), { times: 1 });
  await save.click();
  await expect(page.getByRole("alert")).toBeVisible();
  await expect(days).toHaveValue("14");
  expect((await live()).config.settings.request_log_retention_days).toBe(3);
  // A real concurrent settings save makes the browser's revision stale.
  let d = await live();
  const r = await request.patch("/api/admin/live/draft", { headers, data: { draft_revision: d.revision, settings: { ...d.config.settings, request_log_retention_days: 10 } } });
  expect(r.status()).toBe(200);
  await saved(409);
  await expect(page.getByRole("alert")).toBeVisible();
  await expect(days).toHaveValue("14");
  expect((await live()).config.settings.request_log_retention_days).toBe(10);
  await page.getByRole("button", { name: "放弃修改", exact: true }).click();
  await page.reload();
  await page.getByRole("button", { name: "日志与保留", exact: true }).click();
  await expect(days).toHaveValue("10");
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 1000 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await expect(days).toBeVisible();
    await expect(save).toBeVisible();
    await expect.poll(async () => days.evaluate(el => {
      const bounds = el.getBoundingClientRect();
      return bounds.left >= 0 && bounds.right <= innerWidth;
    })).toBe(true);
    await page.screenshot({ path: info.outputPath(`log-retention-${width}.png`), fullPage: true, animations: "disabled" });
  }
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto("/admin/#logs");
  await expect(page.getByText("快照留存：10 天", { exact: true })).toBeVisible();
  await expect(page.getByText("请求与快照保留策略：10 天", { exact: true })).toBeVisible();
  const audits = await request.get("/api/admin/live/audits?action=settings.update", { headers });
  expect(audits.status()).toBe(200);
  expect((await audits.json()).data.items).toHaveLength(3);
});
