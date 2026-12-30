import { expect, test } from '@playwright/test';

// Small, printable fixture generated in memory; the browser runs the real PDF.js worker.
function samplePDF() {
  const objects = ['<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Kids [4 0 R 6 0 R 8 0 R] /Count 3 >>',
    '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>'];
  for (let page = 1; page <= 3; page++) {
    const stream = `BT /F1 20 Tf 45 638 Td (Page ${page}) Tj ET\n`;
    objects.push(`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 590 780] /Resources << /Font << /F1 3 0 R >> >> /Contents ${3+page*2} 0 R >>`,
      `<< /Length ${stream.length} >>\nstream\n${stream}endstream`);
  }
  let pdf = '%PDF-1.4\n';
  const offsets = objects.map((body, i) => {
    const offset = pdf.length;
    pdf += `${i+1} 0 obj\n${body}\nendobj\n`;
    return `${String(offset).padStart(10, '0')} 00000 n \n`;
  });
  const start = pdf.length;
  return Buffer.from(`${pdf}xref\n0 ${objects.length+1}\n0000000000 65535 f \n${offsets.join('')}trailer\n<< /Size ${objects.length+1} /Root 1 0 R >>\nstartxref\n${start}\n%%EOF\n`);
}

async function installBook(page) {
  const base = '/api/subjects/os/materials';
  const calls = [], batches = [];
  let position = { locator: 1 };
  await page.route('**/api/**', route => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    if (path === base) return route.fulfill({ json: { materials: [{ id: 4, filename: 'example.pdf', created_at: 'today' }] } });
    if (path === `${base}/4/file`) return route.fulfill({ contentType: 'application/pdf', body: samplePDF() });
    if (path.endsWith('/position')) {
      if (req.method() === 'PUT') position = req.postDataJSON();
      return route.fulfill({ json: position });
    }
    if (path.endsWith('/ink') && req.method() === 'GET') return route.fulfill({ json: { batches } });
    if (req.method() === 'DELETE') {
      const i = batches.findIndex(b => path.endsWith(`/ink/${b.id}`));
      if (i !== -1) batches.splice(i, 1);
      return route.fulfill({ status: 204 });
    }
    if (req.method() === 'POST') {
      const body = req.postDataJSON();
      calls.push({ path, body });
      const n = Number(path.split('/').at(-2));
      const makeBatch = (page, chapter) => ({ id: body.preview ? 0 : batches.length + 1, page,
        marks: [{ quote: 'Page', kind: 'circle', color: 'red', chapter, note: '手写旁批', rect: [.075,.16,.156,.19], line_end: .2 }] });
      if (path.endsWith('/coach')) {
        if (body.text === '这一页讲了什么？') return route.fulfill({ json: { answer: `读到第 ${n} 页。` } });
        if (body.text === '把这个留在页边') return route.fulfill({ json: { answer: '尚未写入', confirm: 'one-time',
          sources: [{ index: 1, page: 2, quote: 'Page 2', kind: 'circle', color: 'red', note: '手写旁批', rect: [.075,.16,.156,.19] }] } });
        if (body.text === '先复习什么？') return route.fulfill({ json: { answer: '先读这里。〔1〕',
          sources: [{ index: 1, page: 3, quote: 'Page 3', rect: [.075,.16,.156,.19] }] } });
        const added = [];
        for (const p of body.confirm ? [2] : body.text.includes('前五章') ? [2, 3] : [n]) {
          const batch = makeBatch(p, p - 1);
          batches.push(batch);
          added.push(batch);
        }
        return route.fulfill({ json: { answer: `已圈画 ${added.length} 处`, batches: added } });
      }
      const batch = makeBatch(n);
      if (body.breakdown) {
        batch.marks = ['看初值', '检查循环条件'].map((note, i) => {
          const rect = [.075,.16+i*.03,.156,.19+i*.03];
          return { kind: 'point', topic: '循环求和', note, detail: `这里是第 ${i+1} 条讲解`, rect, rects: [rect, [.075,.22,.13,.25]] };
        });
      }
      if (!body.preview) batches.push(batch);
      return route.fulfill({ json: batch });
    }
    return route.fulfill({ json: { blocks: [{ id: 1, rect: [.075,.15,.3,.2] }] } });
  });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  const open = async () => {
    await page.goto('/');
    await page.getByRole('button', { name: '收藏夹 05' }).click();
    await page.getByRole('button', { name: '打开 example.pdf' }).click();
    await expect(page.locator('.pdfViewer canvas').first()).toBeVisible();
  };
  return { open, calls, batches, position: () => position };
}

test('连续滚读、目录、全文搜索和缩放，重开恢复位置，不提交伴学任务', async ({ page }) => {
  const book = await installBook(page);
  await book.open();
  const number = page.getByLabel('跳到 PDF 页码');
  const first = page.locator('.page[data-page-number="1"] canvas').first();
  const width = await first.evaluate(c => c.width);
  await page.getByRole('button', { name: '放大', exact: true }).click();
  await expect.poll(() => first.evaluate(c => c.width)).toBeGreaterThan(width);
  await page.getByRole('button', { name: '适应宽度' }).click();
  await page.locator('.pdf-scroll').evaluate(el => { el.scrollTop = el.querySelector('.page').offsetHeight + 100; });
  await expect(number).toHaveValue('2');
  await page.getByRole('button', { name: '目录', exact: true }).click();
  await page.locator('#notebook-index').getByText('第 3 页').click();
  await expect(number).toHaveValue('3');
  await page.keyboard.press('Control+f');
  const find = page.getByRole('searchbox', { name: '搜索 PDF 正文和批注' });
  await find.fill('Page 2');
  await expect(page.locator('.pdf-find output')).toHaveText('1 / 1');
  await find.press('Escape');
  await expect(number).toHaveValue('2');
  await expect.poll(() => book.position().locator).toBe(2);
  await book.open();
  await expect(number).toHaveValue('2');
  await expect(page.locator('.pdf-targets')).toHaveCount(0);
  expect(book.calls).toHaveLength(0);
});

async function selectFirstLine(page, action = '旁批选段') {
  const line = page.locator('.page[data-page-number="1"] .textLayer span').filter({ hasText: 'Page 1' }).first();
  await line.evaluate(el => {
    const range = document.createRange();
    range.selectNodeContents(el);
    const selection = window.getSelection();
    selection.removeAllRanges();
    selection.addRange(range);
  });
  await line.dispatchEvent('pointerup');
  await page.getByRole('button', { name: action, exact: true }).click();
  if (action === '没弄懂' || action === '考考我') return;
  await expect(page.locator('.ink-scope')).toContainText('Page 1');
  expect(await page.evaluate(() => [...CSS.highlights.get('desk-ink-scope')][0].toString())).toBe('Page 1');
}

