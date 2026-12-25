import {test, expect} from './isolated-service';

const admin = 'foundation-test-admin-' + 'a'.repeat(32);
const headers = {Authorization: `Bearer ${admin}`};
const name = (index: number) => `[次B]gemini-4-${String(index).padStart(2, '0')}`;

test('模型名称全局排序、跨页勾选、失败重试、筛选和未保存保护，确认后只删除所选模型', async ({page, request}, info) => {
  test.setTimeout(90000);
  const live = async () => (await (await request.get('/api/admin/live/draft', {headers})).json()).data;
  async function write(path: string, data: unknown) {
    const response = await request.post('/api/admin/live/' + path, {headers, data});
    expect(response.status(), await response.text()).toBe(200);
    return (await response.json()).data;
  }
  let draft = await live();
  draft = await write('channels', {draft_revision: draft.revision, name: '排序测试渠道', adapter: 'newapi', base_url: 'https://sort.example.test', enabled: true, protocols: ['openai_chat'], timeouts: {}, error_rules: []});
  const channel = draft.config.channels[0].id;
  // Reverse insertion order forces the first sorted page to include models
  // that were outside the original first page.
  for (let index = 52; index >= 0; index--) {
    draft = await write('models', {
      draft_revision: draft.revision, public_name: name(index), channel_id: channel,
      protocols: ['openai_chat'], routing_strategy: 'round_robin',
      routes: [{downstream_name: `native-${index}`, enabled: true, weight: 1}],
      pricing_enabled: index % 2 === 0,
      ...(index % 2 === 0 ? {price: {billing_type: 'request', currency: 'CNY', usd_per_request: '0.1'}} : {}),
    });
  }
  const before = await live();
  await page.goto('/admin/#models');
  await page.getByLabel('管理员 Key', {exact: true}).fill(admin);
  await page.getByRole('button', {name: '登录', exact: true}).click();
  const writes: string[] = [];
  page.on('request', req => {
    if (req.url().includes('/api/admin/live/') && !['GET', 'HEAD'].includes(req.method())) writes.push(req.method());
  });
  const rows = page.locator('.model-summary-table tbody tr');
  const modelNames = () => rows.locator('.pricing-model-title strong').allTextContents();
  const header = page.getByRole('columnheader', {name: '对外公开模型 (PUBLIC ID)', exact: true});
  await expect(rows).toHaveCount(50);
  await expect(header).toHaveAttribute('aria-sort', 'none');
  expect((await modelNames())[0]).toBe(name(52));
  await page.getByLabel(`选择报价模型 ${name(52)}`, {exact: true}).check();

  await page.getByRole('button', {name: '按模型名称升序排序', exact: true}).click();
  await expect(header).toHaveAttribute('aria-sort', 'ascending');
  expect(await modelNames()).toEqual(Array.from({length: 50}, (_, i) => name(i)));
  await page.getByLabel(`选择报价模型 ${name(0)}`, {exact: true}).check();
  await page.getByRole('button', {name: '下一页', exact: true}).click();
  await expect(rows).toHaveCount(3);
  expect(await modelNames()).toEqual([name(50), name(51), name(52)]);
  await expect(page.getByLabel(`选择报价模型 ${name(52)}`, {exact: true})).toBeChecked();
  await expect(page.getByRole('button', {name: '批量删除（2）', exact: true})).toBeEnabled();

  await page.route(/\/api\/admin\/live\/models\?.*sort=name_desc/, route => route.fulfill({status: 503, json: {error: {code: 'unavailable', message: '排序读取测试失败'}}}), {times: 1});
  await page.getByRole('button', {name: '按模型名称降序排序', exact: true}).click();
  await expect(page.getByRole('alert')).toContainText('排序读取测试失败');
  await expect(header).toHaveAttribute('aria-sort', 'ascending');
  await expect(page.locator('.table-pagination')).toContainText('第 2 页');
  expect(await modelNames()).toEqual([name(50), name(51), name(52)]);
  // A failed new order must not change the visible arrow; retry the same action.
  await page.getByRole('button', {name: '按模型名称降序排序', exact: true}).click();
  await expect(header).toHaveAttribute('aria-sort', 'descending');
  await expect(rows).toHaveCount(50);
  await expect(page.locator('.table-pagination')).toContainText('第 1 页');
  expect(await modelNames()).toEqual(Array.from({length: 50}, (_, i) => name(52 - i)));
  await expect(page.getByLabel(`选择报价模型 ${name(52)}`, {exact: true})).toBeChecked();

  await page.getByLabel('搜索模型', {exact: true}).fill('[次B]gemini-4-0');
  await expect(rows).toHaveCount(10);
  expect(await modelNames()).toEqual(Array.from({length: 10}, (_, i) => name(9 - i)));
  await page.getByLabel('定价筛选', {exact: true}).selectOption('unpriced');
  expect(await modelNames()).toEqual([9, 7, 5, 3, 1].map(name));
  await expect(page.getByRole('button', {name: '全选筛选结果（5）', exact: true})).toBeEnabled();
  await page.getByLabel('定价筛选', {exact: true}).selectOption('all');
  await page.getByRole('button', {name: '恢复模型默认顺序', exact: true}).focus();
  await page.keyboard.press('Enter');
  await expect(header).toHaveAttribute('aria-sort', 'none');
  await page.getByRole('button', {name: '按模型名称升序排序', exact: true}).click();
  await expect(header).toHaveAttribute('aria-sort', 'ascending');
  expect(await modelNames()).toEqual(Array.from({length: 10}, (_, i) => name(i)));

  for (const width of [1440, 390]) {
    await page.setViewportSize({width, height: 1000});
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await expect(page.getByRole('button', {name: '按模型名称降序排序', exact: true})).toBeVisible();
    await page.screenshot({path: info.outputPath(`model-name-sort-${width}.png`), fullPage: true});
  }
  await page.setViewportSize({width: 1440, height: 1000});
  await page.getByLabel('搜索模型', {exact: true}).fill('');
  await expect(rows).toHaveCount(50);
  await page.getByRole('button', {name: `编辑报价 ${name(0)}`, exact: true}).click();
  await rows.first().locator('.model-inline-price-editor input').first().fill('0.2');
  await page.getByRole('button', {name: '按模型名称降序排序', exact: true}).click();
  await expect(page.getByRole('alert')).toContainText('请先保存或放弃');
  await expect(header).toHaveAttribute('aria-sort', 'ascending');
  await page.getByRole('button', {name: '放弃修改', exact: true}).click();
  await page.getByRole('button', {name: '刷新', exact: true}).click();
  await expect(page.getByRole('button', {name: '刷新', exact: true})).toBeEnabled();
  await expect(header).toHaveAttribute('aria-sort', 'ascending');
  expect(await modelNames()).toEqual(Array.from({length: 50}, (_, i) => name(i)));
  expect(await live()).toEqual(before);
  expect(writes).toEqual([]);

  await page.getByRole('button', {name: '批量删除（2）', exact: true}).click();
  const confirm = page.getByRole('dialog', {name: '批量删除模型与报价', exact: true});
  await expect(confirm.getByLabel('待删除对象')).toContainText(name(0));
  await expect(confirm.getByLabel('待删除对象')).toContainText(name(52));
  await expect(confirm.getByLabel('待删除对象')).not.toContainText(name(51));
  await confirm.getByRole('button', {name: '取消', exact: true}).click();
  expect(await live()).toEqual(before);
  await page.getByRole('button', {name: '批量删除（2）', exact: true}).click();
  await confirm.getByRole('button', {name: '确认删除', exact: true}).click();
  await expect(confirm).toBeHidden();
  const after = await live();
  const removed = before.config.models.filter((m: any) => [name(0), name(52)].includes(m.public_name)).map((m: any) => m.id);
  expect(after.config.models).toEqual(before.config.models.filter((m: any) => !removed.includes(m.id)));
  expect(after.config.prices).toEqual(before.config.prices.filter((p: any) => !removed.includes(p.model_id)));
  expect(after.config.channels).toEqual(before.config.channels);
  expect(after.config.keys).toEqual(before.config.keys);
  expect(after.revision).toBe(before.revision + 1);
  expect(writes).toEqual(['POST']);
});
