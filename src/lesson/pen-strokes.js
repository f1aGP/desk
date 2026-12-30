// Only verified page geometry becomes ink. PDF.js may remount a page at any scale.
export const inkColors = { red: '#b53430', blue: '#245ba5', violet: '#8051ad', black: '#39312d', gold: '#bd8517' };
const svg = (tag, attrs) => {
  const el = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [name, value] of Object.entries(attrs)) el.setAttribute(name, value);
  return el;
};
function stroke(group, d, color, width, opacity = .94) {
  group.append(svg('path', { d, stroke: color, 'stroke-width': width, opacity, pathLength: 1 }));
}

function trace(group, mark, width, height) {
  const [x, y, right, bottom] = mark.rect.map((n, i) => n * (i % 2 ? height : width));
  const w = right - x, h = bottom - y, mid = x + w / 2, cy = y + h / 2;
  const pen = Math.max(1.1, Math.min(3, h * .105, width / 470));
  const color = inkColors[mark.color];
  const base = bottom + pen * .65;
  if (mark.kind === 'circle') {
    // Keep the long edges outside the glyphs, even when circling a whole line.
    const pad = pen * 1.45, t = y - pad, b = bottom + pad, r = Math.min(h * .28, w / 4);
    stroke(group, `M${mid+r} ${t} Q${mid} ${t-pen} ${x+r} ${t}
      C${x-pad*2} ${t} ${x-pad*2} ${b} ${x+r} ${b}
      Q${mid} ${b+pen} ${right-r} ${b}
      C${right+pad*2} ${b} ${right+pad*2} ${t-pen} ${right-r} ${t}
      Q${mid+r} ${t+pen*.4} ${mid-r} ${t-pen*.45}`, color, pen);
  } else if (mark.kind === 'highlight') {
    stroke(group, `M${x-1} ${cy+h*.08} Q${mid} ${cy+h*.13} ${right+1} ${cy+h*.04}`,
      mark.color === 'gold' ? '#ffd23c' : color, h * .88, mark.color === 'gold' ? .48 : .19);
    group.lastChild.setAttribute('stroke-linecap', 'butt');
  } else if (mark.kind === 'wave') {
    const n = Math.max(2, Math.round(w / (pen * 4.6)));
    let d = `M${x} ${base}`;
    for (let i = 0; i < n; i++) d += ` q${w / n / 2} ${(i % 2 ? 1 : -1) * pen * 1.55} ${w / n} 0`;
    stroke(group, d, color, pen * .9);
  } else {
    stroke(group, `M${x} ${base} Q${mid} ${base+pen} ${right} ${base-pen*.3}`, color, pen);
  }
}

// A candidate is a temporary source focus, never part of a saved ink batch.
export function previewStroke(page, mark) {
  const w = page.clientWidth, h = page.clientHeight;
  const layer = svg('svg', { class: 'ink-candidate', viewBox: `0 0 ${w} ${h}`, 'aria-hidden': 'true' });
  trace(layer, mark, w, h);
  return layer;
}

// Let the browser typeset the comments, independently of PDF zoom. Tight
// clusters share one collapsible card rather than displacing each other.
const folded = new WeakSet();
function writeMargin(page, notes, height) {
  const margin = document.createElement('div');
  margin.className = 'ink-margin';
  const cards = [];
  for (const note of notes) {
    let card = cards.at(-1);
    if (!card || note.y - card.last > 46) {
      card = { first: note.y, items: [] };
      cards.push(card);
    }
    card.items.push(note);
    card.last = note.y;
  }
  function layout() {
    let edge = 8;
    for (const card of cards) {
      card.height = card.el.offsetHeight;
      card.top = Math.max(edge, (card.first + card.last - card.height) / 2);
      edge = card.top + card.height + 8;
    }
    edge = height;
    for (const card of cards.toReversed()) {
      edge = Math.min(card.top, edge - 8 - card.height);
      card.el.style.top = `${edge}px`;
    }
    margin.classList.toggle('packed', edge < 8);
  }
  for (const card of cards) {
    const many = card.items.length > 1;
    const el = card.el = document.createElement(many ? 'details' : 'div');
    if (many) {
      const key = card.items[0].mark;
      const header = document.createElement('summary');
      header.textContent = `${card.items.length} 条旁批`;
      el.append(header);
      el.open = !folded.has(key);
      el.ontoggle = () => {
        if (!margin.isConnected) return;
        if (el.open) folded.delete(key); else folded.add(key);
        layout();
      };
    }
    el.append(...card.items.map(item => item.button));
    margin.append(el);
  }
  page.append(margin);
  layout();
}

export function drawInk(page, marks, animate) {
  page.querySelectorAll('.ink-sheet, .ink-strip, .ink-margin').forEach(node => node.remove());
  page.classList.remove('notes-below');
  if (!marks.length) return;
  const width = page.clientWidth, height = page.clientHeight;
  if (!width || !height) return;
  const gutter = parseFloat(getComputedStyle(page).borderRightWidth);
  const layer = svg('svg', { class: `ink-sheet${animate ? ' fresh' : ''}`, viewBox: `0 0 ${width} ${height}`,
    'aria-hidden': 'true', preserveAspectRatio: 'none' });
  const notes = [];
  function highlight(target) {
    layer.querySelector('.ink-target.active')?.classList.remove('active');
    target?.classList.add('active');
  }
  marks.forEach((mark, i) => {
    const group = svg('g', { style: `--delay:${Math.min(i, 5) * 160}ms` });
    trace(group, mark, width, height);
    layer.append(group);
    if (!mark.note) return;
    const [x, y, right, bottom] = mark.rect;
    const target = svg('rect', { x: width*x - 2, y: height*y - 1, width: width*(right-x) + 4,
      height: height*(bottom-y) + 2, rx: 3, fill: inkColors[mark.color], class: 'ink-target' });
    group.prepend(target);
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'ink-note';
    button.style.setProperty('--pen', inkColors[mark.color]);
    button.textContent = mark.note;
    button.onpointerenter = button.onfocus = () => highlight(target);
    button.onpointerleave = () => highlight(notes.find(n => n.button === document.activeElement)?.target);
    button.onblur = () => target.classList.remove('active');
    button.onclick = () => {
      button.focus({ preventScroll: true });
      highlight(target);
      target.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    };
    notes.push({ y: (y + bottom) * height / 2, mark, button, target });
  });
  page.append(layer);
  if (!notes.length) return;
  notes.sort((a, b) => a.y - b.y);
  if (gutter) return writeMargin(page, notes, height);
  const strip = document.createElement('div');
  strip.className = 'ink-strip';
  strip.append(...notes.map(n => n.button));
  page.classList.add('notes-below');
  page.append(strip);
}
