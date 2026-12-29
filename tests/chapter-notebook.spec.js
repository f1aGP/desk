import { expect, test } from '@playwright/test';
import { openReader } from './open-reader.js';

test('章节便签打开阅读侧栏，切换伴学不遮住教材或发送请求', async ({ page }) => {
  const requests = [];
  await page.route('**/api/**', route => {
    if (!route.request().url().endsWith('/turn')) return route.fulfill({ status: 204 });
    requests.push(route.request());
    return route.fulfill({ json: { demo: true, messages: [{ role: 'assistant', text: '就绪的进程只是在等待 CPU。' }] } });
  });
  await page.goto('/');
  const spine = page.getByRole('button', { name: '收藏夹 05', exact: true });
  await spine.click();
  await page.getByRole('button', { name: '查看示例讲义' }).click();
  const shelf = page.locator('#chapter-noteshelf');
  await expect(shelf.locator('ol button')).toHaveCount(7);
  await shelf.getByRole('button', { name: '下一张' }).click();
  await expect(shelf.locator('output')).toHaveText('02 / 7');
  const note = shelf.getByRole('button', { name: '第 2 章 进程与线程' });
  await note.click();
  const reader = page.locator('#binder-view');
  const notes = reader.getByRole('button', { name: '便签', exact: true });
  const sidebar = reader.getByRole('complementary', { name: '阅读侧栏' });
  const heading = reader.getByRole('heading', { name: '进程与线程' });
  await expect(sidebar).toBeVisible();
  await expect(heading).toBeVisible();
  await expect(sidebar).toHaveCSS('font-family', /^Inter,/);
  await expect(reader.locator('.reader-leaf')).toHaveCSS('font-family', /^Bitter,/);
  await expect(sidebar.getByRole('button', { name: '伴学问答' }).locator('img')).toBeVisible();
  await notes.click();
  await expect(sidebar).toBeHidden();
  await notes.click();
  await sidebar.getByRole('button', { name: '伴学问答' }).click();
  const coach = sidebar.getByRole('region', { name: '伴学问答' });
  const text = coach.getByRole('textbox', { name: '向伴学提问' });
  const send = coach.getByRole('button', { name: '问伴学' });
  await expect(send).toBeDisabled();
  const emptyHeight = (await text.boundingBox()).height;
  await text.fill('什么是就绪？');
  await text.press('Shift+Enter');
  await text.pressSequentially('举个例子。');
  const question = '什么是就绪？\n举个例子。';
  await expect(text).toHaveValue(question);
  expect((await text.boundingBox()).height).toBeGreaterThan(emptyHeight);
  await expect(send).toBeEnabled();
  await text.dispatchEvent('keydown', { key: 'Enter', isComposing: true, bubbles: true, cancelable: true });
  await sidebar.getByRole('button', { name: '批注', exact: true }).click();
  await sidebar.getByRole('button', { name: '伴学问答' }).click();
  await expect(text).toHaveValue(question);
  await expect(heading).toBeVisible();
  expect(requests).toHaveLength(0);
  await text.press('Enter');
  await expect(coach.getByRole('log')).toContainText('就绪的进程只是在等待 CPU。');
  await expect(coach.getByRole('status')).toContainText('本地演示');
  expect(requests).toHaveLength(1);
  expect(new URL(requests[0].url()).pathname).toBe('/api/subjects/os/turn');
  expect(requests[0].postDataJSON()).toEqual({ chapter: 2, text: question });
  await expect(text).toHaveValue('');
  await expect(send).toBeDisabled();
  await reader.getByRole('button', { name: '纸窗卷角' }).hover();
  await reader.getByRole('button', { name: '返回目录册' }).click();
  await expect(note).toBeFocused();
  await shelf.getByRole('button', { name: '放回书架' }).click();
  await expect(spine).toBeFocused();
});

test('手记与伴学输入框按同一侧栏宽度对齐', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.route('**/api/**', route => route.fulfill({ status: 204 }));
  await page.goto('/');
  await openReader(page, '05');
  await page.evaluate(() => document.fonts.ready);
  const sidebar = page.getByRole('complementary', { name: '阅读侧栏' });
  async function checkGutters(field) {
    const bounds = await sidebar.boundingBox();
    const input = await field.boundingBox();
    expect(input.x - bounds.x).toBeCloseTo(10, 1);
    expect(bounds.x + bounds.width - (input.x + input.width)).toBeCloseTo(10, 1);
  }
  for (const viewport of [{ width: 1440, height: 900 }, { width: 390, height: 844 }]) {
    await page.setViewportSize(viewport);
    await sidebar.getByRole('button', { name: '批注', exact: true }).click();
    await sidebar.getByRole('textbox', { name: '本章手记' }).fill('1');
    await checkGutters(sidebar.getByRole('textbox', { name: '本章手记' }));
    await sidebar.getByRole('button', { name: '伴学问答' }).click();
    await sidebar.getByRole('textbox', { name: '向伴学提问' }).fill('1');
    await checkGutters(sidebar.locator('.coach-composer'));
  }
});
