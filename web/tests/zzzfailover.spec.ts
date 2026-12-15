import { saveModelMapping, closeModelEditor } from "./model-editor-helpers";
import {
  test,
  expect,
  type APIRequestContext,
  type Page,
} from "./isolated-service";
import { createServer } from "node:http";
const admin = "foundation-test-admin-" + "a".repeat(32),
  upstream = "foundation-test-upstream-a-" + "b".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function read(r: APIRequestContext, p: string) {
  const res = await r.get("/api/admin/live/" + p, { headers });
  expect(res.status(), await res.text()).toBe(200);
  return (await res.json()).data;
}
async function write(
  r: APIRequestContext,
  p: string,
  data: unknown,
  method = "POST",
) {
  const res = await r.fetch("/api/admin/live/" + p, { headers, method, data });
  expect(res.status(), await res.text()).toBe(200);
  return (await res.json()).data;
}
async function activeConfig(r: APIRequestContext) {
  const d=await read(r,"draft");return {version_id:d.base_version_id,draft:d};
}
async function login(page: Page) {
  await page.goto("/admin/#models");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
}
async function edit(page: Page, name: string) {
  await page
    .locator("tr")
    .filter({ hasText: name })
    .getByRole("button", { name: "编辑", exact: true })
    .click();
  return page.getByRole("dialog", { name: "编辑模型与报价" });
}