test('疑问和阅读位置分别恢复，回原文、答题、按误选重讲并重新打开', async ({ page }) => {
  const book = await installBook(page);
  const actions = [];
  let card;
  const source = { index: 1, page: 1, quote: 'Page 1', rect: [.075,.16,.156,.19] };
  await page.route('**/materials/4/study**', route => {
    const req = route.request();
    if (req.method() === 'GET') return route.fulfill({ json: { cards: card ? [card] : [] } });
    const body = req.postDataJSON();
    actions.push(body.action ?? 'save');
    if (!body.action) {
      expect(body.selection).toBe('Page 1');
      card = { ...body, id: 8, revision: 1, rect: source.rect };
    } else {
      expect(body.revision).toBe(card.revision);
      if (body.action !== 'focus') card.revision++;
      if (body.action === 'quiz') card.quiz = { question: '哪种条件才足够？', choices: ['仅条件甲', '同时满足甲乙', '只要乙'] };
      if (body.action === 'answer') {
        expect(body.choice).toBe(1);
        card.attempts = [{ ...card.quiz, choice: 1, correct: 2, result: 'retry', feedback: { text: '还需要乙。', sources: [source] } }];
        delete card.quiz;
      }
      if (body.action === 'explain') card.lesson = { after_attempts: 1, text: '你上次只考虑了甲。', sources: [source], keywords: ['条件乙'], related: [{ ...source, page: 2, quote: 'Page 2' }] };
      if (body.action === 'teach_back') card.lesson = { after_attempts: 1, restatement: body.restatement, text: '换个情境，只有乙呢？', sources: [source] };
      if (body.action === 'resolve' || body.action === 'reopen') card.resolved = body.action === 'resolve';
    }
    return route.fulfill({ json: card });
  });
  const panel = page.getByRole('region', { name: '本书学习线索' });
  const click = name => panel.getByRole('button', { name }).click();
  await book.open();
  await selectFirstLine(page, '没弄懂');
  await page.getByLabel('记下我的疑问').fill('为什么还需要另一个条件？');
  await click('记下疑问');
  await expect(page.locator('.study-underline')).toHaveCount(1);
  const jump = page.getByLabel('跳到 PDF 页码');
  await jump.fill('2');
  await jump.press('Enter');
  await expect.poll(() => book.position().locator).toBe(2);
  await book.open();
  await expect(jump).toHaveValue('2');
  await click(/为什么还需要/);
  await click(/回到原文/);
  await expect(jump).toHaveValue('1');
  await expect(page.locator('.coach-source-focus')).toBeInViewport();
  expect(actions).toEqual(['save', 'focus']);
  await click('考考我');
  await click(/仅条件甲/);
  await expect(panel).toContainText('参考答案：同时满足甲乙');
  await click('讲讲我错在哪');
  await expect(panel).toContainText('你上次只考虑了甲');
  await expect(panel).toContainText('本章检索词 · 条件乙');
  await panel.getByText(/还查到了哪些原文/).click();
  await click(/P2.*Page 2/);
  await expect(jump).toHaveValue('2');
  await panel.getByText('我来讲，伴学追问').click();
  await panel.getByLabel('我的理解').fill('只有甲是不够的。');
  await click('请追问我');
  await expect(panel).toContainText('换个情境，只有乙呢？');
  await click('已解决');
  await expect(page.locator('.study-underline')).toHaveCount(0);
  await click(/为什么还需要/);
  await click('重新打开');
  await expect(panel).toContainText('待弄懂 · 1');
  expect(actions).toEqual(['save','focus','quiz','answer','explain','teach_back','resolve','reopen']);
  expect(book.calls).toHaveLength(0);
});

test('确认学习记忆，重开后跨页联系旧作答，可关闭、回查和忘记', async ({ page }) => {
  const book = await installBook(page);
  const card = { id: 8, revision: 1, page: 1, rect: [.075,.16,.156,.19], selection: 'Page 1', question: '唤醒后就能运行吗？' };
  const actions = [], questions = [];
  await page.route('**/materials/4/study**', route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { cards: [card] } });
    const body = route.request().postDataJSON();
    actions.push(body.action);
    expect(body.revision).toBe(card.revision);
    if (body.action === 'remember') {
      card.memory = body.memory;
      card.review = { due: 0, streak: 0 };
    } else if (body.action === 'forget') {
      delete card.memory;
      delete card.review;
    }
    if (body.action !== 'focus') card.revision++;
    return route.fulfill({ json: card });
  });
  await page.route('**/pages/*/coach', route => {
    const body = route.request().postDataJSON();
    questions.push(body);
    return route.fulfill({ json: body.memory_id === undefined ? { answer: '普通讲解' } :
      { answer: '唤醒和调度是两步。', memory_ref: { card_id: 8, page: 1, revision: card.revision } } });
  });
  await book.open();
  const panel = page.locator('.study-cards');
  await panel.getByText(card.question).click();
  await panel.getByText('让伴学记住').click();
  await panel.getByLabel('要记住的知识点与困惑').fill('就绪队列与调度');
  await panel.getByText('确认记住并提醒复习').click();
  await expect(panel.getByText('待首次自测')).toBeVisible();
  await book.open();
  await panel.getByText(/学习记忆 · 1/).click();
  await panel.getByText('就绪队列与调度').click();
  await panel.getByText('修正记忆').click();
  await panel.getByLabel('要记住的知识点与困惑').fill('进程调度');
  await panel.getByText('保存修正').click();
  await expect(panel.getByText('进程调度', { exact: true })).toBeVisible();
  expect(questions).toHaveLength(0);
  const jump = page.getByLabel('跳到 PDF 页码');
  await jump.fill('2'); await jump.press('Enter');
  const coach = page.getByRole('button', { name: '伴学问答' });
  await coach.click();
  const picker = page.getByLabel('联系学习记忆');
  await expect(picker).toHaveValue('0');
  const input = page.getByLabel('向伴学提问');
  await input.fill('调度何时发生？'); await input.press('Enter');
  await page.getByText(/联系了 P1 的学习记忆/).click();
  await panel.getByText(/回到原文/).click();
  await expect(jump).toHaveValue('1');
  await coach.click();
  await picker.selectOption('off');
  await input.fill('不联系'); await input.press('Enter');
  await expect(page.getByText('普通讲解')).toBeVisible();
  expect(questions).toEqual([{ text: '调度何时发生？', memory_id: 0 }, { text: '不联系' }]);
  await page.getByRole('button', { name: '批注', exact: true }).click();
  page.once('dialog', dialog => dialog.accept());
  await panel.getByText('忘记这条').click();
  await expect(panel.getByText('让伴学记住')).toBeVisible();
  await coach.click();
  await expect(picker).toBeHidden();
  expect(actions).toEqual(['remember','remember','focus','forget']);
  expect(book.calls).toEqual([]);
});

test('点击已核对的出处跳转并临时高亮，不写成旁批或再次提问', async ({ page }) => {
  const book = await installBook(page);
  await book.open();
  await page.getByRole('button', { name: '伴学问答' }).click();
  const input = page.getByLabel('向伴学提问');
  await input.fill('先复习什么？');
  await input.press('Enter');
  await page.getByRole('button', { name: '回答详情' }).click();
  await page.getByRole('button', { name: /〔1〕P3/ }).click();
  await expect(page.getByLabel('跳到 PDF 页码')).toHaveValue('3');
  await expect(page.locator('.page[data-page-number="3"] .coach-source-focus')).toBeInViewport();
  await expect(page.locator('.ink-sheet')).toHaveCount(0);
  expect(book.calls).toHaveLength(1);
  expect(book.batches).toHaveLength(0);
});

test('本地目录按标题定位，重开回放出处，全书检索仅一次并展示真实步骤', async ({ page }) => {
  const book = await installBook(page);
  await page.route('**/materials/4/outline', route => route.fulfill({ json: { headings: [
    { page: 1, chapter: 1, top: .1, text: '第一章' }, { page: 2, chapter: 1, section: 2, top: .42, text: '1.2 进程' },
  ] } }));
  await page.route('**/materials/4/coach/history', route => route.fulfill({ json: { turns: [{
    question: '上次的问题', answer: '上次的讲解。〔1〕', sources: [{ index: 1, page: 3, quote: 'Page 3', rect: [.075,.16,.156,.19] }],
  }] } }));
  await book.open();
  await page.getByRole('button', { name: '目录', exact: true }).click();
  await page.getByRole('button', { name: /1.2 进程/ }).click();
  await expect(page.getByLabel('跳到 PDF 页码')).toHaveValue('2');
  await page.getByRole('button', { name: '伴学问答' }).click();
  await expect(page.locator('.coach-context')).toContainText('1.2 进程');
  await expect(page.getByRole('log')).toContainText('上次的讲解');
  await page.getByLabel('伴学工具').click();
  await page.getByRole('button', { name: '圈画重点', exact: true }).click();
  const input = page.getByLabel('向伴学提问');
  await expect(input).toHaveValue(/^\/旁批 圈画1.2 节/);
  await input.fill('顺便帮我');
  await page.getByLabel('伴学工具').click();
  await page.getByRole('button', { name: '圈画重点', exact: true }).click();
  await expect(input).toHaveValue(/^顺便帮我 圈画1.2 节/);
  await page.getByRole('button', { name: '回答详情' }).click();
  await page.getByRole('button', { name: /〔1〕P3/ }).click();
  await expect(page.getByLabel('跳到 PDF 页码')).toHaveValue('3');
  await page.getByLabel('伴学工具').click();
  const toggle = page.locator('.coach-book');
  await toggle.click();
  await expect(toggle).toBeHidden();
  await expect(page.locator('.coach-context')).toContainText('仅本次');
  expect(book.calls).toHaveLength(0);
  let request;
  await page.route('**/pages/*/coach', route => {
    request = route.request().postDataJSON();
    return route.fulfill({ contentType: 'application/x-ndjson', body: '{"step":"查阅章节索引"}\n{"reply":{"answer":"关键是状态转换。","steps":["查阅章节索引","全书检索 · P2 · 1 行"]}}\n' });
  }, { times: 1 });
  await input.fill('哪里讲过进程？');
  await input.press('Enter');
  await expect(page.getByRole('log')).toContainText('关键是状态转换');
  expect(request).toEqual({ text: '哪里讲过进程？', book: true });
  await expect(toggle).toHaveAttribute('aria-pressed','false');
  await page.getByRole('button', { name: '回答详情' }).click();
  await expect(page.getByText('全书检索 · P2 · 1 行')).toBeVisible();
});

