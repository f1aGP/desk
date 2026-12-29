import { expect, test } from '@playwright/test';
import { openReader } from './open-reader.js';

const localTime = new Date(2026, 0, 31, 10, 31, 12);
const assets = /view-shelf\.webp|shelf-empties\.webp|shelf-no-memo\.webp/;

test.beforeEach(async ({ page }) => {
  await page.route('**/api/subjects/*/materials', route => route.fulfill({ json: { materials: [] } }));
});

test('旧书架地址跳回首页', async ({ page }) => {
  await page.goto('/desk/');
  await expect(page).toHaveURL(new URL('/', page.url()).href);
  await expect(page.locator('#dd')).toHaveAttribute('data-view', 'shelf');
});

test('点击章节标签打开左侧批注阅读器，目录可换章', async ({ page }) => {
  const errors = [], requests = [];
  const contextPath = '/api/subjects/architecture/chapters/3/context';
  await page.route('**/api/subjects/*/chapters/*/context', route => route.fulfill({ status: 204 }));
  await page.route(`**${contextPath}`, route => route.fulfill({ json: {
    subject_id: 'architecture', subject_title: '计算机组成原理', chapter: 3, chapter_title: '存储系统（服务端）',
  } }));
  page.on('pageerror', error => errors.push(error.message));
  page.on('request', request => requests.push(request.url()));
  page.on('response', response => { if (response.status() >= 400) errors.push(response.url()); });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/');
  await expect(page.locator('#dd')).toHaveAttribute('data-view', 'shelf');
  await expect(page.locator('#shelf-scene')).toHaveCSS('transform', /^matrix3d/);
  await expect(page.locator('#shelf-books button')).toHaveCount(10);
  await expect.poll(() => page.evaluate(() => [...document.fonts].some(font =>
    font.family === 'Desk Hand' && font.status === 'loaded'))).toBe(true);
  await openReader(page, '01');
  const binder = page.locator('#binder-view');
  await expect(binder).toBeVisible();
  await expect(binder.getByRole('heading', { name: '计算机系统概论' })).toBeVisible();
  const book = await binder.locator('.chapter-leaf').boundingBox();
  const viewport = page.viewportSize();
  expect(book.width).toBeLessThan(viewport.width);
  expect(book.height).toBeLessThan(viewport.height);
  const left = await binder.getByRole('complementary', { name: '阅读侧栏' }).boundingBox();
  const right = await binder.getByRole('article').boundingBox();
  expect(left.x + left.width).toBeLessThanOrEqual(right.x);
  await binder.getByRole('button', { name: '目录', exact: true }).click();
  const index = binder.getByRole('navigation', { name: '章节目录' });
  await expect(index.getByRole('button', { name: '计算机系统概论' })).toHaveAttribute('aria-current', 'page');
  await index.getByRole('button', { name: '存储系统', exact: true }).click();
  await expect(binder.getByRole('heading', { name: '存储系统（服务端）' })).toBeVisible();
  await expect.poll(() => binder.evaluate(node => getComputedStyle(node, '::backdrop').backgroundColor))
    .toBe('rgba(20, 12, 7, 0.25)');
  await binder.getByRole('button', { name: '目录', exact: true }).click();
  await page.keyboard.press('Escape');
  await expect(index).toBeHidden();
  await expect(binder.getByRole('heading', { name: '存储系统（服务端）' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(binder).toBeHidden();
  await page.getByRole('button', { name: '放回书架' }).click();
  await expect(page.getByRole('button', { name: '收藏夹 01', exact: true })).toBeFocused();
  await openReader(page, '02');
  await expect(page.getByRole('heading', { name: '绪论与算法分析' })).toBeVisible();
  await expect.poll(() => requests.filter(url => url.endsWith('/context')).map(url => new URL(url).pathname)).toEqual([
    '/api/subjects/architecture/chapters/1/context', contextPath, '/api/subjects/data-structures/chapters/1/context',
  ]);
  expect(requests.filter(url => assets.test(url))).toHaveLength(3);
  expect(requests.filter(url => /(?:post|letter)/.test(url))).toEqual([]);
  expect(errors).toEqual([]);
});

test('离线仍可阅读、自测，手记按章保存且保留旧记录', async ({ page }) => {
  await page.route('**/api/subjects/*/chapters/*/context', route => route.fulfill({ status: 503 }));
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/');
  await page.evaluate(() => localStorage.setItem('desk-chapter-workspace-v1', JSON.stringify({
    'os:0': { questions: ['旧问题'] }, os: { memory: [{ text: '旧记忆' }] },
  })));
  await page.reload();
  const open = subject => openReader(page, subject);
  const chapter = page.getByRole('region', { name: '章节页' });
  const journal = chapter.getByRole('complementary', { name: '随读手记' });
  const notes = journal.getByRole('textbox', { name: '本章手记' });
  await open('05');
  expect((await journal.boundingBox()).x).toBeLessThan((await chapter.getByRole('article').boundingBox()).x);
  await expect(chapter.getByRole('button', { name: '对话', exact: true })).toHaveCount(0);
  await chapter.getByText('想一想 · 展开提示').click();
  await expect(chapter.getByText(/想想文件权限/)).toBeVisible();
  await expect(notes).toHaveValue('旧问题');
  await notes.fill('复习调度\n想想文件权限');

  await page.reload();
  await open('02');
  await expect(notes).toHaveValue('');
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: '放回书架' }).click();
  await open('05');
  await expect(notes).toHaveValue('复习调度\n想想文件权限');
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem('desk-chapter-workspace-v1')).os.memory)).toEqual([{ text: '旧记忆' }]);
});