test("模型基本预算、Responses提示、真实生效、兼容迁移及尝试日志", async ({
  page,
  request,
}, info) => {
  test.setTimeout(90000);
  let mode = "rate",
    calls: string[] = [];
  const server = createServer((req, res) => {
    req.resume();
    req.on("end", () => {
      const key = String(req.headers.authorization);
      calls.push(key);
      res.setHeader("Content-Type", "application/json");
      if (key.includes("fo-A")) {
        res.statusCode = mode === "quota" ? 403 : 429;
        res.end(
          mode === "quota"
            ? JSON.stringify({
                error: {
                  code: "insufficient_user_quota",
                  message: "wallet quota insufficient",
                },
              })
            : "limited",
        );
        return;
      }
      res.end(JSON.stringify({ choices: [{ message: { content: "ok" } }] }));
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const address = server.address();
  if (!address || typeof address === "string") throw Error("listen");
  try {
    let d = await read(request, "draft");
    const ids: string[] = [];
    for (const suffix of ["A", "B"]) {
      d = await write(request, "channels", {
        draft_revision: d.revision,
        name: "fo-" + suffix,
        adapter: "newapi",
        base_url: `http://127.0.0.1:${address.port}`,
        enabled: true,
        protocols: ["openai_chat", "openai_responses"],
        timeouts: {},
        error_rules: [],
      });
      const id = d.config.channels.at(-1).id;
      ids.push(id);
      await write(request, "keys/import", {
        draft_revision: d.revision,
        channel_id: id,
        format: "lines",
        content: suffix === "A" ? "fo-A1\nfo-A2\nfo-A3" : "fo-B1",
      });
      d = await read(request, "draft");
    }
    for (const [name, legacy] of [
      ["fo-one", false],
      ["fo-many", false],
      ["fo-legacy", true],
    ] as const) {
      d = await write(request, "models", {
        draft_revision: d.revision,
        public_name: name,
        protocols: ["openai_chat", "openai_responses"],
        channel_strategy: "round_robin",
        ...(legacy ? { routing_policy: { mode: "legacy" } } : {}),
        channel_bindings: ids.map((channel_id, i) => ({
          association_id: "",
          channel_id,
          enabled: true,
          weight: 1,
          routing_strategy: "round_robin",
          routes: [
            {
              target_route_id: "",
              downstream_name: "fo-target-" + i,
              enabled: true,
              weight: 1,
            },
          ],
        })),
        price: {
          billing_type: "token",
          input_usd_per_million: "1",
          output_usd_per_million: "2",
          cache_read_usd_per_million: "0.1",
          cache_write_usd_per_million: "1",
        },
      });
    }
    await activeConfig(request);
    await login(page);
    await page.getByRole("button", { name: "新增模型", exact: true }).click();
    let editor = page.getByRole("dialog", { name: "新增模型映射" });
    await expect(editor.getByLabel("最多渠道", { exact: true })).toHaveValue(
      "3",
    );
    await expect(
      editor.getByLabel("每渠道最多 Key", { exact: true }),
    ).toHaveValue("2");
    await expect(
      editor.getByLabel("整次最多调用", { exact: true }),
    ).toHaveValue("6");
    await expect(
      editor.getByLabel("模型整次总时长", { exact: true }),
    ).toHaveValue("900");
    const revision = (await read(request, "draft")).revision;
    await editor.getByRole("button", { name: "取消", exact: true }).click();
    expect((await read(request, "draft")).revision).toBe(revision);
    editor = await edit(page, "fo-one");
    await expect(editor.getByRole("note")).toContainText(
      "previous_response_id",
    );
    await expect(editor.getByRole("note")).toContainText("原目标模型和原 Key");
    await editor
      .getByRole("button", { name: "上游支持协议（可多选）", exact: true })
      .click();
    await editor
      .getByRole("checkbox", { name: "Responses", exact: true })
      .uncheck();
    await expect(editor.getByRole("note")).not.toBeVisible();
    await editor
      .getByRole("checkbox", { name: "Responses", exact: true })
      .check();
    await expect(editor.getByRole("note")).toBeVisible();
    await editor
      .getByRole("button", { name: "上游支持协议（可多选）", exact: true })
      .press("Escape");
    await editor.getByLabel("最多渠道", { exact: true }).fill("1");
    await editor.getByLabel("整次最多调用", { exact: true }).fill("1");
    await editor.locator("summary").filter({ hasText: "高级" }).click();
    await expect(
      editor.getByLabel("模糊传输 / 首响应超时：允许换渠道"),
    ).not.toBeChecked();
    await editor.getByLabel("模糊传输 / 首响应超时：允许换渠道").check();
    await expect(editor).toContainText("重复计费");
    await editor.getByLabel("模糊传输 / 首响应超时：允许换渠道").uncheck();
    await page.screenshot({ path: info.outputPath("budget-desktop.png") });
    await page.setViewportSize({ width: 390, height: 844 });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(390);
    await page.screenshot({ path: info.outputPath("budget-mobile.png") });
    await editor.getByRole("note").scrollIntoViewIfNeeded();
    await page.screenshot({ path: info.outputPath("responses-mobile.png") });
    await page.setViewportSize({ width: 1440, height: 1000 });
    await saveModelMapping(editor);
    await closeModelEditor(editor);
    const invoke = async (name: string) => {
      const before = calls.length;
      const res = await request.post("/v1/chat/completions", {
        headers: { Authorization: `Bearer ${upstream}` },
        data: { model: name },
      });
      return {
        status: res.status(),
        body: await res.text(),
        calls: calls.length - before,
      };
    };
    // Saving immediately activates this model budget; other models keep their own budgets.
    expect(await invoke("fo-one")).toMatchObject({ status: 503, calls: 1 });
    await activeConfig(request);
    // RR starts the next request at B, still respecting the one-call budget.
    expect(await invoke("fo-one")).toMatchObject({ status: 200, calls: 1 });
    expect(await invoke("fo-many")).toMatchObject({ status: 200, calls: 2 });
    editor = await edit(page, "fo-one");
    await expect(
      editor.getByLabel("整次最多调用", { exact: true }),
    ).toHaveValue("1");
    await editor.getByLabel("整次最多调用模式").selectOption("all");
    await expect(
      editor.getByLabel("整次最多调用", { exact: true }),
    ).not.toBeVisible();
    await editor.getByLabel("整次最多调用模式").selectOption("limited");
    await editor.getByLabel("整次最多调用", { exact: true }).fill("4");
    // Real 409 from another writer; preserve form input.
    d = await read(request, "draft");
    await write(
      request,
      "draft",
      { draft_revision: d.revision, settings: {...d.config.settings,timeouts:{...d.config.settings.timeouts,total_seconds:d.config.settings.timeouts.total_seconds+1}} },
      "PATCH",
    );
    const conflict = page.waitForResponse(response =>
      response.request().method() === "PATCH" &&
      response.url().endsWith(`/api/admin/live/models/${d.config.models.find((m: any) => m.public_name === "fo-one").id}`),
    );
    await editor
      .getByRole("button", { name: "保存并生效", exact: true })
      .click();
    expect((await conflict).status()).toBe(409);
    await expect(editor.getByRole("alert")).toBeVisible();
    await expect(
      editor.getByLabel("整次最多调用", { exact: true }),
    ).toHaveValue("4");
    page.once("dialog", dialog => dialog.accept());
    await editor.getByRole("button", { name: "取消", exact: true }).click();
    await expect(editor).toHaveCount(0);
    await page.reload();
    await expect(
      page.getByRole("button", { name: "新增模型", exact: true }),
    ).toBeVisible();
    editor = await edit(page, "fo-one");
    await editor.getByLabel("模型整次总时长", { exact: true }).fill("3601");
    await editor
      .getByRole("button", { name: "保存并生效", exact: true })
      .click();
    await expect(editor.getByRole("alert")).toBeVisible();
    await expect(
      editor.getByLabel("模型整次总时长", { exact: true }),
    ).toHaveValue("3601");
    page.once("dialog", dialog => dialog.accept());
    await editor.getByRole("button", { name: "取消", exact: true }).click();
    await expect(editor).toHaveCount(0);
    editor = await edit(page, "fo-legacy");
    await expect(editor).toContainText("次数与总时长来自系统设置");
    await editor.getByLabel("模型执行模式").selectOption("failover");
    await expect(
      editor.getByLabel("整次最多调用", { exact: true }),
    ).toHaveValue("6");
    await saveModelMapping(editor);
    await closeModelEditor(editor);
    await page
      .getByRole("link", { name: /配置变更记录/ })
      .first()
      .click();
    await page.locator(".release-table tbody tr").first().getByRole("button", {name:"查看变更", exact:true}).click();
    const change = page.getByRole("dialog", {name:/配置变更 ·/});
    await expect(change).toContainText("故障切换与预算");
    await page.screenshot({ path: info.outputPath("policy-diff.png") });
    await change.getByRole("button", {name:"关闭", exact:true}).click();
    await page.goto("/admin/#models");
    editor = await edit(page, "fo-many");
    await editor.getByLabel("整次最多调用模式").selectOption("all");
    await saveModelMapping(editor);
    await closeModelEditor(editor);
    expect(
      (await read(request, "draft")).config.models.find(
        (m: any) => m.public_name === "fo-many",
      ).routing_policy.max_calls,
    ).toEqual({ mode: "all" });
    await activeConfig(request);
    mode = "quota";
    const result = await invoke("fo-many");
    expect(result).toMatchObject({ status: 200, calls: 3 });
    await expect
      .poll(async () =>
        (await read(request, "logs?model=fo-many")).items.some(
          (r: any) => r.attempts === 3,
        ),
      )
      .toBeTruthy();
    // Navigate through the console and submit the actual filter before opening
    // the request; filling the input alone leaves the unfiltered list active.
    await page.getByRole("link", { name: "请求日志", exact: true }).click();
    await expect(page.getByRole("heading", { name: "请求日志", exact: true })).toBeVisible();
    await expect(page).toHaveURL(/\/admin\/#logs$/);
    await page.getByLabel("日志模型名称", { exact: true }).fill("fo-many");
    const filteredLogs = page.waitForResponse(response => {
      const url = new URL(response.url());
      return url.pathname === "/api/admin/live/logs" &&
        url.searchParams.get("model") === "fo-many" &&
        response.request().method() === "GET";
    });
    await page.getByRole("button", { name: "筛选", exact: true }).click();
    const filtered = await filteredLogs;
    expect(filtered.status(), await filtered.text()).toBe(200);
    await page
      .locator("tr")
      .filter({ hasText: "fo-many" })
      .filter({ hasText: "成功" })
      .first()
      .click();
    const log = page.getByRole("dialog", { name: "请求详情" });
    await expect(log.getByLabel("请求尝试预算")).toContainText(
      "2 渠道 / 3 次调用",
    );
    await expect(log.locator(".attempt-chain")).toContainText("换 Key");
    await expect(log.locator(".attempt-chain")).toContainText("换渠道");
    await expect(log.locator(".attempt-chain")).toContainText("fo-B");
    await page.screenshot({
      path: info.outputPath("actual-attempt-chain.png"),
    });
    await page.setViewportSize({ width: 390, height: 844 });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(390);
    await log.getByLabel("请求尝试预算").scrollIntoViewIfNeeded();
    await page.screenshot({
      path: info.outputPath("attempt-chain-mobile.png"),
    });
    await page.setViewportSize({ width: 1440, height: 1000 });
    await log.getByRole("button", { name: "关闭弹窗", exact: true }).click();
    await page.goto("/admin/#settings");
    await page.getByRole("button", { name: "调度与超时", exact: true }).click();
    await expect(page.locator(".settings-content")).toContainText(
      "previous_response_id",
    );
    await expect(page.locator(".settings-content")).toContainText(
      "模型与报价 → 基本配置",
    );
  } finally {
    server.closeAllConnections();
    await new Promise<void>((resolve) => server.close(() => resolve()));
  }
});

test("Responses相关操作分别提示草稿发布与即时停用，取消无副作用", async ({
  page,
  request,
}) => {
  let d = await read(request, "draft");
  const ids: string[] = [];
  for (const name of ["impact-A", "impact-B"]) {
    d = await write(request, "channels", {
      draft_revision: d.revision,
      name,
      adapter: "newapi",
      base_url: "https://impact.example.test",
      enabled: true,
      protocols: ["openai_chat", "openai_responses"],
      timeouts: {},
      error_rules: [],
    });
    ids.push(d.config.channels.at(-1).id);
  }
  await write(request, "keys/import", {
    draft_revision: d.revision,
    channel_id: ids[0],
    format: "single",
    content: "impact-only-key",
  });
  d = await read(request, "draft");
  d = await write(request, "models", {
    draft_revision: d.revision,
    public_name: "impact-model",
    protocols: ["openai_chat", "openai_responses"],
    channel_strategy: "round_robin",
    channel_bindings: ids.map((channel_id) => ({
      association_id: "",
      channel_id,
      enabled: true,
      weight: 1,
      routing_strategy: "round_robin",
      routes: ["first", "second"].map((downstream_name) => ({
        target_route_id: "",
        downstream_name,
        enabled: true,
        weight: 1,
      })),
    })),
    price: {
      billing_type: "token",
      input_usd_per_million: "1",
      output_usd_per_million: "2",
      cache_read_usd_per_million: "0",
      cache_write_usd_per_million: "0",
    },
  });
  await activeConfig(request);
  const before = (await read(request, "draft")).revision;
  await login(page);
  const messages: string[] = [];
  let accept = false;
  page.on("dialog", async (dialog) => {
    messages.push(dialog.message());
    if (accept) await dialog.accept();
    else await dialog.dismiss();
  });
  let editor = await edit(page, "impact-model");
  const card = editor.locator(".binding-card").first();
  await editor.getByLabel("关联渠道启用1", { exact: true }).click();
  await expect(
    editor.getByLabel("关联渠道启用1", { exact: true }),
  ).toBeChecked();
  await card.getByRole("button", { name: "移除关联", exact: true }).click();
  await expect(editor.locator(".binding-card")).toHaveCount(2);
  await editor.getByLabel("渠道1路由1启用", { exact: true }).click();
  await expect(
    editor.getByLabel("渠道1路由1启用", { exact: true }),
  ).toBeChecked();
  await card
    .getByRole("button", { name: "移除 渠道1目标模型1", exact: true })
    .first()
    .click();
  await expect(
    editor.getByLabel("渠道1目标模型2", { exact: true }),
  ).toBeVisible();
  expect(messages).toHaveLength(4);
  for (const message of messages) expect(message).toContain("保存并生效后");
  // Budget/weight edits do not warn or alter route identity.
  await editor.getByLabel("整次最多调用", { exact: true }).fill("5");
  expect(messages).toHaveLength(4);
  accept = true;
  await editor.getByLabel("渠道1路由1启用", { exact: true }).click();
  await saveModelMapping(editor);
  await closeModelEditor(editor);
  d = await read(request, "draft");
  expect(
    d.config.models.find((m: any) => m.public_name === "impact-model")
      .channel_bindings[0].routes[0].enabled,
  ).toBe(false);
  expect((await read(request, "runtime")).active_version_id).toBe(
    d.base_version_id,
  );
  // Restore draft to current active configuration through the real API.

  await page.getByRole("link", { name: "渠道管理", exact: true }).click();
  await expect(page.getByRole("button", { name: "新增渠道", exact: true })).toBeVisible();
  await page.reload();
  await expect(
    page.getByRole("button", { name: "新增渠道", exact: true }),
  ).toBeVisible();
  await expect(page.getByLabel("管理员 Key", { exact: true })).toHaveCount(0);
  await page.getByPlaceholder("搜索渠道名称或地址").fill("impact-A");
  const group = page.locator(".channel-group").filter({ hasText: "impact-A" });
  accept = false;
  await group.getByRole("switch", { name: "渠道 impact-A 启用状态", exact: true }).click();
  expect(messages.at(-1)).toContain("保存并生效后");
  expect(
    (await read(request, "draft")).config.channels.find(
      (c: any) => c.id === ids[0],
    ).enabled,
  ).toBe(true);
  await group
    .getByRole("button", { name: "渠道设置", exact: true })
    .click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  const ch = page.getByRole("dialog", { name: "渠道配置与凭据池" });
  await ch.getByLabel("渠道开启（当前配置）", { exact: true }).click();
  expect(messages.at(-1)).toContain("保存并生效后");
  await ch.getByRole("button", { name: "取消", exact: true }).click();
  await group
    .getByRole("button", { name: "渠道设置", exact: true })
    .click();
  const pool = page.getByRole("dialog", { name: "渠道配置与凭据池" });
  const key = (await read(request, "keys?channel_id=" + ids[0])).items[0];
  await pool.getByRole("button", { name: "停用", exact: true }).click();
  expect(messages.at(-1)).toContain("立即生效");
  expect(
    (await read(request, "keys?channel_id=" + ids[0])).items[0].enabled,
  ).toBe(true);
  accept = true;
  await pool.getByRole("button", { name: "停用", exact: true }).click();
  await expect
    .poll(
      async () =>
        (await read(request, "keys?channel_id=" + ids[0])).items[0].enabled,
    )
    .toBe(false);
  await pool.getByRole("button", { name: "编辑", exact: true }).click();
  const detail = page.getByRole("dialog", { name: "Key 详情" });
  accept = false;
  await detail
    .getByRole("button", { name: "退役Key", exact: true })
    .click();
  expect(messages.at(-1)).toContain("退役后");
  expect(
    (await read(request, "draft")).config.keys.some(
      (k: any) => k.id === key.id,
    ),
  ).toBe(true);
  accept = true;
  await detail
    .getByRole("button", { name: "退役Key", exact: true })
    .click();
  await expect
    .poll(async () =>
      (await read(request, "draft")).config.keys.some(
        (k: any) => k.id === key.id,
      ),
    )
    .toBe(false);
  expect((await read(request, "draft")).revision).toBeGreaterThan(before);
});

test("模型路由不可用规则的四协议预览、发布、固定回退与历史结果", async ({
  page,
  request,
}, info) => {
  test.setTimeout(60000);
  let mode = "rate";
  let calls = 0;
  const server = createServer((req, res) => {
    req.resume();
    req.on("end", () => {
      calls++;
      res.setHeader("Content-Type", "application/json");
      if (
        mode === "invalid" &&
        String(req.headers.authorization).includes("rules-B")
      ) {
        res.statusCode = 400;
        res.end(
          '{"error":{"code":"invalid_request_error","message":"bad parameter"}}',
        );
      } else {
        res.statusCode = 429;
        res.end('{"error":{"message":"rate limited"}}');
      }
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const address = server.address();
  if (!address || typeof address === "string") throw Error("listen");
  try {
    let d = await read(request, "draft");
    const ids: string[] = [];
    const rid = (await write(request, "error-rules/new-id", {})).id;
    for (const name of ["rules-A", "rules-B"]) {
      d = await write(request, "channels", {
        draft_revision: d.revision,
        name,
        adapter: "newapi",
        base_url: `http://127.0.0.1:${address.port}`,
        enabled: true,
        protocols: ["openai_chat"],
        timeouts: {},
        error_rules:
          name === "rules-B"
            ? [
                {
                  id: rid,
                  name: "B参数专用",
                  enabled: true,
                  source: "downstream",
                  match: { statuses: [400] },
                  response: { message: "B参数有误" },
                },
              ]
            : [],
      });
      ids.push(d.config.channels.at(-1).id);
      await write(request, "keys/import", {
        draft_revision: d.revision,
        channel_id: ids.at(-1),
        format: "single",
        content: name + "-key",
      });
      d = await read(request, "draft");
    }
    d = await write(request, "models", {
      draft_revision: d.revision,
      public_name: "rules-failover-model",
      protocols: ["openai_chat"],
      channel_strategy: "round_robin",
      channel_bindings: ids.map((channel_id) => ({
        association_id: "",
        channel_id,
        enabled: true,
        weight: 1,
        routing_strategy: "round_robin",
        routes: [
          {
            target_route_id: "",
            downstream_name: "target",
            enabled: true,
            weight: 1,
          },
        ],
      })),
      price: {
        billing_type: "token",
        input_usd_per_million: "1",
        output_usd_per_million: "2",
        cache_read_usd_per_million: "0",
        cache_write_usd_per_million: "0",
      },
    });
    await activeConfig(request);
    const invoke = async () => {
      const before = calls;
      const res = await request.post("/v1/chat/completions", {
        headers: { Authorization: `Bearer ${upstream}` },
        data: { model: "rules-failover-model" },
      });
      return {
        status: res.status(),
        body: await res.text(),
        calls: calls - before,
      };
    };
    const original = await invoke();
    expect(original).toMatchObject({ status: 503, calls: 2 });
    expect(original.body).toContain("当前模型暂时不可用");
    await login(page);
    await page.goto("/admin/#settings");
    await page.getByRole("button", { name: "错误处理", exact: true }).click();
    await page.getByRole("tab", { name: "最终错误消息", exact: true }).click();
    await page.getByLabel("错误处理配置范围", { exact: true }).selectOption("");
    const row = page
      .locator(".error-rule-row")
      .filter({ hasText: "模型路由不可用" });
    await row
      .getByRole("button", { name: "编辑规则 模型路由不可用", exact: true })
      .click();
    const editor = page.getByRole("region", { name: "编辑错误规则" });
    await expect(
      editor.getByRole("checkbox", {
        name: "模型路由不可用（候选或预算耗尽）",
        exact: true,
      }),
    ).toBeChecked();
    await editor.getByLabel("规则返回消息").fill("模型繁忙，请稍后再试");
    await editor.getByRole("button", { name: "暂存规则", exact: true }).click();
    await expect(editor).not.toBeVisible();
    await row
      .getByRole("button", { name: "上移 模型路由不可用", exact: true })
      .click();
    await page.getByRole("button", { name: "测试规则", exact: true }).click();
    await page.getByLabel("测试场景").selectOption("routing");
    const result = page.getByLabel("规则测试结果");
    for (const protocol of [
      "openai_chat",
      "openai_responses",
      "anthropic_messages",
      "gemini",
    ]) {
      await page.getByLabel("测试协议").selectOption(protocol);
      await page
        .getByRole("button", { name: "执行规则测试", exact: true })
        .click();
      await expect(result).toContainText("模型繁忙，请稍后再试");
      await expect(result).toContainText("HTTP 503");
    }
    await page.screenshot({
      path: info.outputPath("routing-rule-desktop.png"),
    });
    await page.setViewportSize({ width: 390, height: 844 });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(390);
    await page.screenshot({ path: info.outputPath("routing-rule-mobile.png") });
    await page.setViewportSize({ width: 1440, height: 1000 });
    expect((await invoke()).body).toContain("当前模型暂时不可用");
    await page.getByRole("button", { name: "关闭测试", exact: true }).click();
    await page
      .getByRole("button", { name: "保存并生效", exact: true })
      .click();
    await expect(page.locator(".settings-save-bar")).toContainText("已保存");
    expect((await invoke()).body).toContain("模型繁忙，请稍后再试");
    await activeConfig(request);
    const changed = await invoke();
    expect(changed).toMatchObject({ status: 503, calls: 2 });
    expect(changed.body).toContain("模型繁忙，请稍后再试");
    await expect
      .poll(
        async () =>
          (await read(request, "logs?model=rules-failover-model")).items.length,
      )
      .toBeGreaterThanOrEqual(4);
    const logs = await read(request, "logs?model=rules-failover-model");
    const old = logs.items.at(-1);
    expect(old).toBeTruthy();
    const oldSnapshot = await read(
      request,
      "logs/" + old.id + "/snapshot?attempt=final",
    );
    expect(
      Buffer.from(
        oldSnapshot.fields.upstream_response.base64,
        "base64",
      ).toString(),
    ).toContain("当前模型暂时不可用");
    mode = "invalid";
    const invalid = await invoke();
    expect(invalid.status).toBe(503);
    expect(invalid.body).toContain("B参数有误");
    expect(invalid.calls).toBeLessThanOrEqual(2);
    mode = "rate";
    await page.reload(); // The authenticated session is restored in this tab.
    await page.getByRole("button", { name: "错误处理", exact: true }).click();
    await page.getByRole("tab", { name: "最终错误消息", exact: true }).click();
    await page.getByLabel("错误处理配置范围", { exact: true }).selectOption("");
    await row
      .getByRole("switch", { name: "启用规则 模型路由不可用", exact: true })
      .click();
    await page
      .getByRole("button", { name: "保存并生效", exact: true })
      .click();
    await expect(page.locator(".settings-save-bar")).toContainText("已保存");
    await activeConfig(request);
    const fallback = await invoke();
    expect(fallback).toMatchObject({ status: 503, calls: 2 });
    expect(fallback.body).toContain("当前模型暂时不可用");
    const keys = await read(request, "keys?channel_id=" + ids[0]);
    expect(keys.items.every((k: any) => k.enabled)).toBe(true);
  } finally {
    server.closeAllConnections();
    await new Promise<void>((resolve) => server.close(() => resolve()));
  }
});