test('旧回信默认只读讲解，展开回答详情可核对出处', async ({ page }) => {
  const book = await installBook(page);
  await page.route('**/materials/4/coach/history', route => route.fulfill({ json: { turns: [{
    message_id: 98, question: '请圈画并解析', answer: '本轮没有新增笔迹。讲解见原文〔1〕。',
    sources: [{ index: 1, page: 2, quote: 'Page 2', rect: [.075,.16,.156,.19] }],
  }] } }));
  await book.open();
  await page.getByRole('button', { name: '伴学问答' }).click();
  const log = page.getByRole('log');
  await expect(log.locator('.assistant-answer')).toHaveText('本轮没有新增笔迹。讲解见原文。');
  await expect(log.locator('input[type=checkbox]')).toHaveCount(0);
  await expect(log.getByText(/勾选原句|选原句圈画|圈画所选/)).toHaveCount(0);
  const quote = log.locator('.coach-ink-links button').filter({ hasText: 'Page 2' });
  await expect(quote).toBeHidden();
  await log.getByRole('button', { name: '回答详情' }).click();
  await quote.click();
  await expect(page.locator('.page[data-page-number="2"] .coach-source-focus')).toBeInViewport();
  await expect(page.locator('.ink-sheet')).toHaveCount(0);
  expect(book.calls).toHaveLength(0);
});

test('普通回复留在页边，划词追问能回到上层、主线和书上同一棵树', async ({ page }) => {
  const book = await installBook(page);
  const root = { message_id: 24, question: 'RAG 怎么找到有用的资料？', answer: '先把问题变成**向量**。〔1〕再找相近的段落。〔2〕',
    sources: [{ index: 1, page: 2, quote: 'Page 2', rect: [.075,.16,.156,.19] },
      { index: 2, page: 3, quote: 'Page 3', rect: [.075,.16,.156,.19] }], branches: [] };
  const pin = { message_id: 24, page: 2, rects: [root.sources[0].rect], selection: 'Page 2', title: root.question, count: 1 };
  const calls = [];
  let pinned = false;
  await page.route('**/materials/4/threads', route => route.fulfill({ json: { threads: pinned ? [pin] : [] } }));
  await page.route('**/materials/4/pins/24', route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { turns: [root] } });
    pinned = route.request().method() === 'PUT';
    return pinned ? route.fulfill({ json: { thread: pin } }) : route.fulfill({ status: 204 });
  });
  await page.route('**/materials/4/coach/history', route => route.fulfill({ json: { turns: [
    { message_id: 22, question: '上次的问题', answer: '之前的讲解' }, root,
  ] } }));
  await page.route('**/pages/*/coach', route => {
    const body = route.request().postDataJSON();
    calls.push(body);
    const answer = calls.length === 1 ? '用一组数字表示**语义**。' : '这是第二层的解释。';
    root.branches.push({ ...body.branch, question: body.text, answer });
    return route.fulfill({ json: { answer, branches: root.branches } });
  });
  await book.open();
  await page.getByRole('button', { name: '伴学问答' }).click();
  const input = page.getByLabel('向伴学提问');
  await expect(page.getByText('之前的讲解')).toBeHidden();
  const tools = page.getByLabel('伴学工具');
  await expect(page.getByText('本页导读')).toBeHidden();
  await tools.click();
  await tools.press('Escape');
  await expect(page.getByText('本页导读')).toBeHidden();
  await tools.click();
  await page.getByText('本页导读').click();
  await expect(input).toBeFocused();
  await expect(input).toHaveValue(/导读.*自测题/);
  await input.fill('主线草稿');
  await expect(page.locator('.coach-follow,.coach-citation')).toHaveCount(0);
  await expect(page.locator('.coach-current .assistant-answer')).toHaveText('先把问题变成向量。再找相近的段落。');
  const details = page.getByRole('button', { name: '回答详情' });
  await details.click();
  await page.getByRole('button', { name: /〔1〕P2/ }).click();
  await expect(page.locator('.page[data-page-number="2"] .coach-source-focus')).toBeInViewport();
  await page.getByRole('button', { name: /〔2〕P3/ }).click();
  await expect(page.locator('.page[data-page-number="3"] .coach-source-focus')).toBeInViewport();
  await details.click();
  await expect(page.locator('.coach-current .coach-ink-links')).toBeHidden();
  await page.getByRole('button', { name: '留在书上' }).click();
  await expect(page.locator('.thread-pin')).toBeInViewport();
  await expect(page.locator('.thread-line')).toHaveCount(1);
  const selectTerm = async term => {
    const word = page.locator('.assistant-answer strong').filter({ hasText: term });
    await word.evaluate(el => getSelection().selectAllChildren(el));
    await word.dispatchEvent('pointerup');
    await page.locator('.coach-term').click();
    await expect(input).toHaveValue(new RegExp(term));
  };
  await selectTerm('向量');
  expect(calls).toHaveLength(0);
  await input.press('Enter');
  await expect(page.locator('.assistant-answer')).toContainText('语义');
  await selectTerm('语义');
  await input.press('Enter');
  await expect(page.getByRole('log')).toContainText('第二层的解释');
  expect(calls.map(c => c.branch)).toEqual([{ message_id: 24, parent: 0, focus: '向量' }, { message_id: 24, parent: 1, focus: '语义' }]);
  await page.getByText('‹ 上一层').click();
  await expect(page.locator('.assistant-answer')).toContainText('语义');
  await page.getByText('回主线').click();
  await expect(input).toHaveValue('主线草稿');
  await page.getByText('追问树 · 2').click();
  await expect(page.locator('.coach-tree button')).toHaveCount(3);
  await book.open();
  await page.locator('.thread-pin').click();
  await page.getByText('追问树 · 2').click();
  await page.getByText('└ 语义').click();
  await expect(page.locator('.thread-sheet')).toContainText('第二层的解释');
  page.once('dialog', d => d.accept());
  await page.getByText('取下', { exact: true }).click();
  await expect(page.locator('.thread-pin')).toHaveCount(0);
  expect(calls).toHaveLength(2);
  expect(book.calls).toHaveLength(0);
});

test('伴学回放排版 Markdown 和公式，只有已核对的引用可点击', async ({ page }) => {
  const book = await installBook(page);
  const answer = [
    '这里是**前期信息收集**阶段。〔1〕', '### 两个条件', '- **就绪**：等待处理器', '- 阻塞：等待事件', '',
    '|状态|条件|', '|---|---|', '|就绪|等待调度|', '', '耗时 $n^2$，`x ** 2` 不加粗。',
    '```js', 'const s = "〔1〕";', '```', '[外链](https://invalid.example) ![插图](https://invalid.example/a.png)',
    '<img src="https://invalid.example/i.png">',
  ].join('\n');
  const unwanted = [];
  await page.route('https://invalid.example/**', route => { unwanted.push(route.request().url()); return route.abort(); });
  await page.route('**/materials/4/coach/history', route => route.fulfill({ json: { turns: [{
    question: '**我的问题**', answer, sources: [{ index: 1, page: 1, quote: 'Page 1', rect: [.075,.16,.156,.19] }],
  }] } }));
  await book.open();
  await page.getByRole('button', { name: '伴学问答' }).click();
  const body = page.locator('.assistant-answer');
  await expect(page.getByRole('log')).toContainText('**我的问题**');
  await expect(body.locator('strong')).toHaveText(['前期信息收集', '就绪']);
  await expect(body.locator('li')).toHaveCount(2);
  await expect(body.locator('table td').last()).toHaveText('等待调度');
  await expect(body.locator('.katex')).toHaveCount(1);
  await expect(body.locator('code').first()).toHaveText('x ** 2');
  await expect(body.locator('pre')).toContainText('〔1〕');
  await expect(body.locator('a,img,script,iframe')).toHaveCount(0);
  await expect(body.locator('button')).toHaveCount(0);
  await expect(body.locator('p').first()).not.toContainText('〔1〕');
  await page.getByRole('button', { name: '回答详情' }).click();
  await page.getByRole('button', { name: /〔1〕P1/ }).click();
  await expect(page.locator('.coach-source-focus')).toBeInViewport();
  expect(unwanted).toEqual([]);
  expect(book.calls).toEqual([]);
});

