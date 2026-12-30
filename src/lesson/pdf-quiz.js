import { assistantAnswer } from './assistant-answer.js';
import './pdf-quiz.css';

export const quizPrompt = '换个场景，我还能用对这段知识吗？';
const verdicts = { match: '答对了', retry: '答错了', unsure: '不确定', disputed: '有争议' };
const marks = { match: '✓', retry: '×', unsure: '?', disputed: '–' };

function questions(card, round) {
  const attempts = card.attempts ?? [];
  const current = card.quiz ?? attempts.at(-1);
  if (!current?.round) return current ? [current] : [];
  const pending = card.quiz ? [card.quiz, ...(card.more ?? [])] : [];
  return attempts.concat(pending).filter(q => q.round === (round ?? current.round)).sort((a,b) => a.number - b.number);
}

export function quizLabel(card, items = questions(card)) {
  if (!items.length) return '考考我';
  const answered = items.filter(q => q.result).length;
  return answered < items.length ? `已答 ${answered} / ${items.length}` : `答对 ${items.filter(q => q.result === 'match').length} / ${items.length}`;
}

export function setupQuiz(leaf, book, { act, node, button }) {
  const stage = leaf.querySelector('.pdf-stage');
  const scroll = stage.querySelector('.pdf-scroll');
  const sheet = node('section', '', 'quiz-note');
  sheet.setAttribute('aria-label', '考考我便签');
  sheet.hidden = true;
  stage.append(sheet);
  const { signal } = book.abort;
  let card, number, round, task, message = '';
  const pin = () => stage.querySelector(`.quiz-pin[data-card="${card?.id}"]`);
  const icon = () => node('span', '', 'quiz-icon');

  const narrow = matchMedia('(max-width: 700px)');
  function hideOverlay() {
    if (card && !leaf.querySelector('.reader-sidebar').hidden && (leaf.classList.contains('sidebar-unpinned') || narrow.matches)) {
      leaf.querySelector('.leaf-notes').click();
    }
  }
  narrow.addEventListener('change', hideOverlay, { signal });
  function position() {
    if (!card) return;
    const area = stage.getBoundingClientRect(), anchor = pin()?.getBoundingClientRect();
    const x = anchor ? anchor.right - area.left + 9 : 12;
    const y = anchor ? anchor.top - area.top - 12 : 16;
    sheet.style.left = `${Math.max(8, Math.min(x, area.width - sheet.offsetWidth - 8))}px`;
    sheet.style.top = `${Math.max(8, Math.min(y, area.height - sheet.offsetHeight - 8))}px`;
  }
  function close() {
    if (!card) return false;
    const origin = pin();
    origin?.setAttribute('aria-expanded', 'false');
    if (sheet.contains(document.activeElement)) origin?.focus({ preventScroll: true });
    card = null;
    sheet.hidden = true;
    sheet.replaceChildren();
    return true;
  }
  function open(next) {
    close();
    card = next;
    number = (card.quiz ?? card.attempts?.at(-1))?.number;
    round = undefined;
    hideOverlay();
    pin()?.setAttribute('aria-expanded', 'true');
    sheet.hidden = false;
    render();
    sheet.querySelector('.quiz-close').focus({ preventScroll: true });
  }
  function paint(page, cards) {
    page.querySelectorAll('.quiz-pin').forEach(el => el.remove());
    const notes = cards.filter(c => !c.resolved && !c.stale && c.page === +page.dataset.pageNumber &&
      (c.quiz || c.attempts?.length || c.question === quizPrompt)).sort((a,b) => a.rect[1] - b.rect[1]);
    const end = page.clientHeight - 36;
    const gap = Math.min(40, end / Math.max(1, notes.length - 1));
    let y = 0;
    notes.forEach((c, i) => {
      const marker = button('', () => card?.id === c.id ? close() : open(c), 'quiz-pin');
      marker.append(icon());
      marker.dataset.card = c.id;
      marker.title = `考考我 · ${c.quiz || c.attempts?.length ? quizLabel(c) : '待出题'}\n${c.selection.slice(0, 60)}`;
      marker.setAttribute('aria-label', `展开考考我便签：${c.selection.slice(0, 40)}`);
      marker.setAttribute('aria-expanded', String(card?.id === c.id));
      y = Math.min(Math.max(y, c.rect[1] * page.clientHeight), end - (notes.length - 1 - i) * gap);
      marker.style.top = `${y}px`;
      y += gap;
      page.append(marker);
    });
    if (card?.page === +page.dataset.pageNumber) position();
  }

  function render() {
    if (!card) return;
    const head = node('header');
    const dismiss = button('×', close, 'quiz-close');
    dismiss.setAttribute('aria-label', '收起考考我便签');
    head.append(icon(), node('strong', '考考我'), node('small', `第 ${card.page} 页`), dismiss);
    const body = node('div', '', 'quiz-body');
    sheet.replaceChildren(head, body);
    const items = questions(card, round);
    const rounds = [...new Set([...(card.attempts ?? []), card.quiz].map(item => item?.round).filter(Boolean))];
    if (rounds.length > 1) {
      const select = node('select');
      select.setAttribute('aria-label', '切换练习记录');
      rounds.forEach((value, i) => select.add(new Option(`第 ${i+1} 组`, value)));
      select.value = String(round ?? rounds.at(-1));
      select.onchange = () => {
        round = +select.value === rounds.at(-1) ? undefined : +select.value;
        number = round ? 1 : card.quiz?.number;
        render();
      };
      dismiss.before(select);
    }
    const q = items.find(item => item.number === number) ?? items[0];
    const busy = task?.busy;
    const info = node('div', task?.id === card.id ? message : busy ? '正在处理另一张便签…' : '', 'quiz-status');
    info.setAttribute('role', 'status');
    if (!q || (busy && task.id === card.id && task.action === 'quiz')) {
      body.append(node('blockquote', card.selection), info);
      if (!busy && card.id) body.append(button('重新出题', () => act(card, 'quiz'), 'quiz-next'));
      position();
      return;
    }
    const choose = item => {
      number = item.number;
      render();
      sheet.querySelector('[aria-current=true]').focus({ preventScroll: true });
    };
    const nav = node('nav');
    nav.setAttribute('aria-label', '选择题目');
    items.forEach((item, i) => {
      const tab = button(String(i + 1).padStart(2, '0'), () => choose(item));
      tab.setAttribute('aria-current', String(item === q));
      tab.setAttribute('aria-label', `第 ${i + 1} 题，${verdicts[item.result] ?? '未答'}`);
      if (item.result) tab.append(node('span', marks[item.result]));
      nav.append(tab);
    });
    nav.append(node('small', quizLabel(card, items)));
    const submit = choice => act(card, 'answer', { number: q.number, choice });
    body.append(nav, node('h3', q.question));
    q.choices.forEach((text, i) => {
      const option = button('', () => submit(i + 1), 'quiz-option');
      option.disabled = !!q.result || busy;
      option.append(node('b', 'ABC'[i]), node('span', text));
      if (q.correct === i + 1) option.classList.add('correct');
      if (q.choice === i + 1) option.append(node('small', '我的选择'));
      if (q.correct === i + 1) option.append(node('b', '✓'));
      if (q.choice === i + 1 && q.choice !== q.correct) option.append(node('b', '×'));
      body.append(option);
    });
    body.append(info);
    const foot = node('footer');
    if (!q.result) {
      foot.append(button('不确定', () => submit(0)), node('small', '选择后查看讲解'));
    } else {
      const result = node('div', '', 'quiz-result');
      result.append(node('strong', verdicts[q.result]), node('span', `参考答案 ${'ABC'[q.correct-1]}`));
      if (!round && q.result !== 'disputed') result.append(button('有争议', () => act(card, 'dispute', { number: q.number })));
      body.append(result, node('strong', 'AI 讲解'), assistantAnswer(q.feedback.text));
      for (const ref of q.feedback.sources) {
        body.append(button(`〔${ref.index}〕第 ${ref.page} 页 · ${ref.quote}`, () => { close(); book.ink.focusSource(ref); }, 'quiz-source'));
      }
      const next = items.slice(items.indexOf(q)+1).find(item => !item.result) ?? items.find(item => !item.result);
      if (next) foot.append(button('下一题 →', () => choose(next), 'quiz-next'));
      else if (round) foot.append(button('返回本组', () => open(card), 'quiz-next'));
      else foot.append(button('再出一组', () => act(card, 'quiz')), button('收起便签', close, 'quiz-next'));
    }
    sheet.append(foot);
    if (busy) sheet.querySelectorAll('footer button, .quiz-result button').forEach(el => { el.disabled = true; });
    position();
  }

  sheet.addEventListener('keydown', event => {
    if (event.target.matches('select') || !['ArrowLeft', 'ArrowRight'].includes(event.key)) return;
    event.preventDefault();
    event.stopPropagation();
    const tab = sheet.querySelector('[aria-current=true]');
    const sibling = event.key === 'ArrowRight' ? tab?.nextElementSibling : tab?.previousElementSibling;
    if (sibling?.matches('button')) sibling.click();
  }, { signal });
  const resize = new ResizeObserver(position);
  resize.observe(sheet);
  resize.observe(stage);
  scroll.addEventListener('scroll', () => {
    if (!card) return;
    const rect = pin()?.getBoundingClientRect(), area = stage.getBoundingClientRect();
    if (rect ? rect.bottom < area.top || rect.top > area.bottom : book.page !== card.page) close();
    else position();
  }, { signal });
  leaf.addEventListener('pointerdown', e => {
    if (!e.target.closest('.quiz-note, .quiz-pin')) close();
  }, { signal });
  signal.addEventListener('abort', () => { resize.disconnect(); sheet.remove(); }, { once: true });
  return { open, close, paint,
    update(next, action, busy, text) {
      task = { id: next.id, action, busy };
      message = text;
      if (card?.id !== next.id) { if (card) render(); return; }
      card = next;
      if (!busy && action === 'quiz' && !text) { round = undefined; number = card.quiz?.number; }
      render();
    },
    saved(next) {
      if (card?.id === 0) open(next);
    },
  };
}
