import {test,expect,type APIRequestContext,type Page} from './isolated-service';
import {quoteSources} from './pricing-source-helpers';
import {createServer} from 'node:http';
const admin='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${admin}`};
async function live(r:APIRequestContext){return (await(await r.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(r:APIRequestContext,path:string,data:unknown,method='POST'){const res=await r.fetch('/api/admin/live/'+path,{headers,data,method});expect(res.status(),await res.text()).toBe(200);return (await res.json()).data;}
const source=(amount=3)=>JSON.stringify({success:true,group_ratio:{default:1},data:[{model_name:'token',quota_type:0,model_ratio:1,completion_ratio:2,cache_ratio:0,enable_groups:['default']},{model_name:'request',quota_type:1,model_price:amount,enable_groups:['default']},{model_name:'complex',billing_mode:'tiered_expr',billing_expr:'tier("a",p*1)+tier("b",p*2)',enable_groups:['default']}]});
async function setup(r:APIRequestContext,name='流程渠道',remote?:string){let d=await live(r);d=await write(r,'channels',{draft_revision:d.revision,name,adapter:'newapi',base_url:remote||'https://example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels.at(-1).id;d=await write(r,`channels/${ch}/pricing-source`,{draft_revision:d.revision,source:{mode:remote?'remote':'import',...(remote?{url:remote+'/api/pricing'}:{}),group:'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');if(!remote)await write(r,`channels/${ch}/pricing-snapshots`,{draft_revision:d.revision,content:source()});return {d,ch};}
async function login(p:Page,section='channels'){await p.goto('/admin/#'+section);await p.getByLabel('管理员 Key').fill(admin);await p.getByRole('button',{name:'登录',exact:true}).click();}
async function open(p:Page,name='流程渠道'){await p.getByRole('button',{name:'批量映射 '+name,exact:true}).click();return p.getByRole('dialog',{name:'批量映射定价',exact:true});}
async function add(modal:any,names:string){await modal.getByText('手工输入目标模型（尚未验证调用权限）',{exact:true}).click();await modal.getByLabel('批量目标模型',{exact:true}).fill(names);await modal.getByRole('button',{name:'添加手工目标',exact:true}).click();await modal.getByText('手工输入目标模型（尚未验证调用权限）',{exact:true}).click();}
test('原名直接保存：自动选中、默认不定价、主表紧凑且查看来源不改配置',async({page,request},info)=>{
 const {d}=await setup(request);await login(page);const modal=await open(page);await add(modal,'token\nrequest');
 await expect(modal.getByLabel('选择批量模型1',{exact:true})).toBeChecked();await expect(modal.getByLabel('批量对外名字1',{exact:true})).toHaveValue('token');
 await expect(modal.getByRole('columnheader')).toHaveText(['选择 / 目标原名','对外模型名称','处理方式','上游支持协议','报价来源','目标来源价','当前正式价','倍率','本次报价','状态','操作']);
 await expect(modal.locator('.batch-source-price').first()).toContainText('缓存读');expect(await live(request)).toEqual(d);
 for(const width of [1440,390]){
  await page.setViewportSize({width,height:844});
  expect(await modal.locator('.batch-mapping-table tbody td').evaluateAll(es=>es.every(e=>getComputedStyle(e).whiteSpace==='nowrap'))).toBe(true);
  const heights=await modal.locator('.batch-price-toolbar > button').evaluateAll(es=>es.map(e=>e.getBoundingClientRect().height));
  expect(new Set(heights).size).toBe(1);expect(heights[0]).toBeLessThanOrEqual(32);
  for(const row of await modal.locator('.batch-row').all()){
   const centers=await row.locator('.batch-billing-cell > select, .batch-amount input:not([type="checkbox"]), .batch-inline-price-fields > small, section.batch-price-editor > button').evaluateAll(es=>es.map(e=>{const r=e.getBoundingClientRect();return (r.top+r.bottom)/2;}));
   expect(Math.max(...centers)-Math.min(...centers)).toBeLessThanOrEqual(1);
  }
  await modal.locator('.batch-row').last().locator('.batch-write-price-cell').scrollIntoViewIfNeeded();
  await page.screenshot({path:info.outputPath(`main-flow-${width}.png`),fullPage:true,animations:'disabled'});
 }
 await expect(modal.getByLabel('保存摘要',{exact:true})).toContainText('新建2组');await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);
 const saved=await live(request);expect(saved.config.models.map((m:any)=>m.public_name)).toEqual(['token','request']);expect(saved.config.prices).toHaveLength(0);expect(saved.config.models.every((m:any)=>!m.reference_pricing)).toBe(true);
});
test('混合计费生成、复杂价手填与跳过：每组独立计费，覆盖取消及唯一报价',async({page,request})=>{
 const {d}=await setup(request);await login(page);const modal=await open(page);await add(modal,'token\nrequest\ncomplex\nskipped');await modal.getByLabel('批量同名处理4',{exact:true}).selectOption('skip');
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByRole('status').filter({hasText:'已生成2个模型组'})).toBeVisible();
 const token=modal.locator('.batch-row').nth(0),req=modal.locator('.batch-row').nth(1),complex=modal.locator('.batch-row').nth(2);
 await expect(token.getByLabel('正式计费方式',{exact:true})).toHaveValue('token');await expect(token.getByLabel('输入正式报价',{exact:true})).toHaveValue('2');await expect(token.getByLabel('缓存读正式报价',{exact:true})).toHaveValue('0');await expect(req.getByLabel('按次正式报价',{exact:true})).toHaveValue('3');
 await req.getByLabel('按次正式报价',{exact:true}).fill('8');page.once('dialog',x=>x.dismiss());await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(req.getByLabel('按次正式报价',{exact:true})).toHaveValue('8');
 await complex.getByLabel('按次正式报价',{exact:true}).fill('9');expect(await live(request)).toEqual(d);
 await expect(modal.getByLabel('保存摘要',{exact:true})).toContainText('更新报价3组 · 跳过1行');await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);
 const saved=await live(request);expect(saved.config.models).toHaveLength(3);expect(saved.config.prices).toHaveLength(3);const t=saved.config.models.find((m:any)=>m.public_name==='token');expect(saved.config.prices.find((p:any)=>p.model_id===t.id).input_usd_per_million).toBe('2');expect(t.reference_pricing.targets[0].weight).toBe('1');expect(t.reference_pricing.billing_type).toBe('token');
});
test('多目标需选择参与：同名归组只存一份报价，保留各目标路由身份',async({page,request})=>{
 await setup(request);await login(page);const modal=await open(page);await add(modal,'token\nrequest');await modal.getByLabel('批量对外名字1',{exact:true}).fill('shared');await modal.getByLabel('批量对外名字2',{exact:true}).fill('shared');
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.locator('.batch-operation-feedback')).toContainText('未选择报价来源');await expect(modal.locator('.batch-row input[aria-label^=目标参与参考]')).toHaveCount(0);
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.locator('.batch-operation-feedback')).toContainText('未选择报价来源');await expect(modal.locator('.batch-price-editor section')).toHaveCount(1);
 await modal.locator('.batch-group-container > summary').click();const group=modal.locator('.batch-model-groups details').first();await group.locator('summary').click();await group.getByLabel('模型参考类型 shared',{exact:true}).selectOption('token');await group.getByRole('checkbox').first().check();await group.getByRole('textbox').last().fill('0');
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.locator('.batch-row').first().getByLabel('输入正式报价',{exact:true})).toHaveValue('2');
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);const saved=await live(request);expect(saved.config.models).toHaveLength(1);expect(saved.config.models[0].channel_bindings[0].routes).toHaveLength(2);expect(saved.config.prices).toHaveLength(1);expect(saved.config.models[0].reference_pricing.targets.map((t:any)=>t.enabled)).toEqual([true,false]);
});
test('必要时一次取价，刷新不覆盖报价，来源变化和409均保留本地输入',async({page,request})=>{
 let calls=0,amount=3;const server=createServer((_req,res)=>{calls++;res.setHeader('Content-Type','application/json');res.end(source(amount));});await new Promise<void>(r=>server.listen(0,'127.0.0.1',r));const a=server.address();if(!a||typeof a==='string')throw Error('listen');
 try{const {d}=await setup(request,'远程流程',`http://127.0.0.1:${a.port}`);await login(page);const modal=await open(page,'远程流程');await add(modal,'request');expect(calls).toBe(0);await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('3');expect(calls).toBe(1);
 amount=5;await modal.getByRole('button',{name:'刷新渠道价格',exact:true}).click();await expect(modal.getByRole('status').filter({hasText:'来源价格已刷新'})).toBeVisible();await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('3');await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal.getByRole('alert')).toContainText('快照已变化');expect(await live(request)).toEqual(d);
 page.once('dialog',x=>x.accept());await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('5');await modal.getByRole('button',{name:'刷新配置并保留输入',exact:true}).click();
 const current=await live(request);await write(request,'channels',{draft_revision:current.revision,name:'并发渠道',adapter:'newapi',base_url:'https://other.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal.getByRole('alert')).toContainText('输入已保留');await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('5');
 }finally{server.closeAllConnections();await new Promise<void>(r=>server.close(()=>r()));}
});
test('单模型一键生成并启用定价，手动视图显示完整来源，切换不覆盖或联网',async({page,request})=>{
 const {ch}=await setup(request);let d=await live(request);d=await write(request,'models',{draft_revision:d.revision,public_name:'单目标',channel_id:ch,protocols:['openai_chat'],routing_strategy:'round_robin',routes:[{target_route_id:'',downstream_name:'token',enabled:true,weight:1}],pricing_enabled:false});const m=d.config.models.at(-1);
 await login(page,'models');await page.locator('.pricing-workbench-table tbody tr').filter({hasText:'单目标'}).getByRole('button',{name:'编辑',exact:true}).click();const editor=page.locator('.model-composer-dialog');await editor.getByRole('tab',{name:/^定价/}).click();await expect(editor.locator('.model-pricing-ledger')).toContainText('缓存读');
 await editor.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(editor.getByLabel('模型输入报价',{exact:true})).toHaveValue('2');await expect(editor.getByRole('switch',{name:'配置定价',exact:true})).toBeChecked();await expect(editor.getByLabel('模型缓存读报价',{exact:true})).toHaveValue('0');
 await editor.getByRole('button',{name:'权重定价',exact:true}).click();await editor.getByRole('button',{name:'手动填价',exact:true}).click();await expect(editor.getByLabel('模型输入报价',{exact:true})).toHaveValue('2');expect(await live(request)).toEqual(d);
 await editor.getByLabel('模型输入报价',{exact:true}).fill('8');page.once('dialog',x=>x.dismiss());await editor.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(editor.getByLabel('模型输入报价',{exact:true})).toHaveValue('8');await editor.getByRole('button',{name:'保存定价并生效',exact:true}).click();await expect(editor.getByRole('status').filter({hasText:'定价已保存并生效'})).toBeVisible();
 const saved=await live(request);expect(saved.config.prices.find((p:any)=>p.model_id===m.id).input_usd_per_million).toBe('8');expect(saved.config.models.find((v:any)=>v.id===m.id).reference_pricing.targets[0].enabled).toBe(true);expect(saved.config.models[0].channel_bindings).toEqual(m.channel_bindings);
});
test('多目标未选择也可刷新来源，全选清空保留价格权重并真实保存',async({page,request})=>{
 let calls=0;const server=createServer((_req,res)=>{calls++;res.setHeader('Content-Type','application/json');res.end(source(5));});await new Promise<void>(r=>server.listen(0,'127.0.0.1',r));const a=server.address();if(!a||typeof a==='string')throw Error('listen');
 try{
 await setup(request,'多目标刷新',`http://127.0.0.1:${a.port}`);await login(page);const modal=await open(page,'多目标刷新');await add(modal,'token\nrequest');for(const i of [1,2])await modal.getByLabel(`批量对外名字${i}`,{exact:true}).fill('shared');
 await modal.getByRole('button',{name:'刷新渠道价格',exact:true}).click();await expect(modal.locator('.batch-row').nth(1).locator('.batch-source-price')).toHaveText('5 元/次');expect(calls).toBe(1);
 await modal.locator('.batch-group-container > summary').click();const group=modal.locator('.batch-model-groups details').first();await group.locator('summary').click();await group.getByRole('checkbox').nth(1).check();await group.getByRole('textbox').last().fill('2');
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.locator('.batch-row').first().getByLabel('按次正式报价',{exact:true})).toHaveValue('5');
 await group.getByRole('button',{name:'全部用于计算',exact:true}).click();for(const box of await group.getByRole('checkbox').all())await expect(box).toBeChecked();await expect(group.getByRole('textbox').last()).toHaveValue('2');await group.getByRole('button',{name:'清空选择',exact:true}).click();for(const box of await group.getByRole('checkbox').all())await expect(box).not.toBeChecked();
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);const saved=await live(request);expect(saved.config.models[0].reference_pricing.targets.map((t:any)=>({enabled:t.enabled,weight:t.weight}))).toEqual([{enabled:false,weight:'1'},{enabled:false,weight:'2'}]);expect(saved.config.prices[0].usd_per_request).toBe('5');expect(saved.config.prices[0].reference_evidence.rule.targets.some((t:any)=>t.enabled)).toBe(true);
 }finally{server.closeAllConnections();await new Promise<void>(r=>server.close(()=>r()));}
});

