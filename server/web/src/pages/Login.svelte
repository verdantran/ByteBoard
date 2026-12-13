<script>
  import { onMount } from 'svelte';
  import { api, safeNext } from '../lib/api.js';
  import { scenes } from '../lib/led.js';
  import { navigate, route } from '../lib/router.svelte.js';
  import { setNav } from '../lib/session.svelte.js';
  import { replay } from '../lib/actions.js';
  import Matrix from '../components/Matrix.svelte';

  const next = safeNext(new URLSearchParams(route.query).get('next'));

  let lock = $state('locked'); // locked, open, wrong or off
  let password = $state('');
  let remember = $state(localStorage.getItem('byteboard.remember') === 'on');
  let message = $state('');
  let good = $state(false);
  let checking = $state(false);
  let invalid = $state(false);
  let form, input;

  const label = $derived({ open: 'Unlocked', wrong: 'Wrong password', off: 'Sign-in is off' }[lock] || 'Locked');
  const glow = $derived(lock === 'open' ? 'var(--ok)' : lock === 'wrong' || lock === 'off' ? 'var(--bad-strong)' : '');

  onMount(async () => {
    document.title = 'Sign in · ByteBoard';
    try {
      const s = await api('/api/session');
      setNav(s);
      if (!s.enabled) {
        lock = 'off';
        message = 'Sign-in is off. Set ADMIN_PASSWORD on the server to turn it on.';
      } else if (s.authenticated) {
        navigate(next, { replace: true });
        return;
      }
    } catch { /* the form still works */ }
    input?.focus();
  });

  function typed() {
    if (!invalid) return;
    invalid = false;
    message = '';
    lock = 'locked';
  }

  async function submit(e) {
    e.preventDefault();
    checking = true;
    try {
      localStorage.setItem('byteboard.remember', remember ? 'on' : 'off');
      await api('/api/login', { method: 'POST', json: { password, remember } });
      lock = 'open';
      good = true;
      setNav({ enabled: true, authenticated: true });
      message = remember ? 'Signed in for 30 days on this device.' : 'Signed in for this browser session.';
      setTimeout(() => navigate(next, { replace: true }), 700);
    } catch (err) {
      lock = 'wrong';
      invalid = true;
      message = err.status === 401 ? 'Wrong password. Try again.' : err.message;
      replay(form, 'shake');
      input.select();
    } finally {
      checking = false;
    }
  }
</script>

<main class="page tight login">
  <div class="display login-display">
    <div class="glow" aria-hidden="true" style:background={glow}></div>
    <div class="bezel morph"><Matrix class="glowing" pixels={scenes.lock(lock)} role="img" aria-label={label} /></div>
  </div>

  <div class="login-copy">
    <h1>Sign in to make changes</h1>
    <p class="lede">Anyone can view the matrix. Sign in to change settings, manage playlists, or add apps.</p>
  </div>

  <form class="login-form" bind:this={form} onsubmit={submit}>
    <label for="pw" class="sr-only">Admin password</label>
    <div class="pill-field">
      <input class="input" id="pw" type="password" placeholder="Admin password" autocomplete="current-password" required
        aria-describedby="msg" aria-invalid={invalid ? 'true' : undefined} disabled={lock === 'off'}
        bind:value={password} bind:this={input} oninput={typed}>
      <button class="btn" class:primary={!good} class:ok={good} class:busy={checking} type="submit" disabled={checking || lock === 'off'}>
        <span class="label">{good ? 'Signed in' : checking ? 'Checking…' : 'Sign in'}</span>
      </button>
    </div>
    <span id="msg" role="alert" style:color={good ? 'var(--ok)' : 'var(--bad)'}>{message}</span>
    <label class="remember" for="remember">
      <input type="checkbox" id="remember" bind:checked={remember}>
      <span class="stack" style="gap: 2px">
        <span>Remember me</span>
        <span class="hint" style="font-size: .75rem; font-weight: 400">Stay signed in for 30 days on this device. Leave unchecked on shared devices.</span>
      </span>
    </label>
  </form>

  <a class="link" href="/">View without signing in</a>
</main>
