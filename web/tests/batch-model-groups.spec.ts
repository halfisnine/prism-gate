import {test,expect} from './isolated-service';
const key='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${key}`};
test('五种处理、同名归组、当前系数、隐藏渠道权重和整批保存',async({page,request},info)=>{
 const live=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;
 async function write(path:string,data:unknown,method='POST'){const r=await request.fetch('/api/admin/live/'+path,{headers,data,method});expect(r.status(),await r.text()).toBe(200);return(await r.json()).data;}
 let d=await live();const channels:string[]=[];
 for(let i=0;i<2;i++){
  d=await write('channels',{draft_revision:d.revision,name:`模型组渠道${i}`,adapter:'newapi',base_url:'https://groups.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const id=d.config.channels.at(-1).id;channels.push(id);
  d=await write(`channels/${id}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',group:'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');
  await write(`channels/${id}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify({success:true,group_ratio:{default:1},data:[['native-new1',1],['native-new2',3],['native-single',4],['native-weighted',2],['native-append',4],['hidden',6],['native-skip',9]].map(([name,price])=>({model_name:name,quota_type:1,model_price:price,enable_groups:['default']}))})});
 }
 const route=(name:string)=>({target_route_id:'',downstream_name:name,enabled:true,weight:7});
 const binding=(ch:string,name:string)=>({association_id:'',channel_id:ch,enabled:true,weight:5,routing_strategy:'weighted',routes:[route(name)]});
 for(const [name,bindings,multiplier]of [['ui-single',[binding(channels[0],'native-single')],'3'],['ui-weighted',[binding(channels[0],'native-weighted'),binding(channels[1],'hidden')],'5']]as const){
  d=await write('models',{draft_revision:d.revision,public_name:name,protocols:['openai_chat'],channel_id:'',routes:[],channel_strategy:'weighted',channel_bindings:bindings});const m=d.config.models.at(-1);
  d=await write(`models/${m.id}/reference`,{draft_revision:d.revision,reference:{billing_type:'request',multiplier,targets:m.channel_bindings.flatMap((b:any)=>b.routes.map((t:any)=>({association_id:b.association_id,target_id:t.target_route_id,enabled:true,weight:'1'})))},price:{billing_type:'request',input:null,output:null,cache_read:null,cache_write:null,per_request:'0.1',free_confirmed:false}},'PUT');
 }
 const before=structuredClone(d),weighted=before.config.models.find((m:any)=>m.public_name==='ui-weighted');
 await page.goto('/admin/#channels');await page.getByLabel('管理员 Key').fill(key);await page.getByRole('button',{name:'登录',exact:true}).click();await page.getByRole('button',{name:'批量映射 模型组渠道0',exact:true}).click();
 const modal=page.getByRole('dialog',{name:'批量映射定价',exact:true});
  await modal.getByRole("button",{name:"高级设置",exact:true}).click();
  if(await modal.locator(".batch-rename-tools").count()) await modal.locator(".batch-rename-tools > summary").click();
 await modal.getByLabel('批量查找文本',{exact:true}).fill('native');await modal.getByLabel('批量替换文本',{exact:true}).fill('public');
 await modal.getByText('手工输入目标模型（尚未验证调用权限）',{exact:true}).click();await modal.getByLabel('批量目标模型',{exact:true}).fill('native-new1\nnative-new2\nnative-single\nnative-weighted\nnative-append\nnative-skip');await modal.getByRole('button',{name:'添加手工目标',exact:true}).click();
 const names=['ui-new-group','ui-new-group','ui-single','ui-weighted','ui-weighted','ui-skip'];for(let i=0;i<names.length;i++)await modal.getByLabel(`批量对外名字${i+1}`,{exact:true}).fill(names[i]);
 for(const[i,action]of ['create','create','modify','weighted','append','create'].entries())await expect(modal.getByLabel(`批量同名处理${i+1}`,{exact:true})).toHaveValue(action);
 await modal.getByLabel('批量同名处理6',{exact:true}).selectOption('skip');
 await expect(modal.getByLabel('目标参与参考3',{exact:true})).toBeChecked();await expect(modal.getByLabel('目标价格权重3',{exact:true})).toHaveValue('1');
 await expect(modal.getByLabel('批量建议系数',{exact:true})).toHaveValue('');await expect(modal.getByLabel('批量建议系数',{exact:true})).toHaveAttribute('placeholder','多个值');
 await modal.getByLabel('批量建议系数',{exact:true}).fill('2');
 for(const i of [1,2,5])await modal.getByLabel(`目标参与参考${i}`,{exact:true}).check();
 await modal.getByLabel('目标价格权重1',{exact:true}).fill('0.5');await modal.getByLabel('目标价格权重2',{exact:true}).fill('1.5');
 await expect(modal.getByRole('region',{name:'正式报价：ui-new-group',exact:true})).toHaveCount(1);
 await modal.getByRole('button',{name:'采用选中行建议价',exact:true}).click();
 await expect(modal.getByRole('region',{name:'正式报价：ui-new-group',exact:true}).getByLabel('按次正式报价',{exact:true})).toHaveValue('5');
 await expect(modal.getByRole('region',{name:'正式报价：ui-single',exact:true}).getByLabel('按次正式报价',{exact:true})).toHaveValue('8');
 await expect(modal.getByRole('region',{name:'正式报价：ui-weighted',exact:true}).getByLabel('按次正式报价',{exact:true})).toHaveValue('8');
 await modal.locator('.batch-group-container > summary').click();const detail=modal.locator('.batch-model-groups details').filter({has:page.locator('summary',{hasText:'ui-weighted'})});await detail.locator('summary').click();await expect(detail).toContainText('hidden');await expect(detail).toContainText('模型组渠道1');await expect(detail.getByLabel('模型建议系数 ui-weighted',{exact:true})).toHaveValue('2');
 await page.screenshot({path:info.outputPath('groups-desktop.png'),fullPage:true});
 await modal.locator('.batch-group-container > summary').click();await page.setViewportSize({width:390,height:844});
 expect(await modal.locator('.batch-row > td').evaluateAll(es=>es.every(e=>getComputedStyle(e).whiteSpace==='nowrap'))).toBe(true);
 for(const row of await modal.locator('.batch-row').all())expect((await row.boundingBox())!.height).toBeLessThanOrEqual(54);
 expect(await modal.locator('.batch-table-scroll').evaluate(e=>e.scrollWidth>e.clientWidth)).toBe(true);await page.screenshot({path:info.outputPath('groups-mobile.png'),fullPage:true});
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);
 d=await live();expect(d.revision).toBe(before.revision+1);expect(d.config.models.some((m:any)=>m.public_name==='ui-skip')).toBe(false);
 const grouped=d.config.models.find((m:any)=>m.public_name==='ui-new-group');expect(grouped.channel_bindings[0].routes.length).toBe(2);expect(d.config.prices.filter((p:any)=>p.model_id===grouped.id)).toHaveLength(1);
 const saved=d.config.models.find((m:any)=>m.id===weighted.id);expect(saved.channel_bindings[0].association_id).toBe(weighted.channel_bindings[0].association_id);expect(saved.channel_bindings[0].routes[0]).toEqual(weighted.channel_bindings[0].routes[0]);expect(saved.channel_bindings[1]).toEqual(weighted.channel_bindings[1]);expect(saved.reference_pricing.multiplier).toBe('2');expect(saved.repricing_required??false).toBe(false);
});
test('关闭当前参考参与后仍能保存原建议，原来源变化继续阻止保存',async({page,request})=>{
 const live=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;
 async function write(path:string,data:unknown,method='POST'){const r=await request.fetch('/api/admin/live/'+path,{headers,data,method});expect(r.status(),await r.text()).toBe(200);return(await r.json()).data;}
 let d=await live();d=await write('channels',{draft_revision:d.revision,name:'依据独立校验渠道',adapter:'newapi',base_url:'https://basis.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels.at(-1).id;
 d=await write(`channels/${ch}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',group:'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');
 const content=JSON.stringify({success:true,group_ratio:{default:1},data:[{model_name:'basis-native',quota_type:1,model_price:2,enable_groups:['default']}]});await write(`channels/${ch}/pricing-snapshots`,{draft_revision:d.revision,content});
 await page.goto('/admin/#channels');await page.getByLabel('管理员 Key').fill(key);await page.getByRole('button',{name:'登录',exact:true}).click();await page.getByRole('button',{name:'批量映射 依据独立校验渠道',exact:true}).click();
 const modal=page.getByRole('dialog',{name:'批量映射定价',exact:true});
  await modal.getByRole("button",{name:"高级设置",exact:true}).click();
  if(await modal.locator(".batch-rename-tools").count()) await modal.locator(".batch-rename-tools > summary").click();await modal.getByLabel('批量查找文本',{exact:true}).fill('native');await modal.getByLabel('批量替换文本',{exact:true}).fill('public');await modal.getByText('手工输入目标模型（尚未验证调用权限）',{exact:true}).click();await modal.getByLabel('批量目标模型',{exact:true}).fill('basis-native');await modal.getByRole('button',{name:'添加手工目标',exact:true}).click();
 await modal.getByLabel('目标参与参考1',{exact:true}).check();await modal.getByRole('button',{name:'采用选中行建议价',exact:true}).click();await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('2');
 await modal.getByLabel('目标参与参考1',{exact:true}).uncheck();await modal.getByRole('button',{name:'使用已有快照计算',exact:true}).click();await expect(modal.getByRole('status').filter({hasText:'预览完成'})).toBeVisible();
 await write(`channels/${ch}/pricing-snapshots`,{draft_revision:d.revision,content});
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal.getByRole('alert')).toContainText('快照已变化');expect((await live()).revision).toBe(d.revision);await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('2');
 // Explicitly re-adopt current sources, then disable only the current rule.
 await modal.getByLabel('目标参与参考1',{exact:true}).check();page.once('dialog',x=>x.accept());await modal.getByRole('button',{name:'采用选中行建议价',exact:true}).click();await modal.getByLabel('目标参与参考1',{exact:true}).uncheck();await modal.getByRole('button',{name:'使用已有快照计算',exact:true}).click();await expect(modal.getByRole('status').filter({hasText:'预览完成'})).toBeVisible();
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);
 d=await live();const m=d.config.models.find((m:any)=>m.public_name==='basis-public'),price=d.config.prices.find((p:any)=>p.model_id===m.id);expect(m.reference_pricing.targets[0].enabled).toBe(false);expect(price.usd_per_request).toBe('2');expect(price.reference_evidence.items).toHaveLength(1);expect(price.reference_evidence.rule.targets[0].enabled).toBe(true);
});
