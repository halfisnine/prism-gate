import { test, expect, type Page } from "@playwright/test";
const modelRow = (page: Page, name: string) =>
  page
    .locator(".model-table tbody tr")
    .filter({ has: page.getByText(name, { exact: true }) });
async function openSelectedBatch(page: Page, names: string[]) {
  for (const name of names)
    await page
      .getByRole("checkbox", { name: `选择报价模型 ${name}`, exact: true })
      .check();
  await page.getByRole("button", { name: /^批量定价/ }).click();
}
test("表格可按渠道编辑价格，检查保存后仍需发布", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto("/#models");
  await expect(page.getByRole("button", { name: /^批量定价/ })).toBeDisabled();
  await page.getByLabel("报价所属渠道").selectOption("ch-01");
  await expect(page.locator(".model-table tbody tr")).toHaveCount(3);
  await page.getByLabel("gpt-4o 输出报价", { exact: true }).fill("12");
  await expect(
    modelRow(page, "gpt-4o").getByText("未保存", { exact: true }),
  ).toBeVisible();
  await page
    .getByRole("button", { name: "检查并保存草稿", exact: true })
    .click();
  await expect(
    modelRow(page, "gpt-4o").getByText("待发布", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "同步接口预览", exact: true }).click();
  await page
    .getByRole("button", { name: "GET /api/pricing", exact: true })
    .click();
  let prices = JSON.parse(
    (await page.locator(".endpoint-code pre").textContent())!,
  );
  expect(
    prices.data.find((m: { model_name: string }) => m.model_name === "gpt-4o")
      .completion_ratio,
  ).toBe(4);
  await page.getByRole("button", { name: "完成", exact: true }).click();
  await page.locator(".nav-item").filter({ hasText: "草稿与发布" }).click();
  await page.getByRole("button", { name: "发布新版本" }).click();
  await page.getByRole("button", { name: "确认发布", exact: true }).click();
  await page.locator(".nav-item").filter({ hasText: "模型与报价" }).click();
  await page.getByRole("button", { name: "同步接口预览", exact: true }).click();
  await page
    .getByRole("button", { name: "GET /api/pricing", exact: true })
    .click();
  prices = JSON.parse(
    (await page.locator(".endpoint-code pre").textContent())!,
  );
  expect(
    prices.data.find((m: { model_name: string }) => m.model_name === "gpt-4o")
      .completion_ratio,
  ).toBeCloseTo(12 / 2.8);
  expect(errors).toEqual([]);
});
test("批量只包含勾选模型，百分比有明确算例，取消勾选不改价", async ({
  page,
}) => {
  await page.goto("/#models");
  await openSelectedBatch(page, ["gpt-4o", "gpt-4o-mini"]);
  const dialog = page.getByRole("dialog");
  await expect(dialog.locator("tbody tr")).toHaveCount(2);
  await expect(dialog.locator(".batch-explanation")).toContainText(
    "$10.00 × (1 + 20%) = $12.00",
  );
  await expect(dialog.locator(".batch-preview-heading")).toContainText(
    "USD / 百万 Token",
  );
  const skipped = dialog.locator("tbody tr").filter({ hasText: "gpt-4o-mini" });
  await skipped.getByRole("checkbox").uncheck();
  await expect(skipped).toContainText("本次不修改");
  await expect(skipped.locator("td").nth(4)).toHaveText("$0.60");
  await dialog
    .getByRole("button", { name: "保存新报价到草稿", exact: true })
    .click();
  await expect(page.getByLabel("gpt-4o 输出报价", { exact: true })).toHaveValue(
    "12",
  );
  await expect(
    page.getByLabel("gpt-4o-mini 输出报价", { exact: true }),
  ).toHaveValue("0.6");
  await expect(
    page.getByLabel("gpt-4.1 输出报价", { exact: true }),
  ).toHaveValue("8");
});
test("下调范围校验，全部 Token 字段逐项预览，统一设价与存储一致", async ({
  page,
}) => {
  await page.goto("/#models");
  await openSelectedBatch(page, ["gpt-4o"]);
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("怎么调整", { exact: true }).selectOption("down");
  await dialog.getByLabel("下调幅度（%）", { exact: true }).fill("101");
  await expect(dialog.getByText("下调幅度不能超过 100%。")).toBeVisible();
  await expect(
    dialog.getByRole("button", { name: "保存新报价到草稿" }),
  ).toBeDisabled();
  await dialog.getByLabel("下调幅度（%）", { exact: true }).fill("20");
  await expect(dialog.locator("tbody tr").locator("td").nth(4)).toHaveText(
    "$8.00",
  );
  await dialog.getByLabel("调整哪项报价", { exact: true }).selectOption("all");
  await expect(
    dialog.locator("tbody tr").locator("td").nth(2).locator("span"),
  ).toHaveCount(4);
  for (const text of ["输入报价", "输出报价", "缓存读取报价", "缓存写入报价"])
    await expect(
      dialog.locator("tbody tr").getByText(text, { exact: true }),
    ).toBeVisible();
  await dialog.getByLabel("怎么调整", { exact: true }).selectOption("set");
  await dialog
    .getByLabel("金额（USD / 百万 Token）", { exact: true })
    .fill("0.5");
  await expect(
    dialog.locator("tbody tr").locator("td").nth(4).locator("strong"),
  ).toHaveText(["$0.50", "$0.50", "$0.50", "$0.50"]);
  await dialog.getByRole("button", { name: "保存新报价到草稿" }).click();
  for (const label of ["输入报价", "输出报价", "缓存读取报价", "缓存写入报价"])
    await expect(
      page.getByLabel(`gpt-4o ${label}`, { exact: true }),
    ).toHaveValue("0.5");
});
test("按次报价单位清楚，批量调整不更改 Token 模型", async ({ page }) => {
  await page.goto("/#models");
  await page
    .getByLabel("gpt-4o 计费方式", { exact: true })
    .selectOption("call");
  await page.getByLabel("gpt-4o 按次报价", { exact: true }).fill("1.5");
  await page
    .getByRole("button", { name: "检查并保存草稿", exact: true })
    .click();
  await openSelectedBatch(page, ["gpt-4o", "gpt-4o-mini"]);
  const dialog = page.getByRole("dialog");
  await dialog
    .getByLabel("调整哪项报价", { exact: true })
    .selectOption("callPrice");
  await expect(dialog.locator(".batch-preview-heading")).toContainText(
    "USD / 次",
  );
  const token = dialog.locator("tbody tr").filter({ hasText: "gpt-4o-mini" });
  await expect(token.getByRole("checkbox")).toBeDisabled();
  await expect(token).toContainText("计费方式不适用，本次不修改");
  await expect(dialog.locator(".batch-explanation")).toContainText(
    "$1.50 × (1 + 20%) = $1.80",
  );
  await dialog.getByRole("button", { name: "保存新报价到草稿" }).click();
  await expect(page.getByLabel("gpt-4o 按次报价", { exact: true })).toHaveValue(
    "1.8",
  );
  await expect(
    page.getByLabel("gpt-4o-mini 输入报价", { exact: true }),
  ).toHaveValue("0.15");
});
test("未保存的行不会被批量操作隐式保存，金额缺失会阻止保存", async ({
  page,
}) => {
  await page.goto("/#models");
  await page.getByLabel("gpt-4o 输出报价", { exact: true }).fill("");
  await page
    .getByRole("button", { name: "检查并保存草稿", exact: true })
    .click();
  await expect(
    page.getByText("gpt-4o 的输出报价需要填写大于或等于 0 的金额。"),
  ).toBeVisible();
  await page.getByLabel("gpt-4o 输出报价", { exact: true }).fill("12");
  await page
    .getByRole("checkbox", { name: "选择报价模型 gpt-4o-mini", exact: true })
    .check();
  await page.getByRole("button", { name: /^批量定价/ }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(
    page.getByText(
      "表格里还有未保存的修改。请先检查并保存草稿，再执行批量定价。",
    ),
  ).toBeVisible();
  await page.getByRole("button", { name: "放弃修改", exact: true }).click();
  await expect(page.getByLabel("gpt-4o 输出报价", { exact: true })).toHaveValue(
    "10",
  );
});
test("手机报价筛选和批量弹窗不使页面横向溢出", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/#models");
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.getByLabel("报价所属渠道").selectOption("ch-01");
  await page
    .getByRole("button", { name: "选择当前筛选的模型", exact: true })
    .click();
  await page.getByRole("button", { name: /^批量定价/ }).click();
  await expect(page.getByRole("dialog").locator("tbody tr")).toHaveCount(3);
  expect(
    await page.getByRole("dialog").evaluate((el) => el.scrollWidth),
  ).toBeLessThanOrEqual(362);
});
