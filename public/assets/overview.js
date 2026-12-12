import { api, $, h, toast, busy, loginURL, icons, fmtAgo, whenVisible, limiter } from './common.js';
import { Matrix, scenes } from './led.js';

const hero = new Matrix($('#hero'));
const queue = limiter(3);
let status = null;
let apps = [];
let appsKey = '';
let shownAt = null;
const tiles = new Map(); // app id -> { el, matrix, loaded }

function setupButtons() {
  $('#add').innerHTML = icons.plus + '<span class="label">Add apps</span>';
  $('#rescan').innerHTML = icons.rescan + '<span class="label">Rescan</span>';
  $('#skip').innerHTML = icons.skip + '<span class="label">Skip to next</span>';
  $('#skip').addEventListener('click', skip);
  $('#rescan').addEventListener('click', rescan);
  $('#signout').addEventListener('click', async () => {
    await api('/api/logout', { method: 'POST' }).catch(() => {});
    toast('Signed out');
    refresh();
  });
}

function adminOrLogin(fn) {
  if (status?.auth.authenticated) return fn();
  location.href = loginURL();
}

async function skip() {
  adminOrLogin(async () => {
    const btn = $('#skip');
    busy(btn, true);
    try {
      await api('/api/apps/skip', { method: 'POST' });
      await refresh();
    } catch (e) {
      toast(e.message, { bad: true });
    } finally {
      busy(btn, false);
    }
  });
}

async function rescan() {
  adminOrLogin(async () => {
    const btn = $('#rescan');
    const icon = btn.querySelector('svg');
    busy(btn, true, 'Scanning…');
    icon.classList.add('spin');
    try {
      const res = await api('/api/rescan', { method: 'POST' });
      appsKey = ''; // rebuild tiles so they power up again
      await refresh();
      toast(`Rescanned · ${res.inRotation} app${res.inRotation === 1 ? '' : 's'} in rotation`);
    } catch (e) {
      toast(e.message, { bad: true });
    } finally {
      icon.classList.remove('spin');
      busy(btn, false);
    }
  });
}

function renderHeader() {
  const a = status.auth;
  $('#live').classList.remove('off');
  $('#live-text').textContent = 'Online · :' + (location.port || (location.protocol === 'https:' ? 443 : 80));
  const admin = a.enabled;
  $('#add').hidden = !admin || !status.canInstall;
  $('#rescan').hidden = !admin;
  $('#skip').hidden = !admin;
  $('#signin').hidden = !admin || a.authenticated;
  $('#signout').hidden = !a.authenticated;
  if (!admin) $('#live-text').textContent += ' · read-only';
}

async function renderHero() {
  const cur = status.current;
  if (!cur) {
    $('#now-name').textContent = status.inRotation ? 'Waiting' : 'No apps yet';
    $('#now-path').textContent = status.inRotation
      ? 'Nothing has been sent to the matrix yet.'
      : 'Add apps to star_modules, or use Add apps.';
    $('#kicker').textContent = 'Idle';
    if (shownAt !== 'idle') {
      hero.setPixels(status.inRotation ? scenes.waiting() : scenes.empty());
      shownAt = 'idle';
    }
    return;
  }
  $('#kicker').textContent = 'Now showing';
  $('#now-name').textContent = cur.name;
  $('#now-path').textContent = cur.id;
  if (shownAt !== status.renderedAt) {
    const first = shownAt === null;
    shownAt = status.renderedAt;
    try {
      const blob = await api('/api/apps/current');
      if (blob) {
        await hero.setImage(blob);
        if (!first) hero.flash();
      }
    } catch { /* the next poll retries */ }
    $('#hero').setAttribute('aria-label', 'The matrix display, showing ' + cur.name);
  }
  renderChips(cur);
}

function renderChips(cur) {
  const chips = $('#chips');
  chips.replaceChildren();
  const full = apps.find((a) => a.id === cur.id) || cur;
  if (Array.isArray(full.config) && full.config.length) {
    for (const e of full.config) {
      const v = typeof e.value === 'string' ? e.value : JSON.stringify(e.value);
      chips.append(h('span.chip', { title: `${e.id}=${v}` }, `${e.id}=${v.length > 40 ? v.slice(0, 40) + '…' : v}`));
    }
  } else if (full.hasConfig) {
    chips.append(h('span.faint', { style: 'font-size: 13px; padding: 6px 0' }, status.auth.authenticated ? 'Has config' : 'Sign in to see its config'));
  } else {
    chips.append(h('span.faint', { style: 'font-size: 13px; padding: 6px 0' }, 'No config'));
  }
}

