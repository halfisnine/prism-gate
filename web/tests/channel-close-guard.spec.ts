import {test,expect,type APIRequestContext,type Page} from './isolated-service';
const admin='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${admin}`};
async function live(r:APIRequestContext){return(await(await r.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(r:APIRequestContext,path:string,data:unknown,method='POST'){
 const response=await r.fetch('/api/admin/live/'+path,{headers,method,data});expect(response.status(),await response.text()).toBe(200);return(await response.json()).data;
}
async function login(page:Page){await page.goto('/admin/#channels');await page.getByLabel('管理员 Key',{exact:true}).fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();}

for(const mode of ['none','remote','import'])test(`缓存旧价格来源时未编辑关闭无误报，真实编辑仍受保护：${mode}`,async({page,request},info)=>{
 test.setTimeout(60000);
 let d=await live(request);
 for(const name of ['关闭保护A','关闭保护B'])d=await write(request,'channels',{draft_revision:d.revision,name,adapter:'newapi',base_url:'https://close.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});
 const [ch,other]=d.config.channels,stale=structuredClone(d);
 if(mode!=='none')d=await write(request,`channels/${ch.id}/pricing-source`,{draft_revision:d.revision,source:{mode,url:mode==='remote'?'https://prices.example.test/api/pricing':'',group:'default',units_per_cny:'2',display_multiplier:'1'},headers:{'X-Source-Test':'close-guard-fixture'}},'PUT');
 else {
  // Also cover an old page which remembers a source the current channel lacks.
  stale.config.channels[0].pricing_source={mode:'remote',url:'https://old.example.test/api/pricing',group:'default',units_per_cny:'3',display_multiplier:'1'};
 }
 await page.route('**/api/admin/live/draft',async route=>{if(route.request().method()==='GET')await route.fulfill({status:200,contentType:'application/json',body:JSON.stringify({data:stale})});else await route.continue();});
 const prompts:string[]=[];page.on('dialog',async dialog=>{prompts.push(dialog.message());await dialog.dismiss();});
 const mutations:string[]=[];page.on('request',r=>{if(r.url().includes('/api/admin/live/')&&!['GET','HEAD'].includes(r.method()))mutations.push(r.method()+' '+new URL(r.url()).pathname);});
 await login(page);await expect(page.getByRole('button',{name:'新增渠道',exact:true})).toBeVisible();
 // Explicit login now writes its audit; subsequent clean closes still write nothing.
 expect(mutations.splice(0)).toEqual(['POST /api/admin/live/session']);
 const editor=page.getByRole('dialog',{name:'渠道配置与凭据池',exact:true});
 const open=async()=>{await page.locator('.channel-group').filter({hasText:ch.name}).getByRole('button',{name:'渠道设置',exact:true}).click();await expect(editor).toBeVisible();};
 for(const close of ['x','backdrop','escape','return','source']){
  await open();
  await expect(editor.locator('.dialog-footer:visible')).not.toContainText('有未保存');
  if(close==='x')await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();
  if(close==='backdrop')await page.mouse.click(4,4);
  if(close==='escape')await page.keyboard.press('Escape');
  if(close==='return')await editor.getByRole('button',{name:'返回渠道列表',exact:true}).click();
  if(close==='source'){
   await editor.getByRole('button',{name:'价格来源',exact:true}).click();
   const source=editor.getByRole('region',{name:'渠道价格来源',exact:true});
   for(const width of [1440,390]){await page.setViewportSize({width,height:1000});await expect(source.getByRole('button',{name:'保存来源配置',exact:true})).toBeVisible();await editor.screenshot({path:info.outputPath(`unchanged-${mode}-${width}.png`),animations:'disabled'});}
   await page.setViewportSize({width:1440,height:1000});await source.getByRole('button',{name:'关闭',exact:true}).click();
  }
  await expect(editor).toBeHidden();expect(prompts).toEqual([]);
 }
 // Channel switches must not mistake a snapshot difference for a local edit.
 await open();await editor.getByLabel('Key所属渠道',{exact:true}).selectOption(other.id);await expect(editor.locator('.dialog-heading')).toContainText(other.name);expect(prompts).toEqual([]);await editor.getByLabel('Key所属渠道',{exact:true}).selectOption(ch.id);await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();await expect(editor).toBeHidden();expect(prompts).toEqual([]);
 // Basic fields and source fields still protect real edits, and reverting clears them.
 await open();await editor.getByRole('button',{name:'基本配置',exact:true}).click();const name=editor.getByLabel('渠道名称',{exact:true});await name.fill('实际修改名称');await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();await expect(editor).toBeVisible();expect(prompts.splice(0)).toHaveLength(1);await name.fill(ch.name);
 await editor.getByRole('button',{name:'价格来源',exact:true}).click();const source=editor.getByRole('region',{name:'渠道价格来源',exact:true}),unit=source.getByLabel('渠道金额换算',{exact:true});const original=await unit.inputValue();await unit.fill('9');await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();await expect(editor).toBeVisible();expect(prompts.splice(0)).toHaveLength(1);await unit.fill(original);await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();await expect(editor).toBeHidden();expect(prompts).toEqual([]);
 expect(mutations).toEqual([]);expect(await live(request)).toEqual(d);
 // Saving establishes a new local baseline; a clean close must be silent.
 await open();await editor.getByRole('button',{name:'价格来源',exact:true}).click();await source.getByLabel('渠道金额换算',{exact:true}).fill('4');await source.getByRole('button',{name:'保存来源配置',exact:true}).click();await expect(source.getByRole('status')).toContainText('价格来源已保存');await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();await expect(editor).toBeHidden();expect(prompts).toEqual([]);expect((await live(request)).config.channels[0].pricing_source.units_per_cny).toBe('4');
});

test('来源保存失败保留关闭保护，恢复原值后可直接关闭',async({page,request})=>{
 let d=await live(request);d=await write(request,'channels',{draft_revision:d.revision,name:'保存失败关闭保护',adapter:'newapi',base_url:'https://close.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels[0];
 d=await write(request,`channels/${ch.id}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',group:'default',units_per_cny:'2',display_multiplier:'1'}},'PUT');
 await login(page);await page.getByRole('button',{name:'渠道设置',exact:true}).click();const editor=page.getByRole('dialog',{name:'渠道配置与凭据池',exact:true});await editor.getByRole('button',{name:'价格来源',exact:true}).click();const source=editor.getByRole('region',{name:'渠道价格来源',exact:true}),unit=source.getByLabel('渠道金额换算',{exact:true});await unit.fill('3');
 await page.route(`**/channels/${ch.id}/pricing-source`,route=>route.fulfill({status:503,contentType:'application/json',body:JSON.stringify({error:{code:'unavailable',message:'来源保存失败测试'}})}));
 await source.getByRole('button',{name:'保存来源配置',exact:true}).click();await expect(source.getByRole('alert')).toBeVisible();await expect(unit).toHaveValue('3');const prompts:string[]=[];page.on('dialog',async dialog=>{prompts.push(dialog.message());await dialog.dismiss();});await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();await expect(editor).toBeVisible();expect(prompts.splice(0)).toHaveLength(1);
 await unit.fill('2');await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();await expect(editor).toBeHidden();expect(prompts).toEqual([]);expect(await live(request)).toEqual(d);
});
