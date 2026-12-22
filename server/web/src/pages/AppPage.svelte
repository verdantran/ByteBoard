<script>
  // One app: its preview, what can be done with it, and its config.
  import { onMount } from 'svelte';
  import { api, icons, retryText } from '../lib/api.js';
  import { scenes } from '../lib/led.js';
  import { guard, leave, route } from '../lib/router.svelte.js';
  import { setNav, loginURL } from '../lib/session.svelte.js';
  import { forget } from '../lib/library.js';
  import { toast } from '../lib/toast.svelte.js';
  import { ask } from '../lib/ask.svelte.js';
  import { chosenBoard, boardQuery } from '../lib/boards.svelte.js';
  import { replay } from '../lib/actions.js';
  import Matrix from '../components/Matrix.svelte';
  import ConfigField from '../components/ConfigField.svelte';

  const id = new URLSearchParams(route.query).get('id') || '';
  const previewURL = '/api/apps/preview?id=' + encodeURIComponent(id);

  let status = $state(null);
  let app = $state(null);
  let missing = $state(false);
  let appIndex = $state(-1);
  let appTotal = $state(0);
  let failure = $state(null);
  let inRotation = $state(false);

  let preview = $state(null);
  let rendering = $state(false);
  let previewSeq = 0;
  let previewTimer = 0;

  let intro = $state('Loading settings…');
  let signIn = $state(false);
  let fields = $state([]);  // schema fields we show
  let saved = $state({});   // id -> value as saved
  let values = $state({});  // id -> value being edited
  let saving = $state(false);
  let justSaved = $state(false);
  let sending = $state(false);
  let removing = $state(false);
  let switching = $state(false);
  let saveBtn = $state();

  const board = $derived(chosenBoard());
  const authed = $derived(!!status?.auth.authenticated);
  const dirty = $derived(fields.some((f) => (values[f.id] ?? '') !== (saved[f.id] ?? '')));
  const entries = (v) => fields.filter((f) => v[f.id] !== undefined && v[f.id] !== '').map((f) => ({ id: f.id, value: v[f.id] }));
  const github = $derived(app?.codeUrl?.startsWith('https://github.com/') ? app.codeUrl : '');
  const position = $derived.by(() => {
    if (!app) return '';
    const where = { local: 'Local folder', github: 'GitHub', upload: 'Uploaded' }[app.source] || app.source;
    return appIndex >= 0
      ? `App ${appIndex + 1} of ${appTotal} · ${app.off ? 'Out of rotation' : 'In rotation'} · ${where}`
      : `Failed · ${where}`;
  });

  async function load() {
    const [st, list, failed] = await Promise.all([api('/api/status'), api('/api/apps'), api('/api/apps/failed')]);
    status = st;
    setNav(st.auth, st.canInstall);
    const idx = list.findIndex((a) => a.id === id);
    const f = failed.find((x) => x.module.id === id);
    app = idx >= 0 ? list[idx] : f?.module ?? null;
    if (!app) {
      missing = true;
      preview?.setPixels(scenes.err());
      return;
    }
    document.title = app.name + ' · ByteBoard';
    inRotation = idx >= 0;
    appIndex = idx;
    appTotal = list.length;
    failure = f ?? null;
    renderPreview({ fresh: false });
    await loadConfig();
  }

  async function renderPreview({ fresh = true, config = null } = {}) {
    const seq = ++previewSeq;
    rendering = true;
    try {
      const blob = config
        ? await api(previewURL, { method: 'POST', json: config })
        : await api(previewURL + (fresh ? '&fresh=1' : ''));
      if (seq === previewSeq) await preview?.setImage(blob);
    } catch (e) {
      if (seq === previewSeq) {
        preview?.setPixels(scenes.failed());
        toast(e.message, { bad: true, ms: 6000 });
      }
    } finally {
      if (seq === previewSeq) rendering = false;
    }
  }

  async function loadConfig() {
    if (!status.auth.enabled) {
      intro = 'Editing is disabled. Set ADMIN_PASSWORD on the server to edit app settings.';
      return;
    }
    if (!authed) {
      intro = 'Sign in to view and edit this app’s settings.';
      signIn = true;
      return;
    }
    let list;
    const was = {};
    try {
      const [schema, cfg] = await Promise.all([
        api('/api/apps/schema?id=' + encodeURIComponent(id)),
        api('/api/apps/config?id=' + encodeURIComponent(id)),
      ]);
      for (const e of Array.isArray(cfg) ? cfg : Object.values(cfg || {})) was[e.id] = typeof e.value === 'string' ? e.value : JSON.stringify(e.value);
      list = (schema?.schema || []).filter((f) => f.id);
    } catch (e) {
      intro = 'Couldn’t load settings: ' + e.message;
      return;
    }
    // Keep saved values the schema doesn't mention, so saving never drops them.
    for (const k of Object.keys(was)) if (!list.some((f) => f.id === k)) list.push({ id: k, type: 'text', name: k });
    for (const f of list) if (was[f.id] === undefined && f.default !== undefined) was[f.id] = String(f.default);
    if (!list.length) {
      intro = 'This app doesn’t have any settings.';
      return;
    }
    fields = list;
    saved = was;
    values = { ...was };
    intro = 'The preview updates as you edit. Saved settings apply the next time this app runs.'
      + (status.canSaveConfig ? '' : ' To save changes, set a writable DATA_DIR on the server.');
  }

  function change(fid, v) {
    values[fid] = v;
    clearTimeout(previewTimer);
    previewTimer = setTimeout(() => renderPreview({ config: entries(values) }), 600);
  }

  async function save(e) {
    e.preventDefault();
    saving = true;
    try {
      await api('/api/apps/config?id=' + encodeURIComponent(id), { method: 'PUT', json: entries(values) });
      saved = { ...values };
      justSaved = true;
      replay(saveBtn, 'pop');
      setTimeout(() => { justSaved = false; }, 2200);
    } catch (err) {
      toast(err.message, { bad: true });
    } finally {
      saving = false;
    }
  }

  function discard() {
    values = { ...saved };
    renderPreview({ config: entries(values) });
  }

  async function show() {
    sending = true;
    try {
      await api('/api/apps/show?id=' + encodeURIComponent(id) + boardQuery('&'), { method: 'POST' });
      toast(`Showing ${app.name} on ${chosenBoard()?.name ?? 'the matrix'}`);
    } catch (e) {
      toast(e.message, { bad: true });
    } finally {
      sending = false;
    }
  }

  // Out of the rotation, an app stays installed and can still be shown on
  // request; it just never comes up by itself.
  async function setRotation(on) {
    switching = true;
    try {
      await api('/api/apps/rotation?id=' + encodeURIComponent(id), { method: 'PUT', json: { on } });
      app.off = !on;
      toast(on ? `${app.name} is back in rotation` : `${app.name} is out of rotation. It stays installed.`);
    } catch (e) {
      toast(e.message, { bad: true });
    } finally {
      switching = false;
    }
  }

  async function remove() {
    if (!await ask({ title: `Remove ${app.name}?`, text: 'Its files and saved settings will be deleted.', confirm: 'Remove', danger: true })) return;
    removing = true;
    try {
      await api('/api/apps?id=' + encodeURIComponent(id), { method: 'DELETE' });
      toast(`Removed ${app.name}`);
      forget(id);
      setTimeout(() => leave('/library'), 600);
    } catch (e) {
      removing = false;
      toast(e.message, { bad: true });
    }
  }

  onMount(() => {
    document.title = 'App · ByteBoard';
    load().catch((e) => toast(e.message, { bad: true }));
    const off = guard(() => fields.length > 0 && dirty);
    return () => { off(); clearTimeout(previewTimer); };
  });
