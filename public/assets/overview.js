import { api, $, h, toast, busy, replay, loginURL, icons, fmtAgo, whenVisible, limiter, retryText } from './common.js';
import { Matrix, scenes } from './led.js';
import { applyBrightness } from './schedule.js';
import { setNav } from './shell.js';

const hero = new Matrix($('#hero'));
const queue = limiter(3);
let status = null;
let routines = [];
let playlists = { active: '', playlists: [] };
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
  // shell.js signs out; this page carries on, read-only.
  document.addEventListener('byteboard:signout', (e) => {
    e.preventDefault();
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
  setNav(a, status.canInstall);
  $('#rescan').hidden = !admin;
  $('#skip').hidden = !admin;
  const sch = status.schedule;
  const bright = $('#bright');
  bright.hidden = false;
  const where = sch.source === 'default' ? '' : sch.source === 'quiet' ? ' · quiet hours' : ' · ' + sch.source;
  bright.innerHTML = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>';
  bright.append((sch.brightness === 0 ? 'Display off' : sch.brightness + '%') + where);
  bright.title = 'Matrix brightness';
  applyBrightness($('#hero'), $('.hero-display .glow'), sch.brightness);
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
  const running = status.schedule.active.map((x) => x.name).join(' + ');
  $('#kicker').textContent = running ? `Now showing · ${running}` : 'Now showing';
  if ($('#now-name').textContent !== cur.name) {
    $('#now-name').textContent = cur.name;
    replay($('#now-name'), 'resolve');
  }
  $('#now-path').textContent = cur.source === 'builtin' ? 'Sent from the dashboard · the rotation carries on after it' : cur.id;
  if (shownAt !== status.renderedAt) {
    const first = shownAt === null;
    shownAt = status.renderedAt;
    try {
      const blob = await api('/api/apps/current');
      if (blob) {
        // Change over as the matrix does, with the server's transition.
        const d = status.schedule.display;
        if (first || !d) await hero.setImage(blob);
        else await hero.transitionTo(blob, d.transition, d.transitionMs);
      }
    } catch { /* the next poll retries */ }
    $('#hero').setAttribute('aria-label', 'The matrix display, showing ' + cur.name);
  }
  renderChips(cur);
}

function renderChips(cur) {
  const chips = $('#chips');
  chips.replaceChildren();
  if (cur.source === 'builtin') return;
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
  $('#stat-failed').parentElement.classList.toggle('bad', status.failed > 0);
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
  // Opening an app: this tile's matrix, not the big one, becomes the app page's.
  el.addEventListener('click', () => {
    $('.hero-display .bezel').style.viewTransitionName = 'none';
    m.style.viewTransitionName = 'matrix';
  });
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
  const playable = eligibility();
  const order = apps.map((a) => a.id).filter(playable);
  const curIdx = status.current ? order.indexOf(status.current.id) : -1;
  const nextId = status.next[0]?.id;
  for (const [id, t] of tiles) {
    const isCur = status.current?.id === id;
    t.el.classList.toggle('current', isCur);
    let label;
    const resting = !isCur && !playable(id);
    t.el.classList.toggle('resting', resting);
    if (isCur) label = 'Showing';
    else if (resting) label = status.schedule.active.length ? 'Not in routine' : activePlaylist() && !hiddenByRoutine(id) ? 'Not in playlist' : 'Routine only';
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
function activePlaylist() {
  return playlists.playlists.find((p) => p.id === playlists.active) || null;
}

// The apps a routine plays: its own, or its playlist's.
function routineApps(r) {
  return r.playlist ? playlists.playlists.find((p) => p.id === r.playlist)?.apps ?? [] : r.apps;
}

function hiddenByRoutine(id) {
  return routines.some((r) => r.enabled && r.hideOutside && routineApps(r).includes(id));
}

// Which apps can play now; mirrors the server's rule (eligibleLocked): a
// running routine decides, otherwise the chosen playlist, minus apps kept
// for routines only.
function eligibility() {
  const ids = new Set(apps.map((a) => a.id));
  const active = routines.filter((r) => status.schedule.active.some((x) => x.id === r.id));
  const on = new Set(active.flatMap(routineApps).filter((id) => ids.has(id)));
  if (on.size) return (id) => on.has(id);
  const base = (id) => !hiddenByRoutine(id);
  const pl = activePlaylist();
  if (pl) {
    const inPl = new Set(pl.apps.filter((id) => ids.has(id) && base(id)));
    if (inPl.size) return (id) => inPl.has(id);
  }
  return base;
}

// --- playlists

let plKey = '';
function renderPlaylists() {
  const admin = status.auth.authenticated;
  const section = $('#playlists-section');
  section.hidden = !admin && !playlists.playlists.length;
  if (section.hidden) return;
  const key = JSON.stringify([playlists, admin, apps.length]);
  if (key === plKey) return;
  plKey = key;
  const ids = new Set(apps.map((a) => a.id));
  const chip = (id, label, n) => {
    const b = h('button.cat', { type: 'button', 'aria-pressed': String(playlists.active === id), disabled: !admin || null }, label, h('span.cat-n', { text: String(n) }));
    if (admin) b.addEventListener('click', () => choosePlaylist(id, label));
    return b;
  };
  const pl = activePlaylist();
  // replaceChildren, unlike h(), turns null into the text "null", so leave out what isn't shown.
  $('#playlist-bar').replaceChildren(...[
    chip('', 'All apps', apps.length),
    ...playlists.playlists.map((p) => chip(p.id, p.name, p.apps.filter((id) => ids.has(id)).length)),
    admin && pl ? h('button.link', { type: 'button', onclick: () => openPlaylist(pl), text: `Edit ${pl.name}` }) : null,
    admin ? h('button.link', { type: 'button', onclick: () => openPlaylist(null), text: 'New playlist' }) : null,
  ].filter(Boolean));
  $('#playlist-note').textContent = status.schedule.active.length && pl
    ? `${pl.name} resumes when the routine ends`
    : 'Choose which apps the matrix plays';
}

async function choosePlaylist(id, label) {
  if (id === playlists.active) return;
  const before = playlists.active;
  playlists.active = id; // show the choice at once
  plKey = '';
  renderPlaylists();
  renderRotation();
  try {
    await api('/api/playlists/active', { method: 'PUT', json: { id } });
    toast(id ? `Playing ${label}` : 'Playing all apps');
    refresh();
  } catch (e) {
    playlists.active = before;
    plKey = '';
    renderPlaylists();
    toast(e.message, { bad: true });
  }
}

const plDlg = $('#pl-editor');
let plEditing = null;
let plPicks = new Set();

function renderPlaylistPicks() {
  const known = apps.map((a) => [a.id, a.name]);
  for (const id of plPicks) if (!known.some(([k]) => k === id)) known.push([id, 'Removed app']);
  $('#pl-apps').replaceChildren(...known.map(([id, name]) => {
    const b = h('button.pick', { type: 'button', 'aria-pressed': String(plPicks.has(id)), title: id, text: name });
    b.addEventListener('click', () => {
      if (plPicks.has(id)) plPicks.delete(id); else plPicks.add(id);
      b.setAttribute('aria-pressed', String(plPicks.has(id)));
      $('#pl-count').textContent = `${plPicks.size} selected`;
      $('#pl-error').textContent = '';
    });
    return b;
  }));
  $('#pl-count').textContent = `${plPicks.size} selected`;
}

function openPlaylist(p) {
  plEditing = p;
  $('#pl-title').textContent = p ? `Edit ${p.name}` : 'New playlist';
  $('#pl-name').value = p?.name ?? '';
  plPicks = new Set(p?.apps ?? []);
  $('#pl-delete').hidden = !p;
  $('#pl-error').textContent = '';
  renderPlaylistPicks();
  plDlg.showModal();
  $('#pl-name').focus();
}

$('#pl-cancel').addEventListener('click', () => plDlg.close());
$('#pl-name').addEventListener('input', () => { $('#pl-error').textContent = ''; });
$('#pl-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const body = { name: $('#pl-name').value.trim(), apps: [...plPicks] };
  const problem = !body.name ? 'Give the playlist a name.' : !body.apps.length ? 'Pick at least one app.' : '';
  if (problem) {
    $('#pl-error').textContent = problem;
    replay($('#pl-form'), 'shake');
    return;
  }
  const btn = $('#pl-save');
  busy(btn, true, 'Saving…');
  try {
    const saved = plEditing
      ? await api('/api/playlists/' + encodeURIComponent(plEditing.id), { method: 'PUT', json: body })
      : await api('/api/playlists', { method: 'POST', json: body });
    plDlg.close();
    toast(plEditing ? `Saved ${saved.name}` : `Created ${saved.name}`);
    if (!plEditing) await choosePlaylist(saved.id, saved.name); // a new playlist starts playing
    else refresh();
  } catch (err) {
    $('#pl-error').textContent = err.message;
  } finally {
    busy(btn, false);
  }
});
$('#pl-delete').addEventListener('click', async () => {
  const p = plEditing;
  if (!p || !confirm(`Delete the playlist ${p.name}? Its apps stay installed.`)) return;
  try {
    await api('/api/playlists/' + encodeURIComponent(p.id), { method: 'DELETE' });
    plDlg.close();
    toast(`Deleted ${p.name}`);
    refresh();
  } catch (err) {
    $('#pl-error').textContent = err.message;
  }
});

// --- messages

const COLOURS = [['#FFFFFF', 'White'], ['#FFB020', 'Amber'], ['#FF4D4D', 'Red'], ['#3DDC84', 'Green'], ['#4DA3FF', 'Blue'], ['#FF6FD8', 'Pink']];
let messageColour = COLOURS[0][0];

function setupMessage() {
  const box = $('#swatches');
  const sync = () => box.querySelectorAll('.swatch').forEach((s) => s.setAttribute('aria-checked', String(s.dataset.c === messageColour)));
  box.replaceChildren(...COLOURS.map(([c, name]) => {
    const b = h('button.swatch', { type: 'button', role: 'radio', 'aria-label': name, title: name, 'data-c': c, style: `--c: ${c}` });
    b.addEventListener('click', () => { messageColour = c; sync(); $('#message-text').style.color = c; });
    return b;
  }));
  sync();
  $('#message').addEventListener('submit', async (e) => {
    e.preventDefault();
    const input = $('#message-text');
    const text = input.value.trim();
    if (!text) { replay($('#message'), 'shake'); input.focus(); return; }
    const btn = $('#message-send');
    busy(btn, true, 'Sending…');
    try {
      await api('/api/message', { method: 'POST', json: { text, color: messageColour } });
      input.value = '';
      toast('Sent to the matrix');
      refresh();
    } catch (err) {
      toast(err.message, { bad: true });
    } finally {
      busy(btn, false);
    }
  });
}

function renderFailed(failed) {
  $('#failed-section').hidden = failed.length === 0;
  $('#failed-count').textContent = failed.length;
  const key = failed.map((f) => f.module.id + '\n' + f.error + '\n' + f.nextRetry).join('|');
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
        h('span.error-text', { text: f.error }),
        h('span.muted', { style: 'font-size: 12px', text: retryText(f) })));
  }));
}

async function refresh() {
  try {
    const [st, list, failed, rs, pl] = await Promise.all([api('/api/status'), api('/api/apps'), api('/api/apps/failed'), api('/api/routines'), api('/api/playlists')]);
    routines = rs;
    if (!plDlg.open) playlists = pl;
    status = st;
    apps = list;
    renderHeader();
    renderStats();
    $('#message').hidden = !st.auth.authenticated || !st.canSaveConfig;
    renderPlaylists();
    renderRotation();
    renderFailed(failed);
    await renderHero();
  } catch (e) {
    $('#live').classList.add('off');
    $('#live-text').textContent = 'Offline';
  }
}

// Back from an app page without a reload: the big matrix is the travelling one again.
addEventListener('pageshow', () => {
  $('.hero-display .bezel').style.viewTransitionName = '';
  for (const t of tiles.values()) t.matrix.el.style.viewTransitionName = '';
});

setupButtons();
setupMessage();
refresh();
setInterval(() => { if (!document.hidden) refresh(); }, 3000);
document.addEventListener('visibilitychange', () => { if (!document.hidden) refresh(); });
