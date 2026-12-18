import {test,expect} from './isolated-service';
const key='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${key}`};
test('批量改名跨页选择、累计应用、预览不写、失败保留、冲突与原子保存',async({page,request},info)=>{
 test.setTimeout(60000);
 const live=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;
 async function write(path:string,data:unknown){const r=await request.post('/api/admin/live/'+path,{headers,data});expect(r.status(),await r.text()).toBe(200);return(await r.json()).data;}
 let d=await live();d=await write('channels',{draft_revision:d.revision,name:'改名渠道',adapter:'newapi',base_url:'https://rename.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels[0].id;
 for(let i=1;i<=51;i++)d=await write('models',{draft_revision:d.revision,public_name:`old-${String(i).padStart(2,'0')}`,channel_id:ch,protocols:['openai_chat'],routing_strategy:'round_robin',routes:[{downstream_name:`native-${i}`,enabled:true,weight:1}],price:{billing_type:'request',currency:'CNY',usd_per_request:'0.1'}});
 const before=structuredClone(d);await page.goto('/admin/#models');await page.getByLabel('管理员 Key').fill(key);await page.getByRole('button',{name:'登录',exact:true}).click();
 await page.getByLabel('选择报价模型 old-01',{exact:true}).check();await page.getByRole('button',{name:'下一页',exact:true}).click();await page.getByLabel('选择报价模型 old-51',{exact:true}).check();
 await page.getByRole('button',{name:'批量改名（2）',exact:true}).click();let modal=page.getByRole('dialog',{name:'批量改名',exact:true});await expect(modal.getByRole('row')).toHaveCount(3);
 // Preview-only typing changes neither the applied names nor close protection.
 await modal.getByLabel('批量查找文本',{exact:true}).fill('old-');await modal.getByLabel('批量替换文本',{exact:true}).fill('seen-');
 await expect(modal.getByLabel('改名结果 old-01',{exact:true})).toHaveValue('seen-01');await expect(modal.getByLabel('改名结果 old-01',{exact:true})).toHaveAttribute('data-applied-name','old-01');await expect(modal.getByRole('button',{name:'保存并生效',exact:true})).toBeDisabled();expect(await live()).toEqual(before);
 // Opening and closing without applied edits must not prompt.
 const unexpectedDialog=()=>{throw Error('无修改却提示放弃');};page.once('dialog',unexpectedDialog);await modal.getByRole('button',{name:'取消',exact:true}).click();await expect(modal).toBeHidden();page.removeListener('dialog',unexpectedDialog);
 await page.getByRole('button',{name:'批量改名（2）',exact:true}).click();modal=page.getByRole('dialog',{name:'批量改名',exact:true});
 await modal.getByLabel('批量查找文本',{exact:true}).fill('old-');await modal.getByLabel('批量替换文本',{exact:true}).fill('new-');await expect(modal.getByLabel('改名结果 old-01',{exact:true})).toHaveValue('new-01');await expect(modal.getByLabel('改名结果 old-01',{exact:true})).toHaveAttribute('data-applied-name','old-01');await modal.getByLabel('改名结果 old-01',{exact:true}).fill('manual-01');await modal.getByRole('button',{name:'应用文本替换',exact:true}).click();await expect(modal.getByLabel('改名结果 old-01',{exact:true})).toHaveValue('manual-01');await expect(modal.getByLabel('改名结果 old-51',{exact:true})).toHaveValue('new-51');await modal.getByLabel('改名结果 old-01',{exact:true}).fill('new-01');
 await modal.getByLabel('批量改名方式',{exact:true}).selectOption('prefix');await modal.getByLabel('批量添加前缀',{exact:true}).fill('公开-');await expect(modal.getByLabel('改名结果 old-01',{exact:true})).toHaveValue('公开-new-01');await expect(modal.getByLabel('改名结果 old-01',{exact:true})).toHaveAttribute('data-applied-name','new-01');await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal.getByRole('alert')).toContainText('预览尚未应用');await modal.getByRole('button',{name:'应用添加前缀',exact:true}).click();await modal.getByRole('button',{name:'应用添加前缀',exact:true}).click();
 const first=modal.getByLabel('改名结果 old-01',{exact:true}),last=modal.getByLabel('改名结果 old-51',{exact:true});await expect(first).toHaveValue('公开-公开-new-01');await expect(last).toHaveValue('公开-公开-new-51');await expect(first).not.toHaveAttribute('data-name-preview','true');expect(await live()).toEqual(before);
 for(const width of [1440,390]){await page.setViewportSize({width,height:1000});expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);expect(await modal.locator('tbody td').evaluateAll(es=>es.every(e=>getComputedStyle(e).whiteSpace==='nowrap'))).toBe(true);await page.screenshot({path:info.outputPath(`rename-${width}.png`)});}
 await page.setViewportSize({width:1440,height:1000});const save=modal.getByRole('button',{name:'保存并生效',exact:true});
 await first.fill('old-02');await save.click();await expect(modal.getByRole('alert')).toContainText('重复');expect(await live()).toEqual(before);await first.fill('公开-公开-new-01');
 await page.route('**/api/admin/live/models/batch-rename',r=>r.abort(),{times:1});await save.click();await expect(modal.getByRole('alert')).toContainText('输入已保留');await expect(first).toHaveValue('公开-公开-new-01');
 // Genuine concurrent config update; stale save must be rejected without renaming.
 const external=await write('models/batch-rename',{draft_revision:d.revision,items:[{model_id:d.config.models[1].id,public_name:'external-02'}]});await save.click();await expect(modal.getByRole('alert')).toContainText('配置已被其他操作修改');expect(await live()).toEqual(external);await expect(first).toHaveValue('公开-公开-new-01');
 page.once('dialog',x=>x.accept());await modal.getByRole('button',{name:'取消',exact:true}).click();await expect(modal).toBeHidden();await page.getByRole('button',{name:'刷新',exact:true}).click();await expect(page.getByLabel('选择报价模型 external-02',{exact:true})).toBeVisible();await expect(page.getByRole('button',{name:'刷新',exact:true})).toBeEnabled();
 // Reopen after refreshing and perform an actual atomic save.
 await page.getByRole('button',{name:'批量改名（2）',exact:true}).click();modal=page.getByRole('dialog',{name:'批量改名',exact:true});await expect(modal).toBeVisible();await modal.getByLabel('批量改名方式',{exact:true}).selectOption('prefix');await modal.getByLabel('批量添加前缀',{exact:true}).fill('done-');await modal.getByRole('button',{name:'应用添加前缀',exact:true}).click();await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toBeHidden();
 d=await live();expect(d.revision).toBe(external.revision+1);for(const m of d.config.models){const old=external.config.models.find((v:any)=>v.id===m.id);expect({...m,public_name:old.public_name}).toEqual(old);expect(m.public_name).toBe(['old-01','old-51'].includes(old.public_name)?'done-'+old.public_name:old.public_name);}expect(d.config.prices).toEqual(external.config.prices);
 await page.getByPlaceholder('搜索对外模型、渠道、下游目标…').fill('done-');await expect(page.getByLabel('选择报价模型 done-old-01',{exact:true})).toBeVisible();await expect(page.getByLabel('选择报价模型 done-old-51',{exact:true})).toBeVisible();
});