</script>

<main class="page tight">

<section class="split">
  <div class="main stack" style="flex-basis: 35rem; gap: 2rem">
    <div class="stack" style="gap: .9rem; align-items: flex-start">
      <span class="kicker" style="color: var(--text-2)">{position || 'App'}</span>
      <h1>{missing ? 'App not found' : app?.name ?? '…'}</h1>
      <span class="mono muted path">{missing ? id : app?.id ?? ''}</span>
    </div>
    <div class="display">
      <div class="glow" data-ambient aria-hidden="true"></div>
      <div class="bezel morph"><Matrix class="glowing" bind:matrix={preview} role="img" aria-label="Preview" /></div>
    </div>
    <div class="actions">
      {#if !missing}
        <button class="btn" class:busy={rendering} type="button" disabled={rendering}
          onclick={() => renderPreview({ fresh: true, config: dirty ? entries(values) : null })}>
          <span class="label">{rendering ? 'Rendering…' : 'Refresh preview'}</span>
        </button>
      {/if}
      {#if authed && inRotation}
        <button class="btn primary" class:busy={sending} type="button" disabled={sending} title={board ? `Show this app on ${board.name} right away` : 'Show this app on the matrix right away'} onclick={show}><span class="label">{sending ? 'Sending…' : 'Show on matrix'}</span></button>
      {/if}
      {#if authed && inRotation}
        <button class="btn" class:busy={switching} type="button" disabled={switching} aria-pressed={!!app.off}
          title={app.off ? 'Let this app come up on the matrix again' : 'Keep this app installed, but stop it coming up on the matrix by itself'}
          onclick={() => setRotation(!!app.off)}>
          <span class="label">{app.off ? 'Put back in rotation' : 'Take out of rotation'}</span>
        </button>
      {/if}
      {#if github}
        <a class="btn ghost" href={github} target="_blank" rel="noopener noreferrer"><span class="label">View on GitHub</span>{@html icons.external}</a>
      {/if}
      {#if authed && app?.removable}
        <button class="btn ghost danger" class:busy={removing} type="button" disabled={removing} onclick={remove}><span class="label">{removing ? 'Removing…' : 'Remove app'}</span></button>
      {/if}
    </div>
    {#if failure}
      <div class="notice">
        <span class="error-text">{failure.error}</span>
        <span class="muted" style="display: block; margin-top: 6px; font-size: 13px">{retryText(failure)}</span>
      </div>
    {/if}
  </div>

  <div class="side" style="flex-basis: 25rem">
    {#if !missing}
      <form class="card" novalidate onsubmit={save}>
        <div class="stack" style="gap: .4rem">
          <h2>Settings</h2>
          <p class="muted" style="font-size: .875rem">{intro} {#if signIn}<a href={loginURL()}>Sign in</a>{/if}</p>
        </div>
        <div class="stack" style="gap: 1.4rem">
          {#each fields as f (f.id)}
            <ConfigField field={f} value={values[f.id] ?? ''} onchange={(v) => change(f.id, v)} />
          {/each}
        </div>
        {#if fields.length}
          <div class="stack" style="border-top: 1px solid var(--line); padding-top: 1.25rem; gap: .9rem">
            <div style="display: flex; gap: .5rem">
              <button class="btn ghost" type="button" style="flex: 1" onclick={discard}>Discard</button>
              <button class="btn" class:primary={!justSaved} class:ok={justSaved} class:busy={saving} type="submit" style="flex: 1"
                disabled={saving || !status.canSaveConfig} bind:this={saveBtn}>
                {#if justSaved}{@html icons.check}{/if}<span class="label">{justSaved ? 'Saved' : saving ? 'Saving…' : 'Save settings'}</span>
              </button>
            </div>
            <span style="display: flex; justify-content: space-between; gap: .75rem; font-size: .75rem">
              <span class="faint">{status.canSaveConfig ? 'Saved on this server' : 'Saving is disabled on this server'}</span>
              {#if dirty}<span style="font-weight: 600; color: var(--accent)">Unsaved changes</span>{/if}
            </span>
          </div>
        {/if}
      </form>
    {/if}
  </div>
</section>

</main>
