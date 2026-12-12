import { test, expect } from "./isolated-service";
const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };

test("真实旧资源保留、回收入口、版本冲突与手机布局", async ({ page, request }, info) => {
  const draft = async () => (await (await request.get("/api/admin/live/draft", { headers })).json()).data;
  let d = await draft();
  const created = await request.post("/api/admin/live/channels", { headers, data: {
    draft_revision: d.revision, name: "lifecycle-browser", adapter: "newapi", base_url: "https://example.test", enabled: true,
    protocols: ["openai_chat"], timeouts: {}, error_rules: [],
    ip_rewrite: { enabled: true, headers: ["X-Real-IP"], addresses: ["192.0.2.220"] },
  }});
  expect(created.status()).toBe(200);
  d = (await created.json()).data;
  const ch = d.config.channels.at(-1).id;
  const imported = await request.post("/api/admin/live/keys/import", { headers, data: {
    draft_revision: d.revision, channel_id: ch, format: "single", content: "lifecycle-browser-key",
  }});
  expect(imported.status()).toBe(200);
  const key = (await imported.json()).data.items[0].key_id;
  const reservations = await request.get(`/api/admin/live/keys/${key}/reservations`, { headers });
  expect(reservations.status()).toBe(200);
  expect((await reservations.json()).data[0].reason).toBe("当前发布引用");
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: width === 390 ? 844 : 1000 });
    await page.goto("/admin/#runtime");
    await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
    await page.getByRole("button", { name: "登录", exact: true }).click();
    await expect(page.getByRole("heading", { name: "旧资源保留与回收" })).toBeVisible();
    await page.getByRole("button", { name: "查看版本保留", exact: true }).click();
    await expect(page.getByRole("columnheader", { name: "保留至", exact: true })).toBeVisible();
    await expect(page.getByRole("cell", { name: "活动版本", exact: true })).toBeVisible();
    await page.getByRole("button", { name: "回收已到期资源", exact: true }).click();
    await expect(page.getByRole("status")).toContainText("未满足条件的资源继续保留");
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await page.screenshot({ path: info.outputPath(`lifecycle-${width}.png`), fullPage: true, animations: "disabled" });
    // Authoritative CAS rejects another tab's newer draft, preserving the UI.
    d = await draft();
    const changed = await request.patch("/api/admin/live/draft", { headers, data: { draft_revision: d.revision, settings: {...d.config.settings,timeouts:{...d.config.settings.timeouts,total_seconds:d.config.settings.timeouts.total_seconds+1}} } });
    expect(changed.status()).toBe(200);
    await page.getByRole("button", { name: "回收已到期资源", exact: true }).click();
    await expect(page.getByRole("alert")).toBeVisible();
    await page.getByRole("button", { name: "退出", exact: true }).click();
  }
});
