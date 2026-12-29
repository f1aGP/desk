// Only local geometry becomes SVG. A stable seed keeps the same handwriting
// when PDF.js remounts a page after zooming or evicting its canvas.
export const inkColors = { red: '#af302a', blue: '#264e93', violet: '#8451b4', black: '#302a26', gold: '#e9b838' };
const svg = (tag, attrs) => {
  const el = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [name, value] of Object.entries(attrs)) el.setAttribute(name, value);
  return el;
};
function jitter(seed) {
  return range => {
    seed = (Math.imul(1664525, seed) + 1013904223) >>> 0;
    return (seed / 2147483648 - 1) * range;
  };
}
function stroke(group, d, color, width, opacity = .94) {
  group.append(svg('path', { d, stroke: color, 'stroke-width': width, opacity, pathLength: 1 }));
}

function trace(group, mark, width, height, rand) {
  const [x, y, right, bottom] = mark.rect.map((n, i) => n * (i % 2 ? height : width));
  const w = right - x, h = bottom - y, mid = x + w / 2, cy = y + h / 2;
  const pen = Math.max(1.15, Math.min(3, width / 470));
  const color = inkColors[mark.color];
  const base = bottom + pen * .6;
  if (mark.kind === 'circle') {
    // Two unequal sweeps with a small overlap at the top, not a perfect ellipse.
    const rx = w * .505 + pen * 1.8, ry = h * .58 + pen * 1.3;
    const start = mid + rx * .52;
    stroke(group, `M${start} ${cy - ry * .85} C${mid - rx * .38} ${cy - ry * 1.33} ${mid - rx} ${cy - ry * .7} ${mid - rx} ${cy}
      C${mid - rx} ${cy + ry * 1.5} ${mid + rx * .99} ${cy + ry * 1.23} ${mid + rx} ${cy + rand(2)}
      Q${mid + rx * .98} ${cy - ry * 1.12} ${mid - rx * .12} ${cy - ry * .96}`, color, pen);
    stroke(group, `M${x} ${cy + h * .34} Q${mid - w * .3} ${cy + ry * 1.34} ${mid + w * .14} ${cy + ry * .99}`, color, pen * .45, .7);
  } else if (mark.kind === 'highlight') {
    stroke(group, `M${x} ${cy + h * .1} Q${mid} ${cy + rand(h * .13)} ${right} ${cy + rand(h * .12)}`,
      mark.color === 'gold' ? '#ffce29' : color, h * .84, mark.color === 'gold' ? .45 : .22);
    group.lastChild.setAttribute('stroke-linecap', 'butt');
  } else if (mark.kind === 'wave') {
    const n = Math.max(1, Math.round(w / (pen * 5)));
    let d = `M${x} ${base}`;
    for (let i = 0; i < n; i++) d += ` q${w / n / 2} ${(i % 2 ? 1 : -1) * (pen * 1.7 + rand(.6))} ${w / n} ${rand(.2)}`;
    stroke(group, d, color, pen * .86);
  } else {
    stroke(group, `M${x - 1} ${base + rand(1)} Q${mid} ${base + rand(3)} ${right + 2} ${base - 1}`, color, pen * 1.16);
    stroke(group, `M${x + 2} ${base + pen} Q${mid} ${base + rand(2)} ${right - w * .09} ${base + .3}`, color, pen * .55, .64);
  }
}

function handText(group, lines, x, y, size, rand) {
  const text = svg('text', { x, y, fill: '#233850', stroke: '#233850', 'stroke-width': .22,
    transform: `rotate(${-2 + rand(1.4)} ${x} ${y})` });
  for (const [i, chars] of lines.entries()) {
    const row = svg('tspan', { x, y: y + i * size * 1.12 });
    for (const ch of chars) {
      const glyph = svg('tspan', { dx: rand(.45), dy: rand(.65), rotate: rand(3), 'font-size': size + rand(.95) });
      glyph.textContent = ch;
      row.append(glyph);
    }
    text.append(row);
  }
  group.append(text);
}

