import {saveMapping} from "./pricing-source-helpers";
import {test, expect, type APIRequestContext, type Page} from './isolated-service';
const admin = 'foundation-test-admin-' + 'a'.repeat(32), headers = {Authorization: `Bearer ${admin}`};
async function live(r: APIRequestContext) {return (await (await r.get('/api/admin/live/draft', {headers})).json()).data;}
async function write(r: APIRequestContext, path: string, data: unknown, method = 'POST') {
  const response = await r.fetch('/api/admin/live/' + path, {headers, method, data});
  expect(response.status(), await response.text()).toBe(200); return (await response.json()).data;
}
async function setup(r: APIRequestContext) {
  const d = await live(r);
  return write(r, 'channels', {draft_revision:d.revision, name:'渠道页签验收', adapter:'newapi', base_url:'https://source.example.test', enabled:true, protocols:['openai_chat'], timeouts:{}, error_rules:[]});
}
async function login(p: Page) {await p.goto('/admin/#channels'); await p.getByLabel('管理员 Key').fill(admin); await p.getByRole('button', {name:'登录', exact:true}).click();}

test('渠道价格来源页签：顺序、按钮、输入保留、独立保存、快照与关闭保护', async ({page, request}, info) => {
  let d = await setup(request); const ch = d.config.channels[0];
  await login(page);
  const card = page.locator('.channel-group').filter({hasText:ch.name});
  for (const name of ['渠道设置','挂载模型','删除']) {
    const button = name === '删除' ? card.getByRole('button', {name:`删除渠道 ${ch.name}`,exact:true}) : card.getByRole('button',{name,exact:true});
    await expect(button.locator('svg')).toHaveCount(0);
  }
  await expect(card.getByRole('button',{name:`批量映射 ${ch.name}`,exact:true})).toHaveText('批量映射定价');
  await expect(card.getByRole('button',{name:/价格来源/})).toHaveCount(0);
  await card.getByRole('button',{name:'渠道设置',exact:true}).click();
  const editor = page.getByRole('dialog',{name:'渠道配置与凭据池',exact:true}), source = editor.getByRole('region',{name:'渠道价格来源',exact:true});
  await expect(editor.locator('.channel-tabs > button')).toHaveText(['凭据与 Key 池','基本配置','价格来源','渠道质量','调度策略','请求头与 IP','错误处理']);
  await editor.getByRole('button',{name:'基本配置',exact:true}).click();
  await editor.getByLabel('渠道名称',{exact:true}).fill('渠道改名暂存');
  await editor.getByRole('button',{name:'价格来源',exact:true}).click();
  await source.getByLabel('价格来源模式',{exact:true}).selectOption('import');
  await source.getByLabel('渠道金额换算',{exact:true}).fill('20');
  const json = JSON.stringify({success:true,group_ratio:{default:1},data:[{model_name:'tab-model',quota_type:1,model_price:2,enable_groups:['default']}]});
  await source.getByLabel('NewAPI价格JSON',{exact:true}).fill(json);
  await editor.getByRole('button',{name:'基本配置',exact:true}).click();
  await expect(editor.getByLabel('渠道名称',{exact:true})).toHaveValue('渠道改名暂存');
  await expect(editor.getByRole('button',{name:'保存并生效',exact:true})).toBeDisabled();
  await editor.getByRole('button',{name:'价格来源',exact:true}).click();
  await expect(source.getByLabel('渠道金额换算',{exact:true})).toHaveValue('20');
  await expect(source.getByLabel('NewAPI价格JSON',{exact:true})).toHaveValue(json);
  page.once('dialog', async dialog => {expect(dialog.message()).toContain('价格来源'); await dialog.dismiss();});
  await source.getByRole('button',{name:'关闭',exact:true}).click();
  await expect(editor).toBeVisible(); expect(await live(request)).toEqual(d);
  await source.getByRole('button',{name:'保存来源配置',exact:true}).click();
  await expect(source.getByRole('status')).toContainText('价格来源已保存');
  d = await live(request); expect(d.config.channels[0].name).toBe(ch.name); expect(d.config.channels[0].pricing_source.units_per_cny).toBe('20');
  await source.getByRole('button',{name:'测试获取与解析',exact:true}).click();
  await expect(source.locator('.reference-result tbody tr')).toContainText('tab-model');
  await source.getByRole('button',{name:'导入价格快照',exact:true}).click();
  await expect(source.getByRole('status')).toContainText('价格快照已保存');
  expect(await live(request)).toEqual(d);
  for (const width of [1440,390]) {
    await page.setViewportSize({width,height:844});
    expect(await editor.evaluate(e=>e.scrollWidth<=e.clientWidth)).toBe(true);
    expect(await source.locator('.reference-result td').evaluateAll(cells=>cells.every(c=>getComputedStyle(c).whiteSpace==='nowrap'))).toBe(true);
    await expect(source.getByRole('button',{name:'保存来源配置',exact:true})).toBeVisible();
    await page.screenshot({path:info.outputPath(`channel-source-tab-${width}.png`)});
  }
  await editor.getByRole('button',{name:'基本配置',exact:true}).click();
  await saveMapping(editor); await expect(editor).toHaveCount(0);
  d = await live(request); expect(d.config.channels[0].name).toBe('渠道改名暂存'); expect(d.config.channels[0].pricing_source.units_per_cny).toBe('20');
  await page.getByRole('button',{name:'渠道设置',exact:true}).click(); await editor.getByRole('button',{name:'价格来源',exact:true}).click();
  await expect(source.getByLabel('渠道金额换算',{exact:true})).toHaveValue('20');
});

