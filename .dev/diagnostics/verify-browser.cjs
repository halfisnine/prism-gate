// Invoked while verify-chain.py's local fixtures are running. Only GET requests are allowed.
const fs = require('node:fs'), path = require('node:path'), assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const root = path.resolve(__dirname, '../..'), artifacts = path.resolve(process.argv[2]);
if (!fs.existsSync('/usr/bin/chromium')) {
  const result = spawnSync('docker', ['run', '--rm', '--pull=never', '--network', 'host', '--cpus=1', '--memory=768m',
    '--mount', `type=bind,source=${root},target=${root}`, '--entrypoint', 'node',
    'prismgate:browser-tools-fonts', __filename, artifacts], { stdio: 'inherit' });
  process.exit(result.status ?? 1);
}
const { chromium } = require(path.join(root, 'web/node_modules/playwright-core'));
(async () => {
  const state = JSON.parse(fs.readFileSync(path.join(artifacts, 'gateway-state.json')));
  const summary = JSON.parse(fs.readFileSync(path.join(artifacts, 'summary.json')));
  const browser = await chromium.launch({ executablePath: '/usr/bin/chromium', headless: true, args: ['--no-sandbox'] });
  try {
    const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
    const errors = [], writes = [], queries = [];
    page.on('pageerror', e => errors.push(e.message));
    await page.route('**/api/admin/**', route => {
      if (!['GET', 'HEAD'].includes(route.request().method())) { writes.push(route.request().method()); return route.abort(); }
      if (new URL(route.request().url()).pathname.includes('/diagnostics/')) queries.push(route.request().url());
      return route.continue();
    });
    await page.addInitScript(token => sessionStorage.setItem('prismgate.admin.session', token), state.admin_token);
    await page.goto(state.url + '/admin/#logs');
    const id = summary.cases.find(c => c.mode === 'abrupt').prism_id;
    await page.getByLabel('日志请求 ID', { exact: true }).fill(id);
    await page.getByRole('button', { name: '筛选', exact: true }).click();
    await page.getByRole('button', { name: '详情', exact: true }).first().click();
    const dialog = page.getByRole('dialog', { name: '请求详情', exact: true });
    const panel = dialog.locator('.persistent-diagnostics');
    await panel.waitFor();
    assert.equal(queries.length, 0, 'diagnostics must load only on expand');
    await panel.locator(':scope > summary').click();
    await panel.getByText('已保存', { exact: false }).first().waitFor();
    assert.equal(queries.length, 1);
    assert.ok(await panel.locator('tbody tr').count() > 5);
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 1000 });
      await panel.scrollIntoViewIfNeeded();
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth) <= width, 'no global overflow');
      const cells = await panel.locator('td').evaluateAll(nodes => nodes.map(n => getComputedStyle(n).whiteSpace));
      assert.ok(cells.every(value => value === 'nowrap'));
      assert.equal(await panel.getByRole('button', { name: '重新读取诊断' }).evaluate(n => getComputedStyle(n).whiteSpace), 'nowrap');
      await page.screenshot({ path: path.join(artifacts, `diagnostics-${width}.png`), fullPage: true, animations: 'disabled' });
    }
    await page.route('**/diagnostics/**', route => route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ error: { code: 'not_found', message: 'not found' } }) }));
    await panel.getByRole('button', { name: '重新读取诊断' }).click();
    await panel.getByRole('alert').filter({ hasText: '没有找到持久诊断记录' }).waitFor();
    assert.deepEqual(writes, []); assert.deepEqual(errors, []);
    const result = { passed: true, lazy_load: true, real_diagnostic_records: true, legacy_missing_explained: true, widths: [1440, 390], writes, errors };
    fs.writeFileSync(path.join(artifacts, 'browser-summary.json'), JSON.stringify(result, null, 2));
    console.log(JSON.stringify(result));
  } finally { await browser.close(); }
})().catch(e => { console.error(e); process.exitCode = 1; });