test('常用设置默认可用：替换保护手工名称、系数生成报价并保存，窄屏无需展开',async({page,request},info)=>{
 await setup(request);await login(page);const modal=await open(page);
 const common=modal.getByRole('group',{name:'常用设置',exact:true});
 await expect(modal.getByRole('button',{name:'高级设置',exact:true})).toHaveCount(0);
 for(const label of ['预览建议价','填入建议价'])await expect(modal.getByRole('button',{name:label,exact:true})).toHaveCount(0);await expect(modal.getByRole('button',{name:'批量手动填价',exact:true})).toBeVisible();
 await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeVisible();
 for(const label of ['批量查找文本','批量替换文本','批量参考计费类型','批量倍率'])await expect(common.getByLabel(label,{exact:true})).toBeVisible();
 await expect(common.getByRole('button',{name:'上游支持协议（可多选）',exact:true})).toBeVisible();
 await expect(modal.getByRole('status',{name:'名称替换预览',exact:true})).toHaveCount(0);
 await common.getByLabel('批量查找文本',{exact:true}).fill('request');await common.getByLabel('批量替换文本',{exact:true}).fill('public');
 await common.getByLabel('批量参考计费类型',{exact:true}).selectOption('request');await common.getByLabel('批量倍率',{exact:true}).fill('1.5');
 await add(modal,'request');const name=modal.getByLabel('批量对外名字1',{exact:true});await expect(name).toHaveValue('public');
 await expect(modal.getByLabel('报价倍率1',{exact:true})).toHaveValue('1.5');await modal.getByLabel('报价倍率1',{exact:true}).fill('2');await expect(common.getByLabel('批量倍率',{exact:true})).toHaveValue('2');await common.getByLabel('批量倍率',{exact:true}).fill('1.5');
 await name.fill('手工名称');await common.getByLabel('批量替换文本',{exact:true}).fill('public-final');await expect(name).toHaveValue('手工名称');
 page.once('dialog',d=>d.dismiss());await common.getByRole('button',{name:'重新应用文本替换',exact:true}).click();await expect(name).toHaveValue('手工名称');
 page.once('dialog',d=>d.accept());await common.getByRole('button',{name:'重新应用文本替换',exact:true}).click();await expect(name).toHaveValue('public-final');
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('4.5');
 for(const width of [1920,1440,942,390]){
  await page.setViewportSize({width,height:844});await common.scrollIntoViewIfNeeded();
  expect(await common.evaluate(el=>el.scrollWidth<=el.clientWidth+1)).toBe(true);
  for(const label of ['批量查找文本','批量替换文本','批量参考计费类型','批量倍率']){
   const field=common.getByLabel(label,{exact:true});await expect(field).toBeVisible();
   expect(await field.evaluate(el=>{const r=el.getBoundingClientRect();return r.left>=0&&r.right<=document.documentElement.clientWidth&&r.top>=0&&r.bottom<=window.innerHeight;})).toBe(true);
  }
  await page.screenshot({path:info.outputPath(`common-settings-${width}.png`),fullPage:true,animations:'disabled'});
 }
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);
 const saved=await live(request),model=saved.config.models.find((m:any)=>m.public_name==='public-final');expect(model.reference_pricing.multiplier).toBe('1.5');expect(model.protocols).toEqual(['openai_chat']);expect(saved.config.prices.find((p:any)=>p.model_id===model.id).usd_per_request).toBe('4.5');
});

