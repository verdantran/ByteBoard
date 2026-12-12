import { api, $, toast, busy, replay, loginURL, icons } from './common.js';
import { Matrix, scenes } from './led.js';
import { applyBrightness } from './schedule.js';

const preview = new Matrix($('#preview'));
let saved = null;
let status = null;
let previewing = null; // which slider the preview is showing: 'normal' or 'quiet'

$('#back').innerHTML = icons.back + 'Overview';

function values() {
  return {
    brightness: Number($('#brightness').value),
    quietHours: {
      enabled: $('#quiet').checked,
      start: $('#quiet-start').value,
      end: $('#quiet-end').value,
      brightness: Number($('#quiet-brightness').value),
    },
  };
}

function fill(st) {
  $('#brightness').value = st.brightness;
  $('#quiet').checked = st.quietHours.enabled;
  $('#quiet-start').value = st.quietHours.start;
  $('#quiet-end').value = st.quietHours.end;
  $('#quiet-brightness').value = st.quietHours.brightness;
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
  const where = s.source === 'default' ? 'normal brightness' : s.source === 'quiet' ? 'quiet hours' : `the ${s.source} routine`;
  $('#state').textContent = `The matrix is at ${label(s.brightness)}, from ${where}.`;
}

async function init() {
  status = await api('/api/status');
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
for (const id of ['#quiet', '#quiet-start', '#quiet-end']) $(id).addEventListener('input', sync);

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

window.addEventListener('beforeunload', (e) => {
  if (saved && JSON.stringify(values()) !== JSON.stringify(saved)) e.preventDefault();
});

init().catch((e) => {
  document.body.classList.remove('gated');
  toast(e.message, { bad: true });
});
