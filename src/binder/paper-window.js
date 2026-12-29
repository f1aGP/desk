import './paper-window.css';
import '../vendor/zh-manifest.js';
import { foldPaper, crumplePaper } from './paper-motion.js';

const atlas = window.DESK_TRYIT.zh.sheets.editor;
// Let the resting flap overlap the app, not just the 12px paper margin.
const restingCurl = 33;
const base = `${import.meta.env.BASE_URL}tryit/`;
const reduced = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
const closest = (numbers, value) => numbers.reduce((a, b) => Math.abs(b - value) < Math.abs(a - value) ? b : a);

export function setupPaperWindow(dialog, shelf, packet) {
  const paper = dialog.querySelector('.reader-paper');
  const corner = dialog.querySelector('.paper-corner');
  const toggle = corner.querySelector('.paper-corner-toggle');
  const menu = corner.querySelector('.paper-corner-actions');
  const art = corner.querySelector('.paper-curl-art');
  const actions = [...menu.querySelectorAll('button')];
  const [fold, unfold, discard] = actions;
  const packetHome = packet.parentElement;
  let folded = false, open = false, hover = -1, size = restingCurl, raf = 0, moving;

  function paint() {
    const set = dialog.classList.contains('is-expanded') ? atlas.maxcurl : atlas.curl;
    const hot = open && Math.abs(size - set.open) < 9 ? hover : -1;
    const frame = closest(hot < 0 ? set.sizes : set.hot_sizes, size);
    const [x, y, width, height] = set.rects[`${frame}:${hot}`];
    art.style.background = `url("${base}${set.src}") ${-x}px ${-y}px`;
    art.style.width = `${width}px`;
    art.style.height = `${height}px`;
    dialog.style.setProperty('--dog-ear', `${frame}px`);
  }

  function cornerTo(value, focus = false) {
    open = value;
    if (!open) hover = -1;
    corner.classList.toggle('is-open', open);
    toggle.setAttribute('aria-expanded', String(open));
    menu.hidden = !open;
    if (open && focus) fold.focus({ preventScroll: true });
    cancelAnimationFrame(raf);
    const start = size, end = open ? atlas.curl.open : restingCurl;
    if (reduced()) { size = end; paint(); return; }
    const then = performance.now();
    const tick = now => {
      const t = Math.min(1, (now - then) / 240);
      size = start + (end - start) * (1 - (1 - t) ** 3);
      paint();
      if (t < 1) raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
  }

  function fly(kind, effect, duration, done = () => {}) {
    moving?.cancel();
    if (reduced()) { done(); return; }
    dialog.dataset.motion = kind;
    const { frames, draw, remove } = effect();
    paper.inert = kind === 'fold' || kind === 'throw';
    const reverse = kind === 'restore';
    const motion = dialog.animate(frames, { duration, direction: reverse ? 'reverse' : 'normal' });
    let tick;
    const update = () => {
      const t = (motion.currentTime ?? 0) / duration;
      draw(reverse ? 1 - t : t);
      if (t < 1) tick = requestAnimationFrame(update);
    };
    if (draw) update();
    const cleanup = () => {
      cancelAnimationFrame(tick);
      remove?.();
      paper.inert = false;
      delete dialog.dataset.motion;
      moving = undefined;
    };
    moving = { cancel() { motion.cancel(); cleanup(); } };
    motion.finished.then(() => {
      if (motion.playState !== 'finished') return;
      cleanup();
      done();
    }, () => {});
  }

  const foldEffect = () => foldPaper(dialog, packet, atlas.fold);

  function show(resume = false) {
    const sheet = shelf.querySelector('.binder-sheet-slot:not([hidden]) .binder-sheet');
    const start = sheet?.getBoundingClientRect();
    folded = false;
    dialog.showModal();
    paint();
    if (resume) {
      fly('restore', foldEffect, 900);
      packet.hidden = true;
      return;
    }
    fly('open', () => {
      const end = dialog.getBoundingClientRect();
      const dx = start ? start.left + start.width / 2 - end.left - end.width / 2 : 0;
      const dy = start ? start.top + start.height / 2 - end.top - end.height / 2 : 0;
      const scale = `scale(${(start?.width || 200) / end.width},${(start?.height || 260) / end.height})`;
      return { frames: [
        { transform: `translate(${dx}px,${dy}px) rotate(3deg) ${scale}`, opacity: .5, easing: 'cubic-bezier(.2,.62,.24,1)' },
        { transform: 'perspective(1600px) translateY(-1%) rotateX(2deg) rotate(-.55deg) scale(1.008)', opacity: 1, offset: .78, easing: 'ease-out' },
        { transform: 'none', opacity: 1 },
      ] };
    }, 540);
  }

  function locatePacket() {
    (shelf.open ? shelf : packetHome).append(packet);
  }

  fold.onclick = () => {
    if (moving) return;
    cornerTo(false);
    locatePacket();
    packet.hidden = false;
    fly('fold', foldEffect, atlas.fold.dur * 1000, () => {
      folded = true;
      dialog.close();
      packet.focus({ preventScroll: true });
    });
  };
  unfold.onclick = () => {
    if (moving) return;
    const before = dialog.getBoundingClientRect();
    const expanded = dialog.classList.toggle('is-expanded');
    unfold.setAttribute('aria-label', expanded ? '还原阅读窗' : '展开阅读窗');
    cornerTo(false);
    toggle.focus({ preventScroll: true });
    const after = dialog.getBoundingClientRect();
    fly('resize', () => ({ frames: [
      { transformOrigin: '0 0', transform: `translate(${before.x - after.x}px,${before.y - after.y}px) scale(${before.width / after.width},${before.height / after.height})`, easing: 'ease-out' },
      { transformOrigin: '0 0', transform: 'none' },
    ] }), 300);
  };
  function dismiss() {
    if (['throw', 'fold'].includes(dialog.dataset.motion)) return;
    cornerTo(false);
    const { crumple, flight } = atlas.throw;
    const duration = (crumple + flight) * 1000;
    fly('throw', () => crumplePaper(dialog, crumple * 1000, duration), duration, () => dialog.close());
  }
  discard.onclick = dismiss;
  toggle.addEventListener('pointerenter', event => { if (event.pointerType !== 'touch') cornerTo(true); });
  toggle.onclick = event => {
    if (event.detail === 0) cornerTo(!open, true);
    else if (!open) cornerTo(true);
  };
  corner.addEventListener('pointerleave', () => { if (open) cornerTo(false); });
  corner.addEventListener('focusout', event => { if (open && !corner.contains(event.relatedTarget)) cornerTo(false); });
  actions.forEach((button, i) => {
    const highlight = value => { hover = value; paint(); };
    button.onpointerenter = button.onfocus = () => highlight(i);
    button.onpointerleave = button.onblur = () => highlight(-1);
  });
  packet.onclick = () => show(true);
  shelf.addEventListener('close', () => { if (folded) locatePacket(); });
  document.addEventListener('desk:binder', () => { if (folded) locatePacket(); });
  dialog.addEventListener('close', () => {
    if (dialog.open) return;
    moving?.cancel();
    cornerTo(false);
    if (!folded) {
      packet.hidden = true;
      dialog.classList.remove('is-expanded');
      unfold.setAttribute('aria-label', '展开阅读窗');
    }
  });
  return {
    show, dismiss,
    get folded() { return folded; },
    label(title) { packet.querySelector('strong').textContent = title; packet.setAttribute('aria-label', `恢复阅读窗：${title}`); },
    hideCorner() { if (!open) return false; cornerTo(false); toggle.focus({ preventScroll: true }); return true; },
    dropPacket() { folded = false; packet.hidden = true; locatePacket(); },
  };
}