test('按来源生成报价同步计费方式，未完成手填可重新生成，跳过与无效来源保留',async({page,request},info)=>{
 const {d}=await setup(request);await login(page);const modal=await open(page);await add(modal,'token\nmissing\nskipped');
 await modal.getByLabel('批量同名处理3',{exact:true}).selectOption('skip');
 // An explicit blank request quote stays independent of the reference type.
 await modal.locator('.batch-row').first().getByLabel('正式计费方式',{exact:true}).selectOption('token');
 await modal.locator('.batch-row').first().getByLabel('正式计费方式',{exact:true}).selectOption('request');
 await modal.getByLabel('批量参考计费类型',{exact:true}).selectOption('token');
 await modal.getByLabel('批量倍率',{exact:true}).fill('1.8');
 const row=modal.locator('.batch-row').first(),missing=modal.locator('.batch-row').nth(1),skipped=modal.locator('.batch-row').nth(2);
 await expect(row.getByLabel('正式计费方式',{exact:true})).toHaveValue('request');


 await expect(row.getByLabel('正式计费方式',{exact:true})).toHaveValue('request');
 page.once('dialog',x=>x.accept());await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();
 await expect(row.getByLabel('正式计费方式',{exact:true})).toHaveValue('token');
 await expect(row.getByLabel('输入正式报价',{exact:true})).toHaveValue('3.6');
 await expect(row.getByLabel('输出正式报价',{exact:true})).toHaveValue('7.2');
 await expect(row.getByLabel('缓存读正式报价',{exact:true})).toHaveValue('0');
 await expect(modal.getByRole('status').filter({hasText:'已生成1个模型组报价'})).toContainText('1组暂未生成');
 await expect(missing.getByLabel('输入正式报价',{exact:true})).toHaveValue('');
 await expect(skipped.getByLabel('输入正式报价',{exact:true})).toHaveValue('');
 await row.getByLabel('输入正式报价',{exact:true}).fill('8');await row.getByLabel('输出正式报价',{exact:true}).fill('');


 await expect(row.getByLabel('输入正式报价',{exact:true})).toHaveValue('8');
 page.once('dialog',x=>x.dismiss());await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();
 await expect(row.getByLabel('输入正式报价',{exact:true})).toHaveValue('8');await expect(row.getByLabel('输出正式报价',{exact:true})).toHaveValue('');
 page.once('dialog',x=>x.accept());await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();
 await expect(row.getByLabel('输出正式报价',{exact:true})).toHaveValue('7.2');
 expect(await live(request)).toEqual(d);
 await page.screenshot({path:info.outputPath('adopt-token-suggestion.png'),fullPage:true,animations:'disabled'});
 await modal.getByLabel('选择批量模型1',{exact:true}).uncheck();await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();
 await expect(modal.getByRole('status').filter({hasText:'已生成0个模型组报价'})).toContainText('missing');
 await modal.getByLabel('选择批量模型1',{exact:true}).check();await modal.getByLabel('选择批量模型2',{exact:true}).uncheck();
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);
 const saved=await live(request);expect(saved.config.models.map((m:any)=>m.public_name)).toEqual(['token']);expect(saved.config.prices[0].billing_type).toBe('token');expect(saved.config.prices[0].input_usd_per_million).toBe('3.6');expect(saved.config.prices[0].cache_read_usd_per_million).toBe('0');
});

