import { test, expect } from "@playwright/test";
const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
test("欠费识别规则保存重读、受限正则拒绝及紧凑手机布局", async ({
  page,
  request,
}, info) => {
  await page.goto("/admin/#channels");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByRole("button", { name: "新增渠道", exact: true }).click();
  const editor = page.getByRole("dialog", { name: "新增下游渠道" });
  await editor.getByLabel("渠道名称", { exact: true }).fill("quota-browser");
  await editor
    .getByLabel("Base URL", { exact: true })
    .fill("https://quota.example.test");
  await editor.getByRole("button", { name: "调度策略", exact: true }).click();
  await editor
    .locator("summary")
    .filter({ hasText: "欠费识别补充规则" })
    .click();
  await editor
    .getByRole("button", { name: "添加欠费识别规则", exact: true })
    .click();
  await editor.getByLabel("规则1消息", { exact: true }).fill("^quota.*");
  await editor.getByLabel("使用有界 RE2 正则", { exact: true }).check();
  await editor
    .getByRole("button", { name: "保存渠道草稿", exact: true })
    .click();
  await expect(editor.getByRole("alert")).toBeVisible();
  await expect(editor.getByLabel("规则1消息", { exact: true })).toHaveValue(
    "^quota.*",
  );
  await editor
    .getByLabel("规则1消息", { exact: true })
    .fill("^Account funds exhausted: [0-9.]+$");
  await editor.getByLabel("规则1状态", { exact: true }).fill("403");
  await editor.getByLabel("规则1错误码", { exact: true }).fill("wallet_empty");
  await page.screenshot({ path: info.outputPath("quota-desktop.png") });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.screenshot({ path: info.outputPath("quota-mobile.png") });
  await editor
    .getByRole("button", { name: "保存渠道草稿", exact: true })
    .click();
  await expect(editor).not.toBeVisible();
  const d = (await (await request.get("/api/admin/draft", { headers })).json())
    .data;
  const ch = d.config.channels.find((c: any) => c.name === "quota-browser");
  expect(ch.quota_rules).toHaveLength(1);
  expect(ch.quota_rules[0]).toMatchObject({
    enabled: true,
    regex: true,
    statuses: [403],
    codes: ["wallet_empty"],
    message: "^Account funds exhausted: [0-9.]+$",
    reason: "balance",
  });
  await page
    .locator(".channel-group")
    .filter({ hasText: "quota-browser" })
    .getByRole("button", { name: "配置与 Key 池", exact: true })
    .click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  const edit = page.getByRole("dialog", { name: "渠道配置与凭据池" });
  await edit.getByRole("button", { name: "调度策略", exact: true }).click();
  await edit.locator("summary").filter({ hasText: "欠费识别补充规则" }).click();
  await expect(edit.getByLabel("规则1消息", { exact: true })).toHaveValue(
    ch.quota_rules[0].message,
  );
  await edit.getByRole("button", { name: "取消", exact: true }).click();
});
