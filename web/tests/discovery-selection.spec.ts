import { test, expect, type APIRequestContext } from './isolated-service';
import { createServer } from 'node:http';
const admin = 'foundation-test-admin-' + 'a'.repeat(32), headers = { Authorization: `Bearer ${admin}` };
async function live(r: APIRequestContext) { return (await (await r.get('/api/admin/live/draft', { headers })).json()).data; }
async function write(r: APIRequestContext, path: string, data: unknown) {
  const response = await r.post('/api/admin/live/' + path, { headers, data });
  expect(response.status(), await response.text()).toBe(200); return (await response.json()).data;
}
test('发现全选跨页、搜索范围、取消和128上限，模型映射与批量定价共用', async ({ page, request }, info) => {
  const provider = createServer((_req, res) => { res.setHeader('Content-Type', 'application/json'); res.end(JSON.stringify({ data: Array.from({ length: 135 }, (_, i) => ({ id: 'select-model-' + String(i).padStart(3, '0') })) })); });
  await new Promise<void>(resolve => provider.listen(0, '127.0.0.1', resolve)); const address = provider.address(); if (!address || typeof address === 'string') throw Error('listen');
  try {
    let d = await live(request);
    d = await write(request, 'channels', { draft_revision: d.revision, name: 'discovery-select', adapter: 'newapi', base_url: `http://127.0.0.1:${address.port}`, enabled: true, protocols: ['openai_chat'], timeouts: {}, error_rules: [] });
    const ch = d.config.channels.at(-1).id;
    await write(request, 'keys/import', { draft_revision: d.revision, channel_id: ch, format: 'single', content: 'selection-local-test-key' });
    const before = await live(request), errors: string[] = []; page.on('pageerror', e => errors.push(e.message));
    await page.goto('/admin/#models'); await page.getByLabel('管理员 Key').fill(admin); await page.getByRole('button', { name: '登录', exact: true }).click();
    await page.getByRole('button', { name: '新增模型', exact: true }).click(); const editor = page.locator('.model-composer-dialog');
    await editor.getByLabel('绑定渠道1', { exact: true }).selectOption(ch); await editor.getByRole('button', { name: '批量发现添加', exact: true }).click();
    const modal = page.getByRole('dialog', { name: '下游模型发现', exact: true });
    await expect(modal.getByLabel('选择发现模型 select-model-000', { exact: true })).toBeVisible();
    const selectAll = modal.getByRole('button', { name: '全选', exact: true }), clear = modal.getByRole('button', { name: '取消全选', exact: true }), search = modal.getByLabel('搜索发现模型', { exact: true });
    await search.fill('select-model-0'); await selectAll.click(); await expect(modal.getByText('已选100个', { exact: true })).toBeVisible();
    await expect(selectAll).toBeDisabled(); await modal.getByRole('button', { name: '下一页', exact: true }).click();
    await expect(modal.getByLabel('选择发现模型 select-model-099', { exact: true })).toBeChecked();
    // Existing selections survive search and consume the same 128 total slots.
    await search.fill('select-model-13'); await selectAll.click(); await expect(modal.getByText('已选105个', { exact: true })).toBeVisible();
    await search.fill(''); await selectAll.click(); await expect(modal.getByText('已选128个', { exact: true })).toBeVisible(); await expect(modal.getByRole('status')).toContainText('还有7个未选');
    await modal.getByRole('button', { name: '下一页', exact: true }).click(); await modal.getByRole('button', { name: '下一页', exact: true }).click();
    await expect(modal.getByLabel('选择发现模型 select-model-123', { exact: true })).toBeDisabled();
    await expect(modal.getByLabel('选择发现模型 select-model-130', { exact: true })).toBeChecked();
    await clear.click(); await expect(modal.getByText('已选0个', { exact: true })).toBeVisible(); await expect(clear).toBeDisabled();
    await search.fill('select-model-13'); await selectAll.click(); await modal.getByRole('button', { name: '将所选加入目标路由', exact: true }).click();
    await expect(modal).toHaveCount(0);
    for (let i = 1; i <= 5; i++) await expect(editor.getByLabel(`渠道1目标模型${i}`, { exact: true })).toHaveValue('select-model-13' + (i - 1));
    page.once('dialog', dialog => dialog.accept()); await editor.getByRole('button', { name: '关闭弹窗', exact: true }).click();
    await page.getByRole('link', { name: '渠道管理', exact: true }).click(); await page.getByRole('button', { name: '批量映射 discovery-select', exact: true }).click();
    const batch = page.getByRole('dialog', { name: '批量映射定价', exact: true }); await batch.getByRole('button', { name: '从渠道发现选择', exact: true }).click();
    await expect(modal.getByLabel('选择发现模型 select-model-000', { exact: true })).toBeVisible();
    await search.fill('no-matching-model'); await expect(selectAll).toBeDisabled();
    await search.fill('select-model-13'); await selectAll.click(); await expect(modal.getByText('已选5个', { exact: true })).toBeVisible();
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: 844 });
      expect(await modal.locator('.discovery-model-table td').evaluateAll(cells => cells.every(cell => getComputedStyle(cell).whiteSpace === 'nowrap'))).toBe(true);
      const billing = modal.getByLabel('发现计费方式', { exact: true });
      const spacing = await billing.evaluate(el => {
        const text = document.createRange(); text.selectNode(el.parentElement!.firstChild!);
        const label = text.getBoundingClientRect(), select = el.getBoundingClientRect();
        return { gap: select.left - label.right, center: Math.abs((label.top + label.bottom - select.top - select.bottom) / 2) };
      });
      expect(spacing.gap).toBeGreaterThanOrEqual(8);
      expect(spacing.center).toBeLessThanOrEqual(2);
      expect((await billing.boundingBox())!.height).toBe((await modal.getByRole('button', { name: '获取价格信息', exact: true }).boundingBox())!.height);
      await page.screenshot({ path: info.outputPath(`discovery-select-${width}.png`), fullPage: true, animations: "disabled" });
    }
    await modal.getByRole('button', { name: '将所选加入目标路由', exact: true }).click(); await expect(batch.getByLabel('批量对外名字1', { exact: true })).toHaveValue('select-model-130');
    await expect(batch.getByLabel('批量对外名字5', { exact: true })).toHaveValue('select-model-134');
    page.once('dialog', dialog => dialog.accept()); await batch.getByRole('button', { name: '取消', exact: true }).click();
    expect(await live(request)).toEqual(before); expect(errors).toEqual([]);
  } finally { provider.closeAllConnections(); await new Promise<void>(resolve => provider.close(() => resolve())); }
});
