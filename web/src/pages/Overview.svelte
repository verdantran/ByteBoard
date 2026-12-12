<script>
  // The overview: what the matrix is showing now, the playlists, and the
  // library of installed apps.
  import { onMount } from 'svelte';
  import { api, icons, retryText } from '../lib/api.js';
  import { scenes } from '../lib/led.js';
  import { DAYS, dimFactor, glowOpacity, whenText } from '../lib/schedule.js';
  import { navigate } from '../lib/router.svelte.js';
  import { setNav, loginURL, onSignOut } from '../lib/session.svelte.js';
  import { toast } from '../lib/toast.svelte.js';
  import { clearPreviews } from '../lib/previews.js';
  import { replay } from '../lib/actions.js';
  import Matrix from '../components/Matrix.svelte';
  import Mark from '../components/Mark.svelte';
  import Thumb from '../components/Thumb.svelte';
  import LibraryTile from '../components/LibraryTile.svelte';
  import PlaylistEditor from '../components/PlaylistEditor.svelte';

  // The dashboard's own palette, so a message looks on the matrix as it does here.
  const COLOURS = [['#F5F5F7', 'White'], ['#FFB866', 'Amber'], ['#FF7A90', 'Coral'], ['#8FE3C8', 'Mint'], ['#8FC8FF', 'Sky'], ['#B9A8FF', 'Violet']];
  const SUN = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>';
  const ERR = scenes.err();

  let status = $state(null);
  let apps = $state([]);
  let failed = $state([]);
  let routines = $state([]);
  let playlists = $state({ active: '', playlists: [] });
  let online = $state(true);
  let generation = $state(0); // bumped by a rescan, so tiles power up again

  let hero = $state(null);
  let shownAt = null; // what the big matrix last drew: a render time, or 'idle'
  let editor;

  let skipping = $state(false);
  let scanning = $state(false);
  let messageText = $state('');
  let messageColour = $state(COLOURS[0][0]);
  let sending = $state(false);
  let messageForm = $state(), messageInput = $state();

  const auth = $derived(status?.auth);
  const admin = $derived(!!auth?.authenticated);
  const cur = $derived(status?.current ?? null);
  const running = $derived(status?.schedule.active ?? []);
  const activePlaylist = $derived(playlists.playlists.find((p) => p.id === playlists.active) || null);
  const names = $derived(new Map(apps.map((a) => [a.id, a.name])));
  const port = location.port || (location.protocol === 'https:' ? 443 : 80);

  // The apps a routine plays: its own, or its playlist's.
  const routineApps = (r) => (r.playlist ? playlists.playlists.find((p) => p.id === r.playlist)?.apps ?? [] : r.apps ?? []);
  const hiddenByRoutine = (id) => routines.some((r) => r.enabled && r.hideOutside && routineApps(r).includes(id));
  // The schedule the dashboard edits for a playlist: the first routine that plays it.
  const scheduleOf = (p) => routines.find((r) => r.playlist === p.id) || null;

  // Which apps can play now; mirrors the server's rule (eligibleLocked): a
  // running routine decides, otherwise the chosen playlist, minus apps kept
  // for schedules only.
  const playable = $derived.by(() => {
    const ids = new Set(apps.map((a) => a.id));
    const active = routines.filter((r) => running.some((x) => x.id === r.id));
    const on = new Set(active.flatMap(routineApps).filter((id) => ids.has(id)));
    if (on.size) return (id) => on.has(id);
    const base = (id) => !hiddenByRoutine(id);
    if (activePlaylist) {
      const inPl = new Set(activePlaylist.apps.filter((id) => ids.has(id) && base(id)));
      if (inPl.size) return (id) => inPl.has(id);
    }
    return base;
  });

  function tileState(id) {
    const current = cur?.id === id;
    const resting = !current && !playable(id);
    const label = current ? 'Showing'
      : resting ? (running.length ? 'Not in schedule' : activePlaylist && !hiddenByRoutine(id) ? 'Not in playlist' : 'Schedule only')
      : id === status.next[0]?.id ? 'Up next' : ''; // in the queue: nothing worth a badge
    return { current, resting, label };
  }

  const kicker = $derived.by(() => {
    if (!online) return 'No connection';
    if (!cur) return 'Idle';
    const on = running.map((x) => x.name).join(' + ');
    return on ? `Now showing · ${on}` : activePlaylist ? `Now showing · ${activePlaylist.name}` : 'Now showing';
  });
  const nowName = $derived(!online ? 'Offline' : !status ? '…' : cur ? cur.name : status.inRotation ? 'Waiting' : 'No apps yet');
  const nowPath = $derived(!online ? 'Can’t reach the server. This page will reconnect automatically.' : !status ? '' : cur
    ? (cur.source === 'builtin' ? 'Message from dashboard · normal rotation resumes next' : cur.id)
    : status.inRotation ? 'Waiting for the matrix to fetch its first app.' : 'Use Add apps, or place .star files in star_modules.');

  // The config the app on the matrix is running with.
  const chips = $derived.by(() => {
    if (!cur || cur.source === 'builtin') return null;
    const full = apps.find((a) => a.id === cur.id) || cur;
    if (Array.isArray(full.config) && full.config.length) {
      return { list: full.config.map((e) => { const v = typeof e.value === 'string' ? e.value : JSON.stringify(e.value); return { id: e.id, v }; }) };
    }
    return { note: full.hasConfig ? (admin ? 'Custom settings' : 'Sign in to view settings') : 'Default settings' };
  });

  const brightText = $derived.by(() => {
    const s = status?.schedule;
    if (!s) return '';
    const where = s.source === 'default' ? '' : s.source === 'quiet' ? ' · quiet hours' : ' · ' + s.source;
    return (s.brightness === 0 ? 'Display off' : s.brightness + '%') + where;
  });

  const playlistNote = $derived.by(() => {
    if (!playlists.playlists.length) return '';
    const on = running.map((x) => x.name).join(' and ');
    return on ? `Playing ${on} (scheduled until ${running[0].end})` : activePlaylist ? `Playing ${activePlaylist.name}` : 'Playing all apps';
  });

  function rowState(p) {
    const mine = routines.filter((r) => r.playlist === p.id);
    const slot = running.find((x) => mine.some((r) => r.id === x.id)); // its schedule is on now
    const chosen = playlists.active === p.id;
    const on = !!slot || (chosen && !running.length);
    const tag = slot ? `Scheduled until ${slot.end}` : on ? 'Playing'
      : chosen ? `Resumes after ${running.map((x) => x.name).join(' and ')}` : '';
    const sched = scheduleOf(p);
    return { slot, on, tag, sched: sched?.enabled ? sched : null, count: p.apps.filter((id) => names.has(id)).length };
  }

  // Schedules made before playlists had their own: ones for hand-picked apps,
  // for a playlist that is gone, or a second one for the same playlist. They
  // still run, so they are listed where they can be removed.
  const otherSchedules = $derived.by(() => {
    const first = new Set(playlists.playlists.map((p) => scheduleOf(p)?.id));
    return routines.filter((r) => !first.has(r.id));
  });

  async function refresh() {
    try {
      const [st, list, bad, rs, pl] = await Promise.all([api('/api/status'), api('/api/apps'), api('/api/apps/failed'), api('/api/routines'), api('/api/playlists')]);
      status = st;
      apps = list;
      failed = bad;
      routines = rs;
      playlists = pl;
      online = true;
      setNav(st.auth, st.canInstall);
      await drawHero(st);
    } catch {
      online = false;
      // Nothing to show until the server answers again.
      if (hero && shownAt !== 'offline') {
        hero.setPixels(scenes.offline());
        shownAt = 'offline';
      }
    }
  }

  // The big matrix changes over as the real one does, with the server's transition.
  async function drawHero(st) {
    if (!hero) return;
    if (!st.current) {
      if (shownAt !== 'idle') {
        hero.setPixels(st.inRotation ? scenes.waiting() : scenes.empty());
        shownAt = 'idle';
      }
      return;
    }
    if (shownAt === st.renderedAt) return;
    const first = shownAt === null;
    shownAt = st.renderedAt;
    try {
      const blob = await api('/api/apps/current');
      if (!blob || !hero) return;
      const d = st.schedule.display;
      if (first || !d) await hero.setImage(blob);
      else await hero.transitionTo(blob, d.transition, d.transitionMs);
    } catch { /* the next poll retries */ }
  }

  onMount(() => {
    document.title = 'ByteBoard';
    refresh();
    const timer = setInterval(() => { if (!document.hidden) refresh(); }, 3000);
    const wake = () => { if (!document.hidden) refresh(); };
    document.addEventListener('visibilitychange', wake);
    // Signing out here carries on, read-only.
    const off = onSignOut(() => { toast('Signed out'); refresh(); });
    return () => { clearInterval(timer); document.removeEventListener('visibilitychange', wake); off(); };
  });

  const adminOrLogin = (fn) => (admin ? fn() : navigate(loginURL()));

  const skip = () => adminOrLogin(async () => {
    skipping = true;
    try {
      await api('/api/apps/skip', { method: 'POST' });
      await refresh();
    } catch (e) {
      toast(e.message, { bad: true });
    } finally {
      skipping = false;
    }
  });

  const rescan = () => adminOrLogin(async () => {
    scanning = true;
    try {
      const res = await api('/api/rescan', { method: 'POST' });
      clearPreviews();
      generation++;
      await refresh();
      toast(`Rescanned · ${res.inRotation} app${res.inRotation === 1 ? '' : 's'} ready`);
    } catch (e) {
      toast(e.message, { bad: true });
    } finally {
      scanning = false;
    }
  });

  async function choosePlaylist(id, label) {
    if (id === playlists.active) return;
    const before = playlists.active;
    playlists.active = id; // show the choice at once
    try {
      await api('/api/playlists/active', { method: 'PUT', json: { id } });
      toast(id ? `Playing ${label}` : 'Playing all apps');
      refresh();
    } catch (e) {
      playlists.active = before;
      toast(e.message, { bad: true });
    }
  }

  async function removeSchedule(r) {
    if (!confirm(`Remove the schedule “${r.name}”? Its apps will stay in your library.`)) return;
    try {
      await api('/api/routines/' + encodeURIComponent(r.id), { method: 'DELETE' });
      toast(`Removed ${r.name}`);
      refresh();
    } catch (e) {
      toast(e.message, { bad: true });
    }
  }

  // A new playlist starts playing.
  const saved = (p, created) => (created ? choosePlaylist(p.id, p.name) : refresh());

  async function send(e) {
    e.preventDefault();
    const text = messageText.trim();
    if (!text) { replay(messageForm, 'shake'); messageInput.focus(); return; }
    sending = true;
    try {
      await api('/api/message', { method: 'POST', json: { text, color: messageColour } });
      messageText = '';
      toast('Message sent to the matrix');
      refresh();
    } catch (err) {
      toast(err.message, { bad: true });
    } finally {
      sending = false;
    }
  }
