import './pdf-study.css';
import { assistantAnswer } from './assistant-answer.js';
import { setupQuiz, quizPrompt, quizLabel } from './pdf-quiz.js';

const results = { match: '这次答对了', retry: '还有一个条件要辨清', unsure: '不确定 · 不算错', disputed: '有争议 · 不计对错' };
const node = (tag, text = '', style = '') => {
  const el = document.createElement(tag);
  el.className = style;
  el.textContent = text;
  return el;
};
function button(text, action, style = '') {
  const el = node('button', text, style);
  el.type = 'button';
  el.onclick = action;
  return el;
}

export function setupStudy(leaf, book, request, show) {
  const { signal } = book.abort;
  const root = leaf.querySelector('.study-cards');
  const sidebar = root.closest('.sidebar-annotations');
  const picker = leaf.querySelector('.coach-memory');
  const status = node('div', '', 'study-status');
  status.setAttribute('role', 'status');
  let cards = [], active, draft, pending = false, library = false;
  const post = (path, body) => request(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  const top = () => { sidebar.scrollTop += root.getBoundingClientRect().top - sidebar.getBoundingClientRect().top - 10; };

  const note = setupQuiz(leaf, book, { act, node, button });
  function paint(page) {
    note.paint(page, cards);
    page.querySelectorAll('.study-underline').forEach(el => el.remove());
    for (const card of cards) {
      if (card.resolved || card.stale || card.question === quizPrompt || card.page !== Number(page.dataset.pageNumber)) continue;
      for (const [x, , right, bottom] of card.rects ?? [card.rect]) {
        const line = node('span', '', 'study-underline');
        Object.assign(line.style, { left: `${100*x}%`, width: `${100*(right-x)}%`, top: `${100*bottom}%` });
        page.append(line);
      }
    }
  }
  function refresh() {
    const enabled = cards.filter(c => c.memory && !c.resolved && !c.stale);
    const previous = picker.value;
    picker.replaceChildren(new Option(`自动联系本书记忆 · ${enabled.length}`, '0'), new Option('不使用学习记忆', 'off'),
      ...enabled.map(c => new Option(`P${c.page} · ${c.memory}`, String(c.id))));
    if (previous && previous !== '0') picker.value = enabled.some(c => String(c.id) === previous) ? previous : 'off';
    picker.hidden = !enabled.length;
    render();
    for (const page of leaf.querySelectorAll('.pdfViewer .page:has(canvas)')) paint(page);
  }
  async function run(label, work, card, action) {
    if (pending || signal.aborted) return;
    pending = true;
    root.setAttribute('aria-busy', 'true');
    status.textContent = label;
    status.classList.toggle('quiz-progress', ['quiz', 'answer', 'dispute'].includes(action) || card?.id === 0);
    if (card) note.update(card, action, true, label);
    try {
      await work();
      status.textContent = '';
    } catch (err) {
      if (!signal.aborted) status.textContent = err.name === 'TimeoutError' ? '等待超时，请重开教材核对记录。' : err.message;
    } finally {
      pending = false;
      if (!signal.aborted) {
        root.removeAttribute('aria-busy');
        if (card) note.update(cards.find(c => c.id === card.id) ?? card, action, false, status.textContent);
      }
    }
  }
  const load = () => run('正在找回本书的疑问…', async () => {
    const data = await request('study');
    signal.throwIfAborted();
    cards = data?.cards ?? [];
    refresh();
  });
  function act(card, action, extra = {}) {
    if (action === 'quiz') extra.count = 3;
    const model = ['quiz', 'explain', 'teach_back'].includes(action);
    const label = action === 'quiz' ? '正在围绕这个知识点设计新情境、复核答案…' : '从这段原文出发，查找本章依据…';
    return run(model ? label : '正在保存…', async () => {
      const next = await post(`study/${card.id}`, { action, revision: card.revision, ...extra });
      signal.throwIfAborted();
      if (action === 'focus') { book.ink.focusSource(next); return; }
      cards = cards.filter(item => item.id !== card.id);
      if (next) cards.unshift(next);
      if (!['quiz', 'answer', 'dispute'].includes(action)) active = next?.resolved && action === 'resolve' ? null : next?.id;
      if (action === 'forget' || action === 'delete') library = false;
      refresh();
      top();
    }, card, action);
  }
  async function save(quiz) {
    let saved;
    const preview = quiz ? { ...draft, id: 0 } : null;
    if (quiz) note.open(preview);
    await run('正在核对选段…', async () => {
      saved = await post('study', draft);
      signal.throwIfAborted();
      cards.unshift(saved);
      active = quiz ? null : saved.id;
      draft = null;
      refresh();
      top();
      if (quiz) note.saved(saved);
    }, preview, 'save');
    if (saved && quiz && !signal.aborted) await act(saved, 'quiz');
    else if (quiz && !signal.aborted) { draft = null; render(); }
  }
  function start(page, selection, mode) {
    const quiz = mode === 'quiz';
    const tooLong = [...selection].length > 600;
    if (!quiz || pending || tooLong) { show(); top(); }
    if (pending) { status.textContent = '正在处理上一项任务，稍后请重新划选。'; return; }
    if (tooLong) { status.textContent = '选段超过 600 字，请缩短后重新划选。'; return; }
    const existing = cards.find(c => !c.stale && !c.resolved && c.page === page && c.selection.replace(/\s/g, '') === selection.replace(/\s/g, ''));
    if (quiz && existing) {
      active = null;
      draft = null;
      render();
      note.open(existing);
      if (!existing.quiz && !existing.attempts?.length) void act(existing, 'quiz');
      return;
    }
    draft = { page, selection, question: quiz ? quizPrompt : '' };
    status.textContent = '';
    if (quiz) void save(true);
    else { render(); root.querySelector('textarea').focus(); }
  }
  function composer() {
    const box = node('div', '', 'study-paper');
    const input = node('textarea');
    input.maxLength = 400;
    input.value = draft.question;
    input.placeholder = '哪里没想通？写给下次打开书的自己…';
    input.setAttribute('aria-label', '记下我的疑问');
    input.oninput = () => { draft.question = input.value; };
    box.append(node('small', `P${draft.page} · 只保存在本机`), node('blockquote', draft.selection), input,
      button('记下疑问', () => {
        if (!draft.question.trim()) { input.focus(); return; }
        void save(false);
      }, 'primary'), button('取消', () => { draft = null; render(); }));
    return box;
  }
  function lesson(data) {
    const box = node('div', '', 'study-lesson');
    if (data.restatement) box.append(node('blockquote', `我的理解：${data.restatement}`));
    box.append(assistantAnswer(data.text));
    for (const ref of data.sources) {
      box.append(button(`〔${ref.index}〕P${ref.page}　${ref.quote}`, () => book.ink.focusSource(ref), 'study-source'));
    }
    if (data.keywords?.length) box.append(node('small', `本章检索词 · ${data.keywords.join(' / ')}`));
    if (data.related?.length) {
      const trail = node('details');
      trail.append(node('summary', `还查到了哪些原文？ · ${data.related.length} 处`));
      for (const ref of data.related) {
        trail.append(button(`P${ref.page}　${ref.quote}`, () => book.ink.focusSource(ref), 'study-source'));
      }
      box.append(trail);
    }
    return box;
  }
  function practice(c) {
    const box = node('div', '', 'study-practice');
    if (c.quiz.round) {
      box.append(button(`打开便签 · ${quizLabel(c)}`, () => note.open(c), 'quiz-link'));
      return box;
    }
    const q = c.quiz;
    box.append(node('small', `第 ${(c.attempts?.length ?? 0)+1} 次 · 选出最合适的一项`), node('p', q.question));
    q.choices.forEach((v, i) => box.append(button(`${'ABC'[i]}　${v}`, () => act(c, 'answer', { choice: i+1 }), 'study-option')));
    box.append(button('不确定', () => act(c, 'answer', { choice: 0 })));
    return box;
  }
  function feedback(a) {
    const box = node('div', '', 'study-feedback');
    box.append(node('strong', results[a.result]), node('p', a.question),
      node('p', `我的选择：${a.choices[a.choice-1] ?? '不确定'}\n参考答案：${a.choices[a.correct-1]}`), lesson(a.feedback));
    return box;
  }
  function reviewLabel(c) {
    if (c.stale) return '原文已变化';
    if (c.resolved) return '已解决 · 已暂停';
    if (c.quiz) return '接着作答';
    const { streak = 0, due } = c.review ?? {};
    if (!due) return c.attempts?.length ? '待复习' : '待首次自测';
    const when = due * 1000 <= Date.now() ? '现在可复习' : `${new Date(due * 1000).toLocaleDateString('zh-CN')} 复习`;
    return streak ? `连续答对 ${streak} 次 · ${when}` : when;
  }
  function memoryEditor(c) {
    const box = node('div', '', 'study-memory');
    if (c.memory) box.append(node('strong', c.memory), node('small', reviewLabel(c)));
    if (!c.stale) {
      const edit = node('details');
      const field = node('textarea');
      const terms = c.attempts?.at(-1)?.feedback?.keywords ?? c.lesson?.keywords ?? [];
      field.maxLength = 160;
      field.value = c.memory || [terms.join(' / '), c.question === quizPrompt ? c.selection : c.question].filter(Boolean).join(' · ').slice(0, 160);
      field.setAttribute('aria-label', '要记住的知识点与困惑');
      edit.append(node('summary', c.memory ? '修正记忆' : '让伴学记住'), field,
        node('small', '确认后，本书普通提问可自动联系一条相关记忆，发送上面的内容和最近作答情况。可在提问前关闭。'),
        node('small', '答对后按 1、3、7、14、30 天提醒；误选或不确定可立即再练，有争议的题不计。'),
        button(c.memory ? '保存修正' : '确认记住并提醒复习', () => {
          if (!field.value.trim()) { field.focus(); return; }
          void act(c, 'remember', { memory: field.value.trim() });
        }, 'primary'));
      box.append(edit);
    }
    if (c.memory) box.append(button('忘记这条', () => {
      if (confirm('停止联系这条记忆和复习提醒？原疑问、练习和历史回答仍保留。')) void act(c, 'forget');
    }, 'study-delete'));
    return box;
  }
  function detail(c) {
    const box = node('div', '', c.question === quizPrompt ? 'study-paper quiz-paper' : 'study-paper');
    const attempts = c.attempts ?? [], last = attempts.at(-1);
    box.append(button(`P${c.page} · 回到原文`, () => act(c, 'focus'), 'study-jump'), node('strong', c.question === quizPrompt ? '考考我' : c.question));
    if (!c.stale && !c.resolved && !c.quiz && last) box.append(button(`回看便签 · ${quizLabel(c)}`, () => note.open(c), 'quiz-link'));
    if (c.memory || (!c.stale && !c.quiz)) box.append(memoryEditor(c));
    if (c.stale) {
      box.querySelector('.study-jump').disabled = true;
      box.append(node('p', '教材已变更，请重新划选原文。'));
    }
    else if (c.quiz && !c.resolved) box.append(practice(c));
    else {
      box.append(node('blockquote', c.selection));
      if (last) {
        const history = node('details');
        history.append(node('summary', `已练 ${attempts.length} 次 · ${results[last.result]}`));
        for (const a of attempts.toReversed()) history.append(feedback(a));
        history.open = c.question !== quizPrompt && (!c.lesson || c.lesson.after_attempts < attempts.length);
        if (last.result !== 'disputed') history.append(button('判定有争议', () => act(c, 'dispute')));
        box.append(history);
      }
      if (c.lesson) box.append(lesson(c.lesson));
      if (!c.resolved) {
        const teach = node('details');
        const answer = node('textarea');
        answer.placeholder = '用自己的话讲一遍，伴学会针对你的解释追问…';
        answer.maxLength = 1000;
        answer.setAttribute('aria-label', '我的理解');
        teach.append(node('summary', '我来讲，伴学追问'), answer, button('请追问我', () => {
          if (answer.value.trim()) void act(c, 'teach_back', { restatement: answer.value.trim() });
        }));
        if (last && c.question !== quizPrompt) {
          const hint = { retry: `上次选了 ${'ABC'[last.choice-1]}，下一题会换个情境辨析这个选项。`,
            match: '上次选对了。下一题试着把同一个条件用在新情境里。',
            unsure: '上次不确定。先让伴学举例，再试一次。', disputed: '上次判定有争议，不作为对错依据。' };
          box.append(node('small', hint[last.result]));
        }
        box.append(button(last?.result === 'retry' ? '讲讲我错在哪' : '继续讲解', () => act(c, 'explain'), 'primary'),
          button(last ? '换个场景再练' : '考考我', () => { note.open(c); void act(c, 'quiz'); }, 'quiz-link'), teach,
          node('small', '提交伴学任务时使用本段、相关章内原文和本题最近作答。'));
      }
    }
    if (!c.stale) box.append(button(c.resolved ? '重新打开' : '已解决', () => act(c, c.resolved ? 'reopen' : 'resolve')));
    box.append(button('删除疑问', () => { if (confirm('删除这条疑问及其练习记录？')) void act(c, 'delete'); }, 'study-delete'));
    return box;
  }
  function render() {
    const open = cards.filter(c => !c.resolved);
    const title = node('strong', open.length ? `待弄懂 · ${open.length}` : '学习线索');
    const head = node('div', '', 'study-title');
    head.append(title);
    if (active || draft || library) head.append(button(library && active ? '返回记忆' : '全部疑问', () => {
      if (!active || draft) library = false;
      active = draft = null; status.textContent = ''; render(); top();
    }));
    root.replaceChildren(head, status);
    if (draft) { root.append(composer()); return; }
    const current = cards.find(c => c.id === active);
    if (current) { root.append(detail(current)); return; }
    const saved = cards.filter(c => c.memory).sort((a,b) => (a.review?.due ?? Infinity) - (b.review?.due ?? Infinity));
    if (saved.length) {
      const due = saved.filter(c => c.review && c.review.due * 1000 <= Date.now()).length;
      if (!library) root.append(button(`学习记忆 · ${saved.length}　待复习 ${due}`, () => { library = true; render(); top(); }, 'study-library'));
      else {
        title.textContent = `学习记忆 · ${saved.length}`;
        for (const c of saved) {
          const row = button('', () => openMemory(c.id), 'study-row memory-row');
          row.append(node('small', `P${c.page} · ${reviewLabel(c)}`), node('strong', c.memory));
          root.append(row);
        }
        return;
      }
    } else if (!open.length) root.append(node('small', '划选教材文字，点「没弄懂」或「考考我」。'));
    for (const c of [...open, ...cards.filter(c => c.resolved)]) {
      const last = c.attempts?.at(-1);
      const label = c.stale ? '原文已变化' : c.resolved ? '已解决' : c.quiz || last ? quizLabel(c) : c.lesson ? '回看讲解' : '继续学';
      const row = button('', () => { active = c.id; status.textContent = ''; render(); top(); }, 'study-row');
      if (c.question === quizPrompt) row.classList.add('quiz-row');
      row.append(node('small', `P${c.page} · ${label}`), node('strong', c.question === quizPrompt ? c.selection : c.question));
      root.append(row);
    }
  }
  root.addEventListener('click', e => { if (pending) { e.stopImmediatePropagation(); e.preventDefault(); } }, { capture: true, signal });
  function openMemory(id) {
    if (pending || draft) { show(); top(); return; }
    show();
    const card = cards.find(c => c.id === id && c.memory);
    library = !!card;
    active = card?.id;
    draft = null;
    status.textContent = card ? '' : '这条记忆已移除，原回答仍保留。';
    render(); top();
  }
  signal.addEventListener('abort', () => {
    picker.hidden = true; picker.replaceChildren();
    root.replaceChildren(); root.removeAttribute('aria-busy');
  }, { once: true });
  render();
  void load();
  return { paint, start, openMemory, dismiss: note.close };
}
