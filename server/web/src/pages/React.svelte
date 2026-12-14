<script>
  // Reactions: tiles to tap, from a phone, that flash something up on one
  // matrix for a few seconds. The matrix then goes back to what it was
  // playing. Which tiles are here, and for how long each shows, is edited
  // on this page.
  import { onMount } from 'svelte';
  import { api } from '../lib/api.js';
  import { navigate } from '../lib/router.svelte.js';
  import { setNav, loginURL } from '../lib/session.svelte.js';
  import { toast } from '../lib/toast.svelte.js';
  import Matrix from '../components/Matrix.svelte';
  import Thumb from '../components/Thumb.svelte';

  const DEVICE_KEY = 'byteboard.react.device';

  let ready = $state(false);
  let tiles = $state([]);
  let presets = $state([]);
  let apps = $state([]);
  let devices = $state([]);
  let device = $state('');
  let editing = $state(false);
  let draft = $state([]);      // the tiles while editing
  let saving = $state(false);
  let live = $state(null);     // {id, seconds}: the tile on the matrix now
  let liveTimer = 0;
  let addDlg;
  let addKind = $state('preset');
  const art = $state({});      // preset id -> its animation, for the tiles

  const shown = $derived(editing ? draft : tiles);
  const target = $derived(devices.find((d) => d.id === device) || null);
  const appName = (id) => apps.find((a) => a.id === id)?.name;
  const title = (t) => t.label || (t.kind === 'preset' ? presets.find((p) => p.id === t.preset)?.name : appName(t.app)) || 'Removed app';

  async function loadDevices() {
    try {
      devices = await api('/api/devices');
      if (!devices.some((d) => d.id === device)) device = (devices.find((d) => d.online) || devices[0])?.id ?? '';
    } catch { /* keep the last list */ }
  }

  onMount(() => {
    document.title = 'React · ByteBoard';
    try { device = localStorage.getItem(DEVICE_KEY) || ''; } catch { /* no storage: first online device */ }
    let timer = 0;
    (async () => {
      const status = await api('/api/status');
      setNav(status.auth, status.canInstall);
      if (!status.auth.enabled || !status.auth.authenticated) {
        navigate(status.auth.enabled ? loginURL() : '/', { replace: true });
        return;
      }
      const [r, a] = await Promise.all([api('/api/reactions'), api('/api/apps')]);
      tiles = r.tiles;
      presets = r.presets;
      apps = a;
      await loadDevices();
      ready = true;
      timer = setInterval(loadDevices, 15000);
      for (const p of presets) {
        api('/api/reactions/presets/' + p.id + '?v=' + p.v).then((blob) => { art[p.id] = blob; }, () => {});
      }
    })().catch((e) => toast(e.message, { bad: true }));
    return () => { clearInterval(timer); clearTimeout(liveTimer); };
  });

  function pick(e) {
    device = e.currentTarget.value;
    try { localStorage.setItem(DEVICE_KEY, device); } catch { /* it still works for this visit */ }
  }

  async function react(t) {
    if (!device) { toast('Pair a matrix in Settings first.', { bad: true }); return; }
    try {
      await api('/api/reactions/trigger', { method: 'POST', json: { tile: t.id, device } });
      live = { id: t.id, seconds: t.seconds };
      clearTimeout(liveTimer);
      liveTimer = setTimeout(() => { live = null; }, t.seconds * 1000);
      navigator.vibrate?.(12);
    } catch (e) {
      toast(e.message, { bad: true });
      loadDevices();
    }
  }

  function edit() {
    draft = $state.snapshot(tiles);
    editing = true;
  }

  function move(i, by) {
    const j = i + by;
    if (j < 0 || j >= draft.length) return;
    [draft[i], draft[j]] = [draft[j], draft[i]];
  }

  function add(tile) {
    draft.push({ id: '', label: '', seconds: 4, ...tile });
    addDlg.close();
  }

  async function save() {
    saving = true;
    try {
      const r = await api('/api/reactions', { method: 'PUT', json: { tiles: $state.snapshot(draft) } });
      tiles = r.tiles;
      editing = false;
    } catch (e) {
      toast(e.message, { bad: true });
    } finally {
      saving = false;
    }
  }
