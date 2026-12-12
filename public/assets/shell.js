// What every page shares: the header links, the drifting field behind the
// page, the light the matrix throws, and the hand-over between pages.

import { api, $, loginURL } from './common.js';
import { textDots } from './led.js';

const root = document.documentElement;
const reduce = matchMedia('(prefers-reduced-motion: reduce)');

// setNav shows the header links that fit who is looking. auth is the server's
// {enabled, authenticated}. The answer is kept for the next page (boot.js).
export function setNav(auth, canInstall) {
  root.dataset.auth = !auth.enabled ? 'off' : auth.authenticated ? 'admin' : 'guest';
  if (canInstall !== undefined) root.dataset.install = canInstall ? '1' : '0';
  try {
    sessionStorage.setItem('byteboard.nav', JSON.stringify([root.dataset.auth, root.dataset.install || '0']));
  } catch { /* private mode: the links still work, they just appear a moment later */ }
}

function nav() {
  const signin = $('#signin');
  if (signin && !signin.hasAttribute('aria-current')) signin.href = loginURL();
  $('#signout')?.addEventListener('click', async () => {
    await api('/api/logout', { method: 'POST' }).catch(() => {});
    setNav({ enabled: true, authenticated: false });
    // A page that can carry on signed out cancels this and refreshes itself.
    if (document.dispatchEvent(new CustomEvent('byteboard:signout', { cancelable: true }))) location.assign('/');
  });
}

// The bubble under the header links: it rests on the current page's link and
// flows to whichever link the pointer is over.
function bubble() {
  const bar = $('.top nav'), b = bar?.querySelector('.nav-bubble');
  if (!b) return;
  const home = () => bar.querySelector('a[aria-current="page"]:not(.pill)');
  const place = (el) => {
    if (!el || !el.offsetWidth) { b.style.opacity = '0'; return; }
    b.style.opacity = '1';
    b.style.left = el.offsetLeft + 'px'; b.style.top = el.offsetTop + 'px';
    b.style.width = el.offsetWidth + 'px'; b.style.height = el.offsetHeight + 'px';
  };
  place(home());
  requestAnimationFrame(() => requestAnimationFrame(() => b.classList.add('live'))); // no slide-in from nowhere
  for (const link of bar.querySelectorAll('a:not(.pill), button')) {
    link.addEventListener('pointerenter', (e) => { if (e.pointerType !== 'touch') place(link); });
    link.addEventListener('focus', () => place(link));
    link.addEventListener('blur', () => place(home()));
  }
  bar.addEventListener('pointerleave', () => place(home()));
  // Links come and go with sign-in, and sizes change with the window.
  // The pointer may still be over the bar from the click that brought us here.
  const settle = () => place(bar.querySelector('a:not(.pill):hover, button:hover') || home());
  new ResizeObserver(settle).observe(bar);
  new MutationObserver(settle).observe(document.documentElement, { attributes: true, attributeFilter: ['data-auth', 'data-install'] });
}

// --- the field

// Each point's place is worked out from the clock alone, so the field is
// exactly where the last page left it and carries on through a page change.
function field() {
  const canvas = document.createElement('canvas');
  canvas.id = 'stage';
  canvas.setAttribute('aria-hidden', 'true');
  document.body.prepend(canvas);
  const ctx = canvas.getContext('2d');

  let seed = 7;
  const rand = () => {
    seed = (seed + 0x6D2B79F5) | 0;
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  const points = Array.from({ length: 170 }, () => {
    const a = rand() * Math.PI * 2, speed = 0.0015 + rand() * 0.006;
    return {
      x: rand(), y: rand(), vx: Math.cos(a) * speed, vy: Math.sin(a) * speed,
      r: 0.7 + rand() * 1.2, lum: 0.07 + rand() * 0.15, warm: rand() < 0.1, beat: 0.2 + rand() * 0.5, phase: rand() * 6.283,
    };
  });

  let w = 1, h = 1, dpr = 1, count = points.length;
  const resize = () => {
    w = innerWidth; h = innerHeight;
    dpr = Math.min(devicePixelRatio || 1, 1.5);
    canvas.width = Math.round(w * dpr); canvas.height = Math.round(h * dpr);
    count = w <= 820 ? 70 : points.length;
    draw();
  };

  // The pointer parts the field a little and brightens what is near it.
  const ptr = { x: -999, y: -999, tx: -999, ty: -999 };
  addEventListener('pointermove', (e) => {
    if (e.pointerType === 'touch') return;
    if (ptr.x < -900) { ptr.x = e.clientX; ptr.y = e.clientY; }
    ptr.tx = e.clientX; ptr.ty = e.clientY;
  });
  document.addEventListener('pointerleave', () => { ptr.tx = ptr.ty = ptr.x = ptr.y = -999; });

  const fract = (v) => v - Math.floor(v);
  function draw() {
    const t = (Date.now() - 1.7e12) / 1000;
    ptr.x += (ptr.tx - ptr.x) * 0.12; ptr.y += (ptr.ty - ptr.y) * 0.12;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);
    const reach = 170;
    for (let i = 0; i < count; i++) {
      const p = points[i];
      let x = fract(p.x + p.vx * t) * (w + 40) - 20;
      let y = fract(p.y + p.vy * t) * (h + 40) - 20;
      let a = p.lum * (0.7 + 0.3 * Math.sin(t * p.beat + p.phase));
      const dx = x - ptr.x, dy = y - ptr.y, d = Math.hypot(dx, dy);
      if (d < reach) {
        const k = (1 - d / reach) ** 2;
        x += dx / (d + 1) * k * 22; y += dy / (d + 1) * k * 22;
        a += k * 0.35;
      }
      ctx.fillStyle = p.warm ? `rgba(255,184,102,${a})` : `rgba(186,196,255,${a})`;
      ctx.beginPath();
      ctx.arc(x, y, p.r, 0, 6.283);
      ctx.fill();
    }
  }

  addEventListener('resize', resize);
  resize();
  if (reduce.matches) return;
  let last = 0;
  const frame = (now) => {
    requestAnimationFrame(frame);
    if (document.hidden || now - last < 30) return;
    last = now;
    draw();
  };
  requestAnimationFrame(frame);
}

