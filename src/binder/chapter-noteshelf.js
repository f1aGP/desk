import './chapter-noteshelf.css';
import courses from '../../catalog/courses.json';
import { showUpload } from '../desk/material-upload.js';
import { code } from './collections.js';
import { openBinder } from './chapter-binder.js';
import { animate, ease, pose, sheetAngle, sheetFade, sheetSettle } from '../vendor/binder-motion.js';

const shelf = document.querySelector('#chapter-noteshelf');
const board = shelf.querySelector('.binder');
const list = shelf.querySelector('ol.binder-sheets');
const empty = shelf.querySelector('.binder-empty');
const samples = shelf.querySelector('.binder-samples');
const total = shelf.querySelector('.binder-total');
const index = shelf.querySelector('.binder-index');
const controls = shelf.querySelector('.binder-controls');
const [previous, next] = controls.querySelectorAll('[data-step]');
const output = controls.querySelector('output');
const close = controls.querySelector('.binder-close');
const add = controls.querySelector('.binder-add');
const node = (tag, className = '', text = '') => Object.assign(document.createElement(tag), { className, textContent: text });
let current;

function renderPages(c, materials, message = '') {
  const { folder } = c;
  const demo = materials === null;
  const course = demo ? { ...folder, ...courses[folder.id] } : folder;
  const titles = demo ? course.chapters : materials.map(m => m.filename);
  c.first = 0;
  c.links = [];
  c.sheets = titles.map((name, i) => {
    const material = materials?.[i];
    const caption = demo ? `第 ${i + 1} 章` : 'PDF';
    const item = node('li', 'binder-sheet-slot');
    const button = node('button', 'binder-sheet');
    button.type = 'button';
    button.title = name;
    button.setAttribute('aria-label', demo ? `${caption} ${name}` : `打开 ${name}`);
    button.setAttribute('aria-haspopup', 'dialog');
    const title = name.replace(/\.pdf$/i, '');
    const size = material?.size_bytes;
    const info = size ? `PDF   ·   ${size < 1048576 ? `${Math.ceil(size / 1024)} KB` : `${(size / 1048576).toFixed(1)} MB`}` : caption;
    button.append(node('span', 'sheet-code', `${folder.number} · ${code(i)}`),
      node('span', 'sheet-mark', code(i)), node('span', 'sheet-title', title),
      node('span', 'sheet-caption', info), node('span', 'sheet-foot', title));
    const link = node('button');
    link.append(node('span', 'index-code', code(i)), node('span', 'index-title', name));
    link.type = 'button';
    link.title = name;
    if (demo) {
      button.onclick = () => { if (!c.busy) openBinder(course, button, i); };
      link.onclick = () => turnTo(i);
    } else {
      link.setAttribute('aria-haspopup', 'dialog');
      button.onclick = link.onclick = event => {
        if (c.busy) return;
        c.first = i;
        paintSheets(c, i);
        syncPages(c);
        openBinder({ ...folder, title: name, material }, event.currentTarget);
      };
    }
    c.links.push(link);
    item.append(button);
    return item;
  });
  shelf.querySelector('h1').textContent = course.title;
  total.replaceChildren();
  if (message) total.textContent = message;
  else total.append(demo ? '示例讲义 · ' : '', node('b', '', titles.length), demo ? ' 章' : ' 份 PDF');
  list.replaceChildren(...c.sheets);
  index.replaceChildren(...c.links);
  empty.hidden = Boolean(titles.length);
  samples.hidden = empty.hidden || c.loading;
  if (c.loading) showPlaceholder('…', '正在读取…', '');
  else if (message) showPlaceholder('↻', '无法读取收藏夹', '重新加载', () => loadFolder(c));
  else if (!titles.length) showPlaceholder('＋', '还没有 PDF', '导入 PDF', () => showUpload(folder.id));
  paintSheets(c, 0);
  syncPages(c);
}

function showPlaceholder(mark, title, caption, action) {
  empty.querySelector('.sheet-mark').textContent = mark;
  empty.querySelector('.sheet-title').textContent = title;
  empty.querySelector('.sheet-caption').textContent = caption;
  const button = empty.querySelector('button');
  button.disabled = !action;
  button.onclick = action;
}

async function loadFolder(c) {
  c.loading = true;
  renderPages(c, [], '正在读取…');
  let files = [], message = '';
  try {
    const res = await fetch(`/api/subjects/${encodeURIComponent(c.folder.id)}/materials`, { signal: AbortSignal.timeout(5000) });
    if (!res.ok) throw new Error();
    const { materials } = await res.json();
    if (!Array.isArray(materials)) throw new Error();
    files = materials;
  } catch {
    message = '请检查后端服务';
  }
  if (c !== current) return;
  c.loading = false;
  renderPages(c, files, message);
}

export function openCollection(folder, trigger) {
  if (shelf.open) return;
  current = { folder, trigger };
  shelf.querySelector('.binder-spine span').textContent = folder.number;
  board.style.setProperty('--dye', folder.dye);
  void loadFolder(current);
  shelf.showModal();
  shelfEvent(folder.id);
  moveBinder(true);
}

