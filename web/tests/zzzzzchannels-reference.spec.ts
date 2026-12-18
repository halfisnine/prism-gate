import { test, expect, discardChannelChanges, type APIRequestContext } from "./isolated-service";
const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function read(r: APIRequestContext, path = "draft") {
  const out = await r.get(`/api/admin/live/${path}`, { headers });
  expect(out.status()).toBe(200);
  return (await out.json()).data;
}
async function write(r: APIRequestContext, path: string, data: unknown) {
  const out = await r.post(`/api/admin/live/${path}`, { headers, data });
  expect(out.status(), await out.text()).toBe(200);
  return (await out.json()).data;
}
test("渠道三图：聚合首页、Key卡片及基本配置抽屉，真实API和移动布局", async ({
  page,
  request,
}, info) => {
  let d = await read(request);
  const ids: string[] = [];
  for (const [i, name] of [
    "newapi",
    "kiro2cc",
    "azure-relay",
    "kiro-test-cc",
  ].entries()) {
    d = await write(request, "channels", {
      draft_revision: d.revision,
      name: `渠道样式 · ${name}`,
      adapter: i === 1 ? "sub2api" : "newapi",
      base_url: `https://${name}.example.test`,
      enabled: true,
      protocols:
        i === 3 ? ["anthropic_messages"] : ["openai_chat", "openai_responses"],
      timeouts: {},
      error_rules: [],
    });
    const channel = d.config.channels.at(-1).id;
    ids.push(channel);
    await write(request, "keys/import", {
      draft_revision: d.revision,
      channel_id: channel,
      format: "lines",
      content: `channel-visual-${name}-main\nchannel-visual-${name}-backup`,
    });
    d = await read(request);
  }
  d = await write(request, "models", {
    draft_revision: d.revision,
    public_name: "channel-visual-gpt4o",
    protocols: ["openai_chat"],
    channel_strategy: "round_robin",
    channel_bindings: ids.slice(0, 2).map((channel_id) => ({
      association_id: "",
      channel_id,
      enabled: true,
      weight: 1,
      routing_strategy: "round_robin",
      routes: [
        {
          target_route_id: "",
          downstream_name: "gpt-4o-2024-08-06",
          enabled: true,
          weight: 1,
        },
      ],
    })),
    price: {
      billing_type: "token",
      input_usd_per_million: "2.5",
      output_usd_per_million: "10",
      cache_read_usd_per_million: "0.25",
      cache_write_usd_per_million: "2.5",
    },
  });
  await page.setViewportSize({ width: 2508, height: 1251 });
  await page.goto("/admin/#channels");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByLabel("搜索渠道", { exact: true }).fill("渠道样式");
  const groups = page.locator(".channel-groups > .channel-group");
  await expect(groups).toHaveCount(4);
  await expect(page.locator(".page-actions").getByRole("button", { name: "全部 Key", exact: true })).toHaveCount(0);
  await expect(
    page.getByRole("button", { name: /发现新模型|模型发现|紧凑列表模式/ }),
  ).toHaveCount(0);
  await expect(page.locator(".channel-mapping-table")).toHaveCount(0);
  await page.evaluate(() =>
    Promise.all([
      document.fonts.load("13px PrismInter"),
      document.fonts.load("13px PrismMono"),
    ]),
  );
  const capture = async (name: string) => {
    await page.screenshot({
      path: info.outputPath(name + ".png"),
      animations: "disabled",
      fullPage: true,
    });
  };
  await expect(page.locator(".page-channels h1")).toHaveCSS(
    "font-size",
    "22px",
  );
  await expect(page.locator(".page-channels h1")).toHaveCSS(
    "font-weight",
    "600",
  );
  await expect(page.locator(".channel-name-line > strong").first()).toHaveCSS(
    "font-size",
    "15px",
  );
  await expect(page.locator(".channel-name-line > strong").first()).toHaveCSS(
    "color",
    "rgb(11, 28, 48)",
  );
  await capture("01-channels-desktop");
  await page.setViewportSize({ width: 1680, height: 1000 });
  const row = groups.first().locator(".channel-group-head");
  expect((await row.boundingBox())!.height).toBeLessThanOrEqual(44);
  await expect(page.locator(".page-channels")).toHaveCSS("font-size", "13px");
  await expect(page.locator(".channel-identity small")).toHaveCount(0);
  await expect(page.locator(".channel-groups")).toHaveCSS("gap", "6px");
  await capture("01b-channels-compact-desktop");
  const channelNavigationSize = await page.locator(".main-shell > header").evaluate(e => getComputedStyle(e).fontSize);
  await page.getByRole("link", { name: /^模型与报价/ }).click();
  expect(await page.locator(".main-shell > header").evaluate(e => getComputedStyle(e).fontSize)).toBe(channelNavigationSize);
  await page.getByRole("link", { name: /^渠道管理/ }).click();
  await page.setViewportSize({ width: 1440, height: 1000 });
  expect((await row.boundingBox())!.height).toBeLessThanOrEqual(90);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(1440);
  await capture("01c-channels-compact-laptop");

  await page.getByLabel("搜索渠道", { exact: true }).fill("渠道样式");
  const group = groups.filter({ hasText: "渠道样式 · newapi" });
  await group
    .getByRole("button", { name: "展开渠道 渠道样式 · newapi", exact: true })
    .click();
  await expect(group.locator(".channel-mapping-table")).toContainText(
    "channel-visual-gpt4o",
  );
  await expect(
    group.getByRole("button", { name: "编辑映射", exact: true }),
  ).toBeVisible();
  await group
    .getByRole("button", { name: "收起渠道 渠道样式 · newapi", exact: true })
    .click();
  await group
    .getByRole("button", { name: "渠道设置", exact: true })
    .click();
  const keys = page.getByRole("dialog", {
    name: "渠道配置与凭据池",
    exact: true,
  });
  await expect(keys.locator(".key-card")).toHaveCount(2);
  await expect(keys.locator(":scope > .channel-tabs > button").first()).toHaveCSS("font-size", "13px");
  await expect(keys.locator(".management-table-card > .tabs button").first()).toHaveCSS("font-size", "13px");
  expect(Math.round((await keys.boundingBox())!.width)).toBe(840);
  await expect(keys).toContainText("成员变更保存后生效");
  await expect(keys.locator(".key-state-toggle").first()).toHaveCSS(
    "min-height",
    "22px",
  );
  await expect(keys.locator(".dialog-heading h2")).toHaveCSS(
    "font-size",
    "20px",
  );
  await expect(keys.locator(".key-card-identity strong").first()).toHaveCSS(
    "font-weight",
    "600",
  );
  await expect(keys.locator(".key-card-identity strong").first()).toHaveCSS(
    "font-size",
    "13px",
  );
  await expect(keys.locator(".key-policy-note")).toHaveCSS(
    "background-color",
    "rgb(228, 252, 242)",
  );
  expect((await keys.locator(".key-card").first().boundingBox())!.height).toBeLessThanOrEqual(120);
  expect((await keys.locator(":scope > .dialog-footer").boundingBox())!.height).toBeLessThanOrEqual(50);
  const keyCard = keys.locator(".key-card").first();
  // Read all rectangles in one animation frame; separate browser calls can
  // sample the drawer at different positions during its entrance transition.
  const columns = await keyCard.evaluate(el => [".key-card-top", ".key-card-state", ".key-card-actions"].map(s => {
    const r = el.querySelector(s)!.getBoundingClientRect();
    return {x:r.x, y:r.y, width:r.width, height:r.height};
  }));
  for (let i = 1; i < columns.length; i++) {
    expect(columns[i]!.x).toBeGreaterThan(columns[i - 1]!.x + columns[i - 1]!.width);
    expect(Math.abs(columns[i]!.y + columns[i]!.height / 2 - columns[0]!.y - columns[0]!.height / 2)).toBeLessThanOrEqual(1);
  }
  await expect(keyCard.locator(".key-card-actions button")).toHaveText(["验证", "编辑"]);
  await expect(keyCard.getByRole("button", { name: "详情", exact: true })).toHaveCount(0);
  await capture("02-key-drawer-desktop");
  await keys.getByLabel("Key所属渠道", { exact: true }).selectOption(ids[1]);
  await expect(keys.locator(".dialog-heading")).toContainText(
    "渠道样式 · kiro2cc",
  );
  await keys.getByLabel("Key所属渠道", { exact: true }).selectOption(ids[0]);
  await expect(keys.locator(".dialog-heading")).toContainText(
    "渠道样式 · newapi",
  );
  const first = keys.locator(".key-card").first();
  await expect(first.locator(".key-card-meta")).toHaveCount(0);
  await expect(first).not.toContainText(/已发布成员|固定 IP：|rev /);
  await first.getByRole("button", { name: "编辑", exact: true }).click();
  const detail = page.getByRole("dialog", { name: "Key 详情", exact: true });
  await expect(detail).toContainText("成员状态");
  await expect(detail).toContainText("固定IP");
  await expect(detail).toContainText("revision");
  await detail.getByRole("button", { name: "关闭", exact: true }).click();
  const id = (await read(request, `keys?channel_id=${ids[0]}`)).items[0].id;
  page.once("dialog", (dialog) => dialog.accept());
  await first.getByRole("button", { name: "停用", exact: true }).click();
  await expect(
    first.getByRole("button", { name: "启用", exact: true }),
  ).toBeVisible();
  expect(
    (await read(request, `keys?channel_id=${ids[0]}`)).items.find(
      (k: any) => k.id === id,
    ).enabled,
  ).toBe(false);
  await first.getByRole("button", { name: "启用", exact: true }).click();
  await keys.getByRole("button", { name: "基本配置", exact: true }).click();
  const basic = page.getByRole("dialog", {
    name: "渠道配置与凭据池",
    exact: true,
  });
  await expect(basic.getByLabel("渠道名称", { exact: true })).toHaveValue(
    "渠道样式 · newapi",
  );
  const fields = await Promise.all(
    ["渠道名称", "下游适配器", "Base URL"].map((n) =>
      basic.getByLabel(n, { exact: true }).boundingBox(),
    ),
  );
  expect(fields[0]!.x).toBe(fields[1]!.x);
  expect(fields[1]!.y).toBeGreaterThan(fields[0]!.y + fields[0]!.height);
  expect(fields[2]!.y).toBeGreaterThan(fields[1]!.y + fields[1]!.height);
  const enabledSwitch = basic.getByLabel("渠道开启（当前配置）", {
    exact: true,
  });
  await expect(enabledSwitch).toBeChecked();
  await expect(enabledSwitch).toHaveCSS("width", "40px");
  await expect(enabledSwitch).toHaveCSS("height", "22px");
  await expect(basic.getByLabel("渠道名称", { exact: true })).toHaveCSS(
    "font-size",
    "14px",
  );
  await expect(basic.getByLabel("Base URL", { exact: true })).toHaveCSS(
    "font-size",
    "14px",
  );
  await expect(basic.getByLabel("Base URL", { exact: true })).toHaveCSS(
    "font-weight",
    "400",
  );
  await expect(
    basic.locator(".channel-basic-fields > label").first(),
  ).toHaveCSS("font-size", "12px");
  await expect(
    basic.locator(".channel-basic-fields > label").first(),
  ).toHaveCSS("font-weight", "500");
  const typography = await page.evaluate(() => {
    const samples = [
      ".page-channels h1",
      ".channel-name-line > strong",
      ".channel-enable-cell",
      ".channel-config-drawer .dialog-heading h2",
      ".channel-basic-fields > label",
      ".channel-basic-fields input[aria-label='Base URL']",
    ];
    return {
      latinFontsLoaded:
        document.fonts.check("600 18px PrismInter") &&
        document.fonts.check("400 15px PrismMono"),
      samples: samples.map((selector) => {
        const css = getComputedStyle(document.querySelector(selector)!);
        return {
          selector,
          family: css.fontFamily,
          size: css.fontSize,
          weight: css.fontWeight,
          lineHeight: css.lineHeight,
          color: css.color,
          synthesis: css.fontSynthesis,
        };
      }),
    };
  });
  expect(typography.latinFontsLoaded).toBe(true);
  await info.attach("channel-typography", {
    body: JSON.stringify(typography, null, 2),
    contentType: "application/json",
  });
  for (const label of ["渠道名称", "下游适配器", "Base URL"])
    await expect(basic.getByLabel(label, { exact: true })).toHaveCSS("height", "34px");
  expect((await basic.locator(":scope > .dialog-footer").boundingBox())!.height).toBeLessThanOrEqual(50);
  for (const button of await basic.locator(":scope > .dialog-footer button").all())
    await expect(button).toHaveCSS("height", "32px");
  await capture("03-basic-drawer-desktop");
  await basic.getByLabel("渠道名称", { exact: true }).fill("未保存的渠道名称");
  const before = (await read(request)).revision;
  await discardChannelChanges(page, basic);
  expect((await read(request)).revision).toBe(before);
  await page.setViewportSize({ width: 390, height: 844 });
  await capture("04-channels-mobile");
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await group
    .getByRole("button", { name: "渠道设置", exact: true })
    .click();
  await expect(keys.locator(".key-card")).toHaveCount(2);
  const mobileCard = keys.locator(".key-card").first();
  expect(await mobileCard.evaluate(e => e.scrollWidth <= e.clientWidth)).toBe(true);
  await expect(mobileCard.getByRole("button", { name: "编辑", exact: true })).toBeVisible();
  await expect(mobileCard.locator(".key-state-toggle")).toBeVisible();
  await capture("05-keys-mobile");
  expect(await keys.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(true);
  await keys.getByRole("button", { name: "基本配置", exact: true }).click();
  await expect(basic.getByLabel("Base URL", { exact: true })).toHaveValue(
    "https://newapi.example.test",
  );
  await capture("06-basic-mobile");
  expect(await basic.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(
    true,
  );
  await basic.getByRole("button", { name: "取消", exact: true }).click();
});

test("渠道统一抽屉：七页签、保留配置和Key筛选、导入后可保存及切换保护", async ({
  page,
  request,
}, info) => {
  let d = await read(request);
  const ids: string[] = [];
  for (const name of ["unified-tabs-A", "unified-tabs-B"]) {
    d = await write(request, "channels", {
      draft_revision: d.revision,
      name,
      adapter: "newapi",
      base_url: "https://unified.example.test",
      enabled: true,
      protocols: ["openai_chat"],
      timeouts: {},
      error_rules: [],
    });
    ids.push(d.config.channels.at(-1).id);
  }
  await page.goto("/admin/#channels");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByRole("button", { name: "新增渠道", exact: true }).click();
  const create = page.getByRole("dialog", {
    name: "新增下游渠道",
    exact: true,
  });
  await expect(
    create.getByRole("button", { name: "凭据与 Key 池", exact: true }),
  ).toBeEnabled();
  await create.getByRole("button", { name: "凭据与 Key 池", exact: true }).click();
  await expect(create.getByLabel("新渠道 Key（每行一个）", { exact: true })).toBeVisible();
  await create.getByRole("button", { name: "取消", exact: true }).click();
  await page.getByLabel("搜索渠道", { exact: true }).fill("unified-tabs-A");
  const group = page
    .locator(".channel-group")
    .filter({ hasText: "unified-tabs-A" });
  await expect(
    group.getByRole("button", { name: "渠道设置", exact: true }),
  ).toHaveCount(1);
  await expect(
    group.getByRole("button", { name: "配置", exact: true }),
  ).toHaveCount(0);
  await group
    .getByRole("button", { name: "渠道设置", exact: true })
    .click();
  const drawer = page.getByRole("dialog", {
    name: "渠道配置与凭据池",
    exact: true,
  });
  await drawer.evaluate((el) => {
    (window as any).__channelDrawer = el;
    (window as any).__channelDrawerClosed = 0;
    el.addEventListener("close", () => (window as any).__channelDrawerClosed++);
  });
  for (const tab of [
    "基本配置",
    "价格来源",
    "渠道质量",
    "调度策略",
    "请求头与 IP",
    "错误处理",
    "凭据与 Key 池",
  ]) {
    await drawer.getByRole("button", { name: tab, exact: true }).click();
    await expect(drawer.locator(":scope > .channel-tabs > button")).toHaveText([
      "凭据与 Key 池", "基本配置", "价格来源", "渠道质量", "调度策略", "请求头与 IP", "错误处理",
    ]);
    await expect(
      drawer.getByRole("button", { name: "凭据与 Key 池", exact: true }),
    ).toBeVisible();
    expect(
      await drawer.evaluate((el) => el === (window as any).__channelDrawer),
    ).toBe(true);
  }
  await drawer.getByRole("button", { name: "基本配置", exact: true }).click();
  await drawer
    .getByLabel("渠道名称", { exact: true })
    .fill("unified-tabs-A-saved");
  await drawer
    .getByRole("button", { name: "凭据与 Key 池", exact: true })
    .click();
  await drawer.getByLabel("搜索Key", { exact: true }).fill("sticky-filter");
  page.once("dialog", (dialog) => dialog.dismiss());
  await drawer.getByLabel("Key所属渠道", { exact: true }).selectOption(ids[1]);
  await expect(drawer.getByLabel("Key所属渠道", { exact: true })).toHaveValue(
    ids[0],
  );
  page.once("dialog", (dialog) => dialog.dismiss());
  await drawer
    .getByRole("button", { name: "返回渠道列表", exact: true })
    .click();
  await expect(drawer).toBeVisible();
  await drawer.getByRole("button", { name: "基本配置", exact: true }).click();
  await expect(drawer.getByLabel("渠道名称", { exact: true })).toHaveValue(
    "unified-tabs-A-saved",
  );
  await drawer
    .getByRole("button", { name: "凭据与 Key 池", exact: true })
    .click();
  await expect(drawer.getByLabel("搜索Key", { exact: true })).toHaveValue(
    "sticky-filter",
  );
  await drawer.getByLabel("搜索Key", { exact: true }).fill("");
  await drawer.getByRole("button", { name: "导入 Key", exact: true }).click();
  const importer = page.getByRole("dialog", { name: "导入 Key", exact: true });
  await expect(
    drawer.getByRole("button", { name: "基本配置", exact: true }),
  ).toBeDisabled();
  await importer
    .getByLabel("Key凭证内容", { exact: true })
    .fill("unified-tabs-test-key");
  await importer
    .getByRole("button", { name: "导入并生效", exact: true })
    .click();
  await expect(importer.getByRole("status")).toContainText("新增1");
  await importer.getByRole("button", { name: "关闭", exact: true }).click();
  await expect(drawer.locator(".key-card")).toHaveCount(1);
  await drawer.getByRole("button", { name: "基本配置", exact: true }).click();
  await expect(drawer.getByLabel("渠道名称", { exact: true })).toHaveValue(
    "unified-tabs-A-saved",
  );
  await page.screenshot({
    path: info.outputPath("unified-basic-desktop.png"),
    animations: "disabled",
  });
  await drawer
    .getByRole("button", { name: "保存并生效", exact: true })
    .click();
  await expect(drawer).not.toBeVisible();
  d = await read(request);
  expect(d.config.channels.find((c: any) => c.id === ids[0]).name).toBe(
    "unified-tabs-A-saved",
  );
  expect(
    d.config.keys.filter((k: any) => k.channel_id === ids[0]),
  ).toHaveLength(1);
  await group
    .getByRole("button", { name: "渠道设置", exact: true })
    .click();
  await drawer.evaluate((el) => {
    (window as any).__channelDrawer = el;
    (window as any).__channelDrawerClosed = 0;
    el.addEventListener("close", () => (window as any).__channelDrawerClosed++);
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await drawer.getByRole("button", { name: "错误处理", exact: true }).click();
  await drawer.getByRole("button", { name: "最终错误消息", exact: true }).click();
  await drawer
    .getByRole("button", { name: "凭据与 Key 池", exact: true })
    .click();
  expect(await drawer.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
    true,
  );
  await page.screenshot({
    path: info.outputPath("unified-keys-mobile.png"),
    animations: "disabled",
  });
  await drawer.getByLabel("Key所属渠道", { exact: true }).selectOption(ids[1]);
  await expect(drawer.locator(".dialog-heading")).toContainText(
    "unified-tabs-B",
  );
  await drawer.getByRole("button", { name: "基本配置", exact: true }).click();
  await expect(drawer.getByLabel("渠道名称", { exact: true })).toHaveValue(
    "unified-tabs-B",
  );
  const stable = async () => {
    expect(await drawer.evaluate(el => el === (window as any).__channelDrawer && (el as HTMLDialogElement).open)).toBe(true);
    expect(await page.evaluate(() => (window as any).__channelDrawerClosed)).toBe(0);
  };
  await stable();
  await drawer.getByLabel("渠道名称", { exact: true }).fill("B-unsaved-must-not-leak");
  await drawer.getByRole("button", { name: "凭据与 Key 池", exact: true }).click();
  page.once("dialog", dialog => dialog.accept());
  await drawer.getByLabel("Key所属渠道", { exact: true }).selectOption("");
  await expect(drawer.locator(".dialog-heading")).toContainText("全部渠道");
  await expect(drawer).not.toContainText("有未保存的渠道配置");
  await expect(drawer.getByRole("button", { name: "基本配置", exact: true })).toBeDisabled();
  await stable();
  await drawer.getByLabel("Key所属渠道", { exact: true }).selectOption(ids[0]);
  await stable();
  await drawer.getByRole("button", { name: "基本配置", exact: true }).click();
  await expect(drawer.getByLabel("渠道名称", { exact: true })).toHaveValue("unified-tabs-A-saved");
  await drawer.getByRole("button", { name: "凭据与 Key 池", exact: true }).click();
  await drawer.getByLabel("Key所属渠道", { exact: true }).selectOption(ids[1]);
  await stable();
  await drawer.getByRole("button", { name: "基本配置", exact: true }).click();
  await expect(drawer.getByLabel("渠道名称", { exact: true })).toHaveValue("unified-tabs-B");
  await drawer.getByLabel("渠道名称", { exact: true }).fill("unified-tabs-B-saved");
  await drawer.getByRole("button", { name: "保存并生效", exact: true }).click();
  await expect(drawer).not.toBeVisible();
  const latest = await read(request);
  expect(latest.config.channels.find((c: any) => c.id === ids[0]).name).toBe("unified-tabs-A-saved");
  expect(latest.config.channels.find((c: any) => c.id === ids[1]).name).toBe("unified-tabs-B-saved");
});

test("统一抽屉中的Key导入不得覆盖并发修改的渠道配置", async ({
  page,
  request,
}) => {
  let d = await read(request);
  d = await write(request, "channels", {
    draft_revision: d.revision,
    name: "unified-conflict",
    adapter: "newapi",
    base_url: "https://unified.example.test",
    enabled: true,
    protocols: ["openai_chat"],
    timeouts: {},
    error_rules: [],
  });
  const channel = d.config.channels.at(-1);
  await page.goto("/admin/#channels");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByLabel("搜索渠道", { exact: true }).fill("unified-conflict");
  await page
    .locator(".channel-group")
    .filter({ hasText: "unified-conflict" })
    .getByRole("button", { name: "渠道设置", exact: true })
    .click();
  const drawer = page.getByRole("dialog", {
    name: "渠道配置与凭据池",
    exact: true,
  });
  await drawer.getByRole("button", { name: "基本配置", exact: true }).click();
  await drawer
    .getByLabel("渠道名称", { exact: true })
    .fill("local-input-must-survive");
  await page.route("**/api/admin/live/keys/import", async (route) => {
    const response = await route.fetch();
    expect(response.status()).toBe(200);
    const latest = await read(request);
    const concurrent = await request.patch(
      `/api/admin/live/channels/${channel.id}`,
      {
        headers,
        data: {
          draft_revision: latest.revision,
          name: "external-change",
          adapter: channel.adapter,
          base_url: channel.base_url,
          enabled: channel.enabled,
          protocols: channel.protocols,
          timeouts: channel.timeouts,
          error_rules: channel.error_rules,
        },
      },
    );
    expect(concurrent.status()).toBe(200);
    await route.fulfill({ response });
  });
  await drawer
    .getByRole("button", { name: "凭据与 Key 池", exact: true })
    .click();
  await drawer.getByRole("button", { name: "导入 Key", exact: true }).click();
  const importer = page.getByRole("dialog", { name: "导入 Key", exact: true });
  await importer
    .getByLabel("Key凭证内容", { exact: true })
    .fill("unified-conflict-key");
  await importer
    .getByRole("button", { name: "导入并生效", exact: true })
    .click();
  await expect(importer.getByRole("status")).toContainText("新增1");
  await importer.getByRole("button", { name: "关闭", exact: true }).click();
  // Key import re-read the externally changed channel; its newer revision cannot overwrite it.
  await drawer.getByRole("button", { name: "基本配置", exact: true }).click();
  await drawer
    .getByRole("button", { name: "保存并生效", exact: true })
    .click();
  await expect(drawer.getByRole("alert")).toContainText("输入已保留");
  await expect(drawer.getByLabel("渠道名称", { exact: true })).toHaveValue(
    "local-input-must-survive",
  );
  expect(
    (await read(request)).config.channels.find((c: any) => c.id === channel.id)
      .name,
  ).toBe("external-change");
});