test('窄屏页边便签可滚动长回答，不弹侧栏，缩放后仍可收起', async ({ page }) => {
  const book = await installBook(page);
  await page.setViewportSize({ width: 410, height: 780 });
  const note = { id: 2, page: 1, title: '怎么理解？', count: 1, selection: 'Page 1', rects: [[.075,.16,.156,.19]] };
  await page.route('**/materials/4/threads', route => route.fulfill({ json: { threads: [note] } }));
  await page.route('**/materials/4/threads/2', route => route.fulfill({ json: { turns: [{ question: note.title, answer: '**解释**：先看这两个条件。\n\n'.repeat(25) }] } }));
  await book.open();
  const pin = page.locator('.thread-pin');
  await pin.click();
  const sheet = page.locator('.thread-sheet');
  await expect(sheet).toBeInViewport({ ratio: .99 });
  await expect(page.locator('.reader-sidebar')).toBeHidden();
  await expect(sheet.locator('.assistant-answer strong')).toHaveCount(25);
  await expect(sheet.getByRole('textbox')).toBeInViewport();
  expect(await sheet.getByRole('log').evaluate(el => el.scrollHeight > el.clientHeight)).toBe(true);
  await page.getByRole('button', { name: '放大', exact: true }).click();
  await expect(sheet).toBeInViewport({ ratio: .99 });
  await sheet.getByRole('button', { name: '收起便签' }).click();
  await expect(sheet).toHaveCount(0);
  await expect(page.locator('.reader-sidebar')).toBeHidden();
  expect(book.calls).toEqual([]);
});

test('含糊的落笔请求先核对候选原句，确认只提交一次凭据', async ({ page }) => {
  const book = await installBook(page);
  await book.open();
  await page.getByRole('button', { name: '伴学问答' }).click();
  const input = page.getByLabel('向伴学提问');
  await input.fill('把这个留在页边');
  await input.press('Enter');
  await page.getByRole('button', { name: /〔1〕P2.*圈注.*手写旁批/ }).click();
  const candidate = page.locator('.page[data-page-number="2"] .ink-candidate path');
  await expect(candidate).toBeInViewport();
  const color = await candidate.getAttribute('stroke');
  await expect(page.locator('.ink-sheet')).toHaveCount(0);
  expect(book.batches).toHaveLength(0);
  await page.getByRole('button', { name: '确认写入旁批' }).click();
  await expect(page.locator('.page[data-page-number="2"] .ink-sheet path').first()).toHaveAttribute('stroke', color);
  await expect(candidate).toHaveCount(0);
  expect(book.calls.at(-1)).toEqual({ path: '/api/subjects/os/materials/4/pages/1/coach', body: { confirm: 'one-time' } });
  await expect(page.getByRole('button', { name: '确认写入旁批' })).toHaveCount(0);
});

test('问选段不自动发送，问答和圈画保持同一选段范围', async ({ page }) => {
  const book = await installBook(page);
  await book.open();
  await selectFirstLine(page, '问选段');
  const input = page.getByLabel('向伴学提问');
  await expect(input).toBeFocused();
  await expect(page.locator('.coach-scope')).toContainText('Page 1');
  expect(book.calls).toHaveLength(0);
  for (const text of ['这一页讲了什么？', '圈出这一段的重点']) {
    await input.fill(text);
    await input.press('Enter');
    await expect(input).toHaveValue('');
    expect(book.calls.at(-1)).toEqual({ path: '/api/subjects/os/materials/4/pages/1/coach', body: { text, selection: 'Page 1' } });
  }
  await expect(page.locator('.coach-scope')).toBeHidden();
  await expect(page.locator('.ink-sheet')).toHaveCount(1);
});

test('选段回信留在原页，缩放、重开后展开完整问答并独立追问', async ({ page }) => {
  const book = await installBook(page);
  const turns = [], submitted = [];
  const thread = { id: 9, page: 1, title: '这个条件为什么必要？', selection: 'Page 1', rects: [[.075,.16,.156,.19]] };
  await page.route('**/materials/4/threads*', route => {
    if (route.request().url().endsWith('/threads')) return route.fulfill({ json: { threads: turns.length ? [thread] : [] } });
    return route.fallback();
  });
  await page.route('**/materials/4/threads/9', route => {
    if (route.request().method() === 'DELETE') { turns.length = 0; return route.fulfill({ status: 204 }); }
    return route.fulfill({ json: { turns } });
  });
  await page.route('**/materials/4/pages/1/coach', route => {
    const body = route.request().postDataJSON();
    submitted.push(body);
    const turn = { question: body.text, answer: `第 ${turns.length + 1} 次解释〔1〕`,
      sources: [{ index: 1, page: 1, quote: thread.selection, rect: thread.rects[0] }] };
    thread.count = turns.push(turn);
    return route.fulfill({ json: { ...turn, thread } });
  });
  await book.open();
  await page.getByRole('button', { name: '伴学问答' }).click();
  const input = page.getByLabel('向伴学提问');
  await input.fill('整本书的草稿');
  await selectFirstLine(page, '问选段');
  await expect(input).toHaveValue('');
  const pin = page.getByRole('button', { name: /展开问答便签/ });
  await expect(pin).toHaveCount(0);
  await input.fill(thread.title);
  await input.press('Enter');
  await expect(pin).toBeVisible();
  await page.getByRole('button', { name: '收起便签' }).click();
  await page.getByRole('button', { name: '伴学问答' }).click();
  await expect(input).toHaveValue('整本书的草稿');
  await expect(page.getByRole('log')).not.toContainText(thread.title);
  await page.getByRole('button', { name: '放大', exact: true }).click();
  const scrollTop = await page.locator('.pdf-scroll').evaluate(el => el.scrollTop);
  await pin.click();
  const sheet = page.locator('.pdf-stage .thread-sheet');
  await expect(sheet).toBeVisible();
  await expect(page.locator('.reader-sidebar .coach-reply')).toHaveCount(0);
  await expect(sheet.getByRole('log')).toContainText('第 1 次解释');
  expect(await page.locator('.pdf-scroll').evaluate(el => el.scrollTop)).toBe(scrollTop);
  await expect(sheet).toBeInViewport({ ratio: .99 });
  await page.keyboard.press('Escape');
  await expect(sheet).toHaveCount(0);
  await expect(pin).toBeVisible();
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.evaluate(() => {
    const animate = Element.prototype.animate;
    Element.prototype.animate = function (frames, timing) {
      if (this.classList.contains('thread-sheet')) window.unfoldDuration = timing.duration;
      return animate.call(this, frames, timing);
    };
  });
  await pin.click();
  await expect(sheet).toBeVisible();
  expect(await page.evaluate(() => window.unfoldDuration)).toBe(340);
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await input.fill('再举一个例子');
  await input.press('Enter');
  await expect(page.getByRole('log')).toContainText('第 2 次解释');
  await book.open();
  await page.locator('.thread-list button').click();
  await expect(page.locator('.reader-sidebar .coach-reply article')).toHaveCount(4);
  await page.getByRole('button', { name: '回答详情' }).first().click();
  await page.getByRole('button', { name: /〔1〕P1/ }).click();
  await expect(page.locator('.coach-source-focus')).toBeInViewport();
  page.once('dialog', dialog => dialog.accept());
  await page.getByRole('button', { name: '删除对话便签' }).click();
  await expect(pin).toHaveCount(0);
  await expect(page.locator('.thread-line')).toHaveCount(0);
  expect(submitted).toEqual([{ text: thread.title, selection: 'Page 1' }, { text: '再举一个例子', selection: 'Page 1', thread_id: 9 }]);
  expect(book.calls).toEqual([]);
});

