import { colours, pinPage, unfoldPaper } from './sticky-notes.js';
import './pdf-threads.css';

const colourOf = thread => ((thread.message_id ?? thread.id) - 1) % colours.length;
const identify = note => note.message_id ? { ...note, id: `m${note.message_id}` } : note;
export const threadURL = note => note.message_id ? `pins/${note.message_id}` : `threads/${note.id}`;
const paper = thread => colours[colourOf(thread)][1];

export function setupThreads(leaf, book, request, { open, close, locate, busy, setBusy, quoteDrag }) {
  const { signal } = book.abort;
  const $ = selector => leaf.querySelector(selector);
  const list = $('.thread-list'), pads = $('.sticky-pads'), head = $('.thread-head');
  const coach = $('#reader-coach'), home = coach.nextElementSibling, stage = $('.pdf-stage');
  const pinFor = note => note && $(`.thread-pin[data-thread="${note.id}"]`);
  let notes = [], active, filter = -1, floating;

  // PDF.js replaces page children on zoom. Rebuild only the small markers,
  // never put a live conversation or its editor inside the page cache.
  function paint(page) {
    page.querySelectorAll('.thread-pin,.thread-line').forEach(el => el.remove());
    const threads = notes.filter(t => pinPage(t) === +page.dataset.pageNumber)
      .sort((a, b) => a.rects[0][1] - b.rects[0][1]);
    const marginCount = threads.filter(t => !t.placement).length;
    const bottomEdge = page.clientHeight - 30;
    const spacing = Math.min(32, bottomEdge / Math.max(1, marginCount - 1));
    let next = 0, remaining = marginCount;
    for (const thread of threads) {
      const colour = paper(thread);
      const pin = document.createElement('button');
      pin.type = 'button';
      pin.className = 'thread-pin';
      pin.dataset.thread = thread.id;
      pin.style.setProperty('--sticky-paper', colour);
      if (thread.placement) {
        const { x, y } = thread.placement;
        pin.classList.add('placed');
        pin.style.left = `clamp(3px, calc(${100*x}% - 14px), 100% - 31px)`;
        pin.style.top = `clamp(3px, calc(${100*y}% - 14px), 100% - 31px)`;
      } else {
        for (const [x, , right, bottom] of thread.rects) {
          const line = document.createElement('span');
          line.className = 'thread-line';
          Object.assign(line.style, { left: `${100*x}%`, width: `${100*(right-x)}%`, top: `${100*bottom}%`, background: colour });
          page.append(line);
        }
        const y = Math.max(next, thread.rects[0][1] * page.clientHeight);
        remaining--;
        const top = Math.min(y, bottomEdge - spacing * remaining);
        pin.style.top = `${top}px`;
        next = top + spacing;
      }
      pin.title = thread.message_id ? `${thread.title} · 书上问答` : `${thread.title} · ${thread.count} 轮`;
      pin.setAttribute('aria-label', `展开问答便签：${pin.title}`);
      pin.setAttribute('aria-expanded', String(!!floating && active?.id === thread.id));
      pin.title += ' · 拖到左栏引用';
      quoteDrag.bind(pin, {
        colour, page: thread.page, top: thread.rects[0][1], title: thread.title, snippet: thread.selection,
        ref: thread.message_id ? { message_id: thread.message_id } : { thread_id: thread.id },
      }, () => {
        if (busy()) return;
        if (floating && active?.id === thread.id) close();
        else open(thread, pin);
      });
      page.append(pin);
    }
    if (active && pinPage(active) === +page.dataset.pageNumber) position();
  }

  // The same conversation can be opened in the index or beside its PDF pin.
  // Moving the pane keeps one composer, citation handler and submission path.
  function position(event) {
    if (!floating) return;
    const rect = pinFor(active)?.getBoundingClientRect() ?? floating.range?.getBoundingClientRect();
    const bounds = stage.getBoundingClientRect();
    if (event?.type === 'scroll' && !busy() && !coach.querySelector('textarea').value.trim() &&
        (rect?.bottom < bounds.top || rect?.top > bounds.bottom || (!rect?.width && (active ? pinPage(active) : floating.page) !== book.page))) {
      close();
      return;
    }
    if (!rect?.width) return;
    const right = rect.right - bounds.left, top = rect.top - bounds.top;
    const below = rect.bottom - bounds.top + 8;
    const space = Math.max(bounds.height - below, top - 8) - 8;
    // Prefer the free side of the selected line. On short screens prioritise
    // a usable conversation and reachable input over keeping the line clear.
    coach.style.maxHeight = space >= 340 ? `${Math.floor(space)}px` : '';
    const width = coach.offsetWidth, height = coach.offsetHeight;
    const y = below + height <= bounds.height ? below : top >= height + 8 ? top - height - 8 : top - 16;
    const left = rect.left - bounds.left;
    const x = !active ? right - width : left < width + 9 && right + width + 18 <= bounds.width
      ? right + 9 : left - width - 9;
    coach.style.left = `${Math.max(8, Math.min(x, bounds.width - width - 10))}px`;
    coach.style.top = `${Math.max(8, Math.min(y, bounds.height - height - 8))}px`;
  }
  const resize = new ResizeObserver(position);
  resize.observe(stage);
  resize.observe(coach);
  const scroll = $('.pdf-scroll');
  scroll.addEventListener('scroll', position, { signal });
  scroll.addEventListener('pointerdown', event => {
    if (floating && !busy() && !event.target.closest('.thread-pin') && !coach.querySelector('textarea').value.trim()) close();
  }, { signal });
  function dock() {
    if (!floating) return;
    pinFor(active)?.setAttribute('aria-expanded', 'false');
    floating = null;
    coach.hidden = true;
    coach.classList.remove('thread-sheet');
    coach.style.left = coach.style.top = coach.style.maxHeight = '';
    home.before(coach);
  }
  function float(scope, origin) {
    floating = scope;
    coach.classList.add('thread-sheet');
    stage.append(coach);
    coach.hidden = false;
    pinFor(active)?.setAttribute('aria-expanded', 'true');
    position();
    unfoldPaper(origin, coach);
  }
  function select(thread) {
    active = thread;
    head.hidden = !thread;
    coach.classList.toggle('has-thread', !!thread);
    coach.style.setProperty('--sticky-paper', thread ? paper(thread) : colours[0][1]);
    coach.querySelector('.coach-context').title = thread?.message_id ? '追问只沿当前路径，引用来自原回答' : thread ? '追问只附这张便签最近 4 轮对话' : '';
    $('.thread-delete').textContent = thread?.message_id ? '取下' : '删除';
    $('.thread-delete').setAttribute('aria-label', thread?.message_id ? '取下问答便签' : '删除对话便签');
    if (thread) coach.querySelector('textarea').placeholder = '继续追问这段原文…';
  }
  function renderList() {
    list.replaceChildren();
    if (!notes.some(t => colourOf(t) === filter)) filter = -1;
    for (const [index, button] of [...pads.children].entries()) {
      const count = notes.filter(t => colourOf(t) === index).length;
      button.disabled = !count;
      button.title = `${colours[index][0]} · ${count} 张${count ? '（再点取消筛选）' : ''}`;
      button.setAttribute('aria-pressed', String(filter === index));
    }
    if (!notes.length) list.textContent = '划选原文提问，或把「留在书上」拖到书页。';
    const term = $('#reader-search input').value.trim().toLocaleLowerCase();
    for (const note of notes) {
      if (filter !== -1 && colourOf(note) !== filter) continue;
      const row = document.createElement('button');
      row.type = 'button';
      row.style.setProperty('--sticky-paper', paper(note));
      const meta = document.createElement('small');
      meta.textContent = `第 ${pinPage(note)} 页 · ${note.message_id ? '书上问答' : `${note.count} 轮`}`;
      row.append(meta, note.title);
      row.hidden = !row.textContent.toLocaleLowerCase().includes(term);
      row.onclick = () => open(note);
      list.append(row);
    }
  }
  pads.replaceChildren(...colours.map(([label, colour], i) => {
    const button = document.createElement('button');
    button.type = 'button';
    button.setAttribute('aria-label', `筛选${label}问答便签`);
    button.style.setProperty('--sticky-paper', colour);
    button.onclick = () => { filter = filter === i ? -1 : i; renderList(); };
    return button;
  }));
  function refresh() {
    renderList();
    coach.dispatchEvent(new Event('desk:pins'));
    for (const page of leaf.querySelectorAll('.pdfViewer .page:has(canvas)')) paint(page);
  }
  function controls() {
    for (const btn of head.children) btn.disabled = busy();
  }
  $('.thread-close').addEventListener('click', () => {
    const target = pinFor(active);
    close();
    target?.focus({ preventScroll: true });
  }, { signal });
  $('.thread-locate').addEventListener('click', () => locate(active), { signal });
  $('.thread-delete').addEventListener('click', async () => {
    if (!active || busy() || !confirm(active.message_id ? '从书上取下？原回答和追问仍保留在普通对话中。' : '删除这张便签和全部问答？已写入的旁批会保留。')) return;
    const id = active.id;
    setBusy(true);
    try {
      await request(threadURL(active), { method: 'DELETE' });
      signal.throwIfAborted();
      notes = notes.filter(t => t.id !== id);
      if (active?.id === id) close();
      refresh();
    } catch (error) {
      if (!signal.aborted) $('.coach-status').textContent = `删除失败：${error.message}`;
    } finally {
      if (!signal.aborted) setBusy(false);
    }
  }, { signal });
  signal.addEventListener('abort', () => {
    resize.disconnect();
    dock();
    select(null);
    pads.replaceChildren();
    list.replaceChildren();
  }, { once: true });
  renderList();
  request('threads').then(data => {
    if (signal.aborted) return;
    notes.push(...(data?.threads ?? []).map(identify).filter(t => !notes.some(n => n.id === t.id)));
    refresh();
  }).catch(() => {
    if (!signal.aborted && !notes.length) list.textContent = '问答便签未能加载，请重新打开教材。';
  });
  return {
    select, paint, controls, dock, float,
    get floating() { return !!floating; },
    pinned: id => notes.find(t => t.message_id === id),
    async pin(id, placement) {
      const options = { method: 'PUT' };
      if (placement) {
        options.headers = { 'Content-Type': 'application/json' };
        options.body = JSON.stringify(placement);
      }
      const { thread } = await request(`pins/${id}`, options);
      signal.throwIfAborted();
      const note = identify(thread);
      notes = [note, ...notes.filter(t => t.id !== note.id)];
      refresh();
      if (!placement || !note.placement) locate(note);
      else pinFor(note)?.classList.add('just-placed');
    },
    find: (page, text) => notes.find(t => !t.message_id && t.page === page && t.selection.replace(/\s/g, '') === text.replace(/\s/g, '')),
    saved(thread) {
      notes = [thread, ...notes.filter(t => t.id !== thread.id)];
      select(thread);
      refresh();
    },
  };
}
