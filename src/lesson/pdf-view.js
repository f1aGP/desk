import { AnnotationEditorType, AnnotationMode, getDocument, GlobalWorkerOptions } from 'pdfjs-dist';
import worker from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
import { setupWriting } from './pdf-writing.js';
import './pdf-view.css';

GlobalWorkerOptions.workerSrc = worker;

// PDF.js owns the page cache, rendering queue, text selection and search. Keep
// one viewer per open book so folding the paper doesn't throw that work away.
export async function loadPDF(book, leaf, { rendered, changed, navigate, coverReady }) {
  const { signal } = book.abort;
  const container = leaf.querySelector('.pdf-scroll');
  const pages = container.querySelector('.pdfViewer');
  const assets = `${import.meta.env.BASE_URL}pdf-assets/`;
  book.loading = getDocument({ url: `${book.url}/file`, cMapUrl: `${assets}cmaps/`, cMapPacked: true,
    standardFontDataUrl: `${assets}standard_fonts/`, wasmUrl: `${assets}wasm/`,
    iccUrl: `${assets}iccs/`, isEvalSupported: false });
  const position = fetch(`${book.url}/position`, { signal: AbortSignal.any([signal, AbortSignal.timeout(2500)]) })
    .then(r => r.ok ? r.json() : null).catch(() => null);
  // The viewer component resolves pdfjsLib at module evaluation time.
  const [{ PDFViewer, EventBus, PDFLinkService, PDFFindController, FindState, SpreadMode }, pdf, saved] = await Promise.all([
    import('pdfjs-dist/web/pdf_viewer.mjs'), book.loading.promise, position,
  ]);
  if (signal.aborted) return;
  const mountWriting = setupWriting(leaf, book, pdf.fingerprints.join(':'));
  const eventBus = new EventBus();
  const linkService = new PDFLinkService({ eventBus, ignoreDestinationZoom: true });
  const findController = new PDFFindController({ linkService, eventBus });
  const viewer = new PDFViewer({ container, viewer: pages, eventBus, linkService, findController,
    abortSignal: signal, annotationEditorMode: AnnotationEditorType.DISABLE, annotationMode: AnnotationMode.DISABLE,
    enableAutoLinking: false, maxCanvasPixels: 8e6, maxCanvasDim: 8192, capCanvasAreaFactor: -1 });
  linkService.setViewer(viewer);
  linkService.setDocument(pdf);
  const fitWidth = leaf.querySelector('.pdf-fit');
  const fitWhole = leaf.querySelector('.pdf-whole');
  const doubles = leaf.querySelector('.pdf-spread');
  const matches = leaf.querySelector('.pdf-find output');
  let fit = 'width', double = false, ready = false, query = '';
  const pageView = n => viewer.getPageView(n - 1);
  const on = (name, fn) => eventBus.on(name, fn, { signal });
  const listen = (el, name, fn) => el.addEventListener(name, fn, { signal });
  const current = () => viewer.currentPageNumber;
  const positionTracker = trackPosition(book, container, viewer, saved);
  function change(page) {
    book.page = page;
    changed(page, pdf.numPages, double);
    positionTracker.capture();
  }
  function show(n, top) {
    if (!ready || !Number.isSafeInteger(n) || n < 1 || n > pdf.numPages) return;
    viewer.currentPageNumber = n;
    if (book.page !== n) change(n);
    if (Number.isFinite(top)) {
      const sheet = pageView(n).div;
      container.scrollTop = sheet.offsetTop + Math.max(0, top * sheet.clientHeight - 56);
    }
    updateHeading();
  }
  // The focus point, not the first heading on the page, disambiguates
  // sections which start part-way down a shared page.
  function updateHeading() {
    if (!book.page || !book.headings?.length) return;
    const sheet = pageView(book.page)?.div;
    if (!sheet?.clientHeight) return;
    book.focus = Math.max(0, Math.min(1, (container.scrollTop + container.clientHeight * .3 - sheet.offsetTop) / sheet.clientHeight));
    const heading = book.headings.findLast(h => h.page < book.page || (h.page === book.page && h.top <= book.focus));
    if (heading === book.heading) return;
    book.heading?.button?.removeAttribute('aria-current');
    book.heading = heading;
    heading?.button?.setAttribute('aria-current', 'location');
    book.ink.pageChanged();
  }
  on('updateviewarea', updateHeading);
  function layout() {
    if (!ready || !container.clientWidth) return;
    const points = book.ink.showPoints;
    const size = points ? Math.min(356, Math.max(236, container.clientWidth * .30))
      : Math.min(240, Math.max(188, container.clientWidth * .21));
    const gutter = !double && container.clientWidth >= 680 && book.ink.hasNotes ? Math.round(size) : 0;
    pages.style.setProperty('--ink-gutter', `${points ? 0 : gutter}px`);
    pages.style.setProperty('--point-gutter', `${points ? gutter : 0}px`);
    if (!fit) return;
    const page = pageView(current());
    const width = (container.clientWidth - gutter - (double ? 40 : 20)) / (double ? 2 : 1);
    const ratio = fit === 'whole' ? Math.min(width / page.width, (container.clientHeight - 22) / page.height) : width / page.width;
    viewer.currentScale = Math.max(.1, Math.min(5, ratio * page.scale));
    container.scrollLeft = 0;
  }
  function zoom(step, origin) {
    if (!ready) return;
    fit = null;
    const scale = Math.max(.2, Math.min(5, viewer.currentScale * step));
    viewer.updateScale({ scaleFactor: scale / viewer.currentScale, origin, drawingDelay: 110 });
  }
  for (const button of leaf.querySelectorAll('[data-zoom]')) listen(button, 'click', () => zoom(1.2 ** Number(button.dataset.zoom)));
  listen(fitWidth, 'click', () => { fit = 'width'; layout(); });
  listen(fitWhole, 'click', () => { fit = 'whole'; layout(); });
  listen(doubles, 'click', () => {
    if (!ready) return;
    const page = book.page;
    const sheet = pageView(page).div;
    const offset = Math.max(0, (container.scrollTop - sheet.offsetTop) / sheet.clientHeight);
    double = !double;
    doubles.setAttribute('aria-pressed', String(double));
    doubles.textContent = double ? '单页' : '双页';
    viewer.spreadMode = double ? SpreadMode.ODD : SpreadMode.NONE;
    fit = 'width';
    layout();
    show(page);
    book.ink.paint();
    container.scrollTop = sheet.offsetTop + sheet.clientHeight * offset;
    change(page);
  });
  container.addEventListener('wheel', event => {
    if (!event.ctrlKey && !event.metaKey) return;
    event.preventDefault();
    zoom(Math.exp(-Math.sign(event.deltaY) * Math.min(.16, Math.abs(event.deltaY) / 100)), [event.clientX, event.clientY]);
  }, { passive: false, signal });
  listen(leaf, 'keydown', event => {
    if (!(event.metaKey || event.ctrlKey) || !['+', '-', '=', '0'].includes(event.key)) return;
    event.preventDefault();
    if (event.key === '0') fitWidth.click();
    else zoom(event.key === '-' ? 1 / 1.2 : 1.2);
  });
  on('scalechanging', ({ scale }) => { fitWidth.textContent = `${Math.round(scale * 100)}%`; });
  on('pagechanging', ({ pageNumber }) => {
    if (!double || Math.ceil(pageNumber / 2) !== Math.ceil(book.page / 2)) change(pageNumber);
  });
  listen(container, 'pointerdown', event => {
    const surface = event.target.closest('.page');
    if (double && surface) change(+surface.dataset.pageNumber);
  });
  on('pagerendered', ({ source, pageNumber, isDetailView, error }) => {
    if (isDetailView || error || !source.canvas) return;
    source.canvas.setAttribute('aria-label', `PDF 第 ${pageNumber} 页`);
    if (pageNumber === 1) coverReady(source.canvas);
    rendered(source.div, pageNumber);
    void mountWriting(source.div, pageNumber, source.viewport);
  });
  const showCount = ({ matchesCount, state }) => {
    if (!query) return;
    matches.textContent = state === FindState.PENDING ? '正在查找…' : `${matchesCount.current} / ${matchesCount.total}`;
  };
  on('updatefindmatchescount', showCount);
  on('updatefindcontrolstate', showCount);
  function find(text, direction) {
    if (!ready || (!query && !text)) return;
    query = text;
    if (!text) {
      matches.textContent = '';
      eventBus.dispatch('findbarclose', { source: viewer });
      return;
    }
    eventBus.dispatch('find', { source: viewer, query, type: direction ? 'again' : '', highlightAll: true,
      caseSensitive: false, entireWord: false, findPrevious: direction < 0, matchDiacritics: false });
  }
  const resize = new ResizeObserver(() => { layout(); viewer.update(); book.ink.paint(); });
  book.reader = {
    show, layout, find,
    step(direction) { show(double ? current() - (current() - 1) % 2 + 2 * direction : current() + direction); },
    close() {
      if (ready) positionTracker.save();
      resize.disconnect();
      viewer.setDocument(null);
      linkService.setDocument(null);
      doubles.textContent = '双页';
      doubles.setAttribute('aria-pressed', 'false');
      matches.textContent = '';
      container.scrollTo(0, 0);
    },
  };
  on('pagesinit', () => {
    ready = true;
    const page = Number.isInteger(saved?.locator) && saved.locator <= pdf.numPages && saved.locator >= 1 ? saved.locator : 1;
    change(page);
    layout();
    show(page);
    const offset = Number(saved?.source_anchor?.split('y:')[1]);
    if (offset > 0 && offset < 1) container.scrollTop += pageView(page).div.clientHeight * offset;
    positionTracker.capture();
    if (page > 1) void renderCover(pdf, coverReady, signal);
    resize.observe(container);
    void buildIndex(pdf, leaf.querySelector('#notebook-index'), linkService, navigate, book, updateHeading);
  });
  viewer.setDocument(pdf);
  await viewer.firstPagePromise;
}