test('笔模式可圈选多行讲义，预览、清除和翻页都不会发起讲解', async ({ page }) => {
  let turns = 0;
  await page.route('**/api/**', route => {
    if (new URL(route.request().url()).pathname.endsWith('/turn')) turns++;
    return route.fulfill({ status: 503 });
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/');
  await openReader(page, '05');

  const pen = page.getByRole('button', { name: '笔', exact: true });
  const preview = page.locator('.coach-mark-preview');
  const clear = page.getByRole('button', { name: '清除圈选' });
  const ink = page.locator('.reader-ink');
  await expect(pen).toHaveAttribute('aria-pressed', 'false');
  await expect(ink).toHaveCSS('pointer-events', 'none');
  await pen.click();
  await expect(pen).toHaveAttribute('aria-pressed', 'true');
  await expect(ink).toHaveCSS('pointer-events', 'auto');

  const bounds = await page.locator('.reader-content').evaluate(content => {
    const range = new Range();
    range.setStart(content.firstElementChild.firstChild, 0);
    const last = content.querySelector('li').firstChild;
    range.setEnd(last, last.length);
    const rects = [...range.getClientRects()];
    return {
      left: Math.min(...rects.map(r => r.left)) - 4,
      right: Math.max(...rects.map(r => r.right)) + 4,
      top: Math.min(...rects.map(r => r.top)) - 4,
      bottom: Math.max(...rects.map(r => r.bottom)) + 4,
    };
  });
  async function circle() {
    const { left, top, right, bottom } = bounds;
    // The top-left of the text bounding box lies outside the tilted ink surface.
    await page.mouse.move(right, top);
    await page.mouse.down();
    for (const [x, y] of [[right, bottom], [left, bottom], [left, top], [right, top]]) {
      await page.mouse.move(x, y, { steps: 5 });
    }
    await page.mouse.up();
  }
  await circle();
  await expect(preview).toContainText('谁给它分配内存');
  await expect(preview).toContainText('应用程序');
  await expect(preview).not.toContainText('处理器 · 内存 · 设备');
  expect(await page.evaluate(() => CSS.highlights.get('desk-circle').size)).toBe(2);
  await pen.click();
  await expect(ink).toHaveCSS('pointer-events', 'none');
  await expect(preview).toBeVisible();
  await clear.click();
  await expect(preview).toBeHidden();
  expect(await page.evaluate(() => CSS.highlights.has('desk-circle'))).toBe(false);
  await pen.click();
  await circle();
  await expect(preview).toBeVisible();
  await page.getByRole('button', { name: '纸窗卷角' }).hover();
  await page.getByRole('button', { name: '返回目录册' }).click();
  await page.locator('#chapter-noteshelf button[aria-haspopup=dialog]').first().click();
  await expect(preview).toBeHidden();
  await expect(pen).toHaveAttribute('aria-pressed', 'false');
  expect(turns).toBe(0);
});

test('换章后读取章节，往返保留手记', async ({ page }) => {
  const loads = [];
  await page.route('**/api/subjects/os/chapters/*/context', route => {
    loads.push(new URL(route.request().url()).pathname);
    return route.fulfill({ status: 503 });
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/');
  await openReader(page, '05');
  const reader = page.locator('.panel-right > article.reader-leaf');
  const corner = page.getByRole('button', { name: '翻到下一章' });
  const notes = page.getByRole('textbox', { name: '本章手记' });
  await notes.fill('第一章的手记');
  await expect.poll(() => loads.length).toBe(1);
  await corner.click();
  await expect.poll(() => loads.length).toBe(2);
  await expect(reader.getByRole('heading', { name: '进程与线程' })).toBeVisible();
  await expect(notes).toHaveValue('');
  await page.getByRole('button', { name: '翻到上一章' }).focus();
  await page.keyboard.press('Enter');
  await expect(reader.getByRole('heading', { name: '操作系统概述' })).toBeVisible();
  await expect(notes).toHaveValue('第一章的手记');
});

test('移除手动贴纸入口，示例讲义的手记与旧数据不受影响', async ({ page }) => {
  await page.route('**/api/subjects/*/chapters/*/context', route => route.fulfill({ status: 204 }));
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/');
  await page.evaluate(() => localStorage.setItem('desk-chapter-workspace-v1', JSON.stringify({ 'os:0': { sticky: { text: '旧便签' } } })));
  await page.reload();
  await openReader(page, '05');
  await expect(page.locator('.sticky-pads')).toBeHidden();
  await expect(page.getByRole('textbox', { name: '本章便利贴' })).toHaveCount(0);
  await page.getByRole('textbox', { name: '本章手记' }).fill('复习调度');
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem('desk-chapter-workspace-v1'))['os:0'])).toEqual({ sticky: { text: '旧便签' }, journal: '复习调度' });
});

test('书架移除旧便签本后不改动本地记录', async ({ page }) => {
  await page.route('**/api/subjects/os/chapters/1/context', route => route.fulfill({ status: 204 }));
  await page.goto('/');
  await page.evaluate(() => localStorage.setItem('desk-memo', JSON.stringify(['复习存储系统'])));
  await page.reload();
  await expect(page.locator('#shelf-tools')).toBeVisible();
  await expect(page.locator('#show-memo, #memo')).toHaveCount(0);
  await page.getByRole('button', { name: '收藏夹 05', exact: true }).click();
  await expect(page.getByRole('dialog', { name: '收藏夹 05' })).toBeVisible();
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem('desk-memo')))).toEqual(['复习存储系统']);
});

