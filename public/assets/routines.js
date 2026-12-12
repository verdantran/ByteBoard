import { api, $, h, toast, busy, replay, loginURL, icons } from './common.js';
import { DAYS, daysLabel, fmtDayTime } from './schedule.js';
import { setNav } from './shell.js';

let routines = [];
let playlists = [];  // from /api/playlists
let apps = [];       // apps the server knows: rotation and failed
let status = null;
let editing = null;  // routine being edited, or null for a new one
const dlg = $('#editor');

$('#new').innerHTML = icons.plus + '<span class="label">New routine</span>';

async function init() {
  status = await api('/api/status');
  setNav(status.auth, status.canInstall);
  if (!status.auth.enabled || !status.auth.authenticated) {
    location.replace(status.auth.enabled ? loginURL() : '/');
    return;
  }
  document.body.classList.remove('gated');
  if (!status.canSaveConfig) {
    $('#unavailable').hidden = false;
    $('#new').disabled = true;
  }
  const [rs, list, failed, pl] = await Promise.all([api('/api/routines'), api('/api/apps'), api('/api/apps/failed'), api('/api/playlists')]);
  routines = rs;
  playlists = pl.playlists;
  apps = [...list, ...failed.map((f) => f.module)];
  render();
}

function appName(id) {
  return apps.find((a) => a.id === id)?.name;
}

function playlistOf(r) {
  return r.playlist ? playlists.find((p) => p.id === r.playlist) : null;
}

// The apps a routine plays: its own, or its playlist's.
function routineApps(r) {
  return r.playlist ? playlistOf(r)?.apps ?? [] : r.apps ?? [];
}

function renderNow() {
  const s = status.schedule;
  const box = $('#now');
  box.hidden = false;
  if (s.active.length) {
    box.replaceChildren(h('span.tag', { text: 'Running now' }), h('span', { text: ` ${s.active.map((r) => r.name).join(' and ')} until ${s.active[0].end}.` }));
  } else if (s.next) {
    box.replaceChildren(h('span', { text: `Next: ${s.next.name}, ${fmtDayTime(s.next.at, s.timeZone)}. Times are ${s.timeZone}.` }));
  } else {
    box.replaceChildren(h('span', { text: `No routines scheduled. Times are ${s.timeZone}.` }));
  }
}

function render() {
  renderNow();
  const active = new Set(status.schedule.active.map((r) => r.id));
  const list = $('#list');
  if (!routines.length) {
    list.replaceChildren(h('div.empty', { style: 'grid-column: 1 / -1' }, 'No routines yet. ', status.canSaveConfig ? h('button.link', { type: 'button', onclick: () => openEditor(null), text: 'Create one' }) : ''));
    return;
  }
  list.replaceChildren(...routines.map((r, n) => {
    const toggle = h('input', { type: 'checkbox', role: 'switch', 'aria-label': `${r.name} on` });
    toggle.checked = r.enabled;
    toggle.addEventListener('change', () => save({ ...r, enabled: toggle.checked }, r.id, toggle.checked ? `${r.name} is on` : `${r.name} is off`));
    const ids = routineApps(r);
    const missing = ids.filter((id) => !appName(id)).length;
    const pl = playlistOf(r);
    return h('div.card.routine' + (r.enabled ? '' : '.off') + (active.has(r.id) ? '.running' : ''), { style: `animation: rise .5s ${n * 60}ms var(--ease) both` },
      h('div', { style: 'display: flex; justify-content: space-between; align-items: flex-start; gap: 12px' },
        h('div', { style: 'display: flex; flex-direction: column; gap: 6px; min-width: 0' },
          active.has(r.id) ? h('span.tag', { text: 'Running now' }) : null,
          h('h3', { text: r.name }),
          h('span.routine-time', { text: `${r.start}–${r.end}` })),
        h('label.switch', {}, toggle)),
      h('div', { style: 'display: flex; flex-direction: column; gap: 8px' },
        h('div.daydots', { 'aria-label': daysLabel(r.days) }, DAYS.map(([d, n]) => h('span' + (r.days.includes(d) ? '.on' : ''), { text: n[0], title: n }))),
        h('span.muted', { style: 'font-size: 13px', text: daysLabel(r.days) + (r.start > r.end ? ' · runs past midnight' : '') })),
      h('div.chips', {},
        r.playlist ? h('span.chip', { style: 'color: var(--accent)', text: pl ? `Playlist: ${pl.name}` : 'Playlist deleted' }) : null,
        ids.filter(appName).map((id) => h('span.chip', { text: appName(id) })),
        missing ? h('span.chip', { style: 'color: var(--bad)', text: `${missing} app${missing === 1 ? '' : 's'} removed` }) : null),
      h('span.faint', { style: 'font-size: 13px' },
        [r.hideOutside ? 'Only shown during this routine' : 'Also in the normal rotation', r.brightness != null ? `brightness ${r.brightness}%` : null].filter(Boolean).join(' · ')),
      h('div.actions', {},
        h('button.btn.small', { type: 'button', onclick: () => openEditor(r), text: 'Edit' }),
        h('button.btn.small.ghost.danger', { type: 'button', onclick: () => remove(r), text: 'Delete' })));
  }));
}

