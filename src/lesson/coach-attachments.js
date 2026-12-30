import { button } from './coach-tree.js';

// Keep references on the book draft. A branch or a selection has its own
// evidence scope, even when the same composer is moved into a floating note.
export function setupAttachments(pane, pdf, current) {
  const tray = pane.querySelector('.coach-attachments');
  const status = pane.querySelector('.coach-status');
  const input = pane.querySelector('textarea');

  function render() {
    const { draft, bookDraft } = current();
    const items = draft === bookDraft && !draft.trail ? draft.attachments ?? [] : [];
    pane.classList.toggle('has-attachments', !!items.length);
    tray.hidden = !items.length;
    tray.replaceChildren();
    if (!items.length) return;
    input.placeholder = items.length > 1 ? '结合这几处提问…' : '围绕引用提问，或再拖入一处…';
    const heading = document.createElement('small');
    heading.textContent = `仅根据引用讲解 · ${items.length}/4`;
    tray.append(heading);
    for (const item of items) {
      const row = document.createElement('div');
      row.style.setProperty('--sticky-paper', item.colour);
      const label = item.ref.selection ? '原文' : item.ref.thread_id ? '最近一轮' : '问答';
      const caption = item.ref.selection || item.title;
      const jump = button(`P${item.page} · ${label}　${caption}`, () => pdf.show(item.page, item.top));
      jump.title = caption + '\n点击回到出处';
      const remove = button('×', () => {
        items.splice(items.indexOf(item), 1);
        status.textContent = draft.error = '';
        render();
        if (!items.length) input.placeholder = '问问这本书…';
        input.focus({ preventScroll: true });
      });
      remove.disabled = !!draft.pending;
      remove.setAttribute('aria-label', `移除引用：${caption.slice(0, 24)}`);
      row.append(jump, remove);
      tray.append(row);
    }
  }

  pane.addEventListener('desk:attach', ({ detail: item }) => {
    const { draft, bookDraft } = current();
    if (draft !== bookDraft || draft.pending || draft.trail) return;
    const items = draft.attachments ??= [];
    const key = ref => ref.selection ? `${ref.page}:${ref.selection.replace(/\s/g, '')}` : JSON.stringify(ref);
    if ([...(item.ref.selection ?? '')].length > 600) status.textContent = '每段最多 600 字，请缩短选段。';
    else if (items.some(prev => key(prev.ref) === key(item.ref))) status.textContent = '这条引用已经在草稿里了。';
    else if (items.length >= 4) status.textContent = '一次最多引用 4 条，可以先移除一条。';
    else {
      items.push(item);
      status.textContent = draft.error = '';
      render();
      tray.lastChild.scrollIntoView({ block: 'nearest' });
    }
  });
  return { render };
}
