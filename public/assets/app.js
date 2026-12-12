import { api, $, h, toast, busy, setLabel, replay, loginURL, icons, retryText } from './common.js';
import { Matrix, scenes } from './led.js';
import { setNav } from './shell.js';

const id = new URLSearchParams(location.search).get('id') || '';
const preview = new Matrix($('#preview'));
let app = null;
let status = null;
let fields = [];      // schema fields we render
let saved = {};       // id -> value as saved
let values = {};      // id -> value being edited
let previewTimer = 0;
let previewSeq = 0;

function entries(v) {
  return fields.filter((f) => v[f.id] !== undefined && v[f.id] !== '').map((f) => ({ id: f.id, value: v[f.id] }));
}

function isDirty() {
  return fields.some((f) => (values[f.id] ?? '') !== (saved[f.id] ?? ''));
}

async function load() {
  const [st, list, failed] = await Promise.all([api('/api/status'), api('/api/apps'), api('/api/apps/failed')]);
  status = st;
  setNav(st.auth, st.canInstall);
  const idx = list.findIndex((a) => a.id === id);
  const f = failed.find((x) => x.module.id === id);
  app = idx >= 0 ? list[idx] : f?.module;
  if (!app) {
    $('#name').textContent = 'App not found';
    $('#path').textContent = id;
    preview.setPixels(scenes.err());
    $('#config').hidden = true;
    $('#render').hidden = true;
    return;
  }
  document.title = app.name + ' · ByteBoard';
  $('#name').textContent = app.name;
  $('#path').textContent = app.id;
  const where = { local: 'star_modules', github: 'from GitHub', upload: 'uploaded' }[app.source] || app.source;
  $('#kicker').textContent = idx >= 0
    ? `App ${String(idx + 1).padStart(2, '0')} of ${String(list.length).padStart(2, '0')} · in rotation · ${where}`
    : `Failed · ${where}`;
  if (f) {
    $('#failed').hidden = false;
    $('#failed').replaceChildren(h('span.error-text', { text: f.error }), h('span.muted', { style: 'display: block; margin-top: 6px; font-size: 13px', text: retryText(f) }));
  }

  const authed = st.auth.authenticated;
  $('#show').hidden = !authed || idx < 0;
  $('#remove').hidden = !authed || !app.removable;
  if (app.codeUrl?.startsWith('https://github.com/')) {
    $('#code').href = app.codeUrl;
    $('#code').hidden = false;
    if (!$('#code svg')) $('#code').insertAdjacentHTML('beforeend', icons.external);
  }

  renderPreview({ fresh: false });
  await loadConfig(authed);
}

async function renderPreview({ fresh = true, config = null } = {}) {
  const seq = ++previewSeq;
  const btn = $('#render');
  busy(btn, true, 'Rendering…');
  try {
    const blob = config
      ? await api('/api/apps/preview?id=' + encodeURIComponent(id), { method: 'POST', json: config })
      : await api('/api/apps/preview?id=' + encodeURIComponent(id) + (fresh ? '&fresh=1' : ''));
    if (seq === previewSeq) await preview.setImage(blob);
  } catch (e) {
    if (seq === previewSeq) {
      preview.setPixels(scenes.failed());
      toast(e.message, { bad: true, ms: 6000 });
    }
  } finally {
    if (seq === previewSeq) busy(btn, false);
  }
}

