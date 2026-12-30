import { assistantAnswer } from './assistant-answer.js';
import { attachTermPicker, branchMap, branchRequest, button, nodeAt, trailBar } from './coach-tree.js';
import './reader-coach.css';
import { pinPage, paperColour } from './sticky-notes.js';
import { bindPinDrag } from './pin-drag.js';
import { setupAttachments } from './coach-attachments.js';
import { inkColors } from './pen-strokes.js';

const inkNames = { circle: '圈注', wave: '波浪线', underline: '下划线', highlight: '荧光笔' };

export function setupReaderCoach(pane, pdf) {
  const form = pane.querySelector('form');
  const text = form.querySelector('textarea');
  const send = form.querySelector('.coach-send');
  const reply = pane.querySelector('.coach-reply');
  const status = pane.querySelector('.coach-status');
  const drafts = new Map();
  let current;
  const attachments = setupAttachments(pane, pdf, () => current);
  const updateSend = () => { send.disabled = Boolean(current?.draft.pending) || !text.value.trim(); };

  // Selection conversations never enter the ordinary book draft or its history.
  pane.addEventListener('desk:scope', ({ detail }) => {
    if (!current?.course.material) return;
    current.draft = detail ? { text: '', ...detail } : current.bookDraft;
    if (detail?.pinned) current.draft.trail = { root: detail.turns[0], index: 0 };
    text.value = current.draft.text;
    render();
  });

  pane.addEventListener('desk:undo', event => {
    for (const turn of current?.draft.turns ?? []) {
      if (turn.batches) turn.batches = turn.batches.filter(b => b.id !== event.detail);
    }
    if (current) render();
  });

  const shortcuts = form.querySelector('.coach-shortcuts');
  document.addEventListener('pointerdown', event => {
    if (shortcuts.open && !shortcuts.contains(event.target)) shortcuts.open = false;
  });
  shortcuts.addEventListener('focusout', event => {
    if (!shortcuts.contains(event.relatedTarget)) shortcuts.open = false;
  });
  shortcuts.addEventListener('keydown', event => {
    if (event.key !== 'Escape' || !shortcuts.open) return;
    event.preventDefault();
    event.stopPropagation();
    shortcuts.open = false;
    shortcuts.querySelector('summary').focus();
  });

  function answerDetails(container, bar, turn, draft) {
    const { sources = [], batches = [], steps = [], preview } = turn;
    const panel = document.createElement('div');
    panel.className = 'coach-ink-links';
    const heading = label => panel.append(Object.assign(document.createElement('strong'), { textContent: label }));
    if (sources.length) heading(preview ? `旁批预览 · ${sources.length} 处` : '参考出处');
    for (const source of sources) {
      const label = `〔${source.index}〕P${source.page}`;
      const link = button(label, () => pdf.focusSource(source));
      if (preview) {
        link.className = 'coach-candidate';
        link.style.setProperty('--pen', inkColors[source.color] ?? '#53675f');
        link.append('　' + (inkNames[source.kind] ?? '查看原文'));
        link.append(Object.assign(document.createElement('span'), { textContent: source.quote }));
        if (source.note) link.append(Object.assign(document.createElement('em'), { textContent: source.note }));
      } else link.append(`　${source.quote}${source.note ? ` · ${source.note}` : ''}`);
      panel.append(link);
    }
    if (batches.length) heading('本轮旁批');
    for (const batch of batches) {
      for (const mark of batch.marks) {
        const label = `${mark.chapter ? `第${mark.chapter}章 · ` : ''}P${batch.page}　${mark.quote}`;
        panel.append(button(label, () => pdf.focusInk(batch, mark)));
      }
    }
    if (preview && turn === draft.turns.at(-1)) {
      const confirm = button('确认写入旁批', () => submitPDF(draft, turn.question, turn));
      confirm.className = 'coach-confirm';
      confirm.disabled = Boolean(draft.pending);
      panel.append(confirm);
    }
    if (steps.length > 1 && !preview) {
      heading('查阅过程');
      for (const step of steps) panel.append(Object.assign(document.createElement('div'), { textContent: step }));
    }
    if (!panel.childElementCount) return;
    // A pending annotation needs an explicit choice, so keep its evidence visible.
    if (!preview) {
      panel.hidden = true;
      const more = button('•••', () => {
        panel.hidden = !panel.hidden;
        more.setAttribute('aria-expanded', String(!panel.hidden));
        if (!panel.hidden) reply.scrollTop += Math.max(0, Math.min(panel.offsetHeight, reply.clientHeight / 2)
          + panel.getBoundingClientRect().top - reply.getBoundingClientRect().bottom);
      });
      more.className = 'coach-more';
      more.title = '回答详情';
      more.setAttribute('aria-label', more.title);
      more.setAttribute('aria-expanded', 'false');
      bar.append(more);
    }
    container.append(panel);
  }

  function visit(root, index = 0, focus = '') {
    const { draft } = current;
    if (draft.pending) return;
    draft.savedText ??= new Map();
    const key = trail => trail ? JSON.stringify(branchRequest(trail)) : 'main';
    draft.savedText.set(key(draft.trail), draft.text);
    draft.trail = root ? { root, index, focus } : null;
    draft.text = text.value = draft.savedText.get(key(draft.trail)) ?? (focus ? `这里的「${focus}」是什么意思？` : '');
    draft.error = '';
    render();
    text.focus({ preventScroll: true });
  }

  function updatePins() {
    for (const el of reply.querySelectorAll('[data-pin]')) {
      const saved = pdf.pinned(Number(el.dataset.pin));
      el.textContent = saved ? `已留在 P${pinPage(saved)}` : '留在书上';
      el.title = saved ? '点击定位便签，拖到书页可移动' : '拖到书页任意位置，或点击留在第一处原文旁';
    }
  }
  pane.addEventListener('desk:pins', updatePins);
  reply.addEventListener('pointerdown', event => {
    if (!event.target.closest('.coach-term')) reply.querySelector('.coach-term')?.remove();
  });

  function turnActions(container, bar, draft, root, body) {
    if (root.preview || !(root.message_id || root.turn_id)) return;
    const { index = 0 } = draft.trail ?? {};
    if (draft === current.bookDraft && root.message_id && root.sources?.length && !index) {
      const pin = button('留在书上');
      pin.dataset.pin = root.message_id;
      pin.disabled = !!draft.pending;
      const save = async placement => {
        if (draft.pending || pin.disabled || current.draft !== draft || !pin.isConnected) return;
        pin.disabled = true;
        status.textContent = '';
        try { await pdf.pin(root.message_id, placement); }
        catch (error) { if (current.draft === draft) status.textContent = requestError(error); }
        finally { pin.disabled = false; }
      };
      bindPinDrag(pin, container, root, body, save);
      if (!draft.pending && container.matches('.coach-current')) {
        const grip = button('');
        grip.className = 'pin-grip';
        grip.title = '拖到书页，贴上这轮问答';
        grip.setAttribute('aria-label', grip.title);
        grip.style.setProperty('--sticky-paper', paperColour(root.message_id));
        const prompt = container.firstElementChild;
        prompt.prepend(grip);
        const question = prompt.querySelector('p');
        question.title = grip.title;
        bindPinDrag(question, container, root, body, save);
        bindPinDrag(grip, container, root, body, save);
      }
      bar.append(pin);
    }
    if (!draft.pending) attachTermPicker(reply, body, term => visit(root, index, term));
    if (!draft.trail) {
      const start = button('分支追问', () => visit(root));
      start.title = '单独追问这条回答，或划选回答中的术语新开分支';
      bar.append(start);
    }
    if (root.branches?.length) bar.append(branchMap(root, visit, index));
  }

  function render() {
    shortcuts.open = false;
    const { draft } = current;
    const { trail } = draft;
    pane.classList.toggle('in-branch', !!trail);
    pane.querySelector('.coach-trail')?.remove();
    if (trail && (!draft.pinned || trail.index || trail.focus)) pane.querySelector('.coach-heading').append(trailBar(trail, draft.pinned, visit));
    text.placeholder = trail ? '沿这条分支继续问…' : draft !== current.bookDraft ? (draft.turns.length ? '继续追问这段原文…' : '围绕这段原文问伴学…') : current.course.material ? '问问这本书…' : '问问这章…';
    attachments.render();
    text.readOnly = Boolean(draft.pending);
    updateSend();
    reply.replaceChildren();
    const visible = trail ? [nodeAt(trail.root, trail.index)] : draft.turns;
    for (const turn of visible) {
      const { question, answer, sources, preview } = turn;
      const folded = draft === current.bookDraft && turn !== visible.at(-1);
      const container = document.createElement(folded ? 'details' : 'section');
      container.className = folded ? 'coach-past' : 'coach-current';
      reply.append(container);
      if (folded) container.append(Object.assign(document.createElement('summary'), { textContent: question, title: question }));
      else {
        const prompt = document.createElement('article');
        prompt.append(Object.assign(document.createElement('p'), { textContent: question }));
        container.append(prompt);
      }
      if (turn.memory_ref && draft === current.bookDraft && !trail) {
        const ref = turn.memory_ref;
        const link = button(`联系了 P${ref.page} 的学习记忆 ›`, () => pdf.openMemory(ref.card_id));
        link.className = 'coach-memory-link';
        link.disabled = !!draft.pending;
        container.append(link);
      }
      const entry = document.createElement('article');
      const answerBody = assistantAnswer(answer, preview ? [] : sources);
      entry.append(answerBody);
      container.append(entry);
      const bar = document.createElement('div');
      bar.className = 'coach-tools';
      turnActions(container, bar, draft, trail?.root ?? turn, answerBody);
      container.append(bar);
      answerDetails(container, bar, turn, draft);
      if (!bar.childElementCount) bar.remove();
    }
    updatePins();
    if (!draft.turns.length) {
      if (draft !== current.bookDraft) reply.textContent = '回答会留在这段原文旁。';
      else if (!current.course.material) reply.textContent = '有读不懂的地方？在这里问伴学。';
      else {
        const guide = document.createElement('section');
        guide.className = 'coach-welcome';
        guide.innerHTML = '<strong>读到哪里有疑问？</strong><p>把选中的段落或书上的便签拖到这里一起问。也可以点「＋」从导读开始。</p>';
        reply.append(guide);
      }
    }
    status.textContent = draft.pending ? (current.course.material ? '正在核对教材原文…' : '正在等待回答…') : draft.error || (draft.demo ? '本地演示 · 尚未配置模型' : '');
    const latest = reply.querySelector('.coach-current:last-child');
    reply.scrollTop = latest ? Math.max(0, latest.offsetTop - 14) : 0;
  }

  async function submitPDF(draft, question, pendingTurn) {
    if (draft.pending) return;
    const refs = !pendingTurn && !draft.trail ? draft.attachments?.map(item => item.ref) : null;
    draft.pending = true;
    draft.error = '';
    render();
    try {
      const data = await pdf.coach(question, pendingTurn?.preview, step => {
        if (current?.draft === draft && draft.pending) status.textContent = `${step}…`;
      }, branchRequest(draft.trail), refs);
      if (!data?.answer) throw new Error('没有收到有效回答，请重试。');
      if (draft.trail) {
        if (!data.branches?.length) throw new Error('未能保存分支，请重新打开回答。');
        const { root } = draft.trail;
        root.branches = data.branches;
        const original = current?.bookDraft.turns.find(t => root.message_id && t.message_id === root.message_id);
        if (original && current.draft === draft) original.branches = data.branches;
        draft.savedText?.delete(JSON.stringify(branchRequest(draft.trail)));
        draft.trail = { root, index: data.branches.length };
        draft.text = '';
        return;
      }
      if (refs?.length) draft.attachments = [];
      const turn = { question, memory_ref: data.memory_ref, message_id: data.message_id, turn_id: data.turn_id, answer: data.answer, batches: data.batches, sources: data.sources, preview: data.preview, steps: data.steps };
      if (data.replay) { draft.turns = data.replay; draft.text = ''; }
      else if (pendingTurn) Object.assign(pendingTurn, turn);
      else { draft.turns.push(turn); draft.text = ''; }
      draft.demo = data.demo === true;
    } catch (error) {
      draft.error = requestError(error);
    } finally {
      draft.pending = false;
      if (current?.draft === draft) { text.value = draft.text; render(); }
    }
  }

  function requestError(error) {
    return error.name === 'AbortError' ? '已中止，重新提交前请检查已保存的旁批。' :
      error.name === 'TimeoutError' ? '等待回答超时，请重试。' :
      error instanceof TypeError ? '暂时连不到伴学服务，请确认 Go 后端已启动。' : error.message;
  }

  text.addEventListener('input', () => {
    current.draft.text = text.value;
    updateSend();
  });
  text.addEventListener('keydown', event => {
    if (event.key !== 'Enter' || event.shiftKey || event.altKey || event.ctrlKey || event.metaKey ||
        event.isComposing || event.keyCode === 229 || event.defaultPrevented) return;
    event.preventDefault();
    if (!send.disabled && !event.repeat) form.requestSubmit();
  });
  form.addEventListener('submit', async event => {
    event.preventDefault();
    if (!current || pane.hidden) return;
    const { course, index, draft } = current;
    if (draft.pending) return;
    const question = text.value.trim();
    if (!question) { status.textContent = '请先输入问题。'; text.focus(); return; }
    if (draft.trail && question.startsWith('/旁批')) { status.textContent = '分支只用于解释，请返回主线后再圈画。'; return; }
    if (draft.attachments?.length && question.startsWith('/旁批')) {
      status.textContent = '组合引用只用于讲解，请先移除引用再写旁批。';
      return;
    }
    if (course.material && question === '/旁批') {
      if (!pdf.writeInk('')) { status.textContent = '请等页面或上一组旁批加载完成。'; return; }
      draft.text = text.value = '';
      updateSend();
      return;
    }
    if (document.activeElement === send) text.focus({ preventScroll: true });
    if (course.material) return submitPDF(draft, question);
    draft.pending = true;
    draft.error = '';
    render();
    try {
      const res = await fetch(`/api/subjects/${encodeURIComponent(course.id)}/turn`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ chapter: index + 1, text: question }),
        signal: AbortSignal.timeout(85000),
      });
      const data = await res.json().catch(() => null);
      if (!res.ok) throw new Error(data?.error || '未能连接伴学服务。');
      const answer = Array.isArray(data?.messages) ? data.messages.at(-1) : null;
      if (answer?.role !== 'assistant' || typeof answer.text !== 'string' || !answer.text.trim()) throw new Error('未收到有效回答。');
      draft.turns.push({ question, answer: answer.text });
      draft.text = '';
      draft.demo = data.demo === true;
    } catch (error) {
      draft.error = requestError(error);
    } finally {
      draft.pending = false;
      if (current?.draft === draft) { text.value = draft.text; render(); }
    }
  });

  return (course, index) => {
    const name = course.material ? course.material.filename : course.chapters[index];
    const key = JSON.stringify([course.id, course.material?.id ?? name]);
    if (!drafts.has(key)) drafts.set(key, { text: '', turns: [] });
    current = { course, index, draft: drafts.get(key), bookDraft: drafts.get(key) };
    pane.querySelector('.coach-context').textContent = course.material
      ? '正在打开教材…' : `第 ${index + 1} 章 · ${name}`;
    if (course.material && !current.draft.turns.length) {
      const { draft } = current;
      pdf.history()?.then(turns => {
        if (current?.bookDraft !== draft || draft.pending || draft.turns.length || !turns.length) return;
        draft.turns = turns;
        if (current.draft === draft) render();
      }).catch(() => {}); // Reading and new questions do not depend on past turns.
    }
    text.value = current.draft.text;
    render();
  };
}
