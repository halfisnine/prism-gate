import {test,expect,type APIRequestContext,type Page} from './isolated-service';
import {modelBindings} from '../src/model-bindings';
const key='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${key}`};
async function live(r:APIRequestContext){return(await(await r.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(r:APIRequestContext,path:string,data:unknown,method='POST'){const res=await r.fetch('/api/admin/live/'+path,{headers,data,method});expect(res.status(),await res.text()).toBe(200);return(await res.json()).data;}
async function setup(r:APIRequestContext,format='newapi',name='tier-model'){
 let d=await live(r);
 d=await write(r,'channels',{draft_revision:d.revision,name:'tier-channel',adapter:format,base_url:'https://example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels.at(-1).id;
 d=await write(r,`channels/${ch}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',format,group:format==='sub2api'?'11':'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');
 const payload=format==='sub2api'?{code:0,data:{groups:[{id:11,name:'test',rate_multiplier:1,models:[{name:'native-tier',long_context_basis:'whole_request',pricing:{billing_mode:'token',image_input_price:0,intervals:[{min_tokens:0,max_tokens:100000,input_price:0.000001,output_price:0.000002,cache_read_price:0.0000001},{min_tokens:100000,max_tokens:null,input_price:0.000003,output_price:0.000006,cache_read_price:0.0000003}]}}]}]}}:{success:true,group_ratio:{default:1},data:[{model_name:'native-tier',billing_mode:'tiered_expr',billing_expr:'len<=100000 ? p*1+c*2+cr*0.1 : p*3+c*6+cr*0.3',enable_groups:['default']}]};
 await write(r,`channels/${ch}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify(payload)});
 d=await write(r,'models',{draft_revision:d.revision,public_name:name,channel_id:ch,routes:[{target_route_id:'',downstream_name:'native-tier',enabled:true,weight:1}],protocols:['openai_chat'],routing_strategy:'round_robin',price:{currency:'CNY',billing_type:'token',input_usd_per_million:'1',output_usd_per_million:'2',cache_read_usd_per_million:null,cache_write_usd_per_million:null,usd_per_request:null,free_confirmed:false}});
 return {id:d.config.models.at(-1).id,ch,name};
}
async function login(p:Page){await p.goto('/admin/#models');await p.getByLabel('管理员 Key').fill(key);await p.getByRole('button',{name:'登录',exact:true}).click();}
async function open(p:Page,name:string){await p.getByLabel('搜索模型',{exact:true}).fill(name);await p.getByRole('button',{name:`参考定价 ${name}`,exact:true}).click();return p.locator('.model-composer-dialog');}
async function save(p:Page,editor:any,id:string){const response=p.waitForResponse(r=>r.url().endsWith(`/models/${id}/reference`)&&r.request().method()==='PUT');await editor.getByRole('button',{name:'保存定价并生效',exact:true}).click();const res=await response;expect(res.status(),await res.text()).toBe(200);await expect(editor.getByText('定价已保存并生效，基本信息与路由保持原配置。',{exact:true})).toBeVisible();}

test('手工阶梯编辑、边界与免费确认、保存重读、单行布局及关闭保护',async({page,request},info)=>{
 const {id,name}=await setup(request);await login(page);let editor=await open(page,name);
 await editor.getByLabel('报价形式',{exact:true}).selectOption('tiered');
 await editor.getByLabel('第1档包含上限',{exact:true}).fill('100000');
 await editor.getByLabel('第2档输入报价',{exact:true}).fill('3');await editor.getByLabel('第2档输出报价',{exact:true}).fill('6');
 await editor.getByRole('button',{name:'添加档位',exact:true}).click();await expect(editor.locator('.tiered-table tbody tr')).toHaveCount(3);
 await editor.getByRole('button',{name:'删除第2档',exact:true}).click();await expect(editor.locator('.tiered-table tbody tr')).toHaveCount(2);
 for(const width of [1440,942,390]){
  await page.setViewportSize({width,height:1000});
  const table=editor.locator('.tiered-table');
  expect(await table.locator('td').evaluateAll(cells=>cells.every(c=>getComputedStyle(c).whiteSpace==='nowrap'))).toBe(true);
  if(width===390)expect(await editor.locator('.tiered-table-scroll').evaluate(e=>e.scrollWidth>e.clientWidth)).toBe(true);
  await editor.locator('.tiered-table-scroll').evaluate(e=>e.scrollLeft=0);
  await editor.locator('.composer-pricing').screenshot({path:info.outputPath(`tier-editor-${width}.png`)});
 }
 await page.setViewportSize({width:1440,height:1000});
 await editor.getByLabel('第1档包含上限',{exact:true}).fill('-1');await editor.getByRole('button',{name:'保存定价并生效',exact:true}).click();await expect(editor.getByRole('alert')).toContainText('上限须为递增');
 expect((await live(request)).config.prices.find((v:any)=>v.model_id===id).tiered).toBeUndefined();
 await editor.getByLabel('第1档包含上限',{exact:true}).fill('100000');await editor.getByLabel('第1档输入报价',{exact:true}).fill('0');await editor.getByLabel('第1档输出报价',{exact:true}).fill('0');await editor.getByRole('button',{name:'保存定价并生效',exact:true}).click();await expect(editor.getByRole('alert')).toContainText('确认本档免费');
 await editor.getByLabel('确认第1档免费',{exact:true}).check();await save(page,editor,id);
 let price=(await live(request)).config.prices.find((v:any)=>v.model_id===id);expect(price.tiered.tiers[0]).toMatchObject({up_to:100000,input:'0',output:'0',free_confirmed:true});expect(price.tiered.tiers[1].input).toBe('3');expect(price.input_usd_per_million).toBeNull();
 // A saved, reopened editor must close without a discard warning.
 const dialogs:string[]=[];page.on('dialog',async d=>{dialogs.push(d.message());await d.dismiss();});
 await editor.getByRole('button',{name:'取消',exact:true}).click();await expect(editor).not.toBeVisible();editor=await open(page,name);await expect(editor.getByLabel('报价形式',{exact:true})).toHaveValue('tiered');await expect(editor.getByLabel('第2档输入报价',{exact:true})).toHaveValue('3');
 await editor.getByLabel('报价形式',{exact:true}).selectOption('fixed');await expect(editor.getByLabel('报价形式',{exact:true})).toHaveValue('tiered');expect(dialogs).toHaveLength(1);dialogs.length=0;
 await editor.getByRole('button',{name:'取消',exact:true}).click();await expect(editor).not.toBeVisible();expect(dialogs).toHaveLength(0);
 await page.getByRole('button',{name:`编辑报价 ${name}`,exact:true}).click();await expect(page.getByRole('button',{name:'编辑完整阶梯报价',exact:true})).toBeVisible();
 await page.getByRole('button',{name:'报价同步预览',exact:true}).click();await expect(page.getByRole('dialog',{name:'报价同步预览',exact:true})).toContainText('1 个为阶梯报价');await expect(page.locator('.log-code').last()).toContainText('len <= 100000');
});

for(const format of ['newapi','sub2api'])test(`${format}完整来源阶梯、倍率生成保存与公开同步`,async({page,request})=>{
 const {id,name}=await setup(request,format);await login(page);const editor=await open(page,name);
 await expect(editor.locator('.model-pricing-ledger .tiered-quote-view')).toHaveCount(2);
 await editor.locator('.model-pricing-ledger .tiered-quote-view').first().locator('summary').click();await expect(editor.locator('.model-pricing-ledger .tiered-quote-view').first()).toContainText('100,001～无上限');
 await editor.getByLabel('来源倍率 native-tier',{exact:true}).fill('2');await editor.getByRole('button',{name:'按来源生成报价',exact:true}).click();
 await expect(editor.getByLabel('报价形式',{exact:true})).toHaveValue('tiered');await expect(editor.getByLabel('第1档输入报价',{exact:true})).toHaveValue('2');await expect(editor.getByLabel('第2档输入报价',{exact:true})).toHaveValue('6');await expect(editor.getByLabel('第2档缓存读报价',{exact:true})).toHaveValue('0.6');
 await editor.getByLabel('第2档输出报价',{exact:true}).fill('13');await save(page,editor,id);
 const price=(await live(request)).config.prices.find((p:any)=>p.model_id===id);expect(price.tiered.tiers).toHaveLength(2);expect(price.tiered.tiers[0].up_to).toBe(100000);expect(price.tiered.tiers[1].output).toBe('13');expect(price.reference_evidence.suggested.tiered.tiers[1].output).toBe('12');
 const catalog=await(await request.get('/api/pricing')).json();const exported=catalog.data.find((p:any)=>p.model_name===name);expect(exported.billing_mode).toBe('tiered_expr');expect(exported.billing_expr).toContain('len <= 100000');expect(exported.billing_expr).toContain('13');
});

test('批量参考生成完整阶梯、逐档编辑保存；旧批量固定改价跳过阶梯',async({page,request})=>{
 const {id,name}=await setup(request);await login(page);await page.getByLabel(`选择报价模型 ${name}`,{exact:true}).check();await page.getByRole('button',{name:'批量参考定价',exact:true}).click();
 const modal=page.getByRole('dialog',{name:'批量定价',exact:true});
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByText('编辑阶梯·2档',{exact:true})).toBeVisible();await modal.getByText('编辑阶梯·2档',{exact:true}).click();await modal.getByLabel('第2档输入报价',{exact:true}).fill('3.5');
 const response=page.waitForResponse(r=>r.url().endsWith('/prices/reference-batch/apply'));await modal.getByRole('button',{name:'保存并生效',exact:true}).click();expect((await response).status()).toBe(200);await expect(modal).not.toBeVisible();
 const price=(await live(request)).config.prices.find((p:any)=>p.model_id===id);expect(price.tiered.tiers[1].input).toBe('3.5');
 await page.getByLabel(`选择报价模型 ${name}`,{exact:true}).check();await page.getByRole('button',{name:/^批量改价/}).click();const fixed=page.getByRole('dialog',{name:'批量改价',exact:true});await fixed.getByRole('button',{name:'计算预览',exact:true}).click();await expect(fixed).toContainText('阶梯报价，请编辑完整阶梯；本次跳过');
 expect((await live(request)).config.prices.find((p:any)=>p.model_id===id)).toEqual(price);
});

test('三来源不同边界与固定价混合，倍率和权重生成三档完整报价',async({page,request})=>{
 const {id,name}=await setup(request);let d=await live(request);const ids=[d.config.channels[0].id];
 for(const [i,expr] of ['len<=200000?p*5+c*10+cr*0.5:p*9+c*18+cr*0.9','p*2+c*4+cr*0.2'].entries()){
  d=await write(request,'channels',{draft_revision:d.revision,name:`extra-${i}`,adapter:'newapi',base_url:'https://example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels.at(-1).id;ids.push(ch);
  d=await write(request,`channels/${ch}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',group:'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');
  await write(request,`channels/${ch}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify({success:true,group_ratio:{default:1},data:[{model_name:'native-tier',billing_mode:'tiered_expr',billing_expr:expr,enable_groups:['default']}]})});
 }
 const m=d.config.models.find((v:any)=>v.id===id);
 d=await write(request,`models/${id}`,{draft_revision:d.revision,mapping_only:true,public_name:name,channel_id:'',routes:[],protocols:['openai_chat'],channel_strategy:'round_robin',channel_bindings:[...modelBindings(m),...ids.slice(1).map(channel_id=>({association_id:'',channel_id,enabled:true,weight:1,routing_strategy:'round_robin',routes:[{target_route_id:'',downstream_name:'native-tier',enabled:true,weight:1}]}))]},'PATCH');
 const current=d.config.models.find((v:any)=>v.id===id);
 d=await write(request,`models/${id}/reference`,{draft_revision:d.revision,reference:{billing_type:'token',multiplier:'99',targets:current.channel_bindings.map((b:any,i:number)=>({association_id:b.association_id,target_id:b.routes[0].target_route_id,enabled:true,weight:i===1?'2':'1',multiplier:['1.5','2','3'][i]}))}},'PUT');
 await login(page);const editor=await open(page,name);await editor.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(editor.locator('.tiered-table tbody tr')).toHaveCount(3);
 for(const [i,amount] of ['6.875','7.625','11.625'].entries())await expect(editor.getByLabel(`第${i+1}档输入报价`,{exact:true})).toHaveValue(amount);
 await expect(editor.getByLabel('第1档包含上限',{exact:true})).toHaveValue('100000');await expect(editor.getByLabel('第2档包含上限',{exact:true})).toHaveValue('200000');await expect(editor.locator('.pricing-calculation-formula')).toContainText('11.625');
 await save(page,editor,id);expect((await live(request)).config.prices.find((p:any)=>p.model_id===id).tiered.tiers).toHaveLength(3);
});

test('阶梯保存409保留全部编辑，刷新配置不会静默覆盖',async({page,request})=>{
 const {id,name}=await setup(request);await login(page);const editor=await open(page,name);await editor.getByLabel('报价形式',{exact:true}).selectOption('tiered');await editor.getByLabel('第2档输入报价',{exact:true}).fill('9');
 const before=await live(request);await write(request,'channels',{draft_revision:before.revision,name:'concurrent',adapter:'newapi',base_url:'https://example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});
 const response=page.waitForResponse(r=>r.url().endsWith(`/models/${id}/reference`)&&r.request().method()==='PUT');await editor.getByRole('button',{name:'保存定价并生效',exact:true}).click();expect((await response).status()).toBe(409);await expect(editor.getByLabel('第2档输入报价',{exact:true})).toHaveValue('9');await expect(editor.getByRole('alert')).toContainText('输入已保留');expect((await live(request)).config.prices).toEqual(before.config.prices);
});

test('价格来源逐档展示缓存写时长、默认最后项和统一参考选择',async({page,request})=>{
 await setup(request,'sub2api');await login(page);await page.goto('/admin/#channels');await page.locator('.channel-group').filter({hasText:'tier-channel'}).getByRole('button',{name:'渠道设置',exact:true}).click();await page.getByRole('button',{name:'价格来源',exact:true}).click();
 const source=page.getByRole('region',{name:'渠道价格来源',exact:true});
 const content=JSON.stringify({code:0,data:{groups:[{id:11,name:'test',rate_multiplier:1,models:[{name:'native-tier',long_context_basis:'whole_request',pricing:{billing_mode:'token',intervals:[{min_tokens:0,max_tokens:100000,input_price:0.000001,output_price:0.000002,cache_write_price:0.00000125,cache_write_1h_price:0.000002},{min_tokens:100000,max_tokens:null,input_price:0.000003,output_price:0.000006,cache_write_price:0.00000375,cache_write_1h_price:0.000006}]}}]}]}});
 await source.getByLabel('Sub2API模型广场JSON',{exact:true}).fill(content);await source.getByRole('button',{name:'测试获取与解析',exact:true}).click();
 const row=source.locator('.source-pricing-result > table > tbody > tr').filter({hasText:'native-tier'});await expect(row.locator('td').last()).toHaveText('可用');await expect(row.getByLabel('缓存写参考 native-tier',{exact:true})).toHaveValue('1h');await expect(row.locator('.tiered-quote-view')).toHaveCount(2);
 await row.locator('.tiered-quote-view').last().locator('summary').click();const tiers=row.locator('.tiered-quote-view').last();await expect(tiers.locator('[data-price-field="cache_write_1h"] b')).toHaveText(['2','6']);await expect(tiers.locator('[data-price-field="cache_write_standard"] b')).toHaveText(['1.25','3.75']);
 await row.getByLabel('缓存写参考 native-tier',{exact:true}).selectOption('1h');await expect(row).toContainText('可用');await expect(row.getByLabel('缓存写参考 native-tier',{exact:true})).toHaveValue('1h');
});