test('刷新配置和列表期间锁定批量操作，完成后保留选择并可打开改名',async({page,request})=>{
 const live=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;
 async function write(path:string,data:unknown){const r=await request.post('/api/admin/live/'+path,{headers,data});expect(r.status(),await r.text()).toBe(200);return(await r.json()).data;}
 let d=await live();d=await write('channels',{draft_revision:d.revision,name:'刷新渠道',adapter:'newapi',base_url:'https://refresh.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const channel=d.config.channels[0].id;
 for(const name of ['refresh-a','refresh-b'])d=await write('models',{draft_revision:d.revision,public_name:name,channel_id:channel,protocols:['openai_chat'],routing_strategy:'round_robin',routes:[{downstream_name:name,enabled:true,weight:1}],price:{currency:'CNY',billing_type:'request',usd_per_request:'0.1'}});
 await page.goto('/admin/#models');await page.getByLabel('管理员 Key').fill(key);await page.getByRole('button',{name:'登录',exact:true}).click();
 for(const name of ['refresh-a','refresh-b'])await page.getByLabel('选择报价模型 '+name,{exact:true}).check();
 const rename=page.getByRole('button',{name:'批量改名（2）',exact:true}),refresh=page.getByRole('button',{name:'刷新',exact:true});
 await expect(rename).toBeEnabled();
 await page.getByRole('button',{name:'编辑报价 refresh-a',exact:true}).click();
 const quote=page.locator('.model-inline-price-editor input').first(),billing=page.locator('.model-inline-price-editor select').first();
 await expect(quote).toBeEnabled();await expect(billing).toBeEnabled();
 d=await write('models/batch-rename',{draft_revision:d.revision,items:[{model_id:d.config.models[0].id,public_name:'refresh-current'}]});
 let releaseDraft!:()=>void,releaseModels!:()=>void,releaseFilter!:()=>void;
 const draftGate=new Promise<void>(resolve=>releaseDraft=resolve),modelsGate=new Promise<void>(resolve=>releaseModels=resolve),filterGate=new Promise<void>(resolve=>releaseFilter=resolve);
 let modelsStarted!:()=>void;const modelRequest=new Promise<void>(resolve=>modelsStarted=resolve);
 let filterStarted!:()=>void;const filterRequest=new Promise<void>(resolve=>filterStarted=resolve);let draftReleased=false;
 await page.route('**/api/admin/live/draft',async route=>{await draftGate;await route.continue();});
 await page.route('**/api/admin/live/models?*',async route=>{if(draftReleased){modelsStarted();await modelsGate;}else{filterStarted();await filterGate;}await route.continue();});
 try{
  await refresh.click();
  await expect(rename).toBeDisabled();await expect(refresh).toBeDisabled();
  await expect(quote).toBeDisabled();await expect(billing).toBeDisabled();
  // A filter request finishing must not unlock actions while the config read is pending.
  await page.getByLabel('搜索模型',{exact:true}).fill('refresh');await filterRequest;
  const filtered=page.waitForResponse(r=>new URL(r.url()).pathname==='/api/admin/live/models');releaseFilter();await filtered;
  await expect(page.getByLabel('选择报价模型 refresh-current',{exact:true})).toBeVisible();
  await expect(rename).toBeDisabled();await expect(refresh).toBeDisabled();
  await expect(quote).toBeDisabled();await expect(billing).toBeDisabled();
  draftReleased=true;releaseDraft();await modelRequest;
  await expect(rename).toBeDisabled();await expect(refresh).toBeDisabled();
  releaseModels();
  await expect(page.getByLabel('选择报价模型 refresh-current',{exact:true})).toBeVisible();
  await expect(rename).toBeEnabled();await rename.click();
  const modal=page.getByRole('dialog',{name:'批量改名',exact:true});await expect(modal.getByLabel('批量改名方式',{exact:true})).toBeVisible();
  await expect(modal.getByRole('row')).toHaveCount(3);await expect(modal.getByLabel('改名结果 refresh-current',{exact:true})).toHaveValue('refresh-current');
  await modal.getByRole('button',{name:'取消',exact:true}).click();await expect(modal).toBeHidden();
  // Refresh still reloads the list when the configuration revision has not changed.
  const reloaded=page.waitForResponse(r=>new URL(r.url()).pathname==='/api/admin/live/models'&&r.request().method()==='GET');
  await refresh.click();await reloaded;await expect(rename).toBeEnabled();
  // A failed configuration read unlocks actions and preserves the last rows/selection.
  await page.route('**/api/admin/live/draft',route=>route.abort(),{times:1});await refresh.click();await expect(page.getByRole('alert')).toBeVisible();await expect(rename).toBeEnabled();
  await expect(page.getByLabel('选择报价模型 refresh-current',{exact:true})).toBeChecked();expect(await live()).toEqual(d);
  await expect(quote).toBeEnabled();await expect(billing).toBeEnabled();await quote.fill('0.2');
  await expect(page.getByRole('button',{name:'保存并生效',exact:true})).toBeEnabled();
  await expect(page.getByRole('button',{name:'放弃修改',exact:true})).toBeEnabled();await page.getByRole('button',{name:'放弃修改',exact:true}).click();
  await expect(quote).toHaveValue('0.1');await expect(refresh).toBeEnabled();expect(await live()).toEqual(d);
 }finally{releaseDraft();releaseModels();releaseFilter();await page.unrouteAll({behavior:'wait'});}
});
