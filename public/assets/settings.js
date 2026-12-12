import { api, $, h, toast, busy, replay, loginURL, fmtAgo } from './common.js';
import { Matrix, scenes } from './led.js';
import { applyBrightness } from './schedule.js';
import { setNav } from './shell.js';

const preview = new Matrix($('#preview'));
let saved = null;
let status = null;
let previewing = null; // which slider the preview is showing: 'normal' or 'quiet'

function values() {
  return {
    brightness: Number($('#brightness').value),
    quietHours: {
      enabled: $('#quiet').checked,
      start: $('#quiet-start').value,
      end: $('#quiet-end').value,
      brightness: Number($('#quiet-brightness').value),
    },
    display: {
      dwellSeconds: Number($('#dwell').value),
      maxHoldSeconds: Number($('#max-hold').value),
      transition: $('#transition').value,
      transitionMs: Number($('#transition-ms').value),
      splash: $('#splash').value,
    },
  };
}

function fill(st) {
  $('#brightness').value = st.brightness;
  $('#quiet').checked = st.quietHours.enabled;
  $('#quiet-start').value = st.quietHours.start;
  $('#quiet-end').value = st.quietHours.end;
  $('#quiet-brightness').value = st.quietHours.brightness;
  $('#dwell').value = st.display.dwellSeconds;
  $('#max-hold').value = st.display.maxHoldSeconds;
  $('#transition').value = st.display.transition;
  $('#transition-ms').value = st.display.transitionMs;
  $('#splash').value = st.display.splash;
  sync();
}

function label(pct) {
  return pct === 0 ? 'Off' : pct + '%';
}

function sync() {
  const v = values();
  $('#brightness-value').textContent = label(v.brightness);
  $('#quiet-value').textContent = label(v.quietHours.brightness);
  $('#quiet-fields').style.opacity = v.quietHours.enabled ? '1' : '.45';
  $('#quiet-fields').inert = !v.quietHours.enabled;
  const pct = previewing === 'quiet' ? v.quietHours.brightness : previewing === 'normal' ? v.brightness : status.schedule.brightness;
  applyBrightness($('#preview'), $('#glow'), pct);
  $('#preview').setAttribute('aria-label', `Preview at ${label(pct)}`);
  const dirty = JSON.stringify(v) !== JSON.stringify(saved);
  $('#save').disabled = !dirty || !status.canSaveConfig;
  $('#discard').disabled = !dirty;
}

function renderClock() {
  const s = status.schedule;
  const zone = s.timeZone;
  let time;
  try {
    time = new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', timeZone: zone === 'Local' ? undefined : zone });
  } catch {
    time = new Date(s.now).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  }
  $('#clock').textContent = time;
  $('#zone').textContent = zone === 'Local' || zone === 'UTC' ? `${zone} (server time zone)` : zone;
  const where = s.source === 'default' ? 'normal brightness' : s.source === 'quiet' ? 'quiet hours' : `the ${s.source} schedule`;
  $('#state').textContent = `The matrix is at ${label(s.brightness)}, from ${where}.`;
}

async function init() {
  status = await api('/api/status');
  setNav(status.auth, status.canInstall);
  if (!status.auth.enabled || !status.auth.authenticated) {
    location.replace(status.auth.enabled ? loginURL() : '/');
    return;
  }
  document.body.classList.remove('gated');
  if (!status.canSaveConfig) $('#unavailable').hidden = false;
  saved = await api('/api/settings');
  fill(saved);
  renderClock();
  setInterval(async () => {
    try { status = await api('/api/status'); renderClock(); } catch { /* keep the last */ }
  }, 30000);
  loadDevices();
  setInterval(loadDevices, 15000);
  try {
    const blob = await api('/api/apps/current');
    if (blob) await preview.setImage(blob); else preview.setPixels(scenes.waiting());
  } catch {
    preview.setPixels(scenes.waiting());
  }
}

$('#brightness').addEventListener('input', () => { previewing = 'normal'; sync(); });
$('#quiet-brightness').addEventListener('input', () => { previewing = 'quiet'; sync(); });
$('#quiet-brightness').addEventListener('focus', () => { previewing = 'quiet'; sync(); });
$('#brightness').addEventListener('focus', () => { previewing = 'normal'; sync(); });
for (const id of ['#quiet', '#quiet-start', '#quiet-end', '#dwell', '#max-hold', '#transition', '#transition-ms', '#splash']) $(id).addEventListener('input', sync);

