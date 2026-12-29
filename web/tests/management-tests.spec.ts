import { test, expect, type APIRequestContext } from "./isolated-service";
import { createServer } from "node:http";
const admin = "foundation-test-admin-" + "a".repeat(32), headers = { Authorization: `Bearer ${admin}` };
async function read(r: APIRequestContext, path: string) { const response = await r.get(`/api/admin/live/${path}`, { headers }); expect(response.status()).toBe(200); return (await response.json()).data; }
async function write(r: APIRequestContext, path: string, data: unknown, method = "POST") { const response = await r.fetch(`/api/admin/live/${path}`, { method, headers, data }); expect(response.status()).toBe(200); return (await response.json()).data; }
test("渠道与已发布模型真实文本测试、成功日志和来源隔离、390px", async ({ page, request }, info) => {
    test.setTimeout(60000);
    const seen: {
        model: string;
        prompt: string;
        maximum: number;
    }[] = [];
    const server = createServer((req, res) => { if (req.method === "GET") { res.setHeader("Content-Type", "application/json"); res.end('{"data":[]}'); return; } let body = ""; req.on("data", c => body += c); req.on("end", () => { const data = JSON.parse(body); seen.push({ model: data.model, prompt: data.messages[0].content, maximum: data.max_tokens }); res.setHeader("Content-Type", "application/json"); res.end(JSON.stringify({ choices: [{ message: { content: "真实测试回答 <script>window.bad=1</script>" }, finish_reason: "stop" }], usage: { prompt_tokens: 8, completion_tokens: 5 } })); }); });
    await new Promise<void>(r => server.listen(0, "127.0.0.1", r));
    const address = server.address();
    if (!address || typeof address === "string")
        throw Error("listen");
    try {
        let d = await read(request, "draft"), runtime = await read(request, "runtime");

        d = await write(request, "channels", { draft_revision: d.revision, name: "管理测试渠道", adapter: "newapi", base_url: `http://127.0.0.1:${address.port}`, enabled: true, protocols: ["openai_chat"], timeouts: {}, error_rules: [] });
        const ch = d.config.channels.at(-1).id;
        await write(request, "keys/import", { draft_revision: d.revision, channel_id: ch, format: "single", content: "management-ui-fixture-key", name: "管理测试凭证" });
        d = await read(request, "draft");
        d = await write(request, "models", { draft_revision: d.revision, public_name: "management-ui-model", channel_id: ch, protocols: ["openai_chat"], routing_strategy: "round_robin", routes: [{ target_route_id: "", downstream_name: "published-target", enabled: true, weight: 1 }], price: { billing_type: "token", input_usd_per_million: "1", output_usd_per_million: "2", cache_read_usd_per_million: null, cache_write_usd_per_million: null, usd_per_request: null, free_confirmed: false } });
        const model = d.config.models.at(-1);

        const draftBefore = await read(request, "draft"), keysBefore = await read(request, `keys?channel_id=${ch}`), overviewBefore = await read(request, "overview"), logsBefore=await read(request,"logs?source=all");
        await page.goto("/admin/#channels");
        await page.getByLabel("管理员 Key", { exact: true }).fill(admin);
        await page.getByRole("button", { name: "登录", exact: true }).click();
        await page.getByRole("button", { name: "测试渠道 管理测试渠道", exact: true }).click();
        const choice = page.getByRole("dialog", { name: "选择拨测 Key", exact: true });
        await choice.locator(".target-probe-key").first().click();
        const probe = page.getByRole("dialog", { name: "Key 拨测", exact: true });
    await probe.getByLabel("响应方式", { exact: true }).selectOption("json");
        await probe.getByLabel("拨测下游模型", { exact: true }).fill("manual-target"); await probe.getByLabel("响应方式", {exact:true}).selectOption("json");
        await probe.getByLabel("测试内容", { exact: true }).fill("渠道测试输入");
        await probe.getByLabel("最大输出 Token", { exact: true }).fill("24");
        expect(seen.length).toBe(0);
        await probe.getByRole("button", { name: "开始拨测", exact: true }).click();
        await expect(probe.locator(".test-answer")).toContainText("真实测试回答");
        await expect(probe.getByLabel("拨测结果")).toContainText("8 / 5");
        expect(await page.evaluate(() => Reflect.get(window, "bad"))).toBeUndefined();
        expect(seen[0]).toEqual({ model: "manual-target", prompt: "渠道测试输入", maximum: 24 });
        await probe.getByRole("button", { name: "查看请求详情", exact: true }).click();
        const detail = page.getByRole("dialog", { name: "请求详情", exact: true });
        await expect(detail).toContainText("请求来源：渠道测试");
        await expect(detail).not.toContainText("配置 v0");
        await expect(detail).toContainText("测试原始报文");
        await expect(detail.locator(".log-code").last()).toContainText("真实测试回答");
        await detail.getByRole("button", { name: "关闭弹窗", exact: true }).click();
        await probe.getByRole("button", { name: "关闭", exact: true }).click();
        await choice.getByRole("button", { name: "取消", exact: true }).click();
        expect(await read(request, "draft")).toEqual(draftBefore);
        expect(await read(request, `keys?channel_id=${ch}`)).toEqual(keysBefore);
        await page.getByRole("link", { name: "模型与报价", exact: true }).click();
        await page.getByLabel("搜索模型", { exact: true }).fill(model.public_name);
        await page.getByRole("button", { name: `测试模型 ${model.public_name}`, exact: true }).click();
        const modelTest = page.getByRole("dialog", { name: "对外模型测试", exact: true });
    await modelTest.getByLabel("响应方式", { exact: true }).selectOption("json");
        await expect(modelTest).toContainText("当前生效配置");
        await modelTest.getByLabel("测试内容", { exact: true }).fill("模型测试输入");
        await modelTest.getByRole("button", { name: "开始测试", exact: true }).click();
        await expect(modelTest.locator(".test-answer")).toContainText("真实测试回答");
        expect(seen[1]).toEqual({ model: "published-target", prompt: "模型测试输入", maximum: 64 });
        await page.screenshot({ path: info.outputPath("model-test-desktop.png") });
        await page.setViewportSize({ width: 390, height: 844 });
        expect(await modelTest.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
        await page.screenshot({ path: info.outputPath("model-test-mobile.png") });
        await modelTest.getByRole("button", { name: "查看请求详情", exact: true }).click();
        await expect(detail).toContainText("请求来源：模型测试");
        await detail.getByRole("button", { name: "关闭弹窗", exact: true }).click();
        await modelTest.getByRole("button", { name: "关闭", exact: true }).click();
        await page.setViewportSize({ width: 1440, height: 1000 });
        await page.getByRole("link", { name: "请求日志", exact: true }).click();
        await page.getByLabel("日志渠道", {exact:true}).selectOption(ch);
        await page.getByRole("button",{name:"筛选",exact:true}).click();
        const source = page.getByLabel("请求来源", { exact: true });
        await expect(source).toHaveValue("all");
        await expect(page.locator(".request-row")).toHaveCount(2);
        await source.selectOption("business");
        await expect(page.locator(".request-row").filter({ hasText: "management-ui-model" })).toHaveCount(0);
        await expect(page.locator(".request-row")).toHaveCount(0);
        await source.selectOption("management");
        await expect(page.locator(".request-row")).toHaveCount(2);
        await expect(page.locator(".request-row").filter({ hasText: "渠道测试" })).toHaveCount(1);
        await expect(page.locator(".request-row").filter({ hasText: "模型测试" })).toHaveCount(1);
        await source.selectOption("channel_test");
        await expect(page.locator(".request-row")).toHaveCount(1);
        await expect(page.locator(".request-row")).toContainText("渠道测试");
        await source.selectOption("model_test");
        await expect(page.locator(".request-row")).toHaveCount(1);
        await expect(page.locator(".request-row")).toContainText("模型测试");
        await page.getByRole("button", { name: "重置筛选", exact: true }).click();
        await expect(source).toHaveValue("all");
        await expect(page.locator(".request-row")).toHaveCount(logsBefore.items.length+2);
        for (const width of [1440, 1600, 2048]) {
            await page.setViewportSize({ width, height: 1000 });
            await expect(page.getByLabel("日志请求 ID", { exact: true })).toBeVisible();
            await expect(page.getByLabel("Silvermoon 请求 ID", { exact: true })).toBeVisible();
            const controls = await page.locator(".log-filters input, .log-filters select, .log-filter-actions button").evaluateAll(els => els.map(el => {
                const box = el.getBoundingClientRect();
                return { top: box.top, bottom: box.bottom, width: box.width, noWrap: getComputedStyle(el).whiteSpace === "nowrap" };
            }));
            expect(controls).toHaveLength(12);
            // Wide screens use one row; narrower desktops wrap into aligned
            // rows with the time range and actions kept together.
            const rows = new Map<number, typeof controls>();
            for (const control of controls) {
                const top = Math.round(control.top);
                rows.set(top, [...(rows.get(top) || []), control]);
            }
            expect(rows.size).toBe(width >= 1600 ? 1 : 3);
            for (const row of rows.values()) {
                expect(Math.max(...row.map(c => c.bottom)) - Math.min(...row.map(c => c.bottom))).toBeLessThanOrEqual(1);
            }
            const timeAndActions = controls.slice(-4);
            expect(Math.max(...timeAndActions.map(c => c.bottom)) - Math.min(...timeAndActions.map(c => c.bottom))).toBeLessThanOrEqual(1);
            expect(controls.slice(-2).every(c => c.noWrap && c.width >= 40)).toBe(true);
            expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
            await page.screenshot({ path: info.outputPath(`logs-filters-${width}.png`) });
        }
        await page.setViewportSize({ width: 390, height: 844 });
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
        await expect(source).toBeVisible();
        await page.screenshot({ path: info.outputPath("logs-filters-mobile.png") });
        const overviewAfter = await read(request, "overview");
        expect(overviewAfter.totals).toEqual(overviewBefore.totals);
        expect(await read(request, "draft")).toEqual(draftBefore);
        expect(seen.length).toBe(2);
    }
    finally {
        await new Promise<void>((r, j) => server.close(e => e ? j(e) : r()));
    }
});

test("当前生效模型测试、版本冲突与历史隔离", async ({page,request},info) => {
    let calls=0,lastModel="";
    const server=createServer((req,res)=>{let body="";req.on("data",c=>body+=c);req.on("end",()=>{calls++;lastModel=JSON.parse(body).model;res.setHeader("Content-Type","application/json");res.end(JSON.stringify({choices:[{message:{content:"草稿实际回答"},finish_reason:"stop"}],usage:{prompt_tokens:3,completion_tokens:2}}));});});
    await new Promise<void>(r=>server.listen(0,"127.0.0.1",r));const address=server.address();if(!address||typeof address==="string")throw Error("listen");
    try {
        let d=await read(request,"draft"),runtime=await read(request,"runtime");

        d=await write(request,"channels",{draft_revision:d.revision,name:"草稿测试渠道",adapter:"newapi",base_url:`http://127.0.0.1:${address.port}`,enabled:true,protocols:["openai_chat"],timeouts:{},error_rules:[]});
        const ch=d.config.channels.at(-1).id;
        await write(request,"keys/import",{draft_revision:d.revision,channel_id:ch,format:"single",content:"draft-ui-fixture-key",name:"草稿凭证"});d=await read(request,"draft");
        d=await write(request,"models",{draft_revision:d.revision,public_name:"draft-ui-only-model",channel_id:ch,protocols:["openai_chat"],routing_strategy:"round_robin",routes:[{target_route_id:"",downstream_name:"saved-draft-target",enabled:true,weight:1}],price:{billing_type:"token",input_usd_per_million:"1",output_usd_per_million:"2",cache_read_usd_per_million:null,cache_write_usd_per_million:null,usd_per_request:null,free_confirmed:false}});
        const m=d.config.models.at(-1);
        await page.goto("/admin/#models");await page.getByLabel("管理员 Key",{exact:true}).fill(admin);await page.getByRole("button",{name:"登录",exact:true}).click();
        await page.getByLabel("搜索模型",{exact:true}).fill(m.public_name);
        const open=()=>page.getByRole("button",{name:`测试模型 ${m.public_name}`,exact:true}).click();await open();
        const modal=page.getByRole("dialog",{name:"对外模型测试",exact:true});
    await modal.getByLabel("响应方式", { exact: true }).selectOption("json");await expect(modal).toContainText(`当前生效配置 v${d.revision}`);
        // Simulate another administrator saving after this modal loaded.
        d=await write(request,"draft",{draft_revision:d.revision,settings:{...d.config.settings,timeouts:{...d.config.settings.timeouts,total_seconds:d.config.settings.timeouts.total_seconds+1}}},"PATCH");
        await modal.getByRole("button",{name:"开始测试",exact:true}).click();await expect(modal).toContainText("所选配置已变化");expect(calls).toBe(0);
        await modal.getByRole("button",{name:"关闭",exact:true}).click();await open();await expect(modal).toContainText(`当前生效配置 v${d.revision}`);
        await modal.getByLabel("响应方式",{exact:true}).selectOption("json");await modal.getByRole("button",{name:"开始测试",exact:true}).click();await expect(modal.locator(".test-answer")).toContainText("草稿实际回答");expect(lastModel).toBe("saved-draft-target");expect(calls).toBe(1);
        await expect(modal.getByLabel("拨测结果")).toContainText(`生效配置 v${d.revision}`);await expect(modal).toContainText("明确欠费会停用");
        await modal.getByRole("button",{name:"查看请求详情",exact:true}).click();const detail=page.getByRole("dialog",{name:"请求详情",exact:true});await expect(detail).toContainText(`生效配置 v${d.revision}`);await expect(detail).not.toContainText("配置 v0");await detail.getByRole("button",{name:"关闭弹窗",exact:true}).click();
        for(const width of [1440,390]){await page.setViewportSize({width,height:width===390?844:1000});expect(await modal.evaluate(el=>el.scrollWidth<=el.clientWidth)).toBe(true);await page.screenshot({path:info.outputPath(`draft-model-${width}.png`)});}
        expect((await read(request,"runtime")).active_version_id).toBe(d.revision);expect(await read(request,"draft")).toEqual(d);
    }finally{await new Promise<void>((r,j)=>server.close(e=>e?j(e):r()));}
});
