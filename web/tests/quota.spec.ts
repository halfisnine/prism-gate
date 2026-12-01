import { test, expect, type Page } from "@playwright/test";
const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function login(page: Page, hash = "channels") {
  await page.goto(`/admin/#${hash}`);
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
}
test("欠费识别预置可见、关闭无后门、测试无副作用及草稿保存重读", async ({
  page,
  request,
}, info) => {
  await login(page);
  await page.getByRole("button", { name: "新增渠道", exact: true }).click();
  const editor = page.getByRole("dialog", { name: "新增下游渠道" });
  await editor.getByLabel("渠道名称", { exact: true }).fill("quota-browser");
  await editor
    .getByLabel("Base URL", { exact: true })
    .fill("https://quota.example.test");
  await editor.getByRole("button", { name: "错误处理", exact: true }).click();
  await expect(editor.locator(".quota-rule-card")).toHaveCount(7);
  await editor
    .getByRole("button", { name: "测试欠费识别", exact: true })
    .click();
  await editor
    .getByRole("button", { name: "执行欠费识别测试", exact: true })
    .click();
  const result = editor.getByLabel("欠费识别测试结果", { exact: true });
  await expect(result).toContainText("账户余额不足");
  await expect(result).toContainText("preset_wallet");
  const before = (
    await (await request.get("/api/admin/live/draft", { headers })).json()
  ).data;
  const wallet = editor.locator(".quota-rule-card").nth(5);
  await wallet
    .getByLabel("启用欠费规则 账户余额不足", { exact: true })
    .uncheck();
  await expect(result).not.toBeVisible();
  await editor
    .getByRole("button", { name: "执行欠费识别测试", exact: true })
    .click();
  await expect(result).toContainText("未确认欠费");
  expect(
    (await (await request.get("/api/admin/live/draft", { headers })).json()).data
      .revision,
  ).toBe(before.revision);
  await editor
    .getByRole("button", { name: "采用适用预置规则", exact: true })
    .click();
  await expect(editor.getByRole("alert")).toContainText("关闭状态已保留");
  await page.screenshot({ path: info.outputPath("quota-desktop.png") });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.screenshot({ path: info.outputPath("quota-mobile.png") });
  await editor
    .getByRole("button", { name: "保存并生效", exact: true })
    .click();
  await expect(editor).not.toBeVisible();
  const saved = (
    await (await request.get("/api/admin/live/draft", { headers })).json()
  ).data;
  const ch = saved.config.channels.find((c: any) => c.name === "quota-browser");
  expect(ch.quota_rules).toHaveLength(7);
  expect(ch.quota_rules[5].enabled).toBe(false);
  await page
    .locator(".channel-group")
    .filter({ hasText: "quota-browser" })
    .getByRole("button", { name: "配置与 Key 池", exact: true })
    .click();
  const edit = page.getByRole("dialog", { name: "渠道配置与凭据池" });
  await edit.getByRole("button", { name: "错误处理", exact: true }).click();
  await expect(
    edit.getByLabel("启用欠费规则 账户余额不足", { exact: true }),
  ).not.toBeChecked();
  await edit.getByRole("button", { name: "取消", exact: true }).click();
});
test("自定义欠费规则校验、命名排序删除、409保留输入及网络失败不假成功", async ({
  page,
  request,
}) => {
  await login(page);
  await page.getByRole("button", { name: "新增渠道", exact: true }).click();
  const editor = page.getByRole("dialog", { name: "新增下游渠道" });
  await editor.getByLabel("渠道名称", { exact: true }).fill("quota-custom");
  await editor
    .getByLabel("Base URL", { exact: true })
    .fill("https://custom.example.test");
  page.on("dialog", (d) => d.accept());
  await editor
    .getByLabel("下游适配器", { exact: true })
    .selectOption("sub2api");
  await editor.getByRole("button", { name: "错误处理", exact: true }).click();
  await expect(editor.locator(".quota-rule-card")).toHaveCount(0);
  await editor
    .getByRole("button", { name: "添加欠费识别规则", exact: true })
    .click();
  const modal = page.getByRole("dialog", {
    name: "新增欠费识别规则",
    exact: true,
  });
  await editor.getByLabel("规则1名称", { exact: true }).fill("测试余额不足");
  await editor.getByLabel("规则1消息", { exact: true }).fill("^quota.*");
  await editor
    .getByLabel("规则1匹配方式", { exact: true })
    .selectOption("regex");
  await expect(
    editor.getByRole("button", { name: "保存并生效", exact: true }),
  ).toBeDisabled();
  await modal.getByRole("button", { name: "暂存规则", exact: true }).click();
  await expect(modal.getByRole("alert")).toBeVisible();
  await expect(editor.getByLabel("规则1消息", { exact: true })).toHaveValue(
    "^quota.*",
  );
  await editor
    .getByLabel("规则1消息", { exact: true })
    .fill("^Account funds exhausted: [0-9.]+$");
  await editor.getByLabel("规则1状态", { exact: true }).fill("403, 429");
  await editor.getByLabel("规则1错误码", { exact: true }).fill("wallet_empty");
  await modal.getByRole("button", { name: "暂存规则", exact: true }).click();
  await expect(modal).not.toBeVisible();
  await editor
    .getByRole("button", { name: "添加欠费识别规则", exact: true })
    .click();
  await editor
    .getByLabel("规则2消息", { exact: true })
    .fill("Account funds exhausted");
  await editor.getByLabel("规则2名称", { exact: true }).fill("另一条规则");
  await modal.getByRole("button", { name: "暂存规则", exact: true }).click();
  await editor.getByLabel("上移欠费规则2", { exact: true }).click();
  await editor
    .locator(".quota-rule-card")
    .first()
    .getByRole("button", { name: "删除欠费规则", exact: true })
    .click();
  const d = (await (await request.get("/api/admin/live/draft", { headers })).json())
    .data;
  const external = await request.patch("/api/admin/live/draft", {
    headers,
    data: { draft_revision: d.revision, settings: {...d.config.settings,timeouts:{...d.config.settings.timeouts,total_seconds:d.config.settings.timeouts.total_seconds+1}} },
  });
  expect(external.status()).toBe(200);
  await editor
    .getByRole("button", { name: "保存并生效", exact: true })
    .click();
  await expect(editor.getByRole("alert")).toContainText("输入已保留");
  await expect(editor.locator(".quota-rule-card")).toContainText(
    "测试余额不足",
  );
  await editor
    .getByRole("button", { name: "测试欠费识别", exact: true })
    .click();
  await page.route("**/api/admin/live/quota-rules/preview", (r) => r.abort());
  await editor
    .getByRole("button", { name: "执行欠费识别测试", exact: true })
    .click();
  await expect(
    editor.getByLabel("欠费识别测试", { exact: true }).getByRole("alert"),
  ).toBeVisible();
  await expect(
    editor.getByLabel("欠费识别测试结果", { exact: true }),
  ).not.toBeVisible();
});
test("最终消息简化内置规则并保留历史高级分类", async ({
  page,
  request,
}, info) => {
  let d = (await (await request.get("/api/admin/live/draft", { headers })).json())
    .data;
  d.config.settings.error_rules.push({
    id: "legacy_class_test",
    name: "历史分类规则",
    enabled: true,
    source: "downstream",
    match: { category: "auth", statuses: [403] },
    response: { message: "历史消息" },
  });
  expect(
    (
      await request.patch("/api/admin/live/draft", {
        headers,
        data: { draft_revision: d.revision, settings: {...d.config.settings,timeouts:{...d.config.settings.timeouts,total_seconds:d.config.settings.timeouts.total_seconds+1}} },
      })
    ).status(),
  ).toBe(200);
  await login(page, "settings");
  await page.getByRole("button", { name: "错误处理", exact: true }).click();
  await page.getByRole("tab", { name: "最终错误消息", exact: true }).click();
  await page.getByLabel("错误处理配置范围", { exact: true }).selectOption("");
  await page
    .getByRole("button", { name: "编辑规则 欠费最终失败", exact: true })
    .click();
  let edit = page.getByRole("region", { name: "编辑错误规则" });
  await expect(edit).toContainText("本次请求最终以“已确认欠费”结束");
  await expect(edit.getByLabel("规则分类", { exact: true })).toHaveCount(0);
  await expect(edit.getByLabel("规则原始状态", { exact: true })).toHaveCount(0);
  await edit.screenshot({ path: info.outputPath("builtin-message.png") });
  await edit.getByRole("button", { name: "取消编辑规则", exact: true }).click();
  await page
    .getByRole("button", { name: "编辑规则 历史分类规则", exact: true })
    .click();
  await expect(edit.getByLabel("规则分类", { exact: true })).toHaveValue(
    "auth",
  );
  await edit.getByLabel("规则返回消息", { exact: true }).fill("修改后消息");
  await edit.getByRole("button", { name: "暂存规则", exact: true }).click();
  await page.getByRole("button", { name: "保存并生效", exact: true }).click();
  await expect(page.locator(".settings-save-bar")).toContainText("已保存");
  d = (await (await request.get("/api/admin/live/draft", { headers })).json()).data;
  expect(
    d.config.settings.error_rules.find((r: any) => r.id === "legacy_class_test")
      .match,
  ).toEqual({ category: "auth", statuses: [403] });
  await page.getByRole("button", { name: "新增规则", exact: true }).click();
  await expect(edit.getByLabel("规则分类", { exact: true })).not.toBeVisible();
  await expect(edit.getByLabel("规则原始状态", { exact: true })).toBeVisible();
});

