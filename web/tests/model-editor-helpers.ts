import { expect, type Locator } from '@playwright/test';
export async function saveModelMapping(locator: Locator) {
    const page = locator.page(), editor = page.locator('.model-composer-dialog');
    await editor.getByRole('tab', { name: /^目标映射/ }).click();
    const response = page.waitForResponse(r => /\/api\/admin\/live\/models(?:\/[^/]+)?$/.test(r.url()) && ['POST', 'PATCH'].includes(r.request().method()));
    await editor.getByRole('button', { name: '保存并生效', exact: true }).click();
    const r = await response;
    expect(r.status(), await r.text()).toBe(200);
    await expect(editor.getByText('目标映射已保存并生效，正式报价保持原配置。', { exact: false })).toBeVisible();
    return editor;
}
export async function saveModelPricing(locator: Locator) {
    const editor = locator.page().locator('.model-composer-dialog');
    await editor.getByRole('tab', { name: /^定价/ }).click();
    const response = locator.page().waitForResponse(r => r.url().endsWith('/reference') && r.request().method() === 'PUT');
    await editor.getByRole('button', { name: '保存定价并生效', exact: true }).click();
    const r = await response;
    expect(r.status(), await r.text()).toBe(200);
    await expect(editor.getByText('定价已保存并生效，基本信息与路由保持原配置。', { exact: true })).toBeVisible();
    return editor;
}
export async function closeModelEditor(locator: Locator) { const editor = locator.page().locator('.model-composer-dialog'); await editor.getByRole('button', { name: '关闭弹窗', exact: true }).click(); await expect(editor).toHaveCount(0); }
