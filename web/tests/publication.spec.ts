import { test, expect, type APIRequestContext, type Page } from "./isolated-service";
const admin="foundation-test-admin-"+"a".repeat(32),headers={Authorization:`Bearer ${admin}`};
async function draft(request:APIRequestContext){const r=await request.get("/api/admin/live/draft",{headers});expect(r.status()).toBe(200);return (await r.json()).data;}
async function write(request:APIRequestContext,path:string,data:unknown,method="POST"){const r=await request.fetch(`/api/admin/live/${path}`,{headers,method,data});expect(r.status(),await r.text()).toBe(200);return (await r.json()).data;}
async function login(page:Page,section:string){await page.goto(`/admin/#${section}`);await page.getByLabel("管理员 Key",{exact:true}).fill(admin);await page.getByRole("button",{name:"登录",exact:true}).click();await expect(page.getByRole("heading",{name:section==="releases"?"配置变更记录":"系统设置",exact:true}).first()).toBeVisible();}

test("中文变更记录及恢复新版本，停用状态和原始历史保留",async({page,request})=>{
 let d=await draft(request);
 d=await write(request,"channels",{draft_revision:d.revision,name:"history-restore-channel",adapter:"newapi",base_url:"https://example.test",enabled:true,protocols:["openai_chat"],timeouts:{},error_rules:[],header_set:{"User-Agent":"before-agent"}});
 const ch=d.config.channels.at(-1).id;
 const imported=await write(request,"keys/import",{draft_revision:d.revision,channel_id:ch,format:"single",content:"history-key-local-only"});const key=imported.items[0].key_id;d=await draft(request);const source=d.revision;
 const keys=await (await request.get(`/api/admin/live/keys?channel_id=${ch}`,{headers})).json();
 await write(request,"keys/state",{items:[{key_id:key,expected_revision:keys.data.items[0].state_revision}],enabled:false});
 d=await write(request,`channels/${ch}`,{draft_revision:d.revision,name:"history-renamed-channel",adapter:"newapi",base_url:"https://example.test",enabled:true,protocols:["openai_chat"],timeouts:{},error_rules:[],header_set:{"User-Agent":"after-agent"}},"PATCH");
 const changedVersion=d.revision;await login(page,"releases");const latest=page.locator(".release-table tbody tr").first();await expect(latest).toContainText("附加请求头");await latest.getByRole("button",{name:"查看变更",exact:true}).click();const detail=page.getByRole("dialog",{name:`配置变更 · v${changedVersion}`,exact:true});await expect(detail).toContainText("before-agent");await expect(detail).toContainText("after-agent");await expect(detail.locator(".config-preview")).not.toBeVisible();await detail.getByRole("button",{name:"关闭",exact:true}).click();
 const row=page.locator(".release-table tbody tr").filter({hasText:`记录 v${source} `});await row.getByRole("button",{name:"恢复此配置",exact:true}).click();const restore=page.getByRole("dialog",{name:"恢复历史配置",exact:true});await expect(restore).toContainText("Key启停状态不随配置恢复");await restore.getByRole("button",{name:"确认恢复并生效",exact:true}).click();await expect(restore).toHaveCount(0);d=await draft(request);expect(d.revision).toBeGreaterThan(changedVersion);expect(d.config.channels.find((c:any)=>c.id===ch).header_set["User-Agent"]).toBe("before-agent");
 const states=await(await request.get(`/api/admin/live/keys?channel_id=${ch}`,{headers})).json();expect(states.data.items[0].enabled).toBe(false);
 const old=await(await request.get(`/api/admin/live/releases/${changedVersion}`,{headers})).json();expect(old.data.config.channels.find((c:any)=>c.id===ch).header_set["User-Agent"]).toBe("after-agent");
});
test("全局设置保存生效、四分区、409保护与390px操作", async ({
  page,
  request,
}, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page, "settings");
  await expect(
    page.getByText("服务端保护上限：3600秒。", { exact: false }),
  ).toBeVisible();
  const before = await draft(request);
  await page.getByLabel("全局尝试策略", { exact: true }).selectOption("all");
  await page.getByLabel("全局请求总时长", { exact: true }).fill("950");
  await page.getByRole("button", { name: "保存并生效", exact: true }).click();
  await expect(
    page
      .getByText("已保存", { exact: false })
      .filter({ hasText: "配置编辑标识" }),
  ).toBeVisible();
  const saved = await draft(request);
  expect(saved.config.settings.attempt_policy.mode).toBe("all");
  expect(saved.config.settings.timeouts.total_seconds).toBe(950);
  const active = (
    await (await request.get("/api/admin/live/runtime", { headers })).json()
  ).data.active_version_id;
  const live = (
    await (
      await request.get(`/api/admin/live/releases/${active}`, { headers })
    ).json()
  ).data.config;
  expect(live.settings.timeouts.total_seconds).toBe(950);
  expect(saved.base_version_id).toBe(active);
  await page.getByLabel("全局请求总时长", { exact: true }).fill("960");
  const newer = await draft(request);
  const concurrent = await request.patch("/api/admin/live/draft", {
    headers,
    data: {
      draft_revision: newer.revision,
      settings: {
        ...newer.config.settings,
        timeouts: { ...newer.config.settings.timeouts, total_seconds: 951 },
      },
    },
  });
  expect(concurrent.status()).toBe(200);
  expect((await concurrent.json()).data.revision).toBe(newer.revision + 1);
  await page.getByRole("button", { name: "保存并生效", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("输入已保留");
  await expect(page.getByLabel("全局请求总时长", { exact: true })).toHaveValue(
    "960",
  );
  await page.getByRole("button", { name: "放弃修改", exact: true }).click();
  await page.getByRole("button", { name: "刷新", exact: true }).click();
  await page.getByRole("button", { name: "错误处理", exact: true }).click();
  await page.getByRole("tab", { name: "最终错误消息", exact: true }).click();
  await page.getByLabel("错误处理配置范围", { exact: true }).selectOption("");
  await expect(
    page.getByRole("heading", { name: "全局最终错误消息", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "日志与保留", exact: true }).click();
  await expect(
    page.getByText("有界保存请求/响应正文、原始错误和认证头原值", {
      exact: true,
    }),
  ).toBeVisible();
  await page.getByRole("button", { name: "接入与数据库", exact: true }).click();
  await expect(
    page.getByText("启动配置中固定两个上游槽位，与管理员凭证分离", {
      exact: true,
    }),
  ).toBeVisible();
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.screenshot({
    path: info.outputPath("settings-mobile.png"),
    fullPage: true,
    animations: "disabled",
  });
});

test("恢复对话框的409保护保留选择，不覆盖并发保存",async({page,request})=>{
 let before=await draft(request);
 before=await write(request,"draft",{draft_revision:before.revision,settings:{...before.config.settings,timeouts:{...before.config.settings.timeouts,total_seconds:950}}},"PATCH");
 await login(page,"releases");
 // The current row has a disabled restore action; choose a previous record.
 await page.locator(".release-table tbody tr").nth(1).getByRole("button",{name:"恢复此配置",exact:true}).click();const dialog=page.getByRole("dialog",{name:"恢复历史配置",exact:true});
 const next=await write(request,"draft",{draft_revision:before.revision,settings:{...before.config.settings,timeouts:{...before.config.settings.timeouts,total_seconds:952}}},"PATCH");
 await dialog.getByRole("button",{name:"确认恢复并生效",exact:true}).click();await expect(dialog.getByRole("alert")).toContainText("输入已保留");await expect(dialog).toBeVisible();expect((await draft(request)).revision).toBe(next.revision);await dialog.getByRole("button",{name:"取消",exact:true}).click();
});