test('渠道来源页签：Key保存后可保存来源，外部来源修改409保留输入', async ({page, request}) => {
  let d = await setup(request); const ch = d.config.channels[0];
  await login(page); await page.getByRole('button',{name:'渠道设置',exact:true}).click();
  const editor = page.getByRole('dialog',{name:'渠道配置与凭据池',exact:true}), source = editor.getByRole('region',{name:'渠道价格来源',exact:true});
  await editor.getByRole('button',{name:'价格来源',exact:true}).click(); await source.getByLabel('渠道金额换算',{exact:true}).fill('3');
  await editor.getByRole('button',{name:'凭据与 Key 池',exact:true}).click();
  await editor.getByRole('button',{name:'导入 Key',exact:true}).click();
  const importer = page.getByRole('dialog',{name:/导入.*Key/});
  await importer.getByLabel('Key凭证内容',{exact:true}).fill('tab-test-key');
  await importer.getByRole('button',{name:'导入并生效',exact:true}).click();
  await expect(importer.getByRole('status')).toContainText('新增1');
  await importer.getByRole('button',{name:'关闭',exact:true}).click();
  await expect(importer).toHaveCount(0);
  await editor.getByRole('button',{name:'价格来源',exact:true}).click();
  await source.getByRole('button',{name:'保存来源配置',exact:true}).click(); await expect(source.getByRole('status')).toContainText('价格来源已保存');
  d = await live(request); expect(d.config.channels[0].pricing_source.units_per_cny).toBe('3');
  await source.getByLabel('渠道金额换算',{exact:true}).fill('4');
  d = await write(request, `channels/${ch.id}/pricing-source`, {draft_revision:d.revision, source:{...d.config.channels[0].pricing_source, units_per_cny:'5'}}, 'PUT');
  const [response] = await Promise.all([page.waitForResponse(r=>r.url().endsWith('/pricing-source')&&r.request().method()==='PUT'), source.getByRole('button',{name:'保存来源配置',exact:true}).click()]);
  expect(response.status()).toBe(409); await expect(source.getByRole('alert')).toContainText('输入已保留');
  await expect(source.getByLabel('渠道金额换算',{exact:true})).toHaveValue('4'); expect(await live(request)).toEqual(d);
});

test('新建与不支持价格来源的渠道提示', async ({page, request}) => {
  await login(page); await page.getByRole('button',{name:'新增渠道',exact:true}).click();
  let editor = page.getByRole('dialog',{name:'新增下游渠道',exact:true}); await editor.getByRole('button',{name:'价格来源',exact:true}).click();
  await expect(editor.getByText('请先保存渠道，再配置价格来源。',{exact:true})).toBeVisible();
  await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();
  let d = await live(request); await write(request,'channels',{draft_revision:d.revision,name:'非NewAPI渠道',adapter:'openai_compatible',base_url:'https://api.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});
  await page.reload(); await page.getByRole('button',{name:'渠道设置',exact:true}).click();
  editor = page.getByRole('dialog',{name:'渠道配置与凭据池',exact:true}); await editor.getByRole('button',{name:'价格来源',exact:true}).click();
  await expect(editor.getByText('当前 NewAPI 和 Sub2API 渠道支持价格来源。',{exact:true})).toBeVisible();
});


test('已保存导入来源：仅JSON编辑也有关闭保护，导入成功后解除未保存标记', async ({page, request}) => {
  let d = await setup(request); const ch = d.config.channels[0];
  d = await write(request, `channels/${ch.id}/pricing-source`, {draft_revision:d.revision,source:{mode:'import',group:'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');
  await login(page); await page.getByRole('button',{name:'渠道设置',exact:true}).click();
  const editor = page.getByRole('dialog',{name:'渠道配置与凭据池',exact:true}), source = editor.getByRole('region',{name:'渠道价格来源',exact:true});
  await editor.getByRole('button',{name:'价格来源',exact:true}).click();
  await source.getByLabel('NewAPI价格JSON',{exact:true}).fill(JSON.stringify({success:true,group_ratio:{default:1},data:[{model_name:'json-only',quota_type:1,model_price:1,enable_groups:['default']}]}));
  page.once('dialog',async dialog=>{expect(dialog.message()).toContain('价格来源');await dialog.dismiss();});
  await source.getByRole('button',{name:'关闭',exact:true}).click();await expect(editor).toBeVisible();
  await editor.getByRole('button',{name:'基本配置',exact:true}).click();await expect(editor.getByRole('button',{name:'保存并生效',exact:true})).toBeDisabled();
  await editor.getByRole('button',{name:'价格来源',exact:true}).click();await source.getByRole('button',{name:'保存来源配置',exact:true}).click();
  await expect(source.getByRole('status')).toContainText('价格来源已保存');
  await editor.getByRole('button',{name:'基本配置',exact:true}).click();await expect(editor.getByRole('button',{name:'保存并生效',exact:true})).toBeDisabled();
  await editor.getByRole('button',{name:'价格来源',exact:true}).click();await source.getByRole('button',{name:'导入价格快照',exact:true}).click();
  await expect(source.getByRole('status')).toContainText('价格快照已保存');
  await editor.getByRole('button',{name:'基本配置',exact:true}).click();await expect(editor.getByRole('button',{name:'保存并生效',exact:true})).toBeEnabled();
  await editor.getByRole('button',{name:'价格来源',exact:true}).click();await source.getByLabel('NewAPI价格JSON',{exact:true}).fill(' \n ');
  await editor.getByRole('button',{name:'基本配置',exact:true}).click();await expect(editor.getByRole('button',{name:'保存并生效',exact:true})).toBeEnabled();
  const dialogs:string[]=[];page.on('dialog',async dialog=>{dialogs.push(dialog.message());await dialog.dismiss();});
  await editor.getByRole('button',{name:'关闭弹窗',exact:true}).click();await expect(editor).toHaveCount(0);expect(dialogs).toEqual([]);
});