test('已有模型填入按次建议时确认切换，取消保留原按量价，确认后完整保存',async({page,request})=>{
 const {ch}=await setup(request);let d=await live(request);
 d=await write(request,'models',{draft_revision:d.revision,public_name:'切换计费',channel_id:'',routes:[],protocols:['openai_chat'],channel_bindings:[{association_id:'',channel_id:ch,enabled:true,weight:1,routing_strategy:'round_robin',routes:[{target_route_id:'',downstream_name:'request',enabled:true,weight:1}]}],pricing_enabled:false});
 const m=d.config.models.at(-1),b=m.channel_bindings[0];
 d=await write(request,`models/${m.id}/reference`,{draft_revision:d.revision,reference:{billing_type:'request',multiplier:'1',targets:[{association_id:b.association_id,target_id:b.routes[0].target_route_id,enabled:true,weight:'1'}]},price:{billing_type:'token',input:'2',output:'4',cache_read:'0',cache_write:null,per_request:null,free_confirmed:false}},'PUT');
 await login(page,'models');await page.getByLabel('选择报价模型 切换计费',{exact:true}).check();await page.getByRole('button',{name:'批量参考定价',exact:true}).click();
 const modal=page.getByRole('dialog',{name:'批量定价',exact:true}),row=modal.locator('.batch-row');
 await expect(row.getByLabel('正式计费方式',{exact:true})).toHaveValue('token');
 page.once('dialog',async x=>{expect(x.message()).toContain('计费方式');await x.dismiss();});await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();
 await expect(row.getByLabel('输入正式报价',{exact:true})).toHaveValue('2');expect(await live(request)).toEqual(d);
 page.once('dialog',x=>x.accept());await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();
 await expect(row.getByLabel('正式计费方式',{exact:true})).toHaveValue('request');await expect(row.getByLabel('按次正式报价',{exact:true})).toHaveValue('3');await expect(row.getByLabel('输入正式报价',{exact:true})).toHaveCount(0);
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);
 const saved=await live(request),p=saved.config.prices.find((v:any)=>v.model_id===m.id);expect(p.billing_type).toBe('request');expect(p.usd_per_request).toBe('3');expect(p.input_usd_per_million).toBeNull();expect(p.output_usd_per_million).toBeNull();expect(p.cache_read_usd_per_million).toBeNull();expect(saved.config.models[0].channel_bindings).toEqual(m.channel_bindings);
});

