import {test,expect,type APIRequestContext} from './isolated-service';
import {createServer} from 'node:http';
const admin='foundation-test-admin-'+ 'a'.repeat(32), headers={Authorization:`Bearer ${admin}`};
async function live(r:APIRequestContext){return (await (await r.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(r:APIRequestContext,path:string,data:unknown,method='POST'){const res=await r.fetch('/api/admin/live/'+path,{headers,data,method});expect(res.status(),await res.text()).toBe(200);return (await res.json()).data;}
const catalog={success:true,group_ratio:{default:1},data:[
 {model_name:'[次]actually-token',quota_type:0,model_ratio:1,completion_ratio:2,cache_ratio:0,enable_groups:['default']},
 {model_name:'request',quota_type:1,model_price:3,enable_groups:['default']},
 {model_name:'complex',quota_type:0,billing_mode:'tiered_expr',billing_expr:'tier("a",p*1)+tier("b",p*2)',enable_groups:['default']},
 {model_name:'unknown',billing_mode:'future',enable_groups:['default']},
]};
async function channel(r:APIRequestContext,name:string,url:string){let d=await live(r);d=await write(r,'channels',{draft_revision:d.revision,name,adapter:'newapi',base_url:url,enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels.at(-1).id;await write(r,'keys/import',{draft_revision:d.revision,channel_id:ch,format:'single',content:'source-workflow-local'});return ch;}
test('发现按渠道标计费、过滤全选、读取不猜名称，刷新失败保留选择和价格',async({page,request},info)=>{
 let calls=0,fail=false;
 const server=createServer((req,res)=>{res.setHeader('Content-Type','application/json');if(req.url==='/api/pricing'){calls++;res.statusCode=fail?503:200;res.end(JSON.stringify(catalog));}else res.end(JSON.stringify({data:[...catalog.data.map(m=>({id:m.model_name})),{id:'missing'}]}));});
 await new Promise<void>(r=>server.listen(0,'127.0.0.1',r));const addr=server.address();if(!addr||typeof addr==='string')throw Error('listen');
 try{
 const url=`http://127.0.0.1:${addr.port}`,a=await channel(request,'计费-A',url),b=await channel(request,'计费-B',url);
 let d=await live(request);
 for(const id of [a,b]){d=await write(request,`channels/${id}/pricing-source`,{draft_revision:d.revision,source:{mode:id===a?'remote':'import',url:id===a?url+'/api/pricing':'',group:'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');await write(request,`channels/${id}/pricing-snapshots`,{draft_revision:d.revision,...(id===b?{content:JSON.stringify({...catalog,data:[{model_name:'[次]actually-token',quota_type:1,model_price:9,enable_groups:['default']}]})}:{})});}
 const before=await live(request);expect(calls).toBe(1);
 await page.goto('/admin/#models');await page.getByLabel('管理员 Key').fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();await page.getByRole('button',{name:'新增模型',exact:true}).click();const editor=page.locator('.model-composer-dialog');
 await editor.getByLabel('绑定渠道1',{exact:true}).selectOption(a);await editor.getByRole('button',{name:'批量发现添加',exact:true}).click();let modal=page.getByRole('dialog',{name:'下游模型发现',exact:true});
 const rows=modal.locator('tbody tr');await expect(rows).toHaveCount(5);await expect(rows.filter({hasText:'[次]actually-token'}).locator('td').nth(2)).toHaveText('按量');await expect(rows.filter({hasText:'complex'}).locator('td').nth(2)).toHaveText('复杂计费');await expect(rows.filter({hasText:'unknown'}).locator('td').nth(2)).toHaveText('未知');expect(calls).toBe(1);
 await modal.getByLabel('发现计费方式').selectOption('token');await expect(rows).toHaveCount(1);await modal.getByRole('button',{name:'全选',exact:true}).click();await modal.getByLabel('发现计费方式').selectOption('request');await modal.getByRole('button',{name:'全选',exact:true}).click();await expect(modal.getByText('已选2个',{exact:true})).toBeVisible();
 await modal.getByRole('button',{name:'获取价格信息',exact:true}).click();await expect.poll(()=>calls).toBe(2);await expect(modal.getByRole('button',{name:'获取价格信息',exact:true})).toBeEnabled();await expect(modal.getByText('已选2个',{exact:true})).toBeVisible();
 fail=true;await modal.getByRole('button',{name:'获取价格信息',exact:true}).click();await expect(modal.getByText(/价格读取失败：/)).toBeVisible();await expect(modal.getByText('已选2个',{exact:true})).toBeVisible();await expect(rows).toHaveCount(1);
 await modal.getByRole('button',{name:'关闭',exact:true}).click();await editor.getByLabel('绑定渠道1',{exact:true}).selectOption(b);await editor.getByRole('button',{name:'批量发现添加',exact:true}).click();modal=page.getByRole('dialog',{name:'下游模型发现',exact:true});await expect(modal.locator('tbody tr').filter({hasText:'[次]actually-token'}).locator('td').nth(2)).toHaveText('按次');
 for(const width of [1440,390]){await page.setViewportSize({width,height:844});expect(await modal.locator('tbody td').evaluateAll(c=>c.every(e=>getComputedStyle(e).whiteSpace==='nowrap'))).toBe(true);await page.screenshot({path:info.outputPath(`discovery-billing-${width}.png`),fullPage:true});}
 expect(await live(request)).toEqual(before);
 }finally{server.closeAllConnections();await new Promise<void>(r=>server.close(()=>r()));}
});
test('批量来源价不依赖参与或计算，读取和关闭不修改正式报价',async({page,request})=>{
 const ch=await channel(request,'来源独立','http://127.0.0.1:1');let d=await live(request);d=await write(request,`channels/${ch}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',group:'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');await write(request,`channels/${ch}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify(catalog)});const before=await live(request);
 await page.goto('/admin/#channels');await page.getByLabel('管理员 Key').fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();await page.getByRole('button',{name:'批量映射 来源独立',exact:true}).click();const batch=page.getByRole('dialog',{name:'批量映射定价',exact:true});await batch.getByRole('button',{name:'从价格目录添加',exact:true}).click();const row=batch.locator('.batch-row').first();await expect(row.locator('.batch-source-price [data-price-field] b')).toHaveText(['2','4','0','未提供']);await batch.getByRole('button',{name:'高级设置',exact:true}).click();await expect(row.getByLabel('目标参与参考1',{exact:true})).not.toBeChecked();expect(await live(request)).toEqual(before);
});