async function save(r, id, message) {
  try {
    const body = { name: r.name, enabled: r.enabled, days: r.days, start: r.start, end: r.end, apps: r.apps ?? [], playlist: r.playlist || undefined, hideOutside: r.hideOutside, brightness: r.brightness ?? undefined };
    const saved = id
      ? await api('/api/routines/' + encodeURIComponent(id), { method: 'PUT', json: body })
      : await api('/api/routines', { method: 'POST', json: body });
    routines = id ? routines.map((x) => (x.id === id ? saved : x)) : [...routines, saved];
    status = await api('/api/status');
    render();
    toast(message);
    return true;
  } catch (e) {
    toast(e.message, { bad: true });
    render();
    return false;
  }
}

async function remove(r) {
  if (!confirm(`Delete the routine “${r.name}”? Its apps stay installed.`)) return;
  try {
    await api('/api/routines/' + encodeURIComponent(r.id), { method: 'DELETE' });
    routines = routines.filter((x) => x.id !== r.id);
    status = await api('/api/status');
    render();
    toast(`Deleted ${r.name}`);
  } catch (e) {
    toast(e.message, { bad: true });
  }
}

// --- editor

const form = {
  days: new Set(),
  apps: new Set(),
};

function renderDays() {
  $('#days').replaceChildren(...DAYS.map(([d, n]) => {
    const b = h('button', { type: 'button', 'aria-pressed': String(form.days.has(d)), 'aria-label': n, text: n.slice(0, 2) });
    b.addEventListener('click', () => {
      if (form.days.has(d)) form.days.delete(d); else form.days.add(d);
      renderDays();
    });
    return b;
  }));
}

function renderApps() {
  const known = apps.map((a) => [a.id, a.name]);
  for (const id of form.apps) if (!known.some(([k]) => k === id)) known.push([id, 'Removed app']);
  $('#apps').replaceChildren(...known.map(([id, name]) => {
    const b = h('button.pick', { type: 'button', 'aria-pressed': String(form.apps.has(id)), title: id, text: name });
    b.addEventListener('click', () => {
      if (form.apps.has(id)) form.apps.delete(id); else form.apps.add(id);
      b.setAttribute('aria-pressed', String(form.apps.has(id)));
      $('#app-count').textContent = `${form.apps.size} selected`;
    });
    return b;
  }));
  $('#app-count').textContent = `${form.apps.size} selected`;
}

