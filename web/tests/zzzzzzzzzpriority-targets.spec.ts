import { createServer } from "node:http";
import { test, expect, type APIRequestContext, type Page } from "@playwright/test";
const admin = "foundation-test-admin-" + "a".repeat(32), headers = { Authorization: `Bearer ${admin}` };
async function read(r: APIRequestContext, path = "live/draft") {
  const response = await r.get(`/api/admin/${path}`, { headers });
  expect(response.status()).toBe(200); return (await response.json()).data;
}
async function write(r: APIRequestContext, path: string, data: unknown, method = "POST") {
  const response = await r.fetch(`/api/admin/live/${path}`, { headers, method, data });
  expect(response.status(), await response.text()).toBe(200); return (await response.json()).data;
}
async function setup(r: APIRequestContext, name: string, baseURL: string) {
  let d = await read(r);
  const channels: string[] = [];
  for (let i = 0; i < 2; i++) {
    d = await write(r, "channels", { draft_revision: d.revision, name: `${name}-渠道${i+1}`, adapter: "newapi", base_url: baseURL, enabled: true, protocols: ["openai_chat"], timeouts: {}, error_rules: [] });
    channels.push(d.config.channels.at(-1).id);
    await write(r, "keys/import", { draft_revision: d.revision, channel_id: channels[i], format: "single", content: `priority-local-${name}-${i}` });
    d = await read(r);
  }
  d = await write(r, "models", { draft_revision: d.revision, public_name: name, protocols: ["openai_chat"], channel_strategy: "round_robin", routing_policy: {mode:"legacy"},
    channel_bindings: channels.map((channel_id, i) => ({association_id:"",channel_id,enabled:i===0,weight:1,routing_strategy:"round_robin",routes:(i===0?["target-a","target-b","target-c"]:["other-target"]).map(downstream_name=>({target_route_id:"",downstream_name,weight:1,enabled:true}))})),
    price: {billing_type:"token",input_usd_per_million:"1",output_usd_per_million:"2",cache_read_usd_per_million:null,cache_write_usd_per_million:null,usd_per_request:null,free_confirmed:false} });
  return d.config.models.at(-1);
}
async function login(page: Page, name: string) {
  await page.goto("/admin/#models"); await page.getByLabel("管理员 Key",{exact:true}).fill(admin);
  await page.getByRole("button",{name:"登录",exact:true}).click();
  await page.getByLabel("搜索模型",{exact:true}).fill(name);
  await page.getByRole("button",{name:"编辑",exact:true}).click();
  return page.getByRole("dialog",{name:"编辑模型与报价",exact:true});
}

