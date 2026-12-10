import { test, expect } from "@playwright/test";
const admin = "foundation-test-admin-" + "a".repeat(32),
  headers = { Authorization: `Bearer ${admin}` };
test("批量文本替换、同名追加、人工正式价及已有模型批量报价", async ({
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
      name: "批量映射渠道",
      adapter: "newapi",
      base_url: "https://batch.example.test",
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
      public_name: "[测试]gemini-carbon-standard",
      channel_id: ch,
      protocols: ["openai_chat"],
      routing_strategy: "round_robin",
      routes: [
        {
          target_route_id: "",
          downstream_name: "prior-target",
          enabled: true,
          weight: 1,
        },
      ],
      price: {
        billing_type: "request",
        input_usd_per_million: null,
        output_usd_per_million: null,
        cache_read_usd_per_million: null,
        cache_write_usd_per_million: null,
        usd_per_request: "2",
        free_confirmed: false,
      },
    },
  });
  expect(res.status()).toBe(200);
  d = (await res.json()).data;
  const old = d.config.models.at(-1);
  const originalTarget = old.routes[0].target_route_id;
  res = await request.put(`/api/admin/live/channels/${ch}/pricing-source`, {
    headers,
    data: {
      draft_revision: d.revision,
      source: {
        mode: "import",
        url: "",
        group: "default",
        display_multiplier: "1",
        units_per_cny: "200",
      },
    },
  });
  expect(res.status()).toBe(200);
  d = (await res.json()).data;
  res = await request.post(`/api/admin/live/channels/${ch}/pricing-snapshots`, {
    headers,
    data: {
      draft_revision: d.revision,
      content: JSON.stringify({
        success: true,
        group_ratio: { default: 1 },
        data: [
          {
            model_name: "[测试]gemini-preview-preview",
            quota_type: 1,
            model_price: 2.04,
            enable_groups: ["default"],
          },
          {
            model_name: "[测试]gemini-carbon-preview",
            quota_type: 1,
            model_price: 4.04,
            enable_groups: ["default"],
          },
          {
            model_name: "untouched-v1",
            quota_type: 1,
            model_price: 8,
            enable_groups: ["default"],
          },
          ...Array.from({length:281},(_,i)=>({model_name:`other-model-${i}`,quota_type:1,model_price:1,enable_groups:["default"]})),
        ],
      }),
    },
  });
  expect(res.status()).toBe(200);
  await page.goto("/admin/#channels");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page
    .getByRole("button", { name: "批量映射 批量映射渠道", exact: true })
    .click();
  let modal = page.getByRole("dialog", {
    name: "批量文本替换映射与定价",
    exact: true,
  });
  await modal
    .getByRole("button", { name: "从价格快照添加候选", exact: true })
    .click();
  await expect(
    modal.getByLabel("批量对外名字1", { exact: true }),
  ).toBeVisible();
  await modal.getByLabel("批量查找文本", { exact: true }).fill("preview");
  await modal.getByLabel("批量替换文本", { exact: true }).fill("standard");
  await expect(modal.getByLabel("批量对外名字1", { exact: true })).toHaveValue(
    "[测试]gemini-standard-standard",
  );
  await expect(
    modal.getByLabel("选择批量模型3", { exact: true }),
  ).not.toBeChecked();
  await modal
    .getByLabel("批量对外名字1", { exact: true })
    .fill("our-model-standard");
  await modal.getByLabel("批量替换文本", { exact: true }).fill("public");
  await expect(modal.getByLabel("批量对外名字1", { exact: true })).toHaveValue(
    "our-model-standard",
  );
  await modal.getByLabel("批量替换文本", { exact: true }).fill("standard");
  await modal
    .getByLabel("批量同名处理2", { exact: true })
    .selectOption("append");
  await modal
    .getByText("将新增目标加入参考计算，权重1；已有目标参考设置保留", {
      exact: true,
    })
    .locator("input")
    .check();
  await modal
    .getByRole("button", { name: "使用已有快照预览", exact: true })
    .click();
  await expect(
    modal.getByText("预览完成。参考结果不会自动填入或覆盖正式报价。", {
      exact: true,
    }),
  ).toBeVisible();
  await modal
    .getByRole("button", { name: "将建议价填入选中行", exact: true })
    .click();
  await modal.getByLabel("批量写入正式价2", { exact: true }).uncheck();
  await modal.getByLabel("按次正式报价", { exact: true }).fill("0.01");
  const concurrent = await live();
  const outside = await request.patch("/api/admin/live/draft", {
    headers,
    data: {
      draft_revision: concurrent.revision,
      settings: {
        ...concurrent.config.settings,
        model_discovery_cache_minutes: 23,
      },
    },
  });
  expect(outside.status()).toBe(200);
  await modal
    .getByRole("button", { name: "保存选中映射与正式价", exact: true })
    .click();
  await expect(modal.getByRole("alert")).toContainText("输入已保留");
  await expect(modal.getByLabel("按次正式报价", { exact: true })).toHaveValue(
    "0.01",
  );
  expect(
    (await live()).config.models.some(
      (m: any) => m.public_name === "our-model-standard",
    ),
  ).toBe(false);
  await modal
    .getByRole("button", { name: "刷新配置并保留输入", exact: true })
    .click();
  await expect(modal.getByLabel("批量对外名字1", { exact: true })).toHaveValue(
    "our-model-standard",
  );
  await modal
    .getByRole("button", { name: "使用已有快照预览", exact: true })
    .click();
  await page.screenshot({
    path: info.outputPath("mapping-desktop.png"),
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.screenshot({
    path: info.outputPath("mapping-mobile.png"),
    fullPage: true,
  });
  await page.setViewportSize({ width: 1440, height: 1000 });
  await modal
    .getByRole("button", { name: "保存选中映射与正式价", exact: true })
    .click();
  await expect(modal).toHaveCount(0);
  d = await live();
  const added = d.config.models.find(
    (m: any) => m.public_name === "our-model-standard",
  );
  expect(added).toBeTruthy();
  expect(
    d.config.models.some((m: any) => m.public_name === "untouched-v1"),
  ).toBe(false);
  expect(
    d.config.prices.find((p: any) => p.model_id === added.id).usd_per_request,
  ).toBe("0.01");
  const existing = d.config.models.find((m: any) => m.id === old.id);
  expect(existing.channel_bindings[0].routes).toHaveLength(2);
  expect(existing.channel_bindings[0].routes[0].target_route_id).toBe(
    originalTarget,
  );
  expect(
    d.config.prices.find((p: any) => p.model_id === old.id).usd_per_request,
  ).toBe("2");
  await page.getByRole("link", { name: "模型与报价", exact: true }).click();
  await page
    .getByLabel("选择报价模型 our-model-standard", { exact: true })
    .check();
  await page.getByRole("button", { name: "批量参考定价", exact: true }).click();
  modal = page.getByRole("dialog", {
    name: "批量参考定价与正式报价",
    exact: true,
  });
  await modal
    .getByRole("button", { name: "使用已有快照预览", exact: true })
    .click();
  await modal
    .getByRole("button", { name: "将建议价填入选中行", exact: true })
    .click();
  await modal.getByLabel("按次正式报价", { exact: true }).fill("0.009");
  await modal
    .getByRole("button", { name: "保存选中映射与正式价", exact: true })
    .click();
  await expect(modal).toHaveCount(0);
  expect(
    (await live()).config.prices.find((p: any) => p.model_id === added.id)
      .usd_per_request,
  ).toBe("0.009");
});

