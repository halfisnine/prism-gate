import { test, expect } from "@playwright/test";
const admin = "foundation-test-admin-" + "a".repeat(32);

test("真实管理员鉴权、空库读取、退出与刷新不保存凭证", async ({
  page,
  request,
}) => {
  const anonymous = await request.get("/api/admin/draft");
  expect(anonymous.status()).toBe(401);
  await page.goto("/admin/");
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
  await page.getByLabel("管理员 Key").fill("invalid-key");
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("凭证无效");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "运行概览", exact: true }),
  ).toBeVisible();
  const configResponse = await request.get("/api/admin/draft", {
    headers: { Authorization: `Bearer ${admin}` },
  });
  const body = await configResponse.json();
  expect(body.data.config.channels).toEqual([]);
  expect(body.data.config.keys).toEqual([]);
  expect(body.data.revision).toBe(1);
  await page.getByRole("link", { name: "渠道管理", exact: true }).click();
  await expect(page.getByRole("heading", { name: "暂无渠道" })).toBeVisible();
  expect(
    await page.evaluate(() => ({
      local: localStorage.length,
      session: sessionStorage.length,
    })),
  ).toEqual({ local: 0, session: 0 });
  await page.reload();
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
  await expect(page.getByLabel("管理员 Key")).toHaveValue("");
});

test("真实状态缓存、持久初始版本、手机导航与未实现接口", async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/admin/");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "运行概览", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "打开导航" }).click();
  await page.getByRole("link", { name: "系统状态", exact: true }).click();
  await expect(page.getByText("go1.26.10", { exact: true })).toBeVisible();
  await expect(page.getByText("否 · 当前阶段未实现转发")).toBeVisible();
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  const headers = { Authorization: `Bearer ${admin}` };
  const first = await (
    await request.get("/api/admin/runtime", { headers })
  ).json();
  const second = await (
    await request.get("/api/admin/runtime", { headers })
  ).json();
  expect(first.data.sampled_at).toBe(second.data.sampled_at);
  expect(first.data.capabilities.inference).toBe(false);
  expect((await request.get("/readyz")).status()).toBe(503);
  const write = await request.patch("/api/admin/draft", { headers, data: {} });
  expect(write.status()).toBe(501);
  await page.getByRole("button", { name: "打开导航" }).click();
  await page.getByRole("link", { name: "草稿与发布", exact: true }).click();
  await expect(
    page.getByRole("cell", { name: "初始空配置", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "退出", exact: true }).click();
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
});
