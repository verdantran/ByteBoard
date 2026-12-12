import { api, $, replay, busy, safeNext } from './common.js';
import { Matrix, scenes } from './led.js';
import { setNav } from './shell.js';

const lock = new Matrix($('#lock'));
const form = $('#form');
const pw = $('#pw');
const msg = $('#msg');
const next = safeNext(new URLSearchParams(location.search).get('next'));

function show(state) {
  lock.setPixels(scenes.lock(state));
  $('#lock').setAttribute('aria-label', { open: 'Unlocked', wrong: 'Wrong password', off: 'Sign-in is off' }[state] || 'Locked');
  $('#glow').style.background = state === 'open' ? 'var(--ok)' : state === 'wrong' || state === 'off' ? 'var(--bad-strong)' : '';
}

async function init() {
  show('locked');
  $('#remember').checked = localStorage.getItem('byteboard.remember') === 'on';
  try {
    const s = await api('/api/session');
    setNav(s);
    if (!s.enabled) {
      show('off');
      msg.textContent = 'Sign-in is switched off. Set ADMIN_PASSWORD on the server to enable it.';
      msg.style.color = 'var(--bad)';
      pw.disabled = true;
      $('#submit').disabled = true;
    } else if (s.authenticated) {
      location.replace(next);
    }
  } catch { /* the form still works */ }
  pw.focus();
}

pw.addEventListener('input', () => {
  if (pw.getAttribute('aria-invalid') === 'true') {
    pw.removeAttribute('aria-invalid');
    msg.textContent = '';
    show('locked');
  }
});

form.addEventListener('submit', async (e) => {
  e.preventDefault();
  const btn = $('#submit');
  busy(btn, true, 'Checking…');
  try {
    const remember = $('#remember').checked;
    localStorage.setItem('byteboard.remember', remember ? 'on' : 'off');
    await api('/api/login', { method: 'POST', json: { password: pw.value, remember } });
    show('open');
    setNav({ enabled: true, authenticated: true });
    msg.textContent = remember ? 'Signed in for 30 days on this device.' : 'Signed in until you close the browser.';
    msg.style.color = 'var(--ok)';
    btn.classList.add('ok');
    btn.classList.remove('primary');
    busy(btn, false);
    btn.querySelector('.label').textContent = 'Signed in';
    setTimeout(() => location.assign(next), 700);
  } catch (err) {
    busy(btn, false);
    show('wrong');
    pw.setAttribute('aria-invalid', 'true');
    msg.style.color = 'var(--bad)';
    msg.textContent = err.status === 401 ? 'That password didn’t match. Try again.' : err.message;
    replay(form, 'shake');
    pw.select();
  }
});

init();
