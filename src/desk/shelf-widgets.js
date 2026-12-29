const calendar = document.querySelector('#calendar');
const heading = calendar.querySelector('h1');
const body = calendar.querySelector('tbody');
const open = document.querySelector('#show-calendar');
const shelf = document.querySelector('#show-shelf');
const controls = document.querySelector('#shelf-tools');
const scene = document.querySelector('#shelf-scene');
let month;

// Reproject the original render and its clickable objects together. A shared
// perspective makes the uprights straighter without redrawing the materials.
new ResizeObserver(([{ contentRect: { height } }]) => {
  if (!height) return;
  scene.style.transform = `matrix3d(.8425,0,0,0, 0,.833,0,${-.258 / height}, 0,0,1,0, 0,${-.032 * height},0,1)`;
}).observe(document.querySelector('#dd'));

export function setShelfMotion(progress) {
  controls.style.opacity = progress;
  controls.style.transform = progress === 1 ? '' : `translateY(${-8 * (1 - progress)}%)`;
}

export function shelfHotspots(show, settled) {
  shelf.hidden = Boolean(show);
  shelf.setAttribute('aria-expanded', String(show === 'shelf'));
  controls.hidden = show !== 'shelf';
  controls.inert = !settled;
  if (show === 'shelf' && settled) setShelfMotion(1);
}

function monthDays(date) {
  const year = date.getFullYear(), m = date.getMonth();
  const start = new Date(year, m, 1).getDay();
  const end = new Date(year, m + 1, 0).getDate();
  return Array.from({ length: 42 }, (_, i) => i >= start && i < start + end ? i - start + 1 : null);
}

function renderCalendar() {
  const today = new Date();
  const current = today.getFullYear() === month.getFullYear() && today.getMonth() === month.getMonth();
  const days = monthDays(month);
  heading.textContent = `${month.getFullYear()} 年 ${month.getMonth() + 1} 月`;
  body.innerHTML = Array.from({ length: 6 }, (_, row) => `<tr>${days.slice(row * 7, row * 7 + 7).map(day =>
    `<td${current && day === today.getDate() ? ' aria-current="date"' : ''}><span>${day ?? ''}</span></td>`).join('')}</tr>`).join('');
}

open.addEventListener('click', () => {
  const today = new Date();
  month = new Date(today.getFullYear(), today.getMonth(), 1);
  renderCalendar();
  calendar.showModal();
});
calendar.querySelectorAll('[data-step]').forEach(button => button.addEventListener('click', () => {
  month.setMonth(month.getMonth() + Number(button.dataset.step));
  renderCalendar();
}));

// The close-up keeps DEsk's rendered wood, wire binding and old paper edge.
// Match the angle of the two faces already drawn into the shelf photograph.
function paintMiniCalendar(g, date) {
  g.save();
  g.transform(1, 0, .033, 1, 526, 528);
  g.fillStyle = '#ede9e2';
  g.fillRect(2, 0, 147, 96);
  g.fillStyle = '#2c2720';
  g.font = 'bold 22px sans-serif';
  g.fillText(String(date.getMonth() + 1), 8, 22);
  g.font = 'bold 7px sans-serif';
  g.fillStyle = '#933e35';
  g.fillText('月', 37, 13);
  g.fillStyle = '#645b4e';
  g.fillText(`${date.getFullYear()}年`, 37, 22);
  g.textAlign = 'center';
  [...'日一二三四五六'].forEach((day, i) => g.fillText(day, 18 + 19.5 * i, 33));
  g.fillRect(6, 35, 137, .4);
  monthDays(date).forEach((day, i) => {
    if (!day) return;
    const col = i % 7, x = 18 + col * 19.5, y = 44 + Math.floor(i / 7) * 9;
    g.fillStyle = col === 0 ? '#933e35' : col === 6 ? '#324b6c' : '#2c2720';
    g.fillText(day, x, y);
    if (day !== date.getDate()) return;
    g.strokeStyle = '#9f3934';
    g.lineWidth = .7;
    g.beginPath();
    g.ellipse(x, y - 2.5, 6.5, 4.2, 0, 0, Math.PI * 2);
    g.stroke();
  });
  g.restore();
}

function paintAnalog(g, date) {
  g.save();
  g.translate(843, 568);
  g.scale(1, .86);
  g.beginPath();
  g.arc(0, 0, 48.6, 0, 2 * Math.PI);
  g.clip();
  const paper = g.createLinearGradient(0, -48, 0, 48);
  paper.addColorStop(0, '#e9e3d9');
  paper.addColorStop(1, '#d9d5c8');
  g.fillStyle = paper;
  g.fillRect(-49, -49, 98, 98);
  for (let i = 0; i < 60; i++) {
    g.save();
    g.rotate(i * Math.PI / 30);
    g.fillStyle = i % 5 ? '#55504442' : '#514b40';
    g.fillRect(-.55, -46, 1.1, i % 5 ? 2.1 : 5.2);
    g.restore();
  }
  g.font = 'bold 11px Georgia';
  g.textAlign = 'center';
  g.textBaseline = 'middle';
  g.fillStyle = '#35332a';
  for (let i = 1; i <= 12; i++) g.fillText(i, 34 * Math.sin(i * Math.PI / 6), -34 * Math.cos(i * Math.PI / 6));
  const hands = [[date.getHours() * 5 + date.getMinutes() / 12, 25, 1.6, '#2e2b23'],
    [date.getMinutes() + date.getSeconds() / 60, 36, 1.2, '#2e2b23'], [date.getSeconds(), 40, .8, '#962a22']];
  for (const [value, length, width, color] of hands) {
    g.save();
    g.rotate(value * Math.PI / 30);
    g.fillStyle = color;
    g.fillRect(-width / 2, -length, width, length + 5);
    g.restore();
  }
  g.restore();
}

export function paintShelfWidgets(context, date = new Date()) {
  paintMiniCalendar(context, date);
  paintAnalog(context, date);
}
