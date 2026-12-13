// LED matrix rendering for the dashboard. Everything is drawn on the real
// 64x32 grid: frames from the API pixel by pixel, and text with bitmap fonts,
// so lit dots always line up with the matrix's dots.

export const W = 64, H = 32;

const F5 = {
  '0': ['.###.','#...#','#..##','#.#.#','##..#','#...#','.###.'], '1': ['..#..','.##..','..#..','..#..','..#..','..#..','.###.'],
  '2': ['.###.','#...#','....#','...#.','..#..','.#...','#####'], '3': ['#####','...#.','..#..','...#.','....#','#...#','.###.'],
  '4': ['...#.','..##.','.#.#.','#..#.','#####','...#.','...#.'], '5': ['#####','#....','####.','....#','....#','#...#','.###.'],
  '6': ['..##.','.#...','#....','####.','#...#','#...#','.###.'], '7': ['#####','....#','...#.','..#..','.#...','.#...','.#...'],
  '8': ['.###.','#...#','#...#','.###.','#...#','#...#','.###.'], '9': ['.###.','#...#','#...#','.####','....#','...#.','.##..'],
  A: ['.###.','#...#','#...#','#####','#...#','#...#','#...#'], B: ['####.','#...#','#...#','####.','#...#','#...#','####.'],
  C: ['.###.','#...#','#....','#....','#....','#...#','.###.'], D: ['####.','#...#','#...#','#...#','#...#','#...#','####.'],
  E: ['#####','#....','#....','####.','#....','#....','#####'], F: ['#####','#....','#....','####.','#....','#....','#....'],
  G: ['.###.','#...#','#....','#.###','#...#','#...#','.####'], H: ['#...#','#...#','#...#','#####','#...#','#...#','#...#'],
  I: ['.###.','..#..','..#..','..#..','..#..','..#..','.###.'], J: ['..###','...#.','...#.','...#.','...#.','#..#.','.##..'],
  K: ['#...#','#..#.','#.#..','##...','#.#..','#..#.','#...#'], L: ['#....','#....','#....','#....','#....','#....','#####'],
  M: ['#...#','##.##','#.#.#','#.#.#','#...#','#...#','#...#'], N: ['#...#','#...#','##..#','#.#.#','#..##','#...#','#...#'],
  O: ['.###.','#...#','#...#','#...#','#...#','#...#','.###.'], P: ['####.','#...#','#...#','####.','#....','#....','#....'],
  Q: ['.###.','#...#','#...#','#...#','#.#.#','#..#.','.##.#'], R: ['####.','#...#','#...#','####.','#.#..','#..#.','#...#'],
  S: ['.####','#....','#....','.###.','....#','....#','####.'], T: ['#####','..#..','..#..','..#..','..#..','..#..','..#..'],
  U: ['#...#','#...#','#...#','#...#','#...#','#...#','.###.'], V: ['#...#','#...#','#...#','#...#','#...#','.#.#.','..#..'],
  W: ['#...#','#...#','#...#','#.#.#','#.#.#','#.#.#','.#.#.'], X: ['#...#','#...#','.#.#.','..#..','.#.#.','#...#','#...#'],
  Y: ['#...#','#...#','.#.#.','..#..','..#..','..#..','..#..'], Z: ['#####','....#','...#.','..#..','.#...','#....','#####'],
  ':': ['.','#','.','.','.','#','.'], '.': ['.','.','.','.','.','.','#'], '!': ['#','#','#','#','#','.','#'],
  '?': ['.###.','#...#','....#','...#.','..#..','.....','..#..'], '-': ['...','...','...','###','...','...','...'],
  ' ': ['...','...','...','...','...','...','...'],
};
const F3 = {
  '0': ['###','#.#','#.#','#.#','###'], '1': ['.#.','##.','.#.','.#.','###'], '2': ['###','..#','###','#..','###'], '3': ['###','..#','.##','..#','###'],
  '4': ['#.#','#.#','###','..#','..#'], '5': ['###','#..','###','..#','###'], '6': ['###','#..','###','#.#','###'], '7': ['###','..#','.#.','.#.','.#.'],
  '8': ['###','#.#','###','#.#','###'], '9': ['###','#.#','###','..#','###'],
  A: ['.#.','#.#','###','#.#','#.#'], B: ['##.','#.#','##.','#.#','##.'], C: ['.##','#..','#..','#..','.##'], D: ['##.','#.#','#.#','#.#','##.'],
  E: ['###','#..','##.','#..','###'], F: ['###','#..','##.','#..','#..'], G: ['.##','#..','#.#','#.#','.##'], H: ['#.#','#.#','###','#.#','#.#'],
  I: ['###','.#.','.#.','.#.','###'], J: ['..#','..#','..#','#.#','.#.'], K: ['#.#','#.#','##.','#.#','#.#'], L: ['#..','#..','#..','#..','###'],
  M: ['#...#','##.##','#.#.#','#...#','#...#'], N: ['#..#','##.#','#.##','#..#','#..#'], O: ['.#.','#.#','#.#','#.#','.#.'], P: ['##.','#.#','##.','#..','#..'],
  Q: ['.#.','#.#','#.#','##.','.##'], R: ['##.','#.#','##.','#.#','#.#'], S: ['.##','#..','.#.','..#','##.'], T: ['###','.#.','.#.','.#.','.#.'],
  U: ['#.#','#.#','#.#','#.#','###'], V: ['#.#','#.#','#.#','#.#','.#.'], W: ['#...#','#...#','#.#.#','##.##','#...#'], X: ['#.#','#.#','.#.','#.#','#.#'],
  Y: ['#.#','#.#','.#.','.#.','.#.'], Z: ['###','..#','.#.','#..','###'],
  ':': ['.','#','.','#','.'], '.': ['.','.','.','.','#'], '-': ['...','...','###','...','...'], ' ': ['..','..','..','..','..'],
};

