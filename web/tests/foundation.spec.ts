import { test, expect } from "./isolated-service";
const admin = "foundation-test-admin-" + "a".repeat(32);

test("真实管理员鉴权、同标签页刷新恢复、退出清除且新标签不共享凭证", async ({
  page,
  request,
  context,
}) => {
  const anonymous = await request.get("/api/admin/live/draft");
  expect(anonymous.status()).toBe(401);
  await page.goto("/admin/");
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
  await page.getByLabel("管理员 Key").fill("invalid-key");
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("凭证无效");
  expect(await page.evaluate(() => sessionStorage.length)).toBe(0);
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "运行概览", exact: true }),
  ).toBeVisible();
  const configResponse = await request.get("/api/admin/live/draft", {
    headers: { Authorization: `Bearer ${admin}` },
  });
  const body = await configResponse.json();
  expect(body.data.config.channels).toEqual([]);
  expect(body.data.config.keys).toEqual([]);
  expect(body.data.revision).toBe(1);
  await page.getByRole("link", { name: "渠道管理", exact: true }).click();
  await expect(
    page.getByText("暂无渠道，点击新增渠道开始配置。", { exact: true }),
  ).toBeVisible();
  expect(
    await page.evaluate(() => ({
      local: localStorage.length,
      session: sessionStorage.length,
    })),
  ).toEqual({ local: 0, session: 1 });
  await page.reload();
  await expect(page.getByRole("heading", { name: "渠道管理", exact: true })).toBeVisible();
  const newTab = await context.newPage();
  await newTab.goto("/admin/");
  await expect(newTab.getByRole("heading", { name: "管理员登录" })).toBeVisible();
  await newTab.close();
  await page.getByRole("button", { name: "退出", exact: true }).click();
  expect(await page.evaluate(() => sessionStorage.length)).toBe(0);
  await page.reload();
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
  await expect(page.getByLabel("管理员 Key")).toHaveValue("");
});

test("真实状态缓存、持久初始版本、手机导航与未实现接口", async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/admin/");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "运行概览", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "打开导航" }).click();
  await page.getByRole("link", { name: "系统状态", exact: true }).click();
  await expect(page.getByText("go1.26.10", { exact: true })).toBeVisible();
  await expect(
    page.getByText("是 · Chat / Responses / Messages / Gemini"),
  ).toBeVisible();
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  const headers = { Authorization: `Bearer ${admin}` };
  const first = await (
    await request.get("/api/admin/live/runtime", { headers })
  ).json();
  const second = await (
    await request.get("/api/admin/live/runtime", { headers })
  ).json();
  expect(first.data.sampled_at).toBe(second.data.sampled_at);
  expect(first.data.capabilities.inference).toBe(true);
  expect((await request.get("/readyz")).status()).toBe(200);
  const write = await request.post("/api/admin/live/draft/validate", {
    headers,
    data: {},
  });
  expect(write.status()).toBe(501);
  await page.getByRole("button", { name: "打开导航" }).click();
  await page.getByRole("link", { name: "配置变更记录", exact: true }).click();
  await expect(
    page.getByRole("cell", { name: "初始空配置", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "退出", exact: true }).click();
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
});

test("设置保存立即生效，事务审计可查，冲突和校验失败无副作用", async ({
  page,
  request,
}) => {
  const headers = { Authorization: `Bearer ${admin}` };
  const draft = (
    await (await request.get("/api/admin/live/draft", { headers })).json()
  ).data;
  const settings = {
    ...draft.config.settings,
    timeouts: { ...draft.config.settings.timeouts, total_seconds: 1200 },
  };
  const changed = await request.patch("/api/admin/live/draft", {
    headers,
    data: { draft_revision: draft.revision, settings },
  });
  expect(changed.status()).toBe(200);
  expect((await changed.json()).data.revision).toBe(draft.revision + 1);
  expect(
    (
      await request.patch("/api/admin/live/draft", {
        headers,
        data: { draft_revision: draft.revision, settings },
      })
    ).status(),
  ).toBe(409);
  expect(
    (
      await request.patch("/api/admin/live/draft", {
        headers,
        data: {
          draft_revision: draft.revision + 1,
          settings: {
            ...settings,
            timeouts: { ...settings.timeouts, total_seconds: 0 },
          },
        },
      })
    ).status(),
  ).toBe(422);
  const audits = (
    await (await request.get("/api/admin/live/audits", { headers })).json()
  ).data;
  expect(audits.items).toHaveLength(2);
  expect(audits.items[0].action).toBe("settings.update");
  const stamp = encodeURIComponent(audits.items[0].created_at);
  const exact = await request.get(
    `/api/admin/live/audits?from=${stamp}&to=${stamp}`,
    { headers },
  );
  expect(exact.status()).toBe(200);
  expect((await exact.json()).data.items).toHaveLength(1);
  expect(
    (
      await request.get("/api/admin/live/audits?from=bad-time", { headers })
    ).status(),
  ).toBe(400);
  const current = (
    await (await request.get("/api/admin/live/draft", { headers })).json()
  ).data;
  expect(current.revision).toBe(draft.revision + 1);
  expect(current.base_version_id).toBe(current.revision);
  await page.goto("/admin/#settings");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(page.getByLabel("全局请求总时长", { exact: true })).toHaveValue(
    "1200",
  );
});


test("恢复登录时暂时断网保留会话，认证失效清除会话", async ({ page }) => {
  await page.goto("/admin/#models");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(page.locator(".model-design-page")).toBeVisible();
  await page.route("**/api/admin/live/session", route => route.abort());
  await page.reload();
  await expect(page.getByRole("alert")).toContainText("无法连接服务");
  expect(await page.evaluate(() => !!sessionStorage.getItem("prismgate.admin.session"))).toBe(true);
  await page.unroute("**/api/admin/live/session");
  await page.reload();
  await expect(page.locator(".model-design-page")).toBeVisible();
  await page.route("**/api/admin/live/session", route => route.fulfill({ status: 401, contentType: "application/json", body: JSON.stringify({error:{message:"凭证无效"}}) }));
  await page.reload();
  await expect(page.getByRole("alert")).toContainText("凭证无效");
  expect(await page.evaluate(() => sessionStorage.getItem("prismgate.admin.session"))).toBeNull();
  await page.unroute("**/api/admin/live/session");
  await page.reload();
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
});


test("浏览器禁用会话存储时仍可登录和退出", async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(window, "sessionStorage", {
      get() { throw new DOMException("Blocked", "SecurityError"); },
    });
  });
  await page.goto("/admin/");
  await page.getByLabel("管理员 Key").fill(admin);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await expect(page.getByRole("heading", { name: "运行概览", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "退出", exact: true }).click();
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
});

test("后台配置变更请求401同样立即退出并清除会话", async ({ page }) => {
  await page.route("**/api/admin/live/history/pending", route => route.fulfill({
    status: 401, contentType: "application/json",
    body: JSON.stringify({ error: { message: "凭证无效" } }),
  }));
  await page.goto("/admin/#releases");
  await page.getByLabel("管理员 Key").fill(admin);
  const rejected = page.waitForResponse(response =>
    response.url().endsWith("/api/admin/live/history/pending") && response.status() === 401,
  );
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await rejected;
  await expect.poll(() => page.evaluate(() => sessionStorage.length)).toBe(0);
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
  await page.unroute("**/api/admin/live/history/pending");
  await page.reload();
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
});