test('单目标改名后直接生成：默认参考类型取来源，按量按次混合批次均可填写',async({page,request},info)=>{
 const {d}=await setup(request);await login(page);const modal=await open(page);await add(modal,'token\nrequest');

 await modal.getByLabel('批量查找文本',{exact:true}).fill('token');await modal.getByLabel('批量替换文本',{exact:true}).fill('token-renamed');
 await modal.getByRole('button',{name:'选择匹配行',exact:true}).click();
 await modal.getByLabel('选择批量模型2',{exact:true}).check();
 // No manual reference-type selection: each group follows its source type.
 await expect(modal.getByLabel('批量参考计费类型',{exact:true})).toHaveValue('request');

 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();
 const token=modal.locator('.batch-row').first(),req=modal.locator('.batch-row').nth(1);
 await expect(token.getByLabel('正式计费方式',{exact:true})).toHaveValue('token');await expect(token.getByLabel('输入正式报价',{exact:true})).toHaveValue('2');await expect(token.getByLabel('输出正式报价',{exact:true})).toHaveValue('4');await expect(token.getByLabel('缓存读正式报价',{exact:true})).toHaveValue('0');await expect(req.getByLabel('按次正式报价',{exact:true})).toHaveValue('3');
 expect(await live(request)).toEqual(d);await page.screenshot({path:info.outputPath('auto-source-billing.png'),fullPage:true,animations:'disabled'});
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);
 const saved=await live(request);expect(saved.config.models.map((m:any)=>({name:m.public_name,billing:m.reference_pricing.billing_type}))).toEqual([{name:'token-renamed',billing:'token'},{name:'request',billing:'request'}]);expect(saved.config.prices.map((p:any)=>p.billing_type)).toEqual(['token','request']);
});

test('手动参考类型优先且计费不符明确提示，统一类型可在添加模型前设置',async({page,request})=>{
 await setup(request);await login(page);const modal=await open(page);
 await modal.getByLabel('批量参考计费类型',{exact:true}).selectOption('request');await add(modal,'token');
 await expect(modal.getByLabel('批量参考计费类型',{exact:true})).toHaveValue('request');

 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByRole('status').filter({hasText:'已生成0个模型组报价'})).toContainText('来源计费方式与参考按次不一致');
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByRole('status').filter({hasText:'已生成0个模型组报价'})).toContainText('来源计费方式与参考按次不一致');await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('');
 await modal.getByLabel('批量参考计费类型',{exact:true}).selectOption('token');await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByLabel('输入正式报价',{exact:true})).toHaveValue('2');
});

test('同组按量按次混合须明确参考类型，默认不能只采用部分来源',async({page,request})=>{
 const {d}=await setup(request);await login(page);const modal=await open(page);await add(modal,'token\nrequest');for(const i of [1,2])await modal.getByLabel(`批量对外名字${i}`,{exact:true}).fill('mixed');const mixedSources=await quoteSources(modal,'mixed');await mixedSources.getByRole('button',{name:'全部用于计算',exact:true}).click();
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByRole('status').filter({hasText:'已生成0个模型组报价'})).toContainText('同时包含按量和按次');await expect(modal.locator('.batch-row').first().getByLabel('按次正式报价',{exact:true})).toHaveValue('');
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByRole('status').filter({hasText:'已生成0个模型组报价'})).toContainText('同时包含按量和按次');expect(await live(request)).toEqual(d);
 await expect(modal.getByLabel('批量参考计费类型',{exact:true})).toHaveValue('');await expect(modal.getByLabel('批量参考计费类型',{exact:true}).locator('option:checked')).toHaveText('请选择参考类型');
 await modal.getByLabel('批量参考计费类型',{exact:true}).selectOption('request');await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.locator('.batch-row').first().getByLabel('按次正式报价',{exact:true})).toHaveValue('3');
});