// On resume PDF.js may never mount the first page. Render only a thumbnail.
async function renderCover(pdf, ready, signal) {
  try {
    const first = await pdf.getPage(1);
    if (signal.aborted) return;
    const canvas = document.createElement('canvas');
    const viewport = first.getViewport({ scale: 100 / first.getViewport({ scale: 1 }).width });
    canvas.width = viewport.width;
    canvas.height = Math.min(300, viewport.height);
    await first.render({ canvas, viewport }).promise;
    if (!signal.aborted) ready(canvas);
  } catch { /* A missing cover must not block reading. */ }
}

function trackPosition(book, container, viewer, saved) {
  const { signal } = book.abort;
  let timer, pending;
  let last = JSON.stringify({ locator: saved?.locator ?? 1, source_anchor: saved?.source_anchor || 'y:0.00000' });
  function capture() {
    const locator = book.page;
    if (!locator || !container.clientHeight || !viewer.pagesCount) return;
    const page = viewer.getPageView(locator - 1).div;
    if (!page?.clientHeight) return;
    const y = Math.max(0, Math.min(.99999, (container.scrollTop - page.offsetTop) / page.clientHeight));
    pending = JSON.stringify({ locator, source_anchor: `y:${y.toFixed(5)}` });
    clearTimeout(timer);
    timer = setTimeout(save, 400);
  }
  function save(event) {
    clearTimeout(timer);
    if (!pending || pending === last) return;
    const body = last = pending;
    fetch(`${book.url}/position`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body, keepalive: event?.type === 'pagehide' })
      .then(r => { if (!r.ok && last === body) last = null; }).catch(() => { if (last === body) last = null; });
  }
  viewer.eventBus.on('updateviewarea', capture, { signal });
  window.addEventListener('pagehide', save, { signal });
  signal.addEventListener('abort', () => clearTimeout(timer), { once: true });
  return { capture, save };
}

