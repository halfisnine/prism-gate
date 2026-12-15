import {test,expect,type APIRequestContext} from './isolated-service';
const admin='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${admin}`};
async function read(r:APIRequestContext,path:string){const res=await r.get('/api/admin/live/'+path,{headers});expect(res.status()).toBe(200);return(await res.json()).data;}

test('主动登录只记一次成功审计，刷新读取不重复，退出重登追加且配置不变',async({page,request},info)=>{
 const before=await read(request,'draft');await page.goto('/admin/#runtime');
 await page.getByLabel('管理员 Key',{exact:true}).fill('wrong-admin');await page.getByRole('button',{name:'登录',exact:true}).click();await expect(page.getByRole('alert')).toContainText('凭证无效');expect((await read(request,'audits')).items).toEqual([]);
 await page.getByLabel('管理员 Key',{exact:true}).fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();await expect(page.getByRole('heading',{name:'系统状态',exact:true})).toBeVisible();
 let items=(await read(request,'audits')).items;expect(items).toHaveLength(1);expect(items[0]).toMatchObject({action:'admin.login',entity_id:'admin',entity_name:'管理控制台',details:{client_ip:'127.0.0.1'}});expect(JSON.stringify(items)).not.toContain(admin);
 await page.reload();await expect(page.getByRole('heading',{name:'系统状态',exact:true})).toBeVisible();await page.getByRole('button',{name:'刷新',exact:true}).click();expect((await read(request,'audits')).items).toHaveLength(1);
 const card=page.getByRole('region',{name:'操作审计',exact:true});await card.getByRole('button',{name:'读取最近20条操作',exact:true}).click();const row=card.locator('tbody tr').first();await expect(row).toContainText('管理员登录');await expect(row).toContainText('来源 127.0.0.1');
 for(const width of [1440,390]){await page.setViewportSize({width,height:1000});expect(await row.locator('td').evaluateAll(es=>es.every(e=>getComputedStyle(e).whiteSpace==='nowrap'))).toBe(true);expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);await card.screenshot({path:info.outputPath(`login-audit-${width}.png`)});}
 await page.setViewportSize({width:1440,height:1000});await row.getByText('标识',{exact:true}).click();await expect(row.locator('details')).toContainText('连接来源 IP');
 await page.getByRole('button',{name:'退出',exact:true}).click();expect((await read(request,'audits')).items).toHaveLength(1);await page.getByLabel('管理员 Key',{exact:true}).fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();await expect(page.getByRole('heading',{name:'系统状态',exact:true})).toBeVisible();
 items=(await read(request,'audits')).items;expect(items).toHaveLength(2);expect(items[0].id).toBeGreaterThan(items[1].id);expect(await read(request,'draft')).toEqual(before);
});

test('登录审计接口失败或断网不进入控制台且不保存凭据，重试成功',async({page,request})=>{
 await page.goto('/admin/');await page.getByLabel('管理员 Key',{exact:true}).fill(admin);
 await page.route('**/api/admin/live/session',r=>r.fulfill({status:503,contentType:'application/json',body:JSON.stringify({error:{message:'审计暂不可用'}})}));await page.getByRole('button',{name:'登录',exact:true}).click();await expect(page.getByRole('alert')).toContainText('审计暂不可用');expect(await page.evaluate(()=>sessionStorage.length)).toBe(0);await expect(page.getByRole('heading',{name:'管理员登录',exact:true})).toBeVisible();
 await page.unroute('**/api/admin/live/session');await page.route('**/api/admin/live/session',r=>r.abort());await page.getByRole('button',{name:'登录',exact:true}).click();await expect(page.getByRole('alert')).toContainText('无法连接服务');expect(await page.evaluate(()=>sessionStorage.length)).toBe(0);expect((await read(request,'audits')).items).toHaveLength(0);
 await page.unroute('**/api/admin/live/session');await page.getByRole('button',{name:'登录',exact:true}).click();await expect(page.getByRole('heading',{name:'运行概览',exact:true})).toBeVisible();expect((await read(request,'audits')).items).toHaveLength(1);
});
