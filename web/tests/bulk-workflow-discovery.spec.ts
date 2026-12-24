import {test,expect} from './isolated-service';
import {createServer} from 'node:http';
const key='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${key}`};
test('发现与价格目录按当前渠道筛选未映射或已映射目标，普通/正则搜索、错误、选择与单行',async({page,request},info)=>{
 // Exercise the real timeout without depending on regex-engine speed or backtracking optimizations.
 await page.addInitScript(()=>{
  const NativeWorker=window.Worker;
  const state={stalled:0,terminated:0};
  (window as any).__searchTimeoutFixture=state;
  window.Worker=class extends NativeWorker{
   private stalled=false;
   override postMessage(message:any,options?:Transferable[]|StructuredSerializeOptions){
    if(message?.query==='^timeout-fixture$'){this.stalled=true;state.stalled++;return;}
    if(Array.isArray(options))super.postMessage(message,options);else super.postMessage(message,options);
   }
   override terminate(){if(this.stalled){this.stalled=false;state.terminated++;}super.terminate();}
  };
 });
 const names=['mapped-a','mapped-disabled','mapped-only-b','fresh-flash','fresh-pro'];const provider=createServer((req,res)=>{res.setHeader('Content-Type','application/json');res.end(JSON.stringify({data:names.map(id=>({id}))}));});await new Promise<void>(r=>provider.listen(0,'127.0.0.1',r));const addr=provider.address();if(!addr||typeof addr==='string')throw Error('provider');
 try{
 const live=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;async function write(path:string,data:unknown,method='POST'){const r=await request.fetch('/api/admin/live/'+path,{headers,data,method});expect(r.status(),await r.text()).toBe(200);return(await r.json()).data;}
 let d=await live();const ids:string[]=[];for(const name of ['当前渠道','其他渠道']){d=await write('channels',{draft_revision:d.revision,name,adapter:'newapi',base_url:`http://127.0.0.1:${addr.port}`,enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});ids.push(d.config.channels.at(-1).id);}
 for(let i=0;i<2;i++){d=await write('models',{draft_revision:d.revision,public_name:'external-'+i,channel_id:ids[i],routes:[{target_route_id:'',downstream_name:i?'mapped-only-b':'mapped-a',enabled:true,weight:1},...(!i?[{target_route_id:'',downstream_name:'mapped-disabled',enabled:false,weight:1}]:[])],protocols:['openai_chat'],routing_strategy:'round_robin'});}
 await write('keys/import',{draft_revision:d.revision,channel_id:ids[0],format:'single',content:'fake-local-discovery-key'});d=await live();d=await write(`channels/${ids[0]}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',group:'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');await write(`channels/${ids[0]}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify({success:true,group_ratio:{default:1},data:names.map(model_name=>({model_name,quota_type:1,model_price:1,enable_groups:['default']}))})});
 const before=await live();await page.goto('/admin/#channels');await page.getByLabel('管理员 Key').fill(key);await page.getByRole('button',{name:'登录',exact:true}).click();await page.getByRole('button',{name:'批量映射 当前渠道',exact:true}).click();const batch=page.getByRole('dialog',{name:'批量映射定价',exact:true});
 for(const catalog of [false,true]){
 await batch.getByRole('button',{name:catalog?'从价格目录添加':'从渠道发现选择',exact:true}).click();const modal=page.getByRole('dialog',{name:catalog?'价格目录模型选择':'下游模型发现',exact:true}),label=catalog?'选择目录模型 ':'选择发现模型 ';
 await expect(modal.getByLabel(label+'mapped-only-b',{exact:true})).toBeVisible();await expect(modal.getByLabel(label+'mapped-a',{exact:true})).toHaveCount(0);
 await modal.getByLabel('当前渠道映射筛选',{exact:true}).selectOption('all');await expect(modal.getByLabel(label+'mapped-a',{exact:true})).toBeVisible();
 await modal.getByLabel(label+'fresh-flash',{exact:true}).check();
 await modal.getByLabel('当前渠道映射筛选',{exact:true}).selectOption('mapped');await expect(modal.locator('tbody tr')).toHaveCount(2);
 await expect(modal.getByLabel(label+'mapped-a',{exact:true})).toBeVisible();await expect(modal.getByLabel(label+'mapped-disabled',{exact:true})).toBeVisible();await expect(modal.getByLabel(label+'mapped-only-b',{exact:true})).toHaveCount(0);
 await expect(modal.getByRole('button',{name:'取消全选',exact:true})).toBeDisabled();
 const mappedSearch=modal.getByLabel(catalog?'搜索下游模型':'搜索发现模型',{exact:true});await mappedSearch.fill('MAPPED-A');await expect(modal.locator('tbody tr')).toHaveCount(1);await mappedSearch.fill('only-b');await expect(modal.locator('tbody tr')).toHaveCount(0);
 await modal.getByLabel('下游模型搜索模式',{exact:true}).selectOption('regex');await mappedSearch.fill('^mapped-(a|disabled)$');await expect(modal.locator('tbody tr')).toHaveCount(2);await mappedSearch.fill('^mapped-only-b$');await expect(modal.locator('tbody tr')).toHaveCount(0);await mappedSearch.fill('');await modal.getByLabel('下游模型搜索模式',{exact:true}).selectOption('plain');
 await modal.getByLabel('当前渠道映射筛选',{exact:true}).selectOption('unmapped');await expect(modal.getByLabel(label+'mapped-disabled',{exact:true})).toHaveCount(0);
 await modal.getByLabel('下游模型搜索模式',{exact:true}).selectOption('regex');const search=modal.getByLabel(catalog?'搜索下游模型':'搜索发现模型',{exact:true});await search.fill('^fresh-(flash|pro)$');await expect(modal.locator('tbody tr')).toHaveCount(2);await modal.getByRole('button',{name:'全选',exact:true}).click();
 await search.fill('[');await expect(modal.getByRole('alert')).toContainText('正则表达式无效');await expect(modal.getByRole('button',{name:catalog?'将所选加入批量列表':'将所选加入目标路由',exact:true})).toBeDisabled();await search.fill('^fresh-flash$');await expect(modal.locator('tbody tr')).toHaveCount(1);
 const expectedTimeouts=catalog?2:1;
 await search.fill('^timeout-fixture$');await expect(modal.getByRole('alert')).toContainText('耗时过长');
 expect(await page.evaluate(()=>(window as any).__searchTimeoutFixture)).toEqual({stalled:expectedTimeouts,terminated:expectedTimeouts});
 await expect(modal.getByRole('button',{name:catalog?'将所选加入批量列表':'将所选加入目标路由',exact:true})).toBeDisabled();
 await search.fill('^fresh-flash$');await expect(modal.locator('tbody tr')).toHaveCount(1);await expect(modal.getByRole('alert')).toHaveCount(0);
 if(catalog){await modal.getByRole('button',{name:'取消全选',exact:true}).click();await modal.getByRole('button',{name:'全选',exact:true}).click();await search.fill('^fresh-pro$');await expect(modal.locator('tbody tr')).toHaveCount(1);await modal.getByRole('button',{name:'全选',exact:true}).click();await expect(modal).toContainText('已选 2 个');}
 for(const width of [1440,390]){await page.setViewportSize({width,height:1000});expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);expect(await modal.locator('td').evaluateAll(cells=>cells.every(c=>getComputedStyle(c).whiteSpace==='nowrap'))).toBe(true);await page.screenshot({path:info.outputPath(`${catalog?'catalog':'discovery'}-${width}.png`)});}
 if(catalog){await modal.getByRole('button',{name:'将所选加入批量列表',exact:true}).click();await expect(batch.getByLabel('批量对外名字1',{exact:true})).toHaveValue('fresh-flash');await expect(batch.getByLabel('批量对外名字2',{exact:true})).toHaveValue('fresh-pro');}else await modal.getByRole('button',{name:'关闭',exact:true}).click();
 }
 expect(await live()).toEqual(before);
 }finally{provider.closeAllConnections();await new Promise<void>(r=>provider.close(()=>r()));}
});
