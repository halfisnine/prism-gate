import {saveMapping} from "./pricing-source-helpers";
import {test,expect,type APIRequestContext,type Page} from './isolated-service';
const key='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${key}`};
async function live(r:APIRequestContext){return(await(await r.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(r:APIRequestContext,path:string,data:unknown,method='POST'){const res=await r.fetch('/api/admin/live/'+path,{headers,data,method});expect(res.status(),await res.text()).toBe(200);return(await res.json()).data;}
async function setup(r:APIRequestContext,tiered=false){
 let d=await live(r);
 d=await write(r,'channels',{draft_revision:d.revision,name:'duration-channel',adapter:'sub2api',base_url:'https://example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels.at(-1).id;
 d=await write(r,`channels/${ch}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',format:'sub2api',group:'11',units_per_cny:'1',display_multiplier:'1'}},'PUT');
 const amounts={input_price:0.000001,output_price:0.000002,cache_read_price:0.0000001,cache_write_price:0.00000125,cache_write_1h_price:0.000002,cache_write_12h_price:0};
 const pricing={billing_mode:'token',...(tiered?{intervals:[{min_tokens:0,max_tokens:100000,...amounts},{min_tokens:100000,max_tokens:null,...amounts,cache_write_price:0.0000025,cache_write_1h_price:0.000004,cache_write_12h_price:0.000008}]}:amounts)};
 await write(r,`channels/${ch}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify({code:0,data:{groups:[{id:11,name:'test',rate_multiplier:1,models:[{name:'native',pricing}]}]}})});
 d=await write(r,'models',{draft_revision:d.revision,public_name:'duration-public',channel_id:ch,routes:[{target_route_id:'',downstream_name:'native',enabled:true,weight:1}],protocols:['openai_chat'],routing_strategy:'round_robin',price:{currency:'CNY',billing_type:'token',input_usd_per_million:'1',output_usd_per_million:'2',cache_read_usd_per_million:null,cache_write_usd_per_million:'3',usd_per_request:null,free_confirmed:false}});
 return {id:d.config.models.at(-1).id,ch,name:'duration-public'};
}
async function login(p:Page){await p.goto('/admin/#models');await p.getByLabel('管理员 Key').fill(key);await p.getByRole('button',{name:'登录',exact:true}).click();}
async function open(p:Page){await p.getByRole('button',{name:'参考定价 duration-public',exact:true}).click();return p.locator('.model-composer-dialog');}
async function save(p:Page,editor:any,id:string){const response=p.waitForResponse(r=>r.url().endsWith(`/models/${id}/reference`)&&r.request().method()==='PUT');await editor.getByRole('button',{name:'保存定价并生效',exact:true}).click();const res=await response;expect(res.status(),await res.text()).toBe(200);await expect(editor.getByText('定价已保存并生效，基本信息与路由保持原配置。',{exact:true})).toBeVisible();}

test('旧统一报价等效展开；取消不写入；手工修改普通价保留1小时和12小时',async({page,request})=>{
 const {id}=await setup(request);const before=await live(request);await login(page);let editor=await open(page);
 for(const kind of ['普通','1小时','12小时'])await expect(editor.getByLabel(`模型缓存写·${kind}报价`,{exact:true})).toHaveValue('3');
 await editor.getByRole('button',{name:'取消',exact:true}).click();await expect(editor).not.toBeVisible();expect((await live(request)).config.prices).toEqual(before.config.prices);
 editor=await open(page);await editor.getByLabel('模型缓存写·普通报价',{exact:true}).fill('4');await save(page,editor,id);
 let p=(await live(request)).config.prices.find((v:any)=>v.model_id===id);expect(p).toMatchObject({cache_write_mode:'duration',cache_write_usd_per_million:'4',cache_write_1h_usd_per_million:'3',cache_write_12h_usd_per_million:'3'});
 await editor.getByRole('button',{name:'取消',exact:true}).click();editor=await open(page);await expect(editor.getByLabel('模型缓存写·普通报价',{exact:true})).toHaveValue('4');await expect(editor.getByLabel('模型缓存写·1小时报价',{exact:true})).toHaveValue('3');
});

for(const tiered of [false,true])test(`${tiered?'阶梯':'固定'}来源全部时长按倍率生成、编辑保存、公开表达式同步及单行`,async({page,request},info)=>{
 const {id}=await setup(request,tiered);await login(page);let editor=await open(page);
 await editor.getByLabel('来源倍率 native',{exact:true}).fill('2');await editor.getByRole('button',{name:'按来源生成报价',exact:true}).click();
 if(tiered){
  for(const [kind,want]of [['普通','2.5'],['1小时','4'],['12小时','0']])await expect(editor.getByLabel(`第1档缓存写·${kind}报价`,{exact:true})).toHaveValue(want);
  await expect(editor.getByLabel('第2档缓存写·12小时报价',{exact:true})).toHaveValue('16');await editor.getByLabel('第2档缓存写·1小时报价',{exact:true}).fill('9');
  for(const width of [1440,942,390]){await page.setViewportSize({width,height:1000});expect(await editor.locator('.tiered-table td').evaluateAll(cells=>cells.every(c=>getComputedStyle(c).whiteSpace==='nowrap'))).toBe(true);if(width===390)expect(await editor.locator('.tiered-table-scroll').evaluate(e=>e.scrollWidth>e.clientWidth)).toBe(true);await editor.locator('.tiered-table-scroll').evaluate(e=>e.scrollLeft=0);await editor.locator('.composer-pricing').screenshot({path:info.outputPath(`durations-${width}.png`)});}
  await page.setViewportSize({width:1440,height:1000});
 }else{
  for(const [kind,want]of [['普通','2.5'],['1小时','4'],['12小时','0']])await expect(editor.getByLabel(`模型缓存写·${kind}报价`,{exact:true})).toHaveValue(want);
  await editor.getByLabel('启用缓存写·1小时报价',{exact:true}).uncheck();
 }
 await save(page,editor,id);const price=(await live(request)).config.prices.find((p:any)=>p.model_id===id);
 if(tiered){expect(price.tiered.tiers[0]).toMatchObject({cache_write:'2.5',cache_write_1h:'4',cache_write_12h:'0',cache_write_mode:'duration'});expect(price.tiered.tiers[1].cache_write_1h).toBe('9');expect(price.reference_evidence.suggested.tiered.tiers[1].cache_write_1h).toBe('8');}
 else expect(price).toMatchObject({cache_write_mode:'duration',cache_write_usd_per_million:'2.5',cache_write_12h_usd_per_million:'0'});
 if(!tiered)expect(price.cache_write_1h_usd_per_million).toBeUndefined();
 const catalog=await(await request.get('/api/pricing')).json(),expr=catalog.data.find((p:any)=>p.model_name==='duration-public').billing_expr;
 expect(expr).toContain('cc * 2.5');expect(expr).toContain('cc12h * 0');if(tiered){expect(expr).toContain('cc1h * 9');expect(expr).toContain('cc12h * 16');}else expect(expr).not.toContain('cc1h');
 await editor.getByRole('button',{name:'取消',exact:true}).click();editor=await open(page);
 await expect(editor.getByLabel(tiered?'第2档缓存写·1小时报价':'模型缓存写·12小时报价',{exact:true})).toHaveValue(tiered?'9':'0');
});

test('多时长报价保存409保留所有输入及原配置',async({page,request})=>{
 const {id}=await setup(request);await login(page);const editor=await open(page);
 const oneHour=editor.getByLabel('模型缓存写·1小时报价',{exact:true});
 let releasePreview!:()=>void;
 const previewGate=new Promise<void>(resolve=>{releasePreview=resolve;});
 const previewPath=`**/models/${id}/reference/preview`;
 await page.route(previewPath,async route=>{
  const response=await route.fetch();
  await previewGate;
  await route.fulfill({response});
 });
 try {
  const preview=page.waitForRequest(r=>r.url().endsWith(`/models/${id}/reference/preview`));
  await editor.getByRole('button',{name:'按来源生成报价',exact:true}).click();
  await preview;
  await expect(oneHour).toBeDisabled();
  await expect(editor.getByLabel('模型缓存写·普通报价',{exact:true})).toBeDisabled();
  await expect(editor.getByLabel('配置定价',{exact:true})).toBeDisabled();
  await expect(editor.getByRole('button',{name:'保存定价并生效',exact:true})).toBeDisabled();
 } finally { releasePreview(); }
 // A network response alone does not prove React has adopted the generated
 // quote. Wait for its visible completion before making the manual edit.
 await expect(editor.getByText('报价已填入下方，可继续修改，保存定价后生效。',{exact:true})).toBeVisible();
 await expect(oneHour).toHaveValue('2');
 await expect(oneHour).toBeEnabled();
 await expect(editor.getByLabel('模型缓存写·普通报价',{exact:true})).toHaveValue('1.25');
 await expect(editor.getByLabel('模型缓存写·12小时报价',{exact:true})).toHaveValue('0');
 await oneHour.fill('7');
 await expect(oneHour).toHaveValue('7');
 const before=await live(request);await write(request,'channels',{draft_revision:before.revision,name:'concurrent',adapter:'newapi',base_url:'https://example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});
 const response=page.waitForResponse(r=>r.url().endsWith(`/models/${id}/reference`)&&r.request().method()==='PUT');await editor.getByRole('button',{name:'保存定价并生效',exact:true}).click();const rejected=await response;expect(rejected.status()).toBe(409);
 expect(rejected.request().postDataJSON().price.cache_write_1h).toBe('7');
 await expect(oneHour).toHaveValue('7');await expect(oneHour).toBeEnabled();await expect(editor.getByLabel('模型缓存写·普通报价',{exact:true})).toHaveValue('1.25');await expect(editor.getByLabel('模型缓存写·12小时报价',{exact:true})).toHaveValue('0');await expect(editor.getByRole('alert')).toContainText('输入已保留');
 const after=await live(request);expect(after.config.prices).toEqual(before.config.prices);expect(after.config.models).toEqual(before.config.models);
});

test('批量定价完整采用缓存写各时长并保存',async({page,request})=>{
 const {id}=await setup(request);await login(page);await page.getByLabel('选择报价模型 duration-public',{exact:true}).check();await page.getByRole('button',{name:'批量参考定价',exact:true}).click();const modal=page.getByRole('dialog',{name:'批量定价',exact:true});await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();
 for(const [kind,want]of [['普通','1.25'],['1小时','2'],['12小时','0']])await expect(modal.getByLabel(`缓存写·${kind}正式报价`,{exact:true})).toHaveValue(want);
 await modal.getByLabel('缓存写·1小时正式报价',{exact:true}).fill('3');const response=page.waitForResponse(r=>r.url().endsWith('/prices/reference-batch/apply'));await saveMapping(modal);expect((await response).status()).toBe(200);await expect(modal).not.toBeVisible();
 expect((await live(request)).config.prices.find((p:any)=>p.model_id===id)).toMatchObject({cache_write_usd_per_million:'1.25',cache_write_1h_usd_per_million:'3',cache_write_12h_usd_per_million:'0',cache_write_mode:'duration'});
});

test('旧阶梯缺项按历史有效零价展开、取消不写入、保存不改计费语义',async({page,request})=>{
 const {id}=await setup(request);let d=await live(request);
 const amounts=(input:string,output:string)=>({input,output,cache_read:null,cache_write:null,per_request:null,free_confirmed:false});
 const legacy={billing_type:'token',input:null,output:null,cache_read:null,cache_write:null,per_request:null,free_confirmed:false,tiered:{basis:'context_length',tiers:[{up_to:100000,...amounts('1','2'),cache_read:'0.1',cache_write:'3',audio_input:'4'},{up_to:null,...amounts('2','4')}]}};
 d=await write(request,`models/${id}/reference`,{draft_revision:d.revision,reference:{billing_type:'token',multiplier:'1',targets:[]},price:legacy},'PUT');const before=d;
 const original=await(await request.get('/api/pricing')).json(),oldExpr=original.data.find((p:any)=>p.model_name==='duration-public').billing_expr;
 expect(oldExpr).toContain('cc1h * 3');expect(oldExpr).not.toContain('cc1h * 0');
 await login(page);let editor=await open(page);
 for(const label of ['缓存读','缓存写·普通','缓存写·1小时','缓存写·12小时','音频输入'])await expect(editor.getByLabel(`第2档${label}报价`,{exact:true})).toHaveValue('0');
 await expect(editor.getByLabel('第2档音频输出报价',{exact:true})).toHaveCount(0);
 await editor.getByRole('button',{name:'取消',exact:true}).click();await expect(editor).not.toBeVisible();expect((await live(request)).config.prices).toEqual(before.config.prices);
 editor=await open(page);await save(page,editor,id);
 const price=(await live(request)).config.prices.find((p:any)=>p.model_id===id);
 expect(price.tiered.tiers[1]).toMatchObject({input:'2',output:'4',cache_read:'0',cache_write:'0',cache_write_1h:'0',cache_write_12h:'0',audio_input:'0',cache_write_mode:'duration'});expect(price.tiered.tiers[1].audio_output).toBeUndefined();
 const current=await(await request.get('/api/pricing')).json(),expr=current.data.find((p:any)=>p.model_name==='duration-public').billing_expr;
 expect(expr).toContain('tier("tier_2", p * 2 + c * 4 + cr * 0 + cc * 0 + cc1h * 0 + cc12h * 0 + ai * 0)');
 await editor.getByRole('button',{name:'取消',exact:true}).click();editor=await open(page);await expect(editor.getByLabel('第2档缓存写·1小时报价',{exact:true})).toHaveValue('0');
});
