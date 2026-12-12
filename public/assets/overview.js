import { api, $, h, toast, busy, replay, loginURL, icons, whenVisible, limiter, retryText } from './common.js';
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
// The schedule the dashboard edits for a playlist: the first routine that plays it.
const scheduleOf = (p) => routines.find((r) => r.playlist === p.id) || null;
const whenText = (r) => `${daysLabel(r.days)} ${r.start}–${r.end}`;

// When a playlist plays, at a glance: the times, over a dot for each day of the week.
function whenBadge(r) {
  return h('div.pl-when', { role: 'img', 'aria-label': `Plays ${whenText(r)}` },
    h('span.pl-time', { text: `${r.start}–${r.end}` }),
    h('span.pl-days', {}, DAYS.map(([d, n]) => h('span' + (r.days.includes(d) ? '.on' : ''), { text: n[0] }))));
}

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
  return h('article.playlist' + (on ? '.playing' : ''), { style: `animation-delay: ${Math.min(n, 8) * 60}ms`, 'aria-label': p.name + (on ? ', playing' : '') },
    h('div.pl-head', {},
      h('div.pl-title', {},
        tag ? h('span.tag', { text: tag }) : null,
        h('h3', { text: p.name }),
        h('span.muted', { text: `${count} app${count === 1 ? '' : 's'}` }),
        sched?.enabled ? whenBadge(sched) : null),
      admin ? h('div.actions', {},
        slot ? null : h('button.btn.small' + (on ? '' : '.primary'), { type: 'button', title: on ? 'Go back to playing your whole library' : `Play only the apps in ${p.name}`, onclick: () => choosePlaylist(on ? '' : p.id, p.name) }, on ? 'Stop playing' : 'Play'),
        h('button.btn.small.ghost', { type: 'button', onclick: () => openPlaylist(p) }, 'Edit')) : null),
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

// --- when a playlist plays: the Schedule part of the playlist editor

let scDays = new Set();

function renderScDays() {
  $('#sc-days').replaceChildren(...DAYS.map(([d, n]) => {
    const b = h('button', { type: 'button', 'aria-pressed': String(scDays.has(d)), 'aria-label': n, text: n.slice(0, 2) });
    b.addEventListener('click', () => {
      if (scDays.has(d)) scDays.delete(d); else scDays.add(d);
      renderScDays();
      syncSched();
    });
    return b;
  }));
}

function syncSched() {
  const on = $('#sc-on').checked, start = $('#sc-start').value, end = $('#sc-end').value;
  $('#sc-fields').inert = !on;
  $('#sc-overnight').classList.toggle('open', !!(start && end && start > end));
  $('#sc-brightness-field').classList.toggle('open', $('#sc-use-brightness').checked);
  $('#sc-brightness-value').textContent = $('#sc-brightness').value + '%';
  $('#sc-summary').textContent = on && scDays.size && start && end ? whenText({ days: [...scDays], start, end }) : on ? 'On' : 'Off';
  $('#pl-error').textContent = '';
}

function fillSchedule(p) {
  const r = p ? scheduleOf(p) : null;
  $('#sc-on').checked = !!r?.enabled;
  scDays = new Set(r?.days ?? [1, 2, 3, 4, 5]);
  $('#sc-start').value = r?.start ?? '07:00';
  $('#sc-end').value = r?.end ?? '09:00';
  $('#sc-hide').checked = r?.hideOutside ?? false;
  $('#sc-use-brightness').checked = r?.brightness != null;
  $('#sc-brightness').value = r?.brightness ?? status.schedule.brightness;
  $('#pl-sched').open = false;
  renderScDays();
  syncSched();
}

// What the Schedule part asks for, as the routine that plays the playlist.
function scheduleBody() {
  return {
    enabled: $('#sc-on').checked, days: [...scDays], start: $('#sc-start').value, end: $('#sc-end').value,
    apps: [], hideOutside: $('#sc-hide').checked,
    brightness: $('#sc-use-brightness').checked ? Number($('#sc-brightness').value) : undefined,
  };
}

$('#pl-sched').addEventListener('input', syncSched);
document.querySelectorAll('#pl-sched .presets button').forEach((b) => b.addEventListener('click', () => {
  scDays = new Set(b.dataset.days.split(',').map(Number));
  renderScDays();
  syncSched();
}));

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
    const b = h('button.pick-tile', { type: 'button', 'aria-pressed': String(plPicks.has(id)), title: id, 'data-name': name.toLowerCase() },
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
  filterPicks();
}

// Narrow the library to names that contain what was typed.
function filterPicks() {
  const q = $('#pl-search').value.trim().toLowerCase();
  let shown = 0;
  for (const b of document.querySelectorAll('#pl-apps .pick-tile')) {
    b.hidden = !!q && !b.dataset.name.includes(q);
    if (!b.hidden) shown++;
  }
  $('#pl-none').hidden = shown > 0 || !q;
}
$('#pl-search').addEventListener('input', filterPicks);
// Enter in the search box shouldn't save the playlist.
$('#pl-search').addEventListener('keydown', (e) => { if (e.key === 'Enter') e.preventDefault(); });

function openPlaylist(p) {
  plEditing = p;
  $('#pl-title').textContent = p ? `Edit ${p.name}` : 'New playlist';
  $('#pl-name').value = p?.name ?? '';
  plPicks = new Set(p?.apps ?? []);
  $('#pl-delete').hidden = !p;
  $('#pl-search').value = '';
  renderPlaylistPicks();
  fillSchedule(p);
  $('#pl-error').textContent = '';
  plDlg.showModal();
  $('#pl-name').focus();
}

$('#pl-cancel').addEventListener('click', () => plDlg.close());
$('#pl-name').addEventListener('input', () => { $('#pl-error').textContent = ''; });
$('#pl-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const body = { name: $('#pl-name').value.trim(), apps: [...plPicks] };
  const sched = scheduleBody();
  const schedProblem = !sched.enabled ? '' : !sched.days.length ? 'Pick at least one day for the schedule.' : !sched.start || !sched.end ? 'Set when the schedule starts and ends.' : '';
  const problem = !body.name ? 'Give the playlist a name.' : !body.apps.length ? 'Pick at least one app.' : schedProblem;
  if (problem) {
    if (problem === schedProblem) $('#pl-sched').open = true;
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
    // Its schedule is a routine that plays it and carries its name. One that
    // was never set up and isn't wanted is left alone.
    const [first, ...rest] = routines.filter((x) => x.playlist === saved.id);
    const json = { ...sched, name: saved.name, playlist: saved.id };
    if (first) await api('/api/routines/' + encodeURIComponent(first.id), { method: 'PUT', json });
    else if (sched.enabled) await api('/api/routines', { method: 'POST', json });
    for (const r of rest.filter((x) => x.name !== saved.name)) {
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
