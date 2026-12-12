import {
  test,
  expect,
  type APIRequestContext,
  type Page,
} from "./isolated-service";
const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function draft(request: APIRequestContext) {
  return (await (await request.get("/api/admin/live/draft", { headers })).json())
    .data;
}
async function channel(request: APIRequestContext, name: string) {
  const d = await draft(request);
  const r = await request.post("/api/admin/live/channels", {
    headers,
    data: {
      draft_revision: d.revision,
      name,
      adapter: "newapi",
      base_url: "https://example.test",
      enabled: true,
      protocols: ["openai_chat"],
      timeouts: {},
      error_rules: [],
    },
  });
  expect(r.status()).toBe(200);
  return (await r.json()).data.config.channels.at(-1).id as string;
}
async function login(page: Page, where: string) {
  await page.goto(`/admin/#${where}`);
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(
    page.getByRole("heading", {
      name: "渠道管理",
      exact: true,
    }),
  ).toBeVisible();
}
async function keyRows(request: APIRequestContext, ch: string) {
  return (
    await (
      await request.get(`/api/admin/live/keys?channel_id=${ch}`, { headers })
    ).json()
  ).data.items;
}

test("渠道四页签、保护上限与头IP保存取消及409", async ({
  page,
  request,
}, info) => {
  await login(page, "channels");
  await page.getByRole("button", { name: "新增渠道", exact: true }).click();
  const editor = page.getByRole("dialog", { name: "新增下游渠道" });
  await editor.getByLabel("渠道名称", { exact: true }).fill("browser-channel");
  await editor
    .getByLabel("Base URL", { exact: true })
    .fill("https://downstream.test");
  await editor.getByRole("button", { name: "调度策略", exact: true }).click();
  await expect(editor).toContainText("服务端保护上限：3600秒");
  await editor.getByLabel("渠道尝试策略", { exact: true }).selectOption("all");
  await editor.getByLabel("首个有效响应独立设置", { exact: true }).check();
  await editor.getByLabel("首个有效响应秒数", { exact: true }).fill("210");
  await editor
    .getByRole("button", { name: "请求头与 IP", exact: true })
    .click();
  await editor
    .getByLabel("新增或覆盖请求头", { exact: true })
    .fill("User-Agent: CustomGateway\nX-Trace-Mode: own");
  await editor.getByLabel("开启IP请求头替换", { exact: true }).check();
  await editor
    .getByLabel("粘贴IP地址", { exact: true })
    .fill("192.0.2.20\n2001:0db8::20\n192.0.2.20");
  await editor.getByRole("button", { name: "加入地址池", exact: true }).click();
  await editor.getByRole("button", { name: "错误处理", exact: true }).click();
  await editor.getByRole("button", { name: "最终错误消息", exact: true }).click();
  await editor
    .getByLabel("渠道欠费响应方式", { exact: true })
    .selectOption("custom");
  await editor
    .getByLabel("渠道欠费消息", { exact: true })
    .fill("本渠道余额不足，请稍后重试。");
  await editor
    .getByRole("button", { name: "保存并生效", exact: true })
    .click();
  await expect(editor).not.toBeVisible();
  const d = await draft(request);
  const ch = d.config.channels.find((c: any) => c.name === "browser-channel");
  expect(ch.header_set["User-Agent"]).toBe("CustomGateway");
  expect(ch.timeouts.first_response_seconds).toBe(210);
  expect(ch.ip_rewrite.addresses).toEqual(["192.0.2.20", "2001:db8::20"]);
  const row = page
    .locator(".channel-groups > .channel-group")
    .filter({ hasText: "browser-channel" });
  await row.getByRole("button", { name: "渠道设置", exact: true }).click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  const edit = page.getByRole("dialog", { name: "渠道配置与凭据池" });
  await edit.getByRole("button", { name: "请求头与 IP", exact: true }).click();
  await edit.getByLabel("导入IP文本", { exact: true }).setInputFiles({
    name: "ips.txt",
    mimeType: "text/plain",
    buffer: Buffer.from("192.0.2.21\n192.0.2.22"),
  });
  const before = await draft(request);
  await edit.getByRole("button", { name: "取消", exact: true }).click();
  expect((await draft(request)).revision).toBe(before.revision);
  expect(
    (await draft(request)).config.channels.find((c: any) => c.id === ch.id)
      .ip_rewrite.addresses,
  ).toHaveLength(2);
  await row.getByRole("button", { name: "渠道设置", exact: true }).click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  await edit
    .getByLabel("渠道名称", { exact: true })
    .fill("keep-after-conflict");
  const newer = await draft(request);
  await request.patch("/api/admin/live/draft", {
    headers,
    data: { draft_revision: newer.revision, settings: {...newer.config.settings,timeouts:{...newer.config.settings.timeouts,total_seconds:newer.config.settings.timeouts.total_seconds+1}} },
  });
  await edit.getByRole("button", { name: "保存并生效", exact: true }).click();
  await expect(edit.getByRole("alert")).toContainText("输入已保留");
  await expect(edit.getByLabel("渠道名称", { exact: true })).toHaveValue(
    "keep-after-conflict",
  );
  await edit.getByRole("button", { name: "取消", exact: true }).click();
  await page.screenshot({
    path: info.outputPath("channels-desktop.png"),
    fullPage: true,
    animations: "disabled",
  });
});

