import { writingStore } from './writing-store.js';
import './pdf-writing.css';

const svg = name => document.createElementNS('http://www.w3.org/2000/svg', name);
const round = n => Math.round(n * 10) / 10;

function strokePath({ d, color, width }) {
  const path = svg('path');
  path.setAttribute('stroke', color);
  path.setAttribute('stroke-width', width);
  path.setAttribute('d', d);
  return path;
}

// Keep the live tip on the pointer, smoothing between successive sample midpoints.
function penStroke(layer, color, width, x, y) {
  const stroke = { color, width, d: `M${x} ${y}l0 0` };
  const path = strokePath(stroke);
  layer.append(path);
  let curve = `M${x} ${y}`;
  return {
    stroke,
    move(a, b) {
      if (Math.hypot(a - x, b - y) < .5) return;
      curve += `Q${x} ${y} ${round((x+a)/2)} ${round((y+b)/2)}`;
      x = a;
      y = b;
      stroke.d = curve + `L${x} ${y}`;
      path.setAttribute('d', stroke.d);
    },
  };
}

export function setupWriting(leaf, book, fingerprint) {
  const { signal } = book.abort;
  const $ = selector => leaf.querySelector(selector);
  const scroll = $('.pdf-scroll'), toggle = $('.pen-toggle'), tray = $('.pen-tray');
  const undo = $('.pen-undo'), redo = $('.pen-redo'), erase = $('.pen-erase'), status = $('.pen-status');
  const store = writingStore(book.url + '/' + fingerprint, signal);
  const sheets = new Map(), past = [], future = [];
  const hit = document.createElement('canvas').getContext('2d');
  hit.lineCap = hit.lineJoin = 'round';
  const paths = new WeakMap();
  let color = '#245cc5', width = 2.7, erasing = false, gesture, timer;
  const listen = (el, name, fn) => el.addEventListener(name, fn, { signal });

  function notice(message, failed = false) {
    if (signal.aborted || status.classList.contains('failed')) return;
    clearTimeout(timer);
    status.textContent = message;
    status.classList.toggle('failed', failed);
    if (!failed) timer = setTimeout(() => { status.textContent = ''; }, 1800);
  }
  function controls() {
    leaf.classList.toggle('is-erasing', erasing && !tray.hidden);
    undo.disabled = !past.length;
    redo.disabled = !future.length;
    erase.setAttribute('aria-pressed', erasing);
    for (const b of tray.querySelectorAll('[data-pen]')) {
      b.style.setProperty('--swatch', b.dataset.pen);
      b.setAttribute('aria-pressed', !erasing && color === b.dataset.pen);
    }
    for (const b of tray.querySelectorAll('[data-weight]')) {
      b.style.setProperty('--size', `${+b.dataset.weight * 2.7}px`);
      b.setAttribute('aria-pressed', !erasing && width === +b.dataset.weight);
    }
  }
  function mode(enabled) {
    finish();
    tray.hidden = !enabled;
    erasing = false;
    toggle.setAttribute('aria-pressed', enabled);
    toggle.querySelector('span').textContent = enabled ? '完成' : '手写';
    toggle.title = enabled ? '退出手写 (Esc)' : '在 PDF 上手写';
    leaf.classList.toggle('is-writing', enabled);
    if (enabled) {
      if (matchMedia('(max-width: 700px)').matches && !$('.reader-sidebar').hidden) $('.leaf-notes').click();
      getSelection().removeAllRanges();
      $('.ink-selection').hidden = true;
      notice('直接在纸上书写 · 自动保存在此浏览器');
    } else notice('');
    controls();
  }
  listen(toggle, 'click', () => mode(tray.hidden));
  listen(tray, 'click', event => {
    const button = event.target.closest('button');
    if (!button || gesture) return;
    if (button === undo) return replay(past, future);
    if (button === redo) return replay(future, past);
    erasing = button === erase && !erasing;
    color = button.dataset.pen || color;
    width = +button.dataset.weight || width;
    controls();
  });
  listen(leaf, 'keydown', e => {
    if (tray.hidden || e.defaultPrevented || e.target.closest('textarea,input,select,[contenteditable]')) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      mode(false);
      toggle.focus();
    } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'z') {
      e.preventDefault();
      (e.shiftKey ? redo : undo).click();
    }
  });

  function redraw(sheet) {
    sheet.layer.replaceChildren(...sheet.strokes.map(strokePath));
  }
  function save(sheet) {
    controls();
    if (sheet.temporary) return;
    store(sheet.page, sheet.strokes).catch(() => notice('手写未能保存，请检查浏览器存储空间', true));
  }
  function replay(from, to) {
    const { sheet, strokes, top } = from.pop();
    to.push({ sheet, strokes: sheet.strokes, top });
    sheet.strokes = strokes;
    redraw(sheet);
    save(sheet);
    const box = sheet.layer.getBoundingClientRect(), view = scroll.getBoundingClientRect();
    const y = box.top + top * box.height;
    if (!box.height || y < view.top || y > view.bottom) book.reader.show(sheet.page, top);
  }
  function finish(e) {
    if (!gesture || (e && e.pointerId !== gesture.id)) return;
    const { sheet, before, top } = gesture;
    gesture = null;
    if (sheet.strokes.length === before.length) return;
    past.push({ sheet, strokes: before, top });
    if (past.length > 80) past.shift();
    future.length = 0;
    save(sheet);
  }

  // A stroke is erased as a unit. Hit-test in page units, with a screen-sized eraser.
  function rub(sheet, x, y, radius) {
    sheet.strokes = sheet.strokes.filter(stroke => {
      if (!paths.has(stroke)) paths.set(stroke, new Path2D(stroke.d));
      hit.lineWidth = stroke.width + 2 * radius;
      if (!hit.isPointInStroke(paths.get(stroke), x, y)) return true;
      gesture.nodes.get(stroke)?.remove();
      return false;
    });
  }
  function sample(e) {
    const { sheet, pen, scale, rect } = gesture;
    const x = round((e.clientX - rect.left) * scale), y = round((e.clientY - rect.top) * scale);
    if (pen) return pen.move(x, y);
    const radius = 8 * scale;
    const dx = x - gesture.x, dy = y - gesture.y;
    const count = Math.max(1, Math.ceil(Math.hypot(dx, dy) / radius));
    for (let i = 1; i <= count; i++) rub(sheet, gesture.x + dx*i/count, gesture.y + dy*i/count, radius);
    gesture.x = x;
    gesture.y = y;
  }
  listen(scroll, 'pointerdown', e => {
    const layer = e.target.closest('.writing-layer');
    if (tray.hidden || !layer || gesture || !e.isPrimary || e.button !== 0) return;
    e.preventDefault();
    scroll.focus({ preventScroll: true });
    scroll.setPointerCapture(e.pointerId);
    const sheet = sheets.get(+layer.parentElement.dataset.pageNumber);
    const rect = layer.getBoundingClientRect(), scale = 1000 / rect.width;
    const x = round((e.clientX - rect.left) * scale), y = round((e.clientY - rect.top) * scale);
    gesture = { id: e.pointerId, sheet, before: sheet.strokes, top: y / (rect.height * scale), rect, scale, x, y };
    if (erasing) {
      gesture.nodes = new Map(sheet.strokes.map((s, i) => [s, layer.children[i]]));
      sample(e);
    } else {
      gesture.pen = penStroke(layer, color, width, x, y);
      sheet.strokes = [...sheet.strokes, gesture.pen.stroke];
    }
  });
  listen(scroll, 'pointermove', e => {
    if (e.pointerId !== gesture?.id) return;
    for (const point of e.getCoalescedEvents?.() ?? []) sample(point);
    sample(e);
  });
  listen(scroll, 'pointerup', e => {
    if (e.pointerId === gesture?.id) sample(e);
    finish(e);
  });
  listen(scroll, 'pointercancel', finish);
  listen(scroll, 'lostpointercapture', finish);
  listen(scroll, 'scroll', () => finish());
  listen(window, 'blur', () => finish());
  listen(window, 'pagehide', () => finish());
  signal.addEventListener('abort', () => {
    clearTimeout(timer);
    status.textContent = '';
    status.classList.remove('failed');
    toggle.disabled = true;
    mode(false);
  }, { once: true });

  // PDF.js can recycle a page's DOM on zoom or when it leaves the render cache.
  return async function mount(surface, page, viewport) {
    if (!sheets.has(page)) {
      const sheet = { page, layer: svg('svg') };
      sheet.layer.classList.add('writing-layer');
      sheet.layer.setAttribute('aria-hidden', 'true');
      sheet.layer.setAttribute('viewBox', `0 0 1000 ${1000 * viewport.height / viewport.width}`);
      sheet.layer.setAttribute('preserveAspectRatio', 'none');
      sheets.set(page, sheet);
      try { sheet.strokes = await store(page) ?? []; }
      catch {
        sheet.strokes = [];
        notice('无法读取手写记录，本次笔迹仅临时显示', true);
        sheet.temporary = true;
      }
      redraw(sheet);
    }
    const sheet = sheets.get(page);
    if (signal.aborted || !sheet.strokes) return;
    if (sheet.layer.parentNode !== surface) surface.append(sheet.layer);
    toggle.disabled = false;
  };
}
