import {test,expect,type APIRequestContext,type Page} from './isolated-service';
const admin='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${admin}`};
async function live(r:APIRequestContext){return(await(await r.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(r:APIRequestContext,path:string,data:unknown,method='PATCH'){
 const response=await r.fetch('/api/admin/live/'+path,{headers,method,data});expect(response.status(),await response.text()).toBe(200);return(await response.json()).data;
}
async function login(page:Page){await page.goto('/admin/#settings');await page.getByLabel('管理员 Key',{exact:true}).fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();await page.getByRole('button',{name:'错误处理',exact:true}).click();}
async function add(page:Page,name:string){await page.getByRole('button',{name:'添加欠费识别规则',exact:true}).click();const modal=page.getByRole('dialog',{name:'新增欠费识别规则',exact:true});await modal.getByLabel('规则1名称',{exact:true}).fill(name);await modal.getByLabel('规则1错误码',{exact:true}).fill('wallet_empty');await modal.getByRole('button',{name:'暂存规则',exact:true}).click();await expect(modal).not.toBeVisible();}
async function save(page:Page){await page.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(page.locator('.settings-save-bar')).toContainText('已保存');}

test('全局按类型保存、旧渠道不继承、双入口切换模式和测试来源',async({page,request},info)=>{
 test.setTimeout(60000);
 let d=await live(request);d=await write(request,'channels',{draft_revision:d.revision,name:'global-quota-channel',adapter:'sub2api',base_url:'https://quota.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]},'POST');const ch=d.config.channels[0];
 await login(page);await page.getByLabel('错误处理配置范围',{exact:true}).selectOption('');await page.getByLabel('全局欠费规则渠道类型',{exact:true}).selectOption('sub2api');await add(page,'共享欠费码');
 // Cancelling a type or scope switch keeps staged input.
 page.once('dialog',dialog=>dialog.dismiss());await page.getByLabel('全局欠费规则渠道类型',{exact:true}).selectOption('newapi');await expect(page.getByLabel('全局欠费规则渠道类型',{exact:true})).toHaveValue('sub2api');await expect(page.locator('.quota-rule-card')).toContainText('共享欠费码');
 page.once('dialog',dialog=>dialog.dismiss());await page.getByLabel('错误处理配置范围',{exact:true}).selectOption(ch.id);await expect(page.getByLabel('错误处理配置范围',{exact:true})).toHaveValue('');
 await page.getByRole('button',{name:'测试欠费识别',exact:true}).click();await page.getByLabel('欠费测试正文',{exact:true}).fill('{"error":{"code":"wallet_empty"}}');await page.getByRole('button',{name:'执行欠费识别测试',exact:true}).click();await expect(page.getByLabel('欠费识别测试结果',{exact:true})).toContainText('来自全局');expect((await live(request)).config.settings.global_quota_rules).toBeUndefined();
 await save(page);d=await live(request);expect(d.config.settings.global_quota_rules.sub2api).toHaveLength(1);expect(d.config.settings.global_quota_rules.newapi).toBeUndefined();expect(d.config.channels[0]).toEqual(ch);
 await page.getByLabel('启用欠费规则 共享欠费码',{exact:true}).uncheck();page.once('dialog',dialog=>dialog.accept());await page.getByLabel('全局欠费规则渠道类型',{exact:true}).selectOption('newapi');await expect(page.locator('.quota-rule-card')).toHaveCount(0);await page.getByLabel('全局欠费规则渠道类型',{exact:true}).selectOption('sub2api');await expect(page.getByLabel('启用欠费规则 共享欠费码',{exact:true})).toBeChecked();
 await page.getByLabel('错误处理配置范围',{exact:true}).selectOption(ch.id);await expect(page.getByLabel('欠费识别方式',{exact:true})).toHaveValue('local');await expect(page.locator('.quota-inherited')).toHaveCount(0);
 await page.getByLabel('欠费识别方式',{exact:true}).selectOption('inherit');await expect(page.locator('.quota-inherited')).toContainText('共享欠费码');await expect(page.locator('.quota-inherited button')).toHaveCount(0);
 await page.getByRole('button',{name:'测试欠费识别',exact:true}).click();await page.getByLabel('欠费测试正文',{exact:true}).fill('{"error":{"code":"wallet_empty"}}');await page.getByRole('button',{name:'执行欠费识别测试',exact:true}).click();await expect(page.getByLabel('欠费识别测试结果',{exact:true})).toContainText('来自全局');
 for(const width of [1440,390]){await page.setViewportSize({width,height:1000});expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);await page.screenshot({path:info.outputPath(`global-quota-${width}.png`),fullPage:true,animations:"disabled"});}
 await save(page);expect((await live(request)).config.channels[0].quota_mode).toBe('inherit');
 await page.getByLabel('错误处理配置范围',{exact:true}).selectOption('');await expect(page.locator('.settings-content')).toContainText('影响 1 个');
 await page.setViewportSize({width:1440,height:1000});await page.getByRole('link',{name:'渠道管理',exact:true}).click();await page.locator('.channel-group').filter({hasText:ch.name}).getByRole('button',{name:'渠道设置',exact:true}).click();const editor=page.getByRole('dialog',{name:'渠道配置与凭据池',exact:true});await editor.getByRole('button',{name:'错误处理',exact:true}).click();await expect(editor.getByLabel('欠费识别方式',{exact:true})).toHaveValue('inherit');await expect(editor.locator('.quota-inherited')).toContainText('共享欠费码');
 await add(page,'本渠道欠费码');await editor.getByRole('button',{name:'测试欠费识别',exact:true}).click();await editor.getByLabel('欠费测试正文',{exact:true}).fill('{"error":{"code":"wallet_empty"}}');await editor.getByRole('button',{name:'执行欠费识别测试',exact:true}).click();await expect(editor.getByLabel('欠费识别测试结果',{exact:true})).toContainText('来自本渠道');
 await editor.getByLabel('欠费识别方式',{exact:true}).selectOption('disabled');await expect(editor.getByLabel('欠费识别测试结果',{exact:true})).not.toBeVisible();await editor.getByRole('button',{name:'执行欠费识别测试',exact:true}).click();await expect(editor.getByLabel('欠费识别测试结果',{exact:true})).toContainText('未确认欠费');await editor.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(editor).not.toBeVisible();
 d=await live(request);expect(d.config.channels[0].quota_mode).toBe('disabled');expect(d.config.channels[0].quota_rules).toHaveLength(1);expect(d.config.settings.global_quota_rules.sub2api).toHaveLength(1);
 await page.reload();await page.locator('.channel-group').filter({hasText:ch.name}).getByRole('button',{name:'渠道设置',exact:true}).click();await editor.getByRole('button',{name:'错误处理',exact:true}).click();await expect(editor.getByLabel('欠费识别方式',{exact:true})).toHaveValue('disabled');await expect(editor.locator('.quota-rule-card')).toContainText('本渠道欠费码');
});

test('全局规则保存失败与版本冲突保留输入，重载后配置无误',async({page,request})=>{
 await login(page);await page.getByLabel('错误处理配置范围',{exact:true}).selectOption('');await add(page,'未保存规则');
 await page.route('**/api/admin/live/draft',async route=>{if(route.request().method()==='PATCH')await route.fulfill({status:503,contentType:'application/json',body:JSON.stringify({error:{code:'unavailable',message:'测试保存失败'}})});else await route.continue();});
 await page.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(page.getByRole('alert')).toBeVisible();await expect(page.locator('.quota-rule-card')).toContainText('未保存规则');expect((await live(request)).config.settings.global_quota_rules).toBeUndefined();await page.unroute('**/api/admin/live/draft');
 let d=await live(request);await write(request,'draft',{draft_revision:d.revision,settings:{...d.config.settings,model_discovery_cache_minutes:21}});const pending=page.waitForResponse(r=>r.url().endsWith('/live/draft')&&r.request().method()==='PATCH');await page.getByRole('button',{name:'保存并生效',exact:true}).click();expect((await pending).status()).toBe(409);await expect(page.locator('.quota-rule-card')).toContainText('未保存规则');expect((await live(request)).config.settings.global_quota_rules).toBeUndefined();
 page.on('dialog',dialog=>dialog.accept());await page.reload();await page.getByRole('button',{name:'错误处理',exact:true}).click();await page.getByLabel('错误处理配置范围',{exact:true}).selectOption('');await expect(page.locator('.quota-rule-card')).toHaveCount(0);
});
