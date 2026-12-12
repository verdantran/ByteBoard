// Shared helpers for the dashboard pages.

export class ApiError extends Error {
  constructor(status, message) { super(message); this.status = status; }
}

// api() calls the server and throws ApiError with the server's message on failure.
export async function api(path, { method = 'GET', json, body, raw = false } = {}) {
  const opts = { method, headers: {}, credentials: 'same-origin' };
  if (json !== undefined) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(json);
  } else if (body !== undefined) {
    opts.body = body;
  }
  const res = await fetch(path, opts);
  if (!res.ok) {
    const text = (await res.text()).trim();
    throw new ApiError(res.status, text || res.statusText);
  }
  if (raw) return res;
  if (res.status === 204) return null;
  const type = res.headers.get('Content-Type') || '';
  return type.includes('application/json') ? res.json() : res.blob();
}

export const $ = (sel, root = document) => root.querySelector(sel);

// h() builds an element: h('a.tile', {href: '...'}, child, 'text').
export function h(tag, attrs = {}, ...children) {
  const [name, ...classes] = tag.split('.');
  const el = document.createElement(name);
  if (classes.length) el.className = classes.join(' ');
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'text') el.textContent = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  for (const c of children.flat()) if (c !== null && c !== undefined && c !== false) el.append(c);
  return el;
}

// When a failed app will be tried again, as "Trying again in 12 min".
export function retryText(f) {
  if (!f?.nextRetry) return '';
  const min = Math.ceil((Date.parse(f.nextRetry) - Date.now()) / 60000);
  const tries = f.attempts > 1 ? ` · failed ${f.attempts} times` : '';
  if (!(min > 1)) return 'Trying again shortly' + tries;
  return (min < 90 ? `Trying again in ${min} min` : `Trying again in about ${Math.round(min / 60)} h`) + tries;
}

export function toast(message, { bad = false, ms = 3600 } = {}) {
  let box = $('.toasts');
  if (!box) {
    box = h('div.toasts', { role: 'status', 'aria-live': 'polite' });
    document.body.append(box);
  }
  const t = h('div.toast' + (bad ? '.bad' : ''), {}, message);
  box.append(t);
  setTimeout(() => {
    t.classList.add('out');
    t.addEventListener('animationend', () => t.remove());
    setTimeout(() => t.remove(), 400);
  }, ms);
}

// Restart a CSS animation class on an element.
export function replay(el, cls) {
  el.classList.remove(cls);
  void el.offsetWidth;
  el.classList.add(cls);
}

export function busy(btn, on, label) {
  if (on) {
    btn.dataset.label = btn.querySelector('.label')?.textContent ?? btn.textContent;
    btn.classList.add('busy');
    btn.disabled = true;
    if (label) setLabel(btn, label);
  } else {
    btn.classList.remove('busy');
    btn.disabled = false;
    if (btn.dataset.label) setLabel(btn, btn.dataset.label);
  }
}

export function setLabel(btn, text) {
  const l = btn.querySelector('.label');
  if (l) l.textContent = text; else btn.textContent = text;
}

export function loginURL() {
  return '/login.html?next=' + encodeURIComponent(location.pathname + location.search);
}

// Only same-site relative paths are allowed as a post-login destination.
export function safeNext(next) {
  return next && next.startsWith('/') && !next.startsWith('//') && !next.startsWith('/\\') ? next : '/';
}

export const icons = {
  plus: '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M12 5v14"/><path d="M5 12h14"/></svg>',
  rescan: '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 12a9 9 0 1 1-3-6.7L21 8"/><path d="M21 3v5h-5"/></svg>',
  skip: '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m5 4 10 8-10 8z"/><path d="M19 5v14"/></svg>',
  back: '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m15 18-6-6 6-6"/></svg>',
  external: '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m9 15 6-6"/><path d="m16 8 1 0 0 1"/><path d="M13 5h6v6"/><path d="M19 13v5a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1h5"/></svg>',
  check: '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m5 12 5 5 9-10"/></svg>',
};

export function fmtAgo(iso) {
  if (!iso) return '';
  const s = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 1000));
  if (s < 5) return 'just now';
  if (s < 60) return s + 's ago';
  if (s < 3600) return Math.round(s / 60) + 'm ago';
  return Math.round(s / 3600) + 'h ago';
}

// Run fn when the element first scrolls into view.
export function whenVisible(el, fn) {
  const io = new IntersectionObserver((entries) => {
    if (entries.some((e) => e.isIntersecting)) { io.disconnect(); fn(); }
  }, { rootMargin: '200px' });
  io.observe(el);
}

// A small queue so tiles don't fire dozens of renders at once.
export function limiter(n) {
  let active = 0;
  const waiting = [];
  const next = () => {
    if (active >= n || !waiting.length) return;
    active++;
    const { fn, resolve, reject } = waiting.shift();
    fn().then(resolve, reject).finally(() => { active--; next(); });
  };
  return (fn) => new Promise((resolve, reject) => { waiting.push({ fn, resolve, reject }); next(); });
}
