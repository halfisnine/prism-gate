import {saveMapping} from "./pricing-source-helpers";
import {test,expect,type APIRequestContext,type Page} from './isolated-service';
import {quoteSources} from './pricing-source-helpers';
const admin='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${admin}`};
async function live(r:APIRequestContext){return (await(await r.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(r:APIRequestContext,path:string,data:unknown,method='POST'){
 const response=await r.fetch('/api/admin/live/'+path,{headers,data,method});expect(response.status(),await response.text()).toBe(200);return (await response.json()).data;
}
async function login(page:Page){await page.goto('/admin/#models');await page.getByLabel('管理员 Key').fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();}
async function setup(r:APIRequestContext){
 let d=await live(r);const ids:string[]=[];
 for(const [name,amount] of [['来源甲',2],['来源乙',4]] as const){
  d=await write(r,'channels',{draft_revision:d.revision,name,adapter:'newapi',base_url:'https://sources.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const id=d.config.channels.at(-1).id;ids.push(id);
  d=await write(r,`channels/${id}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',group:'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');
  await write(r,`channels/${id}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify({success:true,group_ratio:{default:1},data:[{model_name:'native',quota_type:1,model_price:amount,enable_groups:['default']}]})});
 }
 d=await write(r,'models',{draft_revision:d.revision,public_name:'统一报价模型',protocols:['openai_chat'],channel_id:'',routes:[],channel_bindings:ids.map(id=>({association_id:'',channel_id:id,enabled:true,weight:5,routing_strategy:'round_robin',routes:[{target_route_id:'',downstream_name:'native',enabled:true,weight:7}]})),pricing_enabled:false});
 const m=d.config.models.at(-1);
 d=await write(r,`models/${m.id}/reference`,{draft_revision:d.revision,reference:{billing_type:'request',multiplier:'2',targets:m.channel_bindings.map((b:any,i:number)=>({association_id:b.association_id,target_id:b.routes[0].target_route_id,enabled:i===0,weight:i?'3':'1'}))},price:{billing_type:'request',input:null,output:null,cache_read:null,cache_write:null,per_request:'9',free_confirmed:false}},'PUT');
 return {d,ids,model:m};
}
test('多渠道报价来源可直接进入：选择状态与价格完整可见、全选保留权重、生成结果及手填保存不改路由',async({page,request},info)=>{
 const {d,model,ids}=await setup(request);await login(page);await page.getByLabel('选择报价模型 统一报价模型',{exact:true}).check();await page.getByRole('button',{name:'批量参考定价',exact:true}).click();const modal=page.getByRole('dialog',{name:'批量定价',exact:true});
 await modal.getByRole('button',{name:'选择报价来源（1/2）',exact:true}).click();const group=await quoteSources(modal,'统一报价模型');
 await expect(group.getByRole('columnheader')).toHaveText(['用于计算报价','渠道','目标模型','渠道价格','定价参数','调整后价格','价格权重','状态']);await expect(group).toContainText('不影响目标映射和请求调用');
 await expect(group.locator('tbody tr').first()).toContainText('2 元/次');await expect(group.locator('tbody tr').last()).toContainText('4 元/次');
 await group.getByRole('button',{name:'全部用于计算',exact:true}).click();await expect(group.getByRole('checkbox').first()).toBeChecked();await expect(group.getByRole('checkbox').last()).toBeChecked();for(const [i,v] of ['1','3'].entries())await expect(group.locator('tbody input[aria-label^="价格权重"]').nth(i)).toHaveValue(v);
 await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('7');
 const summary=group.getByLabel('报价计算结果 统一报价模型',{exact:true});await expect(summary).toContainText('已选 2 个报价来源');await expect(summary).toContainText('参考价：3.5 元/次');await expect(summary).toContainText('生成报价：7 元/次');expect(await live(request)).toEqual(d);
 for(const width of [1440,942,390]){await page.setViewportSize({width,height:1000});await group.scrollIntoViewIfNeeded();for(const label of await group.locator('.reference-toolbar > label').all()){expect(await label.evaluate(el=>getComputedStyle(el).flexDirection)).toBe('row');}expect(await group.locator('tbody td').evaluateAll(es=>es.every(e=>getComputedStyle(e).whiteSpace==='nowrap'))).toBe(true);await page.screenshot({path:info.outputPath(`sources-${width}.png`),fullPage:true});}
 await write(request,`channels/${ids[0]}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify({success:true,group_ratio:{default:1},data:[{model_name:'native',quota_type:1,model_price:6,enable_groups:['default']}]})});await modal.getByRole('button',{name:'刷新渠道价格',exact:true}).click();await expect(summary).not.toContainText('生成报价：7');await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('7');page.once('dialog',x=>x.accept());await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('9');
 await group.getByRole('button',{name:'清空选择',exact:true}).click();await expect(group.getByRole('status')).toContainText('未选择报价来源');for(const [i,v] of ['1','3'].entries())await expect(group.locator('tbody input[aria-label^="价格权重"]').nth(i)).toHaveValue(v);await expect(group.locator('.pricing-source-summary')).not.toContainText('生成报价：7');
 await modal.getByLabel('按次正式报价',{exact:true}).fill('8');await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(modal.locator('.batch-operation-feedback')).toContainText('未选择报价来源');await expect(modal.getByLabel('按次正式报价',{exact:true})).toHaveValue('8');
 await saveMapping(modal);await expect(modal).toHaveCount(0);const saved=await live(request);expect(saved.config.models[0].channel_bindings).toEqual(model.channel_bindings);expect(saved.config.models[0].reference_pricing.targets.map((t:any)=>({enabled:t.enabled,weight:t.weight}))).toEqual([{enabled:false,weight:'1'},{enabled:false,weight:'3'}]);expect(saved.config.prices[0].usd_per_request).toBe('8');
});
test('模型定价页统一报价来源用语，全选与清空不重置权重，手动金额和映射保持',async({page,request})=>{
 const {d,model,ids}=await setup(request);await login(page);await page.getByRole('button',{name:'参考定价 统一报价模型',exact:true}).click();const editor=page.locator('.model-composer-dialog');
 await expect(editor.getByRole('columnheader',{name:'用于计算报价',exact:true})).toBeVisible();await editor.getByRole('button',{name:'全部用于计算',exact:true}).click();for(const [i,v] of ['1','3'].entries())await expect(editor.getByLabel('价格权重 native',{exact:true}).nth(i)).toHaveValue(v);
 await editor.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(editor.getByLabel('模型每次报价',{exact:true})).toHaveValue('7');expect(await live(request)).toEqual(d);
 await write(request,`channels/${ids[0]}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify({success:true,group_ratio:{default:1},data:[{model_name:'native',quota_type:1,model_price:6,enable_groups:['default']}]})});await editor.getByRole('button',{name:'刷新渠道价格',exact:true}).click();await expect(editor.locator('.reference-summary')).toHaveCount(0);await expect(editor.getByRole('button',{name:'采用到正式报价',exact:true})).toHaveCount(0);await expect(editor.getByLabel('模型每次报价',{exact:true})).toHaveValue('7');page.once('dialog',x=>x.accept());await editor.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(editor.getByLabel('模型每次报价',{exact:true})).toHaveValue('9');
 await editor.getByRole('button',{name:'清空选择',exact:true}).click();await expect(editor.getByRole('status').filter({hasText:'未选择报价来源'})).toBeVisible();for(const [i,v] of ['1','3'].entries())await expect(editor.getByLabel('价格权重 native',{exact:true}).nth(i)).toHaveValue(v);await editor.getByRole('button',{name:'按来源生成报价',exact:true}).click();await expect(editor.getByRole('alert')).toContainText('未选择报价来源');await expect(editor.getByLabel('模型每次报价',{exact:true})).toHaveValue('9');
 await editor.getByLabel('模型每次报价',{exact:true}).fill('8');await editor.getByRole('button',{name:'保存定价并生效',exact:true}).click();await expect(editor.getByRole('status').filter({hasText:'定价已保存并生效'})).toBeVisible();const saved=await live(request);expect(saved.config.models[0].channel_bindings).toEqual(model.channel_bindings);expect(saved.config.models[0].reference_pricing.targets.every((t:any)=>!t.enabled)).toBe(true);expect(saved.config.prices[0].usd_per_request).toBe('8');
});
