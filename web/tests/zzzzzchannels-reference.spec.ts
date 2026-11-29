import { test, expect, type APIRequestContext } from "@playwright/test";
const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function read(r: APIRequestContext, path = "draft") {
  const out = await r.get(`/api/admin/${path}`, { headers });
  expect(out.status()).toBe(200);
  return (await out.json()).data;
}
async function write(r: APIRequestContext, path: string, data: unknown) {
  const out = await r.post(`/api/admin/${path}`, { headers, data });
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
    "30px",
  );
  await expect(page.locator(".page-channels h1")).toHaveCSS(
    "font-weight",
    "600",
  );
  await expect(page.locator(".channel-name-line > strong").first()).toHaveCSS(
    "font-size",
    "18.75px",
  );
  await expect(page.locator(".channel-name-line > strong").first()).toHaveCSS(
    "color",
    "rgb(11, 28, 48)",
  );
  await capture("01-channels-desktop");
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
  await group.getByRole("button", { name: "Key 池", exact: true }).click();
  const keys = page.getByRole("dialog", {
    name: "渠道凭据与 Key 池",
    exact: true,
  });
  await expect(keys.locator(".key-card")).toHaveCount(2);
  expect(Math.round((await keys.boundingBox())!.width)).toBe(840);
  await expect(keys).toContainText("成员变更需发布");
  await expect(keys.locator(".key-state-toggle").first()).toHaveCSS(
    "min-height",
    "22px",
  );
  await expect(keys.locator(".dialog-heading h2")).toHaveCSS(
    "font-size",
    "22.5px",
  );
  await expect(keys.locator(".key-card-identity strong").first()).toHaveCSS(
    "font-weight",
    "600",
  );
  await expect(keys.locator(".key-card-identity strong").first()).toHaveCSS(
    "font-size",
    "15px",
  );
  await expect(keys.locator(".key-policy-note")).toHaveCSS(
    "background-color",
    "rgb(228, 252, 242)",
  );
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
  await keys
    .getByRole("button", { name: "基本与连接配置", exact: true })
    .click();
  const basic = page.getByRole("dialog", { name: "配置下游渠道", exact: true });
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
  const enabledSwitch = basic.getByLabel("渠道开启（配置草稿）", {
    exact: true,
  });
  await expect(enabledSwitch).toBeChecked();
  await expect(enabledSwitch).toHaveCSS("width", "40px");
  await expect(enabledSwitch).toHaveCSS("height", "22px");
  await expect(basic.getByLabel("渠道名称", { exact: true })).toHaveCSS(
    "font-size",
    "20px",
  );
  await expect(basic.getByLabel("Base URL", { exact: true })).toHaveCSS(
    "font-size",
    "20px",
  );
  await expect(basic.getByLabel("Base URL", { exact: true })).toHaveCSS(
    "font-weight",
    "400",
  );
  await expect(
    basic.locator(".channel-basic-fields > label").first(),
  ).toHaveCSS("font-size", "15px");
  await expect(
    basic.locator(".channel-basic-fields > label").first(),
  ).toHaveCSS("font-weight", "500");
  const typography = await page.evaluate(() => {
    const samples = [
      ".page-channels h1",
      ".channel-name-line > strong",
      ".channel-identity small",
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
  await capture("03-basic-drawer-desktop");
  await basic.getByLabel("渠道名称", { exact: true }).fill("未保存的渠道名称");
  const before = (await read(request)).revision;
  await basic.getByRole("button", { name: "取消", exact: true }).click();
  expect((await read(request)).revision).toBe(before);
  await page.setViewportSize({ width: 390, height: 844 });
  await capture("04-channels-mobile");
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await group.getByRole("button", { name: "Key 池", exact: true }).click();
  await expect(keys.locator(".key-card")).toHaveCount(2);
  await capture("05-keys-mobile");
  expect(await keys.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(true);
  await keys
    .getByRole("button", { name: "基本与连接配置", exact: true })
    .click();
  await expect(basic.getByLabel("Base URL", { exact: true })).toHaveValue(
    "https://newapi.example.test",
  );
  await capture("06-basic-mobile");
  expect(await basic.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(
    true,
  );
  await basic.getByRole("button", { name: "取消", exact: true }).click();
});
