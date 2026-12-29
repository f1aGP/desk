import { clamp, smooth } from '../vendor/binder-motion.js';

// DEsk's fold sprites contain editor text. Fold the live reader instead:
// bottom up, right over left, then repeat on the smaller piece of paper.
export function foldPaper(dialog, packet, timing) {
  const paper = dialog.querySelector('.reader-paper');
  const from = dialog.getBoundingClientRect(), to = packet.getBoundingClientRect();
  const layer = document.createElement('div');
  layer.className = 'paper-fold';
  layer.setAttribute('aria-hidden', 'true');
  const stack = document.createElement('div'), flap = document.createElement('div');
  const label = packet.querySelector('strong').cloneNode(true);
  layer.append(stack, flap, label);
  dialog.append(layer);
  const landing = `translate(${to.x - from.x}px,${to.y - from.y}px) scale(${4 * to.width / from.width},${4 * to.height / from.height})`;
  return {
    frames: [
      { transform: 'none' },
      { transform: 'translate(5%,7%) rotate(-2deg)', offset: .55, easing: 'ease-in-out' },
      { transform: landing, offset: .96 }, { transform: landing },
    ],
    draw(t) {
      const progress = Math.min(4, t * 4 / timing.done);
      const step = Math.min(3, Math.floor(progress)), vertical = step % 2 === 0;
      const w = 100 / 2 ** Math.floor(step / 2), h = 100 / 2 ** Math.ceil(step / 2);
      const angle = Math.PI * smooth(progress - step);
      const visible = (1 + Math.max(0, Math.cos(angle))) / 2;
      const clip = `inset(0 ${100 - w * (vertical ? 1 : visible)}% ${100 - h * (vertical ? visible : 1)}% 0 round 3px)`;
      paper.style.clipPath = clip;
      stack.style.clipPath = clip;
      stack.hidden = !step;
      flap.hidden = angle < Math.PI / 2;
      flap.style.width = `${vertical ? w : w / 2}%`;
      flap.style.height = `${vertical ? h / 2 : h}%`;
      flap.style.transformOrigin = vertical ? 'bottom' : 'right';
      flap.style.transform = `perspective(1500px) rotate${vertical ? 'X' : 'Y'}(${(vertical ? -1 : 1) * (Math.PI - angle)}rad)`;
      flap.style.filter = `brightness(${1 - .32 * Math.sin(angle)})`;
      label.style.opacity = smooth((t - .79) / .08);
    },
    remove() { layer.remove(); paper.style.removeProperty('clip-path'); },
  };
}

// Creases share vertices so the outline contracts with the facets. A fixed seed
// keeps the ridges stable between frames; draw once at full compression for flight.
export function crumplePaper(dialog, squeeze, duration) {
  const paper = dialog.querySelector('.reader-paper');
  const canvas = document.createElement('canvas');
  canvas.className = 'paper-crumple';
  canvas.setAttribute('aria-hidden', 'true');
  const width = dialog.clientWidth, height = dialog.clientHeight;
  const scale = Math.min(1, 1280 / Math.max(width, height));
  canvas.width = Math.ceil(width * scale);
  canvas.height = Math.ceil(height * scale);
  const ctx = canvas.getContext('2d');
  ctx.scale(scale, scale);
  dialog.append(canvas);
  const radius = Math.min(86, width * .17, height * .16);
  let seed = 37;
  const noise = () => (seed = seed * 16807 % 2147483647) / 2147483647 - .5;
  const cols = 16, rows = 12;
  const points = [], faces = [];
  for (let j = 0; j <= rows; j++) for (let i = 0; i <= cols; i++) {
    const u = 2 * (i + (i && i < cols ? noise() * .8 : 0)) / cols - 1;
    const v = 2 * (j + (j && j < rows ? noise() * .8 : 0)) / rows - 1;
    const x = u * Math.sqrt(1 - v * v / 2), y = v * Math.sqrt(1 - u * u / 2);
    const p = { u, v, x: x + noise() * .27, y: y + noise() * .27,
      z: Math.sqrt(Math.max(0, 1 - x * x - y * y)) + noise() * .46 };
    if (i && j) {
      const a = points.at(-cols - 2), b = points.at(-cols - 1), c = points.at(-1);
      if (noise() < 0) faces.push([a, b, p], [a, p, c]);
      else faces.push([a, b, c], [b, p, c]);
    }
    points.push(p);
  }
  const depth = face => face[0].z + face[1].z + face[2].z;
  faces.sort((a, b) => depth(a) - depth(b));
  let complete = false;
  return {
    frames: [
      { transform: 'none' },
      { transform: 'rotate(-6deg)', offset: squeeze / duration, easing: 'cubic-bezier(.4,0,.8,.7)' },
      { transform: 'translate(-22vw,-12vh) rotate(-135deg) scale(1.15)', offset: .71 },
      { transform: `translate(calc(-50vw - ${2 * radius}px),-5vh) rotate(-310deg)` },
    ],
    draw(t) {
      if (complete) return;
      const k = smooth(t * duration / squeeze);
      complete = k === 1;
      const w = width * (1 - k) / 2, h = height * (1 - k) / 2;
      const bend = smooth(k * 1.65);
      paper.style.transform = `scale(${Math.max(0, 1 - k * 1.3)})`;
      paper.style.opacity = 1 - smooth(k * 1.9);
      canvas.style.opacity = smooth(k * 3.2);
      ctx.clearRect(0, 0, width, height);
      for (const p of points) {
        p.px = width / 2 + (p.u + (p.x - p.u) * bend) * w + p.x * radius * k;
        p.py = height / 2 + (p.v + (p.y - p.v) * bend) * h + p.y * radius * k;
      }
      for (const [a, b, c] of faces) {
        const light = clamp(.68 + (b.z - c.z) * 1.45 - (a.y - a.x) * .17);
        const shade = Math.round(242 + (light * 130 - 115) * k);
        ctx.fillStyle = ctx.strokeStyle = `rgb(${shade},${shade - 4},${shade - 13})`;
        ctx.beginPath(); ctx.moveTo(a.px, a.py); ctx.lineTo(b.px, b.py); ctx.lineTo(c.px, c.py);
        ctx.closePath(); ctx.stroke(); ctx.fill();
      }
    },
    remove() { canvas.remove(); paper.style.removeProperty('opacity'); paper.style.removeProperty('transform'); },
  };
}
