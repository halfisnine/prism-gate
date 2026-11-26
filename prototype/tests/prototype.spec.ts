import { test, expect, type Page } from "@playwright/test";
const visit = async (page: Page, name: string) => {
  await page.locator(".nav-item").filter({ hasText: name }).click();
  await expect(
    page.getByRole("heading", { level: 1, name, exact: true }),
  ).toBeVisible();
};
test("八个页面可访问，桌面布局和错误配置可预览", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => {
    if (m.type() === "error") errors.push(m.text());
  });
  await page.goto("/");
  await expect(
    page.getByRole("heading", { name: "运行概览", exact: true }),
  ).toBeVisible();
  const firstCard = await page.locator(".stat-card").first().boundingBox();
  const lastCard = await page.locator(".stat-card").last().boundingBox();
  expect(firstCard!.y).toBe(lastCard!.y);
  await page.screenshot({
    path: "artifacts/overview-desktop.png",
    fullPage: true,
  });
  for (const name of [
    "渠道管理",
    "Key 池",
    "模型与报价",
    "请求日志",
    "草稿与发布",
    "系统设置",
    "系统状态",
  ])
    await visit(page, name);
  await page.getByLabel("部署形态演示").selectOption("cluster");
  await expect(page.getByText("node-b", { exact: true })).toBeVisible();
  await visit(page, "系统设置");
  await page
    .getByRole("button", { name: "编辑规则 欠费最终失败", exact: true })
    .click();
  await page
    .getByLabel("返回给上游的消息", { exact: false })
    .fill("服务维护中，请稍后重试。");
  await page.getByLabel("预览响应协议").selectOption("Gemini");
  await expect(page.locator(".error-preview pre")).toContainText("UNAVAILABLE");
  await page.screenshot({
    path: "artifacts/settings-desktop.png",
    fullPage: true,
  });
  await page.getByRole("button", { name: "暂存规则", exact: true }).click();
  await page.getByRole("button", { name: "保存草稿", exact: true }).click();
  await visit(page, "草稿与发布");
  await expect(
    page.getByText("更新全局调度、超时及错误响应规则"),
  ).toBeVisible();
  await page.getByRole("button", { name: "发布新版本" }).click();
  await page.getByRole("button", { name: "确认发布", exact: true }).click();
  await expect(page.locator(".active-version h2")).toContainText("v13");
  expect(errors).toEqual([]);
});
test("欠费立即停用，回滚保留状态，手动恢复无需发布", async ({ page }) => {
  await page.goto("/#keys");
  const row = page.locator("tbody tr").filter({ hasText: "key-1-1" }).first();
  await row.getByRole("button", { name: "详情", exact: true }).click();
  const drawer = page.getByRole("dialog");
  await drawer.getByRole("button", { name: "模拟欠费停用" }).click();
  await expect(
    drawer.getByRole("heading", { name: "Key 已停用", exact: true }),
  ).toBeVisible();
  await drawer.getByRole("button", { name: "关闭", exact: true }).click();
  await expect(row.getByText("已停用", { exact: true })).toBeVisible();
  await visit(page, "草稿与发布");
  await page.getByRole("button", { name: "回滚", exact: true }).first().click();
  await page.getByRole("button", { name: "回滚并发布", exact: true }).click();
  await visit(page, "Key 池");
  await expect(row.getByText("已停用", { exact: true })).toBeVisible();
  await row.getByRole("button", { name: "启用", exact: true }).click();
  await expect(row.getByText("已启用", { exact: true })).toBeVisible();
  await expect(page.locator(".draft-pill")).toContainText("配置已同步");
});
test("导入去重、首次 IP 分配与不足时保留转发资格", async ({ page }) => {
  await page.goto("/#keys");
  await page.getByRole("button", { name: "导入 Key", exact: true }).click();
  await page
    .getByLabel("Key 列表", { exact: false })
    .fill("sk-demo-test-1\nsk-demo-test-2\nsk-demo-test-3\nsk-demo-test-1");
  await page.getByRole("button", { name: "导入到草稿", exact: true }).click();
  await expect(page.getByRole("status")).toContainText("新增 3 个，重复 1 个");
  const rows = page.locator("tbody tr").filter({ hasText: "尚未参与转发" });
  await expect(rows).toHaveCount(3);
  await expect(rows.filter({ hasText: "未绑定" })).toHaveCount(1);
  await expect(rows.filter({ hasText: "已启用" })).toHaveCount(3);
  await visit(page, "渠道管理");
  await page.getByRole("button", { name: "配置", exact: true }).first().click();
  await page.getByRole("button", { name: "请求头与 IP", exact: true }).click();
  await page.getByRole("button", { name: "导入 IP", exact: true }).click();
  await page
    .getByLabel("IP 地址列表", { exact: false })
    .fill("198.51.100.90\ninvalid");
  await page
    .getByRole("button", { name: "添加到当前渠道", exact: true })
    .click();
  await expect(
    page.getByText("存在无效的 IP 地址，请检查后重新导入。"),
  ).toBeVisible();
  await page.getByLabel("IP 地址列表", { exact: false }).fill("198.51.100.90");
  await page
    .getByRole("button", { name: "添加到当前渠道", exact: true })
    .click();
  await page.getByRole("button", { name: "保存草稿", exact: true }).click();
  await visit(page, "Key 池");
  await expect(rows.filter({ hasText: "未绑定" })).toHaveCount(0);
});
test("批量报价仅发布后进入同步预览，请求头删除规则保存草稿", async ({
  page,
}) => {
  await page.goto("/#models");
  await page
    .getByRole("button", { name: "选择当前筛选的模型", exact: true })
    .click();
  await page.getByRole("button", { name: /^批量定价/ }).click();
  await page.getByLabel("调整哪项报价", { exact: true }).selectOption("input");
  await page.getByLabel("上调幅度（%）", { exact: true }).fill("100");
  await page
    .getByRole("button", { name: "保存新报价到草稿", exact: true })
    .click();
  await page.getByRole("button", { name: "同步接口预览" }).click();
  await page.getByRole("button", { name: "GET /api/pricing" }).click();
  await expect(page.locator(".endpoint-code pre")).toContainText(
    '"model_ratio": 1.25',
  );
  await page.getByRole("button", { name: "完成", exact: true }).click();
  await visit(page, "草稿与发布");
  await page.getByRole("button", { name: "发布新版本" }).click();
  await page.getByRole("button", { name: "确认发布" }).click();
  await visit(page, "模型与报价");
  await page.getByRole("button", { name: "同步接口预览" }).click();
  await page.getByRole("button", { name: "GET /api/pricing" }).click();
  await expect(page.locator(".endpoint-code pre")).toContainText(
    '"model_ratio": 2.8',
  );
  await page.getByRole("button", { name: "完成", exact: true }).click();
  await visit(page, "渠道管理");
  await page.getByRole("button", { name: "配置", exact: true }).first().click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "请求头与 IP", exact: true })
    .click();
  await page
    .getByLabel("删除普通请求头", { exact: false })
    .fill("X-Client-Version");
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "保存草稿" })
    .click();
  await expect(page.getByRole("status")).toContainText("已保存到草稿");
});
test("日志保留原始失败和演示认证头，非欠费不停用", async ({ page }) => {
  await page.goto("/#logs");
  await page
    .locator("tbody tr")
    .filter({ hasText: "req_b9c51d20" })
    .getByRole("button", { name: "详情" })
    .click();
  await expect(page.locator(".log-code pre")).toContainText("$0.12");
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "实际出站" })
    .click();
  await expect(page.locator(".log-code pre")).toContainText("sk-demo-only");
  await page.getByRole("button", { name: "尝试 2" }).click();
  await expect(
    page.getByRole("heading", { name: "本次尝试成功，未保存正文" }),
  ).toBeVisible();
  await page
    .getByRole("button", { name: "关闭详情", exact: true })
    .first()
    .click();
  await page
    .locator("tbody tr")
    .filter({ hasText: "req_limit_demo" })
    .getByRole("button", { name: "详情" })
    .click();
  await expect(
    page.getByText("限流 · 不停用、不换 Key", { exact: true }),
  ).toBeVisible();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "对上游响应", exact: true })
    .click();
  await expect(page.locator(".log-code pre")).toContainText(
    "gateway_rate_limited",
  );
});
test("手机导航与页面布局可用", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/");
  await expect(
    page.getByRole("heading", { name: "运行概览", exact: true }),
  ).toBeVisible();
  await page.screenshot({
    path: "artifacts/overview-mobile.png",
    fullPage: true,
  });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.getByRole("button", { name: "打开导航", exact: true }).click();
  await visit(page, "系统设置");
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await expect
    .poll(() =>
      page
        .locator(".sidebar")
        .evaluate((el) => el.getBoundingClientRect().right),
    )
    .toBeLessThanOrEqual(0);
  await page.screenshot({
    path: "artifacts/settings-mobile.png",
    fullPage: true,
  });
});
