import { test, expect, type APIRequestContext } from './isolated-service';

const admin = 'foundation-test-admin-' + 'a'.repeat(32);
const headers = { Authorization: `Bearer ${admin}` };
async function live(request: APIRequestContext) {
  const response = await request.get('/api/admin/live/draft', { headers });
  expect(response.status()).toBe(200);
  return (await response.json()).data;
}

for (const entry of ['channels', 'models']) test(`未编辑新模型直接关闭，真实修改及恢复原值的关闭保护：${entry}`, async ({ page, request }, info) => {
  test.setTimeout(60000);
  let d = await live(request);
  const response = await request.post('/api/admin/live/channels', { headers, data: {
    draft_revision: d.revision, name: '挂载关闭检查', adapter: 'newapi',
    base_url: 'https://model-close.example.test', enabled: true,
    protocols: ['openai_chat', 'openai_responses'], timeouts: {}, error_rules: [],
  } });
  expect(response.status()).toBe(200);
  d = await live(request);
  const prompts: string[] = [], mutations: string[] = [];
  page.on('dialog', async dialog => { prompts.push(dialog.message()); await dialog.dismiss(); });
  page.on('request', r => { if (r.url().includes('/api/admin/live/') && !['GET', 'HEAD'].includes(r.method())) mutations.push(r.method() + ' ' + new URL(r.url()).pathname); });
  await page.goto(`/admin/#${entry}`);
  await page.getByLabel('管理员 Key', { exact: true }).fill(admin);
  await page.getByRole('button', { name: '登录', exact: true }).click();
  await expect(page.getByRole('button', { name: entry === 'channels' ? '挂载模型' : '新增模型', exact: true })).toBeVisible();
  expect(mutations.splice(0)).toEqual(['POST /api/admin/live/session']);
  const editor = page.locator('.model-composer-dialog');
  const open = async () => {
    await page.getByRole('button', { name: entry === 'channels' ? '挂载模型' : '新增模型', exact: true }).click();
    await expect(editor).toBeVisible();
  };
  for (const method of ['x', 'backdrop', 'escape', 'cancel', 'pricing']) {
    await open();
    if (method === 'pricing') {
      await editor.getByRole('tab', { name: /^定价/ }).click();
      await expect(editor.getByText('请先保存目标映射，再计算或保存定价。当前定价输入会保留。', { exact: true })).toBeVisible();
      await editor.getByRole('button', { name: '保存定价并生效', exact: true }).click();
      await expect(editor.getByRole('alert')).toContainText('先保存目标映射');
    }
    if (method === 'x' || method === 'pricing') await editor.getByRole('button', { name: '关闭弹窗', exact: true }).click();
    if (method === 'backdrop') await page.mouse.click(2, 2);
    if (method === 'escape') await page.keyboard.press('Escape');
    if (method === 'cancel') await editor.getByRole('button', { name: '取消', exact: true }).click();
    expect(prompts).toEqual([]);
    await expect(editor).toHaveCount(0);
  }
  await open();
  const name = editor.getByLabel('对外模型名称', { exact: true });
  const target = editor.getByLabel('渠道1目标模型1', { exact: true });
  for (const input of [name, target]) {
    await input.fill('真实未保存输入');
    await expect(editor.getByRole('tab', { name: /^目标映射/ })).toContainText('未保存');
    await editor.getByRole('button', { name: '关闭弹窗', exact: true }).click();
    expect(prompts.splice(0)).toHaveLength(1);
    await expect(editor).toBeVisible();
    await expect(input).toHaveValue('真实未保存输入');
    await input.fill('');
    await expect(editor.getByRole('tab', { name: /^目标映射/ })).not.toContainText('未保存');
  }
  await editor.getByRole('tab', { name: /^定价/ }).click();
  const pricing = editor.getByRole('switch', { name: '配置定价', exact: true });
  await pricing.check();
  await expect(editor.getByRole('tab', { name: /^定价/ })).toContainText('未保存');
  await editor.getByRole('button', { name: '关闭弹窗', exact: true }).click();
  expect(prompts.splice(0)).toHaveLength(1);
  await expect(pricing).toBeChecked();
  await pricing.uncheck();
  await expect(editor.getByRole('tab', { name: /^定价/ })).not.toContainText('未保存');
  await page.screenshot({ path: info.outputPath('unchanged-pricing-desktop.png'), fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await editor.getByRole('button', { name: '关闭弹窗', exact: true }).click();
  await expect(editor).toHaveCount(0);
  expect(prompts).toEqual([]);
  // Focusing the target picker may discover names via POST; it is not a configuration save.
  expect(mutations.filter(path => !path.endsWith('/discover-models'))).toEqual([]);
  expect(await live(request)).toEqual(d);
});