const glyph = (f, ch) => (f === '3' ? F3 : F5)[ch.toUpperCase()] || (f === '3' ? F3 : F5)[' '];
const textWidth = (s, f, k) => Math.max(0, [...s].reduce((w, ch) => w + (glyph(f, ch)[0].length + 1) * k, 0) - k);

function hex(c) {
  const n = parseInt(c.slice(1), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

// scene(items) draws text and shapes into a 64x32 RGBA buffer.
// Items: {t, f:'5'|'3', s:scale, c:'#rrggbb', x, y} (x omitted: centred),
// {rect:[x,y,w,h], c}, {disc:[cx,cy,r], c}, {arc:[cx,cy,r,thickness], c} (top half).
export function scene(items) {
  const buf = new Uint8ClampedArray(W * H * 4);
  const put = (x, y, rgb) => {
    if (x < 0 || x >= W || y < 0 || y >= H) return;
    const i = (y * W + x) * 4;
    buf[i] = rgb[0]; buf[i + 1] = rgb[1]; buf[i + 2] = rgb[2]; buf[i + 3] = 255;
  };
  for (const it of items) {
    const rgb = hex(it.c);
    if (it.t !== undefined) {
      const f = it.f || '5', k = it.s || 1;
      let x = it.x !== undefined ? it.x : Math.floor((W - textWidth(it.t, f, k)) / 2);
      for (const ch of it.t) {
        const g = glyph(f, ch), w = g[0].length;
        g.forEach((row, ry) => { for (let rx = 0; rx < w; rx++) if (row[rx] === '#') for (let sy = 0; sy < k; sy++) for (let sx = 0; sx < k; sx++) put(x + rx * k + sx, it.y + ry * k + sy, rgb); });
        x += (w + 1) * k;
      }
    } else if (it.rect) {
      const [x, y, w, h] = it.rect;
      for (let j = y; j < y + h; j++) for (let i = x; i < x + w; i++) put(i, j, rgb);
    } else if (it.disc) {
      const [cx, cy, r] = it.disc;
      for (let j = -r; j <= r; j++) for (let i = -r; i <= r; i++) if (i * i + j * j <= r * r + r * 0.8) put(cx + i, cy + j, rgb);
    } else if (it.arc) {
      const [cx, cy, r, th] = it.arc;
      for (let j = -r; j <= 0; j++) for (let i = -r; i <= r; i++) {
        const d = Math.hypot(i, j);
        if (d <= r + 0.3 && d > r - th - 0.2) put(cx + i, cy + j, rgb);
      }
    }
  }
  return buf;
}

// textDots(s) gives the lit dots of s in the 5x7 font as [x, y] pairs, and how
// many columns it spans. The header strip on the overview is drawn from it.
export function textDots(s) {
  const dots = [];
  let x = 0;
  for (const ch of s) {
    const g = glyph('5', ch);
    g.forEach((row, y) => { for (let i = 0; i < row.length; i++) if (row[i] === '#') dots.push([x + i, y]); });
    x += g[0].length + 1;
  }
  return { dots, width: Math.max(0, x - 1) };
}

export const ACCENT = '#FFB020';

export const scenes = {
  offline: () => scene([{ t: 'OFFLINE', y: 7, c: '#E8E8EA' }, { t: 'NO SERVER', f: '3', y: 19, c: '#8A8A92' }]),
  waiting: () => scene([{ t: 'WAITING', y: 7, c: '#E8E8EA' }, { t: 'FOR THE MATRIX', f: '3', y: 19, c: '#8A8A92' }]),
  empty: () => scene([{ t: 'NO APPS', y: 9, c: '#E8E8EA' }, { t: 'ADD SOME', f: '3', y: 20, c: ACCENT }]),
  err: () => scene([{ t: 'ERR', s: 2, y: 9, c: '#FF5A4E' }]),
  testing: () => scene([{ t: 'TESTING', y: 13, c: ACCENT }]),
  added: () => scene([{ t: 'ADDED', s: 2, y: 9, c: '#3DDC97' }]),
  failed: () => scene([{ t: 'FAILED', y: 13, c: '#FF5A4E' }]),
  loading: () => scene([{ t: 'LOADING', f: '3', y: 14, c: '#8A8A92' }]),
  noPreview: () => scene([{ t: 'NO PREVIEW', f: '3', y: 14, c: '#8A8A92' }]),
  lock(state) {
    const c = state === 'open' ? '#3DDC97' : state === 'wrong' ? '#FF5A4E' : ACCENT;
    const up = state === 'open' ? 4 : 0;
    return scene([
      { arc: [14, 13 - up, 5, 2], c }, { rect: [18, 13 - up, 2, 3 + up], c },
      state === 'open' ? { rect: [9, 9, 2, 2], c } : { rect: [9, 13, 2, 3], c },
      { rect: [7, 16, 15, 10], c }, { rect: [13, 19, 3, 3], c: '#1D1D21' },
      { t: state === 'open' ? 'HELLO' : state === 'wrong' ? 'NOPE' : state === 'off' ? 'OFF' : 'LOCKED', x: 26, y: 14, c: state === 'locked' ? '#E8E8EA' : c },
    ]);
  },
};

const reduceMotion = matchMedia('(prefers-reduced-motion: reduce)');

// Decode a WebP (still or animated) into 64x32 frames with durations.
// splitWebP turns an animated WebP into standalone still WebPs, one per frame,
// so frames decode with createImageBitmap anywhere. (WebCodecs' ImageDecoder
// would do this, but it needs a secure context, which http://<lan-ip> isn't.)
// Returns null for a still image.
function splitWebP(buf) {
  const b = new Uint8Array(buf);
  const tag = (o) => String.fromCharCode(b[o], b[o + 1], b[o + 2], b[o + 3]);
  const u24 = (o) => b[o] | (b[o + 1] << 8) | (b[o + 2] << 16);
  const u32 = (o) => (u24(o) | (b[o + 3] << 24)) >>> 0;
  if (b.length < 30 || tag(0) !== 'RIFF' || tag(8) !== 'WEBP' || tag(12) !== 'VP8X' || !(b[20] & 0x02)) return null;
  const frames = [];
  for (let o = 12; o + 8 <= b.length;) {
    const size = u32(o + 4);
    if (tag(o) === 'ANMF' && size >= 16) {
      const p = o + 8;
      const f = { x: u24(p) * 2, y: u24(p + 3) * 2, w: u24(p + 6) + 1, h: u24(p + 9) + 1, ms: u24(p + 12), blend: !(b[p + 15] & 0x02), dispose: !!(b[p + 15] & 0x01) };
      const data = b.subarray(p + 16, o + 8 + size);
      const hasAlpha = data.length >= 4 && String.fromCharCode(...data.subarray(0, 4)) === 'ALPH';
      const head = hasAlpha ? 18 : 0;
      const out = new Uint8Array(12 + head + data.length);
      const dv = new DataView(out.buffer);
      out.set([82, 73, 70, 70], 0); dv.setUint32(4, 4 + head + data.length, true); out.set([87, 69, 66, 80], 8);
      if (hasAlpha) {
        out.set([86, 80, 56, 88], 12); dv.setUint32(16, 10, true); out[20] = 0x10;
        out[24] = (f.w - 1) & 255; out[25] = ((f.w - 1) >> 8) & 255; out[26] = (f.w - 1) >> 16;
        out[27] = (f.h - 1) & 255; out[28] = ((f.h - 1) >> 8) & 255; out[29] = (f.h - 1) >> 16;
      }
      out.set(data, 12 + head);
      f.blob = new Blob([out], { type: 'image/webp' });
      frames.push(f);
    }
    o += 8 + size + (size & 1);
  }
  return frames.length ? frames : null;
}

async function decodeFrames(blob) {
  const scratch = new OffscreenCanvas(W, H);
  const ctx = scratch.getContext('2d', { willReadFrequently: true });
  const grab = (src) => {
    ctx.clearRect(0, 0, W, H);
    ctx.drawImage(src, 0, 0, W, H);
    return ctx.getImageData(0, 0, W, H).data;
  };
  const parts = splitWebP(await blob.arrayBuffer());
  if (parts) {
    try {
      const frames = [];
      ctx.clearRect(0, 0, W, H);
      for (const f of parts) {
        const bmp = await createImageBitmap(f.blob);
        if (!f.blend) ctx.clearRect(f.x, f.y, f.w, f.h);
        ctx.drawImage(bmp, f.x, f.y);
        bmp.close();
        frames.push({ data: ctx.getImageData(0, 0, W, H).data, ms: Math.max(20, f.ms || 50) });
        if (f.dispose) ctx.clearRect(f.x, f.y, f.w, f.h);
      }
      return frames;
    } catch { /* fall back to the first frame */ }
  }
  const bmp = await createImageBitmap(blob);
  const data = grab(bmp);
  bmp.close();
  return [{ data, ms: 1000 }];
}

// Matrix draws into a canvas laid over a `.matrix` element's unlit dots.
// --- transitions, as the matrix firmware draws them (src/effects.c in
// this repository's firmware folder). Keep the two in step.

export const TRANSITIONS = ['crossfade', 'push', 'slide', 'dissolve'];

// lrintf: round half to even.
function lrint(x) {
  const r = Math.round(x);
  return Math.abs(x % 1) === 0.5 && r % 2 ? r - 1 : r;
}

// A random order for dissolve, made once per page as the firmware makes one
// per boot.
const noise = Uint8Array.from({ length: W * H }, () => Math.floor(Math.random() * 256));

// The panel has no transparency: what isn't lit is black.
function onBlack(rgba) {
  const out = new Uint8ClampedArray(rgba.length);
  for (let i = 0; i < rgba.length; i += 4) {
    const a = rgba[i + 3] / 255;
    out[i] = rgba[i] * a; out[i + 1] = rgba[i + 1] * a; out[i + 2] = rgba[i + 2] * a; out[i + 3] = 255;
  }
  return out;
}

// Renders progress t (0-1, eased here with smoothstep) from `from` to `to`
// into out; all three are 64x32 RGBA.
function transitionFrame(kind, from, to, t, out) {
  t = Math.min(1, Math.max(0, t));
  const e = t * t * (3 - 2 * t);
  const px = (dst, src, i) => { out[dst] = src[i]; out[dst + 1] = src[i + 1]; out[dst + 2] = src[i + 2]; out[dst + 3] = 255; };
  switch (kind) {
    case 'push': { // the new image pushes the old one off to the left
      const offset = lrint(e * W);
      for (let y = 0; y < H; y++) {
        for (let x = 0; x < W; x++) {
          const sx = x + offset;
          px((y * W + x) * 4, sx < W ? from : to, (y * W + (sx < W ? sx : sx - W)) * 4);
        }
      }
      break;
    }
    case 'slide': { // the new image slides up from the bottom, over the old one
      const top = lrint((1 - e) * H);
      for (let y = 0; y < H; y++) {
        for (let x = 0; x < W; x++) {
          px((y * W + x) * 4, y >= top ? to : from, ((y >= top ? y - top : y) * W + x) * 4);
        }
      }
      break;
    }
    case 'dissolve': { // pixels switch over in a random order
      const threshold = lrint(e * 256);
      for (let i = 0; i < W * H; i++) px(i * 4, noise[i] < threshold ? to : from, i * 4);
      break;
    }
    default: { // crossfade, in the firmware's fixed-point steps
      const a = lrint(e * 256);
      for (let i = 0; i < W * H * 4; i += 4) {
        for (let c = 0; c < 3; c++) out[i + c] = from[i + c] + (((to[i + c] - from[i + c]) * a) >> 8);
        out[i + 3] = 255;
      }
    }
  }
}

export class Matrix {
  constructor(el, { fps = 20 } = {}) {
    this.el = el;
    this.canvas = document.createElement('canvas');
    this.canvas.className = 'matrix-canvas';
    this.canvas.setAttribute('aria-hidden', 'true');
    el.append(this.canvas);
    this.ctx = this.canvas.getContext('2d');
    this.frames = [{ data: new Uint8ClampedArray(W * H * 4), ms: 1000 }];
    this.frame = 0;
    this.frameAt = 0;
    this.boot = 1;
    this.fps = fps;
    this.visible = true;
    this.observers = [
      new ResizeObserver(() => this.resize()),
      new IntersectionObserver(([e]) => { this.visible = e.isIntersecting; if (this.visible) this.kick(); }),
    ];
    for (const o of this.observers) o.observe(el);
    this.resize();
  }

  // Stop drawing and let go of the element (its component is going away).
  destroy() {
    for (const o of this.observers) o.disconnect();
    cancelAnimationFrame(this.raf);
    this.transitioning = false;
    this.visible = false;
    this.canvas.remove();
  }

  resize() {
    const r = this.el.getBoundingClientRect();
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    this.canvas.width = Math.max(W, Math.round(r.width * dpr));
    this.canvas.height = Math.max(H, Math.round(r.height * dpr));
    this.draw();
  }

  // Show a 64x32 RGBA buffer (from scene()).
  setPixels(buf, { animate = true } = {}) {
    this.frames = [{ data: buf, ms: 1000 }];
    this.start(animate);
  }

  // Show a WebP from the API; animated ones play.
  async setImage(blob, { animate = true } = {}) {
    this.frames = await decodeFrames(blob);
    this.start(animate);
  }

  // Switch to a WebP the way the matrix firmware does (effects.c): from the
  // frame on show now to the new image's first frame, frozen, over ms, then
  // the new image plays from the start. kind is a transition style from the
  // server's settings, "random" or "none".
  async transitionTo(blob, kind, ms) {
    const to = await decodeFrames(blob);
    if (kind === 'random') kind = TRANSITIONS[Math.floor(Math.random() * TRANSITIONS.length)];
    if (!TRANSITIONS.includes(kind) || !(ms > 0) || reduceMotion.matches) {
      this.frames = to;
      this.start(false);
      return;
    }
    const from = onBlack(this.frames[this.frame].data);
    const toData = onBlack(to[0].data);
    const mix = new Uint8ClampedArray(W * H * 4);
    const t0 = performance.now();
    this.transitioning = true;
    await new Promise((done) => {
      const step = (now) => {
        const t = (now - t0) / ms;
        if (t >= 1 || !this.transitioning) return done();
        transitionFrame(kind, from, toData, t, mix);
        this.frames = [{ data: mix, ms: 1000 }];
        this.frame = 0;
        this.boot = 1;
        this.draw();
        // The firmware draws a transition frame every 20 ms.
        setTimeout(() => requestAnimationFrame(step), 20);
      };
      requestAnimationFrame(step);
    });
    this.transitioning = false;
    this.frames = to;
    this.start(false);
  }

  start(animate) {
    this.frame = 0;
    this.frameAt = performance.now();
    this.boot = animate && !reduceMotion.matches ? 0 : 1;
    this.bootAt = performance.now();
    this.draw(); // even offscreen, so it's ready when scrolled to
    this.kick();
  }

  kick() {
    if (this.raf) return;
    let last = 0;
    const tick = (now) => {
      this.raf = 0;
      if (!this.visible) return;
      const animating = this.frames.length > 1 && !reduceMotion.matches;
      if (this.boot < 1) this.boot = Math.min(1, (now - this.bootAt) / 450);
      if (animating) {
        while (now - this.frameAt >= this.frames[this.frame].ms) {
          this.frameAt += this.frames[this.frame].ms;
          this.frame = (this.frame + 1) % this.frames.length;
          if (now - this.frameAt > 2000) this.frameAt = now; // tab was hidden
        }
      }
      if (now - last >= 1000 / this.fps || this.boot < 1) {
        last = now;
        this.draw();
      }
      if (animating || this.boot < 1) this.raf = requestAnimationFrame(tick);
    };
    this.raf = requestAnimationFrame(tick);
  }

  draw() {
    const { ctx, canvas } = this;
    const data = this.frames[this.frame].data;
    const cw = canvas.width / W, ch = canvas.height / H;
    const r = Math.min(cw, ch) * 0.42;
    // The scanline boot: rows appear top to bottom in 16 steps.
    const rows = this.boot >= 1 ? H : Math.floor(Math.floor(this.boot * 16) / 16 * H);
    ctx.clearRect(0, 0, canvas.width, canvas.height);
    let sr = 0, sg = 0, sb = 0;
    for (let y = 0; y < rows; y++) {
      for (let x = 0; x < W; x++) {
        const i = (y * W + x) * 4;
        const a = data[i + 3];
        if (a < 32) continue;
        const rr = data[i], gg = data[i + 1], bb = data[i + 2];
        if (rr + gg + bb < 24) continue; // black is an unlit LED
        sr += rr; sg += gg; sb += bb;
        ctx.fillStyle = `rgb(${rr},${gg},${bb})`;
        ctx.beginPath();
        ctx.arc((x + 0.5) * cw, (y + 0.5) * ch, r, 0, Math.PI * 2);
        ctx.fill();
      }
    }
    // The overall colour of what's lit, at full strength, for the glow behind
    // the matrix (App.svelte reads it). Rounded so small changes don't churn.
    const k = 255 / Math.max(sr, sg, sb, 1), q = (v) => Math.round(v * k / 16) * 16;
    const light = sr + sg + sb > 2000 ? `rgb(${Math.min(255, q(sr))}, ${Math.min(255, q(sg))}, ${Math.min(255, q(sb))})` : '';
    if (light !== this.light) this.el.dataset.light = this.light = light;
  }

  flash() {
    if (reduceMotion.matches) return;
    const f = document.createElement('div');
    f.className = 'matrix-flash';
    this.el.append(f);
    f.addEventListener('animationend', () => f.remove());
  }
}
