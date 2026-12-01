import {
  test,
  expect,
  type APIRequestContext,
  type Page,
} from "@playwright/test";
const admin = "foundation-test-admin-" + "a".repeat(32),
  headers = { Authorization: `Bearer ${admin}` };
async function draft(request: APIRequestContext) {
  return (await (await request.get("/api/admin/live/draft", { headers })).json())
    .data;
}
async function login(page: Page) {
  await page.goto("/admin/#settings");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByRole("button", { name: "错误处理", exact: true }).click();
  await page.getByRole("tab", { name: "最终错误消息", exact: true }).click();
  await page.getByLabel("错误处理配置范围", { exact: true }).selectOption("");
}
test("正式错误编辑器暂存保护、排序启停删除、真实保存及四协议预览", async ({
  page,
  request,
}, info) => {
  await login(page);
  await page.getByRole("button", { name: "新增规则", exact: true }).click();
  const editor = page.getByRole("region", { name: "编辑错误规则" });
  await editor
    .getByLabel("规则名称", { exact: true })
    .fill("browser-odd-error");
  await editor.getByLabel("规则原始状态", { exact: true }).fill("418");
  await editor.getByLabel("规则错误码", { exact: true }).fill("odd_error");
  await editor.getByLabel("规则关键词", { exact: true }).fill("secret");
  await editor
    .getByLabel("规则返回消息", { exact: true })
    .fill("正式暂存规则消息 $0.12");
  await expect(
    page.getByRole("button", { name: "保存并生效", exact: true }),
  ).toBeDisabled();
  await editor.getByRole("button", { name: "暂存规则", exact: true }).click();
  await expect(editor).not.toBeVisible();
  const row = page
    .locator(".error-rule-row")
    .filter({ hasText: "browser-odd-error" });
  await row
    .getByRole("button", { name: "上移 browser-odd-error", exact: true })
    .click();
  await page.getByRole("button", { name: "测试规则", exact: true }).click();
  await page.getByLabel("测试场景", { exact: true }).selectOption("unknown");
  await page.getByLabel("测试错误码", { exact: true }).fill("odd_error");
  await page
    .getByLabel("测试原始正文", { exact: true })
    .fill("SECRET original $0.12");
  const before = await draft(request);
  await page.getByRole("button", { name: "执行规则测试", exact: true }).click();
  const result = page.getByLabel("规则测试结果", { exact: true });
  await expect(result).toContainText("browser-odd-error");
  await expect(result).toContainText("HTTP 503");
  expect((await draft(request)).revision).toBe(before.revision);
  await page.getByLabel("测试协议", { exact: true }).selectOption("gemini");
  await expect(result).not.toBeVisible();
  await page.getByRole("button", { name: "执行规则测试", exact: true }).click();
  await expect(result).toContainText("UNAVAILABLE");
  await page.getByRole("button", { name: "关闭测试", exact: true }).click();
  await row
    .getByRole("switch", { name: "启用规则 browser-odd-error", exact: true })
    .click();
  await expect(result).not.toBeVisible();
  await page.getByRole("button", { name: "测试规则", exact: true }).click();
  await expect(page.getByLabel("测试场景", { exact: true })).toHaveValue(
    "unknown",
  );
  await page.getByRole("button", { name: "执行规则测试", exact: true }).click();
  await expect(result).toContainText("未改写");
  await expect(result).toContainText("HTTP 418");
  await page.keyboard.press("Escape");
  await row
    .getByRole("switch", { name: "启用规则 browser-odd-error", exact: true })
    .click();
  await page.getByRole("button", { name: "保存并生效", exact: true }).click();
  await expect(page.locator(".settings-save-bar")).toContainText("已保存");
  const saved = await draft(request);
  const r = saved.config.settings.error_rules.find(
    (r: any) => r.name === "browser-odd-error",
  );
  expect(r.id).toMatch(/^rule_[a-f0-9]{32}$/);
  expect(r.enabled).toBe(true);
  expect(r.match.statuses).toEqual([418]);
  await page.getByRole("button", { name: "测试规则", exact: true }).click();
  const tester = page.getByRole("dialog", {
    name: "测试最终错误消息规则",
    exact: true,
  });
  await expect(tester).toBeVisible();
  await page.getByRole("button", { name: "执行规则测试", exact: true }).click();
  await expect(result).toContainText("browser-odd-error");
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.screenshot({
    path: info.outputPath("rules-desktop.png"),
    fullPage: true,
    animations: "disabled",
  });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.screenshot({
    path: info.outputPath("rules-mobile.png"),
    fullPage: true,
    animations: "disabled",
  });
  await expect
    .poll(async () =>
      page
        .locator(".sidebar")
        .evaluate((node) => node.getBoundingClientRect().right),
    )
    .toBeLessThanOrEqual(0);
  expect(await tester.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
    true,
  );
  await tester.getByRole("button", { name: "关闭弹窗", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "测试规则", exact: true }),
  ).toBeFocused();
  await row
    .getByRole("button", { name: "删除规则 browser-odd-error", exact: true })
    .click();
  await page.getByRole("button", { name: "保存并生效", exact: true }).click();
  await expect(page.locator(".settings-save-bar")).toContainText("已保存");
  expect(
    (await draft(request)).config.settings.error_rules.some(
      (item: any) => item.id === r.id,
    ),
  ).toBe(false);
});
test("渠道错误规则重读、欠费关闭例外与409保留输入", async ({
  page,
  request,
}) => {
  const d = await draft(request);
  const create = await request.post("/api/admin/live/channels", {
    headers,
    data: {
      draft_revision: d.revision,
      name: "browser-rules-channel",
      adapter: "newapi",
      base_url: "https://rules.example.test",
      enabled: true,
      protocols: ["openai_chat"],
      timeouts: {},
      error_rules: [],
    },
  });
  expect(create.status()).toBe(200);
  const ch = (await create.json()).data.config.channels.at(-1).id;
  await page.goto("/admin/#channels");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page
    .getByPlaceholder("搜索渠道名称或地址")
    .fill("browser-rules-channel");
  await page
    .locator(".channel-group")
    .filter({ hasText: "browser-rules-channel" })
    .getByRole("button", { name: "配置与 Key 池", exact: true })
    .click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  const dialog = page.getByRole("dialog", { name: "渠道配置与凭据池" });
  await dialog.getByRole("button", { name: "错误处理", exact: true }).click();
  await dialog
    .getByRole("button", { name: "最终错误消息", exact: true })
    .click();
  await dialog
    .getByLabel("渠道欠费响应方式", { exact: true })
    .selectOption("disabled");
  await dialog.getByRole("button", { name: "新增规则", exact: true }).click();
  const editor = dialog.getByRole("region", { name: "编辑错误规则" });
  await editor
    .getByLabel("规则名称", { exact: true })
    .fill("channel-403-catch");
  await editor.getByLabel("规则原始状态", { exact: true }).fill("403");
  await editor
    .getByLabel("规则返回消息", { exact: true })
    .fill("通用403不能覆盖关闭的欠费");
  await expect(
    dialog.getByRole("button", { name: "保存并生效", exact: true }),
  ).toBeDisabled();
  await editor.getByRole("button", { name: "暂存规则", exact: true }).click();
  await expect(editor).not.toBeVisible();
  await dialog.getByRole("button", { name: "测试规则", exact: true }).click();
  await dialog
    .getByRole("button", { name: "执行规则测试", exact: true })
    .click();
  await expect(
    dialog.getByLabel("规则测试结果", { exact: true }),
  ).toContainText("channel_quota_disabled");
  await expect(
    dialog.getByLabel("规则测试结果", { exact: true }),
  ).toContainText("HTTP 403");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeVisible();
  await expect(
    dialog.getByRole("button", { name: "测试规则", exact: true }),
  ).toBeFocused();
  await dialog
    .getByRole("button", { name: "保存并生效", exact: true })
    .click();
  await expect(dialog).not.toBeVisible();
  const savedChannel = (await draft(request)).config.channels.find(
    (c: any) => c.id === ch,
  );
  expect(savedChannel.error_rules).toHaveLength(1);
  await page
    .locator(".channel-group")
    .filter({ hasText: "browser-rules-channel" })
    .getByRole("button", { name: "配置与 Key 池", exact: true })
    .click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  await dialog.getByRole("button", { name: "错误处理", exact: true }).click();
  await dialog
    .getByRole("button", { name: "最终错误消息", exact: true })
    .click();
  await dialog
    .getByRole("button", { name: "编辑规则 channel-403-catch", exact: true })
    .click();
  await editor
    .getByLabel("规则返回消息", { exact: true })
    .fill("冲突后需要保留的规则消息");
  await editor.getByRole("button", { name: "暂存规则", exact: true }).click();
  // Another real save causes a revision conflict; staged rule must remain intact.
  const current = await draft(request);
  const other = {
    ...current.config.settings,
    timeouts: {
      ...current.config.settings.timeouts,
      first_response_seconds: 199,
    },
  };
  expect(
    (
      await request.patch("/api/admin/live/draft", {
        headers,
        data: { draft_revision: current.revision, settings: other },
      })
    ).status(),
  ).toBe(200);
  await dialog
    .getByRole("button", { name: "保存并生效", exact: true })
    .click();
  await expect(dialog.getByRole("alert")).toContainText("输入已保留");
  await expect(dialog).toContainText("channel-403-catch");
  await dialog.getByRole("button", { name: "取消", exact: true }).click();
  await page.reload(); // Current console restores this tab's authenticated session.
  await page
    .getByPlaceholder("搜索渠道名称或地址")
    .fill("browser-rules-channel");
  await page
    .locator(".channel-group")
    .filter({ hasText: "browser-rules-channel" })
    .getByRole("button", { name: "配置与 Key 池", exact: true })
    .click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  await dialog.getByRole("button", { name: "错误处理", exact: true }).click();
  await dialog
    .getByRole("button", { name: "最终错误消息", exact: true })
    .click();
  await expect(dialog).toContainText("channel-403-catch");
  await expect(
    dialog.getByLabel("渠道欠费响应方式", { exact: true }),
  ).toHaveValue("disabled");
});
test("预览请求在途时修改输入，不显示旧响应", async ({ page }) => {
  await login(page);
  await page.getByRole("button", { name: "测试规则", exact: true }).click();
  let release!: () => void;
  let entered!: () => void;
  const arrived = new Promise<void>((r) => (entered = r)),
    gate = new Promise<void>((r) => (release = r));
  await page.route("**/api/admin/live/error-rules/preview", async (route) => {
    const response = await route.fetch();
    entered();
    await gate;
    await route.fulfill({ response });
  });
  await page.getByRole("button", { name: "执行规则测试", exact: true }).click();
  await arrived;
  await page
    .getByLabel("测试错误码", { exact: true })
    .fill("changed-during-request");
  release();
  await expect(
    page.getByRole("button", { name: "执行规则测试", exact: true }),
  ).toBeEnabled();
  await expect(
    page.getByLabel("规则测试结果", { exact: true }),
  ).not.toBeVisible();
  await page.unroute("**/api/admin/live/error-rules/preview");
  let finish!: () => void;
  const hold = new Promise<void>((r) => {
    finish = r;
  });
  await page.route("**/api/admin/live/error-rules/preview", async (route) => {
    const response = await route.fetch();
    await hold;
    await route.fulfill({ response });
  });
  const pending = page.waitForRequest("**/api/admin/live/error-rules/preview");
  await page.getByRole("button", { name: "执行规则测试", exact: true }).click();
  await pending;
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "测试规则", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "执行规则测试", exact: true }),
  ).toBeEnabled();
  const response = page.waitForResponse("**/api/admin/live/error-rules/preview");
  finish();
  await (await response).finished();
  await page.evaluate(
    () =>
      new Promise<void>((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(() => resolve())),
      ),
  );
  await expect(
    page.getByLabel("规则测试结果", { exact: true }),
  ).not.toBeVisible();
});

test("无效预览样本不阻止规则暂存与真实保存", async ({ page, request }) => {
  await login(page);
  await page.getByRole("button", { name: "测试规则", exact: true }).click();
  await page.getByLabel("测试原始状态", { exact: true }).fill("0");
  await page.getByRole("button", { name: "关闭测试", exact: true }).click();
  const row = page.locator(".error-rule-row").first();
  await row.getByRole("button", { name: /编辑规则/ }).click();
  const editor = page.getByRole("region", { name: "编辑错误规则" });
  await editor
    .getByLabel("规则返回消息", { exact: true })
    .fill("合法规则不依赖无效预览样本");
  await editor.getByRole("button", { name: "暂存规则", exact: true }).click();
  await expect(editor).not.toBeVisible();
  await page.getByRole("button", { name: "保存并生效", exact: true }).click();
  await expect(page.locator(".settings-save-bar")).toContainText("已保存");
  expect(
    (await draft(request)).config.settings.error_rules[0].response.message,
  ).toBe("合法规则不依赖无效预览样本");
});