test("欠费预览在途修改样本后丢弃旧结果，预置加载失败阻止保存", async ({
  page,
}) => {
  await login(page);
  await page.route("**/api/admin/live/quota-rules/defaults", (route) =>
    route.abort(),
  );
  await page.getByRole("button", { name: "新增渠道", exact: true }).click();
  const editor = page.getByRole("dialog", { name: "新增下游渠道" });
  await expect(
    editor.getByRole("button", { name: "重新加载预置规则", exact: true }),
  ).toBeVisible();
  await expect(
    editor.getByRole("button", { name: "保存并生效", exact: true }),
  ).toBeDisabled();
  await page.unroute("**/api/admin/live/quota-rules/defaults");
  await editor
    .getByRole("button", { name: "重新加载预置规则", exact: true })
    .click();
  await editor.getByRole("button", { name: "错误处理", exact: true }).click();
  await expect(editor.locator(".quota-rule-card")).toHaveCount(7);
  await editor
    .getByRole("button", { name: "测试欠费识别", exact: true })
    .click();
  let release!: () => void;
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route("**/api/admin/live/quota-rules/preview", async (route) => {
    const response = await route.fetch();
    await held;
    await route.fulfill({ response });
  });
  const pending = page.waitForRequest("**/api/admin/live/quota-rules/preview");
  await editor
    .getByRole("button", { name: "执行欠费识别测试", exact: true })
    .click();
  await pending;
  await editor
    .getByLabel("欠费测试正文", { exact: true })
    .fill('{"error":{"message":"permission denied"}}');
  release();
  await expect(
    editor.getByRole("button", { name: "执行欠费识别测试", exact: true }),
  ).toBeEnabled();
  await expect(
    editor.getByLabel("欠费识别测试结果", { exact: true }),
  ).not.toBeVisible();
  await editor.getByRole("button", { name: "关闭弹窗", exact: true }).click();
  await expect(editor).not.toBeVisible(); // Loading defaults and testing alone are not edits.
});