function renderStats() {
  $('#stat-rotation').textContent = status.inRotation;
  $('#stat-failed').textContent = status.failed;
  if (status.current) {
    $('#stat-render').textContent = status.renderMs < 1000 ? status.renderMs + 'ms' : (status.renderMs / 1000).toFixed(1) + 's';
    $('#stat-render-label').textContent = 'render · ' + fmtAgo(status.renderedAt);
  } else {
    $('#stat-render').textContent = (status.renderTimeoutMs / 1000) + 's';
    $('#stat-render-label').textContent = 'render limit';
  }
  $('#render-limit').textContent = 'Render limit ' + status.renderTimeoutMs / 1000 + 's';
}

function tileFor(app, n) {
  const m = h('div.matrix');
  const label = h('span.tile-label');
  const el = h('a.tile', { href: '/app.html?id=' + encodeURIComponent(app.id), style: `animation-delay: ${Math.min(n, 12) * 60}ms` },
    m,
    h('div.tile-meta', {},
      h('span', {}, h('span.tile-name', { text: app.name }), h('span.tile-path', { text: app.id })),
      label));
  const matrix = new Matrix(m, { fps: 10 });
  const t = { el, matrix, label, loaded: false };
  whenVisible(el, () => loadPreview(app, t));
  return t;
}

async function loadPreview(app, t) {
  if (t.loaded) return;
  t.loaded = true;
  try {
    const blob = await queue(() => api('/api/apps/preview?id=' + encodeURIComponent(app.id)));
    await t.matrix.setImage(blob);
  } catch {
    t.matrix.setPixels(scenes.err());
  }
}

function renderRotation() {
  const grid = $('#rotation');
  const key = apps.map((a) => a.id).join('|');
  if (key !== appsKey) {
    appsKey = key;
    tiles.clear();
    grid.replaceChildren();
    if (!apps.length) {
      grid.append(h('div.empty', {}, 'No apps in the rotation. ', status.canInstall && status.auth.enabled ? h('a', { href: '/add.html' }, 'Add some') : 'Put .star files in star_modules and rescan.'));
    }
    apps.forEach((a, n) => {
      const t = tileFor(a, n);
      tiles.set(a.id, t);
      grid.append(t.el);
    });
  }
  const order = apps.map((a) => a.id);
  const curIdx = status.current ? order.indexOf(status.current.id) : -1;
  const nextId = status.next[0]?.id;
  for (const [id, t] of tiles) {
    const isCur = status.current?.id === id;
    t.el.classList.toggle('current', isCur);
    let label;
    if (isCur) label = 'Showing';
    else if (id === nextId) label = 'Up next';
    else {
      const pos = curIdx < 0 ? order.indexOf(id) + 1 : ((order.indexOf(id) - curIdx + order.length) % order.length) + 1;
      label = String(pos).padStart(2, '0');
    }
    t.label.textContent = label;
    // Keep the "Showing" tile in step with the hero.
    if (isCur && t.shownAt !== status.renderedAt) {
      t.shownAt = status.renderedAt;
      if (t.loaded) api('/api/apps/current').then((b) => b && t.matrix.setImage(b)).catch(() => {});
    }
  }
}

let failedKey = null;
function renderFailed(failed) {
  $('#failed-section').hidden = failed.length === 0;
  $('#failed-count').textContent = failed.length;
  const key = failed.map((f) => f.module.id + '\n' + f.error).join('|');
  if (key === failedKey) return;
  failedKey = key;
  const grid = $('#failed');
  grid.replaceChildren(...failed.map((f, n) => {
    const m = h('div.matrix', { style: `animation-delay: ${n * 1.1}s` });
    new Matrix(m).setPixels(scenes.err());
    return h('a.tile.failed-tile', { href: '/app.html?id=' + encodeURIComponent(f.module.id) },
      m,
      h('div', { style: 'display: flex; flex-direction: column; gap: 6px; min-width: 0; padding: 2px 4px' },
        h('span.tile-name', { text: f.module.name }),
        h('span.error-text', { text: f.error })));
  }));
}

async function refresh() {
  try {
    const [st, list, failed] = await Promise.all([api('/api/status'), api('/api/apps'), api('/api/apps/failed')]);
    status = st;
    apps = list;
    renderHeader();
    renderStats();
    renderRotation();
    renderFailed(failed);
    await renderHero();
  } catch (e) {
    $('#live').classList.add('off');
    $('#live-text').textContent = 'Offline';
  }
}

setupButtons();
refresh();
setInterval(() => { if (!document.hidden) refresh(); }, 3000);
document.addEventListener('visibilitychange', () => { if (!document.hidden) refresh(); });
