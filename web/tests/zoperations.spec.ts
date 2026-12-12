import { test, expect } from "./isolated-service";
const admin="foundation-test-admin-"+"a".repeat(32);
test("状态页缓存、按需审计及紧凑手机布局",async({page},info)=>{
 for(const width of [1440,390]){
  await page.setViewportSize({width,height:width===390?844:1000});await page.goto('/admin/#runtime');
  await page.getByLabel('管理员 Key',{exact:true}).fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();
  await expect(page.getByRole('heading',{name:'资源与存储',exact:true})).toBeVisible();
  await expect(page.getByText('进程内存 RSS',{exact:true})).toBeVisible();
  let count=0;const urls:string[]=[];page.on('request',r=>{if(r.url().includes('/api/admin/live/')){count++;urls.push(new URL(r.url()).pathname)}});
  await page.waitForTimeout(1500);expect(count).toBe(0);
  await page.getByRole('button',{name:'刷新',exact:true}).click();await expect(page.getByRole('button',{name:'刷新',exact:true})).toBeEnabled();expect(urls).toEqual(['/api/admin/live/runtime']);
  await page.getByRole('button',{name:'读取最近20条操作',exact:true}).click();
  await expect(page.getByRole('columnheader',{name:'操作',exact:true})).toBeVisible();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  await page.screenshot({path:info.outputPath(`operations-${width}.png`),fullPage:true,animations:'disabled'});
  await page.getByRole('button',{name:'退出',exact:true}).click();
 }
});