test('选段不随翻页改批其他页，取消选段后才能改批整页', async ({ page }) => {
  const book = await installBook(page);
  await book.open();
  await selectFirstLine(page);
  await page.getByRole('button', { name: '下一页', exact: true }).click();
  await page.getByRole('button', { name: '回到第 1 页' }).click();
  await expect(page.getByLabel('跳到 PDF 页码')).toHaveValue('1');
  await expect(page.locator('.ink-status')).toContainText('核对后再提交');
  await page.getByRole('button', { name: '取消选段，改批本页' }).click();
  await expect(page.locator('.ink-scope')).toBeHidden();
  expect(await page.evaluate(() => CSS.highlights.has('desk-ink-scope'))).toBe(false);
  await page.getByRole('button', { name: '批注本页' }).click();
  await expect(page.locator('.ink-status')).toContainText('已保存');
  expect(book.calls).toEqual([{ path: '/api/subjects/os/materials/4/pages/1/ink', body: { instruction: '标出重点，写一句旁批' } }]);
});

test('选段和指令分开发送，试笔不保存，正式旁批可隐藏、重开和逐组撤销', async ({ page }) => {
  const book = await installBook(page);
  await book.open();
  await selectFirstLine(page);
  const input = page.getByLabel('旁批指令');
  await expect(input).toHaveValue('标出重点，写一句旁批');
  await expect(page.getByRole('button', { name: '批注选段' })).toBeVisible();
  expect(book.calls).toHaveLength(0);
  await page.getByRole('button', { name: '本地试笔' }).click();
  await expect(page.locator('.ink-note')).toHaveText('手写旁批');
  expect(book.batches).toHaveLength(0);
  await input.fill('圈出定义');
  await input.press('Enter');
  await expect(page.locator('.ink-status')).toContainText('已保存');
  await page.getByRole('button', { name: '隐藏旁批笔迹' }).click();
  await expect(page.locator('.ink-sheet')).toHaveCount(0);
  await page.getByRole('button', { name: '显示旁批笔迹' }).click();
  await page.getByRole('button', { name: '伴学问答' }).click();
  const coach = page.getByLabel('向伴学提问');
  await coach.fill('/旁批 标注重点');
  await coach.press('Enter');
  await expect(page.locator('.ink-note')).toHaveCount(2);
  await book.open();
  await expect(page.locator('.ink-note')).toHaveCount(2);
  await page.getByRole('button', { name: 'AI 旁批' }).click();
  await page.getByRole('button', { name: '撤销本页上一组' }).click();
  await expect(page.locator('.ink-note')).toHaveCount(1);
  expect(book.batches.map(b => b.id)).toEqual([1]);
  const base = '/api/subjects/os/materials/4/pages/1';
  expect(book.calls).toEqual([
    { path: `${base}/ink`, body: { preview: true, selection: 'Page 1' } },
    { path: `${base}/ink`, body: { instruction: '圈出定义', selection: 'Page 1' } },
    { path: `${base}/coach`, body: { text: '/旁批 标注重点' } },
  ]);
});

test('PDF 聊天直接圈画跨章原文，跳转后提问使用新页码，不发给收藏夹问答', async ({ page }) => {
  const book = await installBook(page);
  await book.open();
  await page.getByRole('button', { name: '伴学问答' }).click();
  const input = page.getByLabel('向伴学提问');
  const number = page.getByLabel('跳到 PDF 页码');
  const text = '圈画一下你感觉的重点 前五章里的章节';
  await input.fill(text);
  expect(book.calls).toHaveLength(0);
  await input.press('Enter');
  await expect(page.getByRole('log')).toContainText('已圈画 2 处');
  await expect(number).toHaveValue('2');
  await expect(page.locator('.page[data-page-number="2"] .ink-sheet')).toBeInViewport();
  await page.getByRole('button', { name: '回答详情' }).click();
  await page.getByRole('button', { name: /第2章 · P3/ }).click();
  await expect(number).toHaveValue('3');
  await expect(page.locator('.page[data-page-number="3"] .ink-sheet')).toBeInViewport();
  await input.fill('这一页讲了什么？');
  await input.press('Enter');
  await expect(page.getByRole('log')).toContainText('读到第 3 页');
  expect(book.calls).toEqual([
    { path: '/api/subjects/os/materials/4/pages/1/coach', body: { text } },
    { path: '/api/subjects/os/materials/4/pages/3/coach', body: { text: '这一页讲了什么？' } },
  ]);
  await page.getByRole('button', { name: 'AI 旁批' }).click();
  await expect(page.locator('.ink-list [data-page]')).toHaveCount(2);
});

test('拆解选段：标题和要点对照原文，缩放、双页、重开和撤销不重新生成', async ({ page }) => {
  const book = await installBook(page);
  await book.open();
  await selectFirstLine(page, '拆要点');
  expect(book.calls).toHaveLength(0);
  await page.getByRole('button', { name: '拆解选段' }).click();
  const rail = page.locator('.point-rail');
  await expect(rail.locator('strong')).toHaveText('循环求和');
  await expect(rail.locator('button')).toHaveText(['看初值', '检查循环条件']);
  await expect(page.locator('.ink-sheet')).toHaveCount(0);
  await rail.locator('button').last().hover();
  await expect(page.locator('.point-excerpt i')).toHaveCount(2);
  await expect(page.locator('.point-excerpt div')).toHaveText('这里是第 2 条讲解');
  await page.mouse.move(10, 10);
  await expect(page.locator('.point-excerpt')).toHaveCount(0);
  await page.getByRole('button', { name: '放大', exact: true }).click();
  await expect.poll(() => rail.evaluate(el => el.getBoundingClientRect().right - el.parentNode.querySelector('.canvasWrapper').getBoundingClientRect().left)).toBeCloseTo(0, 0);
  await page.getByRole('button', { name: '双页', exact: true }).click();
  await expect(page.locator('.points-below .point-rail')).toBeVisible();
  await page.getByRole('button', { name: '隐藏段落要点' }).click();
  await expect(rail).toHaveCount(0);
  await book.open();
  await expect(rail).toBeVisible();
  await page.getByRole('button', { name: '段落拆解' }).click();
  await page.locator('.ink-list button').first().click();
  await expect(page.locator('.point-excerpt div')).toHaveText('这里是第 1 条讲解');
  await page.getByRole('button', { name: '撤销本页上一组' }).click();
  await expect(rail).toHaveCount(0);
  expect(book.calls).toEqual([{ path: '/api/subjects/os/materials/4/pages/1/ink', body: { breakdown: true, selection: 'Page 1' } }]);
});

test('整页拆解后可回看上一版，撤销拆解不删原有圈画', async ({ page }) => {
  const book = await installBook(page);
  const rect = [.075,.16,.156,.19];
  book.batches.push({ id: 1, page: 1, marks: [{ kind: 'circle', color: 'red', note: '旧旁批', quote: 'Page', rect }] },
    { id: 2, page: 1, marks: [{ kind: 'point', topic: '先前的主题', note: '旧要点', detail: '旧讲解', rect, rects: [rect] }] });
  await book.open();
  await page.getByRole('button', { name: '段落拆解' }).click();
  const rail = page.locator('.point-rail');
  await expect(rail.locator('strong')).toHaveText('先前的主题');
  await page.getByRole('button', { name: '拆解本页' }).click();
  await expect(rail.locator('strong')).toHaveText('循环求和');
  await rail.locator('strong').hover();
  await expect(page.locator('.point-excerpt i')).toHaveCount(4);
  await expect(page.locator('.point-excerpt div')).toHaveCount(0);
  await page.locator('.ink-list button').filter({ hasText: '旧要点' }).click();
  await expect(rail.locator('strong')).toHaveText('先前的主题');
  await expect(page.locator('.point-excerpt div')).toHaveText('旧讲解');
  await page.getByRole('button', { name: '撤销本页上一组' }).click();
  await expect(page.locator('.ink-list button')).toHaveCount(1);
  await page.getByRole('button', { name: 'AI 旁批' }).click();
  await expect(page.locator('.ink-note')).toHaveText('旧旁批');
  await expect(rail).toHaveCount(0);
  expect(book.batches.map(b => b.id)).toEqual([1, 2]);
  expect(book.calls).toEqual([{ path: '/api/subjects/os/materials/4/pages/1/ink', body: { breakdown: true } }]);
});

