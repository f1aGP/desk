import './pdf-points.css';

const element = (tag, text) => Object.assign(document.createElement(tag), { textContent: text ?? '' });

// Keep topics together, even when one paragraph spans several physical lines.
function topics(batch) {
  const groups = [];
  for (const mark of batch.marks) {
    if (groups.at(-1)?.title !== mark.topic) groups.push({ title: mark.topic, items: [] });
    groups.at(-1).items.push(mark);
  }
  return groups;
}

export function pointIndex(list, batches, locate) {
  const title = element('h3', '段落要点');
  list.append(title);
  if (!batches.length) {
    list.append(element('div', '拆解本页，或划选一段正文再点「拆要点」。生成后，指向任一要点即可对照原文和讲解。'));
  }
  for (const batch of batches.toReversed()) {
    const section = element('section');
    section.append(element('small', `第 ${batch.page} 页`));
    for (const group of topics(batch)) {
      section.append(element('strong', group.title));
      for (const mark of group.items) {
        const button = element('button', mark.note);
        button.dataset.page = batch.page;
        button.onclick = () => locate(batch, mark);
        section.append(button);
      }
    }
    list.append(section);
  }
}

// A line range stays a set of rectangles. A bounding box would also light up
// unrelated text in adjacent columns and the end of a partially selected line.
function explain(page, mark) {
  const overlay = element('div');
  overlay.className = 'point-excerpt';
  for (const [x, y, right, bottom] of mark.rects) {
    const line = element('i');
    Object.assign(line.style, { left: `${x*100}%`, top: `${y*100}%`, width: `${(right-x)*100}%`, height: `${(bottom-y)*100}%` });
    overlay.append(line);
  }
  page.append(overlay);
  if (!mark.detail) return overlay;
  const detail = element('div', mark.detail);
  overlay.append(detail);
  const box = page.querySelector('.canvasWrapper').getBoundingClientRect();
  const viewport = page.closest('.pdf-scroll').getBoundingClientRect();
  const after = Math.max(...mark.rects.map(r => r[3])) * box.height + 6;
  const before = Math.min(...mark.rects.map(r => r[1])) * box.height - detail.offsetHeight - 6;
  const below = Math.min(box.bottom, viewport.bottom) - box.top - detail.offsetHeight;
  const above = after > below && before >= 0 && (before >= viewport.top - box.top || after + detail.offsetHeight > box.height);
  detail.style.top = `${above ? before : Math.max(0, Math.min(after, box.height - detail.offsetHeight))}px`;
  return overlay;
}

function position(groups, height, rail) {
  let edge = 8;
  for (const group of groups) {
    group.h = group.el.offsetHeight;
    group.top = Math.max(edge, (group.y * height) - group.h / 2);
    edge = group.top + group.h + 6;
  }
  edge = height - 8;
  for (const group of groups.toReversed()) {
    edge = Math.min(group.top, edge - group.h);
    group.el.style.top = `${edge}px`;
    edge -= 6;
  }
  if (edge < 0) rail.classList.add('packed');
}

export function drawPoints(page, batch, selected) {
  page.querySelectorAll('.point-rail, .point-excerpt').forEach(node => node.remove());
  page.classList.remove('points-below');
  if (!batch) return;
  const side = page.clientLeft > 0;
  const rail = element('div');
  rail.className = 'point-rail';
  const groups = topics(batch);
  let active, overlay, picked;
  function show(button) {
    if (active === button && overlay?.isConnected) return;
    active?.classList.remove('active');
    overlay?.remove();
    active = button;
    if (button) {
      button.classList.add('active');
      overlay = explain(page, button.point);
    }
  }
  for (const group of groups) {
    const rects = group.items.flatMap(mark => mark.rects);
    group.y = (Math.min(...rects.map(r => r[1])) + Math.max(...rects.map(r => r[3]))) / 2;
    const section = group.el = element('section');
    const rows = element('div');
    const title = element('strong', group.title);
    title.point = { rects };
    title.onpointerenter = () => show(title);
    title.onpointerleave = () => show(rail.contains(document.activeElement) ? document.activeElement : null);
    section.append(title, rows);
    for (const [index, mark] of group.items.entries()) {
      const button = element('button', mark.note);
      button.type = 'button';
      button.dataset.number = index + 1;
      button.point = mark;
      button.onpointerenter = button.onfocus = () => show(button);
      button.onpointerleave = () => show(rail.contains(document.activeElement) ? document.activeElement : null);
      button.onblur = () => { if (active === button) show(null); };
      button.onclick = () => {
        button.focus({ preventScroll: true });
        show(button);
        overlay.firstChild.scrollIntoView({ block: 'nearest', inline: 'nearest' });
      };
      if (mark === selected) picked = button;
      rows.append(button);
    }
  }
  groups.sort((a, b) => a.y - b.y);
  rail.append(...groups.map(g => g.el));
  page.append(rail);
  if (side) position(groups, page.clientHeight, rail);
  else page.classList.add('points-below');
  if (picked) {
    show(picked);
    if (rail.scrollHeight > rail.clientHeight) rail.scrollTop += picked.getBoundingClientRect().top - rail.getBoundingClientRect().top - 32;
  }
}
