// Browser port of DEsk draw.c (MIT): op_ease/op_pose_at, binder_angle,
// binder_settle and binder_fade. DOM/CSS replaces Cairo's projected faces.
export const clamp = value => Math.min(1, Math.max(0, value));
export const smooth = value => { const t = clamp(value); return t * t * (3 - 2 * t); };
export const ease = (from, to, value) => {
  const t = clamp((value - from) / (to - from));
  return t ** 3 * (t * (t * 6 - 15) + 10);
};

export function pose(t) {
  const take = ease(0, .36, t);
  const turn = ease(.20, .54, t);
  const open = ease(.52, 1, t);
  return { take, turn, open, settle: clamp((open - .38) / .62) };
}

export function sheetAngle(i) {
  return i < 0 ? -1.05 * smooth(-i) : .62 * (1 - Math.exp(-i / 3.1));
}

export function sheetSettle(i, open) {
  const delay = .06;
  const t = clamp(open * (1 + delay * 8) - delay * Math.max(i, 0));
  return smooth(t / .78) + (t > .55 ? .05 * Math.sin(Math.PI * (t - .55) / .45) : 0);
}

export const sheetFade = i => i < 0 ? 1 - smooth((-i - .45) / .55) : 1;

export function animate(ms, draw, done = () => {}) {
  if (matchMedia('(prefers-reduced-motion: reduce)').matches) { draw(1); done(); return; }
  const start = performance.now();
  draw(0);
  const tick = now => {
    const t = clamp((now - start) / ms);
    draw(t);
    if (t < 1) requestAnimationFrame(tick);
    else done();
  };
  requestAnimationFrame(tick);
}