test('已保存参考类型和权重不自动改写，提示后手动切换才采用新建议',async({page,request})=>{
 const {ch}=await setup(request);let d=await live(request);
 d=await write(request,'models',{draft_revision:d.revision,public_name:'保留参考规则',channel_id:'',routes:[],protocols:['openai_chat'],channel_bindings:[{association_id:'',channel_id:ch,enabled:true,weight:1,routing_strategy:'round_robin',routes:[{target_route_id:'',downstream_name:'token',enabled:true,weight:1}]}],pricing_enabled:false});
 const m=d.config.models.at(-1),b=m.channel_bindings[0];d=await write(request,`models/${m.id}/reference`,{draft_revision:d.revision,reference:{billing_type:'request',multiplier:'1.5',targets:[{association_id:b.association_id,target_id:b.routes[0].target_route_id,enabled:true,weight:'0.25'}]},price:{billing_type:'request',input:null,output:null,cache_read:null,cache_write:null,per_request:'9',free_confirmed:false}},'PUT');
 await login(page,'models');await page.getByLabel('选择报价模型 保留参考规则',{exact:true}).check();await page.getByRole('button',{name:'批量参考定价',exact:true}).click();const modal=page.getByRole('dialog',{name:'批量定价',exact:true});
 await expect(modal.getByLabel('批量参考计费类型',{exact:true})).toHaveValue('request');await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByRole('status').filter({hasText:'已生成0个模型组报价'})).toContainText('来源计费方式与参考按次不一致');await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('9');expect(await live(request)).toEqual(d);
 await modal.getByLabel('批量参考计费类型',{exact:true}).selectOption('token');page.once('dialog',x=>x.accept());await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByLabel('输入正式报价',{exact:true})).toHaveValue('3');await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);
 const saved=await live(request),ref=saved.config.models[0].reference_pricing;expect(ref.billing_type).toBe('token');expect(ref.multiplier).toBe('1.5');expect(ref.targets[0].weight).toBe('0.25');expect(saved.config.models[0].channel_bindings).toEqual(m.channel_bindings);
});

test('单目标尚无快照时，生成使用本次取回的计费类型并只获取一次',async({page,request})=>{
 let calls=0;const server=createServer((_req,res)=>{calls++;res.setHeader('Content-Type','application/json');res.end(source());});await new Promise<void>(r=>server.listen(0,'127.0.0.1',r));const a=server.address();if(!a||typeof a==='string')throw Error('listen');
 try{
 const {d}=await setup(request,'先参与后获取',`http://127.0.0.1:${a.port}`);await login(page);const modal=await open(page,'先参与后获取');await add(modal,'token');expect(calls).toBe(0);await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByLabel('输入正式报价',{exact:true})).toHaveValue('2');expect(calls).toBe(1);expect(await live(request)).toEqual(d);
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);const saved=await live(request);expect(saved.config.models[0].reference_pricing.billing_type).toBe('token');expect(saved.config.prices[0].input_usd_per_million).toBe('2');expect(calls).toBe(1);
 }finally{server.closeAllConnections();await new Promise<void>(r=>server.close(()=>r()));}
});

test('单目标已有空规则仍保留指定计费类型，计费不符不改原报价',async({page,request})=>{
 const {ch}=await setup(request);let d=await live(request);d=await write(request,'models',{draft_revision:d.revision,public_name:'空参与规则',channel_id:ch,protocols:['openai_chat'],routing_strategy:'round_robin',routes:[{target_route_id:'',downstream_name:'token',enabled:true,weight:1}],pricing_enabled:false});const m=d.config.models.at(-1);
 d=await write(request,`models/${m.id}/reference`,{draft_revision:d.revision,reference:{billing_type:'request',multiplier:'1.5',targets:[]},price:{billing_type:'request',input:null,output:null,cache_read:null,cache_write:null,per_request:'9',free_confirmed:false}},'PUT');
 await login(page);const modal=await open(page);await add(modal,'token');await modal.getByLabel('批量对外名字1',{exact:true}).fill('空参与规则');
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.getByRole('status').filter({hasText:'已生成0个模型组报价'})).toBeVisible();await expect(modal.getByLabel('批量参考计费类型',{exact:true})).toHaveValue('request');await expect(modal.getByLabel('批量倍率',{exact:true})).toHaveValue('1.5');await expect(modal.locator('.batch-quote-source-cell').first()).toHaveText('自动使用该目标');await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('9');expect(await live(request)).toEqual(d);
});

