import { setupInk } from './pdf-ink.js';

export function setupPDFReader(leaf, { enter, position, showPanel, coverReady }) {
  const loading = leaf.querySelector('.pdf-loading');
  let book;

  async function open(subject, material) {
    const view = book = { abort: new AbortController(),
      url: `/api/subjects/${encodeURIComponent(subject)}/materials/${material.id}` };
    enter(material);
    loading.textContent = '正在打开 PDF…';
    loading.hidden = false;
    view.ink = setupInk(leaf, view, open => showPanel(open ? 'ink' : 'annotations'));
    try {
      const { loadPDF } = await import('./pdf-view.js');
      if (view !== book) return;
      await loadPDF(view, leaf, {
        changed(page, total, double) {
          position(page, total, double);
          view.ink.pageChanged();
        },
        navigate(page, top) {
          view.reader.show(page, top);
          if (matchMedia('(max-width: 700px)').matches) showPanel('annotations', false);
        },
        coverReady,
        rendered(surface) {
          if (view !== book) return;
          loading.hidden = true;
          view.ink.paint(surface);
        },
      });
    } catch {
      if (book === view) loading.textContent = '无法打开这份 PDF，请返回收藏夹重试。';
    }
  }
  function close() {
    if (!book) return;
    book.reader?.close();
    book.abort.abort();
    book.loading?.destroy().catch(() => {});
    book = undefined;
    leaf.querySelector('#notebook-index h2').textContent = '目录';
  }
  return {
    open, close,
    get active() { return Boolean(book); },
    get page() { return book?.page; },
    show(n, top) { book?.reader?.show(n, top); },
    find(text, direction) { book?.reader?.find(text, direction); },
    step(direction) { book?.reader?.step(direction); },
    writeInk(text) { return book?.ink.command(text); },
    coach(...args) { return book?.ink.coach(...args); },
    pin(id, placement) { return book?.ink.pin(id, placement); },
    pinned(id) { return book?.ink.pinned(id); },
    openMemory(id) { book?.ink.openMemory(id); },
    history() { return book?.ink.history(); },
    focusInk(batch, mark) { book?.ink.focus(batch, mark); },
    focusSource(source) { book?.ink.focusSource(source); },
    dismissNote() { return book?.ink.dismissNote(); },
  };
}