add.onclick = () => showUpload(current.folder.id);
samples.onclick = () => renderPages(current, null);
document.addEventListener('desk:uploaded', event => {
  if (current?.folder.id === event.detail) void loadFolder(current);
});

function shelfEvent(id) {
  document.dispatchEvent(new CustomEvent('desk:binder', { detail: id }));
}

function paintSheets(c, first, settle = 1) {
  c.sheets.forEach((sheet, i) => {
    const place = i - first;
    const angle = sheetAngle(place) * (place < 0 ? 1 : sheetSettle(Math.floor(place), settle));
    sheet.style.setProperty('--angle', `${angle}rad`);
    sheet.style.opacity = sheetFade(place);
    sheet.style.zIndex = c.sheets.length - i;
    sheet.style.setProperty('--shade', Math.max(0, place) * .033);
  });
}

function syncPages(c) {
  const { first, sheets, links } = c;
  previous.disabled = first === 0;
  next.disabled = first >= sheets.length - 1;
  add.disabled = c.loading || c.busy;
  output.textContent = sheets.length ? `${code(first)} / ${sheets.length}` : '—';
  links.forEach((link, i) => {
    if (i === first) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  });
  const selected = links[first];
  if (selected && (selected.offsetTop < index.scrollTop || selected.offsetTop + selected.offsetHeight > index.scrollTop + index.clientHeight)) {
    index.scrollTop = selected.offsetTop;
  }
  sheets.forEach((sheet, i) => {
    sheet.hidden = i < first || i >= first + 9;
    sheet.firstElementChild.tabIndex = i === first ? 0 : -1;
  });
}

function moveBinder(opening) {
  const c = current;
  c.busy = board.inert = controls.hidden = true;
  const r = c.trigger.getBoundingClientRect(), d = shelf.getBoundingClientRect();
  const x = r.left + r.width / 2 - d.left - board.offsetLeft - board.offsetWidth * .475;
  const y = r.top + r.height / 2 - d.top - board.offsetTop - board.offsetHeight * .5;
  const height = board.offsetHeight, scale = r.height / height;
  animate(860, position => {
    const { take, turn, open, settle } = pose(opening ? position : 1 - position);
    const k = scale + (.8 - scale) * take + .2 * open;
    const lift = Math.sin(Math.PI * take) * height * .08;
    board.style.transform = `translate(${x * (1-take)}px,${y * (1-take) - lift}px) scale(${k}) rotateX(${.14 * turn}rad) rotateY(${.16 * turn}rad)`;
    board.style.setProperty('--face', turn);
    board.style.setProperty('--hinge', `${180 * (1 - open)}deg`);
    board.style.setProperty('--spine', 1 - turn);
    board.style.setProperty('--pages', ease(.21, .50, open));
    paintSheets(c, c.first, settle);
  }, () => {
    if (!opening) { shelf.close(); return; }
    c.busy = board.inert = controls.hidden = false;
    syncPages(c);
    close.focus({ preventScroll: true });
  });
}

function turnTo(target) {
  const c = current;
  if (!c || c.busy || target < 0 || target >= c.sheets.length || target === c.first) return;
  const focus = document.activeElement;
  c.busy = add.disabled = true;
  list.inert = true;
  shelf.dataset.turning = 'true';
  c.sheets.forEach((sheet, i) => { sheet.hidden = i < Math.min(c.first, target) || i >= Math.max(c.first, target) + 9; });
  animate(520, t => paintSheets(c, c.first + (target - c.first) * ease(0, 1, t)), () => {
    c.first = target;
    c.busy = list.inert = false;
    delete shelf.dataset.turning;
    syncPages(c);
    if (focus?.disabled || list.contains(focus)) c.sheets[target].firstElementChild.focus({ preventScroll: true });
  });
}

for (const button of [previous, next]) button.onclick = () => turnTo(current.first + Number(button.dataset.step));
function dismiss() { if (current && !current.busy) moveBinder(false); }
close.onclick = dismiss;
shelf.addEventListener('cancel', event => { event.preventDefault(); dismiss(); });
shelf.addEventListener('click', event => { if (event.target === shelf) dismiss(); });
shelf.addEventListener('keydown', event => {
  if (!current || !['ArrowLeft', 'ArrowRight'].includes(event.key)) return;
  event.preventDefault();
  turnTo(current.first + (event.key === 'ArrowRight' ? 1 : -1));
});
shelf.addEventListener('wheel', event => {
  if (!current || index.contains(event.target) || Math.abs(event.deltaY) < 5) return;
  event.preventDefault();
  turnTo(current.first + Math.sign(event.deltaY));
}, { passive: false });
shelf.addEventListener('close', () => {
  if (shelf.open) return;
  shelfEvent();
  current?.trigger.focus({ preventScroll: true });
  current = undefined;
});
document.querySelector('#binder-view').addEventListener('close', () => {
  if (shelf.open && current) shelfEvent(current.folder.id);
});