test('从渠道发现选择六个模型后一键生成报价，无需额外勾选参考，保存完整报价',async({page,request},info)=>{
 const names=['[premium]gemini-2.5-pro','[premium]gemini-2.5-flash','[premium]gemini-3-flash-preview','[premium]gemini-3-pro-preview','[premium]gemini-3.1-pro-preview','[premium]gemini-3.5-flash'];let discoveryCalls=0,otherCalls=0;
 const server=createServer((req,res)=>{res.setHeader('Content-Type','application/json');if(req.url==='/v1/models'){discoveryCalls++;res.end(JSON.stringify({data:names.map(id=>({id}))}));}else{otherCalls++;res.writeHead(404);res.end('{}');}});await new Promise<void>(r=>server.listen(0,'127.0.0.1',r));const a=server.address();if(!a||typeof a==='string')throw Error('listen');
 try{
 const {ch}=await setup(request,'发现三步',`http://127.0.0.1:${a.port}`);let d=await live(request);d=await write(request,`channels/${ch}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',group:'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');await write(request,`channels/${ch}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify({success:true,group_ratio:{default:1},data:names.map((model_name,i)=>({model_name,quota_type:0,model_ratio:i+1,completion_ratio:2,cache_ratio:0,enable_groups:['default']}))})});d=await live(request);await write(request,'keys/import',{draft_revision:d.revision,channel_id:ch,format:'single',content:'discovery-preview-local-fixture-key'});const before=await live(request);
 await login(page);const modal=await open(page,'发现三步');await modal.getByRole('button',{name:'从渠道发现选择',exact:true}).click();const discovery=page.getByRole('dialog',{name:'下游模型发现',exact:true});await expect(discovery.getByLabel('选择发现模型 '+names[0],{exact:true})).toBeVisible();await discovery.getByRole('button',{name:'全选',exact:true}).click();await discovery.getByRole('button',{name:'将所选加入目标路由',exact:true}).click();await expect(discovery).toHaveCount(0);await expect(modal.locator('.batch-row')).toHaveCount(6);
 await expect(modal.getByLabel('统一设置已选目标参与参考（权重1）',{exact:true})).toHaveCount(0);await expect(modal.locator('.batch-quote-source-cell')).toHaveText(Array(6).fill('自动使用该目标'));

 for(const row of await modal.locator('.batch-row').all()){await expect(row.locator('.batch-multiplier-cell input')).toHaveValue('1');await expect(row.getByLabel('按次正式报价',{exact:true})).toHaveValue('');}
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.locator('.batch-operation-feedback')).toContainText('已生成6个模型组报价');await expect(modal.locator('.batch-row input[aria-label^=目标参与参考]')).toHaveCount(0);expect(await live(request)).toEqual(before);
 const feedback=modal.locator('.batch-operation-feedback');for(const width of [1440,390]){await page.setViewportSize({width,height:844});await feedback.scrollIntoViewIfNeeded();expect(await feedback.evaluate(el=>{const r=el.getBoundingClientRect();return r.top>=0&&r.bottom<=innerHeight;})).toBe(true);expect(await modal.locator('.batch-row td').evaluateAll(es=>es.every(e=>getComputedStyle(e).whiteSpace==='nowrap'))).toBe(true);const statusBox=(await feedback.boundingBox())!,tableBox=(await modal.locator('.batch-table-scroll').boundingBox())!;expect(statusBox.y+statusBox.height).toBeLessThanOrEqual(tableBox.y);await page.screenshot({path:info.outputPath(`discovery-preview-${width}.png`),fullPage:true,animations:'disabled'});}
 await page.setViewportSize({width:1440,height:1000});
 const order=await modal.locator('.batch-row .batch-model-name').allTextContents();for(const [i,name] of order.entries()){const row=modal.locator('.batch-row').nth(i),n=names.indexOf(name)+1;expect(n).toBeGreaterThan(0);await expect(row.getByLabel('正式计费方式',{exact:true})).toHaveValue('token');await expect(row.getByLabel('输入正式报价',{exact:true})).toHaveValue(String(n*2));await expect(row.getByLabel('输出正式报价',{exact:true})).toHaveValue(String(n*4));await expect(row.getByLabel('缓存读正式报价',{exact:true})).toHaveValue('0');}
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);const saved=await live(request);expect(saved.config.models).toHaveLength(6);expect(saved.config.prices).toHaveLength(6);expect(saved.config.models.every((m:any)=>m.reference_pricing.billing_type==='token'&&m.reference_pricing.targets.length===1&&m.reference_pricing.targets[0].enabled&&m.reference_pricing.targets[0].weight==='1')).toBe(true);expect(saved.config.prices.every((p:any)=>p.billing_type==='token'&&p.cache_read_usd_per_million==='0')).toBe(true);expect(discoveryCalls).toBe(1);expect(otherCalls).toBe(0);
 }finally{server.closeAllConnections();await new Promise<void>(r=>server.close(()=>r()));}
});

test('生成取消保留手工价与未提交参考计划，未选目标保持',async({page,request})=>{
 const {d}=await setup(request);await login(page);const modal=await open(page);await add(modal,'token\nrequest');await modal.getByLabel('选择批量模型2',{exact:true}).uncheck();const row=modal.locator('.batch-row').first();
 await row.getByLabel('按次正式报价',{exact:true}).fill('8');page.once('dialog',x=>x.dismiss());await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.locator('.batch-operation-feedback')).toContainText('已保留原有报价输入');await expect(row.getByLabel('按次正式报价',{exact:true})).toHaveValue('8');await expect(modal.locator('.batch-quote-source-cell').first()).toHaveText('自动使用该目标');expect(await live(request)).toEqual(d);
 await modal.getByLabel('选择批量模型1',{exact:true}).uncheck();await modal.getByLabel('选择批量模型2',{exact:true}).check();await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.locator('.batch-row').nth(1).getByLabel('按次正式报价',{exact:true})).toHaveValue('3');expect(await live(request)).toEqual(d);
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);const saved=await live(request);expect(saved.config.models.map((m:any)=>m.public_name)).toEqual(['request']);expect(saved.config.prices[0].usd_per_request).toBe('3');expect(saved.config.models[0].reference_pricing.targets[0].enabled).toBe(true);
});