test('相邻旁批合并展示，悬停高亮原文，折叠与隐藏不丢笔迹', async ({ page }) => {
  const book = await installBook(page);
  const notes = ['栈的核心：先入后出', '先拿最上面的盘子', 'push 和 pop 在同一端'];
  book.batches.push({ id: 1, page: 1, marks: notes.map((note, i) => ({
    kind: 'wave', color: 'blue', quote: 'Page', note, rect: [.075,.16+i*.01,.156,.19+i*.01], line_end: .2,
  })) });
  await book.open();
  const labels = page.locator('.ink-margin .ink-note');
  const toggle = page.locator('.ink-margin summary');
  await expect(toggle).toHaveText('3 条旁批');
  await expect(labels).toHaveText(notes);
  const boxes = await labels.evaluateAll(nodes => nodes.map(el => el.getBoundingClientRect().toJSON()));
  for (let i = 1; i < boxes.length; i++) expect(boxes[i].top).toBeGreaterThanOrEqual(boxes[i-1].bottom);
  await labels.nth(1).hover();
  await expect(page.locator('.ink-target').nth(1)).toHaveClass(/active/);
  await labels.last().click();
  await page.mouse.move(10, 10);
  await expect(page.locator('.ink-target.active')).toHaveCount(1);
  await expect(page.locator('.ink-target').last()).toHaveClass(/active/);
  await toggle.click();
  await expect(labels.first()).toBeHidden();
  await expect(page.locator('.ink-sheet path')).toHaveCount(3);
  await page.getByRole('button', { name: '隐藏旁批笔迹' }).click();
  await expect(labels).toHaveCount(0);
  await page.getByRole('button', { name: '显示旁批笔迹' }).click();
  await expect(toggle).toBeVisible();
  await expect(labels.first()).toBeHidden();
  await toggle.click();
  await expect(labels.first()).toBeVisible();
  await expect(labels).toHaveText(notes);
  expect(book.calls).toEqual([]);
});

test('双页可指定右页旁批，缩放后仍对准同一行，换页撤销不串页', async ({ page }) => {
  const book = await installBook(page);
  await book.open();
  const panel = page.locator('#pdf-ink-panel');
  const right = page.locator('.page[data-page-number="2"]');
  const input = panel.getByLabel('旁批指令');
  await page.getByRole('button', { name: 'AI 旁批' }).click();
  await input.fill('圈出标题');
  await input.press('Enter');
  await expect(panel.locator('.ink-status')).toContainText('第 1 页已保存');
  await page.getByRole('button', { name: '双页', exact: true }).click();
  await right.locator('.textLayer').click();
  await expect(panel.locator('.ink-page')).toHaveText('2');
  await input.fill('圈出第二页标题');
  await input.press('Enter');
  await expect(right.locator('.ink-strip')).toHaveText('手写旁批');
  await page.getByRole('button', { name: '放大', exact: true }).click();
  await expect.poll(() => right.evaluate(el => {
    const path = el.querySelector('.ink-sheet path')?.getBoundingClientRect();
    return path && (path.top + path.height / 2 - el.getBoundingClientRect().top) / el.clientHeight;
  })).toBeCloseTo(.175, 2);
  await page.getByRole('button', { name: '下一个 PDF 双页' }).click();
  await expect(panel.locator('.ink-page')).toHaveText('3');
  await expect(panel.locator('.ink-undo')).toBeDisabled();
  await panel.getByRole('button', { name: /第 2 页/ }).click();
  await panel.locator('.ink-undo').click();
  await expect(right.locator('.ink-sheet')).toHaveCount(0);
  expect(book.batches.map(b => b.page)).toEqual([1]);
  expect(book.calls.map(c => c.path)).toEqual([1, 2].map(n => `/api/subjects/os/materials/4/pages/${n}/ink`));
  await expect.poll(() => book.position().locator).toBe(2);
  await page.keyboard.press('Escape');
  await expect(page.locator('#binder-view')).toBeHidden();
});

test('编号收藏夹内导入预选本夹，保存后更新目录且不串夹', async ({ page }) => {
  const materials = [];
  await page.route('**/api/subjects/*/materials', route => {
    const request = route.request();
    const target = request.url().endsWith('/network/materials');
    if (request.method() === 'GET') return route.fulfill({ json: { materials: target ? materials : [] } });
    expect(target).toBe(true);
    const material = { id: 27, filename: 'lecture.pdf', subject_id: 'network', created_at: 'test' };
    materials.push(material);
    return route.fulfill({ status: 201, json: { ...material, parse_status: 'ready' } });
  });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/');
  await expect(page.locator('#shelf-books button')).toHaveCount(10);
  for (let i = 0; i < 10; i++) {
    await expect(page.locator('#shelf-books button').nth(i)).toHaveAccessibleName(`收藏夹 ${String(i + 1).padStart(2, '0')}`);
  }
  await page.getByRole('button', { name: '收藏夹 06' }).click();
  await page.locator('.binder-empty button').click();
  await expect(page.getByLabel('收藏夹编号')).toHaveValue('network');
  await page.getByLabel('教材 PDF').setInputFiles({ name: 'lecture.pdf', mimeType: 'application/pdf', buffer: samplePDF() });
  await page.getByRole('button', { name: '上传 PDF' }).click();
  await expect(page.locator('.material-status')).toContainText('收藏夹 06');
  await page.getByRole('button', { name: '关闭导入' }).click();
  await expect(page.locator('.binder-index')).toContainText('lecture.pdf');
  await page.getByRole('button', { name: '放回书架' }).click();
  await page.getByRole('button', { name: '收藏夹 07' }).click();
  await expect(page.locator('.binder-total')).toHaveText('0 份 PDF');
  await expect(page.locator('.binder-index button')).toHaveCount(0);
});