test("Key单个批量文件真实导入、即时启停及逐项冲突", async ({
  page,
  request,
}, info) => {
  const ch = await channel(request, "browser-key-channel");
  await login(page, "keys");
  await page.getByLabel("Key所属渠道", { exact: true }).selectOption(ch);
  await page.getByRole("button", { name: "导入 Key", exact: true }).click();
  const importer = page.getByRole("dialog", { name: "导入 Key" });
  await importer
    .getByLabel("导入Key所属渠道", { exact: true })
    .selectOption(ch);
  await importer
    .getByLabel("Key导入方式", { exact: true })
    .selectOption("single");
  await importer.getByLabel("导入Key名称", { exact: true }).fill("single-test");
  await importer
    .getByLabel("Key凭证内容", { exact: true })
    .fill("single-browser-credential");
  await importer
    .getByRole("button", { name: "导入并生效", exact: true })
    .click();
  await expect(importer.getByRole("status")).toContainText("新增1");
  await expect(importer.getByLabel("Key凭证内容", { exact: true })).toHaveValue(
    "",
  );
  await importer
    .getByLabel("Key导入方式", { exact: true })
    .selectOption("lines");
  await importer.getByLabel("导入Key名称", { exact: true }).fill("");
  await importer
    .getByLabel("Key凭证内容", { exact: true })
    .fill(
      "single-browser-credential\nbulk-browser-credential\ninvalid credential",
    );
  await importer
    .getByRole("button", { name: "导入并生效", exact: true })
    .click();
  await expect(importer.getByRole("status")).toContainText(
    "新增1 · 重复1 · 无效1",
  );
  await importer
    .getByLabel("Key导入方式", { exact: true })
    .selectOption("file");
  await importer.getByLabel("Key文本文件", { exact: true }).setInputFiles({
    name: "keys.txt",
    mimeType: "text/plain",
    buffer: Buffer.from("file-browser-credential"),
  });
  await importer
    .getByRole("button", { name: "导入并生效", exact: true })
    .click();
  await expect(importer.getByRole("status")).toContainText(
    "新增1 · 重复0 · 无效0",
  );
  await importer.getByRole("button", { name: "关闭", exact: true }).click();
  expect(
    await page.evaluate(() => ({
      local: Object.keys(localStorage),
      session: Object.keys(sessionStorage),
    })),
  ).toEqual({ local: [], session: ["prismgate.admin.session"] });
  const rows = await keyRows(request, ch);
  expect(rows).toHaveLength(3);
  await expect(page.locator(".key-card-list > .key-card")).toHaveCount(3);
  const first = page
    .locator(".key-card-list > .key-card")
    .filter({ hasText: "single-test" });
  page.once("dialog", (dialog) => dialog.accept());
  await first.getByRole("button", { name: "停用", exact: true }).click();
  await expect(first).toContainText("管理员手动停用");
  expect((await keyRows(request, ch))[0].enabled).toBe(false);
  await page.getByLabel("选择当前所有Key", { exact: true }).check();
  const selected = await keyRows(request, ch);
  const changed = await request.post("/api/admin/live/keys/state", {
    headers,
    data: {
      enabled: false,
      items: [
        {
          key_id: selected[1].id,
          expected_revision: selected[1].state_revision,
        },
      ],
    },
  });
  expect(changed.status()).toBe(200);
  await page.getByRole("button", { name: "批量启用", exact: true }).click();
  await expect(page.getByRole("status")).toContainText("冲突");
  await expect(page.getByRole("status")).toContainText("成功");
  const after = await keyRows(request, ch);
  expect(after[0].enabled).toBe(true);
  expect(after[1].enabled).toBe(false);
  expect(after[2].enabled).toBe(true);
  await page.getByRole("button", { name: "刷新", exact: true }).click();
  await expect(first).toContainText("已启用");
  const pool = page.getByRole("dialog", {
    name: "渠道配置与凭据池",
    exact: true,
  });
  const aligned = await pool.locator(".mini-stats .stat").evaluateAll((nodes) =>
    nodes.map((el) => {
      const label = el.querySelector("span").getBoundingClientRect(),
        number = el.querySelector("strong").getBoundingClientRect();
      return Math.abs(
        (label.top + label.bottom) / 2 - (number.top + number.bottom) / 2,
      );
    }),
  );
  expect(aligned.every((delta) => delta < 2)).toBe(true);
  const heights = await pool
    .locator(
      ".table-toolbar > button, .table-toolbar > input, .table-toolbar select",
    )
    .evaluateAll((nodes) =>
      nodes.map((el) => el.getBoundingClientRect().height),
    );
  expect(heights).toEqual([34, 34, 34, 34]);
  await pool.screenshot({
    path: info.outputPath("key-pool-aligned-desktop.png"),
    animations: "disabled",
  });
  // PG-012 provides real explicit probes; the former disabled placeholder is gone.
  await expect(first.getByRole("button", { name: /拨测/ })).toBeEnabled();
  await page.screenshot({
    path: info.outputPath("keys-desktop.png"),
    fullPage: true,
    animations: "disabled",
  });
  await first.getByRole("button", { name: "编辑", exact: true }).click();
  const detail = page.getByRole("dialog", { name: "Key 详情" });
  await expect(
    detail.getByRole("heading", { name: "运行信息", exact: true }),
  ).toBeVisible();
  await expect(
    detail.getByRole("button", { name: "替换凭证并生效", exact: true }),
  ).toBeDisabled();
  const sizes = await detail
    .locator(".button, .primary")
    .evaluateAll((nodes) =>
      nodes.map((el) => el.getBoundingClientRect().height),
    );
  expect(sizes.every((height) => height === 32)).toBe(true);
  const replacementGap = await detail
    .locator(".key-replacement-controls")
    .evaluate((el) => {
      const input = el.querySelector("input").getBoundingClientRect(),
        button = el.querySelector("button").getBoundingClientRect();
      return button.left - input.right;
    });
  expect(replacementGap).toBeGreaterThanOrEqual(10);
  await detail.screenshot({
    path: info.outputPath("key-detail-desktop.png"),
    animations: "disabled",
  });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await detail.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
    true,
  );
  await detail.locator(".key-replacement-controls").scrollIntoViewIfNeeded();
  await detail.screenshot({
    path: info.outputPath("key-detail-mobile.png"),
    animations: "disabled",
  });
  await page.setViewportSize({ width: 1440, height: 1000 });
  page.once("dialog", (dialog) => dialog.accept());
  await detail
    .getByRole("button", { name: "退役Key", exact: true })
    .click();
  await expect(detail).toContainText("已退役；活动引用：无");
  await detail.getByRole("button", { name: "关闭", exact: true }).click();
  await expect(first).toHaveCount(0);
  await page.getByRole("button", { name: "刷新", exact: true }).click();
  await expect(first).toHaveCount(0);
  expect((await keyRows(request,ch)).some((k:any)=>k.id===rows[0].id)).toBe(false);
  // Retained credentials/state remain available to the legacy read-only inventory.
  const inventory=await(await request.get(`/api/admin/keys?channel_id=${ch}`,{headers})).json();
  const retired=inventory.data.items.find((k:any)=>k.id===rows[0].id);
  expect(retired.draft_member).toBe(false);expect(retired.published_member).toBe(false);

});

