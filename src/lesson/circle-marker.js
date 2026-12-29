const highlightName = 'desk-circle';

function insideCircle(x, y, points) {
  let inside = false;
  for (let i = 0, j = points.length - 1; i < points.length; j = i++) {
    const a = points[i], b = points[j];
    if ((a.y > y) !== (b.y > y) && x < a.x + (y - a.y) * (b.x - a.x) / (b.y - a.y)) inside = !inside;
  }
  return inside;
}

function markedRanges(content, points) {
  const ranges = [];
  if (points.length < 3) return ranges;
  const walker = document.createTreeWalker(content, NodeFilter.SHOW_TEXT);
  const probe = new Range();
  for (let node; (node = walker.nextNode());) {
    if (!node.data.trim()) continue;
    if (node.parentElement.closest('details:not([open])') && !node.parentElement.closest('summary')) continue;
    let start = -1, offset = 0;
    for (const character of node.data) {
      probe.setStart(node, offset);
      probe.setEnd(node, offset + character.length);
      const box = probe.getBoundingClientRect();
      if (box.width && box.height && insideCircle(box.x + box.width / 2, box.y + box.height / 2, points)) {
        if (start < 0) start = offset;
      } else if (start >= 0) {
        ranges.push(makeRange(node, start, offset));
        start = -1;
      }
      offset += character.length;
    }
    if (start >= 0) ranges.push(makeRange(node, start, offset));
  }
  return ranges;
}

function makeRange(node, start, end) {
  const range = new Range();
  range.setStart(node, start);
  range.setEnd(node, end);
  return range;
}

export function setupCircleMarker(leaf) {
  const page = leaf.querySelector('.reader-page');
  const content = leaf.querySelector('.reader-content');
  const ink = leaf.querySelector('.reader-ink');
  const line = ink.querySelector('path');
  const controls = leaf.querySelector('.coach-mark');
  const pen = leaf.querySelector('.coach-pen');
  const clear = controls.querySelector('.coach-clear-mark');
  const hint = controls.querySelector('.coach-mark-hint');
  const preview = controls.querySelector('.coach-mark-preview');
  let marking = false, stroke;

  function endStroke() {
    const previous = stroke;
    stroke = undefined;
    line.removeAttribute('d');
    if (previous && ink.hasPointerCapture(previous.id)) ink.releasePointerCapture(previous.id);
    return previous;
  }

  function setMarking(active) {
    endStroke();
    marking = active;
    page.classList.toggle('is-marking', active);
    pen.setAttribute('aria-pressed', String(active));
    hint.textContent = '在右页圈出一段。';
    hint.hidden = !active;
  }

  function showRanges(ranges) {
    const text = ranges.map(range => range.toString().trim()).filter(Boolean).join('\n');
    if (text) globalThis.CSS?.highlights?.set(highlightName, new Highlight(...ranges));
    else globalThis.CSS?.highlights?.delete(highlightName);
    preview.textContent = text;
    preview.hidden = clear.hidden = !text;
    return Boolean(text);
  }

  function addPoint(event) {
    const matrix = ink.getScreenCTM();
    if (!matrix) return;
    const next = new DOMPoint(event.clientX, event.clientY).matrixTransform(matrix.inverse());
    const previous = stroke.points.at(-1);
    if (previous && Math.hypot(next.x - previous.x, next.y - previous.y) < 2) return;
    stroke.points.push(next);
    stroke.path += `${previous ? 'L' : 'M'}${next.x.toFixed(1)} ${next.y.toFixed(1)}`;
    line.setAttribute('d', stroke.path);
  }

  pen.addEventListener('click', () => setMarking(!marking));
  clear.addEventListener('click', () => { setMarking(marking); showRanges([]); });
  ink.addEventListener('pointerdown', event => {
    if (!marking || stroke || !event.isPrimary || event.button !== 0) return;
    event.preventDefault();
    window.getSelection()?.removeAllRanges();
    stroke = { id: event.pointerId, points: [], path: '' };
    ink.setPointerCapture(stroke.id);
    addPoint(event);
  });
  ink.addEventListener('pointermove', event => {
    if (stroke?.id === event.pointerId) addPoint(event);
  });
  ink.addEventListener('pointerup', event => {
    if (stroke?.id !== event.pointerId) return;
    addPoint(event);
    const { points } = endStroke();
    const matrix = ink.getScreenCTM();
    if (!matrix) return;
    const marked = showRanges(markedRanges(content, points.map(point => point.matrixTransform(matrix))));
    hint.hidden = marked;
    hint.textContent = '这一圈没有圈到字。';
  });
  for (const name of ['pointercancel', 'lostpointercapture']) {
    ink.addEventListener(name, event => { if (stroke?.id === event.pointerId) endStroke(); });
  }

  return available => {
    setMarking(false);
    showRanges([]);
    pen.hidden = controls.hidden = !available;
  };
}
