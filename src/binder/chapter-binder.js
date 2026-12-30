import { showChapterDesk } from '../lesson/chapter-desk.js';
import { setupPDFReader } from '../lesson/pdf-reader.js';
import { setupReaderCoach } from '../lesson/reader-coach.js';
import { setupPaperWindow } from './paper-window.js';

const dialog = document.querySelector('#binder-view');
const paper = setupPaperWindow(dialog, document.querySelector('#chapter-noteshelf'), document.querySelector('#reader-paper-packet'));
const $ = selector => dialog.querySelector(selector);
const leaf = $('.chapter-leaf');
const spread = $('.chapter-spread');
const sidebar = $('.reader-sidebar');
const index = $('#notebook-index');
const journal = $('.journal-writing');
const contents = $('.leaf-contents');
const notes = $('.leaf-notes');
const search = $('.leaf-search');
const searchBox = $('#reader-search');
const query = searchBox.querySelector('input');
const pin = $('.leaf-pin');
const cover = $('.sidebar-book-mark img');
const previous = $('.turn-previous');
const next = $('.turn-next');
const jump = $('.pdf-jump');
const jumpPage = jump.querySelector('input');
const tabs = [...dialog.querySelectorAll('[data-panel]')];
let current;

function showPanel(name, open = true) {
  if (name === 'coach') {
    pdf.dismissNote();
    if ($('.thread-sheet')) return;
  }
  sidebar.hidden = !open;
  notes.setAttribute('aria-expanded', String(open));
  leaf.classList.toggle('sidebar-open', open);
  tabs.forEach(tab => tab.setAttribute('aria-pressed', String(tab.dataset.panel === name)));
  $('#reader-annotations').hidden = name === 'coach' || name === 'ink';
  const coach = $('.reader-sidebar #reader-coach');
  if (coach) coach.hidden = name !== 'coach';
  $('#pdf-ink-panel').hidden = name !== 'ink';
  const points = $('#pdf-ink-panel').classList.contains('is-points');
  $('.ink-open').setAttribute('aria-pressed', String(name === 'ink' && open && !points));
  $('.points-open').setAttribute('aria-pressed', String(name === 'ink' && open && points));
  $('.pdf-annotations').hidden = !pdf.active || name !== 'annotations';
  index.hidden = name !== 'toc';
  journal.hidden = name === 'toc';
  contents.setAttribute('aria-expanded', String(name === 'toc'));
  if (name === 'coach' || name === 'ink' || !open) setSearch(false);
}

const pdf = setupPDFReader(leaf, {
  enter(material) {
    $('.leaf-course').textContent = material.filename;
    $('.sidebar-book p').textContent = `收藏夹 ${current.course.number} · PDF`;
    $('.reader-position').value = $('.reader-footer-label').textContent = '';
    previous.hidden = next.hidden = true;
    jumpPage.value = '';
    jumpPage.removeAttribute('max');
    leaf.classList.add('is-pdf');
    $('.pdf-annotations').hidden = false;
    setSearchLabel('搜索 PDF 正文和批注');
    turnLabels(true);
  },
  position(page, total, double) {
    const first = double ? page - (page - 1) % 2 : page;
    const last = Math.min(first + Number(double), total);
    if (document.activeElement !== jumpPage) jumpPage.value = page;
    jumpPage.max = total;
    jump.querySelector('span').textContent = total;
    previous.hidden = first <= 1;
    next.hidden = last >= total;
    turnLabels(true, double);
    setPosition(first, total, last);
  },
  showPanel,
  coverReady(canvas) {
    const thumb = document.createElement('canvas');
    thumb.width = 70;
    thumb.height = Math.max(1, Math.round(70 * canvas.height / canvas.width));
    thumb.getContext('2d').drawImage(canvas, 0, 0, thumb.width, thumb.height);
    cover.src = thumb.toDataURL();
    cover.hidden = false;
  },
});

const showCoach = setupReaderCoach($('#reader-coach'), pdf);

export function openBinder(course, trigger, chapter = 0) {
  if (dialog.open) return;
  if (paper.folded) {
    if (current?.trigger === trigger || (course.material && current?.course.material?.id === course.material.id)) {
      current.trigger = trigger;
      paper.show(true);
      return;
    }
    paper.dropPacket();
    clearReader();
  }
  current = { course, trigger, chapter };
  paper.label(course.title);
  $('.reader-running-title').textContent = course.title;
  cover.parentElement.style.setProperty('--cover-dye', course.dye);
  $('.sidebar-book-mark span').textContent = course.title;
  $('.sidebar-book-info').open = false;
  $('.sidebar-book-info p').textContent = course.title;
  cover.hidden = true;
  cover.removeAttribute('src');
  setSearch(false);
  index.querySelector('ol').replaceChildren(...(course.chapters ?? []).map((title, i) => {
    const item = document.createElement('li');
    const button = document.createElement('button');
    button.type = 'button';
    button.textContent = title;
    button.onclick = () => setChapter(i, true);
    item.append(button);
    return item;
  }));
  showIndex(false);
  showPanel('annotations', !matchMedia('(max-width: 700px)').matches);
  leaf.hidden = false;
  paper.show();
  document.dispatchEvent(new CustomEvent('desk:binder', { detail: course.id }));
  if (course.material) {
    void pdf.open(course.id, course.material);
    showCoach(course);
  } else setChapter(chapter);
  contents.focus({ preventScroll: true });
}