test("手机IP文件、首次分配与单批换绑、移除及取消", async ({
  page,
  request,
}, info) => {
  const ch = await channel(request, "mobile-ops-channel");
  let d = await draft(request);
  const imp = await request.post("/api/admin/live/keys/import", {
    headers,
    data: {
      draft_revision: d.revision,
      channel_id: ch,
      format: "lines",
      content: "mobile-key-one\nmobile-key-two",
    },
  });
  expect(imp.status()).toBe(200);
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page, "channels");
  const row = page
    .locator(".channel-groups > .channel-group")
    .filter({ hasText: "mobile-ops-channel" });
  await row.getByRole("button", { name: "渠道设置", exact: true }).click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  const edit = page.getByRole("dialog", { name: "渠道配置与凭据池" });
  await edit.getByRole("button", { name: "请求头与 IP", exact: true }).click();
  await edit.getByLabel("开启IP请求头替换", { exact: true }).check();
  await edit.getByLabel("导入IP文本", { exact: true }).setInputFiles({
    name: "ip.txt",
    mimeType: "text/plain",
    buffer: Buffer.from(
      "192.0.2.101\n192.0.2.102\n192.0.2.103\n192.0.2.104\n192.0.2.105",
    ),
  });
  await page.screenshot({
    path: info.outputPath("channel-drawer-mobile.png"),
    fullPage: true,
    animations: "disabled",
  });
  await edit.getByRole("button", { name: "保存并生效", exact: true }).click();
  await expect(edit).not.toBeVisible();
  const keys = await keyRows(request, ch);
  expect(keys.map((k: any) => k.bound_ip)).toEqual([
    "192.0.2.101",
    "192.0.2.102",
  ]);
  await row.getByRole("button", { name: "渠道设置", exact: true }).click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  await edit.getByRole("button", { name: "请求头与 IP", exact: true }).click();
  await edit
    .getByRole("button", { name: "暂存换绑", exact: true })
    .first()
    .click();
  await edit.getByRole("button", { name: "保存并生效", exact: true }).click();
  await expect(edit).not.toBeVisible();
  expect((await keyRows(request, ch))[0].bound_ip).toBe("192.0.2.103");
  await row.getByRole("button", { name: "渠道设置", exact: true }).click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  await edit.getByRole("button", { name: "请求头与 IP", exact: true }).click();
  await edit.getByRole("button", { name: "暂存批量换绑", exact: true }).click();
  await edit.getByRole("button", { name: "取消", exact: true }).click();
  expect((await keyRows(request, ch))[0].bound_ip).toBe("192.0.2.103");
  await row.getByRole("button", { name: "渠道设置", exact: true }).click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  await edit.getByRole("button", { name: "请求头与 IP", exact: true }).click();
  await edit.getByRole("button", { name: "暂存批量换绑", exact: true }).click();
  await edit.getByRole("button", { name: "保存并生效", exact: true }).click();
  await expect(edit).not.toBeVisible();
  expect((await keyRows(request, ch)).map((k: any) => k.bound_ip)).toEqual([
    "192.0.2.101",
    "192.0.2.104",
  ]);
  await row.getByRole("button", { name: "渠道设置", exact: true }).click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  await edit.getByRole("button", { name: "请求头与 IP", exact: true }).click();
  await edit
    .getByRole("button", { name: "移除IP 192.0.2.101", exact: true })
    .click();
  await edit.getByRole("button", { name: "保存并生效", exact: true }).click();
  await expect(edit.getByRole("alert")).toBeVisible();
  await edit.getByRole("button", { name: "取消", exact: true }).click();
  await row.getByRole("button", { name: "渠道设置", exact: true }).click();
  await page.getByLabel("Key所属渠道", { exact: true }).selectOption(ch);
  await expect(page.locator(".key-card-list > .key-card")).toHaveCount(2);
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  const select = await page
    .getByLabel("Key所属渠道", { exact: true })
    .boundingBox();
  const label = await page.locator(".compact-field").boundingBox();
  expect(select!.y).toBeGreaterThanOrEqual(label!.y);
  expect(select!.y + select!.height).toBeLessThanOrEqual(
    label!.y + label!.height + 1,
  );
  await page.screenshot({
    path: info.outputPath("keys-mobile.png"),
    fullPage: true,
    animations: "disabled",
  });
});

