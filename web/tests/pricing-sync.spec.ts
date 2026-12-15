import { test, expect, type APIRequestContext } from './isolated-service';
import { saveModelPricing, closeModelEditor } from './model-editor-helpers';
const admin = 'foundation-test-admin-' + 'a'.repeat(32), headers = { Authorization: `Bearer ${admin}` };
const live = async (r: APIRequestContext) => (await (await r.get('/api/admin/live/draft', { headers })).json()).data;
async function write(r: APIRequestContext, path: string, data: unknown, method = 'POST') {
  const res = await r.fetch('/api/admin/live/' + path, { method, headers, data });
  expect(res.status(), await res.text()).toBe(200); return (await res.json()).data;
}
test('新旧来源统一换算，固定与阶梯表达式可识别，未支持表达式保留手动报价', async ({ page, request }, info) => {
  let d = await live(request);
  d = await write(request, 'channels', { draft_revision: d.revision, name: 'sync-formats', adapter: 'newapi', base_url: 'https://example.test', enabled: true, protocols: ['openai_chat'], timeouts: {}, error_rules: [] });
  const ch = d.config.channels.at(-1).id;
  d = await write(request, `channels/${ch}/pricing-source`, { draft_revision: d.revision, source: { mode: 'import', group: 'default', units_per_cny: '200', display_multiplier: '3' } }, 'PUT');
  const row = (name: string, fields: object) => ({ model_name: name, enable_groups: ['default'], ...fields });
  const snapshot = await write(request, `channels/${ch}/pricing-snapshots`, { draft_revision: d.revision, content: JSON.stringify({ success: true, group_ratio: { default: 0.5 }, data: [
    row('legacy-token', { quota_type: 0, model_ratio: 2, completion_ratio: 3, cache_ratio: 0 }),
    row('modern-token', { billing_mode: 'tiered_expr', billing_expr: 'tier("base", p * 4 + c * 12 + cr * 0)' }),
    row('legacy-request', { quota_type: 1, model_price: 12 }),
    row('modern-request', { billing_mode: 'tiered_expr', billing_expr: 'tier("request", fixed(12))' }),
    row('conditional-token', { billing_mode: 'tiered_expr', billing_expr: 'p > 100 ? tier("a",p*2) : tier("b",p*4)', quota_type: 1, model_price: 999 }),
    row('complex', { billing_mode: 'tiered_expr', billing_expr: 'p > 100 ? tier("a",p*2) : tier("b",p*p)', quota_type: 1, model_price: 999 }),
  ] }) });
  expect(snapshot.items[0].input).toBe('0.03'); expect(snapshot.items[1].input).toBe('0.03');
  expect(snapshot.items[0].output).toBe('0.09'); expect(snapshot.items[1].output).toBe('0.09');
  expect(snapshot.items[1].cache_read).toBe('0'); expect(snapshot.items[1].cache_write).toBeNull();
  expect(snapshot.items[2].per_request).toBe('0.09'); expect(snapshot.items[3].per_request).toBe('0.09');
  expect(snapshot.items).toHaveLength(6);
  const conditional = snapshot.items.find((item: any) => item.model_name === 'conditional-token');
  expect(conditional.error).toBeUndefined(); expect(conditional.billing_type).toBe('token');
  expect(conditional.input).toBeNull(); expect(conditional.per_request).toBeNull();
  expect(conditional.tiered.basis).toBe('input_tokens');
  expect(conditional.tiered.tiers).toMatchObject([
    { up_to: 100, input: '0.03', output: '0' },
    { up_to: null, input: '0.015', output: '0' },
  ]);
  const unsupported = snapshot.items.find((item: any) => item.model_name === 'complex');
  expect(unsupported.error).toContain('手动定价'); expect(unsupported.per_request).toBeNull();
  expect(unsupported.tiered).toBeUndefined();
  expect((await live(request)).revision).toBe(d.revision);
  const amount = { currency: 'CNY', billing_type: 'request', input_usd_per_million: null, output_usd_per_million: null, cache_read_usd_per_million: null, cache_write_usd_per_million: null, usd_per_request: '0.26', free_confirmed: false };
  for (const native of ['modern-request', 'complex']) {
    d = await write(request, 'models', { draft_revision: d.revision, public_name: 'sync-' + native, channel_id: ch, protocols: ['openai_chat'], routing_strategy: 'round_robin', routes: [{ target_route_id: '', downstream_name: native, enabled: true, weight: 1 }], price: amount });
  }
  await page.goto('/admin/#models'); await page.getByLabel('管理员 Key').fill(admin); await page.getByRole('button', { name: '登录', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Silvermoon金额换算', exact: true })).toHaveCount(0);
  await page.getByLabel('搜索模型', { exact: true }).fill('sync-modern-request');
  await page.getByRole('button', { name: '参考定价 sync-modern-request', exact: true }).click();
  let editor = page.locator('.model-composer-dialog');
  await expect(editor.getByLabel('用于计算报价 modern-request', { exact: true })).toBeHidden();
  await editor.getByRole('button', { name: '使用已有快照重新计算', exact: true }).click();
  await expect(editor.locator('.reference-summary')).toContainText('0.09 元/次');
  await expect(editor.getByLabel('模型每次报价', { exact: true })).toHaveValue('0.26');
  page.once('dialog', dialog => dialog.accept());
  await editor.getByRole('button', { name: '采用到正式报价', exact: true }).click();
  await expect(editor.getByLabel('模型每次报价', { exact: true })).toHaveValue('0.09');
  await saveModelPricing(editor); await closeModelEditor(editor);
  await page.getByLabel('搜索模型', { exact: true }).fill('sync-complex');
  await page.getByRole('button', { name: '参考定价 sync-complex', exact: true }).click();
  editor = page.locator('.model-composer-dialog'); await expect(editor.getByLabel('用于计算报价 complex', { exact: true })).toBeHidden();
  await editor.getByRole('button', { name: '使用已有快照重新计算', exact: true }).click();
  await expect(editor.locator('.model-pricing-ledger')).toContainText('手动定价');
  await expect(editor.getByLabel('模型每次报价', { exact: true })).toHaveValue('0.26');
  await editor.getByLabel('模型每次报价', { exact: true }).fill('0.27');
  await saveModelPricing(editor); await closeModelEditor(editor);
  const quotes = (await (await request.get('/api/pricing')).json()).data;
  for (const [name, price] of [['sync-modern-request', '0.09'], ['sync-complex', '0.27']]) {
    const quote = quotes.find((q: any) => q.model_name === name); expect(quote.billing_mode).toBe('tiered_expr'); expect(quote.billing_expr).toBe(`tier("request", fixed(${price}))`); expect(quote.model_price).toBeUndefined();
  }
  const before = await live(request);
  const retired = await request.put('/api/admin/live/pricing-export', { headers, data: { draft_revision: before.revision, export: { mode: 'legacy_usd', cny_per_unit: '7.3' } } });
  expect(retired.status()).toBe(410); expect(await live(request)).toEqual(before);
  for (const width of [1440, 390]) { await page.setViewportSize({ width, height: 1000 }); await page.screenshot({ path: info.outputPath(`sync-${width}.png`), fullPage: true }); }
});
test('正式元报价按量精确导出，缓存零值及所有写入TTL一致，零输入可保存', async ({ page, request }, info) => {
  let d = await live(request);
  d = await write(request, 'channels', { draft_revision: d.revision, name: 'sync-direct-token', adapter: 'newapi', base_url: 'https://example.test', enabled: true, protocols: ['openai_chat'], timeouts: {}, error_rules: [] });
  const ch = d.config.channels.at(-1).id;
  d = await write(request, 'models', { draft_revision: d.revision, public_name: 'sync-direct-token', channel_id: ch, protocols: ['openai_chat'], routing_strategy: 'round_robin', routes: [{ target_route_id: '', downstream_name: 'native', enabled: true, weight: 1 }], price: { currency: 'CNY', billing_type: 'token', input_usd_per_million: '3.75', output_usd_per_million: '18.75', cache_read_usd_per_million: '0', cache_write_usd_per_million: '4.6875', usd_per_request: null, free_confirmed: false } });
  await page.goto('/admin/#models'); await page.getByLabel('管理员 Key').fill(admin); await page.getByRole('button', { name: '登录', exact: true }).click();
  await page.getByLabel('搜索模型', { exact: true }).fill('sync-direct-token'); await page.getByRole('button', { name: '参考定价 sync-direct-token', exact: true }).click();
  const editor = page.locator('.model-composer-dialog');
  await expect(editor.getByLabel('模型输入报价', { exact: true })).toHaveValue('3.75');
  await expect(editor.getByLabel('模型输出报价', { exact: true })).toHaveValue('18.75');
  const quotes = async () => (await (await request.get('/api/pricing')).json()).data;
  let quote = (await quotes()).find((q: any) => q.model_name === 'sync-direct-token');
  expect(quote.billing_expr).toBe('tier("base", p * 3.75 + c * 18.75 + cr * 0 + cc * 4.6875 + cc1h * 4.6875 + cc12h * 4.6875)');
  await editor.getByLabel('模型输入报价', { exact: true }).fill('0'); await saveModelPricing(editor); await closeModelEditor(editor);
  quote = (await quotes()).find((q: any) => q.model_name === 'sync-direct-token'); expect(quote.billing_expr).toContain('p * 0 + c * 18.75');
  await page.getByRole('button', { name: '报价同步预览', exact: true }).click(); const preview = page.getByRole('dialog', { name: '报价同步预览', exact: true });
  await expect(preview).toContainText('"billing_mode": "tiered_expr"'); await expect(preview).toContainText('p * 0 + c * 18.75'); await expect(preview).not.toContainText('"model_ratio"');
  await page.screenshot({ path: info.outputPath('direct-price-preview.png'), fullPage: true });
});
