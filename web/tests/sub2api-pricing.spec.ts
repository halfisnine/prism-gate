import { test, expect } from './isolated-service';
import { createServer } from 'node:http';

const admin = 'foundation-test-admin-' + 'a'.repeat(32);
const headers = { Authorization: `Bearer ${admin}` };

test('Sub2API价格来源：读取分组、固定单价、快照、复杂价格和导入，桌面及窄屏', async ({ page, request }, info) => {
  const payload = { code: 0, data: { groups: [{ id: 11, name: 'Claude测试组', rate_multiplier: 0.5, user_rate_multiplier: 0.2, models: [
    { name: 'fixed-token', pricing: { billing_mode: 'token', input_price: 0.000003, output_price: 0.000015, cache_read_price: 0 } },
    { name: 'fixed-request', pricing: { billing_mode: 'per_request', per_request_price: 0.1 } },
    { name: 'tiered-model', pricing: { billing_mode: 'token', input_price: 0.000001, output_price: 0.000002, intervals: [{ min_tokens: 0 }, { min_tokens: 200000 }] } },
  ] }, ...Array.from({length: 25}, (_, i) => ({id: i + 20, name: i === 0 ? '很长的分组名称用于验证列表保持单行并省略多余的文字'.repeat(3) : `候选分组${i}`, rate_multiplier: 1, models: []}))] } };
  let calls = 0;
  const provider = createServer((req, res) => {
    if (req.url !== '/api/v1/model-plaza') { res.writeHead(404).end(); return; }
    calls++;
    res.setHeader('Content-Type', 'application/json');
    res.end(JSON.stringify(payload));
  });
  await new Promise<void>(resolve => provider.listen(0, '127.0.0.1', resolve));
  const address = provider.address();
  if (!address || typeof address === 'string') throw Error('provider');
  try {
    const draft = async () => (await (await request.get('/api/admin/live/draft', { headers })).json()).data;
    const before = await draft();
    const created = await request.post('/api/admin/live/channels', { headers, data: {
      draft_revision: before.revision, name: 'Sub2API价格测试', adapter: 'sub2api',
      base_url: `http://127.0.0.1:${address.port}`, enabled: true, protocols: ['anthropic_messages'], timeouts: {}, error_rules: [],
    } });
    expect(created.status(), await created.text()).toBe(200);
    const initial = await draft();
    await page.goto('/admin/#channels');
    await page.getByLabel('管理员 Key').fill(admin);
    await page.getByRole('button', { name: '登录', exact: true }).click();
    await page.locator('.channel-group').filter({ hasText: 'Sub2API价格测试' }).getByRole('button', { name: '渠道设置', exact: true }).click();
    await page.getByRole('button', { name: '价格来源', exact: true }).click();
    const source = page.getByRole('region', { name: '渠道价格来源', exact: true });
    await expect(source.getByLabel('完整价格URL', { exact: true })).toHaveValue(`http://127.0.0.1:${address.port}/api/v1/model-plaza`);
    const fetch = async () => {
      const [response] = await Promise.all([
        page.waitForResponse(r => r.url().endsWith('/pricing-source/test')),
        source.getByRole('button', { name: '测试获取与解析', exact: true }).click(),
      ]);
      expect(response.status(), await response.text()).toBe(200);
    };
    await fetch();
    const picker = source.getByRole('combobox', {name: '价格分组', exact: true});
    const options = source.getByRole('listbox', {name: '价格分组候选', exact: true});
    await expect(source.locator('.source-auth-settings')).not.toHaveAttribute('open');
    await source.locator('.source-auth-settings > summary').click();
    await expect(source.getByRole('button', {name: '添加请求头', exact: true})).toBeVisible();
    await source.locator('.source-auth-settings > summary').click();
    for (const width of [1440, 942, 390]) {
      await page.setViewportSize({width, height: 1000});
      await picker.click();
      await expect(options.getByRole('option')).toHaveCount(26);
      const box = (await options.boundingBox())!;
      expect(box.height).toBeLessThanOrEqual(260);
      expect(box.width).toBeLessThanOrEqual(480);
      expect(box.x).toBeGreaterThanOrEqual(0);
      expect(box.x + box.width).toBeLessThanOrEqual(width);
      expect(box.y).toBeGreaterThanOrEqual(0);
      expect(box.y + box.height).toBeLessThanOrEqual(1000);
      expect(await options.evaluate(el => el.scrollHeight > el.clientHeight)).toBe(true);
      const row = options.getByRole('option').first();
      const name = (await row.locator('.price-group-name').boundingBox())!;
      const meta = (await row.locator('.price-group-meta').boundingBox())!;
      expect(Math.abs((name.y + name.height / 2) - (meta.y + meta.height / 2))).toBeLessThanOrEqual(2);
      expect(await options.locator('.price-group-name').nth(1).evaluate(el => el.scrollWidth > el.clientWidth && getComputedStyle(el).textOverflow === 'ellipsis')).toBe(true);
      await page.screenshot({path: info.outputPath(`sub2api-groups-${width}.png`), fullPage: true});
      await picker.press('Escape');
      await expect(options).toHaveCount(0);
      await expect(source).toBeVisible();
      const connection = source.locator('.source-connection-fields');
      const modeBox = (await connection.getByLabel('价格来源模式', {exact: true}).boundingBox())!;
      const urlBox = (await connection.getByLabel('完整价格URL', {exact: true}).boundingBox())!;
      if (width > 600) expect(modeBox.y).toBe(urlBox.y);
      expect(modeBox.height).toBe(urlBox.height);
      const actions = source.locator('.source-settings-footer > button');
      const positions = await actions.evaluateAll(els => els.map(el => ({y: el.getBoundingClientRect().y, h: el.getBoundingClientRect().height})));
      expect(new Set(positions.map(p => p.y)).size).toBe(1);
      expect(new Set(positions.map(p => p.h)).size).toBe(1);
      expect(await source.locator('.dialog-body').evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
    }
    await page.setViewportSize({width: 1440, height: 1000});
    // Opening the picker or disclosure must not introduce unsaved edits.
    const dialogs: string[] = [];
    page.on('dialog', async dialog => {dialogs.push(dialog.message()); await dialog.accept();});
    await source.getByRole('button', {name: '关闭', exact: true}).click();
    expect(dialogs).toEqual([]);
    await page.locator('.channel-group').filter({hasText: 'Sub2API价格测试'}).getByRole('button', {name: '渠道设置', exact: true}).click();
    await page.getByRole('button', {name: '价格来源', exact: true}).click();
    await fetch();
    await picker.click();
    await expect(options.getByRole('option').first()).toContainText('Claude测试组');
    await source.getByText('配置渠道参考价格，保存来源或快照不会修改正式报价。', {exact: true}).click();
    await expect(options).toHaveCount(0);
    await expect(source.getByRole('row').filter({ hasText: 'fixed-token' })).toContainText('请先选择');
    expect((await draft()).revision).toBe(initial.revision);
    await picker.fill('Claude');
    await expect(options.getByRole('option')).toHaveCount(1);
    await picker.press('ArrowDown');
    await picker.press('Enter');
    await expect(picker).toHaveValue('Claude测试组 · ID 11');
    await picker.click();
    await options.getByRole('option').first().click();
    await expect(options).toHaveCount(0);
    await fetch();
    const tokenRow = source.getByRole('row').filter({ hasText: 'fixed-token' });
    await expect(tokenRow).toContainText('0.6');
    await expect(tokenRow).toContainText('可用');
    await expect(source.getByRole('row').filter({ hasText: 'fixed-request' })).toContainText('0.02');
    await expect(source.getByRole('row').filter({ hasText: 'tiered-model' })).toContainText('只有最后一个上下文档位可以无上限');
    await source.getByLabel('价格分组', { exact: true }).fill('Claude测试组');
    await source.getByRole('button', { name: '保存来源配置', exact: true }).click();
    await expect(source.getByText('价格来源已保存；正式报价保持不变。', { exact: true })).toBeVisible();
    const saved = await draft();
    expect(saved.config.channels.at(-1).pricing_source.format).toBe('sub2api');
    expect(saved.config.channels.at(-1).pricing_source.group).toBe('11');
    await source.getByRole('button', { name: '拉取并保存价格快照', exact: true }).click();
    await expect(source.getByText('价格快照已保存，可用于参考计算；正式报价保持不变。', { exact: true })).toBeVisible();
    expect((await draft()).revision).toBe(saved.revision);
    expect((await draft()).config.prices).toEqual(initial.config.prices);
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: 1000 });
      await expect(source.getByLabel('价格分组', { exact: true })).toBeVisible();
      expect(await tokenRow.evaluate(el => [...(el as HTMLTableRowElement).cells].every(cell => getComputedStyle(cell).whiteSpace === 'nowrap'))).toBe(true);
      await page.screenshot({ path: info.outputPath(`sub2api-source-${width}.png`), fullPage: true });
    }
    await source.getByLabel('价格来源模式', { exact: true }).selectOption('import');
    await source.getByLabel('Sub2API模型广场JSON', { exact: true }).fill(JSON.stringify(payload));
    const previousCalls = calls;
    await fetch();
    expect(calls).toBe(previousCalls);
    await expect(tokenRow).toContainText('可用');
    // Switching back online must fetch the site, not reuse the hidden import.
    await source.getByLabel('价格来源模式', { exact: true }).selectOption('remote');
    await fetch();
    expect(calls).toBe(previousCalls + 1);
    await source.getByLabel('完整价格URL', { exact: true }).fill(`http://127.0.0.1:${address.port}/missing`);
    const [failure] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith('/pricing-source/test')),
      source.getByRole('button', { name: '测试获取与解析', exact: true }).click(),
    ]);
    expect(failure.status()).toBe(422);
    await expect(source.getByRole('alert')).toContainText('Sub2API模型广场未开放');
  } finally {
    await new Promise<void>(resolve => provider.close(() => resolve()));
  }
});


