import { test, expect } from "@playwright/test";
const admin = "foundation-test-admin-" + "a".repeat(32),
  headers = { Authorization: `Bearer ${admin}` };
test("NewAPI来源自定义头、JSON快照、小数参考与独立正式价，桌面及手机", async ({
  page,
  request,
}, info) => {
  const live = async () =>
    (await (await request.get("/api/admin/live/draft", { headers })).json())
      .data;
  let d = await live();
  const resetExport=await request.put("/api/admin/live/pricing-export",{headers,data:{draft_revision:d.revision,export:null}});expect(resetExport.status()).toBe(200);d=(await resetExport.json()).data;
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
  await page
    .getByRole("button", { name: "价格来源 参考定价渠道", exact: true })
    .click();
  let source = page.getByRole("dialog", {
    name: "NewAPI价格来源",
    exact: true,
  });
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
        quota_type: 1,
        model_price: 4.04,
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
  await expect(source.getByLabel("请求头值1")).toHaveValue("");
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
    name: "参考定价与正式报价",
    exact: true,
  });
  await dialog.getByLabel("参与价格计算1", { exact: true }).check();
  await dialog.getByLabel("价格权重1", { exact: true }).fill("0.25");
  await dialog
    .getByRole("button", { name: "使用已有快照重新计算", exact: true })
    .click();
  await expect(dialog.getByText("0.0102 元/次", { exact: true })).toHaveCount(
    2,
  );
  await dialog.getByRole("button", { name: "采用建议价", exact: true }).click();
  await expect(dialog.getByLabel("按次正式报价", { exact: true })).toHaveValue(
    "0.0102",
  );
  await dialog.getByLabel("按次正式报价", { exact: true }).fill("0.01");
  await dialog
    .getByRole("button", { name: "使用已有快照重新计算", exact: true })
    .click();
  await expect(dialog.getByLabel("按次正式报价", { exact: true })).toHaveValue(
    "0.01",
  );
  await dialog
    .getByRole("button", { name: "保存正式报价", exact: true })
    .click();
  await expect(dialog).toHaveCount(0);
  d = await live();
  const model = d.config.models.find(
    (m: any) => m.public_name === "参考定价模型",
  );
  let price = d.config.prices.find((p: any) => p.model_id === model.id);
  expect(price.currency).toBe("CNY");
  expect(price.usd_per_request).toBe("0.01");
  expect(
    (await (await request.get("/api/pricing")).json()).data.some(
      (p: any) => p.model_name === "参考定价模型",
    ),
  ).toBe(false);
  await page
    .getByRole("button", { name: "Silvermoon金额换算", exact: true })
    .click();
  const exp = page.getByRole("dialog", {
    name: "Silvermoon金额换算",
    exact: true,
  });
  await exp.getByLabel("接口金额单位", { exact: true }).selectOption("legacy_usd");
  await exp.getByLabel("Silvermoon金额换算值",{exact:true}).fill("1");
  page.once("dialog", (d) => d.accept());
  await exp
    .getByRole("button", { name: "确认影响并保存", exact: true })
    .click();
  await expect(exp).toHaveCount(0);
  const quotes = (await (await request.get("/api/pricing")).json()).data;
  expect(
    quotes.find((p: any) => p.model_name === "参考定价模型").model_price,
  ).toBe(0.01);
  await page
    .getByRole("button", { name: "参考定价 参考定价模型", exact: true })
    .click();
  dialog = page.getByRole("dialog", {
    name: "参考定价与正式报价",
    exact: true,
  });
  await expect(dialog.getByLabel("价格权重1", { exact: true })).toHaveValue(
    "0.25",
  );
  await expect(dialog.getByLabel("按次正式报价", { exact: true })).toHaveValue(
    "0.01",
  );
  await dialog.getByRole("button",{name:"取消",exact:true}).click();
  const beforeAppend=await live();const original=beforeAppend.config.models.find((m:any)=>m.id===model.id);
  const appended=await request.patch(`/api/admin/live/models/${model.id}`,{headers,data:{draft_revision:beforeAppend.revision,public_name:original.public_name,channel_id:original.channel_id,protocols:original.protocols,routing_strategy:original.routing_strategy,routes:[...original.routes,{target_route_id:"",downstream_name:"native-added-later",enabled:true,weight:1}]}});expect(appended.status()).toBe(200);
  await page.reload();await page.getByRole("button",{name:"参考定价 参考定价模型",exact:true}).click();dialog=page.getByRole("dialog",{name:"参考定价与正式报价",exact:true});
  await expect(dialog.getByLabel("参与价格计算3",{exact:true})).not.toBeChecked();await expect(dialog.getByLabel("价格权重3",{exact:true})).toHaveValue("1");await expect(dialog.getByLabel("价格权重1",{exact:true})).toHaveValue("0.25");
  await dialog.getByLabel("参与价格计算3",{exact:true}).check();await dialog.getByLabel("价格权重3",{exact:true}).fill("0.75");await dialog.getByRole("button",{name:"使用已有快照重新计算",exact:true}).click();await expect(dialog.getByText("0.0177 元/次",{exact:true})).toHaveCount(2);await expect(dialog.getByLabel("按次正式报价",{exact:true})).toHaveValue("0.01");
  await page.screenshot({
    path: info.outputPath("reference-desktop.png"),
    fullPage: true,
  });
  await dialog.getByLabel("按次正式报价", { exact: true }).fill("0.02");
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
    .getByRole("button", { name: "保存正式报价", exact: true })
    .click();
  await expect(dialog.getByRole("alert")).toContainText("输入已保留");
  await expect(dialog.getByLabel("按次正式报价", { exact: true })).toHaveValue(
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
