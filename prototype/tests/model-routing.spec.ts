import { test, expect, type Page } from "@playwright/test";
const row = (page: Page) =>
  page
    .locator(".model-table tbody tr")
    .filter({ has: page.getByText("qwen3-max", { exact: true }) });
async function openModel(page: Page) {
  await page.goto("/#models");
  await row(page).getByRole("button", { name: "编辑", exact: true }).click();
}
async function publish(page: Page) {
  await page.locator(".nav-item").filter({ hasText: "草稿与发布" }).click();
  await page.getByRole("button", { name: "发布新版本" }).click();
  await page.getByRole("button", { name: "确认发布", exact: true }).click();
}
test("一个渠道的三个目标可按权重或轮询分配，发布后保留配置", async ({
  page,
}) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await openModel(page);
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByLabel("绑定渠道", { exact: false })).toHaveCount(1);
  await expect(dialog.getByLabel("绑定渠道", { exact: false })).toHaveValue(
    "ch-04",
  );
  await expect(dialog.locator(".model-route-card")).toHaveCount(3);
  await expect(dialog.locator(".model-route-card select")).toHaveCount(0);
  await dialog
    .getByRole("button", { name: "模拟请求分配", exact: true })
    .click();
  await expect(dialog.getByTestId("route-count-m10-r1")).toHaveText("6 次");
  await expect(dialog.getByTestId("route-count-m10-r2")).toHaveText("2 次");
  await expect(dialog.getByTestId("route-count-m10-r3")).toHaveText("4 次");
  await dialog.locator(".modal-body").evaluate((el) => (el.scrollTop = 0));
  await dialog.getByRole("button", { name: /^轮询/ }).click();
  await expect(
    dialog.getByLabel("目标模型 1 权重", { exact: true }),
  ).toHaveCount(0);
  for (const id of ["m10-r1", "m10-r2", "m10-r3"])
    await expect(dialog.getByTestId(`route-count-${id}`)).toHaveText("4 次");
  await dialog.getByRole("button", { name: "保存草稿", exact: true }).click();
  await expect(row(page)).toContainText("轮询");
  await publish(page);
  await page.locator(".nav-item").filter({ hasText: "模型与报价" }).click();
  await row(page).getByRole("button", { name: "编辑", exact: true }).click();
  await expect(dialog.getByRole("button", { name: /^轮询/ })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await expect(dialog.locator(".model-route-card")).toHaveCount(3);
  expect(errors).toEqual([]);
});
test("目标可以增删和独立关闭，关闭后不再分配，并校验重复名与权重", async ({
  page,
}) => {
  await openModel(page);
  const dialog = page.getByRole("dialog");
  await dialog
    .getByRole("button", { name: "添加目标模型", exact: true })
    .click();
  await expect(dialog.locator(".model-route-card")).toHaveCount(4);
  await dialog.getByLabel("目标模型 4 名称", { exact: true }).fill("qwen3-max");
  await dialog.getByRole("button", { name: "保存草稿", exact: true }).click();
  await expect(
    dialog.getByText(
      "同一对外模型下，目标模型名称不能重复；请调整权重控制比例。",
    ),
  ).toBeVisible();
  await dialog
    .getByLabel("目标模型 4 名称", { exact: true })
    .fill("qwen3-max-test");
  await dialog.getByLabel("目标模型 4 权重", { exact: true }).fill("0");
  await dialog.getByRole("button", { name: "保存草稿", exact: true }).click();
  await expect(
    dialog.getByText("路由权重必须为正整数；如需排除目标，请关闭该路由。"),
  ).toBeVisible();
  await dialog.getByLabel("目标模型 4 权重", { exact: true }).fill("2");
  await dialog
    .getByRole("button", { name: "删除目标模型 4", exact: true })
    .click();
  for (const i of [1, 2])
    await dialog
      .getByRole("switch", { name: `启用目标模型 ${i}`, exact: true })
      .click();
  await dialog
    .getByRole("button", { name: "模拟请求分配", exact: true })
    .click();
  await expect(dialog.getByTestId("route-count-m10-r1")).toHaveText("0 次");
  await expect(dialog.getByTestId("route-count-m10-r2")).toHaveText("0 次");
  await expect(dialog.getByTestId("route-count-m10-r3")).toHaveText("12 次");
  await dialog
    .getByRole("switch", { name: "启用目标模型 3", exact: true })
    .click();
  await dialog.getByRole("button", { name: "保存草稿", exact: true }).click();
  await expect(
    dialog.getByText("至少需要一条启用的目标模型路由。"),
  ).toBeVisible();
  await dialog
    .getByRole("switch", { name: "启用目标模型 3", exact: true })
    .click();
  await dialog.getByRole("button", { name: "保存草稿", exact: true }).click();
  await expect(row(page).locator(".workbench-route-count")).toHaveText("1 / 3");
});
test("增加目标不增加对外模型或报价条目，日志记录实际目标", async ({ page }) => {
  await openModel(page);
  const dialog = page.getByRole("dialog");
  await dialog
    .getByRole("button", { name: "添加目标模型", exact: true })
    .click();
  await dialog
    .getByLabel("目标模型 4 名称", { exact: true })
    .fill("qwen3-private-target");
  await dialog
    .getByRole("button", { name: "统一对外报价", exact: true })
    .click();
  await expect(
    dialog.getByLabel("输入报价（USD / 百万 Token）", { exact: true }),
  ).toHaveValue("1.2");
  await dialog.getByRole("button", { name: "保存草稿", exact: true }).click();
  await publish(page);
  await page.locator(".nav-item").filter({ hasText: "模型与报价" }).click();
  await page.getByRole("button", { name: "同步接口预览", exact: true }).click();
  const models = JSON.parse(
    (await page.locator(".endpoint-code pre").textContent())!,
  );
  expect(
    models.data.filter((m: { id: string }) => m.id === "qwen3-max"),
  ).toHaveLength(1);
  expect(models.data).toHaveLength(10);
  expect(JSON.stringify(models)).not.toContain("qwen3-private-target");
  await dialog
    .getByRole("button", { name: "GET /api/pricing", exact: true })
    .click();
  const prices = JSON.parse(
    (await page.locator(".endpoint-code pre").textContent())!,
  );
  expect(
    prices.data.filter(
      (m: { model_name: string }) => m.model_name === "qwen3-max",
    ),
  ).toHaveLength(1);
  expect(
    prices.data.find(
      (m: { model_name: string }) => m.model_name === "qwen3-max",
    ).model_ratio,
  ).toBe(0.6);
  await dialog.getByRole("button", { name: "完成", exact: true }).click();
  await page.locator(".nav-item").filter({ hasText: "请求日志" }).click();
  await page
    .locator("tbody tr")
    .filter({ hasText: "req_b9c51d20" })
    .getByRole("button", { name: "详情", exact: true })
    .click();
  await expect(dialog.getByText("m1-r1", { exact: true })).toBeVisible();
  await expect(
    dialog.getByText("gpt-4o-2024-08-06", { exact: true }),
  ).toBeVisible();
});
test("手机上能编辑单渠道多目标映射", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openModel(page);
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByLabel("绑定渠道", { exact: false })).toBeVisible();
  await expect(dialog.locator(".model-route-card")).toHaveCount(3);
  expect(await dialog.evaluate((el) => el.scrollWidth)).toBeLessThanOrEqual(
    362,
  );
  await dialog.getByLabel("目标模型 2 权重", { exact: true }).fill("3");
  await dialog.getByRole("button", { name: "保存草稿", exact: true }).click();
  await row(page).getByRole("button", { name: "编辑", exact: true }).click();
  await expect(
    dialog.getByLabel("目标模型 2 权重", { exact: true }),
  ).toHaveValue("3");
});
