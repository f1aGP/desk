// Branch indexes are local to one answer. Zero always means that answer,
// not the preceding item in the book chat or the last selection turn.
export const nodeAt = (root, index) => index ? root.branches[index - 1] : root;
export const branchRequest = trail => trail && ({ message_id: trail.root.message_id,
  turn_id: trail.root.turn_id, parent: trail.index, focus: trail.focus || undefined });

export function button(label, action) {
  const el = document.createElement('button');
  el.type = 'button';
  el.textContent = label;
  el.onclick = action;
  return el;
}

export function branchMap(root, visit, selected = 0) {
  const tree = document.createElement('details');
  tree.className = 'coach-tree';
  const heading = document.createElement('summary');
  heading.textContent = `追问树 · ${root.branches.length}`;
  tree.append(heading);
  function draw(index, depth) {
    const node = nodeAt(root, index);
    const label = node.focus || node.question;
    const row = button(`${depth ? '└ ' : ''}${label}`, () => visit(root, index));
    row.title = label;
    row.style.paddingLeft = `${Math.min(depth, 6) * 12 + 6}px`;
    if (index === selected) row.setAttribute('aria-current', 'true');
    tree.append(row);
    root.branches.forEach((child, i) => { if (child.parent === index) draw(i + 1, depth + 1); });
  }
  draw(0, 0);
  return tree;
}

export function trailBar(trail, pinned, visit) {
  const { root, index, focus } = trail;
  const nav = document.createElement('nav');
  nav.className = 'coach-trail';
  nav.setAttribute('aria-label', '追问路径');
  const active = nodeAt(root, index);
  const back = focus ? index : active.parent;
  if (index || focus) nav.append(button('‹ 上一层', () => visit(root, back)));
  if (!pinned || index) nav.append(button(pinned ? '原回答' : '回主线', () => visit(pinned ? root : null, 0)));
  const topic = document.createElement('span');
  topic.textContent = focus || active.focus || active.question;
  topic.title = topic.textContent;
  nav.append(topic);
  return nav;
}

// Anchor the action in the scrolling reply, not the PDF selection toolbar.
export function attachTermPicker(reply, body, open) {
  const pick = () => {
    reply.querySelector('.coach-term')?.remove();
    const selection = getSelection();
    if (!selection.rangeCount || selection.isCollapsed || !body.contains(selection.anchorNode) || !body.contains(selection.focusNode)) return;
    const term = selection.toString().trim();
    if (!term || [...term].length > 120) return;
    const range = selection.getRangeAt(0);
    if (range.cloneContents().querySelector('.coach-citation,.katex') || selection.anchorNode.parentElement?.closest('.katex,.coach-citation')) return;
    const bounds = reply.getBoundingClientRect(), rect = range.getBoundingClientRect();
    const ask = button('分支追问', () => { selection.removeAllRanges(); open(term); });
    ask.className = 'coach-term';
    ask.onpointerdown = event => event.preventDefault();
    reply.append(ask);
    const y = rect.bottom + ask.offsetHeight + 8 < bounds.bottom ? rect.bottom + 4 : rect.top - ask.offsetHeight - 4;
    ask.style.top = `${reply.scrollTop + Math.max(0, y - bounds.top)}px`;
    ask.style.left = `${Math.max(4, Math.min(reply.clientWidth - ask.offsetWidth - 6, rect.left - bounds.left))}px`;
  };
  body.onpointerup = pick;
  body.onkeyup = pick;
}
