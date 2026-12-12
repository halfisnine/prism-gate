import {test,expect} from "./isolated-service";
const admin="foundation-test-admin-"+"a".repeat(32),headers={Authorization:`Bearer ${admin}`};
test("紧凑模型工具栏：未定价禁用、混选仅改已定价、全局报价预览及筛选取消",async({page,request},info)=>{
 const live=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;
 const write=async(path:string,data:unknown,method='POST')=>{const response=await request.fetch('/api/admin/live/'+path,{headers,method,data});expect(response.status(),await response.text()).toBe(200);return(await response.json()).data;};
 let d=await live();d=await write('channels',{draft_revision:d.revision,name:'footer-channel',adapter:'newapi',base_url:'https://example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels.at(-1).id;
 for(const [name,priced]of [['footer-unpriced',false],['footer-token',true],['footer-request',true]]as const){
  d=await write('models',{draft_revision:d.revision,public_name:name,channel_id:ch,protocols:['openai_chat'],routing_strategy:'round_robin',routes:[{downstream_name:'target',enabled:true,weight:1}],...(priced?{price:{billing_type:name.endsWith('request')?'request':'token',input_usd_per_million:'2',output_usd_per_million:'4',usd_per_request:'0.1',cache_read_usd_per_million:null,cache_write_usd_per_million:null,free_confirmed:false}}:{})});
 }
 const original=d;
 await page.goto('/admin/#models');await page.getByLabel('管理员 Key',{exact:true}).fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();
 await expect(page.locator('.model-workspace-footer')).toBeVisible();expect((await page.locator('.model-workspace-footer').boundingBox())!.height).toBeLessThanOrEqual(36);
 await expect(page.getByLabel('模型批量操作',{exact:true})).toHaveCount(0);await expect(page.locator('.model-inline-save-bar')).toHaveCount(0);
 await expect(page.locator('.model-toolbar-right').getByLabel('定价筛选',{exact:true})).toBeVisible();
 await page.getByLabel('搜索模型',{exact:true}).fill('footer-');
 const bulk=page.getByLabel('模型批量操作',{exact:true});
 await page.getByLabel('选择报价模型 footer-unpriced',{exact:true}).check();await expect(bulk).toContainText('可改价 0 个');await expect(bulk.getByRole('button',{name:/批量改价/})).toBeDisabled();await expect(bulk).toContainText('请在模型编辑中开启');
 await page.getByLabel('选择报价模型 footer-token',{exact:true}).check();await expect(bulk).toContainText('已选 2 个模型');await expect(bulk.getByRole('button',{name:'批量改价 1',exact:true})).toBeEnabled();
 await page.getByLabel('定价筛选',{exact:true}).selectOption('unpriced');await expect(page.getByLabel('选择报价模型 footer-token',{exact:true})).toHaveCount(0);await expect(bulk).toContainText('筛选外 1 个');
 await bulk.getByRole('button',{name:'批量改价 1',exact:true}).click();const batch=page.getByRole('dialog',{name:'批量改价',exact:true});await expect(batch.getByRole('status')).toContainText('已跳过 1 个未定价模型');await expect(batch.getByLabel('批量选择 footer-unpriced',{exact:true})).toHaveCount(0);
 await batch.getByLabel('调整哪项报价',{exact:true}).selectOption('output_usd_per_million');await batch.getByLabel('怎么调整',{exact:true}).selectOption('multiply');await batch.getByLabel('批量数值',{exact:true}).fill('2');await batch.getByRole('button',{name:'计算预览',exact:true}).click();await expect(batch).toContainText('4 → 8');
 expect(await live()).toEqual(original);await batch.getByRole('button',{name:'取消',exact:true}).click();expect(await live()).toEqual(original);
 await bulk.getByRole('button',{name:'批量改价 1',exact:true}).click();await batch.getByLabel('调整哪项报价',{exact:true}).selectOption('output_usd_per_million');await batch.getByLabel('怎么调整',{exact:true}).selectOption('multiply');await batch.getByLabel('批量数值',{exact:true}).fill('2');
 const payloads:any[]=[];page.on('request',r=>{if(r.url().endsWith('/prices/apply'))payloads.push(r.postDataJSON());});
 await batch.getByRole('button',{name:'计算预览',exact:true}).click();await batch.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(batch).toHaveCount(0);
 d=await live();const unpriced=d.config.models.find((m:any)=>m.public_name==='footer-unpriced'),token=d.config.models.find((m:any)=>m.public_name==='footer-token');expect(d.config.prices.some((p:any)=>p.model_id===unpriced.id)).toBe(false);expect(d.config.prices.find((p:any)=>p.model_id===token.id).output_usd_per_million).toBe('8');expect(payloads[0].model_ids).toEqual([token.id]);
 await page.getByLabel('定价筛选',{exact:true}).selectOption('request');await expect(page.getByLabel('选择报价模型 footer-request',{exact:true})).toBeVisible();await expect(page.getByLabel('选择报价模型 footer-token',{exact:true})).toHaveCount(0);
 await page.getByRole('button',{name:'报价同步预览',exact:true}).click();const sync=page.getByRole('dialog',{name:'报价同步预览',exact:true});await expect(sync.getByRole('status')).toHaveText(`共 ${d.config.models.length} 个模型 · 输出 ${d.config.prices.length} 个模型报价 · 跳过 ${d.config.models.length-d.config.prices.length} 个未定价模型`);await expect(sync).toContainText('footer-token');await expect(sync).toContainText('footer-request');await expect(sync).toContainText('不受列表勾选或筛选影响');await sync.getByRole('button',{name:'关闭',exact:true}).click();
 await page.getByLabel('定价筛选',{exact:true}).selectOption('all');await page.getByLabel('选择报价模型 footer-unpriced',{exact:true}).check();
 await page.screenshot({path:info.outputPath('footer-desktop.png'),fullPage:true});await page.setViewportSize({width:390,height:844});await expect(page.locator('.sidebar')).not.toBeInViewport();expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);await page.screenshot({path:info.outputPath('footer-mobile.png'),fullPage:true});
 await bulk.getByRole('button',{name:'取消选择',exact:true}).click();await expect(bulk).toHaveCount(0);expect((await page.locator('.model-workspace-footer').boundingBox())!.height).toBeLessThanOrEqual(36);await page.screenshot({path:info.outputPath('footer-idle-mobile.png'),fullPage:true});expect(await live()).toEqual(d);
});