</script>

<main class="page">

<section class="hero" aria-label="Now showing">
  <div class="hero-display">
    <div class="glow" class:dimmable={!!status} data-ambient aria-hidden="true" style:opacity={status ? glowOpacity(status.schedule.brightness).toFixed(3) : null}></div>
    <div class="bezel morph">
      <Matrix class="glowing {status ? 'dimmable' : ''}" bind:matrix={hero} role="img"
        aria-label={cur ? 'The matrix display, showing ' + cur.name : 'The matrix display'}
        style={status ? `--dim: ${dimFactor(status.schedule.brightness).toFixed(3)}` : null} />
    </div>
  </div>

  <div class="hero-foot">
    <div class="hero-now">
      <span class="kicker"><span class="sq"></span><span>{kicker}</span></span>
      {#key nowName}<h1 class="resolve">{nowName}</h1>{/key}
      <span class="mono muted path">{nowPath}</span>
      <div class="chips">
        {#if chips?.list}
          {#each chips.list as c (c.id)}<span class="chip" title="{c.id}={c.v}">{c.id}={c.v.length > 40 ? c.v.slice(0, 40) + '…' : c.v}</span>{/each}
        {:else if chips}
          <span class="faint" style="font-size: 13px; padding: 6px 0">{chips.note}</span>
        {/if}
      </div>
      <div class="status">
        <span><span class="dot-live" class:off={!online}></span><span>{!status && online ? 'Connecting…' : !online ? 'Offline' : `Online · :${port}` + (auth.enabled ? '' : ' · read-only')}</span></span>
        {#if status}<span title="Current matrix brightness">{@html SUN}{brightText}</span>{/if}
      </div>
    </div>
    <div class="hero-side">
      {#if admin && status.canSaveConfig}
        <form class="message" autocomplete="off" bind:this={messageForm} onsubmit={send}>
          <label for="message-text">Send a message to the matrix</label>
          <div class="pill-field">
            <input class="input" id="message-text" maxlength="200" placeholder="Dinner’s ready!" required
              bind:value={messageText} bind:this={messageInput} style:color={messageColour}>
            <button class="btn primary" class:busy={sending} type="submit" disabled={sending}><span class="label">{sending ? 'Sending…' : 'Send'}</span></button>
          </div>
          <div class="swatches" role="radiogroup" aria-label="Message colour">
            {#each COLOURS as [c, name] (c)}
              <button class="swatch" type="button" role="radio" aria-label={name} title={name} aria-checked={messageColour === c}
                style="--c: {c}" onclick={() => { messageColour = c; }}></button>
            {/each}
          </div>
        </form>
      {/if}
    </div>
  </div>
</section>

{#if status && (admin || playlists.playlists.length)}
  <section class="section">
    <div class="section-head">
      <h2>Playlists</h2>
      <div class="note">
        <span>{playlistNote}</span>
        {#if admin}<button class="btn" type="button" onclick={() => editor.open(null)}>{@html icons.plus}<span class="label">New playlist</span></button>{/if}
      </div>
    </div>
    <div class="playlists">
      {#each playlists.playlists as p, n (p.id)}
        {@const row = rowState(p)}
        <article class="playlist" class:playing={row.on} style:animation-delay="{Math.min(n, 8) * 60}ms" aria-label={p.name + (row.on ? ', playing' : '')}>
          <div class="pl-head">
            <div class="pl-title">
              {#if row.tag}<span class="tag">{row.tag}</span>{/if}
              <h3>{p.name}</h3>
              <span class="muted">{row.count} app{row.count === 1 ? '' : 's'}</span>
              {#if row.sched}
                <div class="pl-when" role="img" aria-label="Plays {whenText(row.sched)}">
                  <span class="pl-time">{row.sched.start}–{row.sched.end}</span>
                  <span class="pl-days">{#each DAYS as [d, name] (d)}<span class:on={row.sched.days.includes(d)}>{name[0]}</span>{/each}</span>
                </div>
              {/if}
            </div>
            {#if admin}
              <div class="actions">
                {#if !row.slot}
                  <button class="btn small" class:primary={!row.on} type="button"
                    title={row.on ? 'Return to playing all apps' : `Play only the apps in ${p.name}`}
                    onclick={() => choosePlaylist(row.on ? '' : p.id, p.name)}>{row.on ? 'Stop' : 'Play'}</button>
                {/if}
                <button class="btn small ghost" type="button" onclick={() => editor.open($state.snapshot(p))}>Edit</button>
              </div>
            {/if}
          </div>
          <div class="pl-apps">
            {#each p.apps as id (id)}
              <figure class="pl-app" class:current={row.on && id === cur?.id}>
                <Thumb {id} known={names.has(id)} />
                <figcaption>{names.get(id) || 'Removed app'}</figcaption>
              </figure>
            {/each}
          </div>
        </article>
      {:else}
        <div class="empty">No playlists yet. Group apps from your library to play together or on a schedule.
          <button class="link" type="button" onclick={() => editor.open(null)}>Create one</button></div>
      {/each}
    </div>
    {#if otherSchedules.length}
      <div class="stack" id="other-schedules">
        <span class="hint">Schedules not linked to a playlist. They’ll keep running until you remove them.</span>
        {#each otherSchedules as r (r.id)}
          <div class="other-schedule">
            <span><strong>{r.name}</strong> · {whenText(r)}{r.enabled ? '' : ' · off'}</span>
            {#if admin}<button class="btn small ghost danger" type="button" onclick={() => removeSchedule(r)}>Remove</button>{/if}
          </div>
        {/each}
      </div>
    {/if}
  </section>
{/if}

<section class="section">
  <div class="section-head">
    <h2>Library</h2>
    <div class="actions">
      {#if auth?.enabled}
        <button class="btn ghost" class:busy={scanning} type="button" disabled={scanning} title="Check for new or changed apps and retry failed ones" onclick={rescan}>
          <span class:spin={scanning} style="display: inline-flex">{@html icons.rescan}</span><span class="label">{scanning ? 'Scanning…' : 'Rescan'}</span>
        </button>
      {/if}
      <a class="btn" href="/add" data-nav="install">{@html icons.plus}<span class="label">Add apps</span></a>
      {#if auth?.enabled}
        <button class="btn primary" class:busy={skipping} type="button" disabled={skipping} title="Move the matrix to the next app right now" onclick={skip}>{@html icons.skip}<span class="label">Skip to next</span></button>
      {/if}
    </div>
  </div>
  <div class="grid">
    {#if status}
      {#key generation}
        {#each apps as app, n (app.id)}
          {@const t = tileState(app.id)}
          <LibraryTile {app} {n} current={t.current} resting={t.resting} label={t.label} renderedAt={status.renderedAt} />
        {:else}
          <div class="empty">No apps in your library yet.
            {#if status.canInstall && auth.enabled}<a href="/add">Add apps</a>{:else}Place .star files in star_modules and click Rescan.{/if}</div>
        {/each}
      {/key}
    {/if}
  </div>
</section>

{#if failed.length}
  <section class="section">
    <div class="section-head">
      <h2>Failed <span style="color: var(--bad)">{failed.length}</span></h2>
      <span class="note">Paused while failing · retried automatically</span>
    </div>
    <div class="grid wide">
      {#each failed as f, n (f.module.id)}
        <a class="tile failed-tile" href={'/app?id=' + encodeURIComponent(f.module.id)}>
          <Matrix pixels={ERR} style="animation-delay: {n * 1.1}s" />
          <div style="display: flex; flex-direction: column; gap: 6px; min-width: 0; padding: 2px 4px">
            <span class="tile-name">{f.module.name}</span>
            <span class="error-text">{f.error}</span>
            <span class="muted" style="font-size: 12px">{retryText(f)}</span>
          </div>
        </a>
      {/each}
    </div>
  </section>
{/if}

</main>

<Mark />

<PlaylistEditor bind:this={editor} {apps} {routines} brightness={status?.schedule.brightness ?? 30} onsaved={saved} ondeleted={refresh} />