test("目标优先级：编辑候选与生效拨测、顺序/状态/关联参数持久化及真实切换日志", async ({page,request},info)=>{
  test.setTimeout(60000);
  const seen: {model:string;max_tokens?:number;key:string}[]=[];
  const provider=createServer((req,res)=>{let raw="";req.on("data",b=>raw+=b);req.on("end",()=>{
    const body=JSON.parse(raw); seen.push({...body,key:req.headers.authorization});
    res.setHeader("Content-Type","application/json");
    if(body.model==="target-a"||body.model==="target-b") {res.statusCode=body.model==="target-a"?418:500;res.end('{"error":{"message":"local retry"}}');}
    else res.end(JSON.stringify({model:body.model,choices:[{message:{content:"按优先级真实返回"},finish_reason:"stop"}],usage:{prompt_tokens:2,completion_tokens:3}}));
  })});
  await new Promise<void>(r=>provider.listen(0,"127.0.0.1",r));const address=provider.address();if(!address||typeof address==="string")throw Error("listen");
  try{
    const model=await setup(request,"priority-ui-real",`http://127.0.0.1:${address.port}`), before=await read(request);
    const editor=await login(page,model.public_name), first=editor.getByRole("region",{name:"渠道关联 priority-ui-real-渠道1",exact:true});
    // The association is a section with an accessible name; only the first is changed.
    await first.getByRole("button",{name:"按优先级",exact:true}).click();
    await expect(editor.getByLabel("模型执行模式",{exact:true})).toHaveValue("failover");
    await expect(first.getByLabel("渠道1切换状态码",{exact:true})).toHaveValue("429, 500, 502, 503, 504");
    await expect(first.locator(".target-share").first()).toHaveText("首选");
    await first.getByRole("button",{name:"上移 渠道1目标模型3",exact:true}).click();
    await expect(first.getByLabel("渠道1目标模型2",{exact:true})).toHaveValue("target-c");
    await first.getByRole("button",{name:"下移 渠道1目标模型2",exact:true}).click();
    await first.getByLabel("渠道1切换状态码",{exact:true}).fill("418, 500, 418");
    await first.getByLabel("渠道1移除输出Token上限",{exact:true}).check();
    await expect(editor.getByLabel("渠道2移除输出Token上限",{exact:true})).not.toBeChecked();
    await expect(editor.getByLabel("渠道2切换状态码",{exact:true})).toHaveCount(0);
    await editor.getByLabel("每渠道最多 Key",{exact:true}).fill("1");
    await page.screenshot({path:info.outputPath("priority-editor-desktop.png")});
    // Candidate uses unsaved custom statuses and no max_tokens; source remains unchanged.
    await editor.getByRole("button",{name:"测试本次编辑",exact:true}).click();
    const probe=page.getByRole("dialog",{name:"对外模型测试",exact:true});
    await probe.getByLabel("响应方式",{exact:true}).selectOption("json");
    await probe.getByRole("button",{name:"开始测试",exact:true}).click();
    await expect(probe.locator(".test-answer")).toContainText("按优先级真实返回");
    expect(seen.map(v=>v.model)).toEqual(["target-a","target-b","target-c"]);
    expect(new Set(seen.map(v=>v.key)).size).toBe(1); expect(seen.every(v=>v.max_tokens===undefined)).toBe(true);
    expect(await read(request)).toEqual(before);
    await probe.getByRole("button",{name:"查看请求详情",exact:true}).click();
    const detail=page.getByRole("dialog",{name:"请求详情",exact:true});
    await expect(detail).toContainText("换目标"); await expect(detail).toContainText("原始 HTTP 状态码命中换目标条件");
    await expect(detail).toContainText("target-c");
    await page.screenshot({path:info.outputPath("priority-attempt-log.png")});
    await detail.getByRole("button",{name:"关闭弹窗",exact:true}).click();
    await probe.getByRole("button",{name:"关闭",exact:true}).click();
    await editor.getByRole("button",{name:"保存并生效",exact:true}).click();await expect(editor).not.toBeVisible();
    const after=await read(request), saved=after.config.models.find((m:any)=>m.id===model.id);
    expect(saved.channel_bindings[0].routing_strategy).toBe("priority");
    expect(saved.channel_bindings[0].target_failover_statuses).toEqual([418,500]);
    expect(saved.channel_bindings[0].remove_output_token_limit).toBe(true);
    expect(saved.channel_bindings[0].routes.map((r:any)=>r.target_route_id)).toEqual(model.channel_bindings[0].routes.map((r:any)=>r.target_route_id));
    expect(saved.channel_bindings[1]).toEqual(model.channel_bindings[1]);
    // Current config actually runs the same three attempts.
    seen.length=0;
    await page.getByRole("button",{name:`测试模型 ${model.public_name}`,exact:true}).click();
    await probe.getByLabel("响应方式",{exact:true}).selectOption("json");await probe.getByRole("button",{name:"开始测试",exact:true}).click();
    await expect(probe.locator(".test-answer")).toContainText("按优先级真实返回");expect(seen.map(v=>v.model)).toEqual(["target-a","target-b","target-c"]);
    await probe.getByRole("button",{name:"关闭",exact:true}).click();
    await page.getByRole("button",{name:"编辑",exact:true}).click();
    await expect(first.getByLabel("渠道1切换状态码",{exact:true})).toHaveValue("418, 500");
    await editor.getByRole("button",{name:"路由分配预览",exact:true}).click();
    const preview=page.getByRole("dialog",{name:"路由分配预览",exact:true});
    await expect(preview).toContainText("首选");await expect(preview).toContainText("备选 2");
    expect(await preview.locator(".route-channel-row").first().locator(".route-combined-share").allTextContents()).toEqual(["条件切换","条件切换","条件切换"]);
    await preview.getByRole("button",{name:"关闭",exact:true}).click();
    await page.setViewportSize({width:390,height:844});expect(await editor.evaluate(e=>e.scrollWidth<=e.clientWidth)).toBe(true);
    await first.getByLabel("渠道1切换状态码",{exact:true}).scrollIntoViewIfNeeded();await page.screenshot({path:info.outputPath("priority-editor-mobile.png")});
    await editor.getByRole("button",{name:"取消",exact:true}).click();expect(await read(request)).toEqual(after);
  }finally{await new Promise<void>((resolve,reject)=>provider.close(e=>e?reject(e):resolve()));}
});

