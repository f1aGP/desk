import { paperColour } from './sticky-notes.js';
import './pin-drag.css';

// The ink gutter and bottom notes are CSS borders, outside PDF coordinates.
function dropAt(x, y) {
  const page = document.elementFromPoint(x, y)?.closest('.pdfViewer .page');
  const box = page?.querySelector('.canvasWrapper')?.getBoundingClientRect();
  if (!box || x <= box.left || x >= box.right || y <= box.top || y >= box.bottom) return;
  return { page: +page.dataset.pageNumber, x: (x - box.left) / box.width, y: (y - box.top) / box.height };
}

function lift(handle, { colour, title, snippet }) {
  const card = document.createElement('div');
  card.className = 'pin-flight';
  card.popover = 'manual';
  card.setAttribute('aria-hidden', 'true');
  card.style.setProperty('--sticky-paper', colour);
  card.innerHTML = '<div><small></small><strong></strong><span></span></div>';
  card.querySelector('strong').textContent = title;
  card.querySelector('span').textContent = snippet.slice(0, 110);
  handle.closest('dialog').append(card);
  card.showPopover();
  return card;
}

// One pointer gesture for both directions. Only the active book can supply a
// payload, so an external drop can never inject page text or a note ID.
function dragPaper(start, handle, { preview, target, drop, end, onLift, hint }) {
  if (start.button !== 0 || !start.isPrimary) return;
  const { pointerId } = start;
  handle.setPointerCapture(pointerId);
  const controller = new AbortController();
  const { signal } = controller;
  let card;

  handle.addEventListener('pointermove', event => {
    if (event.pointerId !== pointerId) return;
    const { clientX: x, clientY: y } = event;
    if (!card) {
      if (Math.hypot(x - start.clientX, y - start.clientY) < 6) return;
      // Open the drop zone first so the paper stays above it in the top layer.
      onLift();
      card = lift(handle, preview());
    }
    const dest = target(x, y);
    card.style.transform = `translate3d(${x}px,${y}px,0)`;
    const dx = Math.min(22, innerWidth - x - 228);
    const offset = Math.min(1, Math.max(0, (22 - dx) / 52));
    const dy = y < 182 ? 28 : -164;
    card.style.setProperty('--dx', `${dx}px`);
    card.style.setProperty('--dy', `${Math.min(-24, innerHeight - y - 148) * (1 - offset) + dy * offset}px`);
    card.classList.toggle('can-place', !!dest);
    card.querySelector('small').textContent = hint(dest);
  }, { signal });

  function finish(event) {
    if (event.pointerId != null && event.pointerId !== pointerId) return;
    controller.abort();
    if (handle.hasPointerCapture(pointerId)) handle.releasePointerCapture(pointerId);
    if (!card) return;
    const dest = event.type === 'pointerup' && target(event.clientX, event.clientY);
    const origin = handle.getBoundingClientRect();
    end();
    const landing = dest && drop(dest);
    if (matchMedia('(prefers-reduced-motion: reduce)').matches) return card.remove();
    const to = landing || (!dest && origin);
    const from = card.firstChild.getBoundingClientRect();
    const x = (to ? to.left + to.width/2 : event.clientX) - from.left - from.width/2;
    const y = (to ? to.top + to.height/2 : event.clientY) - from.top - from.height/2;
    card.classList.remove('can-place');
    card.firstChild.animate([{}, { transform: `translate(${x}px,${y}px) scale(.13,.2) rotate(5deg)`, opacity: .25 }],
      { duration: dest ? 210 : 280, easing: 'cubic-bezier(.3,.1,.25,1)' }).onfinish = () => card.remove();
  }
  handle.addEventListener('pointerup', finish, { signal });
  handle.addEventListener('pointercancel', finish, { signal });
  document.addEventListener('lostpointercapture', finish, { signal });
  window.addEventListener('blur', finish, { signal });
  window.addEventListener('keydown', event => {
    if (event.key !== 'Escape') return;
    event.preventDefault();
    finish(event);
  }, { signal });
}

// A drag followed by the browser's synthetic click must not also open a note.
function bindPaper(handle, options, click) {
  let dragged = false;
  handle.onclick = event => {
    if (!dragged || !event.detail) click?.();
  };
  handle.onpointerdown = start => {
    dragged = false;
    dragPaper(start, handle, { ...options, onLift() { dragged = true; options.onLift(); } });
  };
}

export function bindPinDrag(handle, container, root, body, save) {
  bindPaper(handle, {
    preview: () => ({ colour: paperColour(root.message_id), title: root.question, snippet: body.innerText }),
    onLift: () => container.classList.add('lifting-pin'),
    target: dropAt,
    hint: dest => dest ? `松开贴到第 ${dest.page} 页` : '拖到书页 · Esc 取消',
    drop(dest) { save(dest); },
    end: () => container.classList.remove('lifting-pin'),
  }, handle.matches('button') ? save : null);
}

export function setupQuoteDrag(leaf, attach) {
  const sidebar = leaf.querySelector('.reader-sidebar');
  const zone = document.createElement('div');
  zone.className = 'quote-drop';
  zone.popover = 'manual';
  zone.innerHTML = '<span>＋</span><strong>引用到伴学问答</strong><small>松手加入草稿，发送后才提问</small>';
  function options(item) {
    return {
      preview: () => item,
      onLift() {
        const box = sidebar.getBoundingClientRect();
        leaf.closest('dialog').append(zone);
        zone.showPopover();
        Object.assign(zone.style, box.width ? { left: `${box.x}px`, top: `${box.y}px`, width: `${box.width}px`, height: `${box.height}px` }
          : { left: '12px', top: '20vh', height: '60vh', width: 'min(220px,45vw)' });
      },
      target(x, y) {
        const rect = zone.getBoundingClientRect();
        const over = x >= rect.left && x <= rect.right && y >= rect.top && y <= rect.bottom;
        zone.classList.toggle('over', over);
        return over;
      },
      hint: over => over ? '松开添加引用' : '拖到左栏 · Esc 取消',
      drop: () => attach(item),
      end: () => zone.remove(),
    };
  }
  return {
    bind(handle, item, click) { bindPaper(handle, options(item), click); },
    selected(event, item) {
      event.preventDefault();
      dragPaper(event, event.target, options(item));
    },
  };
}
