import {saveMapping} from "./pricing-source-helpers";
import {applyCandidateNameRule} from "./pricing-source-helpers";
import {addFromPriceCatalog} from "./pricing-source-helpers";
import {quoteSources} from './pricing-source-helpers';
import { test, expect } from "./isolated-service";
const admin = "foundation-test-admin-" + "a".repeat(32),
  headers = { Authorization: `Bearer ${admin}` };

test("批量协议菜单与已选行展示，筛选及重新选择保留正式金额", async ({ page, request }, info) => {
  const before = (await (await request.get("/api/admin/live/draft", { headers })).json()).data;
  const response = await request.post("/api/admin/live/channels", {
    headers,
    data: {
      draft_revision: before.revision,
      name: "批量展示验收渠道",
      adapter: "newapi",
      base_url: "https://layout.example.test",
      enabled: true,
      protocols: ["openai_chat", "openai_responses", "anthropic_messages", "gemini"],
      timeouts: {}, error_rules: [],
    },
  });
  expect(response.status()).toBe(200);
  await page.goto("/admin/#channels");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByRole("button", { name: "批量映射 批量展示验收渠道", exact: true }).click();
  const modal = page.getByRole("dialog", { name: "批量映射定价", exact: true });

  if(await modal.locator(".batch-rename-tools").count()) await modal.locator(".batch-rename-tools > summary").click();
  const template = modal.locator(".batch-protocol-template");
  const trigger = template.getByRole("button", { name: "上游支持协议（可多选）", exact: true });
  await expect(trigger.locator(".model-protocol-chip")).toHaveCount(2);
  await expect(trigger.locator(".model-protocol-count")).toHaveText("+2");
  const triggerBox = (await trigger.boundingBox())!;
  expect(triggerBox.height).toBe(34);
  expect(triggerBox.width).toBeLessThanOrEqual(360);
  const fieldRows = modal.locator(".batch-inline-fields > label");
  for (const field of await fieldRows.all()) {
    const labelBox = (await field.boundingBox())!;
    const controlBox = (await field.locator("input, select").boundingBox())!;
    expect(labelBox.height).toBe(controlBox.height);
    const gap = await field.evaluate((el) => {
      const text = Array.from(el.childNodes).find((n) => n.nodeType === Node.TEXT_NODE && n.textContent?.trim())!;
      const content = text.textContent!;
      const start = content.indexOf(content.trim());
      const range = document.createRange();
      range.setStart(text, start);
      range.setEnd(text, start + content.trim().length);
      return el.querySelector("input, select")!.getBoundingClientRect().left - range.getBoundingClientRect().right;
    });
    expect(gap).toBeGreaterThanOrEqual(6);
    expect(gap).toBeLessThanOrEqual(12);
  }
  const filter = modal.locator(".batch-filter-toolbar");
  const filterInputBox = (await filter.getByRole("textbox").boundingBox())!;
  for (const button of await filter.getByRole("button").all()) {
    expect(Math.abs((await button.boundingBox())!.y - filterInputBox.y)).toBeLessThanOrEqual(2);
  }
  expect((await template.boundingBox())!.height).toBeLessThanOrEqual(56);
  const findBox = (await modal.getByLabel("批量查找文本", { exact: true }).boundingBox())!;
  const replacementBox = (await modal.getByLabel("批量替换文本", { exact: true }).boundingBox())!;
  const reapply = modal.getByRole("button", { name: "应用文本替换", exact: true });
  expect(Math.abs(replacementBox.y - findBox.y)).toBeLessThanOrEqual(2);
  const reapplyBox = (await reapply.boundingBox())!;
  const renameFields=modal.locator('.name-transform-controls > label');
  const labelBoxes=await renameFields.evaluateAll(es=>es.map(e=>{const r=e.getBoundingClientRect();return {left:r.left,right:r.right};}));
  for(let i=1;i<labelBoxes.length;i++)expect(labelBoxes[i].left-labelBoxes[i-1].right).toBeLessThanOrEqual(12);
  expect(reapplyBox.x-labelBoxes.at(-1)!.right).toBeLessThanOrEqual(12);
  expect(Math.abs(reapplyBox.y + reapplyBox.height / 2 - findBox.y - findBox.height / 2)).toBeLessThanOrEqual(2);
  await expect(modal.getByText("替换为空即删除", { exact: true })).toHaveCount(0);
  await expect(modal.getByText("规则说明", { exact: true })).toHaveCount(0);
  const billingBox = (await modal.getByLabel("批量参考计费类型", { exact: true }).boundingBox())!;
  const multiplierBox = (await modal.getByLabel("批量倍率", { exact: true }).boundingBox())!;
  expect(Math.abs(billingBox.y + billingBox.height / 2 - triggerBox.y - triggerBox.height / 2)).toBeLessThanOrEqual(2);
  expect(Math.abs(multiplierBox.y + multiplierBox.height / 2 - triggerBox.y - triggerBox.height / 2)).toBeLessThanOrEqual(2);
  await expect(filter.getByLabel("统一设置已选目标参与参考（权重1）", {exact:true})).toHaveCount(0);
  await trigger.click();
  const options = template.getByRole("group", { name: "上游支持协议（可多选）", exact: true });
  await expect(options.getByRole("checkbox")).toHaveCount(4);
  expect(await options.locator("label").first().evaluate((el) => getComputedStyle(el).flexDirection)).toBe("row");
  await options.getByRole("checkbox", { name: "Gemini", exact: true }).uncheck();
  await expect(trigger.locator(".model-protocol-count")).toHaveText("+1");
  await options.getByRole("checkbox", { name: "Gemini", exact: true }).check();
  await options.getByRole("checkbox").first().press("Escape");
  await expect(options).toHaveCount(0);
  await expect(trigger).toBeFocused();
  await expect(modal).toBeVisible();
  await modal.getByLabel("批量查找文本", { exact: true }).fill("preview");
  await modal.getByLabel("批量替换文本", { exact: true }).fill("public");
  await modal.getByText("手工输入目标模型（尚未验证调用权限）", { exact: true }).click();
  await modal.getByLabel("批量目标模型", { exact: true }).fill("long-target-preview-" + "version-".repeat(8) + "\nsecond-preview\nother-v1");
  await modal.getByRole("button", { name: "添加手工目标", exact: true }).click();await applyCandidateNameRule(modal);
  await modal.getByText("手工输入目标模型（尚未验证调用权限）", { exact: true }).click();
  await expect(modal.getByRole("columnheader")).toHaveText([
    "选择 / 目标原名", "对外模型名称", "处理方式", "上游支持协议", "报价来源",
    "目标来源价", "当前正式价", "定价参数", "本次报价", "状态", "操作",
  ]);
  const firstRow = modal.locator(".batch-row").first();
  await expect(firstRow.locator('.batch-quote-source-cell')).toHaveText('自动使用该目标');
  // A short source value must not inherit blank space from a forced table width.
  expect((await firstRow.locator(".batch-source-price").boundingBox())!.width).toBeLessThan(150);
  expect((await firstRow.locator(".batch-write-price-cell").boundingBox())!.width).toBeLessThan(400);
  await expect(firstRow.locator(":scope > td")).toHaveCount(11);
  const rowProtocol = firstRow.locator(".batch-protocol-cell");
  const rowTrigger = rowProtocol.getByRole("button", { name: "上游支持协议（可多选）", exact: true });
  const rowHeight = (await firstRow.boundingBox())!.height;
  await rowTrigger.click();
  await expect.poll(async () => (await firstRow.boundingBox())!.height).toBe(rowHeight);
  const rowOptions = rowProtocol.getByRole("group");
  await expect(rowOptions.getByRole("checkbox")).toHaveCount(4);
  await rowOptions.getByRole("checkbox", { name: "Gemini", exact: true }).uncheck();
  await expect(rowTrigger.locator(".model-protocol-count")).toHaveText("+1");
  await expect(trigger.locator(".model-protocol-count")).toHaveText("+2");
  await rowOptions.getByRole("checkbox", { name: "Gemini", exact: true }).check();
  await rowOptions.getByRole("checkbox").first().press("Escape");
  await expect(firstRow.getByLabel("目标参与参考1", {exact:true})).toHaveCount(0);
  await firstRow.getByLabel("批量同名处理1", { exact: true }).selectOption("skip");
  await expect(rowTrigger).toBeDisabled();
  await firstRow.getByLabel("批量同名处理1", { exact: true }).selectOption("create");
  const namePreview = modal.getByRole("status", { name: "名称替换预览", exact: true });
  const firstName = "long-target-preview-" + "version-".repeat(8);
  // Rules only change names on Apply; the new preview shows the next operation.
  await modal.getByLabel("批量对外名字1",{exact:true}).fill("handmade-public-name");
  await modal.getByLabel("批量替换文本",{exact:true}).fill("public");
  await reapply.click();await expect(modal.getByLabel("批量对外名字1",{exact:true})).toHaveValue("handmade-public-name");
  await modal.getByLabel("批量对外名字1",{exact:true}).fill(firstName.replaceAll("preview","public"));
  await modal.getByLabel("选择批量模型3",{exact:true}).uncheck();
  await modal.locator(".dialog-body").evaluate((el) => { el.scrollTop = 0; });
  await page.screenshot({ path: info.outputPath("inline-controls-desktop.png"), fullPage: true });
  const summary = modal.locator(".batch-selection-bar");
  await expect(summary).toContainText("候选 3 · 已选 2 · 本批操作 2 / 200 · 待保存报价 0");
  await expect(modal.locator(".batch-row.is-selected")).toHaveCount(2);
  expect((await modal.locator(".batch-table-scroll").boundingBox())!.height).toBeGreaterThan(120);
  await modal.getByLabel("仅看已选", { exact: true }).check();
  await expect(modal.locator(".batch-row")).toHaveCount(2);
  await expect(modal.getByText("明确写入", {exact:true})).toHaveCount(0);
  await expect(modal.locator(".batch-price-row")).toHaveCount(0);
  const editor = modal.getByRole("region", { name: `正式报价：${firstName.replaceAll("preview", "public")}`, exact: true });
  await firstRow.getByLabel("正式计费方式", { exact: true }).selectOption("token");
  await editor.getByLabel("输入正式报价", { exact: true }).fill("0.123456789");
  await editor.getByLabel("输出正式报价", { exact: true }).fill("0.5");
  await expect(summary).toContainText("待保存报价 1");
  const cells = editor.locator("input[inputmode=decimal]");
  const inputBox = (await cells.nth(0).boundingBox())!;
  const outputBox = (await cells.nth(1).boundingBox())!;
  expect(inputBox.y).toBe(outputBox.y);
  expect(inputBox.width).toBeGreaterThanOrEqual(72);
  expect(inputBox.width).toBeLessThanOrEqual(88);
  await editor.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("selected-layout-desktop.png"), fullPage: true });
  // This click removes the checkbox itself from the selected-only view.
  await modal.getByLabel("选择批量模型1", { exact: true }).click();
  await expect(editor).toHaveCount(0);
  await expect(summary).toContainText("已选 1 · 本批操作 1 / 200 · 待保存报价 0");
  await modal.getByLabel("仅看已选", { exact: true }).uncheck();
  await modal.getByLabel("选择批量模型1", { exact: true }).check();
  await expect(editor.getByLabel("输入正式报价", { exact: true })).toHaveValue("0.123456789");
  // Filtering must keep the original row index and must not mutate selection or input.
  await modal.getByLabel("筛选批量模型", { exact: true }).fill("second");
  await expect(modal.locator(".batch-row")).toHaveCount(1);
  await expect(modal.getByLabel("选择批量模型2", { exact: true })).toBeChecked();
  await expect(summary).toContainText("已选 2 · 本批操作 2 / 200 · 待保存报价 1");
  await modal.getByLabel("筛选批量模型", { exact: true }).fill("no-such-model");
  await expect(modal.getByText("没有符合当前筛选的模型；可清空搜索或关闭“仅看已选”。", { exact: true })).toBeVisible();
  await modal.getByLabel("筛选批量模型", { exact: true }).fill("");

  await modal.getByRole("button", {name:"按来源生成报价",exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();
  await expect(modal.locator(".batch-operation-feedback")).toContainText("已生成0个模型组报价");
  await expect(editor.getByLabel("输入正式报价", { exact: true })).toHaveValue("0.123456789");
  await page.setViewportSize({ width: 390, height: 844 });
  await editor.scrollIntoViewIfNeeded();
  const mobileBox = (await editor.boundingBox())!;
  expect(mobileBox.width).toBeGreaterThan(500); // Single-line price controls use horizontal scrolling on mobile.
  for (const td of await firstRow.locator(":scope > td").all()) {
    expect(await td.evaluate(el => getComputedStyle(el).whiteSpace)).toBe("nowrap");
  }
  const amountYs = await cells.evaluateAll(es => es.map(el => el.getBoundingClientRect().y));
  expect(new Set(amountYs).size).toBe(1);
  expect((await firstRow.boundingBox())!.height).toBeLessThanOrEqual(54);
  const mobileInputBox = (await cells.nth(0).boundingBox())!;
  const mobileOutputBox = (await cells.nth(1).boundingBox())!;
  expect(mobileInputBox.y).toBe(mobileOutputBox.y);
  expect(mobileInputBox.width).toBeGreaterThanOrEqual(72);
  expect(mobileInputBox.width).toBeLessThanOrEqual(88);
  await page.screenshot({ path: info.outputPath("selected-layout-mobile.png"), fullPage: true });
  await trigger.scrollIntoViewIfNeeded();
  await trigger.click();
  await expect(options.getByRole("checkbox")).toHaveCount(4);
  const menuBox = (await options.boundingBox())!;
  expect(menuBox.x).toBeGreaterThanOrEqual(0);
  expect(menuBox.x + menuBox.width).toBeLessThanOrEqual(390);
  await page.screenshot({ path: info.outputPath("protocol-menu-mobile.png"), fullPage: true });
  const after = (await (await request.get("/api/admin/live/draft", { headers })).json()).data;
  expect(after.revision).toBe(before.revision + 1); // Only test channel setup wrote config.
});

