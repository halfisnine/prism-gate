import {addFromPriceCatalog} from "./pricing-source-helpers";
import { test, expect, type APIRequestContext, type Locator, type Page } from './isolated-service';
const key = 'foundation-test-admin-' + 'a'.repeat(32), headers = { Authorization: `Bearer ${key}` };
const content = JSON.stringify({ success: true, group_ratio: { default: 1 }, data: [
  { model_name: 'cache-full', quota_type: 0, model_ratio: 1.25, completion_ratio: 5, cache_ratio: 0.1, create_cache_ratio: 1.25, enable_groups: ['default'] },
  { model_name: 'cache-missing', quota_type: 0, model_ratio: 1.25, completion_ratio: 5, cache_ratio: 0, enable_groups: ['default'] },
  { model_name: 'cache-request', quota_type: 1, model_price: 0.2, enable_groups: ['default'] },
] });
async function live(r: APIRequestContext) { return (await (await r.get('/api/admin/live/draft', { headers })).json()).data; }
async function write(r: APIRequestContext, path: string, data: unknown, method = 'POST') {
  const res = await r.fetch('/api/admin/live/' + path, { method, headers, data }); expect(res.status(), await res.text()).toBe(200); return (await res.json()).data;
}
async function setup(r: APIRequestContext, mapped = true) {
  let d = await live(r);
  d = await write(r, 'channels', { draft_revision: d.revision, name: '缓存来源展示', adapter: 'newapi', base_url: 'https://cache.example.test', enabled: true, protocols: ['openai_chat'], timeouts: {}, error_rules: [] });
  const ch = d.config.channels.at(-1).id;
  d = await write(r, `channels/${ch}/pricing-source`, { draft_revision: d.revision, source: { mode: 'import', group: 'default', units_per_cny: '1', display_multiplier: '1' } }, 'PUT');
  await write(r, `channels/${ch}/pricing-snapshots`, { draft_revision: d.revision, content });
  // This view test also needs independent, previously unmapped price rows.
  // Mapped targets intentionally reuse one public model and one shared quote.
  if (!mapped) return { d, ch, model: null };
  d = await write(r, 'models', { draft_revision: d.revision, public_name: 'cache-public', protocols: ['openai_chat'], channel_id: '', routes: [], channel_bindings: [{ association_id: '', channel_id: ch, enabled: true, weight: 1, routing_strategy: 'round_robin', routes: ['cache-full', 'cache-missing'].map(name => ({ target_route_id: '', downstream_name: name, enabled: true, weight: 1 })) }], price: { currency: 'CNY', billing_type: 'token', input_usd_per_million: '8', output_usd_per_million: '16', cache_read_usd_per_million: '0.8', cache_write_usd_per_million: '10', usd_per_request: null, free_confirmed: false } });
  const m = d.config.models.at(-1), b = m.channel_bindings[0];
  d = await write(r, `models/${m.id}/reference`, { draft_revision: d.revision, reference: { billing_type: 'token', multiplier: '1.5', targets: b.routes.map((t: any, i: number) => ({ association_id: b.association_id, target_id: t.target_route_id, enabled: i === 0, weight: '1' })) } }, 'PUT');
  return { d, ch, model: m };
}
async function login(p: Page, section: string) { await p.goto('/admin/#' + section); await p.getByLabel('管理员 Key').fill(key); await p.getByRole('button', { name: '登录', exact: true }).click(); }
async function amounts(scope: Locator, expected: string[]) {
  await expect(scope.locator('[data-price-field] b')).toHaveText([...expected,expected[3],expected[3]].filter(v=>v!=='未提供'));
  await expect(scope).toContainText('缓存读');
  if(expected[3]==='未提供')await expect(scope.locator('[data-price-field="cache_write"]')).toHaveCount(0);
  else await expect(scope).toContainText('缓存写');
}
async function singleLine(p: Page, table: Locator, screenshot: (width: number) => string) {
  for (const width of [1440, 390]) {
    await p.setViewportSize({ width, height: 844 });
    expect(await table.locator('tbody td').evaluateAll(cells => cells.every(c => getComputedStyle(c).whiteSpace === 'nowrap'))).toBe(true);
    expect(await table.locator('.quote-values').evaluateAll(es => es.every(e => getComputedStyle(e).flexWrap === 'nowrap'))).toBe(true);
    await p.screenshot({ path: screenshot(width), fullPage: true });
  }
  await p.setViewportSize({ width: 1440, height: 1000 });
}
test('渠道批量与价格来源：缓存来源/参考/建议完整可见，0与未提供分别显示', async ({ page, request }, info) => {
  const { d } = await setup(request, false);
  await login(page, 'channels'); await page.getByRole('button', { name: '批量映射 缓存来源展示', exact: true }).click();
  const batch = page.getByRole('dialog', { name: '批量映射定价', exact: true });

  if(await batch.locator(".batch-rename-tools").count()) await batch.locator(".batch-rename-tools > summary").click();
  await batch.getByLabel('批量查找文本', { exact: true }).fill('cache'); await batch.getByLabel('批量替换文本', { exact: true }).fill('public');
  await batch.getByLabel('批量参考计费类型', { exact: true }).selectOption('token'); await batch.getByLabel('批量倍率', { exact: true }).fill('1.5');
  await addFromPriceCatalog(batch);

  const rows = batch.locator('.batch-row'), full = rows.nth(0), missing = rows.nth(1);
  await amounts(full.locator('.batch-source-price'), ['2.5', '12.5', '0.25', '3.125']);
  await expect(full.getByLabel('报价倍率1', { exact: true })).toHaveValue('1.5');
  await amounts(missing.locator('.batch-source-price'), ['2.5', '12.5', '0', '未提供']);
  await expect(missing.getByLabel('报价倍率2', { exact: true })).toHaveValue('1.5');
  await expect(rows.nth(2).locator('.batch-source-price')).toHaveText('0.2 元/次');
  await expect(rows.nth(2).locator('.batch-source-price [data-price-field]')).toHaveCount(0);
  await expect(full.getByRole('region').getByLabel('缓存读正式报价', { exact: true })).toHaveValue('');
  await batch.getByRole('button', { name: '按来源生成报价', exact: true }).click();
  await expect(full.getByRole('region').getByLabel('输入正式报价', { exact: true })).toHaveValue('3.75');
  await expect(full.getByRole('region').getByLabel('输出正式报价', { exact: true })).toHaveValue('18.75');
  await expect(full.getByRole('region').getByLabel('缓存读正式报价', { exact: true })).toHaveValue('0.375');
  await expect(full.getByRole('region').getByLabel('缓存写·普通正式报价', { exact: true })).toHaveValue('4.6875');
  await expect(missing.getByRole('region').getByLabel('缓存读正式报价', { exact: true })).toHaveValue('0');
  await expect(missing.getByRole('region').getByLabel('缓存写·普通正式报价', { exact: true })).toHaveCount(0);
  await singleLine(page, batch.locator('.batch-mapping-table'), w => info.outputPath(`batch-cache-${w}.png`));
  page.once('dialog', dialog => dialog.accept()); await batch.getByRole('button', { name: '取消', exact: true }).click();
  // Parsing test reads the supplied JSON and writes no snapshot or business setting.
  await page.locator('.channel-group').filter({hasText: '缓存来源展示'}).getByRole('button', { name: '渠道设置', exact: true }).click(); await page.getByRole('button', {name: '价格来源', exact: true}).click(); const source = page.getByRole('region', { name: '渠道价格来源', exact: true });
  await source.getByLabel('NewAPI价格JSON', { exact: true }).fill(content); await source.getByRole('button', { name: '测试获取与解析', exact: true }).click();
  const sourceRows = source.locator('.reference-result tbody tr');
  await amounts(sourceRows.nth(0).locator('td').nth(2), ['2.5', '12.5', '0.25', '3.125']);
  await amounts(sourceRows.nth(0).locator('td').nth(3), ['2.5', '12.5', '0.25', '3.125']);
  await amounts(sourceRows.nth(1).locator('td').nth(3), ['2.5', '12.5', '0', '未提供']);
  expect(await live(request)).toEqual(d);
});
test('模型与报价：打开即见每个目标缓存来源，加权和建议四项对应，批量模型入口同步展示', async ({ page, request }, info) => {
  const { d, model } = await setup(request);
  if (!model) throw new Error("Expected the mapped-model fixture");
  await login(page, 'models');
  const modelRow = page.locator('.pricing-workbench-table tbody tr').filter({hasText: 'cache-public'});
  await expect(modelRow.locator('.model-price-summary')).toHaveText('输入 8 / 输出 16 元/百万 Token');
  await page.getByRole('button', { name: '参考定价 cache-public', exact: true }).click();
  const editor = page.locator('.model-composer-dialog'), ledger = editor.locator('.model-pricing-ledger');
  await expect(editor.locator('.composer-pricing h3')).toHaveText('统一对外报价 元/百万 Token');
  await expect(editor.getByLabel('模型计费方式').locator('option')).toHaveText(['按量', '按次']);
  await amounts(ledger.locator('tbody tr').nth(0).locator('td').nth(3), ['2.5', '12.5', '0.25', '3.125']);
  await amounts(ledger.locator('tbody tr').nth(1).locator('td').nth(3), ['2.5', '12.5', '0', '未提供']);
  await editor.getByRole('button', { name: '使用已有快照重新计算', exact: true }).click();
  const summary = editor.locator('.reference-summary');
  await amounts(summary.locator(':scope > div').filter({ hasText: '加权参考价：' }), ['2.5', '12.5', '0.25', '3.125']);
  await amounts(summary.locator(':scope > div').filter({ hasText: '建议报价：' }), ['3.75', '18.75', '0.375', '4.6875']);
  await expect(editor.getByLabel('模型缓存读报价', { exact: true })).toHaveValue('0.8');
  await expect(editor.getByLabel('模型缓存写·普通报价', { exact: true })).toHaveValue('10');
  await singleLine(page, ledger.locator('table'), w => info.outputPath(`model-cache-${w}.png`));
  await editor.getByRole('button', { name: '关闭弹窗', exact: true }).click();
  await page.getByLabel('选择报价模型 cache-public', { exact: true }).check(); await page.getByRole('button', { name: '批量参考定价', exact: true }).click();
  const batch = page.getByRole('dialog', { name: '批量定价', exact: true });

  if(await batch.locator(".batch-rename-tools").count()) await batch.locator(".batch-rename-tools > summary").click();
  const currentPrice = batch.locator('.batch-row .batch-current-price');
  await amounts(currentPrice, ['8', '16', '0.8', '10']);
  await expect(currentPrice).not.toContainText('CNY');
  await expect(currentPrice.locator('.quote-unit')).toHaveText('元/百万Token');

  await expect(batch.getByRole('button',{name:'逐来源设置',exact:true})).toBeVisible();
   await batch.locator('.batch-group-container > summary').click();await batch.locator('.batch-model-groups details > summary').click();
  const target = batch.locator('.batch-model-groups tbody tr').filter({ hasText: 'cache-full' });
  await amounts(target.locator('td').nth(3), ['2.5', '12.5', '0.25', '3.125']);
  expect((await live(request)).config.prices.find((p: any) => p.model_id === model.id)).toEqual(d.config.prices.find((p: any) => p.model_id === model.id));
  expect(await live(request)).toEqual(d);
});