test("优先级配置校验、默认/显式空、顺序保存重读、取消与CAS冲突保留",async({page,request},info)=>{
  const model=await setup(request,"priority-ui-form","http://127.0.0.1:1"), before=await read(request);
  const editor=await login(page,model.public_name), first=editor.locator(".binding-card").first();
  await first.getByRole("button",{name:"按优先级",exact:true}).click();
  for(const invalid of ["399,500","600","429.5","oops"]){
    await first.getByLabel("渠道1切换状态码",{exact:true}).fill(invalid);
    await editor.getByRole("button",{name:"保存并生效",exact:true}).click();
    await expect(editor.getByRole("alert")).toContainText("400–599");expect((await read(request)).revision).toBe(before.revision);
  }
  await first.getByRole("button",{name:"恢复默认状态码",exact:true}).click();
  await editor.getByRole("button",{name:"保存并生效",exact:true}).click();await expect(editor).not.toBeVisible();
  let d=await read(request);expect(d.config.models.find((m:any)=>m.id===model.id).channel_bindings[0].target_failover_statuses).toEqual([429,500,502,503,504]);
  await page.getByRole("button",{name:"编辑",exact:true}).click();
  await first.getByLabel("渠道1切换状态码",{exact:true}).fill("");
  await first.getByRole("button",{name:"上移 渠道1目标模型2",exact:true}).click();
  await editor.getByRole("button",{name:"保存并生效",exact:true}).click();await expect(editor).not.toBeVisible();
  d=await read(request);const saved=d.config.models.find((m:any)=>m.id===model.id);
  expect(saved.channel_bindings[0].target_failover_statuses).toEqual([]);
  expect(saved.channel_bindings[0].routes.map((r:any)=>r.target_route_id)).toEqual([model.channel_bindings[0].routes[1].target_route_id,model.channel_bindings[0].routes[0].target_route_id,model.channel_bindings[0].routes[2].target_route_id]);
  await page.getByRole("button",{name:"编辑",exact:true}).click();
  await expect(first.getByLabel("渠道1切换状态码",{exact:true})).toHaveValue("");await expect(first.getByLabel("渠道1目标模型1",{exact:true})).toHaveValue("target-b");
  await editor.getByLabel("模型执行模式",{exact:true}).selectOption("legacy");await expect(editor.getByRole("alert")).toContainText("请先将所有按优先级");await expect(editor.getByLabel("模型执行模式",{exact:true})).toHaveValue("failover");
  await first.getByLabel("渠道1切换状态码",{exact:true}).fill("503");await first.getByLabel("渠道1移除输出Token上限",{exact:true}).check();
  // Real concurrent save advances CAS; stale UI keeps full local inputs.
  const ch=d.config.channels.find((c:any)=>c.id===saved.channel_bindings[0].channel_id);
  await write(request,`channels/${ch.id}`,{draft_revision:d.revision,name:ch.name+"-并发",adapter:ch.adapter,base_url:ch.base_url,enabled:ch.enabled,protocols:ch.protocols,timeouts:ch.timeouts,error_rules:ch.error_rules},"PATCH");
  const concurrent=await read(request);
  await editor.getByRole("button",{name:"保存并生效",exact:true}).click();await expect(editor.getByRole("alert")).toBeVisible();
  await expect(first.getByLabel("渠道1切换状态码",{exact:true})).toHaveValue("503");await expect(first.getByLabel("渠道1移除输出Token上限",{exact:true})).toBeChecked();expect(await read(request)).toEqual(concurrent);
  await page.screenshot({path:info.outputPath("priority-conflict.png")});
  await editor.getByRole("button",{name:"取消",exact:true}).click();expect(await read(request)).toEqual(concurrent);
});