test("批量拉价只读取刷新后的选中模型规则，已有模型改名需确认", async ({
  page,
  request,
}) => {
  const { createServer } = await import("node:http");
  let callsA = 0,
    callsB = 0, callsC=0;
  const provider = createServer((req, res) => {
    res.setHeader("Content-Type", "application/json");
    if (req.url === "/fail") {
      callsB++;
      res.writeHead(503);
      res.end("{}");
      return;
    }
    if(req.url==="/new")callsC++;else callsA++;
    res.end(
      JSON.stringify({
        success: true,
        group_ratio: { default: 1 },
        data: [
          {
            model_name: "native",
            quota_type: 1,
            model_price: 0.1,
            enable_groups: ["default"],
          },
        ],
      }),
    );
  });
  await new Promise<void>((r) => provider.listen(0, "127.0.0.1", r));
  const address = provider.address();
  if (!address || typeof address === "string") throw Error("listen");
  try {
    const live = async () =>
      (await (await request.get("/api/admin/live/draft", { headers })).json())
        .data;
    const write = async (path: string, data: any, method = "POST") => {
      const r = await request.fetch("/api/admin/live/" + path, {
        headers,
        method,
        data,
      });
      expect(r.status(), await r.text()).toBe(200);
      return (await r.json()).data;
    };
    const ids: string[] = [];
    let sourceB = "";
    for (const [i, name] of [
      "refresh-selected-A",
      "refresh-excluded-B",
    ].entries()) {
      let d = await live();
      d = await write("channels", {
        draft_revision: d.revision,
        name,
        adapter: "newapi",
        base_url: `http://127.0.0.1:${address.port}`,
        enabled: true,
        protocols: ["openai_chat"],
        timeouts: {},
        error_rules: [],
      });
      const ch = d.config.channels.at(-1).id;
      if (i === 1) sourceB = ch;
      d = await write(
        `channels/${ch}/pricing-source`,
        {
          draft_revision: d.revision,
          source: {
            mode: "remote",
            url: `http://127.0.0.1:${address.port}${i === 1 ? "/fail" : "/ok"}`,
            group: "default",
            display_multiplier: "1",
            units_per_cny: "1",
          },
        },
        "PUT",
      );
      d = await write("models", {
        draft_revision: d.revision,
        public_name: name,
        channel_id: "",
        routes: [],
        protocols: ["openai_chat"],
        channel_strategy: "round_robin",
        channel_bindings: [
          {
            association_id: "",
            channel_id: ch,
            enabled: true,
            weight: 1,
            routing_strategy: "round_robin",
            routes: [
              {
                target_route_id: "",
                downstream_name: "native",
                enabled: true,
                weight: 1,
              },
            ],
          },
        ],
        pricing_enabled: false,
      });
      const m = d.config.models.at(-1);
      ids.push(m.id);
      const b = m.channel_bindings[0];
      await write(
        `models/${m.id}/reference`,
        {
          draft_revision: d.revision,
          reference: {
            billing_type: "request",
            multiplier: "1",
            targets: [
              {
                association_id: b.association_id,
                target_id: b.routes[0].target_route_id,
                enabled: true,
                weight: "1",
              },
            ],
          },
        },
        "PUT",
      );
    }
    let setup=await live();setup=await write("channels",{draft_revision:setup.revision,name:"refresh-new-C",adapter:"newapi",base_url:`http://127.0.0.1:${address.port}`,enabled:true,protocols:["openai_chat"],timeouts:{},error_rules:[]});const channelC=setup.config.channels.at(-1).id;
    setup=await write(`channels/${channelC}/pricing-source`,{draft_revision:setup.revision,source:{mode:"remote",url:`http://127.0.0.1:${address.port}/new`,group:"default",display_multiplier:"1",units_per_cny:"1"}},"PUT");
    const initialA=setup.config.models.find((m:any)=>m.id===ids[0]);setup=await write(`models/${ids[0]}`,{draft_revision:setup.revision,public_name:initialA.public_name,channel_id:"",routes:[],protocols:initialA.protocols,channel_strategy:initialA.channel_strategy,channel_bindings:[...initialA.channel_bindings,{association_id:"",channel_id:channelC,enabled:true,weight:1,routing_strategy:"round_robin",routes:[{target_route_id:"",downstream_name:"native",enabled:true,weight:1}]}]},"PATCH");
    const newBinding=setup.config.models.find((m:any)=>m.id===ids[0]).channel_bindings.at(-1);
    await page.goto("/admin/#models");
    await page.getByLabel("管理员 Key").fill(admin);
    await page.getByRole("button", { name: "登录", exact: true }).click();
    for (const name of ["refresh-selected-A", "refresh-excluded-B"])
      await page.getByLabel(`选择报价模型 ${name}`, { exact: true }).check();
    await page
      .getByRole("button", { name: "批量参考定价", exact: true })
      .click();
    let modal = page.getByRole("dialog", {
      name: "批量参考定价与正式报价",
      exact: true,
    });
    await modal.getByLabel("选择批量模型2", { exact: true }).uncheck();
    // Change A's actual source association after opening; refresh must use current config, not initial props.
    let d = await live();
    const a = d.config.models.find((m: any) => m.id === ids[0]),
      ref = a.reference_pricing;
    d = await write(
      `models/${a.id}/reference`,
      { draft_revision: d.revision, reference: { ...ref, multiplier: "2",targets:[{association_id:newBinding.association_id,target_id:newBinding.routes[0].target_route_id,enabled:true,weight:"1"}] } },
      "PUT",
    );
    await modal
      .getByRole("button", { name: "刷新配置并保留输入", exact: true })
      .click();
    await modal
      .getByRole("button", { name: "拉取最新价格并预览", exact: true })
      .click();
    await expect(
      modal.getByText("预览完成。参考结果不会自动填入或覆盖正式报价。", {
        exact: true,
      }),
    ).toBeVisible();
    expect(callsA).toBe(0);
    expect(callsB).toBe(0);
    expect(callsC).toBe(1);
    await expect(modal.getByText("建议：0.2 元/次", { exact: true })).toBeVisible();
    page.once("dialog", (d) => d.accept());
    await modal.getByRole("button", { name: "取消", exact: true }).click();
    await page
      .locator(".pricing-workbench-table tbody tr")
      .filter({ hasText: "refresh-selected-A" })
      .getByRole("button", { name: "编辑", exact: true })
      .click();
    const editor = page.getByRole("dialog", {
      name: "编辑模型与报价",
      exact: true,
    });
    await editor
      .getByLabel("对外模型名称", { exact: true })
      .fill("renamed-selected-A");
    await expect(editor.getByText(/旧名不会自动保留为别名/)).toBeVisible();
    const before = await live();
    page.once("dialog", (d) => d.dismiss());
    await editor
      .getByRole("button", { name: "保存并生效", exact: true })
      .click();
    expect((await live()).revision).toBe(before.revision);
    await expect(
      editor.getByLabel("对外模型名称", { exact: true }),
    ).toHaveValue("renamed-selected-A");
    page.once("dialog", (d) => d.accept());
    await editor
      .getByRole("button", { name: "保存并生效", exact: true })
      .click();
    await expect(editor).toHaveCount(0);
    const after = await live();
    const renamed = after.config.models.find((m: any) => m.id === ids[0]);
    expect(renamed.public_name).toBe("renamed-selected-A");
    expect(renamed.channel_bindings).toEqual(
      before.config.models.find((m: any) => m.id === ids[0]).channel_bindings,
    );
    expect(renamed.reference_pricing).toEqual(
      before.config.models.find((m: any) => m.id === ids[0]).reference_pricing,
    );
  } finally {
    await new Promise<void>((r) => provider.close(() => r()));
  }
});