// --- the matrix's light

// A glow marked data-ambient takes the colour of the matrix beside it, the
// way a lit panel colours the wall behind it. led.js works the colour out as
// it draws and leaves it on the matrix element.
function ambient() {
  const glows = [...document.querySelectorAll('.glow[data-ambient]')];
  if (!glows.length) return;
  const read = () => {
    for (const glow of glows) {
      const light = glow.parentElement.querySelector('.matrix')?.dataset.light || '';
      if (glow.dataset.ambient !== light) glow.style.background = glow.dataset.ambient = light; // '' falls back to the stylesheet's colour
    }
  };
  setInterval(read, 500);
}

// --- the wordmark in lights

// The name set in the matrix's own 5x7 font on a strip of LEDs. They light
// from left to right the first time the strip scrolls into view.
function mark() {
  const el = $('.mark');
  if (!el) return;
  const { dots, width } = textDots('BYTEBOARD');
  const PAD = 2, COLS = width + PAD * 2, ROWS = 7 + PAD * 2;
  const canvas = document.createElement('canvas');
  el.append(canvas);
  const ctx = canvas.getContext('2d');
  let lit = reduce.matches ? 1 : 0;

  const draw = () => {
    const dpr = Math.min(devicePixelRatio || 1, 2);
    const cssW = el.clientWidth - parseFloat(getComputedStyle(el).paddingLeft) * 2;
    if (cssW <= 0) return;
    const pitch = cssW * dpr / COLS;
    canvas.width = Math.round(cssW * dpr); canvas.height = Math.round(pitch * ROWS);
    canvas.style.height = canvas.height / dpr + 'px';
    const dot = (c, r) => { ctx.beginPath(); ctx.arc((c + 0.5) * pitch, (r + 0.5) * pitch, pitch * 0.36, 0, 6.283); ctx.fill(); };
    ctx.fillStyle = 'rgba(255, 255, 255, 0.07)';
    for (let r = 0; r < ROWS; r++) for (let c = 0; c < COLS; c++) dot(c, r);
    // The leading few columns glow amber, like a line being drawn.
    const edge = lit * (COLS + 4);
    for (const [x, y] of dots) {
      const c = x + PAD;
      if (c >= edge) continue;
      ctx.fillStyle = lit < 1 && c >= edge - 4 ? '#ffb866' : '#f5f5f7';
      dot(c, y + PAD);
    }
  };

  new ResizeObserver(draw).observe(el);
  if (lit === 1) return;
  const io = new IntersectionObserver((entries) => {
    if (!entries.some((e) => e.isIntersecting)) return;
    io.disconnect();
    const t0 = performance.now();
    const step = (now) => {
      lit = Math.min(1, (now - t0) / 1500);
      draw();
      if (lit < 1) requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
  }, { threshold: 0.5 });
  io.observe(el);
}

// --- between pages

// Browsers with cross-page view transitions do this in CSS (style.css). The
// rest get the old page fading out here; the new one arrives by itself.
function leave() {
  if ('CSSViewTransitionRule' in window || reduce.matches) return;
  document.addEventListener('click', (e) => {
    const a = e.target.closest?.('a[href]');
    if (!a || e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    if (a.target || a.hasAttribute('download') || a.origin !== location.origin) return;
    if (a.pathname === location.pathname && a.search === location.search) return;
    e.preventDefault();
    root.classList.add('leaving');
    setTimeout(() => {
      location.assign(a.href);
      // Still here a moment later (an "unsaved changes" prompt was declined): come back.
      setTimeout(() => root.classList.remove('leaving'), 800);
    }, 180);
  });
  addEventListener('pageshow', () => root.classList.remove('leaving'));
}

nav();
bubble();
field();
ambient();
mark();
leave();
