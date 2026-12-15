import {test,expect,type APIRequestContext,type Page} from './isolated-service';
const key='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${key}`};
async function live(r:APIRequestContext){return(await(await r.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(r:APIRequestContext,path:string,data:unknown,method='POST'){const res=await r.fetch('/api/admin/live/'+path,{headers,data,method});expect(res.status(),await res.text()).toBe(200);return(await res.json()).data;}
async function setup(r:APIRequestContext){
 let d=await live(r);
 d=await write(r,'channels',{draft_revision:d.revision,name:'optional-channel',adapter:'newapi',base_url:'https://example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels.at(-1).id;
 d=await write(r,`channels/${ch}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',group:'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');
 await write(r,`channels/${ch}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify({success:true,group_ratio:{default:1},data:[
  {model_name:'plain',billing_mode:'tiered_expr',billing_expr:'p*1+c*2',enable_groups:['default']},
  {model_name:'audio',billing_mode:'tiered_expr',billing_expr:'p*1+c*2+ai*0',enable_groups:['default']},
 ]})});
 for(const name of ['plain','audio'])d=await write(r,'models',{draft_revision:d.revision,public_name:name,channel_id:ch,routes:[{target_route_id:'',downstream_name:name,enabled:true,weight:1}],protocols:['openai_chat'],routing_strategy:'round_robin',price:{currency:'CNY',billing_type:'token',input_usd_per_million:'3',output_usd_per_million:'6',cache_read_usd_per_million:null,cache_write_usd_per_million:null,cache_write_mode:'duration',usd_per_request:null,free_confirmed:false}});
 return {ch,ids:Object.fromEntries(d.config.models.map((m:any)=>[m.public_name,m.id]))};
}
async function login(p:Page){await p.goto('/admin/#models');await p.getByLabel('管理员 Key').fill(key);await p.getByRole('button',{name:'登录',exact:true}).click();}
async function open(p:Page,name='plain'){await p.getByRole('button',{name:`参考定价 ${name}`,exact:true}).click();return p.locator('.model-composer-dialog');}
async function save(p:Page,e:any,id:string){const done=p.waitForResponse(r=>r.url().endsWith(`/models/${id}/reference`)&&r.request().method()==='PUT');await e.getByRole('button',{name:'保存定价并生效',exact:true}).click();expect((await done).status()).toBe(200);await expect(e.getByText('定价已保存并生效，基本信息与路由保持原配置。',{exact:true})).toBeVisible();}

test('按模型独立隐藏；源有零价但未采用仍显示；只读和取消均不改配置',async({page,request})=>{
 await setup(request);const before=await live(request);await login(page);let e=await open(page);
 await expect(e.locator('.model-pricing-ledger [data-price-field="input"]')).toHaveCount(2);
 await expect(e.getByLabel('模型输入报价',{exact:true})).toHaveValue('3');
 for(const name of ['缓存读','缓存写·普通','缓存写·1小时','缓存写·12小时','音频输入','音频输出'])await expect(e.getByLabel(`模型${name}报价`,{exact:true})).toHaveCount(0);
 await expect(e.getByLabel('添加报价项',{exact:true}).locator('option')).toHaveCount(7);
 const dialogs:string[]=[];page.on('dialog',async d=>{dialogs.push(d.message());await d.dismiss();});
 await e.getByRole('button',{name:'取消',exact:true}).click();await expect(e).not.toBeVisible();expect(dialogs).toEqual([]);
 e=await open(page,'audio');await expect(e.locator('.model-pricing-ledger [data-price-field="audio_input"] b').first()).toHaveText('0');
 await expect(e.getByLabel('模型音频输入报价',{exact:true})).toBeDisabled();await expect(e.getByLabel('模型音频输出报价',{exact:true})).toHaveCount(0);
 await e.getByRole('button',{name:'取消',exact:true}).click();await expect(e).not.toBeVisible();expect(dialogs).toEqual([]);expect(await live(request)).toEqual(before);
});

test('无来源手工补项、空值校验、0保存重读、关闭清空不丢控件及取消',async({page,request},info)=>{
 const {ids}=await setup(request);await login(page);let e=await open(page);
 await e.getByLabel('添加报价项',{exact:true}).selectOption('cache_write_12h');
 const amount=e.getByLabel('模型缓存写·12小时报价',{exact:true});await expect(amount).toBeEnabled();
 await e.getByRole('button',{name:'保存定价并生效',exact:true}).click();await expect(e.getByRole('alert')).toContainText('请填写缓存写·12小时报价');
 await amount.fill('0');await amount.fill('');await expect(amount).toBeVisible();await amount.fill('0');await save(page,e,ids.plain);
 await e.getByRole('button',{name:'取消',exact:true}).click();e=await open(page);await expect(e.getByLabel('模型缓存写·12小时报价',{exact:true})).toHaveValue('0');
 const before=await live(request);await e.getByRole('switch',{name:'启用缓存写·12小时报价',exact:true}).uncheck();await expect(e.getByLabel('模型缓存写·12小时报价',{exact:true})).toBeDisabled();
 await e.getByLabel('添加报价项',{exact:true}).selectOption('audio_output');await e.getByLabel('模型音频输出报价',{exact:true}).fill('7');
 for(const width of [1440,390]){await page.setViewportSize({width,height:1000});await e.locator('.composer-pricing').screenshot({path:info.outputPath(`optional-fixed-${width}.png`)});}
 page.once('dialog',d=>d.accept());await e.getByRole('button',{name:'取消',exact:true}).click();expect(await live(request)).toEqual(before);
});

test('原正式报价保留来源没有的维度；409保留手工添加与输入',async({page,request})=>{
 const {ids}=await setup(request);let d=await live(request);const p=d.config.prices.find((v:any)=>v.model_id===ids.plain);
 d=await write(request,`models/${ids.plain}/reference`,{draft_revision:d.revision,reference:{billing_type:'token',multiplier:'1',targets:[]},price:{billing_type:'token',input:p.input_usd_per_million,output:p.output_usd_per_million,cache_read:null,cache_write:null,cache_write_mode:'duration',audio_output:'0',per_request:null,free_confirmed:false}},'PUT');
 await login(page);const e=await open(page);await expect(e.getByLabel('模型音频输出报价',{exact:true})).toHaveValue('0');
 await e.getByLabel('添加报价项',{exact:true}).selectOption('audio_input');await e.getByLabel('模型音频输入报价',{exact:true}).fill('8');
 await write(request,'channels',{draft_revision:d.revision,name:'concurrent',adapter:'newapi',base_url:'https://example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});
 const done=page.waitForResponse(r=>r.url().endsWith(`/models/${ids.plain}/reference`)&&r.request().method()==='PUT');await e.getByRole('button',{name:'保存定价并生效',exact:true}).click();expect((await done).status()).toBe(409);
 await expect(e.getByLabel('模型音频输入报价',{exact:true})).toHaveValue('8');await expect(e.getByLabel('模型音频输出报价',{exact:true})).toHaveValue('0');expect((await live(request)).config.prices).toEqual(d.config.prices);
});

test('阶梯按全表并集显示、手工添加不补0、清空保留列、保存重读',async({page,request},info)=>{
 const {ids}=await setup(request);await login(page);let e=await open(page);
 await e.getByLabel('报价形式',{exact:true}).selectOption('tiered');await expect(e.locator('.tiered-table thead th')).toHaveText(['Token范围','包含上限','输入','输出','免费确认','操作']);
 await e.getByLabel('添加报价项',{exact:true}).selectOption('audio_input');
 await e.getByLabel('第1档音频输入报价',{exact:true}).fill('0');await expect(e.getByLabel('第2档音频输入报价',{exact:true})).toHaveValue('');
 await e.getByLabel('第1档音频输入报价',{exact:true}).fill('');await expect(e.getByLabel('第1档音频输入报价',{exact:true})).toBeVisible();await e.getByLabel('第1档音频输入报价',{exact:true}).fill('0');
 for(const width of [1440,390]){await page.setViewportSize({width,height:1000});expect(await e.locator('.tiered-table td').evaluateAll(es=>es.every(el=>getComputedStyle(el).whiteSpace==='nowrap'))).toBe(true);await e.locator('.tiered-table-scroll').evaluate(el=>el.scrollLeft=0);await e.locator('.composer-pricing').screenshot({path:info.outputPath(`optional-tiered-${width}.png`)});}
 await page.setViewportSize({width:1440,height:1000});await save(page,e,ids.plain);
 const p=(await live(request)).config.prices.find((v:any)=>v.model_id===ids.plain);expect(p.tiered.tiers[0].audio_input).toBe('0');expect(p.tiered.tiers[1].audio_input).toBeUndefined();expect(p.tiered.tiers[1].cache_write).toBeNull();
 await e.getByRole('button',{name:'取消',exact:true}).click();e=await open(page);await expect(e.getByLabel('第1档音频输入报价',{exact:true})).toHaveValue('0');await expect(e.getByLabel('第2档音频输入报价',{exact:true})).toHaveValue('');await expect(e.getByLabel('第1档音频输出报价',{exact:true})).toHaveCount(0);
 await e.getByRole('button',{name:'取消',exact:true}).click();await page.getByRole('button',{name:'编辑报价 plain',exact:true}).click();const view=page.locator('.model-inline-price-editor .tiered-quote-view');await view.locator('summary').click();await expect(view.locator('[data-price-field="audio_input"] b')).toHaveText(['0','未提供']);await expect(view.locator('[data-price-field="audio_output"]')).toHaveCount(0);
});

test('批量每模型汇总全部目标来源，模板精简，手工补项保存且不修改其他模型',async({page,request},info)=>{
 const {ids,ch}=await setup(request);let d=await live(request);const m=d.config.models.find((m:any)=>m.id===ids.plain);
 d=await write(request,`models/${ids.plain}`,{draft_revision:d.revision,mapping_only:true,public_name:m.public_name,protocols:m.protocols,channel_id:ch,routing_strategy:'round_robin',routes:[...m.routes,{target_route_id:'',downstream_name:'audio',enabled:true,weight:1}]},'PATCH');
 await login(page);await page.getByLabel('选择报价模型 plain',{exact:true}).check();await page.getByLabel('选择报价模型 audio',{exact:true}).check();await page.getByRole('button',{name:'批量参考定价',exact:true}).click();
 const modal=page.getByRole('dialog',{name:'批量定价',exact:true});const plain=modal.getByRole('region',{name:'正式报价：plain',exact:true});
 await expect(plain.getByLabel('音频输入正式报价',{exact:true})).toBeDisabled();await expect(plain.getByLabel('音频输出正式报价',{exact:true})).toHaveCount(0);
 await plain.getByLabel('添加报价项',{exact:true}).selectOption('audio_output');await plain.getByLabel('音频输出正式报价',{exact:true}).fill('0');
 await plain.getByLabel('音频输出正式报价',{exact:true}).fill('');await expect(plain.getByLabel('音频输出正式报价',{exact:true})).toBeVisible();await plain.getByLabel('音频输出正式报价',{exact:true}).fill('0');
 for(const width of [1440,390]){await page.setViewportSize({width,height:1000});expect(await modal.locator('.batch-row > td').evaluateAll(es=>es.every(el=>getComputedStyle(el).whiteSpace==='nowrap'))).toBe(true);await page.screenshot({path:info.outputPath(`optional-batch-${width}.png`),fullPage:true});}
 await page.setViewportSize({width:1440,height:1000});const done=page.waitForResponse(r=>r.url().endsWith('/prices/reference-batch/apply'));await modal.getByRole('button',{name:'保存并生效',exact:true}).click();expect((await done).status()).toBe(200);
 const after=await live(request);expect(after.config.prices.find((p:any)=>p.model_id===ids.plain).audio_output_usd_per_million).toBe('0');expect(after.config.prices.find((p:any)=>p.model_id===ids.audio)).toEqual(d.config.prices.find((p:any)=>p.model_id===ids.audio));
});

test('批量各行独立显隐；手工模板默认两项，补项后应用保存',async({page,request})=>{
 const {ids}=await setup(request);await login(page);for(const name of ['plain','audio'])await page.getByLabel(`选择报价模型 ${name}`,{exact:true}).check();await page.getByRole('button',{name:'批量参考定价',exact:true}).click();
 const modal=page.getByRole('dialog',{name:'批量定价',exact:true}),plain=modal.getByRole('region',{name:'正式报价：plain',exact:true}),audio=modal.getByRole('region',{name:'正式报价：audio',exact:true});
 await expect(audio.getByLabel('音频输入正式报价',{exact:true})).toBeDisabled();await expect(plain.getByLabel('音频输入正式报价',{exact:true})).toHaveCount(0);
 await modal.getByRole('button',{name:'批量手动填价',exact:true}).click();const template=modal.locator('.batch-settings');await template.getByLabel('正式计费方式',{exact:true}).selectOption('token');
 await expect(template.locator('.batch-amount')).toHaveCount(2);await template.getByLabel('添加报价项',{exact:true}).selectOption('cache_read');await expect(template.getByLabel('缓存读正式报价',{exact:true})).toBeEnabled();
 await template.getByLabel('输入正式报价',{exact:true}).fill('1');await template.getByLabel('输出正式报价',{exact:true}).fill('2');await template.getByLabel('缓存读正式报价',{exact:true}).fill('0');page.once('dialog',d=>d.accept());await template.getByRole('button',{name:'应用到2个已选模型',exact:true}).click();
 await expect(plain.getByLabel('缓存读正式报价',{exact:true})).toHaveValue('0');await expect(audio.getByLabel('缓存读正式报价',{exact:true})).toHaveValue('0');
 const done=page.waitForResponse(r=>r.url().endsWith('/prices/reference-batch/apply'));await modal.getByRole('button',{name:'保存并生效',exact:true}).click();expect((await done).status()).toBe(200);
 const d=await live(request);for(const id of Object.values(ids))expect(d.config.prices.find((p:any)=>p.model_id===id)).toMatchObject({input_usd_per_million:'1',output_usd_per_million:'2',cache_read_usd_per_million:'0'});
});
