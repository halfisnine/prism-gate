import { test, expect } from "./isolated-service";
const admin = "foundation-test-admin-" + "a".repeat(32),
  headers = { Authorization: `Bearer ${admin}` };

test("在线价格来源默认Cookie：空值省略、模式切换、保存保留和明确删除", async ({ page, request }, info) => {
  const { createServer } = await import("node:http");
  const receivedCookies: (string | undefined)[] = [];
  const provider = createServer((req, res) => {
    receivedCookies.push(req.headers.cookie);
    res.setHeader("Content-Type", "application/json");
    res.end(JSON.stringify({ success: true, group_ratio: { default: 1 }, data: [
      { model_name: "cookie-model", quota_type: 1, model_price: 0.1, enable_groups: ["default"] },
    ] }));
  });
  await new Promise<void>((resolve) => provider.listen(0, "127.0.0.1", resolve));
  const address = provider.address();
  if (!address || typeof address === "string") throw Error("listen");
  try {
    const draft = (await (await request.get("/api/admin/live/draft", { headers })).json()).data;
    const created = await request.post("/api/admin/live/channels", { headers, data: {
      draft_revision: draft.revision, name: "Cookie便捷来源", adapter: "newapi",
      base_url: `http://127.0.0.1:${address.port}`, enabled: true,
      protocols: ["openai_chat"], timeouts: {}, error_rules: [],
    } });
    expect(created.status()).toBe(200);
    await page.goto("/admin/#channels");
    await page.getByLabel("管理员 Key").fill(admin);
    await page.getByRole("button", { name: "登录", exact: true }).click();
    const open = async () => {
      await page.locator(".channel-group").filter({hasText: "Cookie便捷来源"}).getByRole("button", {name: "渠道设置", exact: true}).click();
      await page.getByRole("button", {name: "价格来源", exact: true}).click();
      await page.locator(".source-auth-settings > summary").click();
    };
    await open();
    const source = page.getByRole("region", { name: "渠道价格来源", exact: true });
    const mode = source.getByLabel("价格来源模式", { exact: true });
    const headerNames = source.locator('input[aria-label^="请求头名称"]');
    const value = source.getByLabel("请求头值1", { exact: true });
    const save = async (expected: Record<string, string | null>) => {
      const [response] = await Promise.all([
        page.waitForResponse((r) => r.url().endsWith("/pricing-source") && r.request().method() === "PUT"),
        source.getByRole("button", { name: "保存来源配置", exact: true }).click(),
      ]);
      expect(response.request().postDataJSON().headers).toEqual(expected);
      expect(response.status(), await response.text()).toBe(200);
      await expect(source.getByText("价格来源已保存；正式报价保持不变。", { exact: true })).toBeVisible();
    };
    const fetch = async () => {
      const [response] = await Promise.all([
        page.waitForResponse((r) => r.url().endsWith("/pricing-source/test")),
        source.getByRole("button", { name: "测试获取与解析", exact: true }).click(),
      ]);
      expect(response.status(), await response.text()).toBe(200);
      return receivedCookies.at(-1);
    };
    await expect(headerNames).toHaveCount(1);
    await expect(headerNames.first()).toHaveValue("Cookie");
    await expect(value).toHaveCount(0);
    await expect(source.getByRole("button", {name: "填写请求头值1", exact: true})).toBeVisible();
    // Editing the preset into a different header must retain normal validation.
    await headerNames.first().fill("Authorization");
    await source.getByRole("button", { name: "保存来源配置", exact: true }).click();
    await expect(source.getByRole("alert")).toContainText("新增请求头请填写值");
    await headerNames.first().fill("Cookie");
    await save({});
    expect(await fetch()).toBeUndefined();
    await page.screenshot({ path: info.outputPath("source-mode-online-cookie.png"), fullPage: true });
    await mode.selectOption("import");
    await expect(headerNames).toHaveCount(0);
    const textFits = await mode.evaluate((el) => {
      const style = getComputedStyle(el);
      const lineHeight = style.lineHeight === "normal" ? parseFloat(style.fontSize) * 1.2 : parseFloat(style.lineHeight);
      return el.clientHeight - parseFloat(style.paddingTop) - parseFloat(style.paddingBottom) >= lineHeight;
    });
    expect(textFits).toBe(true);
    await page.screenshot({ path: info.outputPath("source-mode-import.png"), fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(mode).toHaveValue("import");
    expect(await source.locator(".dialog-body").evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    await page.screenshot({ path: info.outputPath("source-mode-mobile.png"), fullPage: true });
    await page.setViewportSize({ width: 1440, height: 1000 });
    await mode.selectOption("remote");
    await expect(headerNames).toHaveCount(1);
    const fakeCookie = "preview-cookie=fake-value";
    await source.getByRole("button", {name: "填写请求头值1", exact: true}).click();
    await value.fill(fakeCookie);
    await save({ Cookie: fakeCookie });
    await expect(value).toHaveCount(0);
    expect(await fetch()).toBe(fakeCookie);
    await source.getByRole("button", { name: "关闭", exact: true }).click();
    await open();
    await expect(headerNames).toHaveCount(1);
    await expect(source.getByText("已配置，留空保留", {exact: true})).toBeVisible();
    await expect(value).toHaveCount(0);
    await mode.selectOption("import");
    await expect(headerNames).toHaveCount(1);
    await mode.selectOption("remote");
    await expect(headerNames).toHaveCount(1);
    await save({});
    expect(await fetch()).toBe(fakeCookie);
    await source.getByLabel("删除请求头1", { exact: true }).check();
    await save({ Cookie: null });
    await expect(headerNames).toHaveCount(1);
    await expect(source.getByRole("button", {name: "填写请求头值1", exact: true})).toBeVisible();
    await expect(value).toHaveCount(0);
    await expect(source.getByLabel("删除请求头1", { exact: true })).toHaveCount(0);
    expect(await fetch()).toBeUndefined();
    const dialogs: string[] = [];
    page.on("dialog", async (d) => { dialogs.push(d.message()); await d.accept(); });
    await source.getByRole("button", { name: "关闭", exact: true }).click();
    await expect(source).toHaveCount(0);
    expect(dialogs).toEqual([]);
  } finally {
    await new Promise<void>((resolve) => provider.close(() => resolve()));
  }
});

test("NewAPI来源自定义头、JSON快照、小数参考与独立正式价，桌面及手机", async ({
  page,
  request,
}, info) => {
  const live = async () =>
    (await (await request.get("/api/admin/live/draft", { headers })).json())
      .data;
  let d = await live();
  let res = await request.post("/api/admin/live/channels", {
    headers,
    data: {
      draft_revision: d.revision,
      name: "参考定价渠道",
      adapter: "newapi",
      base_url: "https://price.example.test",
      enabled: true,
      protocols: ["openai_chat"],
      timeouts: {},
      error_rules: [],
    },
  });
  expect(res.status()).toBe(200);
  d = (await res.json()).data;
  const ch = d.config.channels.at(-1).id;
  res = await request.post("/api/admin/live/models", {
    headers,
    data: {
      draft_revision: d.revision,
      public_name: "参考定价模型",
      channel_id: ch,
      protocols: ["openai_chat"],
      routing_strategy: "round_robin",
      routes: [
        {
          target_route_id: "",
          downstream_name: "native-one",
          enabled: true,
          weight: 1,
        },
        {
          target_route_id: "",
          downstream_name: "native-two",
          enabled: true,
          weight: 1,
        },
      ],
      pricing_enabled: false,
    },
  });
  expect(res.status()).toBe(200);
  await page.goto("/admin/#channels");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  const priceSourceButton = page.locator(".channel-group").filter({hasText: "参考定价渠道"}).getByRole("button", {name: "渠道设置", exact: true});
  await expect(priceSourceButton).toBeVisible();
  const channelCard = page.locator(".channel-group").filter({hasText: "参考定价渠道"});
  for (const width of [1663, 1440, 1280, 390]) {
    await page.setViewportSize({ width, height: 1000 });
    const cardBox = (await channelCard.boundingBox())!;
    for (const action of await channelCard.locator(".channel-group-head .row-actions > button").all()) {
      const box = (await action.boundingBox())!;
      expect(box.x).toBeGreaterThanOrEqual(cardBox.x);
      expect(box.x + box.width).toBeLessThanOrEqual(cardBox.x + cardBox.width);
      expect(box.y + box.height).toBeLessThanOrEqual(cardBox.y + cardBox.height);
    }
    if (width === 1663 || width === 390)
      await page.screenshot({ path: info.outputPath(`channel-price-entry-${width}.png`), fullPage: true });
  }
  await page.setViewportSize({ width: 1440, height: 1000 });
  await priceSourceButton.click();
  await page.getByRole("button", {name: "价格来源", exact: true}).click();
  const source = page.getByRole("region", {name: "渠道价格来源", exact: true});
  await source.locator(".source-auth-settings > summary").click();
  await source.getByLabel("价格来源模式").selectOption("import");
  await source.getByLabel("渠道金额换算").fill("200");
  await source.getByRole("button", { name: "添加请求头", exact: true }).click();
  await source.getByLabel("请求头名称1").fill("X-Test");
  await source.getByLabel("请求头值1").fill("fake-pricing-header");
  const payload = JSON.stringify({
    success: true,
    group_ratio: { default: 1 },
    data: [
      {
        model_name: "native-one",
        quota_type: 1,
        model_price: 2.04,
        enable_groups: ["default"],
      },
      {
        model_name: "native-two",
        billing_mode: "tiered_expr",
        billing_expr: 'tier("request", fixed(4.04))',
        enable_groups: ["default"],
      },
      {model_name:"native-added-later",quota_type:1,model_price:4.04,enable_groups:["default"]},
    ],
  });
  await source.getByLabel("NewAPI价格JSON", { exact: true }).fill(payload);
  await source
    .getByRole("button", { name: "测试获取与解析", exact: true })
    .click();
  await expect(
    source.getByText("获取与解析测试完成，尚未保存价格快照。", { exact: true }),
  ).toBeVisible();
  await source
    .getByRole("button", { name: "保存来源配置", exact: true })
    .click();
  await expect(
    source.getByText("价格来源已保存；正式报价保持不变。", { exact: true }),
  ).toBeVisible();
  await expect(source.getByLabel("请求头值1", {exact: true})).toHaveCount(0);
  await source
    .getByRole("button", { name: "导入价格快照", exact: true })
    .click();
  await expect(
    source.getByText("价格快照已保存，可用于参考计算；正式报价保持不变。", {
      exact: true,
    }),
  ).toBeVisible();
  await source.getByRole("button", { name: "关闭", exact: true }).click();
  await page.getByRole("link", { name: "模型与报价", exact: true }).click();
  await page
    .getByRole("button", { name: "参考定价 参考定价模型", exact: true })
    .click();
  let dialog = page.getByRole("dialog", {
    name: "编辑模型与报价",
    exact: true,
  });
  await dialog.getByRole("switch",{name:"配置定价",exact:true}).check();
  await dialog.getByLabel("用于计算报价 native-one", { exact: true }).check();
  await dialog.getByLabel("价格权重 native-one", { exact: true }).fill("0.25");
  await dialog
    .getByRole("button", { name: "使用已有快照重新计算", exact: true })
    .click();
  await expect(dialog.locator(".reference-summary").getByText("0.0102 元/次", { exact: true })).toHaveCount(
    2,
  );
  page.once("dialog",d=>d.accept());
  await dialog.getByRole("button", { name: "采用到正式报价", exact: true }).click();
  await expect(dialog.getByLabel("模型每次报价", { exact: true })).toHaveValue(
    "0.0102",
  );
  await dialog.getByLabel("模型每次报价", { exact: true }).fill("0.01");
  await dialog
    .getByRole("button", { name: "使用已有快照重新计算", exact: true })
    .click();
  await expect(dialog.getByLabel("模型每次报价", { exact: true })).toHaveValue(
    "0.01",
  );
  await dialog
    .getByRole("button", { name: "保存定价并生效", exact: true })
    .click();
  await expect(dialog.getByText("定价已保存并生效，基本信息与路由保持原配置。",{exact:true})).toBeVisible();
  await dialog.getByRole("button",{name:"关闭弹窗",exact:true}).click();
  d = await live();
  const model = d.config.models.find(
    (m: any) => m.public_name === "参考定价模型",
  );
  let price = d.config.prices.find((p: any) => p.model_id === model.id);
  expect(price.currency).toBe("CNY");
  expect(price.usd_per_request).toBe("0.01");
  await expect(page.getByRole("button", {name:"Silvermoon金额换算",exact:true})).toHaveCount(0);
  const quotes = (await (await request.get("/api/pricing")).json()).data;
  const synced = quotes.find((p: any) => p.model_name === "参考定价模型");
  expect(synced.billing_mode).toBe("tiered_expr");
  expect(synced.billing_expr).toBe('tier("request", fixed(0.01))');
  expect(synced.model_price).toBeUndefined();
  await page
    .getByRole("button", { name: "参考定价 参考定价模型", exact: true })
    .click();
  dialog = page.getByRole("dialog", {
    name: "编辑模型与报价",
    exact: true,
  });
  await expect(dialog.getByLabel("价格权重 native-one", { exact: true })).toHaveValue(
    "0.25",
  );
  await expect(dialog.getByLabel("模型每次报价", { exact: true })).toHaveValue(
    "0.01",
  );
  await dialog.getByRole("button",{name:"取消",exact:true}).click();
  const beforeAppend=await live();const original=beforeAppend.config.models.find((m:any)=>m.id===model.id);
  const appended=await request.patch(`/api/admin/live/models/${model.id}`,{headers,data:{draft_revision:beforeAppend.revision,public_name:original.public_name,channel_id:original.channel_id,protocols:original.protocols,routing_strategy:original.routing_strategy,routes:[...original.routes,{target_route_id:"",downstream_name:"native-added-later",enabled:true,weight:1}]}});expect(appended.status()).toBe(200);
  await page.reload();await page.getByRole("button",{name:"参考定价 参考定价模型",exact:true}).click();dialog=page.getByRole("dialog",{name:"编辑模型与报价",exact:true});
  await expect(dialog.getByLabel("用于计算报价 native-added-later",{exact:true})).not.toBeChecked();await expect(dialog.getByLabel("价格权重 native-added-later",{exact:true})).toHaveValue("1");await expect(dialog.getByLabel("价格权重 native-one",{exact:true})).toHaveValue("0.25");
  await dialog.getByLabel("用于计算报价 native-added-later",{exact:true}).check();await dialog.getByLabel("价格权重 native-added-later",{exact:true}).fill("0.75");await dialog.getByRole("button",{name:"使用已有快照重新计算",exact:true}).click();await expect(dialog.locator(".reference-summary").getByText("0.0177 元/次",{exact:true})).toHaveCount(2);await expect(dialog.getByLabel("模型每次报价",{exact:true})).toHaveValue("0.01");
  await page.screenshot({
    path: info.outputPath("reference-desktop.png"),
    fullPage: true,
  });
  page.once("dialog",d=>d.accept());await dialog.getByRole("button",{name:"采用到正式报价",exact:true}).click();
  await dialog.getByLabel("模型每次报价", { exact: true }).fill("0.02");
  const latest = await live();
  await request.patch("/api/admin/live/draft", {
    headers,
    data: {
      draft_revision: latest.revision,
      settings: {
        ...latest.config.settings,
        model_discovery_cache_minutes: 21,
      },
    },
  });
  await dialog
    .getByRole("button", { name: "保存定价并生效", exact: true })
    .click();
  await expect(dialog.getByRole("alert")).toContainText("输入已保留");
  await expect(dialog.getByLabel("模型每次报价", { exact: true })).toHaveValue(
    "0.02",
  );
  price = (await live()).config.prices.find(
    (p: any) => p.model_id === model.id,
  );
  expect(price.usd_per_request).toBe("0.01");
  await page.setViewportSize({ width: 390, height: 844 });
  await page.screenshot({
    path: info.outputPath("reference-mobile.png"),
    fullPage: true,
  });
  page.once("dialog", (d) => d.accept());
  await dialog.getByRole("button", { name: "取消", exact: true }).click();
});