test("批量文本替换、同名追加、人工正式价及已有模型批量报价", async ({
  page,
  request,
}, info) => {
  test.setTimeout(60_000); // Covers mapping, mixed actions, failures and source conflicts.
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
    name: "批量映射定价",
    exact: true,
  });

  if(await modal.locator(".batch-rename-tools").count()) await modal.locator(".batch-rename-tools > summary").click();
  await modal.getByRole('button',{name:'从价格目录添加',exact:true}).click();
  const catalog=page.getByRole('dialog',{name:'价格目录模型选择',exact:true});
  await catalog.getByLabel('搜索下游模型',{exact:true}).fill('gemini');
  await catalog.getByRole('button',{name:'全选',exact:true}).click();
  await catalog.getByLabel('搜索下游模型',{exact:true}).fill('untouched');
  await catalog.getByRole('button',{name:'全选',exact:true}).click();
  await catalog.getByRole('button',{name:'将所选加入批量列表',exact:true}).click();
  await expect(
    modal.getByLabel("批量对外名字1", { exact: true }),
  ).toBeVisible();
  await modal.getByLabel("批量查找文本", { exact: true }).fill("preview");
  await modal.getByLabel("批量替换文本", { exact: true }).fill("standard");await applyCandidateNameRule(modal);await modal.getByLabel("选择批量模型3",{exact:true}).uncheck();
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
  // A selected new row and a selected skipped conflict can adopt directly,
  // including after selection/action changes have invalidated the preview.
  const adopt = modal.getByRole("button", {name:"按来源生成报价",exact:true});
  const firstPrice = modal.locator(".batch-row").first().getByLabel("按次正式报价", {exact:true});
  const skippedPrice = modal.locator(".batch-row").nth(1).getByLabel("按次正式报价", {exact:true});
  await expect(modal.getByLabel("批量同名处理2", {exact:true})).toHaveValue("append");
  await modal.getByLabel("批量同名处理2", {exact:true}).selectOption("skip");
  await expect(modal.getByLabel("批量同名处理2", {exact:true})).toHaveValue("skip");
  await expect(modal.getByLabel("批量同名处理2", {exact:true}).locator("option:checked")).toHaveText("跳过");
  await expect(modal.getByLabel("批量同名处理2", {exact:true})).toHaveAttribute("title", /不提交本行目标与参考改动/);
  await expect(adopt).toBeEnabled();
  await adopt.click();await expect(adopt).toBeEnabled();
  await expect(firstPrice).toHaveValue("0.0102");
  await expect(skippedPrice).toHaveValue("");
  await expect(skippedPrice).toBeDisabled();
  await expect(modal.getByRole("status").filter({hasText:"已生成1个模型组报价"})).toBeVisible();
  await firstPrice.fill("0.01");
  await modal.getByLabel("批量同名处理1", {exact:true}).selectOption("skip");
  await expect(adopt).toBeDisabled();
  await modal.getByLabel("批量同名处理1", {exact:true}).selectOption("create");
  // A failed automatic calculation must preserve edits, never use stale advice.
  await page.route("**/api/admin/live/models/batch-mapping/preview", route=>route.fulfill({status:503,contentType:"application/json",body:JSON.stringify({error:{code:"unavailable",message:"测试计算失败"}})}), {times:1});
  await adopt.click();await expect(adopt).toBeEnabled();
  await expect(modal.getByRole("alert")).toContainText("测试计算失败");
  await expect(firstPrice).toHaveValue("0.01");
  // Cancelling overwrite after automatic recalculation preserves local prices.
  page.once("dialog", d=>d.dismiss());
  await adopt.click();await expect(adopt).toBeEnabled();
  await expect(firstPrice).toHaveValue("0.01");
  await modal.getByLabel("选择批量模型1", {exact:true}).uncheck();
  await expect(adopt).toBeDisabled();
  await modal.getByLabel("选择批量模型1", {exact:true}).check();
  page.once("dialog", d=>d.accept());
  await adopt.click();await expect(adopt).toBeEnabled();
  await expect(firstPrice).toHaveValue("0.0102");
  await modal.locator(".batch-row").first().getByRole("button", {name:"清空报价",exact:true}).click();
  await expect(firstPrice).toHaveValue("");
  expect((await live()).revision).toBe(d.revision);
  await modal
    .getByLabel("批量同名处理2", { exact: true })
    .selectOption("append");
  const quoteGroup=await quoteSources(modal,"[测试]gemini-carbon-standard");
  await quoteGroup.getByRole("checkbox").last().check();

  await modal
    .getByRole("button", { name: "按来源生成报价", exact: true })
    .click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();
  await modal.locator(".batch-row").nth(1).getByRole("button", {name:"恢复原价",exact:true}).click();
  await modal.locator(".batch-row").first().getByLabel("按次正式报价", { exact: true }).fill("0.01");
  // Recalculation must preserve hand edits, and adopting again must confirm overwrite.


  await expect(modal.locator(".batch-row").first().getByLabel("按次正式报价", {exact:true})).toHaveValue("0.01");
  page.once("dialog", d=>d.dismiss());
  await modal.getByRole("button", {name:"按来源生成报价",exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();
  await expect(modal.locator(".batch-row").first().getByLabel("按次正式报价", {exact:true})).toHaveValue("0.01");
  page.once("dialog", d=>d.accept());
  await modal.getByRole("button", {name:"按来源生成报价",exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();
  await expect(modal.locator(".batch-row").first().getByLabel("按次正式报价", {exact:true})).toHaveValue("0.0102");
  await modal.locator(".batch-row").nth(1).getByRole("button", {name:"恢复原价",exact:true}).click();
  await modal.locator(".batch-row").first().getByLabel("按次正式报价", {exact:true}).fill("0.01");
  // Invalidating the visible preview must not discard an adopted price's basis.
  await modal.getByLabel("批量同名处理2", {exact:true}).selectOption("skip");
  await modal.getByLabel("选择批量模型1", {exact:true}).uncheck();

  await expect(modal.getByRole("button", {name:"按来源生成报价",exact:true})).toBeDisabled();
  await modal.getByLabel("选择批量模型1", {exact:true}).check();
  await modal.getByLabel("批量同名处理2", {exact:true}).selectOption("append");
  const sourceBefore = await live();
  const replaced = await request.post(`/api/admin/live/channels/${ch}/pricing-snapshots`, {headers, data:{draft_revision:sourceBefore.revision,content:JSON.stringify({success:true,group_ratio:{default:1},data:[{model_name:"[测试]gemini-preview-preview",quota_type:1,model_price:10,enable_groups:["default"]}]})}});
  expect(replaced.status()).toBe(200);
  // Cancelling adoption after an automatic calculation cannot acknowledge a
  // changed source for the previously adopted/edited local price.
  page.once("dialog", d=>d.dismiss());
  await adopt.click();await expect(adopt).toBeEnabled();
  await expect(firstPrice).toHaveValue("0.01");
  await saveMapping(modal);
  await expect(modal.getByRole("alert")).toContainText("快照已变化");
  expect((await live()).revision).toBe(sourceBefore.revision);
  await saveMapping(modal);
  await expect(modal.getByRole("alert")).toContainText("价格依据已变化");
  await modal.getByRole("button", {name:"刷新配置并保留输入",exact:true}).click();
  await expect(modal.getByRole("button", {name:"刷新配置并保留输入",exact:true})).toBeEnabled();
  await modal.locator(".batch-row").first().getByRole("button",{name:"清空报价",exact:true}).click();
  await firstPrice.fill("0.01");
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
  await saveMapping(modal);
  await expect(modal.getByRole("alert")).toContainText("输入已保留");
  await expect(modal.locator(".batch-row").first().getByLabel("按次正式报价", { exact: true })).toHaveValue(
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
  await saveMapping(modal);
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
    name: "批量定价",
    exact: true,
  });

  await expect(modal.getByRole("columnheader")).toHaveCount(9);

  await modal
    .getByRole("button", { name: "按来源生成报价", exact: true })
    .click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();
  await modal.getByLabel("按次正式报价", { exact: true }).fill("0.009");
  await saveMapping(modal);
  await expect(modal).toHaveCount(0);
  expect(
    (await live()).config.prices.find((p: any) => p.model_id === added.id)
      .usd_per_request,
  ).toBe("0.009");
});

test("来源刷新覆盖选中模型全部目标并排除未选模型，已有模型改名需确认", async ({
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
      name: "批量定价",
      exact: true,
    });

  if(await modal.locator(".batch-rename-tools").count()) await modal.locator(".batch-rename-tools > summary").click();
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
      .getByRole("button", { name: "刷新渠道价格", exact: true }).click();
    await expect(modal.getByRole("status").filter({hasText:"来源价格已刷新"})).toBeVisible();


    expect(callsA).toBe(1);
    expect(callsB).toBe(0);
    expect(callsC).toBe(1);
    const refreshedSources=await quoteSources(modal,a.public_name);
    await expect(refreshedSources.getByLabel(`模型倍率 ${a.public_name}`,{exact:true})).toHaveValue("2");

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
    await saveMapping(editor);
    expect((await live()).revision).toBe(before.revision);
    await expect(
      editor.getByLabel("对外模型名称", { exact: true }),
    ).toHaveValue("renamed-selected-A");
    page.once("dialog", (d) => d.accept());
    await saveMapping(editor);
    await expect(editor.getByRole("button",{name:"前往定价",exact:true})).toBeVisible();
    await editor.getByRole("button",{name:"关闭弹窗",exact:true}).click();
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

test("行内直接保存：无来源、筛选中的批量设置、免费及缓存校验和未定价", async ({page, request}, info) => {
  const live = async () => (await (await request.get('/api/admin/live/draft',{headers})).json()).data;
  let d = await live();
  const created = await request.post('/api/admin/live/channels',{headers,data:{draft_revision:d.revision,name:'行内直接保存渠道',adapter:'newapi',base_url:'https://inline.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]}});
  expect(created.status()).toBe(200);
  d = (await created.json()).data;
  await page.goto('/admin/#channels');
  await page.getByLabel('管理员 Key').fill(admin);
  await page.getByRole('button',{name:'登录',exact:true}).click();
  await page.getByRole('button',{name:'批量映射 行内直接保存渠道',exact:true}).click();
  const modal = page.getByRole('dialog',{name:'批量映射定价',exact:true});

  if(await modal.locator(".batch-rename-tools").count()) await modal.locator(".batch-rename-tools > summary").click();
  await modal.getByText('手工输入目标模型（尚未验证调用权限）',{exact:true}).click();
  await modal.getByLabel('批量目标模型',{exact:true}).fill('native-a\nnative-b\nother-c');
  await modal.getByRole('button',{name:'添加手工目标',exact:true}).click();await applyCandidateNameRule(modal);
  await modal.getByLabel('批量查找文本',{exact:true}).fill('native');
  await modal.getByLabel('批量替换文本',{exact:true}).fill('inline');await applyCandidateNameRule(modal);await modal.getByLabel('选择批量模型3',{exact:true}).uncheck();
  await modal.getByText('手工输入目标模型（尚未验证调用权限）',{exact:true}).click();
  const first = modal.locator('.batch-row').nth(0), second = modal.locator('.batch-row').nth(1);
  await modal.getByLabel('筛选批量模型',{exact:true}).fill('inline-a');
  await modal.getByRole('button',{name:'批量手动填价',exact:true}).click();
  const batch = modal.getByLabel('批量价格设置',{exact:true});
  for(const width of [1440,942,390]){
    await page.setViewportSize({width,height:844});
    const centers=await batch.locator(':scope > label > span, :scope > label > select, :scope > select, .batch-amount > input, .batch-inline-price-fields > small, :scope > button').evaluateAll(es=>es.map(el=>{const r=el.getBoundingClientRect();return r.y+r.height/2;}));
    expect(Math.max(...centers)-Math.min(...centers)).toBeLessThanOrEqual(1);
    expect(await batch.evaluate(el=>getComputedStyle(el).flexWrap)).toBe('nowrap');
    await batch.screenshot({path:info.outputPath(`batch-settings-${width}.png`)});
  }
  await page.setViewportSize({width:1440,height:1000});
  await batch.getByLabel('按次正式报价',{exact:true}).fill('0.123456789');
  page.once('dialog', x=>x.dismiss());
  await batch.getByRole('button',{name:'应用到2个已选模型',exact:true}).click();
  await expect(first.getByLabel('按次正式报价',{exact:true})).toHaveValue('');
  page.once('dialog', x=>x.accept());
  await batch.getByRole('button',{name:'应用到2个已选模型',exact:true}).click();
  await modal.getByLabel('筛选批量模型',{exact:true}).fill('');
  await expect(second.getByLabel('按次正式报价',{exact:true})).toHaveValue('0.123456789');
  await first.getByRole('button',{name:'清空报价',exact:true}).click();
  await expect(first.getByLabel('按次正式报价',{exact:true})).toHaveValue('');
  await first.getByLabel('按次正式报价',{exact:true}).fill('0');
  const save = modal.getByRole('button',{name:'保存并生效',exact:true});
  await saveMapping(modal);
  await expect(modal.getByRole('alert')).toContainText('确认免费');
  expect((await live()).revision).toBe(d.revision);
  await first.getByRole('checkbox',{name:'明确确认全部适用价格为0时免费',exact:true}).check();
  page.once('dialog', x=>x.dismiss());
  await second.getByLabel('正式计费方式',{exact:true}).selectOption('token');
  await expect(second.getByLabel('正式计费方式',{exact:true})).toHaveValue('request');
  page.once('dialog', x=>x.accept());
  await second.getByLabel('正式计费方式',{exact:true}).selectOption('token');
  await second.getByLabel('输入正式报价',{exact:true}).fill('0');
  await second.getByLabel('输出正式报价',{exact:true}).fill('');
  await saveMapping(modal);
  await expect(modal.getByRole('alert')).toContainText('请补全');
  expect((await live()).revision).toBe(d.revision);
  await second.getByLabel('输出正式报价',{exact:true}).fill('1');
  await second.getByLabel('输入正式报价',{exact:true}).fill('0.5');
  await second.getByLabel('添加报价项',{exact:true}).selectOption('cache_read');
  await saveMapping(modal);
  await expect(modal.getByRole('alert')).toContainText('请补全');
  await second.getByLabel('缓存读正式报价',{exact:true}).fill('0');
  await second.getByLabel('添加报价项',{exact:true}).selectOption('cache_write');
  await second.getByLabel('缓存写·普通正式报价',{exact:true}).fill('1.1234567890');
  await saveMapping(modal);
  await expect(modal.getByRole('alert')).toContainText('最多9位');
  await second.getByLabel('缓存写·普通正式报价',{exact:true}).fill('1.123456789');
  await modal.getByLabel('选择批量模型3',{exact:true}).check();
  await expect(modal.locator('.batch-selection-bar')).toContainText('待保存报价 2');
  const tools = modal.locator('.batch-price-toolbar');
  const toolsBefore = (await tools.boundingBox())!;
  await modal.locator('.batch-table-scroll').evaluate(el=>{el.scrollTop=500;el.scrollLeft=1100;});
  expect((await tools.boundingBox())!.y).toBe(toolsBefore.y);
  await page.screenshot({path:info.outputPath('inline-pricing-desktop.png'),fullPage:true});
  await page.setViewportSize({width:390,height:844});
  await second.getByLabel('输入正式报价',{exact:true}).scrollIntoViewIfNeeded();
  expect((await modal.boundingBox())!.width).toBe(390);
  expect((await modal.boundingBox())!.height).toBe(844);
  const priceYs = await second.locator('.batch-amount input:not([type=checkbox])').evaluateAll(es => es.map(el => el.getBoundingClientRect().y));
  expect(new Set(priceYs).size).toBe(1);
  for (const dataRow of await modal.locator('.batch-row').all()) expect((await dataRow.boundingBox())!.height).toBeLessThanOrEqual(54);
  expect((await tools.boundingBox())!.y).toBeGreaterThan(0);
  expect((await modal.locator('.batch-table-scroll').boundingBox())!.height).toBeGreaterThan(120);
  await page.screenshot({path:info.outputPath('inline-pricing-mobile.png'),fullPage:true});
  await saveMapping(modal); // No calculation button was clicked at any point.
  await expect(modal).toHaveCount(0);
  d = await live();
  const a=d.config.models.find((m:any)=>m.public_name==='inline-a');
  const b=d.config.models.find((m:any)=>m.public_name==='inline-b');
  const c=d.config.models.find((m:any)=>m.public_name==='other-c');
  const pa=d.config.prices.find((p:any)=>p.model_id===a.id), pb=d.config.prices.find((p:any)=>p.model_id===b.id);
  expect(pa.currency).toBe('CNY'); expect(pa.usd_per_request).toBe('0'); expect(pa.free_confirmed).toBe(true);
  expect(pb.input_usd_per_million).toBe('0.5'); expect(pb.cache_read_usd_per_million).toBe('0'); expect(pb.cache_write_usd_per_million).toBe('1.123456789');
  expect(d.config.prices.some((p:any)=>p.model_id===c.id)).toBe(false);
});

test("已有报价行内恢复、USD保护、等值编辑及409刷新覆盖确认", async ({page,request}) => {
  const live = async () => (await (await request.get('/api/admin/live/draft',{headers})).json()).data;
  async function write(path:string,data:any,method='POST') {
    const res=await request.fetch('/api/admin/live/'+path,{headers,method,data});
    expect(res.status(),await res.text()).toBe(200); return (await res.json()).data;
  }
  let d=await live();
  d=await write('channels',{draft_revision:d.revision,name:'已有报价行内渠道',adapter:'newapi',base_url:'https://restore.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});
  const ch=d.config.channels.at(-1).id;
  const ids:string[]=[];
  for(const name of ['inline-CNY-original','inline-USD-original','inline-unpriced-original']) {
    d=await write('models',{draft_revision:d.revision,public_name:name,channel_id:ch,protocols:['openai_chat'],routing_strategy:'round_robin',routes:[{target_route_id:'',downstream_name:name,enabled:true,weight:1}],pricing_enabled:name!=='inline-unpriced-original',...(name==='inline-unpriced-original'?{}:{price:{billing_type:'request',usd_per_request:'0.1',input_usd_per_million:null,output_usd_per_million:null,cache_read_usd_per_million:null,cache_write_usd_per_million:null,free_confirmed:false}})});
    ids.push(d.config.models.at(-1).id);
  }
  const ref={billing_type:'request',multiplier:'1',targets:[]};
  const formal=(amount:string)=>({billing_type:'request',input:null,output:null,cache_read:null,cache_write:null,per_request:amount,free_confirmed:false});
  d=await write(`models/${ids[0]}/reference`,{draft_revision:d.revision,reference:ref,price:formal('0.1')},'PUT');
  await page.goto('/admin/#models'); await page.getByLabel('管理员 Key').fill(admin); await page.getByRole('button',{name:'登录',exact:true}).click();
  for(const name of ['inline-CNY-original','inline-USD-original','inline-unpriced-original']) await page.getByLabel('选择报价模型 '+name,{exact:true}).check();
  await page.getByRole('button',{name:'批量参考定价',exact:true}).click();
  const modal=page.getByRole('dialog',{name:'批量定价',exact:true});

  if(await modal.locator(".batch-rename-tools").count()) await modal.locator(".batch-rename-tools > summary").click();
  // Row order follows the selected model list rather than assuming lexical order.
  const cny=modal.locator('.batch-row').filter({hasText:'inline-CNY-original'}), usd=modal.locator('.batch-row').filter({hasText:'inline-USD-original'}), unpriced=modal.locator('.batch-row').filter({hasText:'inline-unpriced-original'});
  await expect(cny.getByLabel('按次正式报价',{exact:true})).toHaveValue('0.1');
  await expect(cny.locator('.batch-current-price')).toHaveText('0.1 元/次');
  await expect(cny.locator('.batch-amount > span')).toHaveCount(0);
  await expect(cny.locator('.batch-inline-price-fields > small')).toHaveText('元/次');
  await expect(usd.getByLabel('按次正式报价',{exact:true})).toHaveValue(''); await expect(usd.locator('.batch-current-price')).toHaveText('0.1 美元/次');
  await cny.getByLabel('按次正式报价',{exact:true}).fill('0.1000000000');
  await expect(cny).toContainText('最多9位');
  await cny.getByLabel('按次正式报价',{exact:true}).fill('0.100000000');
  await expect(modal.locator('.batch-selection-bar')).toContainText('待保存报价 0');
  await cny.getByLabel('按次正式报价',{exact:true}).fill('0.2');
  await cny.getByRole('button',{name:'恢复原价',exact:true}).click();
  await expect(cny.getByLabel('按次正式报价',{exact:true})).toHaveValue('0.1');
  await usd.getByLabel('按次正式报价',{exact:true}).fill('0.7');
  await usd.getByRole('button',{name:'恢复原价',exact:true}).click();
  await expect(usd.getByLabel('按次正式报价',{exact:true})).toHaveValue('');
  await unpriced.getByLabel('按次正式报价',{exact:true}).fill('0.3');
  await cny.getByLabel('按次正式报价',{exact:true}).fill('0.2');
  await cny.getByRole('checkbox', {name:/选择批量模型/}).uncheck();
  d=await write(`models/${ids[0]}/reference`,{draft_revision:d.revision,reference:ref,price:formal('0.4')},'PUT');
  await saveMapping(modal);
  await expect(modal.getByRole('alert')).toContainText('输入已保留');
  await Promise.all([page.waitForEvent('dialog').then(x=>x.dismiss()), modal.getByRole('button',{name:'刷新配置并保留输入',exact:true}).click()]);
  await expect(modal.getByRole('button',{name:'刷新配置并保留输入',exact:true})).toBeEnabled();
  await expect(cny.getByLabel('按次正式报价',{exact:true})).toHaveValue('0.2');
  await Promise.all([page.waitForEvent('dialog').then(x=>x.accept()), modal.getByRole('button',{name:'刷新配置并保留输入',exact:true}).click()]);
  await expect(modal.getByRole('button',{name:'刷新配置并保留输入',exact:true})).toBeEnabled();
  await expect(modal.getByRole('alert')).toHaveCount(0);
  await cny.getByRole('checkbox', {name:/选择批量模型/}).check();
  await saveMapping(modal);
  await expect(modal).toHaveCount(0);
  d=await live();
  expect(d.config.prices.find((p:any)=>p.model_id===ids[0]).usd_per_request).toBe('0.2');
  const old=d.config.prices.find((p:any)=>p.model_id===ids[1]); expect(old.usd_per_request).toBe('0.1'); expect(old.currency??'USD').toBe('USD');
  expect(d.config.prices.find((p:any)=>p.model_id===ids[2]).usd_per_request).toBe('0.3');
});

test("来源失败仍可手填，批量仅改类型排除跳过行，422及网络失败保留输入", async ({page,request}) => {
  const {createServer}=await import('node:http');
  let sourceCalls=0;
  const provider=createServer((_req,res)=>{sourceCalls++;res.writeHead(503);res.end('{}');});
  await new Promise<void>(r=>provider.listen(0,'127.0.0.1',r));
  const address=provider.address(); if(!address||typeof address==='string')throw Error('listen');
  try {
    const live=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;
    let d=await live();
    let response=await request.post('/api/admin/live/channels',{headers,data:{draft_revision:d.revision,name:'失败来源手填渠道',adapter:'newapi',base_url:`http://127.0.0.1:${address.port}`,enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]}});
    expect(response.status()).toBe(200); d=(await response.json()).data;
    response=await request.put(`/api/admin/live/channels/${d.config.channels.at(-1).id}/pricing-source`,{headers,data:{draft_revision:d.revision,source:{mode:'remote',url:`http://127.0.0.1:${address.port}/fail`,group:'default',display_multiplier:'1',units_per_cny:'1'}}});
    expect(response.status()).toBe(200);d=(await response.json()).data;
    await page.goto('/admin/#channels');await page.getByLabel('管理员 Key').fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();
    await page.getByRole('button',{name:'批量映射 失败来源手填渠道',exact:true}).click();
    const modal=page.getByRole('dialog',{name:'批量映射定价',exact:true});

  if(await modal.locator(".batch-rename-tools").count()) await modal.locator(".batch-rename-tools > summary").click();
    await modal.getByText('手工输入目标模型（尚未验证调用权限）',{exact:true}).click();
    await modal.getByLabel('批量目标模型',{exact:true}).fill('failure-native-a\nfailure-native-b');
    await modal.getByRole('button',{name:'添加手工目标',exact:true}).click();await applyCandidateNameRule(modal);
    await modal.getByLabel('批量查找文本',{exact:true}).fill('native');await modal.getByLabel('批量替换文本',{exact:true}).fill('manual');await applyCandidateNameRule(modal);
    const first=modal.locator('.batch-row').first(),second=modal.locator('.batch-row').nth(1);
    await first.getByLabel('按次正式报价',{exact:true}).fill('0.3');await second.getByLabel('按次正式报价',{exact:true}).fill('0.4');
    await second.getByLabel('批量同名处理2',{exact:true}).selectOption('skip');
    await modal.getByRole('button',{name:'批量手动填价',exact:true}).click();
    const batch=modal.getByLabel('批量价格设置',{exact:true});
    await batch.getByLabel('批量价格操作',{exact:true}).selectOption('billing');await batch.getByLabel('正式计费方式',{exact:true}).selectOption('token');
    page.once('dialog',x=>x.accept());await batch.getByRole('button',{name:'应用到1个已选模型',exact:true}).click();
    await expect(first.getByLabel('正式计费方式',{exact:true})).toHaveValue('token');
    await expect(second.getByLabel('按次正式报价',{exact:true})).toHaveValue('0.4');
    await expect(second.getByLabel('按次正式报价',{exact:true})).toBeDisabled();
    await first.getByLabel('输入正式报价',{exact:true}).fill('0.3');await first.getByLabel('输出正式报价',{exact:true}).fill('0.6');
    await modal.getByRole('button',{name:'刷新渠道价格',exact:true}).click();await expect(modal.getByRole('status').filter({hasText:'部分来源刷新失败'})).toBeVisible();
    expect(sourceCalls).toBe(1);
    const save=modal.getByRole('button',{name:'保存并生效',exact:true});
    const apply='**/api/admin/live/models/batch-mapping/apply';
    await page.route(apply,route=>route.fulfill({status:422,contentType:'application/json',body:JSON.stringify({error:{code:'validation_failed',message:'测试保存失败'}})}),{times:1});
    await saveMapping(modal);await expect(modal.getByRole('alert')).toBeVisible();await expect(save).toBeEnabled();
    expect((await live()).revision).toBe(d.revision);
    await page.route(apply,route=>route.abort('failed'),{times:1});
    await saveMapping(modal);await expect(modal.getByRole('alert')).toBeVisible();await expect(save).toBeEnabled();
    await expect(first.getByLabel('输入正式报价',{exact:true})).toHaveValue('0.3');expect((await live()).revision).toBe(d.revision);
    await saveMapping(modal);await expect(modal).toHaveCount(0);
    d=await live();expect(sourceCalls).toBe(1);
    expect(d.config.models.some((m:any)=>m.public_name==='failure-manual-b')).toBe(false);
    const model=d.config.models.find((m:any)=>m.public_name==='failure-manual-a');const p=d.config.prices.find((p:any)=>p.model_id===model.id);
    expect(p.input_usd_per_million).toBe('0.3');expect(p.output_usd_per_million).toBe('0.6');expect(p.cache_read_usd_per_million).toBeNull();
  } finally {await new Promise<void>(r=>provider.close(()=>r()));}
});
