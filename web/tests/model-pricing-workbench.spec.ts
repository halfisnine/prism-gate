import { test, expect, type APIRequestContext, type Page } from './isolated-service';
const key = 'foundation-test-admin-' + 'a'.repeat(32), headers = { Authorization: `Bearer ${key}` };
async function live(r: APIRequestContext) { return (await (await r.get('/api/admin/live/draft', { headers })).json()).data; }
async function write(r: APIRequestContext, path: string, data: unknown, method = 'POST') {
    const res = await r.fetch('/api/admin/live/' + path, { method, headers, data });
    expect(res.status(), await res.text()).toBe(200);
    return (await res.json()).data;
}
async function setup(r: APIRequestContext, name: string) {
    let d = await live(r);
    const ids: string[] = [];
    for (let i = 0; i < 2; i++) {
        d = await write(r, 'channels', { draft_revision: d.revision, name: name + '-channel-' + i, adapter: 'newapi', base_url: 'https://example.test', enabled: true, protocols: ['openai_chat'], timeouts: {}, error_rules: [] });
        const id = d.config.channels.at(-1).id;
        ids.push(id);
        d = await write(r, `channels/${id}/pricing-source`, { draft_revision: d.revision, source: { mode: 'import', group: 'default', units_per_cny: '1', display_multiplier: '1' } }, 'PUT');
        await write(r, `channels/${id}/pricing-snapshots`, { draft_revision: d.revision, content: JSON.stringify({ success: true, group_ratio: { default: 1 }, data: [0, 1].map(j => ({ model_name: `target-${i}-${j}`, quota_type: 1, model_price: 1 + i * 4 + j * 2, enable_groups: ['default'] })) }) });
    }
    d = await write(r, 'models', { draft_revision: d.revision, public_name: name, channel_id: '', routes: [], protocols: ['openai_chat'], channel_strategy: 'round_robin', channel_bindings: ids.map((id, i) => ({ association_id: '', channel_id: id, enabled: true, weight: 1, routing_strategy: 'round_robin', routes: [0, 1].map(j => ({ target_route_id: '', downstream_name: `target-${i}-${j}`, enabled: true, weight: 1 })) })), price: { currency: 'CNY', billing_type: 'request', input_usd_per_million: null, output_usd_per_million: null, cache_read_usd_per_million: null, cache_write_usd_per_million: null, usd_per_request: '0.2', free_confirmed: false } });
    const model = d.config.models.at(-1);
    d = await write(r, `models/${model.id}/reference`, { draft_revision: d.revision, reference: { billing_type: 'request', multiplier: '1', targets: model.channel_bindings.flatMap((b: any) => b.routes.map((t: any) => ({ association_id: b.association_id, target_id: t.target_route_id, enabled: true, weight: '1' }))) } }, 'PUT');
    return { d, id: model.id, name };
}
async function login(p: Page) { await p.goto('/admin/#models'); await p.getByLabel('管理员 Key').fill(key); await p.getByRole('button', { name: '登录', exact: true }).click(); }
async function open(p: Page, name: string, reference = false) { await p.getByLabel('搜索模型', { exact: true }).fill(name); const row = p.locator('.model-summary-table tbody tr').filter({ hasText: name }); await row.getByRole('button', { name: reference ? `参考定价 ${name}` : "编辑", exact: true }).click(); return p.locator('.model-composer-dialog'); }
async function waitSave(p: Page, action: () => Promise<unknown>, end: string) { const pending = p.waitForResponse(r => r.url().endsWith(end) && ['PUT', 'PATCH', 'POST'].includes(r.request().method())); await action(); const res = await pending; expect(res.status(), await res.text()).toBe(200); }
test('独立保存、完整目标权重、新系数、采用取消与持久重新定价', async ({ page, request }, info) => {
    const { id, name } = await setup(request, 'workbench-main');
    await login(page);
    const editor = await open(page, name, true);
    await expect(editor.getByRole('tab', { name: /^定价/ })).toHaveAttribute('aria-selected', 'true');
    await expect(editor.locator('.model-pricing-ledger tbody tr')).toHaveCount(4);
    await editor.getByLabel('倍率', { exact: true }).fill('2');
    await editor.getByRole('button', { name: '使用已有快照重新计算', exact: true }).click();
    await expect(editor.locator('.reference-summary')).toContainText('8 元/次');
    await expect(editor.locator('.composer-pricing h3')).toHaveText('统一对外报价 元/次');
    await expect(editor.locator('.composer-price-label label')).toHaveText('报价');
    await expect(editor.locator('.pricing-calculation-formula')).toHaveText('公式：按次：[(1 × 2 × 1 + 3 × 2 × 1 + 5 × 2 × 1 + 7 × 2 × 1) ÷ (1 + 1 + 1 + 1)] → 8 元/次');
    const summary = editor.locator('.reference-summary');
    for (const width of [1440, 390]) {
        await page.setViewportSize({ width, height: 844 });
        const controls = editor.locator('.pricing-rule-toolbar');
        for (const field of await controls.locator(':scope > label').all()) {
            const labelBox = (await field.locator(':scope > span').boundingBox())!;
            const input = field.locator('select, input'), box = (await input.boundingBox())!;
            expect(Math.abs(labelBox.y + labelBox.height / 2 - box.y - box.height / 2)).toBeLessThanOrEqual(2);
            expect(box.x).toBeGreaterThan(labelBox.x + labelBox.width);
            const metrics = await input.evaluate(el => {
                const style = getComputedStyle(el);
                const context = document.createElement('canvas').getContext('2d')!;
                context.font = `${style.fontSize} ${style.fontFamily}`;
                const text = context.measureText(el instanceof HTMLSelectElement ? el.selectedOptions[0].text : (el as HTMLInputElement).value);
                const textHeight = text.fontBoundingBoxAscent + text.fontBoundingBoxDescent;
                // Chromium native selects report line-height: normal. Measure
                // that font instead of treating parseFloat('normal') as height.
                return {height: el.clientHeight, top: parseFloat(style.paddingTop), bottom: parseFloat(style.paddingBottom), line: Number.isFinite(parseFloat(style.lineHeight)) ? parseFloat(style.lineHeight) : textHeight};
            });
            expect(metrics.height - metrics.top - metrics.bottom, JSON.stringify(metrics)).toBeGreaterThanOrEqual(metrics.line);
        }
        await controls.screenshot({path: info.outputPath(`pricing-rule-controls-${width}.png`)});
        const geometry = await summary.evaluate(el => {
            const children = [...el.children].map(child => child.getBoundingClientRect());
            return { centers: children.map(rect => rect.y + rect.height / 2), nowrap: [...el.children].every(child => getComputedStyle(child).whiteSpace === 'nowrap'), scrolls: el.scrollWidth > el.clientWidth };
        });
        expect(Math.max(...geometry.centers) - Math.min(...geometry.centers)).toBeLessThan(2);
        expect(geometry.nowrap).toBe(true);
        if (width === 390) expect(geometry.scrolls).toBe(true);
        await page.screenshot({ path: info.outputPath(`calculation-line-${width}.png`), fullPage: true });
    }
    await page.setViewportSize({ width: 1440, height: 1000 });
    await expect(editor.getByLabel('模型每次报价', { exact: true })).toHaveValue('0.2');
    page.once('dialog', d => d.dismiss());
    await editor.getByRole('button', { name: '采用到正式报价', exact: true }).click();
    await expect(editor.getByLabel('模型每次报价', { exact: true })).toHaveValue('0.2');
    page.once('dialog', d => d.accept());
    await editor.getByRole('button', { name: '采用到正式报价', exact: true }).click();
    await expect(editor.getByLabel('模型每次报价', { exact: true })).toHaveValue('8');
    await editor.getByRole('button', { name: '手动填价', exact: true }).click();
    await editor.getByLabel('模型每次报价', { exact: true }).fill('7.9');
    await editor.getByRole('tab', { name: /^目标映射/ }).click();
    await expect(editor.getByRole('button', { name: '保存定价并生效', exact: true })).not.toBeVisible();
    await editor.getByLabel('显示友好别名', { exact: true }).fill('alias-only');
    await waitSave(page, () => editor.getByRole('button', { name: '保存并生效', exact: true }).click(), `/models/${id}`);
    let d = await live(request);
    expect(d.config.prices.find((p: any) => p.model_id === id).usd_per_request).toBe('0.2');
    expect(d.config.models.find((m: any) => m.id === id).repricing_required ?? false).toBe(false);
    await editor.getByRole('button', { name: '前往定价', exact: true }).click();
    await expect(editor.getByLabel('模型每次报价', { exact: true })).toHaveValue('7.9');
    await editor.getByRole('button', { name: '权重定价', exact: true }).click();
    await expect(editor.getByLabel('倍率', { exact: true })).toHaveValue('2');
    await waitSave(page, () => editor.getByRole('button', { name: '保存定价并生效', exact: true }).click(), `/models/${id}/reference`);
    d = await live(request);
    expect(d.config.prices.find((p: any) => p.model_id === id).usd_per_request).toBe('7.9');
    expect(d.config.models.find((m: any) => m.id === id).display_name).toBe('alias-only');
    // New unsaved basic information blocks pricing without erasing either form.
    await editor.getByLabel('显示友好别名', { exact: true }).fill('not-yet-saved');
    await editor.getByRole('button', { name: '保存定价并生效', exact: true }).click();
    await expect(editor.getByRole('alert')).toContainText('先保存目标映射');
    await editor.getByLabel('显示友好别名', { exact: true }).fill('alias-only');
    await editor.getByRole('tab', { name: /^目标映射/ }).click();
    await editor.getByLabel('渠道1目标模型1', { exact: true }).fill('changed-target');
    await expect(editor.locator('.repricing-notice').first()).toBeVisible();
    await waitSave(page, () => editor.getByRole('button', { name: '保存并生效', exact: true }).click(), `/models/${id}`);
    d = await live(request);
    expect(d.config.models.find((m: any) => m.id === id).repricing_required).toBe(true);
    expect(d.config.prices.find((p: any) => p.model_id === id).usd_per_request).toBe('7.9');
    await editor.getByRole('button', { name: '关闭弹窗', exact: true }).click();
    await open(page, name, true);
    await expect(editor.getByRole('tab', { name: /待重新定价/ })).toBeVisible();
    // Explicit manual review acknowledges the current map; persisted provenance
    // cannot be silently dropped while the reference view is hidden.
    await editor.getByRole('button', { name: '手动填价', exact: true }).click();
    await editor.getByLabel('模型每次报价', { exact: true }).fill('0.3');
    const acceptReview = async (d: any) => d.accept();
    page.on('dialog', acceptReview);
    await waitSave(page, () => editor.getByRole('button', { name: '保存定价并生效', exact: true }).click(), `/models/${id}/reference`);
    page.off('dialog', acceptReview);
    expect((await live(request)).config.models.find((m: any) => m.id === id).repricing_required ?? false).toBe(false);
    await editor.getByRole('button', { name: '权重定价', exact: true }).click();
    await page.screenshot({ path: info.outputPath('pricing-desktop.png'), fullPage: true });
    for (const width of [1440, 390]) {
        await page.setViewportSize({ width, height: 844 });
        const scroll = editor.locator('.model-pricing-ledger');
        await expect(scroll).toBeVisible();
        expect(await scroll.locator('tbody td').evaluateAll(cells => cells.every(c => getComputedStyle(c).whiteSpace === 'nowrap'))).toBe(true);
        if (width === 390)
            expect(await scroll.evaluate(e => e.scrollWidth > e.clientWidth)).toBe(true);
    }
    await page.screenshot({ path: info.outputPath('pricing-mobile.png'), fullPage: true });
});
test('新建先存映射，未定价与缓存零值、免费校验及409保留输入', async ({ page, request }) => {
    const { name } = await setup(request, 'workbench-new-base');
    await login(page);
    await page.getByRole('button', { name: '新增模型', exact: true }).click();
    const editor = page.locator('.model-composer-dialog');
    await editor.getByLabel('对外模型名称', { exact: true }).fill('workbench-new');
    await editor.getByLabel('渠道1目标模型1', { exact: true }).fill('native');
    await editor.getByRole('tab', { name: /^定价/ }).click();
    await editor.getByRole('switch', { name: '配置定价', exact: true }).check();
    await editor.getByLabel('模型输入报价', { exact: true }).fill('1');
    await editor.getByLabel('模型输出报价', { exact: true }).fill('2');
    await editor.getByRole('button', { name: '保存定价并生效', exact: true }).click();
    await expect(editor.getByRole('alert')).toContainText('先保存目标映射');
    await editor.getByRole('tab', { name: /^目标映射/ }).click();
    await waitSave(page, () => editor.getByRole('button', { name: '保存并生效', exact: true }).click(), '/models');
    let d = await live(request);
    const id = d.config.models.find((m: any) => m.public_name === 'workbench-new').id;
    expect(d.config.prices.some((p: any) => p.model_id === id)).toBe(false);
    await editor.getByRole('button', { name: '前往定价', exact: true }).click();
    await expect(editor.getByLabel('模型输入报价', { exact: true })).toHaveValue('1');
    await editor.getByRole('switch', { name: '启用缓存读报价', exact: true }).check();
    await editor.getByRole('button', { name: '保存定价并生效', exact: true }).click();
    await expect(editor.getByRole('alert')).toContainText('填写缓存读');
    await editor.getByLabel('模型缓存读报价', { exact: true }).fill('0');
    await waitSave(page, () => editor.getByRole('button', { name: '保存定价并生效', exact: true }).click(), `/models/${id}/reference`);
    d = await live(request);
    expect(d.config.prices.find((p: any) => p.model_id === id).cache_read_usd_per_million).toBe('0');
    await editor.getByRole('switch', { name: '启用缓存读报价', exact: true }).uncheck();
    await editor.getByLabel('模型输入报价', { exact: true }).fill('0');
    await editor.getByLabel('模型输出报价', { exact: true }).fill('0');
    await editor.getByRole('button', { name: '保存定价并生效', exact: true }).click();
    await expect(editor.getByRole('alert')).toContainText('免费');
    await editor.getByLabel('明确确认为免费报价', { exact: false }).check();
    await waitSave(page, () => editor.getByRole('button', { name: '保存定价并生效', exact: true }).click(), `/models/${id}/reference`);
    // A concurrent independent model edit invalidates CAS; the form retains input.
    d = await live(request);
    const other = d.config.models.find((m: any) => m.public_name === name);
    await write(request, `models/${other.id}`, { draft_revision: d.revision, public_name: other.public_name, protocols: other.protocols, channel_id: '', routes: [], channel_bindings: other.channel_bindings, display_name: 'remote' }, 'PATCH');
    await editor.getByLabel('模型输出报价', { exact: true }).fill('4');
    await editor.getByRole('button', { name: '保存定价并生效', exact: true }).click();
    await expect(editor.getByRole('alert')).toContainText('输入已保留');
    await expect(editor.getByLabel('模型输出报价', { exact: true })).toHaveValue('4');
    page.once('dialog', d => d.dismiss());
    await editor.getByRole('button', { name: '关闭弹窗', exact: true }).click();
    await expect(editor).toBeVisible();
    page.once('dialog', d => d.accept());
    await editor.getByRole('button', { name: '关闭弹窗', exact: true }).click();
    await expect(editor).toHaveCount(0);
});
test('保存等待时锁定输入，隐藏定价错误保留页签提示', async ({ page, request }) => {
    const {id,name}=await setup(request,'workbench-save-lock');
    await login(page);
    const editor=await open(page,name);
    await editor.getByLabel('显示友好别名',{exact:true}).fill('submitted-value');
    let release!:()=>void;
    const held=new Promise<void>(resolve=>{release=resolve;});
    let entered!:()=>void;
    const started=new Promise<void>(resolve=>{entered=resolve;});
    await page.route(`**/api/admin/live/models/${id}`,async route=>{entered();await held;await route.continue();});
    const response=page.waitForResponse(r=>r.url().endsWith(`/models/${id}`)&&r.request().method()==='PATCH');
    await editor.getByRole('button',{name:'保存并生效',exact:true}).click();
    await started;
    await expect(editor.getByLabel('显示友好别名',{exact:true})).toBeDisabled();
    await expect(editor.getByLabel('渠道1目标模型1',{exact:true})).toBeDisabled();
    release();expect((await response).status()).toBe(200);
    await expect(editor.getByLabel('显示友好别名',{exact:true})).toBeEnabled();
    await editor.getByRole('tab',{name:/^定价/}).click();
    await editor.getByLabel('模型每次报价',{exact:true}).fill('bad');
    await editor.getByRole('button',{name:'保存定价并生效',exact:true}).click();
    await expect(editor.getByRole('alert')).toBeVisible();
    await editor.getByRole('tab',{name:/^目标映射/}).click();
    await expect(editor.getByRole('tab',{name:/定价.*有错误/})).toBeVisible();
    await editor.getByRole('tab',{name:/^定价/}).click();
    await expect(editor.getByRole('alert')).toBeVisible();
    await editor.getByLabel('模型每次报价',{exact:true}).fill('0.4');
    let releasePrice!:()=>void,enteredPrice!:()=>void;
    const heldPrice=new Promise<void>(resolve=>{releasePrice=resolve;}),startedPrice=new Promise<void>(resolve=>{enteredPrice=resolve;});
    await page.route(`**/api/admin/live/models/${id}/reference`,async route=>{enteredPrice();await heldPrice;await route.continue();});
    const priceResponse=page.waitForResponse(r=>r.url().endsWith(`/models/${id}/reference`)&&r.request().method()==='PUT');
    await editor.getByRole('button',{name:'保存定价并生效',exact:true}).click();
    await startedPrice;
    await expect(editor.getByLabel('模型每次报价',{exact:true})).toBeDisabled();
    await expect(editor.getByLabel('显示友好别名',{exact:true})).toBeDisabled();
    releasePrice();expect((await priceResponse).status()).toBe(200);
    await expect(editor.getByLabel('模型每次报价',{exact:true})).toBeEnabled();
    await expect(editor.getByRole('tab',{name:/定价.*有错误/})).toHaveCount(0);
});

