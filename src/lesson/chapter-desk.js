import { sampleNotes } from './chapter-notes.js';
import { setupCircleMarker } from './circle-marker.js';

const leaf = document.querySelector('.chapter-leaf');
const $ = selector => leaf.querySelector(selector);
const el = (tag, text) => Object.assign(document.createElement(tag), { textContent: text });
const reader = $('.reader-content');
const journal = $('.journal-notes');
const status = $('.journal-status');
const resetMarker = setupCircleMarker(leaf);
const storeKey = 'desk-chapter-workspace-v1';
const dateFormat = new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: 'long', day: 'numeric' });
let state = {}, current;
try { state = JSON.parse(localStorage.getItem(storeKey)) ?? {}; } catch { /* Usable in this tab. */ }

export function showChapterDesk(course, index) {
  const key = `${course.id}:${index}`;
  const note = sampleNotes[key];
  current = { subject: course.id, key, number: index + 1 };
  resetMarker(Boolean(note));
  $('.leaf-course').textContent = course.title;
  leaf.querySelectorAll('.agenda-number').forEach(label => { label.textContent = index + 1; });
  $('#chapter-title').textContent = course.chapters[index];
  $('.journal-date').textContent = dateFormat.format(new Date());
  const entry = state[key];
  journal.value = entry?.journal ?? entry?.questions?.join('\n\n') ?? '';
  journal.scrollTop = 0;
  status.hidden = true;
  renderReader(reader, note);
  $('.journal-leaf').scrollTop = 0;
  $('.reader-leaf').scrollTop = 0;
  void loadChapterContext(current);
}

journal.addEventListener('input', () => saveChapter('journal', journal.value));

function saveChapter(field, value) {
  if (!current) return;
  (state[current.key] ??= {})[field] = value;
  try {
    localStorage.setItem(storeKey, JSON.stringify(state));
    status.hidden = true;
  } catch {
    status.textContent = '浏览器未能保存这页的笔记。';
    status.hidden = false;
  }
}

async function loadChapterContext(view) {
  const { number } = view;
  try {
    const path = `/api/subjects/${encodeURIComponent(view.subject)}/chapters/${number}/context`;
    const response = await fetch(path, { signal: AbortSignal.timeout(3000) });
    if (!response.ok) return;
    const context = await response.json();
    if (current !== view || leaf.hidden || context?.subject_id !== view.subject || context.chapter !== number ||
        typeof context.subject_title !== 'string' || typeof context.chapter_title !== 'string') return;
    $('.leaf-course').textContent = context.subject_title;
    $('#chapter-title').textContent = context.chapter_title;
  } catch {
    // Backend unavailable: keep the local chapter and allow offline reading.
  }
}

function renderReader(reader, note) {
  if (!note) {
    const hint = el('p', '本章暂无讲义。可在书架上选择「导入教材」，阅读自己的 PDF。');
    hint.className = 'reader-empty';
    reader.replaceChildren(hint);
    return;
  }
  const flow = el('ol', '');
  flow.className = 'reader-flow';
  flow.setAttribute('aria-label', note.layers.join('，'));
  flow.append(...note.layers.map(text => el('li', text)));
  const terms = el('dl', '');
  for (const [word, definition] of note.terms) terms.append(el('dt', word), el('dd', definition));
  const exercise = el('details', '');
  exercise.className = 'reader-exercise';
  exercise.append(el('summary', '想一想 · 展开提示'), el('p', note.hint));
  reader.replaceChildren(el('p', note.lead), flow, terms, el('h3', '留一道题'), el('p', note.question), exercise);
}