test('单目标无参与开关，改名后自动生成，不保存时配置保持',async({page,request})=>{
 const {d}=await setup(request);await login(page);const modal=await open(page);await expect(modal.getByLabel('统一设置已选目标参与参考（权重1）',{exact:true})).toHaveCount(0);await add(modal,'token');await modal.getByLabel('批量对外名字1',{exact:true}).fill('自动来源后改名');await expect(modal.locator('.batch-quote-source-cell')).toHaveText('自动使用该目标');await expect(modal.locator('.batch-row input[type=checkbox]')).toHaveCount(1);await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByLabel('输入正式报价',{exact:true})).toHaveValue('2');expect(await live(request)).toEqual(d);
});

test('多目标清空选择保留手工报价和权重，不影响映射保存',async({page,request})=>{
 await setup(request);await login(page);const modal=await open(page);await add(modal,'token\nrequest');for(const i of [1,2])await modal.getByLabel(`批量对外名字${i}`,{exact:true}).fill('手工多目标');const group=await quoteSources(modal,'手工多目标');await group.getByRole('textbox').last().fill('2.5');await group.getByRole('button',{name:'全部用于计算',exact:true}).click();await group.getByRole('button',{name:'清空选择',exact:true}).click();await expect(group.getByRole('textbox').last()).toHaveValue('2.5');await modal.getByLabel('按次正式报价',{exact:true}).fill('8');await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.locator('.batch-operation-feedback')).toContainText('未选择报价来源');await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('8');await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);const d=await live(request);expect(d.config.models[0].channel_bindings[0].routes).toHaveLength(2);expect(d.config.models[0].reference_pricing.targets.every((t:any)=>!t.enabled)).toBe(true);expect(d.config.prices[0].usd_per_request).toBe('8');
});

test('取消生成后可以保存原手工价，未采用的参考计划不导致来源冲突',async({page,request})=>{
 await setup(request);await login(page);const modal=await open(page);await add(modal,'token');await modal.getByLabel('按次正式报价',{exact:true}).fill('8');page.once('dialog',x=>x.dismiss());await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.locator('.batch-quote-source-cell').first()).toHaveText('自动使用该目标');await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('8');await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);const saved=await live(request);expect(saved.config.prices[0].billing_type).toBe('request');expect(saved.config.prices[0].usd_per_request).toBe('8');expect(saved.config.models[0].reference_pricing?.targets.some((t:any)=>t.enabled)??false).toBe(false);
});

test('跨渠道部分采用后可保存，未采用参考计划不误报快照变化',async({page,request})=>{
 const a=await setup(request,'部分采用A'),b=await setup(request,'部分采用B');let d=await live(request);
 for(const [name,ch,target] of [['有效组',a.ch,'token'],['保留组',b.ch,'request']]){
  d=await write(request,'models',{draft_revision:d.revision,public_name:name,channel_id:ch,protocols:['openai_chat'],routing_strategy:'round_robin',routes:[{target_route_id:'',downstream_name:target,enabled:true,weight:1}],pricing_enabled:true,price:{billing_type:'request',currency:'CNY',usd_per_request:'8'}});
 }
 const before=structuredClone(d);await login(page,'models');for(const name of ['有效组','保留组'])await page.getByLabel('选择报价模型 '+name,{exact:true}).check();await page.getByRole('button',{name:'批量参考定价',exact:true}).click();const modal=page.getByRole('dialog',{name:'批量定价',exact:true});
 await modal.getByLabel('批量参考计费类型',{exact:true}).selectOption('token');page.once('dialog',x=>x.accept());await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByRole('button',{name:'按来源生成报价',exact:true})).toBeEnabled();await expect(modal.locator('.batch-operation-feedback')).toContainText('已生成1个模型组报价');await expect(modal.locator('.batch-operation-feedback')).toContainText('1组暂未生成');
 await expect(modal.getByRole('region',{name:'正式报价：有效组',exact:true}).getByLabel('输入正式报价',{exact:true})).toHaveValue('2');await expect(modal.getByRole('region',{name:'正式报价：保留组',exact:true}).getByLabel('按次正式报价',{exact:true})).toHaveValue('8');expect(await live(request)).toEqual(before);
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);d=await live(request);const good=d.config.models.find((m:any)=>m.public_name==='有效组'),kept=d.config.models.find((m:any)=>m.public_name==='保留组');expect(d.config.prices.find((p:any)=>p.model_id===good.id).input_usd_per_million).toBe('2');expect(d.config.prices.find((p:any)=>p.model_id===kept.id).usd_per_request).toBe('8');expect(kept.reference_pricing?.targets.some((t:any)=>t.enabled)??false).toBe(false);
});
