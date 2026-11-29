import {
  test,
  expect,
  type APIRequestContext,
  type Page,
} from "@playwright/test";
import { createServer } from "node:http";
const admin = "foundation-test-admin-" + "a".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function read(r: APIRequestContext, path: string) {
  const response = await r.get(`/api/admin/${path}`, { headers });
  expect(response.status()).toBe(200);
  return (await response.json()).data;
}
async function post(r: APIRequestContext, path: string, data: unknown) {
  const response = await r.post(`/api/admin/${path}`, { headers, data });
  expect(response.status(), await response.text()).toBe(200);
  return (await response.json()).data;
}
test("五页原稿对齐：抽屉、同时编排、实时份额、矩阵、筛选与确认", async ({
  page,
  request,
}, info) => {
  test.setTimeout(60000);
  let failed = false;
  const server = createServer((req, res) => {
    req.resume();
    req.on("end", () => {
      res.setHeader("Content-Type", "application/json");
      res.statusCode = failed ? 401 : 200;
      res.end(
        JSON.stringify(
          failed
            ? {
                error: {
                  code: "invalid_api_key",
                  message: "fidelity-original-failure",
                },
              }
            : {
                choices: [{ message: { content: "ok" } }],
                usage: { prompt_tokens: 120, completion_tokens: 60 },
              },
        ),
      );
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const addr = server.address();
  if (!addr || typeof addr === "string") throw Error("listen");
  try {
    let d = await read(request, "draft");
    const active = (await read(request, "runtime")).active_version_id;
    d = await post(request, "draft/discard", {
      expected_draft_revision: d.revision,
      expected_active_version: active,
    });
    const ids: string[] = [];
    for (const name of ["design-newapi", "design-backup"]) {
      d = await post(request, "channels", {
        draft_revision: d.revision,
        name,
        adapter: "newapi",
        base_url: `http://127.0.0.1:${addr.port}`,
        enabled: true,
        protocols: ["openai_chat"],
        timeouts: {},
        error_rules: [],
      });
      const id = d.config.channels.at(-1).id;
      ids.push(id);
      await post(request, "keys/import", {
        draft_revision: d.revision,
        channel_id: id,
        format: "lines",
        content: `fidelity-${name}-credential`,
      });
      d = await read(request, "draft");
    }
    d = await post(request, "models", {
      draft_revision: d.revision,
      public_name: "design-gpt-4o",
      protocols: ["openai_chat"],
      channel_strategy: "weighted",
      channel_bindings: ids.map((channel_id, i) => ({
        association_id: "",
        channel_id,
        enabled: true,
        weight: i ? 1 : 3,
        routing_strategy: i ? "round_robin" : "weighted",
        routes: [
          {
            target_route_id: "",
            downstream_name: i ? "gpt-4o-latest" : "gpt-4o-2024-08-06",
            enabled: true,
            weight: 3,
          },
          ...(i
            ? []
            : [
                {
                  target_route_id: "",
                  downstream_name: "gpt-4o-mini",
                  enabled: true,
                  weight: 1,
                },
              ]),
        ],
      })),
      price: {
        billing_type: "token",
        input_usd_per_million: "2.5",
        output_usd_per_million: "10",
        cache_read_usd_per_million: "0.25",
        cache_write_usd_per_million: "3.125",
        free_confirmed: false,
      },
    });
    await post(request, "draft/publish", {
      expected_draft_revision: d.revision,
      expected_active_version: active,
      note: "fidelity fixture",
    });
    for (let i = 0; i < 5; i++) {
      failed = i % 2 === 1;
      const r = await request.post("/v1/chat/completions", {
        headers: {
          Authorization: "Bearer foundation-test-upstream-a-" + "b".repeat(32),
        },
        data: {
          model: "design-gpt-4o",
          messages: [{ role: "user", content: "test" }],
        },
      });
      expect(r.status()).toBe(failed ? 503 : 200);
    }
    await expect
      .poll(
        async () =>
          (await read(request, "logs?model=design-gpt-4o")).items.length,
      )
      .toBe(5);
    // Stage a real change for release diff/confirmation without touching active config.
    d = await read(request, "draft");
    const response = await request.patch("/api/admin/draft", {
      headers,
      data: {
        draft_revision: d.revision,
        settings: {
          ...d.config.settings,
          timeouts: { ...d.config.settings.timeouts, total_seconds: 901 },
        },
      },
    });
    expect(response.status()).toBe(200);
    await page.goto("/admin/#channels");
    await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
    await page.getByRole("button", { name: "登录", exact: true }).click();
    const capture = async (name: string) => {
      await page.evaluate(() => {
        window.scrollTo(0, 0);
        document
          .querySelectorAll(".table-scroll")
          .forEach((e) => (e.scrollLeft = 0));
      });
      await page.screenshot({
        path: info.outputPath(name + ".png"),
        fullPage: true,
        animations: "disabled",
      });
    };
    await page.getByLabel("搜索渠道", { exact: true }).fill("design-");
    const group = page
      .locator(".channel-group")
      .filter({ hasText: "design-newapi" });
    await group
      .getByRole("button", { name: "展开渠道 design-newapi", exact: true })
      .click();
    await expect(group.locator(".channel-mapping-table")).toBeVisible();
    await capture("01-channels-desktop");
    await page.setViewportSize({ width: 390, height: 844 });
    await capture("01-channels-mobile");
    await page.setViewportSize({ width: 1440, height: 1000 });
    await group
      .getByRole("button", { name: "配置与 Key 池", exact: true })
      .click();
    const keys = page.getByRole("dialog", {
      name: "渠道配置与凭据池",
      exact: true,
    });
    await expect(keys.locator(".key-card-list > .key-card")).toHaveCount(1);
    await expect
      .poll(async () => {
        const box = await keys.boundingBox();
        return Math.round(box!.x + box!.width);
      })
      .toBe(1440);
    await capture("02-key-drawer");
    await keys.getByRole("button", { name: "导入 Key", exact: true }).click();
    const importer = page.getByRole("dialog", {
      name: "导入 Key",
      exact: true,
    });
    await expect(importer).toBeVisible();
    await importer.getByRole("button", { name: "关闭", exact: true }).click();
    await expect(keys).toBeVisible();
    await keys
      .getByRole("button", { name: "返回渠道列表", exact: true })
      .click();
    await expect(group.locator(".channel-mapping-table")).toBeVisible();
    await group
      .getByRole("button", { name: "配置与 Key 池", exact: true })
      .click();
    await page
      .getByRole("dialog", { name: "渠道配置与凭据池", exact: true })
      .getByRole("button", { name: "基本配置", exact: true })
      .click();
    const settings = page.getByRole("dialog", {
      name: "渠道配置与凭据池",
      exact: true,
    });
    await expect(settings).toHaveClass(/management-drawer/);
    await settings
      .getByRole("button", { name: "请求头与 IP", exact: true })
      .click();
    await capture("03-channel-settings-drawer");
    await settings.getByRole("button", { name: "取消", exact: true }).click();
    await page.getByRole("link", { name: "模型与报价", exact: true }).click();
    await page.getByLabel("搜索模型", { exact: true }).fill("design-gpt-4o");
    const row = page
      .locator(".pricing-workbench-table tbody tr")
      .filter({ hasText: "design-gpt-4o" });
    await expect(row).toContainText("75.0%");
    await capture("04-models-desktop");
    await row.getByRole("button", { name: "编辑", exact: true }).click();
    const editor = page.getByRole("dialog", {
      name: "编辑模型与报价",
      exact: true,
    });
    await expect(editor.locator(".binding-card")).toHaveCount(2);
    await expect(
      editor.getByLabel("渠道2目标模型1", { exact: true }),
    ).toBeVisible();
    await capture("05-multi-channel-editor");
    await editor.getByLabel("渠道关联权重1", { exact: true }).fill("1");
    await expect(editor.locator(".binding-card").first()).toContainText(
      "50.0%",
    );
    const card = editor.locator(".binding-card").first();
    await card.getByRole("button", { name: "轮询", exact: true }).click();
    await expect(
      card.getByLabel("渠道1路由1权重", { exact: true }),
    ).toBeDisabled();
    await expect(card.locator(".target-share").first()).toContainText("50.0%");
    await editor
      .getByRole("button", { name: "路由分配预览", exact: true })
      .click();
    const preview = page.getByRole("dialog", {
      name: "路由分配预览",
      exact: true,
    });
    await expect(preview).toContainText("25.0%");
    await preview.getByRole("button", { name: "关闭", exact: true }).click();
    await page.setViewportSize({ width: 390, height: 844 });
    await capture("06-editor-mobile");
    const before = (await read(request, "draft")).revision;
    await editor.getByRole("button", { name: "取消", exact: true }).click();
    expect((await read(request, "draft")).revision).toBe(before);
    await capture("07-models-mobile");
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.getByRole("button", { name: "拓扑矩阵", exact: true }).click();
    const matrix = page.getByRole("dialog", {
      name: "模型与渠道拓扑矩阵",
      exact: true,
    });
    await matrix.getByLabel("矩阵搜索模型").fill("design-gpt-4o");
    while (
      !(await matrix
        .getByRole("columnheader", { name: "design-newapi", exact: true })
        .count())
    ) {
      await matrix
        .getByRole("button", { name: "下一组渠道", exact: true })
        .click();
    }
    await expect(matrix).toContainText("75.0%");
    await capture("08-topology-matrix");
    await matrix.getByRole("button", { name: "关闭弹窗", exact: true }).click();
    for (const [section, title] of [
      ["logs", "请求日志"],
      ["releases", "草稿与发布"],
      ["overview", "运行概览"],
    ]) {
      await page.getByRole("link", { name: new RegExp("^" + title) }).click();
      await expect(
        page.getByRole("heading", { name: title, exact: true }),
      ).toBeVisible();
      if (section === "logs") {
        await expect(page.locator(".request-table tbody tr")).not.toHaveCount(
          0,
        );
        await page.locator(".request-table tbody tr").first().click();
        const details = page.getByRole("dialog", {
          name: "请求详情",
          exact: true,
        });
        await expect(details).toBeVisible();
        await capture("logs-detail-drawer");
        await page.keyboard.press("Escape");
        await expect(details).not.toBeVisible();
      }
      if (section === "releases") {
        await expect(page.locator(".diff-table")).toContainText("901");
        await page
          .getByRole("button", { name: "查看 JSON", exact: true })
          .first()
          .click();
        await expect(
          page.getByLabel("配置变更 JSON", { exact: true }),
        ).toContainText("901");
        await page
          .getByRole("button", { name: "查看 JSON", exact: true })
          .first()
          .click();
        await expect(
          page.getByLabel("配置变更 JSON", { exact: true }),
        ).toHaveCount(0);
        await page
          .getByRole("button", { name: "放弃草稿", exact: true })
          .click();
        const discard = page.getByRole("dialog", {
          name: "放弃全部草稿变更",
          exact: true,
        });
        await capture("09-discard-confirm");
        await discard
          .getByRole("button", { name: "取消", exact: true })
          .click();
        expect((await read(request, "draft")).revision).toBe(before);
      }
      if (section === "overview") {
        const channel = page.getByRole("button", {
          name: "筛选渠道 design-newapi",
          exact: true,
        });
        await expect(channel).toBeVisible();
        const filtered = page.waitForResponse((r) =>
          r.url().includes(`logs?limit=6&channel_id=${ids[0]}`),
        );
        await channel.click();
        await filtered;
        await expect(channel).toHaveClass(/selected-channel/);
        await page.locator(".overview-requests .filter-chip").click();
        await expect(channel).not.toHaveClass(/selected-channel/);
        const activity = page.locator(".overview-activity");
        await activity
          .getByRole("button", { name: "全部", exact: true })
          .click();
        const count = Math.min(
          20,
          (await read(request, "audits?limit=20")).items.length,
        );
        await expect(activity.locator(".log-event")).toHaveCount(count);
        await activity
          .getByRole("button", { name: "收起", exact: true })
          .click();
        await expect(activity.locator(".log-event")).toHaveCount(3);
      }
      await capture(section + "-desktop");
      await page.setViewportSize({ width: 390, height: 844 });
      await capture(section + "-mobile");
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
      ).toBeLessThanOrEqual(390);
      await page.setViewportSize({ width: 1440, height: 1000 });
    }
  } finally {
    await new Promise<void>((resolve, reject) =>
      server.close((e) => (e ? reject(e) : resolve())),
    );
  }
});
