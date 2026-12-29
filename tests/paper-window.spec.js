import { expect, test } from '@playwright/test';
import { openReader } from './open-reader.js';

test('阅读器贴合 DEsk 纸边，侧栏从工具栏贯通到底栏', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.route('**/api/**', route => route.fulfill({ status: 204 }));
  await page.goto('/');
  await openReader(page, '06');
  const reader = page.locator('#binder-view');
  await expect(reader).toHaveAccessibleName('计算机网络');
  for (const width of [1320, 390]) {
    await page.setViewportSize({ width, height: 816 });
    const paper = await reader.boundingBox();
    const app = await reader.locator('.chapter-leaf').boundingBox();
    const side = await reader.locator('.reader-sidebar').boundingBox();
    const tools = await reader.locator('.notebook-controls').boundingBox();
    const rim = width > 700 ? 8 : 5;
    const top = width > 700 ? 12 : 8;
    expect(app).toEqual({ x: paper.x + rim, y: paper.y + top,
      width: paper.width - 2 * rim, height: paper.height - top - rim });
    expect(side).toMatchObject({ x: app.x, y: app.y, height: app.height });
    expect(tools).toMatchObject({ x: side.x, y: side.y, width: side.width, height: 44 });
    await expect(reader.locator('.leaf-pin')).toBeVisible({ visible: width > 700 });
  }
});

test('DEsk 卷角展开、还原、折起和丢掉，折起时保留阅读位置', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.route('**/api/**', route => route.fulfill({ status: 204 }));
  await page.goto('/');
  await openReader(page, '05');
  const reader = page.locator('#binder-view');
  const toggle = reader.getByRole('button', { name: '纸窗卷角' });
  const waitForPaper = () => expect.poll(() => reader.evaluate(node => node.getAnimations().length)).toBe(0);
  await waitForPaper();
  await reader.getByRole('button', { name: '翻到下一章' }).click();
  await reader.getByRole('textbox', { name: '本章手记' }).fill('正在读第二章');
  const original = await reader.boundingBox();
  await toggle.focus();
  await page.keyboard.press('Enter');
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await expect(reader.getByRole('button', { name: '折起阅读窗' })).toBeFocused();
  await reader.getByRole('button', { name: '展开阅读窗' }).click();
  await waitForPaper();
  expect((await reader.boundingBox()).width).toBeGreaterThan(original.width);
  await toggle.hover();
  await reader.getByRole('button', { name: '还原阅读窗' }).click();
  await waitForPaper();
  expect((await reader.boundingBox()).width).toBeCloseTo(original.width, 0);
  await toggle.hover();
  await reader.getByRole('button', { name: '折起阅读窗' }).click();
  await expect(reader.locator('.paper-fold strong')).toHaveText('操作系统');
  await expect(reader).toBeHidden();
  const packet = page.getByRole('button', { name: '恢复阅读窗：操作系统' });
  await expect(packet).toBeVisible();
  await packet.click();
  await expect(reader).toHaveAttribute('data-motion', 'restore');
  await waitForPaper();
  await expect(reader.locator('.paper-fold')).toHaveCount(0);
  await expect(reader.getByRole('heading', { name: '进程与线程' })).toBeVisible();
  await expect(reader.getByRole('textbox', { name: '本章手记' })).toHaveValue('正在读第二章');
  await toggle.hover();
  await reader.getByRole('button', { name: '返回目录册' }).click();
  await expect(reader.locator('canvas.paper-crumple')).toHaveCount(1);
  await page.keyboard.press('Escape');
  await expect(reader).toBeHidden();
  await expect(reader.locator('canvas.paper-crumple')).toHaveCount(0);
  await expect(packet).toBeHidden();
  await expect(page.locator('#chapter-noteshelf')).toBeVisible();
});

test('减少动态效果时跳过折纸和揉纸，折起后放回书架仍能恢复', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.route('**/api/**', route => route.fulfill({ status: 204 }));
  await page.goto('/');
  await openReader(page, '05');
  const reader = page.locator('#binder-view');
  await reader.getByRole('button', { name: '纸窗卷角' }).hover();
  await reader.getByRole('button', { name: '折起阅读窗' }).click();
  await page.getByRole('button', { name: '放回书架' }).click();
  await page.getByRole('button', { name: '恢复阅读窗：操作系统' }).click();
  await expect(reader).toBeVisible();
  await expect(reader.locator('.paper-fold')).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(reader).toBeHidden();
  await expect(reader.locator('canvas.paper-crumple')).toHaveCount(0);
  await expect(page.locator('#reader-paper-packet')).toBeHidden();
});