function setPosition(first, total, last = first) {
  $('.reader-position').value = `${first === last ? first : `${first}–${last}`} / ${total}`;
  const unit = leaf.classList.contains('is-pdf') ? '页' : '章';
  $('.reader-footer-label').textContent = last < total ? `还剩 ${total - last} ${unit}` : '已到末尾';
}

function setChapter(i, restoreFocus = false) {
  if (i < 0 || i >= current.course.chapters.length || pdf.active) return;
  const { course } = current;
  current.chapter = i;
  showIndex(false, restoreFocus);
  showChapterDesk(course, i);
  showCoach(course, i);
  $('.sidebar-book p').textContent = `第 ${i + 1} 章，共 ${course.chapters.length} 章`;
  spread.scrollTop = 0;
  index.querySelectorAll('button').forEach((button, n) => {
    if (n === i) button.setAttribute('aria-current', 'page');
    else button.removeAttribute('aria-current');
  });
  previous.hidden = i === 0;
  next.hidden = i === course.chapters.length - 1;
  setPosition(i + 1, course.chapters.length);
}

function showIndex(show, focus = false) {
  if (show) showPanel('toc');
  else if (!index.hidden) showPanel('annotations');
  if (focus) (show ? index.querySelector('[aria-current]') : contents)?.focus({ preventScroll: true });
}

function filterNotes() {
  const term = query.value.trim().toLocaleLowerCase();
  for (const item of dialog.querySelectorAll('#notebook-index li, .thread-list button')) {
    item.hidden = !item.textContent.toLocaleLowerCase().includes(term);
  }
}

function setSearchLabel(label) {
  search.title = query.placeholder = label;
  for (const el of [query, search]) el.setAttribute('aria-label', label);
}

function setSearch(open) {
  searchBox.hidden = !open;
  search.setAttribute('aria-expanded', String(open));
  if (open) query.focus();
  else { query.value = ''; filterNotes(); pdf.find(''); }
}

function turnLabels(isPDF, double = false) {
  for (const [button, label] of [[previous, isPDF ? (double ? '上一个 PDF 双页' : '上一页') : '翻到上一章'],
    [next, isPDF ? (double ? '下一个 PDF 双页' : '下一页') : '翻到下一章']]) {
    button.setAttribute('aria-label', label);
    button.title = label;
  }
}

function step(direction) {
  if (!current) return;
  if (pdf.active) pdf.step(direction);
  else setChapter(current.chapter + direction);
}

previous.onclick = () => step(-1);
next.onclick = () => step(1);
notes.onclick = () => showPanel('annotations', sidebar.hidden);
for (const tab of tabs) tab.onclick = () => {
  if (tab.dataset.panel === 'toc') showIndex(true, true);
  else showPanel(tab.dataset.panel);
};
search.onclick = () => {
  const open = searchBox.hidden;
  if (open) showPanel(pdf.active ? 'annotations' : 'toc');
  setSearch(open);
};
query.addEventListener('input', () => { filterNotes(); pdf.find(query.value); });
query.addEventListener('keydown', event => {
  if (event.key === 'Escape') { event.preventDefault(); setSearch(false); search.focus(); return; }
  if (event.key === 'Enter' && !event.isComposing) pdf.find(query.value, event.shiftKey ? -1 : 1);
});
$('.pdf-find').querySelectorAll('button').forEach((button, i) => {
  button.onclick = () => pdf.find(query.value, i ? 1 : -1);
});
pin.onclick = () => {
  const pinned = pin.getAttribute('aria-pressed') !== 'true';
  pin.setAttribute('aria-pressed', String(pinned));
  leaf.classList.toggle('sidebar-unpinned', !pinned);
};
contents.onclick = () => showIndex(index.hidden, true);
jump.addEventListener('submit', event => {
  event.preventDefault();
  const number = jumpPage.valueAsNumber;
  jumpPage.blur();
  pdf.show(number);
});
jumpPage.onfocus = () => jumpPage.select();
jumpPage.onblur = () => { if (pdf.page) jumpPage.value = pdf.page; };
dialog.addEventListener('cancel', event => {
  if (paper.hideCorner()) { event.preventDefault(); return; }
  if (!searchBox.hidden) { event.preventDefault(); setSearch(false); search.focus(); return; }
  if (pdf.dismissNote()) { event.preventDefault(); return; }
  event.preventDefault();
  if (!index.hidden) showIndex(false, true);
  else paper.dismiss();
});
dialog.addEventListener('click', event => { if (event.target === dialog) paper.dismiss(); });
dialog.addEventListener('keydown', event => {
  if (pdf.active && (event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'f') {
    event.preventDefault();
    showPanel('annotations');
    setSearch(true);
    query.select();
    return;
  }
  if (!current || (!pdf.active && !index.hidden) || !['ArrowLeft', 'ArrowRight'].includes(event.key) ||
      event.target.closest('textarea,input,select,[contenteditable]')) return;
  event.preventDefault();
  step(event.key === 'ArrowRight' ? 1 : -1);
});
function clearReader() {
  leaf.hidden = true;
  pdf.close();
  leaf.classList.remove('is-pdf');
  $('.pdf-annotations').hidden = true;
  setSearchLabel('搜索批注和目录');
  turnLabels(false);
}

dialog.addEventListener('close', () => {
  if (dialog.open || paper.folded) return;
  document.dispatchEvent(new CustomEvent('desk:binder'));
  clearReader();
  current?.trigger.focus({ preventScroll: true });
  current = undefined;
});