$('#discard').addEventListener('click', () => { previewing = null; fill(saved); });

$('#form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const btn = $('#save');
  busy(btn, true, 'Saving…');
  try {
    saved = await api('/api/settings', { method: 'PUT', json: values() });
    status = await api('/api/status');
    renderClock();
    busy(btn, false);
    replay(btn, 'pop');
    toast(`Saved · the matrix fades to ${label(status.schedule.brightness)} at its next update`);
    previewing = null;
    sync();
  } catch (err) {
    busy(btn, false);
    toast(err.message, { bad: true });
  }
});

// --- devices

let tls = null;

async function loadDevices() {
  if (tls === null) {
    try { tls = await api('/api/device/tls'); } catch (e) { tls = { error: e.message }; }
    renderTLS();
  }
  let list;
  try { list = await api('/api/devices'); } catch { return; }
  const box = $('#device-list');
  box.replaceChildren();
  if (!list.length) {
    box.append(h('span.muted', { style: 'font-size: 14px' }, 'No devices paired yet. Older firmware still works without pairing, over plain HTTP.'));
    return;
  }
  for (const d of list) {
    const state = !d.lastSeen ? 'Not seen since the server started'
      : d.online ? (d.inSync ? 'Online · up to date' : 'Online · updating')
      : 'Offline · last seen ' + fmtAgo(d.lastSeen);
    const meta = [d.address, d.firmware && 'firmware ' + d.firmware, d.mac].filter(Boolean).join(' · ');
    const remove = h('button.btn.small.danger', { type: 'button' }, 'Remove');
    remove.addEventListener('click', async () => {
      if (!confirm(`Remove ${d.name}? Its token stops working at once.`)) return;
      try { await api('/api/devices/' + encodeURIComponent(d.id), { method: 'DELETE' }); toast(`Removed ${d.name}`); loadDevices(); }
      catch (err) { toast(err.message, { bad: true }); }
    });
    box.append(h('div.row', { style: 'align-items: center; justify-content: space-between; gap: 12px; padding: 12px 14px; border: 1px solid var(--line); border-radius: 1rem; background: var(--sunken)' },
      h('span', { style: 'display: flex; align-items: center; gap: 12px; min-width: 0' },
        h('span.dot-live' + (d.online ? '' : '.off'), { 'aria-hidden': 'true' }),
        h('span', { style: 'display: flex; flex-direction: column; gap: 2px; min-width: 0' },
          h('strong', { text: d.name }),
          h('span.muted', { style: 'font-size: 13px' }, state),
          meta ? h('span.faint.mono', { style: 'font-size: 12px' }, meta) : null)),
      remove));
  }
}

function renderTLS() {
  const box = $('#tls-info');
  if (tls.error) {
    box.replaceChildren(h('span', {}, tls.error));
    $('#pair').disabled = true;
    return;
  }
  box.replaceChildren(
    h('span', {}, 'HTTPS on port ', h('span.mono', { text: tls.port }), '. Certificate fingerprint (SHA-256):'),
    h('span.mono', { style: 'word-break: break-all; font-size: 12px', text: tls.fingerprint }));
}

$('#pair-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const name = $('#pair-name').value.trim();
  if (!name) { $('#pair-name').focus(); return; }
  const btn = $('#pair');
  busy(btn, true, 'Pairing…');
  try {
    const d = await api('/api/devices', { method: 'POST', json: { name } });
    busy(btn, false);
    $('#pair-name').value = '';
    $('#token-device').textContent = d.name;
    $('#token-cmd').textContent = `python3 tools/configure.py --server https://${location.hostname}:${tls.port}`;
    $('#token-value').value = d.token;
    $('#token-fp').textContent = tls.fingerprint;
    $('#token-dialog').showModal();
    loadDevices();
  } catch (err) {
    busy(btn, false);
    toast(err.message, { bad: true });
  }
});

$('#token-copy').addEventListener('click', async () => {
  try { await navigator.clipboard.writeText($('#token-value').value); toast('Token copied'); }
  catch { $('#token-value').select(); }
});

// The token must not linger in the page once the dialog is closed.
$('#token-dialog').addEventListener('close', () => { $('#token-value').value = ''; });

window.addEventListener('beforeunload', (e) => {
  if (saved && JSON.stringify(values()) !== JSON.stringify(saved)) e.preventDefault();
});

init().catch((e) => {
  document.body.classList.remove('gated');
  toast(e.message, { bad: true });
});
