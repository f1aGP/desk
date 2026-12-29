import { assistantAnswer } from './assistant-answer.js';
import { attachTermPicker, branchMap, branchRequest, button, nodeAt, trailBar } from './coach-tree.js';
import './reader-coach.css';

export function setupReaderCoach(pane, pdf) {
  const form = pane.querySelector('form');
  const text = form.querySelector('textarea');
  const send = form.querySelector('.coach-send');
  const reply = pane.querySelector('.coach-reply');
  const status = pane.querySelector('.coach-status');
  const drafts = new Map();
  let current;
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

  function sourceLink(source, inline = false) {
    const link = document.createElement('button');
    link.type = 'button';
    const number = `〔${source.index}〕`;
    const label = `${number}P${source.page}　${source.quote}${source.note ? ` · ${source.note}` : ''}`;
    link.textContent = inline ? number : label;
    if (inline) {
      link.className = 'coach-citation';
      link.dataset.source = source.index;
      link.title = label;
      link.setAttribute('aria-label', label);
    }
    link.onclick = () => pdf.focusSource(source);
    return link;
  }

  // Follow the answer's citation order, even when it goes back a page.
  function followSources(body, sources) {
    const nav = document.createElement('nav');
    nav.className = 'coach-follow';
    nav.setAttribute('aria-label', '跟读原文');
    let index = 0;
    const previous = button('上一处', () => show(index - 1));
    const next = button('下一处', () => show(index + 1));
    const where = button('', () => show(index));
    const start = button(`跟读原文 · ${sources.length} 处`, () => show(0));
    const reset = button('×', () => {
      body.querySelector('[aria-current]')?.removeAttribute('aria-current');
      nav.replaceChildren(start);
    });
    reset.setAttribute('aria-label', '结束跟读');
    function show(i) {
      index = i;
      const source = sources[i];
      previous.disabled = i === 0;
      next.disabled = i === sources.length - 1;
      where.textContent = `${i + 1}/${sources.length} · P${source.page}`;
      where.title = source.quote;
      nav.replaceChildren(previous, where, next, reset);
      body.querySelector('[aria-current]')?.removeAttribute('aria-current');
      const link = body.querySelector(`[data-source="${source.index}"]`);
      if (link) {
        link.setAttribute('aria-current', 'step');
        reply.scrollTop += link.getBoundingClientRect().top - reply.getBoundingClientRect().top - reply.clientHeight * .45;
      }
      pdf.focusSource(source);
    }
    nav.append(start);
    return nav;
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
      el.textContent = saved ? `已留在 P${saved.page}` : '留在书上';
      el.title = saved ? '定位到页边便签' : '在第一处原文旁留下整条回答和追问树';
    }
  }
  pane.addEventListener('desk:pins', updatePins);
  reply.addEventListener('pointerdown', event => {
    if (!event.target.closest('.coach-term')) reply.querySelector('.coach-term')?.remove();
  });

  function turnActions(container, draft, root, body) {
    if (root.preview || !(root.message_id || root.turn_id)) return;
    const { index = 0 } = draft.trail ?? {};
    const bar = document.createElement('div');
    bar.className = 'coach-tools';
    if (draft === current.bookDraft && root.sources?.length && !index) {
      const pin = button('留在书上', async () => {
        if (draft.pending) return;
        pin.disabled = true;
        try { await pdf.pin(root.message_id); }
        catch (error) { if (current.draft === draft) status.textContent = requestError(error); }
        finally { pin.disabled = false; }
      });
      pin.dataset.pin = root.message_id;
      bar.append(pin);
    }
    if (!draft.pending) attachTermPicker(reply, body, term => visit(root, index, term));
    if (!draft.trail) {
      const start = button('分支追问', () => visit(root));
      start.title = '单独追问这条回答，或划选回答中的术语新开分支';
      bar.append(start);
    }
    if (root.branches?.length) bar.append(branchMap(root, visit, index));
    if (bar.children.length) container.append(bar);
  }

  function render() {
    const { draft } = current;
    const { trail } = draft;
    pane.classList.toggle('in-branch', !!trail);
    pane.querySelector('.coach-trail')?.remove();
    if (trail) pane.querySelector('.coach-heading').append(trailBar(trail, draft.pinned, visit));
    text.placeholder = trail ? '沿这条分支继续问…' : draft !== current.bookDraft ? (draft.turns.length ? '继续追问这段原文…' : '围绕这段原文问伴学…') : current.course.material ? '问这本书，或接着上次聊…' : '问问这章…';
    text.readOnly = Boolean(draft.pending);
    updateSend();
    reply.replaceChildren();
    const visible = trail ? [nodeAt(trail.root, trail.index)] : draft.turns;
    for (const turn of visible) {
      const { question, answer, batches, sources, preview } = turn;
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
      const answerBody = assistantAnswer(answer, preview ? [] : sources, ref => sourceLink(ref, true));
      if (!preview && sources?.length > 1) container.append(followSources(answerBody, sources));
      entry.append(answerBody);
      if (turn.steps?.length > 1) {
        const report = document.createElement('details');
        report.className = 'coach-steps';
        const summary = document.createElement('summary');
        summary.textContent = `${turn.steps[0]} · ${turn.steps.length} 步`;
        report.append(summary);
        for (const step of turn.steps.slice(1)) report.append(Object.assign(document.createElement('div'), { textContent: step }));
        entry.append(report);
      }
      container.append(entry);
      if (sources?.length || batches?.length) {
        const links = document.createElement('div');
        links.className = 'coach-ink-links';
        if (sources?.length && !preview) {
          const details = document.createElement('details');
          const summary = document.createElement('summary');
          summary.textContent = `查看出处 · ${sources.length} 处`;
          details.append(summary, ...sources.map(source => sourceLink(source)));
          links.append(details);
        } else if (preview) {
          for (const source of sources ?? []) links.append(sourceLink(source));
        }
        let inkLinks = links;
        const markCount = batches?.reduce((sum, batch) => sum + batch.marks.length, 0);
        if (markCount > 2) {
          inkLinks = document.createElement('details');
          inkLinks.append(Object.assign(document.createElement('summary'), { textContent: `查看旁批 · ${markCount} 处` }));
          links.append(inkLinks);
        }
        for (const batch of batches ?? []) {
          for (const mark of batch.marks) {
            const link = document.createElement('button');
            link.type = 'button';
            link.textContent = `${mark.chapter ? `第${mark.chapter}章 · ` : ''}P${batch.page}　${mark.quote}`;
            link.onclick = () => pdf.focusInk(batch, mark);
            inkLinks.append(link);
          }
        }
        if (preview && turn === draft.turns.at(-1)) {
          const confirm = document.createElement('button');
          confirm.type = 'button';
          confirm.textContent = '确认写入旁批';
          confirm.disabled = Boolean(draft.pending);
          confirm.onclick = () => submitPDF(draft, turn.question, turn);
          links.append(confirm);
        }
        container.append(links);
      }
      turnActions(container, draft, trail?.root ?? turn, answerBody);
    }
    updatePins();
    if (!draft.turns.length) {
      if (draft !== current.bookDraft) reply.textContent = '回答会留在这段原文旁。';
      else if (!current.course.material) reply.textContent = '有读不懂的地方？在这里问伴学。';
      else {
        const guide = document.createElement('section');
        guide.className = 'coach-welcome';
        guide.innerHTML = '<strong>从这里开始读</strong><p>先看导读，带着问题回到原文。</p><p>读到不懂的句子，划选它问伴学。回答里的术语也能划选，单独追问。</p>';
        reply.append(guide);
      }
    }
    status.textContent = draft.pending ? (current.course.material ? '正在核对教材原文…' : '正在等待回答…') : draft.error || (draft.demo ? '本地演示 · 尚未配置模型' : '');
    const latest = reply.querySelector('.coach-current:last-child');
    reply.scrollTop = latest ? Math.max(0, latest.offsetTop - 14) : 0;
  }

  async function submitPDF(draft, question, pendingTurn) {
    if (draft.pending) return;
    draft.pending = true;
    draft.error = '';
    render();
    try {
      const data = await pdf.coach(question, pendingTurn?.preview, step => {
        if (current?.draft === draft && draft.pending) status.textContent = `${step}…`;
      }, branchRequest(draft.trail));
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