test('双页按颜色筛选已有问答便签，不再加载或创建手动贴纸', async ({ page }) => {
  const base = '/api/subjects/os/materials';
  const requested = [];
  await page.route('**/api/**', route => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    requested.push(`${req.method()} ${path}`);
    if (path === base) return route.fulfill({ json: { materials: [
      { id: 18, subject_id: 'os', filename: '新教材.pdf', created_at: 'newer' },
      { id: 17, subject_id: 'os', filename: '原理课讲义.pdf', created_at: 'test' },
    ] } });
    if (path === `${base}/17/file`) return route.fulfill({ contentType: 'application/pdf', body: samplePDF() });
    if (path === `${base}/17/threads`) return route.fulfill({ json: { threads: [1,2].map(id => ({
      id, page: id, selection: `Page ${id}`, rects: [[.075,.16,.156,.19]], count: 1, title: `问题 ${id}`,
    })) } });
    if (path === `${base}/17/threads/2`) return route.fulfill({ json: { turns: [{ question: '问题 2', answer: '来自右页的回答' }] } });
    return route.fulfill({ status: 204 });
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/');
  const folder = page.getByRole('button', { name: '收藏夹 05' });
  await folder.click();
  await expect(page.locator('.binder-total')).toHaveText('2 份 PDF');
  await page.locator('.binder-index').getByText('原理课讲义.pdf').click();
  await expect(page.locator('#binder-view')).toHaveAccessibleName('原理课讲义.pdf');
  const canvas = n => page.locator(`.pdfViewer .page[data-page-number="${n}"] canvas`).first();
  await expect(canvas(1)).toHaveAttribute('aria-label', 'PDF 第 1 页');
  const single = await canvas(1).boundingBox();
  expect(single.width).toBeGreaterThan(900);
  await page.getByRole('button', { name: '双页', exact: true }).click();
  await expect(canvas(2)).toHaveAttribute('aria-label', 'PDF 第 2 页');
  await expect.poll(async () => (await canvas(1).boundingBox())?.width).toBeLessThan(single.width / 2);
  await expect(page.getByRole('textbox', { name: '本章手记' })).toBeHidden();
  const sidebar = page.getByRole('complementary', { name: '阅读侧栏' });
  await expect(sidebar.locator('.sticky-pads button')).toHaveCount(6);
  await expect(sidebar.locator('.sticky-cover,.sticky-leaf,.pdf-note-editor')).toHaveCount(0);
  const filter = sidebar.getByRole('button', { name: '筛选粉色问答便签' });
  await filter.click();
  await expect(sidebar.locator('.thread-list button')).toHaveCount(1);
  await expect(sidebar.locator('.thread-list button')).toContainText('问题 2');
  await filter.click();
  await expect(sidebar.locator('.thread-list button')).toHaveCount(2);
  await expect(page.locator('.pdf-targets')).toHaveCount(0);
  await page.getByRole('button', { name: '下一个 PDF 双页' }).click();
  await expect(canvas(3)).toBeInViewport();
  await sidebar.getByRole('button', { name: /问题 2/ }).click();
  await expect(canvas(2)).toBeInViewport();
  await expect(sidebar.getByRole('log')).toContainText('来自右页的回答');
  await page.keyboard.press('Escape');
  await expect(page.locator('#binder-view')).toBeHidden();
  await page.reload();
  await folder.click();
  await page.getByRole('button', { name: '下一张' }).click();
  await expect(page.locator('.binder-controls output')).toHaveText('02 / 2');
  await page.getByRole('button', { name: '打开 原理课讲义.pdf' }).click();
  await expect(sidebar.locator('.thread-list button')).toHaveCount(2);
  expect(requested.filter(path => /latest|\/18\/|\/chapters\/|\/pages\/|\/turn$|^POST /.test(path))).toEqual([]);
  await page.keyboard.press('Escape');
  await expect(page.locator('#binder-view')).toBeHidden();
});

test('拖动问答到另一页，取消不落笔，缩放重开后仍可回到原出处', async ({ page }) => {
  const book = await installBook(page);
  const source = { index: 1, page: 2, quote: 'Page 2', rect: [.075,.16,.156,.19] };
  const root = { message_id: 13, question: '什么是就绪态？', answer: '进程正在等 CPU。〔1〕', sources: [source] };
  const writes = [];
  let pin;
  await page.route('**/materials/4/coach/history', route => route.fulfill({ json: { turns: [root] } }));
  await page.route('**/materials/4/threads', route => route.fulfill({ json: { threads: pin ? [pin] : [] } }));
  await page.route('**/materials/4/pins/13', route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { turns: [root] } });
    const placement = route.request().postDataJSON();
    writes.push(placement);
    pin = { message_id: 13, page: 2, rects: [source.rect], selection: source.quote, title: root.question, count: 1, placement };
    return route.fulfill({ json: { thread: pin } });
  });
  await book.open();
  await page.getByRole('button', { name: '伴学问答' }).click();
  const grip = page.locator('.pin-grip');
  const paper = page.locator('.page[data-page-number="1"] .canvasWrapper');
  const note = page.locator('.page[data-page-number="1"] .thread-pin');
  const drag = async (handle, x) => {
    await handle.hover();
    const box = await paper.boundingBox();
    await page.mouse.down();
    await page.mouse.move(box.x + box.width * x, box.y + box.height * .23, { steps: 8 });
    await expect(page.locator('.pin-flight.can-place')).toContainText(root.question);
  };
  await drag(grip, .55);
  await page.keyboard.press('Escape');
  await page.mouse.up();
  await expect(page.locator('.pin-flight')).toHaveCount(0);
  await drag(grip, .55);
  await page.mouse.move(2, 2);
  await page.mouse.up();
  expect(writes).toEqual([]);
  await drag(grip, .55);
  await page.mouse.up();
  await expect(note).toBeInViewport();
  await expect(page.locator('[data-pin]')).toHaveText('已留在 P1');
  await drag(page.locator('[data-pin]'), .72);
  await page.mouse.up();
  await expect.poll(() => writes.length).toBe(2);
  expect(writes[1].page).toBe(1);
  expect(writes[1].x).toBeCloseTo(.72, 2);
  expect(writes[1].y).toBeCloseTo(.23, 2);
  await book.open();
  await page.getByRole('button', { name: '放大', exact: true }).click();
  await expect(note).toBeInViewport();
  await expect(page.locator('.thread-line')).toHaveCount(0);
  await expect.poll(async () => {
    const box = await paper.boundingBox(), tab = await note.boundingBox();
    return (tab.x + tab.width/2 - box.x) / box.width;
  }).toBeCloseTo(.72, 2);
  await note.click();
  await expect(page.locator('.thread-sheet')).toContainText('进程正在等 CPU');
  await page.getByRole('button', { name: '回原文' }).click();
  await expect(page.locator('.page[data-page-number="2"] .coach-source-focus')).toBeInViewport();
  expect(book.calls).toEqual([]);
});

test('原文与两种便签拖入草稿，跨页组合、退回重试，回答能再贴到书上', async ({ page }) => {
  const book = await installBook(page);
  const rect = [.075,.16,.156,.19];
  const pin = { message_id: 23, title: '上次怎么理解？', page: 1, selection: 'Page 1', rects: [rect] };
  const thread = { id: 6, title: '举个例子', page: 1, count: 2, selection: 'Page 1', rects: [rect] };
  const calls = [];
  await page.route('**/materials/4/threads', route => route.fulfill({ json: { threads: [thread, pin] } }));
  await page.route('**/pages/*/coach', route => {
    calls.push(route.request().postDataJSON());
    if (calls.length === 1) return route.fulfill({ status: 422, json: { error: '请核对选段' } });
    return route.fulfill({ json: { message_id: 26, answer: '对照来看。〔1〕', sources: [{ index: 1, page: 1, quote: 'Page 1', rect }] } });
  });
  await page.route('**/materials/4/pins/26', route => route.fulfill({ json: { thread: { ...pin, message_id: 26, placement: route.request().postDataJSON() } } }));
  await book.open();
  const input = page.getByLabel('向伴学提问');
  const rows = page.locator('.coach-attachments > div');
  const select = async n => {
    const line = page.locator(`.page[data-page-number="${n}"] .textLayer span`).filter({ hasText: 'Page ' + n }).first();
    await expect(line).toBeInViewport();
    const box = await line.boundingBox();
    await page.mouse.move(box.x + 1, box.y + box.height/2);
    await page.mouse.down();
    await page.mouse.move(box.x + box.width - 1, box.y + box.height/2, { steps: 5 });
    await page.mouse.up();
    await expect(page.locator('.quote-attach')).toBeVisible();
    return line;
  };
  const drag = async (handle, cancel = false) => {
    const box = await handle.boundingBox();
    const side = await page.locator('.reader-sidebar').boundingBox();
    await page.mouse.move(box.x + box.width/2, box.y + box.height/2);
    await page.mouse.down();
    await page.mouse.move(side.x + side.width/2, side.y + side.height*.8, { steps: 7 });
    await expect(page.locator('.quote-drop.over')).toBeVisible();
    if (cancel) await page.keyboard.press('Escape');
    await page.mouse.up();
    await expect(page.locator('.quote-drop')).toHaveCount(0);
  };
  await drag(await select(1));
  await expect(rows).toHaveCount(1);
  await input.fill('一起解释');
  await drag(page.locator('[data-thread="m23"]'), true);
  await expect(rows).toHaveCount(1);
  await expect(page.locator('.thread-sheet')).toHaveCount(0);
  await drag(page.locator('[data-thread="m23"]'));
  await drag(page.locator('[data-thread="6"]'));
  await expect(rows).toHaveCount(3);
  await drag(page.locator('[data-thread="6"]'));
  await expect(page.locator('.coach-status')).toContainText('已经');
  await rows.first().getByRole('button', { name: /移除引用/ }).click();
  await expect(rows).toHaveCount(2);
  await select(1);
  await page.locator('.quote-attach').click();
  const jump = page.getByLabel('跳到 PDF 页码');
  await jump.fill('2');
  await jump.press('Enter');
  await select(2);
  await drag(page.locator('.quote-attach'));
  await expect(rows).toHaveCount(4);
  await expect(input).toHaveValue('一起解释');
  expect(calls).toEqual([]);
  await input.press('Enter');
  await expect(page.locator('.coach-status')).toContainText('请核对选段');
  await expect(rows).toHaveCount(4);
  await expect(input).toHaveValue('一起解释');
  await input.press('Enter');
  await expect(rows).toHaveCount(0);
  const body = { text: '一起解释', attachments: [
    { message_id: 23 }, { thread_id: 6 }, { page: 1, selection: 'Page 1' }, { page: 2, selection: 'Page 2' },
  ] };
  expect(calls).toEqual([body, body]);
  const sheet = await page.locator('.page[data-page-number="2"] .canvasWrapper').boundingBox();
  await page.locator('.pin-grip').hover();
  await page.mouse.down();
  await page.mouse.move(sheet.x + 200, sheet.y + 130, { steps: 7 });
  await page.mouse.up();
  await expect(page.locator('.page[data-page-number="2"] [data-thread="m26"]')).toBeVisible();
});

