import {test, expect} from './isolated-service';
const admin = 'foundation-test-admin-' + 'a'.repeat(32), headers = {Authorization: `Bearer ${admin}`};

for (const configured of [false, true]) test(`请求头主动编辑前不提供自动填充入口：${configured ? '已存Cookie' : '空Cookie预置'}`, async ({page, request}, info) => {
  const live = async () => (await (await request.get('/api/admin/live/draft', {headers})).json()).data;
  let d = await live();
  let r = await request.post('/api/admin/live/channels', {headers, data: {
    draft_revision: d.revision, name: '自动填充关闭保护', adapter: 'newapi', base_url: 'https://autofill.example.test',
    enabled: true, protocols: ['openai_chat'], timeouts: {}, error_rules: [],
  }});
  expect(r.status()).toBe(200); d = (await r.json()).data;
  const channel = d.config.channels[0];
  r = await request.put(`/api/admin/live/channels/${channel.id}/pricing-source`, {headers, data: {
    draft_revision: d.revision, source: {mode: 'remote', url: 'https://autofill.example.test/api/pricing', group: 'default', units_per_cny: '200', display_multiplier: '1'},
    headers: configured ? {Cookie: 'stored-fixture-cookie'} : {},
  }});
  expect(r.status()).toBe(200); d = (await r.json()).data;
  // Simulate a manager which ignores autocomplete attributes and fills mounted
  // secret fields, including those in hidden tabs. No real browser passwords.
  await page.addInitScript(() => {
    const seen = new WeakSet<HTMLInputElement>();
    new MutationObserver(() => {
      for (const el of document.querySelectorAll<HTMLInputElement>('input[type="password"][aria-label^="请求头值"]')) {
        if (seen.has(el)) continue;
        seen.add(el);
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(el, 'manager-injected-fixture');
        el.dispatchEvent(new Event('input', {bubbles: true}));
        el.dispatchEvent(new Event('change', {bubbles: true}));
      }
    }).observe(document, {childList: true, subtree: true});
  });
  const prompts: string[] = [], writes: string[] = [];
  page.on('dialog', async dialog => {prompts.push(dialog.message()); await dialog.dismiss();});
  page.on('request', req => {if (req.url().includes('/api/admin/') && !['GET', 'HEAD'].includes(req.method())) writes.push(req.method());});
  await page.goto('/admin/#channels');
  await page.getByLabel('管理员 Key', {exact: true}).fill(admin);
  await page.getByRole('button', {name: '登录', exact: true}).click();
  await expect(page.getByRole('button', {name: '渠道设置', exact: true})).toBeVisible();
  expect(writes.splice(0)).toEqual(['POST']); // Successful login audit only.
  const editor = page.getByRole('dialog', {name: '渠道配置与凭据池', exact: true});
  const open = async () => {await page.getByRole('button', {name: '渠道设置', exact: true}).click(); await expect(editor).toBeVisible();};
  await open();
  await expect(editor.locator('input[type="password"]')).toHaveCount(0);
  await editor.getByRole('button', {name: '关闭弹窗', exact: true}).click();
  await expect(editor).toBeHidden(); expect(prompts).toEqual([]);
  await open(); await editor.getByRole('button', {name: '价格来源', exact: true}).click();
  const source = editor.getByRole('region', {name: '渠道价格来源', exact: true});
  await source.locator('.source-auth-settings > summary').click();
  const edit = source.getByRole('button', {name: `${configured ? '修改' : '填写'}请求头值1`, exact: true});
  await expect(edit).toBeVisible(); await expect(source.getByLabel('请求头值1', {exact: true})).toHaveCount(0);
  for (const width of [1440, 390]) {
    await page.setViewportSize({width, height: 1000});
    await expect(edit).toBeVisible();
    await editor.screenshot({path: info.outputPath(`header-${width}.png`), animations: 'disabled'});
  }
  await page.setViewportSize({width: 1440, height: 1000});
  await page.mouse.click(3, 3); await expect(editor).toBeHidden(); expect(prompts).toEqual([]);
  await open(); await editor.getByRole('button', {name: '价格来源', exact: true}).click();
  await source.locator('.source-auth-settings > summary').click();
  await edit.click();
  const value = source.getByLabel('请求头值1', {exact: true});
  await expect(value).toHaveValue('manager-injected-fixture');
  await editor.getByRole('button', {name: '关闭弹窗', exact: true}).click();
  await expect(editor).toBeVisible(); expect(prompts.splice(0)).toHaveLength(1);
  await value.fill('');
  await editor.getByRole('button', {name: '关闭弹窗', exact: true}).click();
  await expect(editor).toBeHidden(); expect(prompts).toEqual([]);
  expect(writes).toEqual([]); expect(await live()).toEqual(d);
});