function renderPlaylistPick() {
  const sel = $('#playlist');
  sel.replaceChildren(...playlists.map((p) => h('option', { value: p.id, text: `${p.name} (${p.apps.length} app${p.apps.length === 1 ? '' : 's'})` })));
  if (form.playlist && playlists.some((p) => p.id === form.playlist)) sel.value = form.playlist;
  const none = !playlists.length;
  sel.disabled = none;
  $('#playlist-hint').textContent = none ? 'No playlists yet: make one on the Overview page.' : 'Plays whatever is in the playlist, including later changes to it.';
}

function setMode(mode) {
  form.mode = mode;
  for (const b of document.querySelectorAll('#app-mode button')) b.setAttribute('aria-pressed', String(b.dataset.mode === mode));
  $('#apps').hidden = mode !== 'apps';
  $('#playlist-field').hidden = mode !== 'playlist';
  $('#app-count').hidden = mode !== 'apps';
}

function syncEditor() {
  $('#overnight').hidden = !($('#start').value && $('#end').value && $('#start').value > $('#end').value);
  $('#brightness-field').hidden = !$('#use-brightness').checked;
  $('#brightness-value').textContent = $('#brightness').value + '%';
}

function openEditor(r) {
  editing = r;
  $('#editor-title').textContent = r ? `Edit ${r.name}` : 'New routine';
  $('#name').value = r?.name ?? '';
  form.days = new Set(r?.days ?? [1, 2, 3, 4, 5]);
  form.apps = new Set(r?.apps ?? []);
  form.playlist = r?.playlist ?? '';
  $('#start').value = r?.start ?? '05:00';
  $('#end').value = r?.end ?? '06:00';
  $('#hide').checked = r?.hideOutside ?? true;
  $('#use-brightness').checked = r?.brightness != null;
  $('#brightness').value = r?.brightness ?? status.schedule.brightness;
  $('#error').textContent = '';
  renderDays();
  renderApps();
  renderPlaylistPick();
  setMode(r?.playlist ? 'playlist' : 'apps');
  syncEditor();
  dlg.showModal();
  $('#name').focus();
}

for (const id of ['#start', '#end', '#use-brightness', '#brightness']) $(id).addEventListener('input', syncEditor);
$('#form').addEventListener('input', () => { $('#error').textContent = ''; });
$('#form').addEventListener('click', (e) => { if (e.target.closest('.pick, .days button, .presets button')) $('#error').textContent = ''; });
document.querySelectorAll('.presets button').forEach((b) => b.addEventListener('click', () => {
  form.days = new Set(b.dataset.days.split(',').map(Number));
  renderDays();
}));
$('#cancel').addEventListener('click', () => dlg.close());
for (const b of document.querySelectorAll('#app-mode button')) b.addEventListener('click', () => { setMode(b.dataset.mode); $('#error').textContent = ''; });
$('#new').addEventListener('click', () => openEditor(null));

$('#form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const err = $('#error');
  const r = {
    name: $('#name').value.trim(),
    enabled: editing ? editing.enabled : true,
    days: [...form.days],
    start: $('#start').value,
    end: $('#end').value,
    apps: form.mode === 'apps' ? [...form.apps] : [],
    playlist: form.mode === 'playlist' ? $('#playlist').value : '',
    hideOutside: $('#hide').checked,
    brightness: $('#use-brightness').checked ? Number($('#brightness').value) : null,
  };
  const problem = !r.name ? 'Give the routine a name.' : !r.days.length ? 'Pick at least one day.' : !r.start || !r.end ? 'Set when it starts and ends.' : form.mode === 'playlist' ? (!r.playlist ? 'Pick a playlist, or make one on the Overview page first.' : '') : !r.apps.length ? 'Pick at least one app.' : '';
  if (problem) {
    err.textContent = problem;
    replay($('#form'), 'shake');
    return;
  }
  const btn = $('#save');
  busy(btn, true, 'Saving…');
  const ok = await save(r, editing?.id, editing ? `Saved ${r.name}` : `Created ${r.name}`);
  busy(btn, false);
  if (ok) dlg.close();
});

init().catch((e) => {
  document.body.classList.remove('gated');
  toast(e.message, { bad: true });
});
