import {
  test,
  expect,
  type APIRequestContext,
  type Page,
} from "@playwright/test";
import { createServer } from "node:http";
import { writeFile } from "node:fs/promises";
const admin = "foundation-test-admin-" + "a".repeat(32);
const upstream = "foundation-test-upstream-a-" + "b".repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function api(request: APIRequestContext, path: string, data?: unknown) {
  const r =
    data === undefined
      ? await request.get("/api/admin/" + path, { headers })
      : await request.post("/api/admin/" + path, { headers, data });
  expect(r.status(), await r.text()).toBe(200);
  return (await r.json()).data;
}
async function login(page: Page) {
  await page.goto("/admin/#logs");
  await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
}
test("参考图排障：真实三次尝试、模型及渠道切换、报文作用域、慢请求与响应式字体", async ({
  page,
  request,
}, info) => {
  let mode = "recover";
  const calls: { key: string; model: string }[] = [];
  const server = createServer((req, res) => {
    let body = "";
    req.on("data", (part) => (body += part));
    req.on("end", () => {
      const key = String(req.headers.authorization);
      calls.push({ key, model: JSON.parse(body).model });
      res.setHeader("Content-Type", "application/json");
      res.setHeader(
        "X-Diagnostic-Origin",
        key.includes("obs-A") ? "channel-A" : "channel-B",
      );
      if (mode === "fail") {
        res.statusCode = 401;
        res.end(
          JSON.stringify({
            error: {
              code: "invalid_api_key",
              message: "raw diagnostic auth failure $0.12",
            },
          }),
        );
      } else if (key.includes("obs-A1")) {
        res.statusCode = 403;
        res.end(
          JSON.stringify({
            error: {
              code: "insufficient_user_quota",
              message: "Insufficient user quota, remaining quota: $0.12",
            },
          }),
        );
      } else if (key.includes("obs-A2")) {
        res.statusCode = 503;
        res.end(
          JSON.stringify({
            error: {
              code: "provider_error",
              message: "raw diagnostic provider failure",
            },
          }),
        );
      } else {
        const finish = () =>
          res.end(
            JSON.stringify({
              choices: [
                { message: { content: "successful-body-must-not-be-saved" } },
              ],
              usage: { prompt_tokens: 17, completion_tokens: 29 },
            }),
          );
        if (mode === "slow") setTimeout(finish, 3150);
        else finish();
      }
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const address = server.address();
  if (!address || typeof address === "string") throw Error("listen");
  try {
    let d = await api(request, "draft");
    const initialRuntime = await api(request, "runtime");
    // Earlier UI cases intentionally leave unpublished, incomplete models.
    d = await api(request, "draft/discard", {
      expected_draft_revision: d.revision,
      expected_active_version: initialRuntime.active_version_id,
    });
    const ids: string[] = [];
    for (const suffix of ["A", "B"]) {
      d = await api(request, "channels", {
        draft_revision: d.revision,
        name: `排障渠道-${suffix}`,
        adapter: "newapi",
        base_url: `http://127.0.0.1:${address.port}`,
        enabled: true,
        protocols: ["openai_chat"],
        timeouts: {},
        error_rules: [],
      });
      const id = d.config.channels.at(-1).id;
      ids.push(id);
      await api(request, "keys/import", {
        draft_revision: d.revision,
        channel_id: id,
        format: "lines",
        content: suffix === "A" ? "obs-A1\nobs-A2" : "obs-B1",
      });
      d = await api(request, "draft");
    }
    d = await api(request, "models", {
      draft_revision: d.revision,
      public_name: "obs-diagnostic-model",
      protocols: ["openai_chat"],
      channel_strategy: "round_robin",
      routing_policy: {
        mode: "failover",
        max_channels: { mode: "limited", max: 3 },
        max_keys_per_channel: { mode: "limited", max: 2 },
        max_calls: { mode: "limited", max: 6 },
        total_seconds: 900,
        triggers: {
          quota: true,
          rate_limit: true,
          temporary_unavailable: true,
          model_unavailable: true,
          connect_before_send: true,
          ambiguous_transport: false,
        },
      },
      channel_bindings: ids.map((channel_id, i) => ({
        association_id: "",
        channel_id,
        enabled: true,
        weight: 1,
        routing_strategy: "round_robin",
        routes: [
          {
            target_route_id: "",
            downstream_name: `obs-target-${i}`,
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
    const runtime = await api(request, "runtime");
    await api(request, "draft/publish", {
      expected_draft_revision: d.revision,
      expected_active_version: runtime.active_version_id,
    });
    async function infer(model = "obs-diagnostic-model") {
      return request.post("/v1/chat/completions?trace=obs-reference", {
        headers: {
          Authorization: `Bearer ${upstream}`,
          "X-Diagnostic-Inbound": "original-inbound-header",
        },
        data: {
          model,
          messages: [{ role: "user", content: "diagnostic-original-input" }],
        },
      });
    }
    const recovered = await infer();
    expect(recovered.status(), await recovered.text()).toBe(200);
    expect(calls.map((c) => c.key)).toEqual([
      "Bearer obs-A1",
      "Bearer obs-A2",
      "Bearer obs-B1",
    ]);
    expect(calls.map((c) => c.model)).toEqual([
      "obs-target-0",
      "obs-target-0",
      "obs-target-1",
    ]);
    await expect
      .poll(
        async () =>
          (await api(request, "logs?model=obs-diagnostic-model")).items.length,
      )
      .toBe(1);
    await login(page);
    await page
      .getByLabel("日志模型名称", { exact: true })
      .fill("obs-diagnostic-model");
    await page.getByRole("button", { name: "筛选", exact: true }).click();
    const row = page.locator(".request-table tbody tr").first();
    await expect(row).toContainText("跨渠道成功");
    await row.getByRole("button", { name: "详情", exact: true }).click();
    const dialog = page.getByRole("dialog", { name: "请求详情", exact: true });
    await expect(dialog.locator(".trace-attempt")).toHaveCount(3);
    await expect(dialog.locator(".trace-attempt").nth(1)).toContainText(
      "更换 Key",
    );
    await expect(dialog.locator(".trace-attempt").nth(2)).toContainText(
      "切换渠道 · 目标模型切换",
    );
    await expect(dialog.locator(".trace-attempt").nth(2)).toContainText(
      "排障渠道-B",
    );
    await expect(dialog.locator(".log-code")).toContainText(
      "Insufficient user quota, remaining quota: $0.12",
    );
    await dialog.getByRole("button", { name: "入站请求", exact: true }).click();
    await expect(dialog.locator(".log-code")).toContainText(upstream);
    await expect(dialog.locator(".log-code")).toContainText(
      "original-inbound-header",
    );
    await expect(dialog.locator(".log-code")).toContainText(
      "obs-diagnostic-model",
    );
    await dialog.getByRole("button", { name: /尝试 2 · HTTP 503/ }).click();
    await expect(dialog.locator(".log-code")).toContainText(
      "raw diagnostic provider failure",
    );
    await dialog.getByRole("button", { name: "实际出站", exact: true }).click();
    await expect(dialog.locator(".log-code")).toContainText("obs-A2");
    await expect(dialog.locator(".log-code")).toContainText("obs-target-0");
    await dialog
      .getByRole("button", { name: "对上游响应", exact: true })
      .click();
    await expect(dialog).toContainText("整体请求成功，对上游成功正文不保存");
    await dialog.getByRole("button", { name: "实际出站", exact: true }).click();
    await expect(dialog.locator(".snapshot-scope")).toContainText("尝试 2");
    await expect(dialog.locator(".log-code")).toContainText("obs-A2");
    await dialog.getByRole("button", { name: /尝试 3 · HTTP 200/ }).click();
    await expect(dialog).toContainText("本次尝试成功，成功正文不保存");
    await expect(dialog.locator(".log-code")).toHaveCount(0);
    await dialog
      .locator(".log-timeline")
      .evaluate((el) => el.scrollIntoView({ block: "start" }));
    await dialog.screenshot({
      path: info.outputPath("detail-retry-timeline.png"),
      animations: "disabled",
    });
    await dialog.getByRole("button", { name: "关闭弹窗", exact: true }).click();
    mode = "slow";
    expect((await infer()).status()).toBe(200);
    await expect
      .poll(
        async () =>
          (await api(request, "logs?model=obs-diagnostic-model&result=slow"))
            .items.length,
      )
      .toBe(1);
    await page
      .getByRole("button", { name: "慢请求（>3s）", exact: true })
      .click();
    await expect(page.locator(".request-table tbody tr")).toHaveCount(1);
    await expect(row).toContainText("obs-diagnostic-model");
    const slow = (
      await api(request, "logs?model=obs-diagnostic-model&result=slow")
    ).items[0];
    expect(slow.duration_ms).toBeGreaterThan(3000);
    mode = "fail";
    expect((await infer()).status()).toBe(503);
    await expect
      .poll(
        async () =>
          (await api(request, "logs?model=obs-diagnostic-model&result=failed"))
            .items.length,
      )
      .toBe(1);
    await page.getByRole("button", { name: "全部请求", exact: true }).click();
    await expect(
      page.getByRole("button", { name: "全部请求", exact: true }),
    ).toHaveClass(/selected/);
    await expect(page.locator(".request-table tbody tr")).toHaveCount(3);
    await page.setViewportSize({ width: 2286, height: 1261 });
    await page.evaluate(() => document.fonts.ready);
    await page.screenshot({
      path: info.outputPath("logs-reference-desktop.png"),
      fullPage: true,
      animations: "disabled",
    });
    await row.getByRole("button", { name: "详情", exact: true }).click();
    await expect(dialog.locator(".log-code")).toContainText(
      "raw diagnostic auth failure $0.12",
    );
    await dialog
      .getByRole("button", { name: "对上游响应", exact: true })
      .click();
    await expect(dialog.locator(".log-code")).toContainText(
      "upstream_response",
    );
    await expect(dialog.locator(".log-code")).toContainText(
      "rule_downstream_auth",
    );
    const styles: Record<string, unknown> = {};
    styles.drawer = await dialog.evaluate((el) => {
      const s = getComputedStyle(el);
      return {
        width: s.width,
        font: s.fontFamily,
        size: s.fontSize,
        color: s.color,
      };
    });
    expect((styles.drawer as any).width).toBe("700px");
    styles.detailTitle = await dialog.locator("h2").evaluate((el) => {
      const s = getComputedStyle(el);
      return { size: s.fontSize, weight: s.fontWeight };
    });
    expect(styles.detailTitle).toEqual({ size: "16px", weight: "600" });
    await page.setViewportSize({ width: 1440, height: 1273 });
    await dialog.locator(".dialog-body").evaluate((el) => el.scrollTo(0, 0));
    await dialog.screenshot({
      path: info.outputPath("detail-reference-desktop.png"),
    });
    await dialog
      .locator(".log-snapshot-section")
      .evaluate((el) => el.scrollIntoView({ block: "start" }));
    await dialog.screenshot({
      path: info.outputPath("detail-timeline-snapshots.png"),
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await dialog.locator(".dialog-body").evaluate((el) => el.scrollTo(0, 0));
    await page.screenshot({
      path: info.outputPath("detail-reference-mobile.png"),
    });
    expect(
      await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth),
    ).toBe(true);
    await dialog.getByRole("button", { name: "关闭弹窗", exact: true }).click();
    await page.screenshot({
      path: info.outputPath("logs-reference-mobile.png"),
      fullPage: true,
      animations: "disabled",
    });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(390);
    await page.setViewportSize({ width: 1440, height: 1000 });
    for (const label of ["日志协议", "日志渠道", "日志Key 标识"]) {
      expect(
        (await page.getByLabel(label, { exact: true }).boundingBox())!.width,
      ).toBeGreaterThan(180);
    }
    await page.getByRole("link", { name: "运行概览", exact: true }).click();
    await expect(page.getByText("请求总量", { exact: true })).toBeVisible();
    await page.setViewportSize({ width: 2325, height: 1049 });
    await page.evaluate(() => document.fonts.ready);
    styles.overviewTitle = await page.locator("h1").evaluate((el) => {
      const s = getComputedStyle(el);
      return { size: s.fontSize, weight: s.fontWeight, color: s.color };
    });
    expect(styles.overviewTitle).toEqual({
      size: "28px",
      weight: "600",
      color: "rgb(11, 28, 48)",
    });
    await page.screenshot({
      path: info.outputPath("overview-reference-desktop.png"),
      fullPage: true,
      animations: "disabled",
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.screenshot({
      path: info.outputPath("overview-reference-mobile.png"),
      fullPage: true,
      animations: "disabled",
    });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(390);
    await page.setViewportSize({ width: 1440, height: 1000 });
    // A rejected request must be represented as no downstream call, without invented stages.
    expect((await infer("obs-model-not-configured")).status()).toBe(404);
    await expect
      .poll(
        async () =>
          (await api(request, "logs?model=obs-model-not-configured")).items
            .length,
      )
      .toBe(1);
    await page.getByRole("link", { name: "请求日志", exact: true }).click();
    await page
      .getByLabel("日志模型名称", { exact: true })
      .fill("obs-model-not-configured");
    await page.getByRole("button", { name: "筛选", exact: true }).click();
    await row.getByRole("button", { name: "详情", exact: true }).click();
    await expect(dialog).toContainText("未调用下游");
    await expect(dialog.locator(".trace-attempt")).toHaveCount(0);
    await expect(dialog.locator(".log-code")).toBeVisible();
    await writeFile(
      info.outputPath("observability-checks.json"),
      JSON.stringify(
        {
          styles,
          slowDuration: slow.duration_ms,
          initialCalls: calls.slice(0, 3),
          checks: [
            "three-real-attempts",
            "key-and-channel-and-target-change",
            "raw-credentials-and-bodies",
            "snapshot-selection-preserved",
            "success-body-absent",
            "server-slow-filter",
            "zero-attempt-local-rejection",
            "responsive-no-overflow",
          ],
        },
        null,
        2,
      ),
    );
  } finally {
    await new Promise<void>((resolve, reject) =>
      server.close((e) => (e ? reject(e) : resolve())),
    );
  }
});
