import { collections } from './collections.js';
import { openCollection } from './chapter-noteshelf.js';

const shelf = document.querySelector('#shelf-books');
export const shelfFont = document.fonts.load('28px "Desk Hand"', '0123456789');
const hand = getComputedStyle(document.documentElement).getPropertyValue('--desk-hand').trim();
for (const slot of collections) {
  const { title } = slot;
  const xs = slot.face.map(([x]) => x), ys = slot.face.map(([, y]) => y);
  const left = Math.min(...xs), top = Math.min(...ys);
  const width = Math.max(...xs) - left, height = Math.max(...ys) - top;
  const button = Object.assign(document.createElement('button'), { type: 'button', className: 'hotspot book-hotspot', title });
  button.dataset.subject = slot.id;
  button.setAttribute('aria-label', title);
  button.setAttribute('aria-haspopup', 'dialog');
  Object.assign(button.style, {
    left: `${left / 14.4}%`, top: `${top / 9}%`, width: `${width / 14.4}%`, height: `${height / 9}%`,
    clipPath: `polygon(${slot.face.map(([x, y]) => `${100 * (x-left) / width}% ${100 * (y-top) / height}%`).join(',')})`,
  });
  button.addEventListener('click', () => openCollection(slot, button));
  shelf.append(button);
}

// Ink goes inside the original label pockets, clipped to their perspective.
export function paintShelfBinders(g, taken, empty) {
  const slot = collections.find(slot => slot.id === taken);
  if (slot && empty) {
    const [start, ...edge] = slot.face;
    g.save();
    g.beginPath();
    g.moveTo(...start);
    edge.forEach(p => g.lineTo(...p));
    g.closePath();
    g.clip();
    g.drawImage(empty, 0, 0);
    g.restore();
  }
  for (const [index, slot] of collections.entries()) {
    if (empty && taken === slot.id) continue;
    const [[x, y], [right, top], , [bottom, foot]] = slot.card;
    const width = right - x, height = foot - y;
    g.save();
    g.transform(1, (top - y) / width, (bottom - x) / height, 1, x, y);
    if (index === 9) { g.fillStyle = '#cabe9d'; g.fillRect(0, 0, width, height); }
    g.strokeStyle = '#4d392858';
    g.lineWidth = .7;
    g.strokeRect(3, 3, width - 6, height - 6);
    g.textAlign = 'center';
    g.textBaseline = 'middle';
    g.fillStyle = '#7d4032';
    g.font = `28px ${hand}`;
    g.fillText(slot.number, width / 2, height * .52, width - 10);
    g.restore();
  }
}
