<script>
  // A paired matrix's own options: which way up it draws, what its Down
  // button does on a short press and on a long press, and the guest WiFi
  // code it can show.
  //
  // The WiFi code goes through the server straight to the matrix, which is
  // the only place it's kept; the dashboard can replace or remove it but
  // never read it back.
  import { api } from '../lib/api.js';
  import { toast } from '../lib/toast.svelte.js';

  let { onsaved } = $props();

  // Grouped as the select shows them. The first group is carried out by the
  // matrix itself, so it works when the server can't be reached.
  const GROUPS = [
    ['Works without the server', [
      ['screen', 'Turn the screen off or on'],
      ['wifi', 'Show the guest WiFi code'],
      ['timer', 'Start or cancel a timer'],
      ['status', 'Show the matrix’s status'],
    ]],
    ['Playback', [
      ['pause', 'Pause or resume on the current app'],
      ['back', 'Go back to the previous app'],
      ['favourite', 'Show an app'],
      ['playlist', 'Start or stop a playlist'],
      ['nextPlaylist', 'Switch to the next playlist'],
      ['name', 'Show the current app’s name'],
    ]],
    ['Brightness', [
      ['brightness', 'Step through 10, 30, 60 and 100%'],
      ['night', 'Night mode on or off'],
    ]],
  ];
  const PRESSES = [['short', 'Short press'], ['long', 'Long press']];

  let dlg;
  let device = $state(null);
  let apps = $state([]);
  let playlists = $state([]);
  let b = $state({ short: { action: 'none' }, long: { action: 'none' } });
  let error = $state('');
  let saving = $state(false);
  // Which way up: follow the matrix's accelerometer, or lock it one way.
  let autoRotate = $state(false);
  let flipped = $state(false);

  let wifiOpen = $state(false);
  let name = $state('');      // what the matrix calls the network beside the QR code
  let ssid = $state('');
  let password = $state('');
  let reveal = $state(false);
  let sending = $state('');   // 'send' or 'remove' while waiting for the matrix
  let wifiError = $state('');
  let hasCode = $state(false);

  // A WiFi password is only sent from a page the browser treats as secure.
  const secure = typeof window !== 'undefined' && window.isSecureContext;
  const usesWifi = $derived(b.short.action === 'wifi' || b.long.action === 'wifi');
  // The matrix shows the code as a QR to scan when it fits the panel's 32
  // rows (the firmware's wifi_qr.c: 53 bytes, 18 of them fixed), and spells
  // it out otherwise.
  const escaped = (s) => s.length + (s.match(/[\\;,:"]/g)?.length ?? 0);
  const fitsQR = $derived(escaped(ssid.trim()) + escaped(password) <= 35);
  // "Saved" matters: the matrix drops the code when neither press shows it.
  const savedWifi = $derived(device?.buttons?.short?.action === 'wifi' || device?.buttons?.long?.action === 'wifi');
  const wifiBlocked = $derived(!secure ? 'Open the dashboard over HTTPS to send a WiFi password.'
    : !device?.online ? 'The matrix has to be online to receive it.'
    : !savedWifi ? 'Save a press as “Show the guest WiFi code” first.' : '');

  export async function open(d) {
    device = d;
    b = {
      short: { minutes: 5, app: '', playlist: '', ...$state.snapshot(d.buttons?.short ?? { action: 'none' }) },
      long: { minutes: 5, app: '', playlist: '', ...$state.snapshot(d.buttons?.long ?? { action: 'none' }) },
    };
    hasCode = !!d.wifiCode;
    autoRotate = d.orientation === 'auto';
    // Locking starts from the way it is now, so nothing jumps.
    flipped = autoRotate ? !!d.flipped : d.orientation === 'flipped';
    error = wifiError = name = ssid = password = sending = '';
    reveal = false;
    wifiOpen = b.short.action === 'wifi' || b.long.action === 'wifi';
    dlg.showModal();
    try {
      const [a, p] = await Promise.all([api('/api/apps'), api('/api/playlists')]);
      apps = a;
      playlists = p.playlists;
    } catch (e) {
      error = e.message;
    }
  }

  const clean = (a) => ({
    action: a.action,
    ...(a.action === 'favourite' && { app: a.app }),
    ...(a.action === 'playlist' && { playlist: a.playlist }),
    ...(a.action === 'timer' && { minutes: Number(a.minutes) || 0 }),
  });

  async function save(e) {
    e.preventDefault();
    saving = true;
    error = '';
    try {
      const base = `/api/devices/${encodeURIComponent(device.id)}`;
      await api(`${base}/buttons`, { method: 'PUT', json: { short: clean(b.short), long: clean(b.long) } });
      await api(`${base}/orientation`, { method: 'PUT', json: { orientation: autoRotate ? 'auto' : flipped ? 'flipped' : 'normal' } });
      toast(`Saved ${device.name}’s options`);
      onsaved?.();
      dlg.close();
    } catch (err) {
      error = err.message;
    } finally {
      saving = false;
    }
  }

  async function sendCode(remove) {
    wifiError = '';
    if (!remove && !ssid.trim()) { wifiError = 'Enter the network’s name.'; return; }
    sending = remove ? 'remove' : 'send';
    try {
      await api(`/api/devices/${encodeURIComponent(device.id)}/wifi-code`,
        remove ? { method: 'DELETE' } : { method: 'PUT', json: { name: name.trim(), ssid: ssid.trim(), password } });
      hasCode = !remove;
      name = ssid = password = '';
      toast(remove ? `Removed the WiFi code from ${device.name}` : `${device.name} saved the WiFi code`);
      onsaved?.();
    } catch (err) {
      wifiError = err.message;
    } finally {
      sending = '';
    }
  }
</script>

<dialog aria-labelledby="db-title" class="wide-dialog" bind:this={dlg} onclose={() => { ssid = password = ''; }}>
  <form method="dialog" novalidate onsubmit={save}>
    <h2 id="db-title">{device ? `${device.name} options` : 'Options'}</h2>

    <div class="stack" style="gap: .25rem">
      <h3 class="group">Orientation</h3>
      <label class="check">
        <span class="stack" style="gap: 2px">Auto-rotate<span class="hint" style="font-weight: 400">Turn the matrix upside down and the picture follows.{#if autoRotate && device?.online} Right now it’s {device.flipped ? 'upside down' : 'the usual way up'}.{/if}</span></span>
        <input type="checkbox" role="switch" bind:checked={autoRotate}>
      </label>
      <label class="check dims" inert={autoRotate}>
        <span class="stack" style="gap: 2px">Upside down<span class="hint" style="font-weight: 400">Locked this way while auto-rotate is off. The buttons keep their jobs whichever way up the picture is.</span></span>
        <input type="checkbox" role="switch" bind:checked={flipped}>
      </label>
    </div>

    <div class="stack" style="gap: .5rem">
      <h3 class="group">Buttons</h3>
      <span class="hint">Up always skips to the next app and Reset restarts the matrix. Down is yours: choose what a short press and a long press do.</span>
    </div>

    {#each PRESSES as [key, title] (key)}
      {@const a = b[key]}
      <div class="stack" style="gap: .75rem">
        <div class="field">
          <label for="db-{key}">{title} <span class="field-id">{key === 'long' ? 'hold for about a second' : ''}</span></label>
          <select class="input" id="db-{key}" bind:value={a.action} onchange={() => { error = ''; if (a.action === 'wifi') wifiOpen = true; }}>
            <option value="none">Nothing</option>
            {#each GROUPS as [group, options] (group)}
              <optgroup label={group}>
                {#each options as [value, text] (value)}<option {value}>{text}</option>{/each}
              </optgroup>
            {/each}
          </select>
        </div>
        {#if a.action === 'favourite'}
          <div class="field">
            <label for="db-{key}-app">App to show</label>
            <select class="input" id="db-{key}-app" bind:value={a.app}>
              <option value="" disabled>Choose an app</option>
              {#each apps as app (app.id)}<option value={app.id}>{app.name}</option>{/each}
            </select>
          </div>
        {:else if a.action === 'playlist'}
          <div class="field">
            <label for="db-{key}-pl">Playlist</label>
            <select class="input" id="db-{key}-pl" bind:value={a.playlist}>
              <option value="" disabled>{playlists.length ? 'Choose a playlist' : 'No playlists yet'}</option>
              {#each playlists as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
            </select>
            <span class="hint">Press once to start it, again to return to all apps.</span>
          </div>
        {:else if a.action === 'timer'}
          <div class="field">
            <label for="db-{key}-min">Timer length <span class="mono">{a.minutes} min</span></label>
            <input class="input" id="db-{key}-min" type="number" min="1" max="180" step="1" inputmode="numeric" bind:value={a.minutes}>
          </div>
        {:else if a.action === 'screen'}
          <span class="hint">Any button turns it back on, and so does restarting the matrix. A scheduled brightness change won’t wake it.</span>
        {:else if a.action === 'brightness' || a.action === 'night'}
          <span class="hint">Lasts until your schedule next changes the brightness. Your saved settings stay as they are.</span>
        {/if}
      </div>
    {/each}

    <details class="accordion" bind:open={wifiOpen}>
      <summary><span>Guest WiFi code</span><span class="acc-value">{hasCode ? 'Set' : 'Not set'}</span></summary>
      <div class="acc-body">
        <div class="notice" role="note">
          <span><b>Anyone who can reach the matrix can see this.</b> One press lets anyone scan or read the WiFi details off the display for 30 seconds, so only set a code you’re happy to hand to visitors: a guest network, not your main WiFi password.</span>
        </div>
        <span class="hint">The code is sent straight to the matrix and kept only there. It isn’t saved on the server and can’t be read back here, only replaced or removed.{#if hasCode && !usesWifi} Neither press shows it, so saving will remove it from the matrix.{:else if !usesWifi} Choose “Show the guest WiFi code” for a press and save before sending one.{/if}</span>
        <div class="stack dims" style="gap: 1.15rem" inert={!!wifiBlocked || !!sending}>
          <div class="field">
            <label for="db-name">Name on the matrix <span class="field-id">{name.length}/10</span></label>
            <input class="input" id="db-name" maxlength="10" autocomplete="off" spellcheck="false" placeholder="Guest WiFi"
              bind:value={name} oninput={() => { wifiError = ''; }}>
            <span class="hint">Shown beside the QR code. The real network name and password stay inside the code.</span>
          </div>
          <div class="field">
            <label for="db-ssid">Network name</label>
            <input class="input" id="db-ssid" maxlength="32" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder={hasCode ? 'Enter a new one to replace it' : 'e.g. Home-Guest'}
              bind:value={ssid} oninput={() => { wifiError = ''; }}>
          </div>
          <div class="field">
            <label for="db-pass">Password <button class="link-btn" type="button" onclick={() => { reveal = !reveal; }}>{reveal ? 'Hide' : 'Show'}</button></label>
            <input class="input mono" id="db-pass" type={reveal ? 'text' : 'password'} maxlength="63" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="Leave empty for an open network"
              bind:value={password} oninput={() => { wifiError = ''; }}>
          </div>
        </div>
        {#if ssid.trim() && !wifiBlocked}
          <span class="hint">{fitsQR ? 'Guests scan a QR code to join. Only the name above is shown.' : 'Too long for a QR code on the matrix, so the network name and password will be spelt out on the display instead. Together they need to be 35 characters or fewer.'}</span>
        {/if}
        <span role="alert" class="error-text" style="font-family: var(--sans); font-size: .8125rem">{wifiError || wifiBlocked}</span>
        <div style="display: flex; gap: .5rem; flex-wrap: wrap; justify-content: space-between">
          {#if hasCode}
            <button class="btn small ghost danger" class:busy={sending === 'remove'} type="button" disabled={!!sending || !device?.online} onclick={() => sendCode(true)}><span class="label">{sending === 'remove' ? 'Removing…' : 'Remove from matrix'}</span></button>
          {/if}
          <button class="btn small" style="margin-left: auto" class:busy={sending === 'send'} type="button" disabled={!!sending || !!wifiBlocked} onclick={() => sendCode(false)}><span class="label">{sending === 'send' ? 'Waiting for the matrix…' : hasCode ? 'Replace code' : 'Send to matrix'}</span></button>
        </div>
      </div>
    </details>

    <span role="alert" class="error-text" style="font-family: var(--sans); font-size: .8125rem">{error}</span>
    <div class="dialog-actions">
      <button class="btn ghost" type="button" onclick={() => dlg.close()}>Cancel</button>
      <button class="btn primary" class:busy={saving} type="submit" disabled={saving}><span class="label">{saving ? 'Saving…' : 'Save'}</span></button>
    </div>
  </form>
</dialog>

<style>
  .group { margin: 0; font-size: .75rem; font-weight: 500; letter-spacing: .08em; text-transform: uppercase; color: var(--faint); }
  .link-btn { border: 0; padding: 0; background: none; color: var(--mist); font: inherit; font-weight: 400; cursor: pointer; text-decoration: underline; text-underline-offset: 3px; }
  .link-btn:hover { color: var(--haze); }
</style>
