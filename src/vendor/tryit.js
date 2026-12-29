// DEsk official browser demo (MIT); see docs/assets.md for its pinned source.
import './common-manifest.js';
import './zh-manifest.js';
import { paintShelfWidgets, setShelfMotion, shelfHotspots } from '../desk/shelf-widgets.js';
import { paintShelfBinders, shelfFont } from '../binder/book-shelf.js';

const $ = (selector) => document.querySelector(selector);
const REDUCE = matchMedia('(prefers-reduced-motion: reduce)').matches;

// ---------- Try it: DEsk's own pictures, put together the way DEsk does ----------
// Everything drawn here was drawn by DEsk (v0.1.4): the room, the paper, the
// corner, the fold, the crumple, the drawer, the clock's digits, the moves to
// the bookcase and the Control Panel. The programs on the
// paper are photographs of them on DEsk. What this script adds is only what
// the compositor does with those pictures -- where they go, and when -- in
// its own numbers (wm.c: curls_tick, shadow_sync, sheet_tick_one,
// throws_tick, drawer_tick, film_play). The pictures and their manifests are
// made in the lab (render/build.py).
(() => {
  const dd = $("#dd"), cv = $("#dd-canvas"), g = cv.getContext("2d");
  const shelfContext = $('#shelf-canvas').getContext('2d');
  let lastShelfFrame;
  const W = 1440, H = 900, PAD = 24, SP = 56, TITLE_H = 46;
  const BASE = `${import.meta.env.BASE_URL}tryit/`;
  const MAX_RECT = [0, 86, 1440, 814];
  const clampn = (v, a, b) => v < a ? a : v > b ? b : v;
  const smooth = t => (t = clampn(t, 0, 1), t * t * (3 - 2 * t));
  const now = () => performance.now() / 1000;
  // springs, underdamped, as the compositor's drawer_ease and look_ease
  const spring = (u, Z, Wn) => {
    if (u >= 1) return 1;
    u = clampn(u, 0, 1);
    const wd = Wn * Math.sqrt(1 - Z * Z);
    return 1 - Math.exp(-Z * Wn * u) * (Math.cos(wd * u) + (Z * Wn / wd) * Math.sin(wd * u));
  };
  const drawerEase = u => spring(u, 0.80, 12);
  const lookEase = u => spring(u, 0.74, 8.5);
  // motion turned down: every move a cut, as at 2D Fallback
  const CUT = typeof REDUCE !== "undefined" && REDUCE;
  const FOLD_DUR = CUT ? 0.0001 : 1.10;

  // ----- pictures -----
  const imgs = new Map();
  function pic(src) {
    let i = imgs.get(src);
    if (!i) {
      i = new Image();
      i.decoding = "async";
      i.onload = () => { i.ok = true; wake(); };
      i.src = BASE + src;
      imgs.set(src, i);
    }
    return i.ok ? i : null;
  }
  let man = null, com = null;
  function load() {
    ({ common: com, zh: man } = window.DESK_TRYIT);
    // what the desk shows at once, before anything is touched
    [com.room, com.drawer_band, com.clock.digits, man.clock.face, man.clock.keys,
      man.overlays.console.src, man.overlays.allapps.src].forEach(pic);
    for (const n of ON_DESK) { const m = man.sheets[n]; [m.f, m.u, m.shadow, m.curl.src].forEach(pic); }
    [man.views.shelf, 'zh/shelf-empties.webp', 'zh/shelf-no-memo.webp'].forEach(pic);
  }
  // a sheet's pictures for what may come next, asked for ahead of time
  function prefetch(m, what) {
    if (what === "corner") [m.curl.src, m.fold.src, m.throw.src, m.max, m.maxshadow, m.maxcurl.src].forEach(pic);
    else [m.f, m.u, m.shadow, m.curl.src].forEach(pic);
  }

  // ----- the desk -----
  const ON_DESK = ["editor", "calc"];
  const S = {};
  function reset() {
    S.drawer = { t: 0, from: 0, to: 0, start: 0, dur: 1, moving: false };
    S.look = { which: 'shelf', t: 1, from: 1, to: 1, start: 0, dur: 1, moving: false };
    S.sheets = [];
    S.hot = -1;
    S.wake = 0;
    S.drag = null;
    S.pointer = null;
    if (!man) return;
    for (const n of ON_DESK) S.sheets.push(sheet(n));
    focus(S.sheets[0]);
    wake();
  }
  function sheet(name) {
    const m = man.sheets[name];
    return {
      name, m, x: m.at[0], y: m.at[1], w: m.w, h: m.h, phase: "idle",
      max: 0, maxFrom: 0, maxTo: 0, maxStart: 0, appear: 1,
      curl: { s: m.curl.rest, v: 0, near: false, hoverAt: 0, hot: -1, act: -1, actAt: 0, done: false },
      sh: { lx: 0, ly: 0, vx: 0, vy: 0, held: 0, px: null, py: null },
      slot: -1, at: 0,
    };
  }
  const live = s => s.phase === "idle";
  function front(s) {
    S.sheets = S.sheets.filter(x => x !== s);
    S.sheets.push(s);
  }
  function focus(s) {
    if (s) front(s);
    S.focus = s || [...S.sheets].reverse().find(live) || null;
  }
  // where a sheet is, opened out or not, or on its way between
  function rectOf(s) {
    const e = smooth(s.max);
    return [s.x + (MAX_RECT[0] - s.x) * e, s.y + (MAX_RECT[1] - s.y) * e,
      s.w + (MAX_RECT[2] - s.w) * e, s.h + (MAX_RECT[3] - s.h) * e];
  }
  const curlSet = s => s.max > 0.5 ? s.m.maxcurl : s.m.curl;

  // ----- the lamp's shadows (shadow_dir, shadow_sync) -----
  function shadowOffset(cx, cy, lift) {
    const L = man.lamp, dx = cx - L.x, dy = cy - L.y, len = Math.hypot(dx, dy);
    if (len < 1e-6) return [0, 0];
    const k = lift * clampn(len / L.h, L.kmin, L.kmax);
    return [dx / len * k, dy / len * k];
  }
  function shadowTick(s, dt) {
    const sh = s.sh, [x, y] = rectOf(s);
    if (sh.px !== null) {
      sh.lx = clampn(sh.lx - (x - sh.px) * 0.62, -34, 34);
      sh.ly = clampn(sh.ly - (y - sh.py) * 0.62, -34, 34);
    }
    sh.px = x; sh.py = y;
    const K = 210, C = 2 * 14.49 * 0.52;
    if (dt > 0) {
      sh.vx += (-K * sh.lx - C * sh.vx) * dt;
      sh.vy += (-K * sh.ly - C * sh.vy) * dt;
      sh.lx += sh.vx * dt;
      sh.ly += sh.vy * dt;
      const want = S.drag && S.drag.s === s && S.drag.moved ? 1 : 0;
      sh.held += (want - sh.held) * clampn(dt * 9, 0, 1);
    }
    return Math.abs(sh.lx) > 0.12 || Math.abs(sh.ly) > 0.12 || Math.abs(sh.vx) > 1 ||
      Math.abs(sh.vy) > 1 || (sh.held > 0.004 && !(S.drag && S.drag.s === s)) || (S.drag && S.drag.s === s && sh.held < 0.996);
  }

  // ----- the corner (curls_tick) -----
  function curlTick(s, dt, t) {
    const c = s.curl, set = curlSet(s), open = set.open, rest = set.rest;
    if (!c.near && c.hoverAt > 0 && t - c.hoverAt >= 0.5) { c.near = true; c.hoverAt = 0; }
    let to = c.near ? open : (c.hoverAt > 0 ? rest * 1.7 : rest);
    if (c.act >= 0) {
      const e = t - c.actAt;
      if (c.act === 0) {
        // turned further, as if to fold the sheet in -- then it is
        to = open * 1.55;
        if (e > 0.20) { Object.assign(c, { act: -1, near: false, hot: -1, s: rest, v: 0 }); foldAway(s); return true; }
      } else if (c.act === 1) {
        // laid flat, and the sheet opens out
        to = rest * 0.15;
        if (e > 0.16) { Object.assign(c, { act: -1, near: false, hot: -1 }); toggleMax(s); to = curlSet(s).rest; }
      } else {
        // peeled right back, the way a sheet is torn off a pad
        to = open * 1.9;
        if (e > 0.22 && !c.done) { c.done = true; throwAway(s); return true; }
      }
    }
    const k = 240, cc = 2 * 0.60 * 15.49;
    c.v += (k * (to - c.s) - cc * c.v) * dt;
    c.s += c.v * dt;
    if (CUT) { c.s = to; c.v = 0; }
    if (Math.abs(to - c.s) < 0.15 && Math.abs(c.v) < 2) { c.s = to; c.v = 0; return c.act >= 0 || c.hoverAt > 0; }
    return true;
  }
  // the picture of the corner nearest a size, lit or not
  function curlFrame(set, sz, hot) {
    if (hot >= 0 && Math.abs(sz - set.open) < 10) {
      const hs = set.hot_sizes.reduce((a, b) => Math.abs(b - sz) < Math.abs(a - sz) ? b : a);
      return [hs, set.rects[hs + ":" + hot]];
    }
    const s = set.sizes.reduce((a, b) => Math.abs(b - sz) < Math.abs(a - sz) ? b : a);
    return [s, set.rects[s + ":-1"]];
  }
  // what is under the pointer on a sheet's corner: the fold, the turned-up
  // flap and which instruction on it
  function cornerAt(s, px, py) {
    const [x, y, w] = rectOf(s), set = curlSet(s), c = s.curl;
    const dx = x + w - px, ly = py - y;
    const onFold = dx >= -6 && dx <= set.rest * 2.6 && ly >= -6 && ly <= set.rest * 2.6;
    const near = dx >= -6 && dx <= set.open * 1.30 && ly >= -6 && ly <= set.open * 1.30;
    let hot = -1;
    if (c.near && near) {
      const B = set.box, lx = px - (x + w - B);
      set.items.forEach((r, i) => { if (lx >= r[0] && lx < r[0] + r[2] && ly >= r[1] && ly < r[1] + r[3]) hot = i; });
    }
    return { onFold, near, hot };
  }

  // ----- folding away, opening out, throwing away -----
  const SLOT_Y = () => 86 + (900 - 86 - 32);
  function slotXY(m, k) {
    const [pw, ph] = m.fold.packet_size, per = Math.max(1, Math.floor((W - 48) / (pw + 18)));
    return [36 + (k % per) * (pw + 18), SLOT_Y() - ph - 18 - Math.floor(k / per) * (ph + 16)];
  }
  function foldAway(s) {
    if (s.max > 0) { s.max = 0; s.maxTo = 0; }
    const used = new Set(S.sheets.filter(x => x.phase === "parked" || x.phase === "fold").map(x => x.slot));
    let k = 0;
    while (used.has(k)) k++;
    s.slot = k;
    s.x0 = s.x; s.y0 = s.y;
    [s.x1, s.y1] = slotXY(s.m, k);
    s.phase = "fold";
    s.at = now();
    front(s);
    focus(null);
  }
  function openOut(s) {
    s.phase = "unfold";
    s.at = now();
    front(s);
  }
  function toggleMax(s) {
    s.maxFrom = s.max;
    s.maxTo = s.maxTo > 0.5 ? 0 : 1;
    s.maxStart = now();
    focus(s);
  }
  function throwAway(s) {
    s.phase = "throw";
    s.at = now();
    s.dx = s.x - s.m.at[0];
    s.dy = s.y - s.m.at[1];
    focus(null);
  }

  // ----- the drawer (drawer_toggle, drawer_tick) -----
  function drawerToggle(want) {
    const d = S.drawer, to = want === undefined ? (d.t > 0.5 ? 0 : 1) : want ? 1 : 0;
    if (d.to === to && d.moving) return;
    d.from = d.t; d.to = to;
    d.dur = CUT ? 0.0001 : 0.54 * Math.max(Math.abs(to - d.t), 0.28);
    d.start = now();
    d.moving = true;
    if (to < 0.5) S.hot = -1;
    if (to > 0.5) for (const n of man.drawer.open) if (n) prefetch(man.sheets[n]);
    wake();
  }
  const slide = () => man.drawer_band * clampn(S.drawer.t, -0.06, 1.06);

  // ----- the moves to the bookcase and Control Panel -----
  const LOOK_DUR = { shelf: 0.80, console: 0.84 };
  function lookTo(which) {
    const L = S.look;
    if (which) {
      if (S.drawer.t > 0.004) drawerToggle(false);
      L.which = which;
      if (which === 'console') pic(com.films.console.src);
      pic(man.views[which]);
    }
    L.from = L.t; L.to = which ? 1 : 0;
    L.dur = CUT ? 0.0001 : LOOK_DUR[L.which] * Math.max(Math.abs(L.to - L.t), 0.30);
    L.start = now();
    L.moving = true;
    if (L.which === 'shelf') setShelfMotion(clampn(L.t, 0, 1));
    shelfHotspots(L.which, false);
    wake();
  }


  // ----- drawing -----
  const clockCv = document.createElement("canvas");
  let clockKey = "";
  function clockPicture() {
    const c = man.clock, d = new Date();
    const hh = String(d.getHours()).padStart(2, "0"), mm = String(d.getMinutes()).padStart(2, "0"),
      ss = String(d.getSeconds()).padStart(2, "0");
    const want = { h1: +hh[0], h2: +hh[1], colon: d.getSeconds() % 2 ? 0 : 1, m1: +mm[0], m2: +mm[1], s1: +ss[0], s2: +ss[1] };
    const key = Object.values(want).join("");
    const face = pic(c.face), digits = pic(com.clock.digits);
    if (!face || !digits) return null;
    if (key === clockKey) return clockCv;
    const [fx, fy, fw, fh] = c.face_at;
    clockCv.width = fw; clockCv.height = fh;
    const k = clockCv.getContext("2d");
    k.clearRect(0, 0, fw, fh);
    k.drawImage(face, 0, 0);
    // each digit's cell replaced, not drawn over: the glass is in the cell
    for (const [name, v] of Object.entries(want)) {
      const p = com.clock.places[name], i = p.digits.indexOf(v);
      if (i < 0) continue;
      k.clearRect(p.x - fx, 0, p.w, com.clock.cell_h);
      k.drawImage(digits, i * p.w, p.sy, p.w, com.clock.cell_h, p.x - fx, 0, p.w, com.clock.cell_h);
    }
    clockKey = key;
    return clockCv;
  }
  function draw(atlas, r, x, y, w, h, a) {
    const im = pic(atlas);
    if (!im || !r) return false;
    if (a !== undefined) g.globalAlpha = a;
    g.drawImage(im, r[0], r[1], r[2], r[3], x, y, w ?? r[2], h ?? r[3]);
    g.globalAlpha = 1;
    return true;
  }
  function drawSheet(s) {
    const [x, y, w, h] = rectOf(s), m = s.m, e = smooth(s.max);
    const foc = S.focus === s;
    // its shadow, under it, leaning away from the lamp
    const sh = s.sh, [ox, oy] = shadowOffset(x + w / 2, y + h / 2, 44 + 38 * sh.held);
    const grow = 1 + 0.045 * sh.held;
    const shadows = e < 1 ? [[m.shadow, 1 - e]] : [];
    if (e > 0) shadows.push([m.maxshadow, e]);
    for (const [src, a] of shadows) {
      const im = pic(src);
      if (!im) continue;
      const dw = (w + SP * 2) * grow, dh = (h + SP * 2) * grow;
      g.globalAlpha = a * (1 - 0.22 * sh.held) * s.appear;
      g.drawImage(im, x - SP + ox + sh.lx - (dw - (w + SP * 2)) / 2, y - SP + oy + sh.ly - (dh - (h + SP * 2)) / 2, dw, dh);
    }
    g.globalAlpha = 1;
    // the sheet, its corner cut where the flap is turned
    const set = curlSet(s), [cs, cr] = curlFrame(set, s.curl.s, s.curl.near ? s.curl.hot : -1);
    g.save();
    g.beginPath();
    g.moveTo(x - PAD, y - PAD);
    g.lineTo(x + w - cs, y - PAD);
    g.lineTo(x + w - cs, y);
    g.lineTo(x + w, y + cs);
    g.lineTo(x + w + PAD, y + cs);
    g.lineTo(x + w + PAD, y + h + PAD);
    g.lineTo(x - PAD, y + h + PAD);
    g.closePath();
    g.clip();
    const faces = [];
    if (e < 1) faces.push([foc ? m.f : m.u, 1 - e, s.w, s.h]);
    if (e > 0) faces.push([m.max, e, MAX_RECT[2], MAX_RECT[3]]);
    for (const [src, a, fw, fh] of faces) {
      const im = pic(src) || pic(m.f);
      if (!im) continue;
      g.globalAlpha = a * s.appear;
      const kx = w / fw, ky = h / fh;
      g.drawImage(im, x - PAD * kx, y - PAD * ky, im.width * kx, im.height * ky);
    }
    g.globalAlpha = 1;
    g.restore();
    if (cr) {
      const B = Math.ceil(Math.max(cs, 1) * 1.12 + 18);
      draw(set.src, cr, x + w - B, y, B, B, s.appear);
    }
  }
  function drawFold(s, t) {
    const f = s.m.fold, n = f.frames.length, fr = f.frames[clampn(Math.round(t * (n - 1)), 0, n - 1)];
    const travel = smooth((t - 0.55) / 0.45);
    const x = s.x0 + (s.x1 - s.x0) * travel, y = s.y0 + (s.y1 - s.y0) * travel;
    if (!draw(f.src, fr.r, x + fr.dx, y + fr.dy)) {
      // not here yet: the sheet as it was, rather than nothing
      if (t < 0.5) drawSheet(Object.assign({}, s, { phase: "idle" }));
    }
  }
  function drawThrow(s, t) {
    const f = s.m.throw, frs = f.frames;
    const i = frs.findIndex(fr => fr.t > t) - 1;
    const fr = frs[i < 0 ? frs.length - 1 : i];
    if (!fr) return;
    draw(f.src, fr.r, fr.x + s.dx, fr.y + s.dy, fr.w ?? fr.r[2], fr.h ?? fr.r[3]);
  }
  function drawDesk(ox, oy) {
    const sl = slide();
    g.save();
    g.translate(ox, oy);
    // the room and what is laid over it slide up with the drawer
    g.save();
    g.translate(0, -sl);
    const room = pic(com.room);
    if (room) g.drawImage(room, 0, 0);
    const ck = clockPicture();
    if (ck) {
      const [fx, fy] = man.clock.face_at;
      g.drawImage(ck, fx, fy);
      if (S.wake > 0.01) draw(man.clock.keys, [0, 0, man.clock.keys_at[2], man.clock.keys_at[3]],
        man.clock.keys_at[0], man.clock.keys_at[1], undefined, undefined, S.wake);
    }
    g.restore();
    // the shade the open drawer throws over the desk (twice: the room and
    // what lies on it, as the compositor lays them)
    const a = 0.42 * smooth(S.drawer.t), A = 1 - (1 - a) * (1 - a);
    if (A > 0.002) {
      g.fillStyle = `rgba(5,4,2,${A.toFixed(3)})`;
      g.fillRect(0, 0, W, H - sl);
    }
    g.save();
    g.translate(0, -sl);
    const panel = man.overlays.console;
    draw(panel.src, [0, 0, panel.at[2], panel.at[3]], panel.at[0], panel.at[1]);
    g.restore();
    // the drawer, coming up from below by the same distance
    if (sl > 0.5) {
      const band = pic(com.drawer_band), by = H - sl;
      if (band) g.drawImage(band, 0, by);
      if (S.hot >= 0) {
        const r = man.drawer.hot[S.hot];
        draw(man.drawer.src, man.drawer.rects[String(S.hot)], r[0], by + r[1]);
      }
    }
    g.save();
    g.translate(0, -sl);
    // folded away, lying under the windows
    for (const s of S.sheets) if (s.phase === "parked") drawFold(s, 1);
    for (const s of S.sheets) if (live(s)) drawSheet(s);
    const t = now();
    for (const s of S.sheets) {
      if (s.phase === "fold") drawFold(s, clampn((t - s.at) / FOLD_DUR, 0, 1));
      else if (s.phase === "unfold") drawFold(s, 1 - clampn((t - s.at) / FOLD_DUR, 0, 1));
      else if (s.phase === "throw") drawThrow(s, t - s.at);
    }
    g.restore();
    // the plate at the screen's edge stays where it is
    const o = man.overlays.allapps;
    draw(o.src, [0, 0, o.at[2], o.at[3]], o.at[0], o.at[1]);
    if (A > 0.002) {
      g.fillStyle = `rgba(5,4,2,${A.toFixed(3)})`;
      g.fillRect(o.at[0], o.at[1], o.at[2], o.at[3]);
    }
    g.restore();
  }
  function drawShelf() {
    const t = clampn(S.look.t, 0, 1);
    if (t < 1) drawDesk(0, 96 * t);
    const view = pic(man.views.shelf);
    const memoPatch = pic('zh/shelf-no-memo.webp');
    if (!view || !memoPatch) { setShelfMotion(0); return; }
    setShelfMotion(t);
    const date = new Date();
    const empty = S.taken && pic('zh/shelf-empties.webp');
    const key = `${Math.floor(date.getTime() / 1000)}:${S.taken}:${Boolean(empty)}`;
    if (lastShelfFrame === key) return;
    lastShelfFrame = key;
    shelfContext.drawImage(view, 0, 0);
    shelfContext.drawImage(memoPatch, 331, 480);
    paintShelfBinders(shelfContext, S.taken, empty);
    paintShelfWidgets(shelfContext, date);
  }

  function drawLook() {
    const L = S.look;
    if (L.which === 'shelf') { drawShelf(); return; }
    const f = com.films[L.which], st = f.steps;
    const t = clampn(L.t, 0, 1), s = st[clampn(Math.round(t * (st.length - 1)), 0, st.length - 1)];
    const settled = !L.moving && L.t >= 0.999;
    if (!settled) drawDesk(s.ddx, s.ddy);
    const strip = pic(f.src);
    if (strip && !settled) {
      g.globalAlpha = s.in;
      g.drawImage(strip, 0, s.f * f.fh, f.fw, f.fh, s.a[0], s.a[1], s.a[2], s.a[3]);
      if (s.f + 1 < f.frames) {
        g.globalAlpha = s.in * s.mix;
        g.drawImage(strip, 0, (s.f + 1) * f.fh, f.fw, f.fh, s.b[0], s.b[1], s.b[2], s.b[3]);
      }
      g.globalAlpha = 1;
    }
    const view = pic(man.views[L.which]);
    if (view && (settled || s.over > 0)) {
      g.globalAlpha = settled ? 1 : s.over;
      g.drawImage(view, settled ? 0 : s.dx, settled ? 0 : s.dy);
      g.globalAlpha = 1;
    }
  }
  function paint() {
    g.fillStyle = "#120a05";
    g.fillRect(0, 0, W, H);
    if (!man || !pic(com.room)) return;
    if (S.look.t > 0.0005 || S.look.moving) drawLook();
    else drawDesk(0, 0);
  }

  // ----- time -----
  let raf = 0, last = 0, visible = false, started = false;
  function wake() { if (!raf && visible) raf = requestAnimationFrame(frame); }
  function frame() {
    raf = 0;
    const t = now(), dt = last ? clampn(t - last, 0, 0.05) : 0;
    last = t;
    let busy = false;
    if (man) {
      const d = S.drawer;
      if (d.moving) {
        const u = clampn((t - d.start) / d.dur, 0, 1);
        d.t = d.from + (d.to - d.from) * drawerEase(u);
        if (u >= 1) { d.t = d.to; d.moving = false; }
        busy = true;
      }
      const L = S.look;
      if (L.moving) {
        const u = clampn((t - L.start) / L.dur, 0, 1);
        L.t = L.from + (L.to - L.from) * (L.which === 'shelf' ? smooth(u) : lookEase(u));
        if (u >= 1) {
          L.t = L.to; L.moving = false;
          if (L.to < 0.5) L.which = null;
          dd.dataset.view = L.which || 'desk';
          shelfHotspots(L.which, true);
        }
        busy = true;
      }
      for (const s of [...S.sheets]) {
        if (s.phase === "idle") {
          if (curlTick(s, dt, t)) busy = true;
          if (s.phase !== "idle") { busy = true; continue; }
          if (shadowTick(s, dt)) busy = true;
          if (s.maxStart && !CUT && t - s.maxStart < 0.42) {
            s.max = s.maxFrom + (s.maxTo - s.maxFrom) * smooth((t - s.maxStart) / 0.40);
            busy = true;
          } else s.max = s.maxTo;
          if (s.appear < 1) { s.appear = CUT ? 1 : Math.min(1, s.appear + dt / 0.22); busy = true; }
        } else if (s.phase === "fold") {
          busy = true;
          if (t - s.at >= FOLD_DUR) { s.phase = "parked"; focus(null); }
        } else if (s.phase === "unfold") {
          busy = true;
          if (t - s.at >= FOLD_DUR) {
            s.phase = "idle"; s.slot = -1; s.x = s.x0; s.y = s.y0;
            s.sh.px = null;
            focus(s);
          }
        } else if (s.phase === "throw") {
          busy = true;
          const fr = s.m.throw.frames;
          if (CUT || t - s.at > fr[fr.length - 1].t + 0.04) S.sheets = S.sheets.filter(x => x !== s);
        }
      }
      const wakeTo = S.pointer && S.drawer.t < 0.05 && !S.look.which &&
        S.pointer.x > 444 && S.pointer.x < 1044 && S.pointer.y < 140 ? 1 : 0;
      if (Math.abs(S.wake - wakeTo) > 0.01) { S.wake += (wakeTo - S.wake) * clampn(dt * 8, 0, 1); busy = true; }
    }
    paint();
    if (busy) wake();
    else last = 0;
  }
  document.addEventListener('desk:binder', event => { S.taken = event.detail; wake(); });
  // Canvas ink doesn't repaint itself when the webfont finishes loading.
  const redrawShelf = () => { lastShelfFrame = undefined; wake(); };
  shelfFont.then(redrawShelf, redrawShelf);
  // the clock's seconds
  setInterval(() => { if (visible && man) wake(); }, 1000);

  // ----- the hand -----
  function stageXY(e) {
    const r = cv.getBoundingClientRect();
    return { x: (e.clientX - r.left) * W / r.width, y: (e.clientY - r.top) * H / r.height };
  }
  // what is under a point on the desk, top first
  function under(p) {
    if (!man || S.look.which) return { what: "look" };
    const sl = slide();
    const o = man.overlays.allapps;
    if (p.x >= o.at[0] - 4 && p.y <= o.at[1] + o.at[3] + 4) return { what: "allapps" };
    if (S.drawer.t > 0.5) {
      const by = H - sl;
      if (p.y >= by) {
        let hot = -1;
        man.drawer.hot.forEach((r, i) => { if (p.x >= r[0] && p.x < r[0] + r[2] && p.y >= by + r[1] && p.y < by + r[1] + r[3]) hot = i; });
        return { what: hot >= 0 ? "item" : "drawer", hot };
      }
    }
    const dy = p.y + sl;            // on the desk, which may have slid up
    const q = { x: p.x, y: dy };
    for (let i = S.sheets.length - 1; i >= 0; i--) {
      const s = S.sheets[i];
      if (!live(s)) continue;
      const [x, y, w, h] = rectOf(s), c = cornerAt(s, q.x, q.y);
      if (c.near && s.curl.near) return { what: "corner", s, hot: c.hot };
      if (q.x < x || q.x >= x + w || q.y < y || q.y >= y + h) continue;
      if (c.onFold) return { what: "fold", s };
      if (q.y < y + TITLE_H) return { what: "title", s };
      return { what: "body", s };
    }
    for (const s of S.sheets) {
      if (s.phase !== "parked") continue;
      const [pw, ph] = s.m.fold.packet_size;
      if (q.x >= s.x1 && q.x < s.x1 + pw && q.y >= s.y1 && q.y < s.y1 + ph) return { what: "packet", s };
    }
    if (S.drawer.t > 0.5) return { what: "desk-shut" };
    const pull = Math.max(man.pull_h, 26 * W / cv.getBoundingClientRect().width);
    if (p.y >= H - pull) return { what: "pull" };
    const k = man.overlays.console.at;
    if (dy < 86 && p.x >= k[0] - 10 && p.x < k[0] + k[2] + 40) return { what: "console" };
    return { what: "desk" };
  }
  const CURSOR = { title: "grab", fold: "pointer", corner: "pointer", item: "pointer", pull: "pointer",
    allapps: "pointer", console: "pointer", packet: "pointer", look: "pointer", "desk-shut": "pointer" };

  function hover(p) {
    S.pointer = p;
    const u = under(p);
    const t = now();
    // the corners: stirred on the fold, turned up after a moment there
    for (const s of S.sheets) {
      if (!live(s)) continue;
      const sl = slide(), c = cornerAt(s, p.x, p.y + sl);
      const mine = (u.s === s);
      if (s.curl.near && !(mine && (u.what === "corner" || c.near)) && s.curl.act < 0) { s.curl.near = false; s.curl.hot = -1; }
      if (mine && u.what === "fold" && !s.curl.near) { if (!s.curl.hoverAt) { s.curl.hoverAt = t; prefetch(s.m, "corner"); } }
      else s.curl.hoverAt = 0;
      if (mine && u.what === "corner" && s.curl.act < 0) s.curl.hot = u.hot;
    }
    S.hot = u.what === "item" ? u.hot : -1;
    cv.style.cursor = S.drag ? "grabbing" : CURSOR[u.what] || "default";
    wake();
  }

  cv.addEventListener("pointermove", e => {
    if (!man) return;                   // the desk isn't loaded yet
    const p = stageXY(e);
    if (S.drag) {
      const d = S.drag, dx = p.x - d.px, dy = p.y - d.py;
      if (!d.moved && Math.hypot(dx, dy) < 4) return;
      d.moved = true;
      d.s.x = clampn(d.x0 + dx, -d.s.w + 80, W - 80);
      d.s.y = clampn(d.y0 + dy, 0, H - 40);
      cv.style.cursor = "grabbing";
      wake();
      return;
    }
    hover(p);
  });
  cv.addEventListener("pointerleave", () => {
    if (!man || S.drag) return;
    S.pointer = null;
    for (const s of S.sheets) { s.curl.hoverAt = 0; if (s.curl.act < 0) { s.curl.near = false; s.curl.hot = -1; } }
    S.hot = -1;
    wake();
  });
  cv.addEventListener("pointerdown", e => {
    if (!man) return;
    const p = stageXY(e), u = under(p);
    dd.focus({ preventScroll: true });
    if (u.what === "title" && u.s.max < 0.5) {
      focus(u.s);
      S.drag = { s: u.s, px: p.x, py: p.y, x0: u.s.x, y0: u.s.y, moved: false };
      cv.setPointerCapture(e.pointerId);
      e.preventDefault();
    } else if (u.s) focus(u.s);
    wake();
  });
  const endDrag = () => {
    const d = S.drag;
    S.drag = null;
    if (d) wake();
  };
  cv.addEventListener("pointerup", e => {
    const d = S.drag;
    endDrag();
    if (d) return;
    click(stageXY(e));
  });
  cv.addEventListener("pointercancel", endDrag);
  // a finger on something that moves is not a scroll of the page
  cv.addEventListener("touchstart", e => {
    if (!man || e.touches.length !== 1) return;
    const u = under(stageXY(e.touches[0]));
    if (u.what === "title") e.preventDefault();
  }, { passive: false });

  function click(p) {
    const u = under(p), t = now();
    switch (u.what) {
      case "fold": {
        // a click turns the corner up at once
        const s = u.s;
        s.curl.near = true; s.curl.hoverAt = 0;
        prefetch(s.m, "corner");
        break;
      }
      case "corner":
        if (u.hot >= 0 && u.s.curl.act < 0) {
          const c = u.s.curl;
          c.act = u.hot; c.actAt = t; c.done = false;
          prefetch(u.s.m, "corner");
        }
        break;
      case "packet": openOut(u.s); break;
      case "pull": drawerToggle(true); break;
      case "desk-shut": case "drawer": drawerToggle(false); break;
      case "item": {
        const name = man.drawer.open[u.hot];
        drawerToggle(false);
        if (name) setTimeout(() => openApp(name), 260);
        break;
      }
      case "allapps": lookTo("shelf"); break;
      case "console": lookTo("console"); break;
      case "look":
        if (!S.look.moving) lookTo(null);
        break;
    }
    wake();
  }
  function openApp(name) {
    const ex = S.sheets.find(s => s.name === name);
    if (ex) {
      if (ex.phase === "parked") openOut(ex);
      else if (ex.phase === "idle") focus(ex);
      wake();
      return;
    }
    const s = sheet(name);
    s.appear = 0;
    S.sheets.push(s);
    focus(s);
    prefetch(s.m);
    wake();
  }

  dd.addEventListener("keydown", e => {
    if (!man) return;
    if (e.key === "Escape") {
      if (S.look.which) lookTo(null);
      else if (S.drawer.t > 0.5) drawerToggle(false);
      else return;
    } else if (e.key.toLowerCase() === 'a') {
      if (S.look.moving || (S.look.which && S.look.which !== 'shelf')) return;
      lookTo(S.look.which ? null : 'shelf');
    } else if (e.key === "d" || e.key === "D") {
      if (S.look.which) return;
      drawerToggle();
    } else return;
    e.preventDefault();
  });

  // ----- when it is seen -----
  $('#show-shelf').addEventListener('click', () => {
    if (!man || S.look.moving || S.look.which) return;
    dd.focus({ preventScroll: true });
    lookTo('shelf');
  });
  $('#return-desk').addEventListener('click', () => {
    dd.focus({ preventScroll: true });
    lookTo(null);
  });

  function start() {
    load();
    reset();
    dd.dataset.view = 'shelf';
    shelfHotspots('shelf', true);
    wake();
  }
  new IntersectionObserver(es => {
    visible = es[0].isIntersecting;
    if (visible && !started) { started = true; start(); }
    if (visible) wake();
  }, { threshold: 0.2 }).observe(dd);
  g.fillStyle = "#120a05";
  g.fillRect(0, 0, W, H);
})();
