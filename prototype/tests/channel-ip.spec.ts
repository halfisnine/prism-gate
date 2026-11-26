import { test, expect, type Page } from "@playwright/test";
async function openHeaders(page: Page) {
  await page.getByRole("button", { name: "配置", exact: true }).first().click();
  await page.getByRole("button", { name: "请求头与 IP", exact: true }).click();
}
async function importFile(page: Page) {
  await page.getByRole("button", { name: "导入 IP", exact: true }).click();
  await page.getByLabel("上传 IP 文本文件", { exact: false }).setInputFiles({
    name: "ips.txt",
    mimeType: "text/plain",
    buffer: Buffer.from("198.51.100.90\n198.51.100.90\n198.51.100.91"),
  });
  await page
    .getByRole("button", { name: "添加到当前渠道", exact: true })
    .click();
}
test("IP 文件导入和手动换绑随渠道保存，取消编辑不会写入草稿", async ({
  page,
}) => {
  await page.goto("/#channels");
  await expect(page.locator(".nav-item")).toHaveCount(8);
  await openHeaders(page);
  await importFile(page);
  await expect(page.locator(".channel-ip-addresses code")).toHaveCount(14);
  const binding = page
    .locator(".channel-ip-bindings tbody tr")
    .filter({ hasText: "beichen-01" });
  const original = await binding.locator("code").textContent();
  await binding.getByRole("button", { name: "更换 beichen-01 的 IP" }).click();
  await expect(binding.locator("code")).not.toHaveText(original!);
  await page.getByRole("button", { name: "取消", exact: true }).click();
  await openHeaders(page);
  await expect(page.locator(".channel-ip-addresses code")).toHaveCount(12);
  await expect(binding.locator("code")).toHaveText(original!);
  await importFile(page);
  await binding.getByRole("button", { name: "更换 beichen-01 的 IP" }).click();
  const changed = await binding.locator("code").textContent();
  await page
    .getByLabel("删除普通请求头", { exact: false })
    .fill("X-Demo-Trace");
  await page.getByRole("button", { name: "保存草稿", exact: true }).click();
  await openHeaders(page);
  await expect(page.locator(".channel-ip-addresses code")).toHaveCount(14);
  await expect(binding.locator("code")).toHaveText(changed!);
  await expect(page.getByLabel("删除普通请求头", { exact: false })).toHaveValue(
    "X-Demo-Trace",
  );
});
test("新渠道可以先导入 IP 再保存，旧独立页面入口指向渠道管理", async ({
  page,
}) => {
  await page.goto("/#policies");
  await expect(
    page.getByRole("heading", { name: "渠道管理", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "新增渠道", exact: true }).click();
  await page.getByLabel("渠道名称", { exact: true }).fill("演示新渠道");
  await page
    .getByLabel("Base URL", { exact: false })
    .fill("https://new-channel.example");
  await page.getByRole("button", { name: "请求头与 IP", exact: true }).click();
  await importFile(page);
  await expect(page.locator(".channel-ip-addresses code")).toHaveCount(2);
  await page.getByRole("button", { name: "保存草稿", exact: true }).click();
  await page
    .locator("tbody tr")
    .filter({ hasText: "演示新渠道" })
    .getByRole("button", { name: "配置", exact: true })
    .click();
  await page.getByRole("button", { name: "请求头与 IP", exact: true }).click();
  await expect(page.locator(".channel-ip-addresses code")).toHaveCount(2);
  await expect(page.locator(".channel-ip-bindings")).toHaveCount(0);
});