test('教材手写按页保存，缩放、撤销、重做与重开后仍对准原页，不改 AI 旁批', async ({ page }) => {
  const book = await installBook(page);
  book.batches.push({ id: 10, page: 1, marks: [
    { quote: 'Page', kind: 'circle', color: 'red', rect: [.075,.16,.156,.19], line_end: .2 },
  ] });
  await book.open();
  const button = name => page.getByRole('button', { name, exact: true });
  const layer = n => page.locator(`.page[data-page-number="${n}"] .writing-layer`);
  const strokes = n => layer(n).locator('path');
  const stroke = async (n, y) => {
    await expect(layer(n)).toBeVisible();
    const box = await layer(n).boundingBox();
    await page.mouse.move(box.x + box.width * .08, box.y + box.height * y);
    await page.mouse.down();
    await page.mouse.move(box.x + box.width * .24, box.y + box.height * y, { steps: 6 });
    await page.mouse.up();
  };
  await button('手写').click();
  await stroke(1, .175);
  await expect(strokes(1)).toHaveCount(1);
  const path = await strokes(1).getAttribute('d');
  await button('朱红').click();
  await button('粗笔').click();
  await stroke(1, .25);
  await expect(strokes(1).last()).toHaveAttribute('stroke', '#c54035');
  await expect(strokes(1).last()).toHaveAttribute('stroke-width', '4.5');
  await button('橡皮擦').click();
  await stroke(1, .175);
  await expect(strokes(1)).toHaveCount(1);
  await expect(page.locator('.ink-sheet path').first()).toBeVisible();
  await page.keyboard.press('Control+z');
  await expect(strokes(1)).toHaveCount(2);
  await button('重做手写').click();
  await expect(strokes(1)).toHaveCount(1);
  await button('撤销手写').click();
  await page.keyboard.press('Escape');
  await expect(button('手写')).toBeVisible();
  await expect(layer(1)).toHaveCSS('pointer-events', 'none');
  await button('双页').click();
  await button('手写').click();
  await stroke(2, .19);
  await expect(strokes(2)).toHaveCount(1);
  await expect(strokes(1)).toHaveCount(2);
  await button('放大').click();
  await expect.poll(() => layer(2).evaluate(el => {
    const box = el.querySelector('path').getBoundingClientRect();
    return (box.top - el.getBoundingClientRect().top) / el.clientHeight;
  })).toBeCloseTo(.19, 2);
  await book.open();
  await button('双页').click();
  await expect(strokes(1)).toHaveCount(2);
  await expect(strokes(1).first()).toHaveAttribute('d', path);
  await expect(strokes(2)).toHaveCount(1);
  await expect(button('手写')).toHaveAttribute('aria-pressed', 'false');
  expect(book.calls).toEqual([]);
});

test('窄屏可以从侧栏切入手写，触笔落点后立刻重开也能恢复', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 790 });
  const book = await installBook(page);
  await book.open();
  await page.locator('.leaf-notes').click();
  await page.locator('.pen-toggle').click();
  await expect(page.locator('.reader-sidebar')).toBeHidden();
  await expect(page.locator('.pen-redo')).toBeInViewport();
  const layer = page.locator('.writing-layer').first();
  const { x, y } = await layer.boundingBox();
  const cdp = await page.context().newCDPSession(page);
  const pen = type => cdp.send('Input.dispatchMouseEvent', {
    type, pointerType: 'pen', x: x + 40, y: y + 40, button: 'left', clickCount: 1,
  });
  await pen('mousePressed');
  await pen('mouseReleased');
  await expect(layer.locator('path')).toHaveCount(1);
  await book.open();
  await expect(layer.locator('path')).toHaveCount(1);
  expect(book.calls).toEqual([]);
});

test('从 PDF 页中恢复时文字层不挡住手写、笔色和完成按钮', async ({ page }) => {
  const book = await installBook(page);
  await page.route('**/materials/4/position', route => route.fulfill({
    json: { locator: 2, source_anchor: 'y:0.24' },
  }));
  await book.open();
  const sheet = page.locator('.page[data-page-number="2"]');
  await expect(sheet.locator('.textLayer')).toContainText('Page 2');
  await expect(page.getByLabel('跳到 PDF 页码')).toHaveValue('2');
  const click = name => page.getByRole('button', { name, exact: true }).click();
  await click('手写');
  await click('朱红');
  await click('完成');
  expect(book.calls).toEqual([]);
});

test('考考我页边便签可收起、跳题、重开续答并回看逐题讲解', async ({ page }) => {
  const book = await installBook(page);
  const actions = [];
  const source = { index: 1, page: 1, quote: 'Page 1', rect: [.075,.16,.156,.19] };
  const templates = [
    { question: '有序数组中，二分查找每次比较后可以排除多少元素？', choices: ['一个元素', '约一半的元素', '所有剩余元素'] },
    { question: '二分查找的时间复杂度是多少？', choices: ['O(n)', 'O(log n)', 'O(n²)'] },
    { question: '在升序数组中，如果目标值比中间元素小，接下来应该查找哪一部分？', choices: ['右半部分', '左半部分', '重新遍历整个数组'] },
  ].map((q,i) => ({ ...q, round: 1, number: i+1 }));
  let card, finish, questions;
  const ready = new Promise(resolve => { finish = resolve; });
  await page.route('**/materials/4/study**', async route => {
    const req = route.request();
    if (req.method() === 'GET') return route.fulfill({ json: { cards: card ? [card] : [] } });
    const body = req.postDataJSON();
    actions.push(body.action ?? 'save');
    if (!body.action) card = { ...body, id: 8, revision: 1, rect: source.rect, attempts: [] };
    else {
      expect(body.revision).toBe(card.revision);
      card.revision++;
      if (body.action === 'quiz') {
        expect(body.count).toBe(3);
        await ready;
        questions = templates.map(q => ({ ...q, round: body.revision }));
      } else {
        expect(body.action).toBe('answer');
        const q = questions.splice(questions.findIndex(q => q.number === body.number), 1)[0];
        const feedback = { sources: [source], text: ['数组有序，所以每轮比较能排除约一半的元素。〔1〕','每次将范围减半，经过对数次比较就能结束查找。〔1〕','目标值小于中间元素，右侧的值都更大，可以排除右半部分。〔1〕'][q.number-1] };
        card.attempts.push({ ...q, correct: 2, choice: body.choice, feedback, result: ['unsure','retry','match'][body.choice] });
      }
      [card.quiz, ...card.more] = questions;
    }
    return route.fulfill({ json: card });
  });
  await book.open();
  await selectFirstLine(page, '考考我');
  const note = page.getByRole('region', { name: '考考我便签' });
  const pin = page.locator('.quiz-pin');
  const click = name => note.getByRole('button', { name }).click();
  await expect(note).toContainText('复核答案');
  await click('收起考考我便签');
  await expect(note).toBeHidden();
  finish();
  await expect(pin).toHaveAttribute('title', /已答 0/);
  await expect(note).toBeHidden();
  await pin.click();
  await expect(note).toContainText('已答 0 / 3');
  await expect(note).not.toContainText('参考答案');
  await click(/第 3 题/);
  await click(/右半部分/);
  await expect(note).toContainText('答错了');
  await expect(note).toContainText('参考答案 B');
  await expect(note).toContainText('可以排除右半部分');
  await page.keyboard.press('Escape');
  await expect(note).toBeHidden();
  await book.open();
  await pin.click();
  await expect(note).toContainText('已答 1 / 3');
  await click(/约一半的元素/);
  await expect(note).toContainText('答对了');
  await click(/下一题/);
  await click('不确定');
  await expect(note).toContainText('答对 1 / 3');
  await click('收起便签');
  await selectFirstLine(page, '考考我');
  await click(/第 3 题，答错了/);
  await expect(note).toContainText('AI 讲解');
  await click('再出一组');
  await expect(note).toContainText('已答 0 / 3');
  await note.getByLabel('切换练习记录').selectOption({ label: '第 1 组' });
  await click(/第 3 题，答错了/);
  await expect(note).toContainText('可以排除右半部分');
  await page.setViewportSize({ width: 390, height: 740 });
  await expect(note).toBeInViewport({ ratio: 0.99 });
  await click(/第 1 页 · Page 1/);
  await expect(note).toBeHidden();
  await expect(page.locator('.coach-source-focus')).toBeInViewport();
  expect(actions).toEqual(['save','quiz','answer','answer','answer','quiz']);
  expect(book.calls).toHaveLength(0);
});