async function loadConfig(authed) {
  const intro = $('#config-intro');
  if (!status.auth.enabled) {
    intro.textContent = 'Config editing is off: set ADMIN_PASSWORD on the server to enable it.';
    return;
  }
  if (!authed) {
    intro.replaceChildren('Sign in to see and change this app’s settings. ', h('a', { href: loginURL() }, 'Sign in'));
    return;
  }
  try {
    const [schema, cfg] = await Promise.all([
      api('/api/apps/schema?id=' + encodeURIComponent(id)),
      api('/api/apps/config?id=' + encodeURIComponent(id)),
    ]);
    const list = Array.isArray(cfg) ? cfg : Object.values(cfg || {});
    saved = {};
    for (const e of list) saved[e.id] = typeof e.value === 'string' ? e.value : JSON.stringify(e.value);
    fields = (schema?.schema || []).filter((f) => f.id);
    // Keep saved values the schema doesn't mention, so saving never drops them.
    for (const k of Object.keys(saved)) if (!fields.some((f) => f.id === k)) fields.push({ id: k, type: 'text', name: k });
    values = { ...saved };
    for (const f of fields) if (values[f.id] === undefined && f.default !== undefined) values[f.id] = String(f.default);
    saved = { ...values };
  } catch (e) {
    intro.textContent = 'Couldn’t read this app’s settings: ' + e.message;
    return;
  }
  if (!fields.length) {
    intro.textContent = 'This app has no settings.';
    return;
  }
  intro.textContent = 'Passed to pixlet as id=value. The preview updates as you edit; saving applies from the next render.';
  if (!status.canSaveConfig) intro.textContent += ' Saving needs a writable DATA_DIR on the server.';
  renderFields();
  $('#config-footer').hidden = false;
  $('#save').disabled = !status.canSaveConfig;
}

function change(fid, v, { live = true } = {}) {
  values[fid] = v;
  $('#dirty').hidden = !isDirty();
  if (!live) return;
  clearTimeout(previewTimer);
  previewTimer = setTimeout(() => renderPreview({ config: entries(values) }), 600);
}

function renderFields() {
  const box = $('#fields');
  box.replaceChildren(...fields.map(fieldEl));
  $('#dirty').hidden = !isDirty();
}

function label(f, forId) {
  return h('label', { for: forId }, f.name || f.id, h('span.field-id', { text: f.id }));
}