function noteLines(text) {
  const lines = [];
  let row = '', units = 0;
  for (const char of text) {
    const size = /[\x20-\x7e]/.test(char) ? .62 : 1;
    if (units + size > 7 && !/[。？！、，：；]/.test(char)) {
      lines.push(row);
      row = '';
      units = 0;
    }
    row += char;
    units += size;
  }
  lines.push(row);
  return lines;
}

function writeMargin(notes, width, height) {
  const size = 20, step = size * 1.12;
  let edge = 12;
  // Flow down, then back up from the foot, keeping labels off the printed page.
  for (const note of notes.sort((a, b) => a.y - b.y)) {
    note.rows = noteLines(note.text);
    note.height = note.rows.length * step + 20;
    note.top = Math.max(edge, note.y - note.height / 2);
    edge = note.top + note.height;
  }
  edge = height - 8;
  for (const note of notes.toReversed()) {
    note.top = Math.min(note.top, edge - note.height);
    edge = note.top;
  }
  if (edge < 0) return false;
  for (const { rows, top, y, height: h, rand, group, edgeX } of notes) {
    const left = width + 10, cy = top + h / 2;
    const end = Math.min(width - 3, Math.max(width * .56, width * edgeX + 12));
    const bow = Math.min(18, (width - end) * .09);
    stroke(group, `M${left} ${cy} C${width - 20} ${cy - bow} ${width - 2} ${y + bow} ${end} ${y} m8 -4 -8 4 7 5`, '#405572', 1.32);
    let x = left + 9;
    if (rows.length === 1) {
      const length = [...rows[0]].reduce((w, c) => w + (/[\x20-\x7e]/.test(c) ? 11 : 20), 0);
      const rx = Math.min(85, length / 2 + 15), cx = left + rx;
      const bubble = svg('g', { transform: `translate(${cx} ${cy}) rotate(${-2 + rand(1.5)})` });
      const shade = group === notes[0].group ? '#bb8350' : '#6083b2';
      const outline = `M${-rx} 0 C${-rx} -22 ${rx - 6} -26 ${rx} -1 C${rx + 5} 24 ${-rx + 4} 25 ${-rx} ${-1 + rand(2)}`;
      bubble.append(svg('path', { d: outline, fill: shade, 'fill-opacity': .08, stroke: '#403e3b', 'stroke-width': 1.25, pathLength: 1 }));
      for (let px = -rx + 4; px < rx; px += 4) {
        const half = 16 * Math.sqrt(1 - (px / rx) ** 2);
        stroke(bubble, `M${px - half * .36} ${half}l${half * .72 + rand(1)} ${-half * 2}`, shade, 1, .24);
      }
      group.append(bubble);
      x = cx - length / 2;
    }
    handText(group, rows, x, top + size + 8, size, rand);
  }
  return true;
}

export function drawInk(page, marks, animate) {
  page.querySelectorAll('.ink-sheet, .ink-strip').forEach(node => node.remove());
  page.classList.remove('notes-below');
  if (!marks.length) return;
  const width = page.clientWidth, height = page.clientHeight;
  if (!width || !height) return;
  const gutter = parseFloat(getComputedStyle(page).borderRightWidth);
  const layer = svg('svg', { class: `ink-sheet${animate ? ' fresh' : ''}`, viewBox: `0 0 ${width + gutter} ${height}`,
    'aria-hidden': 'true', preserveAspectRatio: 'none' });
  const notes = [];
  marks.forEach((m, i) => {
    const rand = jitter(Math.floor(m.rect[1] * 1e6) + i);
    const group = svg('g', { style: `--delay:${Math.min(i, 5) * 160}ms` });
    trace(group, m, width, height, rand);
    if (m.note) notes.push({ text: m.note.replace(/\s+/g, ' '), y: (m.rect[1] + m.rect[3]) * height / 2,
      edgeX: Math.max(m.rect[2], m.line_end || .95), group, rand });
    layer.append(group);
  });
  page.append(layer);
  if (!notes.length || (gutter && writeMargin(notes, width, height))) return;
  const strip = document.createElement('div');
  strip.className = 'ink-strip';
  strip.textContent = notes.map(n => n.text).join('　·　');
  page.classList.add('notes-below');
  page.append(strip);
}