test('缓存写参考：保留各档价格、逐模型选择、保存重读、切换分组与单行布局', async ({page, request}, info) => {
  const models = ['cache-one','cache-two'].map((name, i) => ({name, pricing: {billing_mode:'token', input_price:0.000005, output_price:0.000025, cache_read_price:0, cache_write_price:0.00000625, cache_write_1h_price:i ? 0.00002 : 0.00001}}));
  const payload = {code:0,data:{groups:[{id:11,name:'Max',rate_multiplier:0.5,models},{id:12,name:'普通',rate_multiplier:1,models}]}};
  let cacheMode: 'all' | 'standard' | 'none' = 'all';
  const provider=createServer((_req,res)=>{
    const body=JSON.parse(JSON.stringify(payload));
    if(cacheMode!=='all') for(const group of body.data.groups) for(const model of group.models) {
      delete model.pricing.cache_write_1h_price;
      if(cacheMode==='none') delete model.pricing.cache_write_price;
    }
    res.setHeader('Content-Type','application/json');res.end(JSON.stringify(body));
  });
  await new Promise<void>(resolve=>provider.listen(0,'127.0.0.1',resolve));
  const address=provider.address();if(!address||typeof address==='string') throw Error('provider');
  try {
    const draft=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;
    const before=await draft();
    const response=await request.post('/api/admin/live/channels',{headers,data:{draft_revision:before.revision,name:'缓存写参考渠道',adapter:'sub2api',base_url:`http://127.0.0.1:${address.port}`,enabled:true,protocols:['anthropic_messages'],timeouts:{},error_rules:[]}});
    expect(response.status(),await response.text()).toBe(200);
    await page.goto('/admin/#channels');await page.getByLabel('管理员 Key').fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();
    const open=async()=>{await page.locator('.channel-group').filter({hasText:'缓存写参考渠道'}).getByRole('button',{name:'渠道设置',exact:true}).click();await page.getByRole('button',{name:'价格来源',exact:true}).click();};
    await open();
    const source=page.getByRole('region',{name:'渠道价格来源',exact:true});
    const fetch=async()=>{const [r]=await Promise.all([page.waitForResponse(r=>r.url().endsWith('/pricing-source/test')),source.getByRole('button',{name:'测试获取与解析',exact:true}).click()]);expect(r.status(),await r.text()).toBe(200);};
    await source.getByRole('combobox',{name:'价格分组',exact:true}).fill('11');await fetch();
    const row=source.getByRole('row').filter({hasText:'cache-one'});
    const quote=row.locator('td').nth(3);
    await expect(quote.locator('[data-price-field="input"] b')).toHaveText('2.5');
    await expect(quote.locator('[data-price-field="output"] b')).toHaveText('12.5');
    await expect(quote.locator('[data-price-field="cache_read"] b')).toHaveText('0');
    await expect(quote.locator('[data-price-field="cache_write_standard"] b')).toHaveText('3.125');
    await expect(quote.locator('[data-price-field="cache_write_1h"] b')).toHaveText('5');
    await expect(row.locator('td').last()).toHaveText('可用');
    const choice=source.getByLabel('缓存写参考 cache-one',{exact:true});
    await expect(choice).toHaveValue('1h');
    for(const width of [1440,942,390]) {
      await page.setViewportSize({width,height:1000});await choice.scrollIntoViewIfNeeded();
      expect(await row.evaluate(el=>[...(el as HTMLTableRowElement).cells].every(cell=>getComputedStyle(cell).whiteSpace==='nowrap'))).toBe(true);
      expect(await source.locator('.dialog-body').evaluate(el=>el.scrollWidth<=el.clientWidth)).toBe(true);
      await page.screenshot({path:info.outputPath(`cache-write-choice-${width}.png`),fullPage:true});
    }
    await page.setViewportSize({width:1440,height:1000});
    const select=async(name:string,kind:string)=>{const [r]=await Promise.all([page.waitForResponse(r=>r.url().endsWith('/pricing-source/test')),source.getByLabel(`缓存写参考 ${name}`,{exact:true}).selectOption(kind)]);expect(r.status(),await r.text()).toBe(200);await expect(source.getByLabel(`缓存写参考 ${name}`,{exact:true})).toBeEnabled();};
    await select('cache-one','1h');await expect(row.locator('td').last()).toHaveText('可用');
    await expect(source.getByLabel('缓存写参考 cache-two',{exact:true})).toHaveValue('1h');
    await select('cache-two','standard');
    const save=async()=>{const [r]=await Promise.all([page.waitForResponse(r=>r.url().endsWith('/pricing-source')&&r.request().method()==='PUT'),source.getByRole('button',{name:'保存来源配置',exact:true}).click()]);expect(r.status(),await r.text()).toBe(200);};
    await save();
    const saved=await draft();const channel=saved.config.channels.at(-1);
    expect(channel.pricing_source.cache_write_choices).toEqual({'cache-one':'1h','cache-two':'standard'});
    await source.getByRole('button',{name:'拉取并保存价格快照',exact:true}).click();
    await expect(source.getByText('价格快照已保存，可用于参考计算；正式报价保持不变。',{exact:true})).toBeVisible();
    const snap=await request.get(`/api/admin/live/channels/${channel.id}/pricing-snapshots`,{headers});
    expect(snap.status()).toBe(200);const snapshot=(await snap.json()).data;
    expect(snapshot.items[0].cache_write).toBe('5');expect(snapshot.items[1].cache_write).toBe('3.125');
    expect((await draft()).config.prices).toEqual(before.config.prices);
    await source.getByRole('button',{name:'关闭',exact:true}).click();await open();await fetch();
    await expect(source.getByLabel('缓存写参考 cache-one',{exact:true})).toHaveValue('1h');
    await expect(source.getByLabel('缓存写参考 cache-two',{exact:true})).toHaveValue('standard');
    cacheMode='standard';await fetch();
    await expect(row).toContainText('原选缓存写入档位已不可用');
    await expect(choice).toHaveValue('1h');
    await select('cache-one','standard');await expect(row.locator('td').last()).toHaveText('可用');
    cacheMode='none';await fetch();await expect(row).toContainText('原选缓存写入档位已不可用');
    const [cleared]=await Promise.all([page.waitForResponse(r=>r.url().endsWith('/pricing-source/test')),choice.selectOption('')]);
    expect(cleared.status(),await cleared.text()).toBe(200);
    await expect(choice).toHaveCount(0);await expect(row.locator('td').last()).toHaveText('可用');
    cacheMode='all';await fetch();
    await source.getByRole('combobox',{name:'价格分组',exact:true}).fill('12');await fetch();
    await expect(source.getByLabel('缓存写参考 cache-one',{exact:true})).toHaveValue('1h');
    await expect(row.locator('td').last()).toHaveText('可用');await save();
    const changed=await request.get(`/api/admin/live/channels/${channel.id}/pricing-snapshots`,{headers});expect(changed.status()).toBe(404);
    expect((await draft()).config.channels.at(-1).pricing_source.cache_write_choices).toBeUndefined();
  } finally {await new Promise<void>(resolve=>provider.close(()=>resolve()));}
});
