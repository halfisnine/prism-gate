import { test, expect, type Page } from "@playwright/test";
const result = (page: Page) => page.getByTestId("rule-test-result");
async function testScenario(page: Page, scenario: string) {
  await page.getByLabel("加载示例场景").selectOption(scenario);
  await page.getByRole("button", { name: "执行匹配测试", exact: true }).click();
}
async function openChannelErrors(page: Page) {
  await page.goto("/#channels");
  await page.getByRole("button", { name: "配置", exact: true }).first().click();
  await page.getByRole("button", { name: "错误响应", exact: true }).click();
}
async function addRule(
  page: Page,
  name: string,
  message: string,
  code: string,
  statuses = "",
) {
  await page.getByRole("button", { name: "新增规则", exact: true }).click();
  await page.getByLabel("规则名称", { exact: true }).fill(name);
  await page
    .getByLabel("返回给上游的消息", { exact: true })
    .last()
    .fill(message);
  await page.getByLabel("下游原始错误码", { exact: true }).fill(code);
  if (statuses)
    await page.getByLabel("下游原始状态码", { exact: true }).fill(statuses);
  await page.getByRole("button", { name: "暂存规则", exact: true }).click();
}
test("最终原因区分全部欠费、最后模型错误和本地超时，多协议可预览", async ({
  page,
}) => {
  await page.goto("/#settings");
  await page.getByRole("button", { name: "测试规则", exact: true }).click();
  await testScenario(page, "quota");
  await expect(result(page)).toContainText("builtin_quota");
  await testScenario(page, "model");
  await expect(result(page)).toContainText("模型不可用（错误码）");
  await expect(result(page)).not.toContainText("builtin_quota");
  await testScenario(page, "timeout");
  await expect(result(page)).toContainText("request_timeout");
  await page.getByLabel("预览响应协议").selectOption("Gemini");
  await expect(result(page).locator("pre")).toContainText(
    '"status": "UNAVAILABLE"',
  );
  await page.getByLabel("预览响应协议").selectOption("Messages");
  await expect(result(page).locator("pre")).toContainText(
    '"type": "api_error"',
  );
  await testScenario(page, "unknown");
  await expect(result(page)).toContainText("未命中，使用默认行为");
  await expect(result(page)).toContainText(
    "provider-specific failure（渠道 7）",
  );
  await page
    .getByRole("switch", { name: "启用规则 欠费最终失败", exact: true })
    .click();
  await testScenario(page, "quota");
  await expect(result(page)).toContainText("全局欠费替换已关闭");
  await expect(result(page)).toContainText("$0.12");
});
test("原始条件跨列 AND 同列 OR，排序启停生效，空条件阻止保存", async ({
  page,
}) => {
  await page.goto("/#settings");
  await page.getByRole("button", { name: "新增规则", exact: true }).click();
  await page.getByLabel("规则名称", { exact: true }).fill("组合条件");
  await page
    .getByLabel("返回给上游的消息", { exact: true })
    .fill("组合匹配成功");
  await page.getByRole("button", { name: "暂存规则", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("至少填写一个匹配条件");
  await page.getByLabel("下游原始状态码", { exact: true }).fill("403, 503");
  await page
    .getByLabel("下游原始错误码", { exact: true })
    .fill("model_not_found\nother_model_error");
  await page.getByRole("button", { name: "暂存规则", exact: true }).click();
  await page.getByRole("button", { name: "测试规则", exact: true }).click();
  await testScenario(page, "model");
  await expect(result(page)).toContainText("模型不可用（错误码）");
  for (let i = 0; i < 7; i++)
    await page
      .getByRole("button", { name: "上移 组合条件", exact: true })
      .click();
  await page.getByRole("button", { name: "执行匹配测试", exact: true }).click();
  await expect(result(page)).toContainText("组合匹配成功");
  await page.getByLabel("测试原始状态码", { exact: true }).fill("401");
  await expect(result(page)).toHaveCount(0);
  await page.getByRole("button", { name: "执行匹配测试", exact: true }).click();
  await expect(result(page)).toContainText("下游鉴权失败");
  await page.getByLabel("测试原始状态码", { exact: true }).fill("403");
  await page.getByRole("button", { name: "执行匹配测试", exact: true }).click();
  await expect(result(page)).toContainText("组合匹配成功");
  await page
    .getByRole("switch", { name: "启用规则 组合条件", exact: true })
    .click();
  await page.getByRole("button", { name: "执行匹配测试", exact: true }).click();
  await expect(result(page)).toContainText("模型不可用（错误码）");
  await page
    .getByRole("button", { name: "删除规则 组合条件", exact: true })
    .click();
  await expect(page.getByText("组合条件", { exact: true })).toHaveCount(0);
});
test("渠道优先规则、欠费覆盖与关闭，以及普通 403 不作欠费", async ({
  page,
}) => {
  await openChannelErrors(page);
  await addRule(page, "渠道模型提示", "渠道专用消息", "model_not_found");
  await page.getByRole("button", { name: "测试规则", exact: true }).click();
  await testScenario(page, "model");
  await expect(result(page)).toContainText("渠道专用消息");
  await page.getByLabel("配置方式").selectOption("custom");
  await page
    .getByLabel("返回给上游的消息", { exact: true })
    .fill("渠道欠费消息");
  await testScenario(page, "quota");
  await expect(result(page)).toContainText("channel_quota_override");
  await expect(result(page)).toContainText("渠道欠费消息");
  await page.getByLabel("配置方式").selectOption("off");
  await page.getByRole("button", { name: "执行匹配测试", exact: true }).click();
  await expect(result(page)).toContainText("渠道关闭欠费替换");
  await expect(result(page)).toContainText("$0.12");
  await page.getByLabel("配置方式").selectOption("inherit");
  await page.getByLabel("适配器识别结果").selectOption("other");
  await page.getByLabel("测试原始错误码").fill("permission_denied");
  await page.getByLabel("测试原始正文").fill("permission denied");
  await page.getByRole("button", { name: "执行匹配测试", exact: true }).click();
  await expect(result(page)).toContainText("未命中，使用默认行为");
  await expect(result(page)).not.toContainText("builtin_quota");
});
test("暂存与保存草稿、发布及回滚隔离，对外日志使用发布配置", async ({
  page,
}) => {
  await page.goto("/#settings");
  await page
    .getByRole("button", { name: "编辑规则 请求频率过高", exact: true })
    .click();
  await page
    .getByLabel("返回给上游的消息", { exact: true })
    .fill("新版本限流提示");
  await page.getByRole("button", { name: "保存草稿", exact: true }).click();
  await expect(
    page.getByText("请先暂存或取消正在编辑的错误规则。", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "暂存规则", exact: true }).click();
  await page.getByRole("button", { name: "保存草稿", exact: true }).click();
  async function viewLog() {
    await page.locator(".nav-item").filter({ hasText: "请求日志" }).click();
    await page
      .locator("tbody tr")
      .filter({ hasText: "req_limit_demo" })
      .getByRole("button", { name: "详情" })
      .click();
    await page.getByRole("button", { name: "对上游响应", exact: true }).click();
  }
  await viewLog();
  await expect(page.locator(".log-code pre")).not.toContainText(
    "新版本限流提示",
  );
  await page
    .getByRole("button", { name: "关闭详情", exact: true })
    .first()
    .click();
  await page.locator(".nav-item").filter({ hasText: "草稿与发布" }).click();
  await page.getByRole("button", { name: "发布新版本" }).click();
  await page.getByRole("button", { name: "确认发布", exact: true }).click();
  await viewLog();
  await expect(page.locator(".log-code pre")).toContainText("新版本限流提示");
  await page
    .getByRole("button", { name: "关闭详情", exact: true })
    .first()
    .click();
  await page.locator(".nav-item").filter({ hasText: "草稿与发布" }).click();
  await page.getByRole("button", { name: "回滚", exact: true }).first().click();
  await page.getByRole("button", { name: "回滚并发布", exact: true }).click();
  await viewLog();
  await expect(page.locator(".log-code pre")).not.toContainText(
    "新版本限流提示",
  );
});
test("失败日志带入最终原因，测试无副作用，手机界面不溢出", async ({ page }) => {
  const calls: string[] = [];
  page.on("request", (r) => {
    if (r.method() !== "GET") calls.push(r.url());
  });
  await page.goto("/#logs");
  await page
    .locator("tbody tr")
    .filter({ hasText: "req_limit_demo" })
    .getByRole("button", { name: "详情" })
    .click();
  await page.getByRole("button", { name: "带入规则测试", exact: true }).click();
  await expect(page.getByLabel("测试原始状态码")).toHaveValue("429");
  await page.getByRole("button", { name: "执行匹配测试", exact: true }).click();
  await expect(result(page)).toContainText("请求频率过高");
  await expect(page.locator(".draft-pill")).toContainText("2 项待发布");
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page
    .getByRole("button", { name: "编辑规则 欠费最终失败", exact: true })
    .click();
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  expect(calls).toEqual([]);
});