</script>

<main class="page tight react">
  <div class="page-head">
    <div>
      <span class="kicker">Reactions</span>
      <h1>React</h1>
    </div>
    {#if ready}
      <div class="tools">
        {#if devices.length > 1}
          <select class="input" aria-label="Matrix to send reactions to" value={device} onchange={pick}>
            {#each devices as d (d.id)}<option value={d.id}>{d.name}{d.online ? '' : ' (offline)'}</option>{/each}
          </select>
        {/if}
        {#if editing}
          <button class="btn ghost" type="button" onclick={() => { editing = false; }}>Cancel</button>
          <button class="btn primary" class:busy={saving} type="button" disabled={saving} onclick={save}><span class="label">{saving ? 'Saving…' : 'Done'}</span></button>
        {:else}
          <button class="btn" type="button" onclick={edit}>Edit</button>
        {/if}
      </div>
    {/if}
  </div>

  {#if ready}
    {#if !devices.length}
      <div class="notice info"><span>Reactions go to a paired matrix. <a href="/settings">Pair one in Settings</a> to use this page.</span></div>
    {:else if target && !target.online}
      <div class="notice"><span>{target.name} is offline, so it won’t show reactions until it reconnects.</span></div>
    {/if}

    <div class="grid" class:editing>
      {#each shown as t, i (t.id || i)}
        <div class="tile" class:live={live?.id === t.id} style:--seconds={t.seconds + 's'}>
          <button class="face" type="button" disabled={editing} aria-label={editing ? undefined : `Show ${title(t)} on the matrix for ${t.seconds} seconds`} onclick={() => react(t)}>
            <span class="panel">
              {#if t.kind === 'preset'}
                <Matrix fps={20} image={art[t.preset] ?? null} />
              {:else}
                <Thumb id={t.app} known={!!appName(t.app)} />
              {/if}
            </span>
            {#if !editing}
              <span class="caption"><span class="name">{title(t)}</span><span class="secs">{t.seconds}s</span></span>
              <span class="bar" aria-hidden="true"></span>
            {/if}
          </button>
          {#if editing}
            <div class="controls">
              <input class="input" maxlength="24" placeholder={title({ ...t, label: '' })} aria-label="Label" bind:value={t.label}>
              <label class="length">
                <span>Shows for <span class="mono">{t.seconds}s</span></span>
                <input type="range" class="slider" min="1" max="30" step="1" bind:value={t.seconds}>
              </label>
              <div class="row-btns">
                <button class="btn small" type="button" disabled={i === 0} aria-label="Move earlier" onclick={() => move(i, -1)}>←</button>
                <button class="btn small" type="button" disabled={i === draft.length - 1} aria-label="Move later" onclick={() => move(i, 1)}>→</button>
                <button class="btn small danger" type="button" style="margin-left: auto" onclick={() => draft.splice(i, 1)}>Remove</button>
              </div>
            </div>
          {/if}
        </div>
      {/each}
      {#if editing}
        <button class="tile adder" type="button" onclick={() => { addKind = 'preset'; addDlg.showModal(); }}>
          <span class="plus" aria-hidden="true">+</span><span>Add a reaction</span>
        </button>
      {/if}
    </div>
    {#if !shown.length && !editing}
      <span class="muted">No reactions on this page yet. Choose Edit to add some.</span>
    {/if}
  {/if}
</main>

<dialog aria-labelledby="ra-title" class="wide-dialog" bind:this={addDlg}>
  <form method="dialog" novalidate>
    <h2 id="ra-title">Add a reaction</h2>
    <div class="seg" role="group" aria-label="Kind of reaction">
      <button type="button" aria-pressed={addKind === 'preset'} onclick={() => { addKind = 'preset'; }}>Built-in</button>
      <button type="button" aria-pressed={addKind === 'app'} onclick={() => { addKind = 'app'; }}>An app</button>
    </div>
    {#if addKind === 'preset'}
      <div class="choices">
        {#each presets as p (p.id)}
          <button class="choice" type="button" onclick={() => add({ kind: 'preset', preset: p.id })}>
            <span class="panel"><Matrix fps={20} image={art[p.id] ?? null} /></span>
            <span>{p.name}</span>
          </button>
        {/each}
      </div>
    {:else}
      <span class="hint">Any installed app can be a reaction: it interrupts the matrix for a few seconds, then what was playing comes back.</span>
      <div class="choices">
        {#each apps as a (a.id)}
          <button class="choice" type="button" onclick={() => add({ kind: 'app', app: a.id })}>
            <span class="panel"><Thumb id={a.id} /></span>
            <span>{a.name}</span>
          </button>
        {:else}
          <span class="muted">No apps installed yet.</span>
        {/each}
      </div>
    {/if}
    <div class="dialog-actions">
      <button class="btn ghost" type="button" onclick={() => addDlg.close()}>Cancel</button>
    </div>
  </form>
</dialog>

<style>
  .react { gap: 1.75rem; }
  .tools { display: flex; flex-direction: row !important; align-items: center; gap: .5rem; flex-wrap: wrap; }
  .tools select { width: auto; max-width: 12rem; border-radius: 99px; }

  /* Two tiles across on a phone, more as there's room. */
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(9.5rem, 44vw), 1fr)); gap: .75rem; }
  .grid.editing { grid-template-columns: repeat(auto-fill, minmax(min(15rem, 100%), 1fr)); }

  .tile { display: flex; flex-direction: column; border: 1px solid var(--line); border-radius: 1.1rem; background: var(--sunken); overflow: hidden; min-width: 0; }
  .face { all: unset; box-sizing: border-box; display: flex; flex-direction: column; gap: .6rem; padding: .6rem .6rem .7rem; cursor: pointer; position: relative; -webkit-tap-highlight-color: transparent; touch-action: manipulation; }
  .face:disabled { cursor: default; }
  .face:focus-visible { outline: 2px solid var(--film); outline-offset: -2px; border-radius: 1.1rem; }
  .face:not(:disabled):active .panel { transform: scale(.96); }
  .panel { display: block; border-radius: .6rem; overflow: hidden; background: #000; aspect-ratio: 2 / 1; transition: transform .12s var(--ease); }
  .panel :global(.matrix) { display: block; width: 100%; height: 100%; }
  .caption { display: flex; align-items: baseline; justify-content: space-between; gap: .5rem; padding: 0 .2rem; font-size: .875rem; font-weight: 500; }
  .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .secs { font: 400 .75rem/1 var(--mono); color: var(--faint); }

  /* While a reaction is on the matrix its tile is lit and a bar runs down. */
  .tile.live { border-color: var(--amber); }
  .bar { position: absolute; left: 0; bottom: 0; height: 3px; width: 100%; background: var(--amber); transform-origin: left; transform: scaleX(0); }
  .tile.live .bar { animation: run-down var(--seconds) linear forwards; }
  @keyframes run-down { from { transform: scaleX(1); } to { transform: scaleX(0); } }

  .controls { display: flex; flex-direction: column; gap: .75rem; padding: 0 .75rem .8rem; }
  .length { display: flex; flex-direction: column; gap: .4rem; font-size: .8125rem; color: var(--mist); }
  .row-btns { display: flex; gap: .4rem; }

  .adder { align-items: center; justify-content: center; gap: .35rem; min-height: 9rem; color: var(--mist); font: inherit; font-size: .875rem; cursor: pointer; border-style: dashed; background: transparent; }
  .adder:hover { color: var(--haze); border-color: var(--line-strong); }
  .plus { font-size: 1.75rem; line-height: 1; font-weight: 300; }

  .choices { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(8rem, 44%), 1fr)); gap: .6rem; max-height: min(24rem, 50vh); overflow: auto; }
  .choice { all: unset; box-sizing: border-box; display: flex; flex-direction: column; gap: .45rem; padding: .5rem; border: 1px solid var(--line); border-radius: .9rem; font-size: .8125rem; cursor: pointer; min-width: 0; overflow-wrap: anywhere; }
  .choice:hover, .choice:focus-visible { border-color: var(--line-strong); background: var(--glass); }

  @media (prefers-reduced-motion: reduce) { .tile.live .bar { animation: none; transform: scaleX(1); } }
</style>
