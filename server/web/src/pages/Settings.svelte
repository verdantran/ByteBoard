<script>
  // Brightness, quiet hours, how the matrix plays apps, and paired devices.
  import { onMount } from 'svelte';
  import { api, fmtAgo } from '../lib/api.js';
  import { scenes } from '../lib/led.js';
  import { DAYS, dimFactor, glowOpacity } from '../lib/schedule.js';
  import { guard, navigate } from '../lib/router.svelte.js';
  import { setNav, loginURL } from '../lib/session.svelte.js';
  import { toast } from '../lib/toast.svelte.js';
  import { ask } from '../lib/ask.svelte.js';
  import { replay } from '../lib/actions.js';
  import Matrix from '../components/Matrix.svelte';
  import PairingMatrix from '../components/PairingMatrix.svelte';
  import DeviceButtons from '../components/DeviceButtons.svelte';

  let status = $state(null);
  let ready = $state(false);
  let saved = $state(null);
  let v = $state(null);          // the settings being edited
  let previewing = $state(null); // which slider the preview is showing: 'normal' or 'quiet'
  let saving = $state(false);
  let clock = $state('--:--');
  let image = $state(null);
  let saveBtn = $state();

  let devices = $state(null);
  let tls = $state(null);
  let pairName = $state('');
  let pairing = $state(false);
  let paired = $state(null); // the device just paired, while its token is on show
  let pairedSeen = $state(false); // that device has made its first request with its token
  let pairWatch = 0;
  let tokenDlg, tokenInput, pairInput = $state();
  let buttonsDlg;
  let firmware = $state(undefined); // the image the server holds: null if none
  let uploading = $state(false);
  let installing = $state({});      // device id -> an install was just asked for
  let firmwareFile = $state();
  let releases = $state(null);      // what the server knows of releases on GitHub
  let checking = $state(false);
  let autoInstall = $state(null);   // installing updates at a set time: { enabled, time }

  const label = (pct) => (pct === 0 ? 'Off' : pct + '%');
  const dirty = $derived(!!v && JSON.stringify(v) !== JSON.stringify(saved));
  const pct = $derived(!v ? 100 : previewing === 'quiet' ? v.quietHours.brightness : previewing === 'normal' ? v.brightness : status.schedule.brightness);
  const zone = $derived(status?.schedule.timeZone ?? '');
  const state = $derived.by(() => {
    const s = status?.schedule;
    if (!s) return '';
    const where = s.override === 'night' ? 'night mode, from the matrix button' : s.override ? 'set from the matrix button'
      : s.source === 'default' ? 'normal brightness' : s.source === 'quiet' ? 'quiet hours' : `${s.source} schedule`;
    return s.brightness === 0 ? `Display is off (${where}).` : `Display is at ${s.brightness}% (${where}).`;
  });

  function tick() {
    const s = status.schedule;
    try {
      clock = new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', timeZone: s.timeZone === 'Local' ? undefined : s.timeZone });
    } catch {
      clock = new Date(s.now).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    }
  }

  async function loadDevices() {
    if (tls === null) {
      try { tls = await api('/api/device/tls'); } catch (e) { tls = { error: e.message }; }
    }
    try { devices = await api('/api/devices'); } catch { /* keep the last list */ }
    try { ({ firmware, releases, autoInstall } = await api('/api/firmware')); } catch { /* keep the last */ }
  }

  // --- firmware updates

  async function uploadFirmware(e) {
    const file = e.target.files[0];
    e.target.value = '';
    if (!file) return;
    uploading = true;
    try {
      firmware = (await api('/api/firmware', { method: 'PUT', body: file })).firmware;
      toast(`Firmware ${firmware.version} is ready to install`);
      loadDevices();
    } catch (err) {
      toast(err.message, { bad: true });
    } finally {
      uploading = false;
    }
  }

  async function checkReleases() {
    checking = true;
    try {
      const before = firmware?.version;
      ({ firmware, releases, autoInstall } = await api('/api/firmware/check', { method: 'POST' }));
      const behind = (await api('/api/devices')).filter((d) => d.update?.newer).length;
      toast(behind ? `Firmware ${firmware.version} is available for ${behind} device${behind === 1 ? '' : 's'}`
        : firmware && firmware.version !== before ? `Fetched firmware ${firmware.version}; every device is up to date`
        : 'Every device is up to date');
      loadDevices();
    } catch (err) {
      toast(err.message, { bad: true });
      loadDevices();
    } finally {
      checking = false;
    }
  }

  async function setAutoReleases(on) {
    try {
      ({ firmware, releases, autoInstall } = await api('/api/firmware/releases', { method: 'PUT', json: { auto: on } }));
    } catch (err) {
      toast(err.message, { bad: true });
    }
  }

  // Automatic installs: change is { enabled } or { time }.
  async function setAutoInstall(change) {
    try {
      ({ firmware, releases, autoInstall } = await api('/api/firmware/auto-install', { method: 'PUT', json: change }));
      if ('enabled' in change) toast(change.enabled ? `Updates will install automatically at ${autoInstall.time}` : 'Automatic updates turned off');
      loadDevices();
    } catch (err) {
      toast(err.message, { bad: true });
      loadDevices();
    }
  }

  async function removeFirmware() {
    try {
      await api('/api/firmware', { method: 'DELETE' });
      firmware = null;
      loadDevices();
    } catch (err) {
      toast(err.message, { bad: true });
    }
  }

  async function updateDevice(d, action) {
    if (action === 'install' && !await ask({ title: `Install firmware ${d.update.version} on ${d.name}?`, text: 'It takes about a minute and the matrix restarts. Keep it plugged in.', confirm: 'Install update' })) return;
    try {
      await api(`/api/devices/${encodeURIComponent(d.id)}/update`, { method: 'POST', json: { action } });
      if (action === 'install') {
        installing = { ...installing, [d.id]: true };
        setTimeout(() => { installing = { ...installing, [d.id]: false }; }, 180000);
        toast(`${d.name} is installing firmware ${d.update.version}`);
      } else {
        toast(action === 'snooze' ? `${d.name} won’t ask again until tomorrow` : `${d.name} will show the prompt again`);
      }
      loadDevices();
    } catch (err) {
      toast(err.message, { bad: true });
    }
  }

  const updateText = (d) => (installing[d.id] ? `Installing firmware ${d.update.version}…` : `Firmware ${d.update.version} is available`);
  const untilText = (iso) => new Date(iso).toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit' });

  const deviceState = (d) => (!d.lastSeen ? 'Not connected yet'
    : d.online ? (d.screenOff ? 'Online · screen off' : d.flipped ? 'Online · upside down' : d.inSync ? (d.update?.newer ? 'Online' : 'Online · up to date') : 'Online · syncing')
    : 'Offline · last seen ' + fmtAgo(d.lastSeen));

  async function wakeDevice(d) {
    try {
      await api(`/api/devices/${encodeURIComponent(d.id)}/wake`, { method: 'POST' });
      toast(`Turning ${d.name}’s screen on`);
      setTimeout(loadDevices, 1500);
    } catch (err) {
      toast(err.message, { bad: true });
    }
  }

  // Show a board's name on its own panel, to tell which is which.
  async function identifyDevice(d) {
    try {
      await api(`/api/devices/${encodeURIComponent(d.id)}/identify`, { method: 'POST' });
      toast(`${d.name} is showing its name`);
    } catch (err) {
      toast(err.message, { bad: true });
    }
  }

  // Back to what the schedule says, after a button changed the brightness.
  async function clearOverride() {
    try {
      await api('/api/brightness/override', { method: 'DELETE' });
      status = await api('/api/status');
    } catch (err) {
      toast(err.message, { bad: true });
    }
  }
  const deviceMeta = (d) => [d.address, d.firmware && 'firmware ' + d.firmware, d.mac].filter(Boolean).join(' · ');

  onMount(() => {
    document.title = 'Settings · ByteBoard';
    const timers = [];
    (async () => {
      status = await api('/api/status');
      setNav(status.auth, status.canInstall);
      if (!status.auth.enabled || !status.auth.authenticated) {
        navigate(status.auth.enabled ? loginURL() : '/', { replace: true });
        return;
      }
      saved = await api('/api/settings');
      v = $state.snapshot(saved);
      ready = true;
      tick();
      timers.push(setInterval(async () => {
        try { status = await api('/api/status'); tick(); } catch { /* keep the last */ }
      }, 30000));
      loadDevices();
      timers.push(setInterval(loadDevices, 15000));
      try { image = await api('/api/apps/current'); } catch { /* the waiting scene stays */ }
    })().catch((e) => toast(e.message, { bad: true }));
    const off = guard(() => dirty);
    return () => { timers.forEach(clearInterval); clearInterval(pairWatch); off(); };
  });

  async function save(e) {
    e.preventDefault();
    saving = true;
    try {
      saved = await api('/api/settings', { method: 'PUT', json: v });
      v = $state.snapshot(saved);
      status = await api('/api/status');
      tick();
      replay(saveBtn, 'pop');
      toast('Settings saved');
      previewing = null;
    } catch (err) {
      toast(err.message, { bad: true });
    } finally {
      saving = false;
    }
  }

  // Quiet hours with their own times for each day. The seven days are made
  // from the every-day times the first time this is switched on.
  function setPerDay(on) {
    const q = v.quietHours;
    if (on && q.days?.length !== 7) {
      q.days = Array.from({ length: 7 }, () => ({ enabled: true, start: q.start, end: q.end }));
    }
    q.perDay = on;
  }

  function discard() {
    previewing = null;
    v = $state.snapshot(saved);
  }

  async function pair(e) {
    e.preventDefault();
    const name = pairName.trim();
    if (!name) { pairInput.focus(); return; }
    pairing = true;
    try {
      const d = await api('/api/devices', { method: 'POST', json: { name } });
      pairName = '';
      paired = d;
      pairedSeen = false;
      tokenDlg.showModal();
      loadDevices();
      watchPaired(d.id);
    } catch (err) {
      toast(err.message, { bad: true });
    } finally {
      pairing = false;
    }
  }

  // While the token dialog is open, ask often whether the new device has
  // connected, so the dialog can show it the moment it does.
  function watchPaired(id) {
    clearInterval(pairWatch);
    pairWatch = setInterval(async () => {
      try {
        const list = await api('/api/devices');
        devices = list;
        if (list.find((x) => x.id === id)?.lastSeen) {
          pairedSeen = true;
          clearInterval(pairWatch);
        }
      } catch { /* try again on the next tick */ }
    }, 2000);
  }

  function closedToken() {
    clearInterval(pairWatch);
    paired = null;
    pairedSeen = false;
  }

  async function removeDevice(d) {
    if (!await ask({ title: `Remove ${d.name}?`, text: 'Its token will be revoked immediately.', confirm: 'Remove', danger: true })) return;
    try {
      await api('/api/devices/' + encodeURIComponent(d.id), { method: 'DELETE' });
      toast(`Removed ${d.name}`);
      loadDevices();
    } catch (err) {
      toast(err.message, { bad: true });
    }
  }

  async function copyToken() {
    try { await navigator.clipboard.writeText(paired.token); toast('Token copied'); }
    catch { tokenInput.select(); }
  }