async function buildIndex(pdf, nav, links, navigate, book, updateHeading) {
  const { signal } = book.abort;
  const structure = fetch(`${book.url}/outline`, { signal: AbortSignal.any([signal, AbortSignal.timeout(16000)]) })
    .then(r => r.ok ? r.json() : null).catch(() => null);
  const outline = await pdf.getOutline().catch(() => null);
  if (signal.aborted) return;
  const list = nav.querySelector('ol');
  nav.querySelector('h2').textContent = outline?.length ? '教材目录' : '页码索引';
  function add(title, depth, action) {
    const item = document.createElement('li');
    const button = document.createElement('button');
    button.textContent = title;
    button.style.paddingLeft = `${8 + Math.min(depth, 4) * 12}px`;
    button.onclick = action;
    item.append(button);
    list.append(item);
    return button;
  }
  function visit(entries, depth) {
    for (const entry of entries) {
      if (entry.dest) add(entry.title, depth, () => links.goToDestination(entry.dest));
      if (entry.items?.length) visit(entry.items, depth + 1);
    }
  }
  if (outline?.length) visit(outline, 0);
  const native = list.children.length > 0;
  if (!native) {
    const interval = pdf.numPages <= 50 ? 1 : Math.ceil(pdf.numPages / 40);
    for (let n = 1; n <= pdf.numPages; n += interval) add(`第 ${n} 页`, 0, () => navigate(n));
  }
  const data = await structure;
  if (signal.aborted || !Array.isArray(data?.headings)) return;
  book.headings = data.headings.filter(h => h.page > 0 && h.page <= pdf.numPages && h.top >= 0 && h.top <= 1);
  if (!book.headings.length) return;
  if (!native) {
    nav.querySelector('h2').textContent = `教材目录 · ${book.headings.filter(h => !h.section).length} 章`;
    list.replaceChildren();
    for (const h of book.headings) {
      const button = add(h.text, h.section ? 1 : 0, () => navigate(h.page, h.top));
      const n = document.createElement('small');
      n.textContent = h.page;
      button.className = h.section ? 'toc-section' : 'toc-chapter';
      button.append(n);
      h.button = button;
    }
  }
  updateHeading();
}
