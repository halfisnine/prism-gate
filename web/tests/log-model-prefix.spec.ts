import { test, expect } from "./isolated-service";

const admin = "foundation-test-admin-" + "a".repeat(32);
const upstream = "foundation-test-upstream-a-" + "b".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };

test("日志模型前缀、精确切换、分页与本页CSV使用同一筛选", async ({ page, request }, info) => {
  const draft = async () => {
    const r = await request.get("/api/admin/live/draft", { headers });
    expect(r.status()).toBe(200);
    return (await r.json()).data;
  };
  const before = await draft();
  // Unconfigured names exercise real request logging without any supplier call.
  const names = ["[ais-次B]gemini", ...Array.from({length: 51}, (_, i) => `[ais-次B]gemini-${i}`), "other-[ais-次B]gemini"];
  for (const model of names) {
    const r = await request.post("/v1/chat/completions", {
      headers: { Authorization: `Bearer ${upstream}` },
      data: { model, messages: [{ role: "user", content: "local prefix test" }] },
    });
    expect(r.status()).toBe(404);
  }
  await expect.poll(async () => {
    const r = await request.get("/api/admin/live/logs?source=all&limit=100", { headers });
    expect(r.status()).toBe(200);
    return (await r.json()).data.items.length;
  }).toBe(53);
  await page.goto("/admin/#logs");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  const input = page.getByLabel("日志模型名称", { exact: true });
  const mode = page.getByRole("button", { name: "切换模型名称匹配方式", exact: true });
  const rows = page.locator(".request-row");
  const apply = async (name: string, match: string) => {
    const response = page.waitForResponse(r => {
      const u = new URL(r.url());
      return u.pathname === "/api/admin/live/logs" && u.searchParams.get("model") === name && u.searchParams.get("model_match") === match && !u.searchParams.has("before");
    });
    await input.press("Enter");
    expect((await response).status()).toBe(200);
  };
  await expect(mode).toHaveText("前缀匹配");
  await input.fill("[ais-次B]");
  await apply("[ais-次B]", "prefix");
  await expect(rows).toHaveCount(50);
  expect(await rows.allTextContents()).toEqual(expect.arrayContaining([expect.stringContaining("[ais-次B]gemini-50")]));
  const nextResponse = page.waitForResponse(r => new URL(r.url()).pathname === "/api/admin/live/logs" && new URL(r.url()).searchParams.has("before"));
  await page.getByRole("button", { name: "下一页", exact: true }).click();
  const next = await nextResponse;
  expect(new URL(next.url()).searchParams.get("model_match")).toBe("prefix");
  const secondPage = (await next.json()).data.items;
  await expect(rows).toHaveCount(2);
  const downloadEvent = page.waitForEvent("download");
  await page.getByRole("button", { name: "导出本页 CSV", exact: true }).click();
  const stream = await (await downloadEvent).createReadStream();
  if (!stream) throw Error("Missing CSV");
  let csv = "";
  for await (const part of stream) csv += part.toString();
  expect(csv.trim().split("\r\n")).toHaveLength(3);
  for (const row of secondPage) expect(csv).toContain(row.id);
  expect(csv).not.toContain("other-[ais-次B]");
  // A pending mode change does not silently alter the displayed result.
  await mode.click();
  await expect(mode).toHaveText("精确匹配");
  await expect(rows).toHaveCount(2);
  await input.fill("[ais-次B]gemini");
  await apply("[ais-次B]gemini", "exact");
  await expect(rows).toHaveCount(1);
  await expect(page.getByRole("button", { name: "下一页", exact: true })).toBeDisabled();
  await mode.click();
  await input.fill(" [AIS-次B]GEMINI ");
  await apply(" [AIS-次B]GEMINI ", "prefix");
  await expect(rows).toHaveCount(50);
  await page.getByLabel("日志协议", { exact: true }).selectOption("anthropic_messages");
  const combined = page.waitForResponse(r => new URL(r.url()).searchParams.get("protocol") === "anthropic_messages");
  await page.getByRole("button", { name: "筛选", exact: true }).click();
  expect((await combined).status()).toBe(200);
  await expect(page.getByText("暂无请求记录。", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "重置筛选", exact: true }).click();
  await expect(input).toHaveValue("");
  await expect(mode).toHaveText("前缀匹配");
  await expect(rows).toHaveCount(50);
  for (const width of [1600, 390]) {
    await page.setViewportSize({ width, height: 1000 });
    await expect(mode).toBeVisible();
    expect(await page.locator(".log-filters").evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
    await page.screenshot({ path: info.outputPath(`log-model-prefix-${width}.png`), fullPage: true });
  }
  expect(await draft()).toEqual(before);
});
