import { drawInk, inkColors } from './pen-strokes.js';
import { setupStudy } from './pdf-study.js';
import { setupThreads, threadURL } from './pdf-threads.js';
import './pdf-ink.css';

const prompts = [
  '圈出关键词，用一句话解释它们之间的关系',
  '给易错条件画波浪线，在旁边写下容易错在哪',
  '用荧光笔标出核心句，留一道自测题',
];

async function readCoachEvents(response, onStep) {
  const stream = response.body.pipeThrough(new TextDecoderStream());
  let buffer = '', result;
  for await (const chunk of stream) {
    buffer += chunk;
    const lines = buffer.split('\n');
    buffer = lines.pop();
    for (const line of lines) {
      if (!line) continue;
      const event = JSON.parse(line);
      if (event.error) throw new Error(event.error);
      if (event.step) onStep(event.step);
      if (event.reply) result = event.reply;
    }
  }
  if (!result) throw new Error('连接中断，请先检查已保存的旁批。');
  return result;
}

export function setupInk(leaf, book, show) {
  const { signal } = book.abort;
  const $ = selector => leaf.querySelector(selector);
  const panel = $('#pdf-ink-panel'), list = $('.ink-list'), status = $('.ink-status');
  const toggle = $('.ink-visibility'), undo = $('.ink-undo'), preview = $('.ink-preview');
  const form = panel.querySelector('form'), input = form.querySelector('textarea');
  const scroll = $('.pdf-scroll'), selection = $('.ink-selection');
  const excerpt = $('.ink-scope'), clear = excerpt.querySelector('button'), send = $('.ink-send');
  const coachScope = $('.coach-scope'), cancelScope = coachScope.querySelector('button');
  const actions = $('.coach-actions'), fullBook = $('.coach-book'), memory = $('.coach-memory');
  let batches = [], busy = true, visible = true, sample, scope, searchBook = false;
  const draft = (value, prefix = '') => {
    const text = $('#reader-coach textarea');
    if (busy || text.readOnly) return;
    text.value = text.value.trim() ? `${text.value.trim()} ${value}` : prefix + value;
    text.dispatchEvent(new Event('input'));
    text.focus();
  };
  const currentUnit = () => book.heading?.section ? `${book.heading.chapter}.${book.heading.section} 节` : '本页';
  $('.coach-study').addEventListener('click', () => draft(`请为${currentUnit()}写一份简短导读，只讲解，不做批注。先说它解决什么问题，再按阅读顺序给出两三个带原文出处的停顿点，指出一个易混之处，最后留一道读完能回答的自测题，先不公布答案。`), { signal });
  $('.coach-draw').addEventListener('click', () => draft(`圈画${currentUnit()}的重点，并逐条讲解。`, '/旁批 '), { signal });
  fullBook.addEventListener('click', () => {
    if (scope || busy) return;
    searchBook = !searchBook;
    controls();
    $('#reader-coach textarea').focus();
  }, { signal });
  function setScope(next, turns = [], origin) {
    const changed = scope || next;
    threads.dock();
    scope = next;
    threads.select(next?.thread);
    if (origin) {
      if (!$('#reader-coach').hidden && !$('.reader-sidebar').hidden) show(false);
      if (!$('.reader-sidebar').hidden && (leaf.classList.contains('sidebar-unpinned') || matchMedia('(max-width: 700px)').matches)) $('.leaf-notes').click();
      threads.float(next, origin);
    }
    if (changed) $('#reader-coach').dispatchEvent(new CustomEvent('desk:scope', { detail: next ? { turns, pinned: !!next.thread?.message_id } : null }));
    if (next) searchBook = false;
    // Keep the selected sentence visible when focus moves into the command box.
    if (scope?.range && CSS.highlights) CSS.highlights.set('desk-ink-scope', new Highlight(scope.range));
    else CSS.highlights?.delete('desk-ink-scope');
    coachScope.hidden = excerpt.hidden = !scope;
    coachScope.querySelector('span').textContent = excerpt.querySelector('span').textContent = scope ? `第 ${scope.page} 页 · ${scope.text}` : '';
    form.querySelector('small').textContent = scope ? '仅发送核对过的选段和指令给模型' : '提交后仅发送本页文字和指令给模型';
    status.textContent = scope?.tooLong ? '选段超过 600 字，请缩短后重新划选。' : '';
    controls();
  }
  const latest = () => sample?.page === book.page ? sample : batches.findLast(b => b.page === book.page);
  const all = () => sample ? [...batches, sample] : batches;
  function controls() {
    threads.controls();
    undo.disabled = busy || !latest();
    const away = scope && scope.page !== book.page;
    send.textContent = away ? `回到第 ${scope.page} 页` : scope ? '批注选段' : '批注本页';
    send.disabled = busy || !book.page || Boolean(scope?.tooLong);
    preview.disabled = send.disabled || Boolean(away);
    clear.disabled = cancelScope.disabled = input.readOnly = busy;
    for (const button of selection.children) button.disabled = busy;
    actions.hidden = Boolean(scope) || !book.page || signal.aborted;
    memory.disabled = busy || actions.hidden;
    fullBook.setAttribute('aria-pressed', String(searchBook));
    for (const button of actions.children) button.disabled = busy || (searchBook && button !== fullBook);
    $('.coach-study').textContent = book.heading?.section ? '本节导读' : '本页导读';
    if (book.page) $('.coach-context').textContent = scope
      ? scope.thread?.message_id ? `第 ${scope.page} 页 · 书上问答`
        : scope.thread ? `第 ${scope.page} 页 · ${scope.thread.count} 轮问答`
        : `第 ${scope.page} 页 · 问选段`
      : searchBook ? '仅本次 · 可检索全书，向模型提供标题和命中片段。'
      : `第 ${book.page} 页 · ${book.heading?.text ?? '可指定章节、回查原文和旁批'}`;
    toggle.hidden = !all().length;
    toggle.title = visible ? '隐藏旁批笔迹' : '显示旁批笔迹';
    toggle.setAttribute('aria-label', toggle.title);
    toggle.classList.toggle('is-off', !visible);
    $('.ink-page').textContent = book.page ?? '…';
    for (const row of list.querySelectorAll('[data-page]')) row.classList.toggle('current', +row.dataset.page === book.page);
  }
  function paint(surface, animate = false) {
    const pages = surface ? [surface] : scroll.querySelectorAll('.page:has(canvas)');
    for (const page of pages) {
      const number = Number(page.dataset.pageNumber);
      const marks = visible ? all().filter(b => b.page === number).flatMap(b => b.marks) : [];
      drawInk(page, marks, animate && number === book.page);
      study.paint(page);
      threads.paint(page);
    }
  }
  function focusMark(page, mark, reference = false) {
    if (!reference && !visible) { visible = true; refresh(); }
    if (!book.reader) return;
    book.reader.show(page);
    const surface = $(`.page[data-page-number="${page}"]`);
    if (!surface) return;
    scroll.scrollTop = surface.offsetTop + Math.max(0, mark.rect[1] * surface.clientHeight - scroll.clientHeight * .28);
    scroll.querySelector('.coach-source-focus')?.remove();
    if (reference) {
      const [x, y, right, bottom] = mark.rect;
      const highlight = document.createElement('div');
      highlight.className = 'coach-source-focus';
      Object.assign(highlight.style, { left: `${100 * x}%`, top: `${100 * y}%`, width: `${100 * (right-x)}%`, height: `${100 * (bottom-y)}%` });
      surface.append(highlight);
      setTimeout(() => highlight.remove(), 4000);
    }
  }
  function refresh(animate = false) {
    book.reader?.layout();
    paint(null, animate);
    list.replaceChildren();
    if (!all().length) {
      const title = document.createElement('p');
      title.textContent = '在原文旁，写下思路';
      list.append(title);
      for (const prompt of prompts) {
        const button = document.createElement('button');
        button.textContent = prompt;
        button.onclick = () => { if (!busy) { input.value = prompt; input.focus(); } };
        list.append(button);
      }
    }
    for (const batch of all().toReversed()) {
      for (const mark of batch.marks) {
        const row = document.createElement('button');
        row.dataset.page = batch.page;
        const quote = document.createElement('span');
        quote.textContent = `${batch.id ? '' : '试笔 · '}第 ${batch.page} 页　${mark.quote}`;
        row.append(quote);
        row.style.setProperty('--pen', inkColors[mark.color]);
        if (mark.note) row.append(document.createTextNode(mark.note));
        row.onclick = () => focusMark(batch.page, mark);
        list.append(row);
      }
    }
    controls();
  }
  async function request(path, options, onStep) {
    const response = await fetch(`${book.url}/${path}`, { ...options, signal: AbortSignal.any([signal, AbortSignal.timeout(80000)]) });
    if (onStep && response.headers.get('content-type')?.includes('application/x-ndjson')) return readCoachEvents(response, onStep);
    const data = response.status === 204 ? null : await response.json().catch(() => null);
    if (!response.ok) throw new Error(data?.error || '旁批服务暂时不可用');
    return data;
  }
  async function run(action) {
    busy = true;
    controls();
    try { await action(); }
    catch (error) {
      if (!signal.aborted) status.textContent = error.name === 'TimeoutError' ? '等待超时，请稍后重试。' : error.message;
    } finally {
      busy = false;
      if (!signal.aborted) controls();
    }
  }
  function submit(local) {
    const page = book.page;
    if (!page || busy || scope?.tooLong) return;
    if (scope && scope.page !== page) {
      book.reader.show(scope.page);
      status.textContent = '已回到选段所在页，核对后再提交。';
      return;
    }
    const instruction = input.value.trim();
    if (!local && !instruction) { status.textContent = '请写一条指令，或点选上面的例子。'; input.focus(); return; }
    status.textContent = local ? '正在本地定位文字…' : `正在批注第 ${page} 页…`;
    void run(async () => {
      const batch = await request(`pages/${page}/ink`, { method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ...(local ? { preview: true } : { instruction }), selection: scope?.text }) });
      if (signal.aborted) return;
      if (!batch?.marks?.length) { status.textContent = '没有找到合适的原文，未添加笔迹。'; return; }
      sample = local ? batch : null;
      if (!local) { batches.push(batch); input.value = ''; setScope(null); }
      visible = true;
      status.textContent = local ? '本地试笔 · 未调用模型，不保存。' : `第 ${page} 页已保存 ${batch.marks.length} 处旁批。`;
      refresh(true);
      if (page !== book.page) return;
      if (!panel.hidden && !$('.reader-sidebar').hidden && matchMedia('(max-width: 700px)').matches) $('.leaf-notes').click();
      focusMark(page, batch.marks[0]);
    });
  }
  function open(draft) {
    show(true);
    if (draft && !busy) input.value = draft;
    input.focus({ preventScroll: true });
  }
  $('.ink-open').onclick = () => panel.hidden || $('.reader-sidebar').hidden ? open() : show(false);
  toggle.onclick = () => { visible = !visible; refresh(); };
  for (const button of [clear, cancelScope]) button.addEventListener('click', () => setScope(null), { signal });
  preview.onclick = () => submit(true);
  form.onsubmit = event => { event.preventDefault(); submit(false); };
  input.onkeydown = event => {
    if (event.key !== 'Enter' || event.shiftKey || event.isComposing || event.keyCode === 229) return;
    event.preventDefault();
    if (!event.repeat) submit(false);
  };
  undo.onclick = () => {
    const batch = latest();
    if (busy || !batch) return;
    void run(async () => {
      if (batch.id) await request(`ink/${batch.id}`, { method: 'DELETE' });
      if (signal.aborted) return;
      if (batch === sample) sample = null;
      else {
        batches = batches.filter(b => b !== batch);
        $('#reader-coach').dispatchEvent(new CustomEvent('desk:undo', { detail: batch.id }));
      }
      status.textContent = `已撤销第 ${batch.page} 页这一组笔迹。`;
      refresh();
    });
  };
  const study = setupStudy(leaf, book, request, () => show(false));
  function showCoach() {
    if ($('#reader-coach').hidden || $('.reader-sidebar').hidden) $('[data-panel="coach"]').click();
    $('#reader-coach textarea').focus({ preventScroll: true });
  }
  function locateThread(thread) {
    focusMark(thread.page, { rect: thread.rects[0] }, true);
  }
  const threads = setupThreads(leaf, book, request, {
    busy: () => busy, locate: locateThread,
    setBusy(value) { busy = value; controls(); },
    close() {
      const inline = threads.floating;
      setScope(null);
      if (!inline) show(false);
    },
    open: openThread,
  });
  function restoreLinks(turns) {
    return turns.map(turn => ({ ...turn, batches: batches.filter(b => turn.batch_ids?.includes(b.id)) }));
  }
  async function openThread(thread, from, range) {
    if (busy || !book.reader) return;
    const origin = from?.getBoundingClientRect();
    const editor = $('#reader-coach textarea');
    const draft = scope?.thread?.id === thread.id ? editor.value : '';
    busy = true;
    controls();
    try {
      const { turns } = await request(threadURL(thread));
      signal.throwIfAborted();
      setScope({ page: thread.page, text: thread.selection, thread, range }, restoreLinks(turns), origin);
      if (!origin) { showCoach(); locateThread(thread); }
      if (draft) { editor.value = draft; editor.dispatchEvent(new Event('input')); }
      if (origin) $('.coach-reply').focus({ preventScroll: true });
    } catch (error) {
      if (!signal.aborted) {
        showCoach();
        $('.coach-status').textContent = `未能展开便签：${error.message}`;
      }
    } finally {
      busy = false;
      if (!signal.aborted) controls();
    }
  }
  scroll.addEventListener('pointerdown', () => { selection.hidden = true; }, { signal });
  scroll.addEventListener('scroll', () => { selection.hidden = true; }, { signal });
  scroll.addEventListener('pointerup', () => {
    const selected = window.getSelection();
    const text = selected.toString().trim();
    const layer = selected.anchorNode?.parentElement?.closest('.textLayer');
    if (!text || !layer || !scroll.contains(layer) || !layer.contains(selected.focusNode)) return;
    const surface = layer.closest('.page');
    const range = selected.getRangeAt(0).cloneRange();
    const rect = range.getBoundingClientRect(), bounds = scroll.getBoundingClientRect();
    selection.hidden = false;
    selection.style.left = `${Math.max(4, Math.min(bounds.width - selection.offsetWidth - 4, rect.left - bounds.left))}px`;
    selection.style.top = `${Math.max(4, Math.min(bounds.height - 40, rect.bottom - bounds.top + 5))}px`;
    selection.onclick = event => {
      if (busy || !event.target.matches('button')) return;
      selection.hidden = true;
      const page = +surface.dataset.pageNumber;
      if (book.page !== page) book.reader.show(page);
      if (event.target.dataset.study) {
        setScope(null);
        study.start(page, text, event.target.dataset.study);
        return;
      }
      const ask = event.target === selection.firstElementChild;
      const existing = ask && threads.find(page, text);
      if (existing) return void openThread(existing, range, range);
      setScope({ page, text, range, tooLong: [...text].length > 600 }, [], ask ? rect : null);
      if (ask) $('#reader-coach textarea').focus({ preventScroll: true });
      else open(input.value.trim() ? '' : '标出重点，写一句旁批');
    };
  }, { signal });
  signal.addEventListener('abort', () => {
    selection.hidden = true;
    input.value = '';
    setScope(null);
    toggle.hidden = true;
    list.replaceChildren();
    $('.ink-open').onclick = undo.onclick = preview.onclick = selection.onclick = toggle.onclick = form.onsubmit = input.onkeydown = null;
  }, { once: true });
  refresh();
  const inkReady = run(async () => {
    const data = await request('ink');
    if (signal.aborted) return;
    batches = data?.batches ?? [];
    refresh();
  });
  return {
    paint, pageChanged: controls, openMemory: study.openMemory,
    dismissNote() {
      if (!threads.floating) return false;
      if (!busy) setScope(null);
      return true;
    },
    focus(batch, mark = batch.marks[0]) {
      if (batches.some(b => b.id === batch.id)) focusMark(batch.page, mark);
      else book.reader?.show(batch.page);
      if (matchMedia('(max-width: 700px)').matches && !$('.reader-sidebar').hidden) $('.leaf-notes').click();
    },
    focusSource(source) {
      focusMark(source.page, source, true);
      if (matchMedia('(max-width: 700px)').matches && !$('.reader-sidebar').hidden) $('.leaf-notes').click();
    },
    async history() {
      const [data] = await Promise.all([request('coach/history'), inkReady]);
      signal.throwIfAborted();
      return restoreLinks(data?.turns ?? []);
    },
    pinned: threads.pinned,
    async pin(id) {
      if (busy || scope) throw new Error('请稍候再试。');
      busy = true;
      controls();
      try {
        const saved = threads.pinned(id);
        if (saved) locateThread(saved);
        else await threads.pin(id);
        if (matchMedia('(max-width: 700px)').matches && !$('.reader-sidebar').hidden) $('.leaf-notes').click();
      } finally {
        busy = false;
        if (!signal.aborted) controls();
      }
    },
    async coach(text, preview, onStep, branch) {
      const page = preview?.page ?? book.page;
      if (busy || !page) throw new Error('请等页面或上一组旁批加载完成。');
      if (scope?.tooLong) throw new Error('选段超过 600 字，请缩短后重新划选。');
      if (scope && !branch && scope.page !== page) {
        book.reader.show(scope.page);
        throw new Error('已回到选段所在页，核对后再提交。');
      }
      busy = true;
      controls();
      try {
        const body = branch ? { text, branch } : preview ? { confirm: preview.token } : { text, selection: scope?.text, thread_id: scope?.thread?.id };
        if (!preview && !scope && !branch) {
          if (!memory.hidden && memory.value !== 'off') body.memory_id = Number(memory.value);
          if (searchBook) body.book = true;
          else if (book.heading) body.view = book.focus;
        }
        const data = await request(`pages/${page}/coach`, { method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'application/x-ndjson' },
          body: JSON.stringify(body) }, onStep);
        signal.throwIfAborted();
        searchBook = false;
        if (data?.confirm) data.preview = { token: data.confirm, page };
        if (data?.thread && scope) {
          const previous = scope.thread?.count ?? 0;
          scope.thread = data.thread;
          threads.saved(scope.thread);
          if (data.thread.count !== previous + 1) {
            const replay = await request(`threads/${data.thread.id}`).catch(() => null);
            signal.throwIfAborted();
            if (replay?.turns) data.replay = restoreLinks(replay.turns);
          }
        }
        if (data?.batches?.length) {
          sample = null;
          visible = true;
          batches.push(...data.batches);
          if (!data.thread) setScope(null);
          refresh(true);
          if (preview || page === book.page) this.focus(data.batches[0]);
        }
        return data;
      } finally {
        busy = false;
        if (!signal.aborted) controls();
      }
    },
    command(instruction) {
      if (!book.page || busy || instruction.length > input.maxLength) return false;
      if (instruction) setScope(null);
      open(instruction);
      if (instruction) submit(false);
      return true;
    },
    get hasNotes() { return visible && all().some(b => b.marks.some(m => m.note)); },
  };
}
