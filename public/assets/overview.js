import { api, $, h, toast, busy, replay, loginURL, icons, fmtAgo, whenVisible, limiter, retryText } from './common.js';
import { Matrix, scenes } from './led.js';
import { applyBrightness, DAYS, daysLabel } from './schedule.js';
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
  $('#pl-new').innerHTML = icons.plus + '<span class="label">New playlist</span>';
  $('#pl-new').addEventListener('click', () => openPlaylist(null));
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
      plKey = '';
      previews.clear();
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
  const playing = activePlaylist();
  $('#kicker').textContent = running ? `Now showing · ${running}` : playing ? `Now showing · ${playing.name}` : 'Now showing';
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

// Where an app came from, in words: "Local", "owner/repo" or "Uploaded".
function sourceText(app) {
  if (app.source === 'github') return app.id.split('/').slice(1, 3).join('/');
  return { local: 'Local', upload: 'Uploaded' }[app.source] || app.source;
}

function tileFor(app, n) {
  const m = h('div.matrix');
  const label = h('span.tile-label');
  const el = h('a.tile', { href: '/app.html?id=' + encodeURIComponent(app.id), title: app.id, style: `animation-delay: ${Math.min(n, 12) * 60}ms` },
    m,
    h('div.tile-meta', {},
      h('span', {}, h('span.tile-name', { text: app.name }), h('span.tile-sub', { text: sourceText(app) })),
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

// One preview render per app, shared by its library tile, the playlists it
// is in and the playlist editor.
const previews = new Map(); // app id -> promise of its preview image
function previewBlob(id) {
  let p = previews.get(id);
  if (!p) {
    p = queue(() => api('/api/apps/preview?id=' + encodeURIComponent(id)));
    previews.set(id, p);
    p.catch(() => previews.delete(id));
  }
  return p;
}

// A small matrix playing an app from the library.
function thumb(id) {
  const m = h('div.matrix');
  const matrix = new Matrix(m, { fps: 10 });
  if (!apps.some((a) => a.id === id)) matrix.setPixels(scenes.err());
  else whenVisible(m, () => previewBlob(id).then((blob) => matrix.setImage(blob)).catch(() => matrix.setPixels(scenes.err())));
  return m;
}

async function loadPreview(app, t) {
  if (t.loaded) return;
  t.loaded = true;
  try {
    await t.matrix.setImage(await previewBlob(app.id));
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
      grid.append(h('div.empty', {}, 'Your library is empty. ', status.canInstall && status.auth.enabled ? h('a', { href: '/add.html' }, 'Add some') : 'Put .star files in star_modules and rescan.'));
    }
    apps.forEach((a, n) => {
      const t = tileFor(a, n);
      tiles.set(a.id, t);
      grid.append(t.el);
    });
  }
  const playable = eligibility();
  const nextId = status.next[0]?.id;
  for (const [id, t] of tiles) {
    const isCur = status.current?.id === id;
    t.el.classList.toggle('current', isCur);
    let label;
    const resting = !isCur && !playable(id);
    t.el.classList.toggle('resting', resting);
    if (isCur) label = 'Showing';
    else if (resting) label = status.schedule.active.length ? 'Not playing now' : activePlaylist() && !hiddenByRoutine(id) ? 'Not in playlist' : 'Scheduled only';
    else if (id === nextId) label = 'Up next';
    else label = ''; // in the queue: nothing worth a badge
    t.label.textContent = label;
    t.label.classList.toggle('next', label === 'Up next');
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

// Each playlist is a row: its name, whether it is playing, when it is set to
// play, and its apps as they look on the matrix. Playing one narrows the
// matrix to its apps; stopping it goes back to the whole library.
//
// A playlist's schedule is stored as a routine that plays it (/api/routines).
const gear = '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3h.1a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8v.1a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/></svg>';

// The schedule the dashboard edits for a playlist: the first routine that plays it.
const scheduleOf = (p) => routines.find((r) => r.playlist === p.id) || null;
const whenText = (r) => `${daysLabel(r.days)} ${r.start}–${r.end}`;

let plKey = '';
function renderPlaylists() {
  const admin = status.auth.authenticated;
  const section = $('#playlists-section');
  section.hidden = !admin && !playlists.playlists.length;
  if (section.hidden) return;
  const running = status.schedule.active;
  const key = JSON.stringify([playlists, routines, admin, apps.map((a) => a.id), running]);
  if (key !== plKey) {
    plKey = key;
    const pl = activePlaylist();
    const names = running.map((x) => x.name).join(' and ');
    $('#pl-new').hidden = !admin;
    $('#playlist-note').textContent = !playlists.playlists.length ? ''
      : names ? `Playing ${names} on schedule until ${running[0].end}`
      : pl ? `Playing ${pl.name}`
      : 'Playing your whole library';
    const rows = playlists.playlists.map((p, n) => playlistRow(p, admin, n));
    if (!rows.length) {
      rows.push(h('div.empty', {}, 'No playlists yet. A playlist plays just the apps you pick from your library. ',
        h('button.link', { type: 'button', onclick: () => openPlaylist(null), text: 'Create one' })));
    }
    $('#playlists').replaceChildren(...rows);
    renderOtherSchedules(admin);
  }
  // Within the playlist that is playing, mark the app on the matrix now.
  for (const f of document.querySelectorAll('.pl-app')) {
    f.classList.toggle('current', !!f.closest('.playing') && f.dataset.app === status.current?.id);
  }
}

function playlistRow(p, admin, n) {
  const running = status.schedule.active;
  const mine = routines.filter((r) => r.playlist === p.id);
  const slot = running.find((x) => mine.some((r) => r.id === x.id)); // its schedule is on now
  const chosen = playlists.active === p.id;
  const on = !!slot || (chosen && !running.length);
  const sched = scheduleOf(p);
  const names = new Map(apps.map((a) => [a.id, a.name]));
  const count = p.apps.filter((id) => names.has(id)).length;
  const tag = slot ? `On schedule until ${slot.end}`
    : on ? 'Playing now'
    : chosen ? `Resumes after ${running.map((x) => x.name).join(' and ')}` : '';
  const settings = h('button.btn.small.ghost.icon', { type: 'button', title: `When ${p.name} plays`, 'aria-label': `When ${p.name} plays`, onclick: () => openSchedule(p) });
  settings.innerHTML = gear;
  return h('article.playlist' + (on ? '.playing' : ''), { style: `animation-delay: ${Math.min(n, 8) * 60}ms`, 'aria-label': p.name + (on ? ', playing' : '') },
    h('div.pl-head', {},
      h('div.pl-title', {},
        tag ? h('span.tag', { text: tag }) : null,
        h('h3', { text: p.name }),
        h('span.muted', { text: `${count} app${count === 1 ? '' : 's'}` }),
        sched?.enabled ? h('span.pl-when', { text: whenText(sched) }) : null),
      admin ? h('div.actions', {},
        slot ? null : h('button.btn.small' + (on ? '' : '.primary'), { type: 'button', title: on ? 'Go back to playing your whole library' : `Play only the apps in ${p.name}`, onclick: () => choosePlaylist(on ? '' : p.id, p.name) }, on ? 'Stop playing' : 'Play'),
        h('button.btn.small.ghost', { type: 'button', onclick: () => openPlaylist(p) }, 'Edit'),
        settings) : null),
    h('div.pl-apps', {}, p.apps.map((id) =>
      h('figure.pl-app', { 'data-app': id }, thumb(id), h('figcaption', { text: names.get(id) || 'Removed app' })))));
}

// Schedules made before playlists had their own: ones for hand-picked apps,
// for a playlist that is gone, or a second one for the same playlist. They
// still run, so they are listed here where they can be removed.
function renderOtherSchedules(admin) {
  const first = new Set(playlists.playlists.map((p) => scheduleOf(p)?.id));
  const others = routines.filter((r) => !first.has(r.id));
  const box = $('#other-schedules');
  box.hidden = !others.length;
  if (box.hidden) return;
  box.replaceChildren(
    h('span.hint', { text: 'Older schedules that are not tied to one playlist. They still run.' }),
    ...others.map((r) => h('div.other-schedule', {},
      h('span', {}, h('strong', { text: r.name }), ` · ${whenText(r)}${r.enabled ? '' : ' · off'}`),
      admin ? h('button.btn.small.ghost.danger', { type: 'button', text: 'Remove', onclick: async () => {
        if (!confirm(`Remove the schedule “${r.name}”? Its apps stay in your library.`)) return;
        try { await api('/api/routines/' + encodeURIComponent(r.id), { method: 'DELETE' }); toast(`Removed ${r.name}`); refresh(); }
        catch (e) { toast(e.message, { bad: true }); }
      } }) : null)));
}

// --- when a playlist plays

const scDlg = $('#sched');
let scPlaylist = null;
let scDays = new Set();

function renderScDays() {
  $('#sc-days').replaceChildren(...DAYS.map(([d, n]) => {
    const b = h('button', { type: 'button', 'aria-pressed': String(scDays.has(d)), 'aria-label': n, text: n.slice(0, 2) });
    b.addEventListener('click', () => {
      if (scDays.has(d)) scDays.delete(d); else scDays.add(d);
      renderScDays();
      $('#sc-error').textContent = '';
    });
    return b;
  }));
}

function syncSched() {
  const on = $('#sc-on').checked;
  $('#sc-fields').style.opacity = on ? '1' : '.4';
  $('#sc-fields').inert = !on;
  $('#sc-overnight').hidden = !($('#sc-start').value && $('#sc-end').value && $('#sc-start').value > $('#sc-end').value);
  $('#sc-brightness-field').hidden = !$('#sc-use-brightness').checked;
  $('#sc-brightness-value').textContent = $('#sc-brightness').value + '%';
  $('#sc-error').textContent = '';
}

function openSchedule(p) {
  scPlaylist = p;
  const r = scheduleOf(p);
  $('#sc-title').textContent = `When ${p.name} plays`;
  $('#sc-intro').textContent = 'You can play it yourself at any time. A schedule plays it for you.';
  $('#sc-on').checked = r ? r.enabled : true;
  scDays = new Set(r?.days ?? [1, 2, 3, 4, 5]);
  $('#sc-start').value = r?.start ?? '07:00';
  $('#sc-end').value = r?.end ?? '09:00';
  $('#sc-hide').checked = r?.hideOutside ?? false;
  $('#sc-use-brightness').checked = r?.brightness != null;
  $('#sc-brightness').value = r?.brightness ?? status.schedule.brightness;
  renderScDays();
  syncSched();
  scDlg.showModal();
}

$('#sc-form').addEventListener('input', syncSched);
$('#sc-cancel').addEventListener('click', () => scDlg.close());
document.querySelectorAll('#sched .presets button').forEach((b) => b.addEventListener('click', () => {
  scDays = new Set(b.dataset.days.split(',').map(Number));
  renderScDays();
}));
$('#sc-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const p = scPlaylist, r = scheduleOf(p), on = $('#sc-on').checked;
  if (!on && !r) { scDlg.close(); return; } // nothing was scheduled and nothing is wanted
  const body = {
    name: p.name, enabled: on, days: [...scDays], start: $('#sc-start').value, end: $('#sc-end').value,
    apps: [], playlist: p.id, hideOutside: $('#sc-hide').checked,
    brightness: $('#sc-use-brightness').checked ? Number($('#sc-brightness').value) : undefined,
  };
  const problem = !body.days.length ? 'Pick at least one day.' : !body.start || !body.end ? 'Set when it starts and ends.' : '';
  if (problem) {
    $('#sc-error').textContent = problem;
    replay($('#sc-form'), 'shake');
    return;
  }
  const btn = $('#sc-save');
  busy(btn, true, 'Saving…');
  try {
    if (r) await api('/api/routines/' + encodeURIComponent(r.id), { method: 'PUT', json: body });
    else await api('/api/routines', { method: 'POST', json: body });
    scDlg.close();
    toast(on ? `${p.name} plays ${whenText(body)}` : `${p.name} no longer plays on a schedule`);
    refresh();
  } catch (err) {
    $('#sc-error').textContent = err.message;
  } finally {
    busy(btn, false);
  }
});

async function choosePlaylist(id, label) {
  if (id === playlists.active) return;
  const before = playlists.active;
  playlists.active = id; // show the choice at once
  plKey = '';
  renderPlaylists();
  renderRotation();
  try {
    await api('/api/playlists/active', { method: 'PUT', json: { id } });
    toast(id ? `Playing ${label}` : 'Playing your whole library');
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
  if (!known.length) {
    $('#pl-apps').replaceChildren(h('span.hint', { text: 'Your library is empty. Add some apps first.' }));
  } else $('#pl-apps').replaceChildren(...known.map(([id, name]) => {
    const b = h('button.pick-tile', { type: 'button', 'aria-pressed': String(plPicks.has(id)), title: id },
      thumb(id), h('span.pick-name', {}, h('span.pick-box', { 'aria-hidden': 'true' }), h('span', { text: name })));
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
    // Its schedules carry its name, so keep them in step.
    for (const r of routines.filter((x) => x.playlist === saved.id && x.name !== saved.name)) {
      await api('/api/routines/' + encodeURIComponent(r.id), { method: 'PUT', json: { ...r, name: saved.name } }).catch(() => {});
    }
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
  if (!p || !confirm(`Delete the playlist ${p.name}${scheduleOf(p) ? ' and its schedule' : ''}? Its apps stay in your library.`)) return;
  try {
    // The server keeps a playlist that still has a schedule, so those go first.
    for (const r of routines.filter((x) => x.playlist === p.id)) await api('/api/routines/' + encodeURIComponent(r.id), { method: 'DELETE' });
    await api('/api/playlists/' + encodeURIComponent(p.id), { method: 'DELETE' });
    plDlg.close();
    toast(`Deleted ${p.name}`);
    refresh();
  } catch (err) {
    $('#pl-error').textContent = err.message;
  }
});

// --- messages

// The dashboard's own palette, so a message looks on the matrix as it does here.
const COLOURS = [['#F5F5F7', 'White'], ['#FFB866', 'Amber'], ['#FF7A90', 'Coral'], ['#8FE3C8', 'Mint'], ['#8FC8FF', 'Sky'], ['#B9A8FF', 'Violet']];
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
