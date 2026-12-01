import {
  test,
  expect,
  type APIRequestContext,
  type Page,
} from "@playwright/test";
const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function draft(request: APIRequestContext) {
  return (await (await request.get("/api/admin/live/draft", { headers })).json())
    .data;
}
async function create(request: APIRequestContext, name: string) {
  const d = await draft(request);
  const response = await request.post("/api/admin/live/channels", {
    headers,
    data: {
      draft_revision: d.revision,
      name,
      adapter: "newapi",
      enabled: true,
      base_url: "https://error-workspace.example.test",
      protocols: ["openai_chat"],
      header_set: { "X-Custom": "preserve" },
      header_remove: ["X-Remove"],
      timeouts: { connect_seconds: 13 },
      attempt_policy: { mode: "all" },
      error_rules: [],
      ip_rewrite: {
        enabled: true,
        headers: ["X-Forwarded-For"],
        addresses: ["192.0.2.41"],
        rebind_keys: [],
      },
    },
  });
  expect(response.status()).toBe(200);
  return (await response.json()).data.config.channels.find(
    (c: any) => c.name === name,
  );
}
async function login(page: Page) {
  await page.goto("/admin/#settings");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByRole("button", { name: "错误处理", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "错误处理", exact: true }),
  ).toHaveClass("active");
}
test("集中错误处理双分类、弹窗取消与保存重读，保留渠道其他字段", async ({
  page,
  request,
}, info) => {
  const original = await create(request, "central-error-workspace");
  await login(page);
  await expect(
    page.getByRole("tab", { name: "欠费识别", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("tab", { name: "最终错误消息", exact: true }),
  ).toBeVisible();
  const scope = page.getByLabel("错误处理配置范围", { exact: true });
  await scope.selectOption(original.id);
  const wallet = page.locator(".quota-rule-card").nth(5);
  await wallet
    .getByRole("button", { name: "编辑欠费规则 账户余额不足", exact: true })
    .click();
  const modal = page.getByRole("dialog", {
    name: "编辑欠费识别规则",
    exact: true,
  });
  await modal.getByLabel("规则6名称", { exact: true }).fill("取消的名称");
  await expect(scope).toBeDisabled();
  await expect(
    page.getByRole("button", { name: "保存并生效", exact: true }),
  ).toBeDisabled();
  await page.keyboard.press("Escape");
  await expect(modal).not.toBeVisible();
  await expect(wallet).not.toContainText("取消的名称");
  await wallet
    .getByRole("button", { name: "编辑欠费规则 账户余额不足", exact: true })
    .click();
  await modal.getByLabel("规则6名称", { exact: true }).fill("集中管理余额规则");
  await modal.getByRole("button", { name: "暂存规则", exact: true }).click();
  await page.getByRole("tab", { name: "最终错误消息", exact: true }).click();
  await page
    .getByLabel("渠道欠费响应方式", { exact: true })
    .selectOption("custom");
  await page
    .getByLabel("渠道欠费消息", { exact: true })
    .fill("本渠道余额不足，请联系管理员");
  await page.getByRole("button", { name: "新增规则", exact: true }).click();
  const message = page.getByRole("dialog", {
    name: "新增最终错误消息规则",
    exact: true,
  });
  await message
    .getByLabel("规则名称", { exact: true })
    .fill("集中管理业务错误");
  await message.getByLabel("规则原始状态", { exact: true }).fill("422");
  await message
    .getByLabel("规则返回消息", { exact: true })
    .fill("请检查请求参数");
  await message.getByRole("button", { name: "暂存规则", exact: true }).click();
  page.once("dialog", (dialog) => dialog.dismiss());
  await scope.selectOption("");
  await expect(scope).toHaveValue(original.id);
  await expect(page.locator(".error-rule-row")).toContainText(
    "集中管理业务错误",
  );
  await page
    .getByRole("button", { name: "保存并生效", exact: true })
    .click();
  await expect(page.locator(".settings-save-bar")).toContainText("已保存");
  const saved = (await draft(request)).config.channels.find(
    (c: any) => c.id === original.id,
  );
  const {
    quota_rules: _q0,
    error_rules: _e0,
    quota_error_response: _m0,
    ...otherOriginal
  } = original;
  const {
    quota_rules: _q1,
    error_rules: _e1,
    quota_error_response: _m1,
    ...otherSaved
  } = saved;
  expect(otherSaved).toEqual(otherOriginal);
  expect(saved.quota_rules[5].name).toBe("集中管理余额规则");
  expect(saved.quota_error_response).toEqual({
    enabled: true,
    message: "本渠道余额不足，请联系管理员",
  });
  expect(saved.error_rules[0].match.statuses).toEqual([422]);
  await page.reload();
  await page.getByRole("button", { name: "错误处理", exact: true }).click();
  await scope.selectOption(original.id);
  await expect(page.locator(".quota-rule-card")).toContainText([
    "集中管理余额规则",
  ]);
  await page.screenshot({
    animations: "disabled",
    path: info.outputPath("error-handling-desktop.png"),
  });
  await page
    .locator(".quota-rule-card")
    .nth(5)
    .getByRole("button", { name: "编辑欠费规则 集中管理余额规则", exact: true })
    .click();
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await modal.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
    true,
  );
  await page.screenshot({ path: info.outputPath("quota-modal-mobile.png") });
  await page.keyboard.press("Escape");
  await page.getByRole("tab", { name: "最终错误消息", exact: true }).click();
  await scope.selectOption("");
  await expect(
    page.getByRole("heading", { name: "全局最终错误消息", exact: true }),
  ).toBeVisible();
  await page
    .getByRole("button", { name: "编辑规则 欠费最终失败", exact: true })
    .click();
  await expect(
    page.getByRole("dialog", { name: "编辑最终错误消息规则", exact: true }),
  ).toBeVisible();
  await page.screenshot({ path: info.outputPath("message-modal-mobile.png") });
});
test("集中渠道保存冲突与失败保留输入，未保存切换可取消或放弃", async ({
  page,
  request,
}) => {
  const a = await create(request, "central-conflict-a");
  const b = await create(request, "central-conflict-b");
  await login(page);
  const scope = page.getByLabel("错误处理配置范围", { exact: true });
  await scope.selectOption(a.id);
  await page.getByLabel("启用欠费规则 账户余额不足", { exact: true }).uncheck();
  page.once("dialog", (d) => d.dismiss());
  await scope.selectOption(b.id);
  await expect(scope).toHaveValue(a.id);
  const d = await draft(request);
  expect(
    (
      await request.patch("/api/admin/live/draft", {
        headers,
        data: { draft_revision: d.revision, settings: {...d.config.settings,timeouts:{...d.config.settings.timeouts,total_seconds:d.config.settings.timeouts.total_seconds+1}} },
      })
    ).status(),
  ).toBe(200);
  await page
    .getByRole("button", { name: "保存并生效", exact: true })
    .click();
  await expect(page.getByRole("alert")).toContainText("输入已保留");
  await expect(
    page.getByLabel("启用欠费规则 账户余额不足", { exact: true }),
  ).not.toBeChecked();
  page.once("dialog", (d) => d.accept());
  await scope.selectOption(b.id);
  await expect(
    page.getByLabel("启用欠费规则 账户余额不足", { exact: true }),
  ).toBeChecked();
  await page.getByLabel("启用欠费规则 账户余额不足", { exact: true }).uncheck();
  await page.route(`**/api/admin/live/channels/${b.id}`, (r) => r.abort());
  await page
    .getByRole("button", { name: "保存并生效", exact: true })
    .click();
  await expect(page.getByRole("alert")).toBeVisible();
  await expect(page.locator(".settings-save-bar")).toContainText(
    "有未保存修改",
  );
  expect(
    (await draft(request)).config.channels.find((c: any) => c.id === b.id)
      .quota_rules[5].enabled,
  ).toBe(true);
});
test("渠道抽屉嵌套规则弹窗 Esc 只关闭编辑，恢复父窗口焦点", async ({
  page,
  request,
}) => {
  await create(request, "nested-error-modal");
  await login(page);
  await page.getByRole("link", { name: "渠道管理", exact: true }).click();
  await page.getByLabel("搜索渠道", {exact:true}).fill("nested-error-modal");
  const card = page
    .locator(".channel-group")
    .filter({ hasText: "nested-error-modal" });
  await card
    .getByRole("button", { name: "配置与 Key 池", exact: true })
    .click();
  const drawer = page.getByRole("dialog", {
    name: "渠道配置与凭据池",
    exact: true,
  });
  await drawer.getByRole("button", { name: "错误处理", exact: true }).click();
  const edit = drawer.getByRole("button", {
    name: "编辑欠费规则 账户余额不足",
    exact: true,
  });
  await edit.click();
  await page.getByLabel("规则6名称", { exact: true }).fill("不可残留的编辑");
  await page.keyboard.press("Escape");
  await expect(drawer).toBeVisible();
  await expect(edit).toBeFocused();
  await expect(drawer).not.toContainText("不可残留的编辑");
  await drawer
    .getByRole("button", { name: "最终错误消息", exact: true })
    .click();
  await drawer.getByRole("button", { name: "新增规则", exact: true }).click();
  await expect(
    page.getByRole("dialog", { name: "新增最终错误消息规则", exact: true }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(drawer).toBeVisible();
  await expect(
    drawer.getByRole("button", { name: "新增规则", exact: true }),
  ).toBeFocused();
});

test("切换渠道后不采用上一渠道在途返回的预置规则", async ({
  page,
  request,
}) => {
  const a = await create(request, "pending-defaults-a");
  const b = await create(request, "pending-defaults-b");
  const d = await draft(request);
  const { id: _id, ip_rewrite: _ip, route_identity_id: _identity, ...body } = a;
  expect(
    (
      await request.patch(`/api/admin/live/channels/${a.id}`, {
        headers,
        data: { ...body, draft_revision: d.revision, quota_rules: [] },
      })
    ).status(),
  ).toBe(200);
  await login(page);
  const scope = page.getByLabel("错误处理配置范围", { exact: true });
  await scope.selectOption(a.id);
  await expect(page.locator(".quota-rule-card")).toHaveCount(0);
  let release!: () => void;
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route("**/api/admin/live/quota-rules/defaults", async (route) => {
    const response = await route.fetch();
    await held;
    await route.fulfill({ response });
  });
  const pending = page.waitForRequest("**/api/admin/live/quota-rules/defaults");
  await page
    .getByRole("button", { name: "采用适用预置规则", exact: true })
    .click();
  await pending;
  await scope.selectOption(b.id);
  const response = page.waitForResponse("**/api/admin/live/quota-rules/defaults");
  release();
  await (await response).finished();
  await page.evaluate(
    () =>
      new Promise<void>((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(() => resolve())),
      ),
  );
  await expect(scope).toHaveValue(b.id);
  await expect(page.locator(".quota-rule-card")).toHaveCount(7);
  await expect(
    page.getByRole("button", { name: "保存并生效", exact: true }),
  ).toBeDisabled();
  await expect(page.locator(".settings-save-bar")).toContainText("已保存");
});