test("200渠道有界分页及真实关闭删除", async ({ page, request }) => {
  test.setTimeout(90000);
  let current = await draft(request);
  expect(current.config.channels).toHaveLength(0);
  let index = 0;
  while (current.config.channels.length < 200) {
    await channel(request, `page-channel-${index++}`);
    current = await draft(request);
  }
  const overflow = await request.post('/api/admin/live/channels', {
    headers, data: {draft_revision:current.revision,name:'channel-over-limit',adapter:'newapi',base_url:'https://example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]},
  });
  expect(overflow.status()).toBe(422);
  expect((await overflow.json()).error.fields).toContainEqual({field:'channels',code:'too_many'});
  expect(await draft(request)).toEqual(current);
  await login(page, "channels");
  await expect(page.locator(".channel-groups > .channel-group")).toHaveCount(
    50,
  );
  await expect(
    page.getByText("共 200 个渠道 · 每页最多50个", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "下一页", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "上一页", exact: true }),
  ).toBeEnabled();
  await expect(page.locator(".channel-groups > .channel-group")).toHaveCount(
    50,
  );
  const row = page
    .locator(".channel-groups > .channel-group")
    .filter({ hasText: "page-channel-60" });
  await expect(row).toBeVisible();
  page.once("dialog", (dialog) => dialog.accept());
  const savedChannel = page.waitForResponse(r => r.url().includes("/api/admin/live/channels/") && r.request().method() === "PATCH");
  await row.getByRole("switch", { name: "渠道 page-channel-60 启用状态", exact: true }).click();
  expect((await savedChannel).status()).toBe(200);
  // Saving resets pagination to the first page. Wait for that reset before advancing.
  await expect(page.getByRole("button", { name: "上一页", exact: true })).toBeDisabled();
  await page.getByRole("button", { name: "下一页", exact: true }).click();
  await expect(row.getByRole("switch")).not.toBeChecked();
  await expect(row).toContainText("已停用");
  await row.getByRole("button", { name: "渠道设置", exact: true }).click();
  await page
    .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
    .getByRole("button", { name: "基本配置", exact: true })
    .click();
  const edit = page.getByRole("dialog", { name: "渠道配置与凭据池" });
  await edit.getByRole("button", { name: "删除渠道", exact: true }).click();
  const confirmation = page.getByRole("dialog", { name: "删除渠道", exact: true });
  await expect(confirmation).toContainText("page-channel-60");
  await confirmation.getByRole("button", { name: "确认删除", exact: true }).click();
  await expect(confirmation).not.toBeVisible();
  await expect(edit).not.toBeVisible();
  expect(
    (await draft(request)).config.channels.some(
      (c: any) => c.name === "page-channel-60",
    ),
  ).toBe(false);
  await page.getByLabel("搜索渠道", { exact: true }).fill("page-channel-150");
  await expect(page.locator(".channel-groups > .channel-group")).toHaveCount(1);
  await expect(page.locator(".channel-groups > .channel-group")).toContainText(
    "page-channel-150",
  );
  await expect(
    page.getByRole("button", { name: "下一页", exact: true }),
  ).toBeDisabled();
  let cleanup = await draft(request);
  for (const ch of cleanup.config.channels.filter((c: any) =>
    c.name.startsWith("page-channel-"),
  )) {
    const response = await request.delete(`/api/admin/live/channels/${ch.id}`, {
      headers,
      data: { draft_revision: cleanup.revision },
    });
    expect(response.status()).toBe(200);
    cleanup = (await response.json()).data;
  }
});

