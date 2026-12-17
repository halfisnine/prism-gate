import {test,expect,type APIRequestContext,type Page} from './isolated-service';
import {createServer,type Server} from 'node:http';
const key='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${key}`};
async function live(r:APIRequestContext){return(await(await r.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(r:APIRequestContext,path:string,data:unknown,method='POST'){const res=await r.fetch('/api/admin/live/'+path,{headers,data,method});expect(res.status(),await res.text()).toBe(200);return(await res.json()).data;}
async function provider(){let fail=false,calls=0,details=0;const requests:{url:string;cookie:string}[]=[];const srv=createServer((req,res)=>{calls++;requests.push({url:req.url!,cookie:req.headers.cookie??''});res.setHeader('Content-Type','application/json');if(fail){res.writeHead(401);res.end('{"private":"never-forward-this"}');return;}const url=new URL(req.url!,'http://localhost');if(url.pathname==='/api/perf-metrics'){details++;res.end(JSON.stringify({success:true,data:{model_name:url.searchParams.get('model'),groups:[{group:'default',success_rate:96,avg_ttft_ms:0,series:[{ts:1797300000,success_rate:0,avg_latency_ms:1000,avg_tps:20}]}]}}));return;}res.end(JSON.stringify({success:true,data:{models:[{model_name:'native',success_rate:98.5,avg_latency_ms:1234,avg_tps:45,recent_success_rates:[90,0,99]},{model_name:'[测试]native',success_rate:0},...Array.from({length:32},(_,i)=>({model_name:'long-model-name-'+i+'-abcdefghijklmnopqrstuvwxyz0123456789'}))]}}));});await new Promise<void>(resolve=>srv.listen(0,'127.0.0.1',resolve));const address=srv.address();if(!address||typeof address==='string')throw Error('provider port');return{url:`http://127.0.0.1:${address.port}`,fail:(value=true)=>{fail=value;},requests:()=>requests,calls:()=>calls,details:()=>details,close:()=>new Promise<void>((resolve,reject)=>srv.close(e=>e?reject(e):resolve()))};}
async function setup(r:APIRequestContext,url:string,configured=false){let d=await live(r);d=await write(r,'channels',{draft_revision:d.revision,name:'质量测试渠道',adapter:'newapi',base_url:url,enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels[0];if(configured)d=await write(r,`channels/${ch.id}/quality-source`,{draft_revision:d.revision,source:{enabled:true,format:'newapi_perf',url:url+'/api/perf-metrics/summary',hours:24,auth:'none'}},'PUT');return{ch,d};}
async function login(p:Page,hash='channels'){await p.goto('/admin/#'+hash);await p.getByLabel('管理员 Key').fill(key);await p.getByRole('button',{name:'登录',exact:true}).click();}
async function open(p:Page){await p.getByRole('button',{name:'渠道设置',exact:true}).click();const editor=p.getByRole('dialog',{name:'渠道配置与凭据池',exact:true});await editor.getByRole('button',{name:'渠道质量',exact:true}).click();return {editor,panel:editor.getByRole('region',{name:'渠道质量设置',exact:true})};}

test('质量Tab无修改关闭无提示；测试不写入，保存刷新、范围、分页、失败保留和按需分组',async({page,request},info)=>{
 const p=await provider();try{
 const {ch}=await setup(request,p.url);await login(page);let {editor,panel}=await open(page);const before=await live(request),dialogs:string[]=[];page.on('dialog',async d=>{dialogs.push(d.message());await d.dismiss();});
 await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();await expect(editor).toBeHidden();expect(dialogs).toEqual([]);
 ({editor,panel}=await open(page));await panel.getByLabel('启用渠道质量',{exact:true}).check();await panel.getByRole('button',{name:'测试获取',exact:true}).click();await expect(panel.getByRole('status')).toContainText('测试结果');expect(await live(request)).toEqual(before);expect(p.details()).toBe(0);
 await panel.getByRole('button',{name:'保存质量设置并生效',exact:true}).click();await expect(panel.getByRole('status')).toContainText('已保存并生效');const saved=await live(request);expect(saved.revision).toBeGreaterThan(before.revision);expect(saved.config.channels[0].quality_source.auth).toBe('none');
 await panel.getByRole('button',{name:'刷新质量',exact:true}).click();await expect(panel.getByRole('status')).toContainText('质量数据已更新');expect(await live(request)).toEqual(saved);const table=panel.getByRole('table',{name:'供应商模型质量'});await expect(table.getByRole('row').filter({hasText:'native'}).first()).toContainText('98.5%');await expect(table.getByRole('row').filter({hasText:'[测试]native'})).toContainText('0%');
 await panel.getByRole('button',{name:'下一页',exact:true}).click();await expect(panel.locator('.quality-pagination')).toContainText('2 / 2');await panel.getByRole('button',{name:'上一页',exact:true}).click();
 await panel.getByLabel('筛选质量模型',{exact:true}).fill('native');await panel.getByRole('button',{name:'查看质量 native',exact:true}).click();const details=panel.getByLabel('native质量明细',{exact:true});await expect(details).toContainText('96%');expect(p.details()).toBe(1);
 await details.getByRole('button',{name:'查看历史统计',exact:true}).click();await details.getByLabel('历史统计分组',{exact:true}).selectOption('default');await expect(details.locator('.quality-history')).toContainText('0%');
 await panel.getByRole('button',{name:'查看质量 native',exact:true}).click();
 await panel.getByLabel('筛选质量模型',{exact:true}).fill('');
 for(const width of [1440,390]){await page.setViewportSize({width,height:1000});await expect(table).toBeVisible();expect(await table.locator('tr:not(.quality-expanded) td').evaluateAll(cells=>cells.every(c=>getComputedStyle(c).whiteSpace==='nowrap'))).toBe(true);expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);await page.screenshot({path:info.outputPath(`quality-${width}.png`)});}
 await page.setViewportSize({width:1440,height:1000});p.fail();await panel.getByRole('button',{name:'刷新质量',exact:true}).click();await expect(panel.getByRole('alert')).toContainText('保留上次成功数据');await expect(table).toContainText('98.5%');expect(await panel.innerText()).not.toContain('never-forward-this');
 await panel.getByLabel('质量统计范围',{exact:true}).selectOption('1');await expect(table).toContainText('暂无质量数据');await panel.getByLabel('质量统计范围',{exact:true}).selectOption('24');await expect(table).toContainText('98.5%');
 await editor.getByRole('button',{name:'基本配置',exact:true}).click();await editor.getByRole('button',{name:'取消',exact:true}).click();await expect(editor).toBeHidden();expect(dialogs).toEqual([]);expect(await live(request)).toEqual(saved);
 }finally{await p.close();}
});

test('质量配置409和失败保留输入；关闭保护覆盖其他Tab，保存后重开可重读',async({page,request})=>{
 const p=await provider();try{
 const {ch}=await setup(request,p.url,true);await login(page);const {editor,panel}=await open(page);await panel.locator('summary').click();const url=panel.getByLabel('质量统计接口',{exact:true});await url.fill(p.url+'/other/api/perf-metrics/summary');
 await page.route(`**/channels/${ch.id}/quality-source`,route=>route.fulfill({status:409,contentType:'application/json',body:JSON.stringify({error:{code:'revision_conflict',message:'版本冲突测试'}})}));
 await panel.getByRole('button',{name:'保存质量设置并生效',exact:true}).click();await expect(panel.getByRole('alert')).toContainText('版本冲突测试');await expect(url).toHaveValue(p.url+'/other/api/perf-metrics/summary');
 const prompts:string[]=[];page.on('dialog',async d=>{prompts.push(d.message());await d.dismiss();});await panel.getByRole('button',{name:'关闭',exact:true}).click();await expect(editor).toBeVisible();expect(prompts).toHaveLength(1);await editor.getByRole('button',{name:'基本配置',exact:true}).click();await editor.getByRole('button',{name:'取消',exact:true}).click();await expect(editor).toBeVisible();expect(prompts).toHaveLength(2);await expect(editor.getByRole('button',{name:'保存并生效',exact:true})).toBeDisabled();
 await editor.getByRole('button',{name:'渠道质量',exact:true}).click();await url.fill(p.url+'/api/perf-metrics/summary');await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();await expect(editor).toBeHidden();expect(prompts).toHaveLength(2);
 const again=await open(page);await again.panel.locator('summary').click();await expect(again.panel.getByLabel('质量统计接口',{exact:true})).toHaveValue(p.url+'/api/perf-metrics/summary');
 }finally{await p.close();}
});

test('目标映射按渠道和完整模型名显示质量；只读详情不会改变路由或报价',async({page,request})=>{
 const p=await provider();try{
 const {ch,d}=await setup(request,p.url,true);await write(request,`channels/${ch.id}/quality-snapshots`,{draft_revision:d.revision});let next=await live(request);
 next=await write(request,'models',{draft_revision:next.revision,public_name:'quality-public',channel_id:ch.id,routes:[{target_route_id:'',downstream_name:'native',enabled:true,weight:1},{target_route_id:'',downstream_name:'[测试]native',enabled:true,weight:1},{target_route_id:'',downstream_name:'absent',enabled:true,weight:1}],protocols:['openai_chat'],routing_strategy:'round_robin'});
 const before=await live(request),calls=p.calls();await login(page,'models');await page.locator('.model-summary-table tbody tr').filter({hasText:'quality-public'}).getByRole('button',{name:'编辑',exact:true}).click();const editor=page.locator('.model-composer-dialog');await expect(editor.locator('.target-quality').first()).toContainText('98.5%');await expect(editor.locator('.target-quality').nth(1)).toContainText('0%');await expect(editor.locator('.target-quality').nth(2)).toContainText('暂无数据');expect(p.calls()).toBe(calls);
 await page.setViewportSize({width:390,height:1000});expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
 await editor.getByRole('button',{name:'查看目标质量 native',exact:true}).click();const detail=page.getByRole('dialog',{name:'供应商质量 · native',exact:true});await expect(detail).toContainText('96%');await detail.getByRole('button',{name:'关闭质量详情',exact:true}).click();await editor.getByRole('button',{name:'取消',exact:true}).click();expect(await live(request)).toEqual(before);
 }finally{await p.close();}
});

test('来源认证校验可理解；独立请求头保存不回显，网络失败保留输入并可重试',async({page,request})=>{
 const p=await provider();try{
 const {ch}=await setup(request,p.url);await login(page);let {editor,panel}=await open(page);await panel.getByLabel('启用渠道质量',{exact:true}).check();await panel.locator('summary').click();await panel.getByLabel('质量认证方式',{exact:true}).selectOption('pricing');await panel.getByRole('button',{name:'保存质量设置并生效',exact:true}).click();await expect(panel.getByRole('alert')).toContainText('无法复用认证');
 await panel.getByLabel('质量认证方式',{exact:true}).selectOption('custom');const input=panel.getByLabel('质量独立请求头',{exact:true});await input.fill('Cookie: fake-ui-quality-cookie\nNew-Api-User: 123');
 await page.route(`**/channels/${ch.id}/quality-source`,route=>route.abort('failed'));await panel.getByRole('button',{name:'保存质量设置并生效',exact:true}).click();await expect(panel.getByRole('alert')).toContainText('保存结果暂未确认');await expect(input).toHaveValue('Cookie: fake-ui-quality-cookie\nNew-Api-User: 123');
 await page.unroute(`**/channels/${ch.id}/quality-source`);await panel.getByRole('button',{name:'保存质量设置并生效',exact:true}).click();await expect(panel.getByRole('status')).toContainText('已保存并生效');await expect(input).toHaveValue('');const saved=await live(request);expect(saved.config.channels[0].quality_source.header_names).toEqual(['Cookie','New-Api-User']);expect(JSON.stringify(saved)).not.toContain('fake-ui-quality-cookie');
 await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();({editor,panel}=await open(page));await panel.locator('summary').click();await expect(panel.getByLabel('质量认证方式',{exact:true})).toHaveValue('custom');await expect(panel.getByLabel('质量独立请求头',{exact:true})).toHaveValue('');await panel.getByLabel('清除质量原有请求头',{exact:true}).check();await panel.getByRole('button',{name:'保存质量设置并生效',exact:true}).click();await expect(panel.getByRole('status')).toContainText('已保存并生效');expect((await live(request)).config.channels[0].quality_source.header_names??[]).toEqual([]);
 }finally{await p.close();}
});


test('未保存测试结果可查看详情，使用同次来源认证；修改来源提示重测，失败可重试且全程只读',async({page,request},info)=>{
 const a=await provider(),b=await provider();try{
 const {ch}=await setup(request,a.url);const before=await live(request);await login(page);const {panel}=await open(page);
 await page.setViewportSize({width:913,height:901});
 await panel.getByLabel('启用渠道质量',{exact:true}).check();await panel.locator('summary').click();
 const url=panel.getByLabel('质量统计接口',{exact:true});await url.fill(b.url+'/api/perf-metrics/summary');
 await panel.getByLabel('质量认证方式',{exact:true}).selectOption('custom');const headers=panel.getByLabel('质量独立请求头',{exact:true});await headers.fill('Cookie: fake-tested-quality-session');
 await panel.getByRole('button',{name:'测试获取',exact:true}).click();await expect(panel.getByRole('status')).toContainText('测试结果');
 const view=panel.getByRole('button',{name:'查看质量 native',exact:true});await expect(view).toBeEnabled();
 const response=page.waitForResponse(r=>r.url().endsWith(`/channels/${ch.id}/quality-detail/test`));await view.click();expect((await response).status()).toBe(200);
 const detail=panel.getByLabel('native质量明细',{exact:true});await expect(detail).toContainText('96%');await expect(detail).toContainText('测试结果');
 expect(a.calls()).toBe(0);expect(b.details()).toBe(1);expect(b.requests().every(r=>r.cookie==='fake-tested-quality-session')).toBe(true);expect(await live(request)).toEqual(before);
 await page.screenshot({path:info.outputPath('unsaved-quality-detail-913.png')});await view.click();
 await url.fill(a.url+'/api/perf-metrics/summary');await expect(view).toBeDisabled();await expect(panel.getByRole('status').filter({hasText:'来源设置已变更'})).toBeVisible();await url.fill(b.url+'/api/perf-metrics/summary');await expect(view).toBeEnabled();
 await headers.fill('Cookie: fake-updated-quality-session');await expect(view).toBeDisabled();await panel.getByRole('button',{name:'测试获取',exact:true}).click();await expect(view).toBeEnabled();
 b.fail();await view.click();await expect(detail).toContainText('HTTP 401');expect(await detail.innerText()).not.toContain('never-forward-this');b.fail(false);await detail.getByRole('button',{name:'重试明细',exact:true}).click();await expect(detail).toContainText('96%');expect(b.requests().at(-1)?.cookie).toBe('fake-updated-quality-session');
 expect(await live(request)).toEqual(before);
 }finally{await a.close();await b.close();}
});
