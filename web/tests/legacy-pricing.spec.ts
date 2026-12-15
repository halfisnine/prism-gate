import { test, expect, type APIRequestContext, type Page } from './isolated-service';
const key = 'foundation-test-admin-' + 'a'.repeat(32), headers = { Authorization: `Bearer ${key}` };
async function live(r: APIRequestContext) { return (await (await r.get('/api/admin/live/draft', { headers })).json()).data; }
async function write(r: APIRequestContext, path: string, data: unknown, method = 'POST') {
  const res = await r.fetch('/api/admin/live/' + path, { method, headers, data });
  expect(res.status(), await res.text()).toBe(200); return (await res.json()).data;
}
async function open(page: Page, name: string) {
  await page.getByLabel('搜索模型', { exact: true }).fill(name);
  await page.getByRole('button', { name: '参考定价 ' + name, exact: true }).click();
  return page.locator('.model-composer-dialog');
}
for (const configured of [true, false]) test(`旧单渠道${configured ? '已有' : '首次'}定价：保留身份、计算与保存`, async ({ page, request }, info) => {
  const name = 'legacy-pricing-' + configured;
  let d = await live(request);
  d = await write(request, 'channels', { draft_revision: d.revision, name, adapter: 'newapi', base_url: 'https://example.test', enabled: true, protocols: ['openai_chat'], timeouts: {}, error_rules: [] });
  const channel = d.config.channels.at(-1).id;
  d = await write(request, `channels/${channel}/pricing-source`, { draft_revision: d.revision, source: { mode: 'import', group: 'default', units_per_cny: '1', display_multiplier: '1' } }, 'PUT');
  await write(request, `channels/${channel}/pricing-snapshots`, { draft_revision: d.revision, content: JSON.stringify({ success: true, group_ratio: { default: 1 }, data: [{ model_name: 'native', quota_type: 1, model_price: 0.12, enable_groups: ['default'] }] }) });
  d = await write(request, 'models', { draft_revision: d.revision, public_name: name, channel_id: channel, routing_strategy: 'round_robin', protocols: ['openai_chat'], routes: [{ target_route_id: '', downstream_name: 'native', enabled: true, weight: 1 }], price: { currency: 'CNY', billing_type: 'request', input_usd_per_million: null, output_usd_per_million: null, cache_read_usd_per_million: null, cache_write_usd_per_million: null, usd_per_request: '0.48', free_confirmed: false } });
  const model = d.config.models.at(-1), identity = model.legacy_association_id;
  expect(identity).toMatch(/^assoc_[a-f0-9]{32}$/); expect(model.channel_bindings).toBeUndefined();
  const rule = { billing_type: 'request', multiplier: '4', targets: [{ association_id: identity, target_id: model.routes[0].target_route_id, enabled: true, weight: '0.123456' }] };
  if (configured) d = await write(request, `models/${model.id}/reference`, { draft_revision: d.revision, reference: rule }, 'PUT');
  await page.goto('/admin/#models'); await page.getByLabel('管理员 Key').fill(key); await page.getByRole('button', { name: '登录', exact: true }).click();
  const editor = await open(page, name), row = editor.locator('.model-pricing-ledger tbody tr');
  const participant = row.locator('input[type=checkbox]'), weight = row.locator('input[aria-label^="价格权重"]');
  await expect(participant).toBeChecked({ checked: configured });
  await expect(weight).toHaveValue(configured ? '0.123456' : '1');
  await expect(editor.getByLabel('倍率', { exact: true })).toHaveValue(configured ? '4' : '1');
  // A single source automatically participates on calculation; its stored weight is preserved.
  await editor.getByLabel('倍率', { exact: true }).fill('2');
  const computed = page.waitForResponse(r => r.url().endsWith(`/models/${model.id}/reference/preview`));
  await editor.getByRole('button', { name: '使用已有快照重新计算', exact: true }).click();
  const res = await computed; expect(res.status(), await res.text()).toBe(200);
  expect(res.request().postDataJSON().reference.targets).toEqual(rule.targets.map(t=>({...t,weight:configured?t.weight:"1",multiplier:"2"})));
  expect((await res.json()).data.suggested.per_request).toBe('0.24');
  await expect(editor.locator('.reference-summary')).toContainText('0.24 元/次');
  await expect(editor.getByLabel('模型每次报价', { exact: true })).toHaveValue('0.48');
  expect(await live(request)).toEqual(d);
  if (configured) {
    for (const [code, text] of [['unknown_target', '定价目标与当前映射不一致'], ['invalid_weight_or_duplicate', '价格权重须为'], ['invalid', '请检查计费方式、定价系数']]) {
      await page.route(`**/models/${model.id}/reference/preview`, route => route.fulfill({ status: 422, contentType: 'application/json', body: JSON.stringify({ error: { code: 'validation_failed', fields: [{ field: 'reference_pricing', code }] } }) }));
      await editor.getByRole('button', { name: '使用已有快照重新计算', exact: true }).click();
      await expect(editor.getByRole('alert')).toContainText(text);
      await expect(weight).toHaveValue('0.123456');
      await expect(editor.getByLabel('模型每次报价', { exact: true })).toHaveValue('0.48');
      await page.unroute(`**/models/${model.id}/reference/preview`);
    }
    await editor.getByRole('button', { name: '使用已有快照重新计算', exact: true }).click();
    await expect(editor.getByRole('alert')).toHaveCount(0);
  }
  page.once('dialog', d => d.accept());
  await editor.getByRole('button', { name: '采用到正式报价', exact: true }).click();
  const saved = page.waitForResponse(r => r.url().endsWith(`/models/${model.id}/reference`) && r.request().method() === 'PUT');
  await editor.getByRole('button', { name: '保存定价并生效', exact: true }).click();
  expect((await saved).status()).toBe(200);
  d = await live(request);
  const after = d.config.models.find((m: any) => m.id === model.id);
  expect(after.legacy_association_id).toBe(identity); expect(after.routes).toEqual(model.routes); expect(after.channel_bindings).toBeUndefined();
  expect(after.reference_pricing).toEqual({ ...rule, multiplier:configured?'4':'1', targets:rule.targets.map(t=>({...t,weight:configured?t.weight:'1',multiplier:'2'})) });
  expect(d.config.prices.find((p: any) => p.model_id === model.id).usd_per_request).toBe('0.24');
  await editor.getByRole('button', { name: '关闭弹窗', exact: true }).click(); await open(page, name);
  await expect(participant).toBeChecked(); await expect(weight).toHaveValue(configured?'0.123456':'1');
  await expect(editor.getByLabel('倍率', { exact: true })).toHaveValue('2');
  // Mapping save promotes the old representation without changing reference identity.
  await editor.getByRole('tab', { name: /^目标映射/ }).click();
  await editor.getByLabel('显示友好别名', { exact: true }).fill('legacy-alias');
  const mappingSaved = page.waitForResponse(r => r.url().endsWith(`/models/${model.id}`) && r.request().method() === 'PATCH');
  await editor.getByRole('button', { name: '保存并生效', exact: true }).click(); expect((await mappingSaved).status()).toBe(200);
  const promoted = (await live(request)).config.models.find((m: any) => m.id === model.id);
  expect(promoted.channel_bindings[0].association_id).toBe(identity); expect(promoted.legacy_association_id).toBeUndefined();
  expect(promoted.reference_pricing).toEqual(after.reference_pricing); expect(promoted.repricing_required ?? false).toBe(false);
  await editor.getByRole('button', { name: '前往定价', exact: true }).click(); await editor.getByRole('button', { name: '权重定价', exact: true }).click();
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 844 });
    expect(await editor.locator('.model-pricing-ledger td').evaluateAll(cells => cells.every(c => getComputedStyle(c).whiteSpace === 'nowrap'))).toBe(true);
    await page.screenshot({ path: info.outputPath(`legacy-${width}.png`), fullPage: true });
  }
});