test("渠道分组内Key范围、未保存保护和七菜单", async ({
  page,
  request,
}, info) => {
  const a = await channel(request, "embedded-key-channel");
  await channel(request, "other-key-channel");
  await page.goto("/admin/#channels");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(
    page.getByRole("link", { name: "Key 池", exact: true }),
  ).toHaveCount(0);
  await expect(page.locator("nav a")).toHaveCount(7);
  await page
    .getByLabel("搜索渠道", { exact: true })
    .fill("embedded-key-channel");
  const group = page
    .locator(".channel-group")
    .filter({ hasText: "embedded-key-channel" });
  await expect(group).toHaveCount(1);
  await group
    .getByRole("button", { name: "展开渠道 embedded-key-channel" })
    .click();
  await expect(group).toContainText("尚未关联对外模型");
  await group
    .getByRole("button", { name: "收起渠道 embedded-key-channel" })
    .click();
  await expect(
    group.getByText("尚未关联对外模型", { exact: false }),
  ).not.toBeVisible();
  await group
    .getByRole("button", { name: "展开渠道 embedded-key-channel" })
    .click();
  await expect(group).toContainText("尚未关联对外模型");
  await page.screenshot({
    path: info.outputPath("channels-desktop.png"),
    fullPage: true,
  });
  await group
    .getByRole("button", { name: "渠道设置", exact: true })
    .click();
  await expect(page.getByLabel("Key所属渠道", { exact: true })).toHaveValue(a);
  await page.getByRole("button", { name: "导入 Key", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "返回渠道列表", exact: true }),
  ).toBeDisabled();
  await page
    .getByRole("dialog", { name: "导入 Key", exact: true })
    .getByRole("button", { name: "关闭", exact: true })
    .click();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(
    page.getByRole("dialog", { name: "渠道配置与凭据池", exact: true }).first(),
  ).toBeInViewport();
  await expect(page.locator(".sidebar")).toHaveCSS(
    "transform",
    "matrix(1, 0, 0, 1, -220, 0)",
  );
  const importButton = page.getByRole("button", {
    name: "导入 Key",
    exact: true,
  });
  await expect(importButton).toBeInViewport();
  await importButton.click();
  await expect(
    page.getByRole("dialog", { name: "导入 Key", exact: true }),
  ).toBeVisible();
  await page
    .getByRole("dialog", { name: "导入 Key", exact: true })
    .getByRole("button", { name: "关闭", exact: true })
    .click();
  await page.screenshot({
    path: info.outputPath("embedded-keys-mobile.png"),
    fullPage: true,
    animations: "disabled",
  });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.getByRole("button", { name: "返回渠道列表", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "新增渠道", exact: true }),
  ).toBeVisible();
});