test('点击钟表右侧空地可上传教材，失败后可以重试', async ({ page }) => {
  const requests = [];
  await page.route('**/api/subjects/os/materials', route => {
    requests.push(route.request());
    return requests.length === 1
      ? route.fulfill({ status: 500, json: { error: '无法保存教材' } })
      : route.fulfill({ status: 201, json: { id: 1, filename: 'book.pdf', parse_status: 'ready' } });
  });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/');
  const hotspot = page.getByRole('button', { name: '导入教材' });
  await hotspot.click({ position: { x: 8, y: 8 } });
  const dialog = page.getByRole('dialog', { name: '导入教材' });
  await expect(dialog).toBeVisible();
  const folders = dialog.getByLabel('收藏夹编号');
  await expect(folders).toHaveValue('');
  await expect(folders.locator('option:not([value=""])')).toHaveCount(10);
  await folders.selectOption({ label: '收藏夹 05' });
  await dialog.getByLabel('教材 PDF').setInputFiles({
    name: 'book.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.7\n%%EOF'),
  });
  const upload = dialog.getByRole('button', { name: '上传 PDF' });
  await upload.click();
  await expect(dialog.getByRole('status')).toHaveText('无法保存教材');
  await upload.click();
  await expect(dialog.getByRole('status')).toContainText('已上传至「收藏夹 05」，解析完成');
  expect(requests).toHaveLength(2);
  expect(requests[1].method()).toBe('POST');
  expect(requests[1].headers()['content-type']).toContain('multipart/form-data; boundary=');
  expect(requests[1].postData()).toContain('name="file"; filename="book.pdf"');
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(hotspot).toBeFocused();
  await page.getByRole('button', { name: '返回桌面' }).click();
  await expect(hotspot).toBeHidden();
});

test('台历可以翻月，正确处理跨年', async ({ page }) => {
  await page.clock.install({ time: localTime });
  await page.goto('/');
  await page.getByRole('button', { name: '打开台历' }).click();
  await expect(page.getByRole('heading', { name: '2026 年 1 月' })).toBeVisible();
  await expect(page.locator('[aria-current="date"]')).toHaveText('31');
  await page.getByRole('button', { name: '上个月' }).click();
  await expect(page.getByRole('heading', { name: '2025 年 12 月' })).toBeVisible();
  await expect(page.locator('[aria-current="date"]')).toHaveCount(0);
  await page.getByRole('button', { name: '下个月' }).click();
  await expect(page.getByRole('heading', { name: '2026 年 1 月' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toBeHidden();
});

test('窄屏保持原场景比例，返回桌面后数字钟继续走时', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.clock.install({ time: localTime });
  await page.goto('/');
  const desk = page.locator('#dd');
  await expect(desk).toHaveAttribute('data-view', 'shelf');
  const { width, height } = await desk.boundingBox();
  expect(width / height).toBeCloseTo(1.6, 2);
  await desk.focus();
  await page.keyboard.press('Escape');
  await expect(desk).toHaveAttribute('data-view', 'desk');
  const clock = page.locator('#dd-canvas');
  const clockImage = () => clock.evaluate(canvas =>
    Array.from(canvas.getContext('2d').getImageData(516, 0, 320, 66).data).join(','));
  const firstFrame = await clockImage();
  await page.clock.runFor(1100);
  await expect.poll(clockImage).not.toBe(firstFrame);
  await page.keyboard.press('a');
  await expect(desk).toHaveAttribute('data-view', 'shelf');
});