</script>

{#if ready}
<main class="page tight">

<div class="page-head">
  <div>
    <h1>Settings</h1>
    <p class="lede">Brightness, quiet hours, playback, and paired devices. Paired matrices update within a couple of seconds; unpaired ones within about 10 seconds.</p>
  </div>
</div>

{#if !status.canSaveConfig}
  <div class="notice">
    <span>Saving settings requires a writable data folder on the server. Mount a volume at <span class="mono">/data</span> (or set <span class="mono">DATA_DIR</span>) and restart.</span>
  </div>
{/if}

<form class="split" novalidate onsubmit={save}>
  <div class="main stack">
    <div class="card">
      <h2>Brightness</h2>
      <div class="display">
        <div class="glow dimmable" data-ambient aria-hidden="true" style:opacity={glowOpacity(pct).toFixed(3)}></div>
        <div class="bezel morph">
          <Matrix class="glowing dimmable" {image} pixels={image ? null : scenes.waiting()} role="img" aria-label="Preview at {label(pct)}"
            style="--dim: {dimFactor(pct).toFixed(3)}" />
        </div>
      </div>
      <div class="field">
        <label for="brightness">Normal brightness <span class="mono">{label(v.brightness)}</span></label>
        <input type="range" class="slider" id="brightness" min="0" max="100" step="1" bind:value={v.brightness}
          oninput={() => { previewing = 'normal'; }} onfocus={() => { previewing = 'normal'; }}>
        <span class="hint">100% is the panel’s safe maximum. Set to 0% to turn the display off.</span>
      </div>
    </div>

    <div class="card">
      <label class="check" style="min-height: 0">
        <span class="stack" style="gap: .25rem"><h2>Quiet hours</h2><span class="hint" style="font-weight: 400">Automatically dim or turn off the display at set times, the same every day or different for each day.</span></span>
        <input type="checkbox" bind:checked={v.quietHours.enabled}>
      </label>
      <div class="stack dims" inert={!v.quietHours.enabled}>
        <div class="seg" role="group" aria-label="Quiet hours times">
          <button type="button" aria-pressed={!v.quietHours.perDay} onclick={() => setPerDay(false)}>Same every day</button>
          <button type="button" aria-pressed={!!v.quietHours.perDay} onclick={() => setPerDay(true)}>Different each day</button>
        </div>
        {#if v.quietHours.perDay}
          <div class="stack" style="gap: .5rem">
            {#each DAYS as [d, n] (d)}
              {@const day = v.quietHours.days[d]}
              <div class="quiet-day">
                <button type="button" aria-pressed={day.enabled} aria-label="Quiet hours starting on {n}" onclick={() => { day.enabled = !day.enabled; }}>{n}</button>
                <input class="input" type="time" required aria-label="{n} from" disabled={!day.enabled} bind:value={day.start}>
                <input class="input" type="time" required aria-label="{n} until" disabled={!day.enabled} bind:value={day.end}>
              </div>
            {/each}
            <span class="hint">Each row is the quiet hours that start on that day. If they end earlier than they start, they run into the next morning. Tap a day to switch it off.</span>
          </div>
        {:else}
          <div class="row">
            <div class="field grow" style="flex-basis: 7.5rem"><label for="quiet-start">From</label><input class="input" id="quiet-start" type="time" required bind:value={v.quietHours.start}></div>
            <div class="field grow" style="flex-basis: 7.5rem"><label for="quiet-end">Until</label><input class="input" id="quiet-end" type="time" required bind:value={v.quietHours.end}></div>
          </div>
        {/if}
        <div class="field">
          <label for="quiet-brightness">Quiet hours brightness <span class="mono">{label(v.quietHours.brightness)}</span></label>
          <input type="range" class="slider" id="quiet-brightness" min="0" max="100" step="1" bind:value={v.quietHours.brightness}
            oninput={() => { previewing = 'quiet'; }} onfocus={() => { previewing = 'quiet'; }}>
          <span class="hint">A scheduled playlist with custom brightness overrides quiet hours while it runs.</span>
        </div>
      </div>
    </div>

    <div class="card">
      <span class="stack" style="gap: .25rem"><h2>Playback</h2><span class="hint">Applies to paired matrices.</span></span>
      <div class="row" style="align-items: flex-start">
        <div class="field grow" style="flex-basis: 10rem">
          <label for="dwell">Time per app (seconds)</label>
          <input class="input mono" id="dwell" type="number" min="3" max="600" step="1" required bind:value={v.display.dwellSeconds}>
          <span class="hint">How long each app stays on screen. Animations always finish at least one full loop.</span>
        </div>
        <div class="field grow" style="flex-basis: 10rem">
          <label for="max-hold">Max animation time (seconds)</label>
          <input class="input mono" id="max-hold" type="number" min="10" max="900" step="1" required bind:value={v.display.maxHoldSeconds}>
          <span class="hint">Cuts off extra-long animations so they don’t take over the display.</span>
        </div>
      </div>
      <div class="row">
        <div class="field grow" style="flex-basis: 10rem">
          <label for="transition">Transition</label>
          <select class="input" id="transition" bind:value={v.display.transition}>
            <option value="random">Random</option>
            <option value="crossfade">Crossfade</option>
            <option value="push">Push left</option>
            <option value="slide">Slide up</option>
            <option value="dissolve">Dissolve</option>
            <option value="none">None</option>
          </select>
        </div>
        <div class="field grow" style="flex-basis: 10rem">
          <label for="transition-ms">Transition duration (ms)</label>
          <input class="input mono" id="transition-ms" type="number" min="0" max="3000" step="50" required bind:value={v.display.transitionMs}>
        </div>
      </div>
      <div class="field">
        <label for="splash">Start-up animation</label>
        <select class="input" id="splash" bind:value={v.display.splash}>
          <option value="plasma">Plasma</option>
          <option value="greyscale">Greyscale plasma</option>
          <option value="ripples">Ripples</option>
          <option value="starfield">Starfield</option>
          <option value="fire">Fire</option>
          <option value="random">Random each start</option>
        </select>
        <span class="hint">Plays when the matrix powers on, ending with a green padlock if secure or red if not. Saving a new style plays a quick preview on paired matrices.</span>
      </div>
      <label class="check">
        <span class="stack" style="gap: 2px">Rest while the display is dark<span class="hint" style="font-weight: 400">At 0% brightness, or with the panel turned off from its button, the matrix stops fetching apps and the server stops running them. It picks up again the moment the display is lit.</span></span>
        <input type="checkbox" bind:checked={v.display.idleWhenDark}>
      </label>
    </div>
  </div>

  <div class="side" style="position: sticky; top: 1.5rem">
    <div class="card tight">
      <span class="hint">Server time</span>
      <div class="stack" style="gap: .5rem">
        <span class="clock">{clock}</span>
        <span class="muted" style="font-size: .8125rem">{zone === 'Local' || zone === 'UTC' ? `${zone} time zone` : zone}</span>
      </div>
      <span class="muted" style="font-size: .875rem">{state}</span>
      {#if status.schedule.override}<button class="btn small" type="button" style="align-self: flex-start" onclick={clearOverride}>Back to the schedule</button>{/if}
      <span class="hint" style="font-size: .75rem">Schedules and quiet hours use the server’s time zone. Set <span class="mono">TZ</span> (e.g. <span class="mono">TZ=Europe/London</span>) if this doesn’t match your local time.</span>
    </div>
    <div style="display: flex; gap: .5rem">
      <button class="btn ghost" type="button" style="flex: 1" disabled={!dirty} onclick={discard}>Discard</button>
      <button class="btn primary" class:busy={saving} type="submit" style="flex: 1" disabled={saving || !dirty || !status.canSaveConfig} bind:this={saveBtn}>
        <span class="label">{saving ? 'Saving…' : 'Save settings'}</span>
      </button>
    </div>
  </div>
</form>

<section class="card" aria-labelledby="devices-title">
  <div style="display: flex; align-items: flex-start; justify-content: space-between; gap: 1rem; flex-wrap: wrap">
    <span class="stack" style="gap: .25rem"><h2 id="devices-title">Devices</h2><span class="hint" style="max-width: 60ch">Pair a matrix to connect over HTTPS with its own token and get instant updates. Removing a device revokes its access right away.</span></span>
    <!-- The name field gives way on a narrow screen, so the button stays inside the card. -->
    <form class="row" style="gap: .5rem; flex-wrap: nowrap; align-items: center; min-width: 0; max-width: 100%" novalidate onsubmit={pair}>
      <input class="input" placeholder="Device name, e.g. Kitchen" maxlength="40" aria-label="New device name" style="flex: 1 1 13.75rem; width: auto; min-width: 0; border-radius: 99px"
        bind:value={pairName} bind:this={pairInput}>
      <button class="btn primary" style="flex: none" class:busy={pairing} type="submit" disabled={pairing || !!tls?.error}><span class="label">{pairing ? 'Pairing…' : 'Pair device'}</span></button>
    </form>
  </div>
  <div class="stack" style="gap: .5rem">
    {#each devices ?? [] as d (d.id)}
      <div class="row" style="align-items: center; justify-content: space-between; gap: 12px; padding: 12px 14px; border: 1px solid var(--line); border-radius: 1rem; background: var(--sunken)">
        <span style="display: flex; align-items: center; gap: 12px; min-width: 0">
          <span class="dot-live" class:off={!d.online} aria-hidden="true"></span>
          <span style="display: flex; flex-direction: column; gap: 2px; min-width: 0">
            <strong style="overflow-wrap: anywhere">{d.name}</strong>
            <span class="muted" style="font-size: 13px">{deviceState(d)}</span>
            {#if deviceMeta(d)}<span class="faint mono" style="font-size: 12px; overflow-wrap: anywhere">{deviceMeta(d)}</span>{/if}
            {#if d.update?.newer}
              <span style="font-size: 13px">{updateText(d)}{#if d.update.autoAt && !installing[d.id]}<span class="muted" style="margin-left: .35em">· installs automatically at {d.update.autoAt}</span>{/if}{#if d.update.snoozedUntil && !installing[d.id]}<span class="muted" style="margin-left: .35em">· prompt hidden until {untilText(d.update.snoozedUntil)}</span>{/if}</span>
            {/if}
          </span>
        </span>
        <span style="display: flex; gap: .5rem; flex: none; flex-wrap: wrap; justify-content: flex-end">
          {#if d.update?.newer && !installing[d.id]}
            <button class="btn small primary" type="button" disabled={!d.online} onclick={() => updateDevice(d, 'install')}>Install update</button>
            {#if d.update.snoozedUntil}
              <button class="btn small" type="button" onclick={() => updateDevice(d, 'remind')}>Show prompt</button>
            {:else}
              <button class="btn small" type="button" onclick={() => updateDevice(d, 'snooze')}>Remind me tomorrow</button>
            {/if}
          {/if}
          {#if d.online && d.screenOff}<button class="btn small" type="button" onclick={() => wakeDevice(d)}>Turn screen on</button>{/if}
          <button class="btn small" type="button" disabled={!d.online} title="Show this board’s name on its panel for a few seconds" onclick={() => identifyDevice(d)}>Identify</button>
          <button class="btn small" type="button" onclick={() => buttonsDlg.open(d)}>Options</button>
          <button class="btn small danger" type="button" onclick={() => removeDevice(d)}>Remove</button>
        </span>
      </div>
    {:else}
      {#if devices}<span class="muted" style="font-size: 14px">No paired devices yet. Unpaired matrices can still connect over plain HTTP.</span>{/if}
    {/each}
  </div>
  <!-- Updates show against each device, and only when there is one. This
       row is the one place to ask for a check; the rest is tucked away. -->
  {#if firmware !== undefined}
    <details class="fw-options">
      <summary>
        <span>Firmware options</span>
        {#if releases?.error}<span style="color: var(--bad)">The last check for updates failed</span>{/if}
        {#if releases?.available}
          <button class="btn small" class:busy={checking} type="button" disabled={checking} style="margin-left: auto"
            onclick={(e) => { e.preventDefault(); checkReleases(); }}><span class="label">{checking ? 'Checking…' : 'Check for updates now'}</span></button>
        {/if}
      </summary>
      <div class="stack" style="gap: .9rem; padding-top: .9rem">
        <span class="muted" style="font-size: 13px">
          {#if firmware}This server holds firmware <span class="mono">{firmware.version}</span> ({firmware.source === 'release' ? 'a signed release' : firmware.signature ? 'uploaded, signed' : 'uploaded, not signed'}), added {fmtAgo(firmware.addedAt)}. A device on an older release shows a prompt; {autoInstall?.enabled ? `signed releases install automatically at ${autoInstall.time}, and anything else waits for you.` : 'nothing installs until you say so.'}
          {:else}This server holds no firmware yet.{/if}
        </span>
        {#if releases?.error}<span style="font-size: 13px; color: var(--bad)">{releases.error}</span>{/if}
        {#if releases?.available}
          <label class="muted" style="font-size: 13px; display: flex; align-items: center; gap: .5rem">
            <input type="checkbox" checked={releases.auto} onchange={(e) => setAutoReleases(e.target.checked)}>
            <span>Fetch new releases from <span class="mono">{releases.repo}</span> once a day{#if releases.checkedAt}<span class="faint" style="margin-left: .35em">· checked {fmtAgo(releases.checkedAt)}{releases.latest ? `, latest is ${releases.latest}` : ''}</span>{/if}</span>
          </label>
        {/if}
        {#if autoInstall}
          <div class="stack" style="gap: .35rem">
            <span class="muted" style="font-size: 13px; display: flex; align-items: center; gap: .5rem; flex-wrap: wrap">
              <label style="display: flex; align-items: center; gap: .5rem">
                <input type="checkbox" checked={autoInstall.enabled} onchange={(e) => setAutoInstall({ enabled: e.target.checked })}>
                <span>Install new releases automatically at</span>
              </label>
              <input class="input auto-time" type="time" required aria-label="Time for automatic updates" value={autoInstall.time}
                onchange={(e) => { if (e.target.value) setAutoInstall({ time: e.target.value }); }}>
            </span>
            <span class="faint" style="font-size: 12px; line-height: 1.5">Any matrix that’s online at that time downloads the update and restarts, which takes about a minute. Only signed releases install automatically, and if an update fails it won’t be retried on its own.{zone ? ` Uses the server’s time zone (${zone}).` : ''}</span>
          </div>
        {/if}
        <span style="display: flex; gap: .5rem; flex-wrap: wrap">
          <input type="file" accept=".bin,application/octet-stream" hidden bind:this={firmwareFile} onchange={uploadFirmware}>
          <button class="btn small" class:busy={uploading} type="button" disabled={uploading} onclick={() => firmwareFile.click()}><span class="label">{uploading ? 'Uploading…' : firmware ? 'Replace firmware' : 'Upload firmware'}</span></button>
          {#if firmware}<button class="btn small danger" type="button" onclick={removeFirmware}>Remove stored firmware</button>{/if}
          <!-- A device on a build that isn't a numbered release is never prompted, but can still be given the stored firmware. -->
          {#each (devices ?? []).filter((d) => d.update && !d.update.newer && !installing[d.id]) as d (d.id)}
            <button class="btn small" type="button" disabled={!d.online} onclick={() => updateDevice(d, 'install')}>Install {d.update.version} on {d.name}</button>
          {/each}
        </span>
      </div>
    </details>
  {/if}
  {#if tls}
    <div class="notice info" style="flex-direction: column; gap: .4rem">
      {#if tls.error}
        <span>{tls.error}</span>
      {:else}
        <span>HTTPS port <span class="mono">{tls.port}</span> · Certificate fingerprint (SHA-256):</span>
        <span class="mono" style="word-break: break-all; font-size: 12px">{tls.fingerprint}</span>
      {/if}
    </div>
  {/if}
</section>

</main>
{/if}

<!-- The token must not linger in the page once the dialog is closed. -->
<dialog aria-labelledby="token-title" bind:this={tokenDlg} onclose={closedToken}>
  <form method="dialog">
    <h2 id="token-title">Pair {paired?.name}</h2>
    {#if paired}
      <PairingMatrix fingerprint={tls?.fingerprint} connected={pairedSeen} name={paired.name} />
      <span role="status" class="pair-status" class:ok={pairedSeen}>
        <span class="dot-live" class:off={!pairedSeen} aria-hidden="true"></span>
        {pairedSeen ? `${paired.name} connected with its token. It’s paired.` : `Waiting for ${paired.name} to connect…`}
      </span>
    {/if}
    <p class="muted">Connect your matrix over USB and run this command in the firmware folder. Check that the certificate fingerprint matches the one below before accepting.</p>
    <pre class="chip" style="white-space: pre-wrap; word-break: break-all; margin: 0; padding: .75rem">python3 tools/configure.py --server https://{location.hostname}:{tls?.port}</pre>
    <div class="field">
      <label for="token-value">Device token (paste when prompted)</label>
      <div class="row" style="gap: .5rem; flex-wrap: nowrap">
        <input class="input mono" id="token-value" readonly value={paired?.token ?? ''} bind:this={tokenInput}>
        <button class="btn" type="button" style="flex: none" onclick={copyToken}>Copy</button>
      </div>
      <span class="hint">This token is only shown once. If you lose it, remove the device and pair it again.</span>
    </div>
    <span class="hint">Certificate fingerprint (SHA-256): <span class="mono" style="word-break: break-all">{tls?.fingerprint}</span></span>
    <div class="dialog-actions">
      <button class="btn primary" value="close">Done</button>
    </div>
  </form>
</dialog>

<DeviceButtons bind:this={buttonsDlg} onsaved={loadDevices} />