test('按Token公式分别展示输入输出及零缓存，排除未参与、零权重和异类价格', async ({ page, request }, info) => {
    const { id, name } = await setup(request, 'workbench-token-formula');
    const d = await live(request), model = d.config.models.find((m: any) => m.id === id);
    for (const [i, binding] of model.channel_bindings.entries()) {
        await write(request, `channels/${binding.channel_id}/pricing-snapshots`, { draft_revision: d.revision, content: JSON.stringify({ success: true, group_ratio: { default: 1 }, data: [0, 1].map(j => i === 1 && j === 0 ? { model_name: `target-${i}-${j}`, quota_type: 1, model_price: 99, enable_groups: ['default'] } : { model_name: `target-${i}-${j}`, quota_type: 0, model_ratio: j + 1, completion_ratio: 2, cache_ratio: 0, enable_groups: ['default'] }) }) });
    }
    await login(page); const editor = await open(page, name, true), ledger = editor.locator('.model-pricing-ledger tbody tr');
    await editor.getByLabel('参考计费类型', { exact: true }).selectOption('token');
    await ledger.nth(0).getByLabel('价格权重 target-0-0',{exact:true}).fill('0.5'); await ledger.nth(1).getByLabel('价格权重 target-0-1',{exact:true}).fill('1.5');
    await ledger.nth(3).getByLabel('价格权重 target-1-1',{exact:true}).fill('0');
    await editor.getByLabel('倍率', { exact: true }).fill('2');
    await editor.getByRole('button', { name: '使用已有快照重新计算', exact: true }).click();
    const formula = editor.locator('.pricing-calculation-formula');
    await expect(formula).toContainText('输入：[(2 × 2 × 0.5 + 4 × 2 × 1.5) ÷ (0.5 + 1.5)] → 7 元/百万Token');
    await expect(formula).toContainText('输出：[(4 × 2 × 0.5 + 8 × 2 × 1.5) ÷ (0.5 + 1.5)] → 14 元/百万Token');
    await expect(formula).toContainText('缓存读：[(0 × 2 × 0.5 + 0 × 2 × 1.5) ÷ (0.5 + 1.5)] → 0 元/百万Token');
    await expect(formula).not.toContainText('99'); await expect(formula).not.toContainText('缓存写');
    await ledger.nth(1).getByRole('checkbox').uncheck();
    await expect(formula).toHaveCount(0);
    await editor.getByRole('button', { name: '使用已有快照重新计算', exact: true }).click();
    await expect(formula).toContainText('输入：[(2 × 2 × 0.5) ÷ (0.5)] → 4 元/百万Token');
    await expect(formula).not.toContainText('1.5');
    expect(await live(request)).toEqual(d);
    await page.screenshot({ path: info.outputPath('token-formula.png'), fullPage: true });
});