function fieldEl(f) {
  const fid = 'f-' + f.id;
  const val = values[f.id] ?? '';
  const desc = f.description ? h('span.hint', { text: f.description }) : null;
  switch (f.type) {
    case 'onoff':
    case 'toggle': {
      const input = h('input', { id: fid, type: 'checkbox', onchange: (e) => change(f.id, e.target.checked ? 'true' : 'false') });
      input.checked = val === 'true';
      return h('div.field', {}, h('label.check', { for: fid },
        h('span', { style: 'display: flex; flex-direction: column; gap: 2px' }, f.name || f.id, h('span.field-id', { text: f.id })), input), desc);
    }
    case 'dropdown': {
      const opts = [...(f.options || [])];
      // Keep a saved value the app's options don't list, rather than showing a blank.
      if (val && !opts.some((o) => o.value === val)) opts.push({ value: val, display: val + ' (saved)' });
      if (opts.length && opts.length <= 3) {
        const seg = h('div.seg', { role: 'group', 'aria-labelledby': fid + '-l' }, opts.map((o) => {
          const b = h('button', { type: 'button', 'aria-pressed': String(val === o.value), text: o.display || o.text || o.value });
          b.addEventListener('click', () => {
            seg.querySelectorAll('button').forEach((x) => x.setAttribute('aria-pressed', String(x === b)));
            change(f.id, o.value);
          });
          return b;
        }));
        return h('div.field', {}, h('span', { id: fid + '-l', style: 'font-size: 14px; font-weight: 500; display: flex; justify-content: space-between' }, f.name || f.id, h('span.field-id', { text: f.id })), seg, desc);
      }
      const sel = h('select.input', { id: fid, onchange: (e) => change(f.id, e.target.value) },
        opts.map((o) => h('option', { value: o.value, text: o.display || o.text || o.value })));
      sel.value = val;
      return h('div.field', {}, label(f, fid), sel, desc);
    }
    case 'color': {
      const input = h('input', { id: fid, type: 'color', value: /^#[0-9a-f]{6}$/i.test(val) ? val : '#ffffff', style: 'width: 4rem; height: 2.75rem; padding: 4px; border-radius: .75rem; border: 1px solid var(--line); background: var(--sunken)', oninput: (e) => change(f.id, e.target.value) });
      return h('div.field', {}, label(f, fid), input, desc);
    }
    case 'datetime': {
      const local = val ? new Date(val).toISOString().slice(0, 16) : '';
      const input = h('input.input', { id: fid, type: 'datetime-local', value: local, onchange: (e) => change(f.id, e.target.value ? new Date(e.target.value).toISOString() : '') });
      return h('div.field', {}, label(f, fid), input, desc);
    }
    case 'location':
      return locationField(f, fid, val, desc);
    default: {
      const supported = f.type === 'text' || !f.type;
      const input = h('input.input', { id: fid, value: val, oninput: (e) => change(f.id, e.target.value) });
      const note = supported ? desc : h('span.hint', { text: `This app asks for a “${f.type}” setting; enter its value as text.` });
      return h('div.field', {}, label(f, fid), input, note);
    }
  }
}

// A location is stored as a JSON string, the way pixlet's location field sends it.
function locationField(f, fid, val, desc) {
  let loc = {};
  try { loc = JSON.parse(val || '{}'); } catch { /* start empty */ }
  const zones = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : [];
  const update = () => {
    const next = { lat: lat.value, lng: lng.value, description: place.value, locality: place.value, timezone: tz.value };
    change(f.id, lat.value && lng.value ? JSON.stringify(next) : '');
  };
  const place = h('input.input', { id: fid, value: loc.locality || loc.description || '', placeholder: 'Place name', oninput: update });
  const lat = h('input.input', { 'aria-label': 'Latitude', value: loc.lat ?? '', placeholder: 'Latitude', inputmode: 'decimal', oninput: update });
  const lng = h('input.input', { 'aria-label': 'Longitude', value: loc.lng ?? '', placeholder: 'Longitude', inputmode: 'decimal', oninput: update });
  const tz = h('input.input', { 'aria-label': 'Timezone', value: loc.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone, list: fid + '-tz', oninput: update });
  return h('div.field', {}, label(f, fid), place,
    h('div', { style: 'display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px' }, lat, lng),
    tz, h('datalist', { id: fid + '-tz' }, zones.map((z) => h('option', { value: z }))), desc);
}

$('#config').addEventListener('submit', async (e) => {
  e.preventDefault();
  const btn = $('#save');
  busy(btn, true, 'Saving…');
  try {
    await api('/api/apps/config?id=' + encodeURIComponent(id), { method: 'PUT', json: entries(values) });
    saved = { ...values };
    $('#dirty').hidden = true;
    busy(btn, false);
    btn.classList.replace('primary', 'ok');
    btn.innerHTML = icons.check + '<span class="label">Saved</span>';
    replay(btn, 'pop');
    setTimeout(() => { btn.classList.replace('ok', 'primary'); btn.innerHTML = '<span class="label">Save config</span>'; }, 2200);
  } catch (err) {
    busy(btn, false);
    toast(err.message, { bad: true });
  }
});

$('#discard').addEventListener('click', () => {
  values = { ...saved };
  renderFields();
  renderPreview({ config: entries(values) });
});

$('#render').addEventListener('click', () => renderPreview({ fresh: true, config: isDirty() ? entries(values) : null }));

$('#show').addEventListener('click', async () => {
  const btn = $('#show');
  busy(btn, true, 'Sending…');
  try {
    await api('/api/apps/show?id=' + encodeURIComponent(id), { method: 'POST' });
    toast(`${app.name} is on the matrix`);
  } catch (e) {
    toast(e.message, { bad: true });
  } finally {
    busy(btn, false);
  }
});

$('#remove').addEventListener('click', async () => {
  if (!confirm(`Remove ${app.name}? Its files and saved config are deleted.`)) return;
  const btn = $('#remove');
  busy(btn, true, 'Removing…');
  try {
    await api('/api/apps?id=' + encodeURIComponent(id), { method: 'DELETE' });
    toast(`Removed ${app.name}`);
    setTimeout(() => location.assign('/'), 600);
  } catch (e) {
    busy(btn, false);
    toast(e.message, { bad: true });
  }
});

window.addEventListener('beforeunload', (e) => { if (fields.length && isDirty()) e.preventDefault(); });

load().catch((e) => toast(e.message, { bad: true }));
