<script>
  // The overview: what the matrix is showing now, with pause and skip, and
  // the playlists. The apps themselves are on the Library page.
  import { onMount } from 'svelte';
  import { api, icons } from '../lib/api.js';
  import { scenes } from '../lib/led.js';
  import { DAYS, dimFactor, glowOpacity, whenText } from '../lib/schedule.js';
  import { navigate } from '../lib/router.svelte.js';
  import { setNav, loginURL, onSignOut } from '../lib/session.svelte.js';
  import { toast } from '../lib/toast.svelte.js';
  import { ask } from '../lib/ask.svelte.js';
  import { boards, loadBoards, chosenBoard, severalBoards, boardQuery } from '../lib/boards.svelte.js';
  import { replay } from '../lib/actions.js';
  import Matrix from '../components/Matrix.svelte';
  import Mark from '../components/Mark.svelte';
  import Thumb from '../components/Thumb.svelte';
  import PlaylistEditor from '../components/PlaylistEditor.svelte';

  // The dashboard's own palette, so a message looks on the matrix as it does here.
  const COLOURS = [['#F5F5F7', 'White'], ['#FFB866', 'Amber'], ['#FF7A90', 'Coral'], ['#8FE3C8', 'Mint'], ['#8FC8FF', 'Sky'], ['#B9A8FF', 'Violet']];
  const SUN = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>';
  const PAUSE = '<svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><rect x="6" y="5" width="4" height="14" rx="1"/><rect x="14" y="5" width="4" height="14" rx="1"/></svg>';
  const PLAY = '<svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M7 4.5v15a1 1 0 0 0 1.5.86l12-7.5a1 1 0 0 0 0-1.72l-12-7.5A1 1 0 0 0 7 4.5z"/></svg>';
  const SHUFFLE = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M16 3h5v5"/><path d="M4 20 21 3"/><path d="M21 16v5h-5"/><path d="m15 15 6 6"/><path d="m4 4 5 5"/></svg>';
  const ALL_SHOWN = 10; // apps previewed in the "All apps" row

  // With several boards paired, the one chosen in the header (null: all).
  const board = $derived(chosenBoard());
  let messageTo = $state(boards.chosen); // a board's id, or '' for all
  $effect(() => { messageTo = boards.chosen; });

  let status = $state(null);
  let apps = $state([]);
  let failed = $state([]);
  let routines = $state([]);
  let playlists = $state({ active: '', playlists: [] });
  let online = $state(true);

  let hero = $state(null);
  let shownAt = null; // what the big matrix last drew: a render time, or 'idle'
  let editor;

  let skipping = $state(false);
  let pausing = $state(false);
  let messageText = $state('');
  let messageColour = $state(COLOURS[0][0]);
  let sending = $state(false);
  let messageForm = $state(), messageInput = $state();

  const auth = $derived(status?.auth);
  const admin = $derived(!!auth?.authenticated);
  const cur = $derived(status?.current ?? null);
  // What the chosen board has on it, where the server knows; else what the rotation last showed.
  const shown = $derived(board?.showing ? { name: board.showing.name, builtin: board.showing.id.startsWith('builtin/') }
    : cur ? { name: cur.name, builtin: cur.source === 'builtin' } : null);
  const running = $derived(status?.schedule.active ?? []);
  const activePlaylist = $derived(playlists.playlists.find((p) => p.id === playlists.active) || null);
  const names = $derived(new Map(apps.map((a) => [a.id, a.name])));

  // The schedule the dashboard edits for a playlist: the first routine that plays it.
  const scheduleOf = (p) => routines.find((r) => r.playlist === p.id) || null;

  const kicker = $derived.by(() => {
    if (!online) return 'No connection';
    if (!cur) return 'Idle';
    if (status?.paused) return 'Paused';
    const on = running.map((x) => x.name).join(' + ');
    const what = on ? `Now showing · ${on}` : activePlaylist ? `Now showing · ${activePlaylist.name}` : 'Now showing';
    return board ? `${what} · on ${board.name}` : what;
  });
  const nowName = $derived(!online ? 'Offline' : !status ? '…' : cur ? shown.name : status.inRotation ? 'Waiting' : 'No apps yet');
  // A line under the name only when there's something to explain; an app playing normally needs none.
  const nowNote = $derived(!online ? 'Can’t reach the server. This page will reconnect automatically.' : !status ? '' : cur
    ? (shown.builtin ? 'Sent from the dashboard · normal rotation resumes next'
      : board && !board.online ? (board.showing ? `${board.name} is offline. This is the last app it fetched.` : `${board.name} is offline.`) : '')
    : status.inRotation ? 'Waiting for the matrix to fetch its first app.'
    : status.canInstall && auth?.enabled ? 'Use Add apps, or place .star files in star_modules.' : 'Place .star files in star_modules.');

  const brightText = $derived.by(() => {
    const s = status?.schedule;
    if (!s) return '';
    const where = s.override === 'night' ? ' · night mode' : s.override ? ' · set from button'
      : s.source === 'default' ? '' : s.source === 'quiet' ? ' · quiet hours' : ' · ' + s.source;
    return (s.brightness === 0 ? 'Display off' : s.brightness + '%') + where;
  });

  const playlistNote = $derived.by(() => {
    const on = running.map((x) => x.name).join(' and ');
    return on ? `Playing ${on} (scheduled until ${running[0].end})` : activePlaylist ? `Playing ${activePlaylist.name}` : 'Playing all apps';
  });

  // "All apps" is the playlist that is always there: everything in the
  // rotation, playing whenever no other playlist is chosen.
  const allApps = $derived(apps.filter((a) => !a.off));
  const allOn = $derived(!playlists.active && !running.length);
  const allTag = $derived(allOn ? 'Playing' : !playlists.active ? `Resumes after ${running.map((x) => x.name).join(' and ')}` : '');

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
      if (st.auth?.authenticated && severalBoards()) await loadBoards();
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
    // The chosen board's own picture, when it has fetched one.
    const mine = chosenBoard()?.showing;
    const at = mine ? mine.at : st.renderedAt;
    if (shownAt === at) return;
    const first = shownAt === null;
    shownAt = at;
    try {
      const blob = await api('/api/apps/current' + (mine ? boardQuery() : ''));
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

  // Hold the matrix on the app it is showing, or let it move on again.
  const togglePause = () => adminOrLogin(async () => {
    pausing = true;
    try {
      const paused = !status.paused;
      await api('/api/playback', { method: 'PUT', json: { paused } });
      toast(paused ? `Paused on ${cur?.name ?? 'this app'}` : 'Playing');
      await refresh();
    } catch (e) {
      toast(e.message, { bad: true });
    } finally {
      pausing = false;
    }
  });

  const skip = () => adminOrLogin(async () => {
    skipping = true;
    try {
      await api('/api/apps/skip' + boardQuery(), { method: 'POST' });
      await refresh();
    } catch (e) {
      toast(e.message, { bad: true });
    } finally {
      skipping = false;
    }
  });

  // Shuffle for one playlist, or for "all apps" (p is null).
  async function setShuffle(p, on) {
    try {
      if (p) await api('/api/playlists/' + encodeURIComponent(p.id), { method: 'PUT', json: { ...$state.snapshot(p), shuffle: on } });
      else await api('/api/playlists/all', { method: 'PUT', json: { shuffle: on } });
      toast(`${p ? p.name : 'All apps'}: shuffle ${on ? 'on' : 'off'}`);
      refresh();
    } catch (e) {
      toast(e.message, { bad: true });
    }
  }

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
    if (!await ask({ title: `Remove the schedule “${r.name}”?`, text: 'Its apps will stay in your library.', confirm: 'Remove', danger: true })) return;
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
      const to = severalBoards() ? boards.list.find((d) => d.id === messageTo) : null;
      await api('/api/message', { method: 'POST', json: { text, color: messageColour, device: to?.id ?? '' } });
      messageText = '';
      toast(to ? `Message sent to ${to.name}` : severalBoards() ? 'Message sent to all boards' : 'Message sent to the matrix');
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
        aria-label={cur && shown ? 'The matrix display, showing ' + shown.name : 'The matrix display'}
        style={status ? `--dim: ${dimFactor(status.schedule.brightness).toFixed(3)}` : null} />
    </div>
  </div>

  <div class="hero-foot">
    <div class="hero-now">
      <div class="now-row">
        <span class="kicker"><span class="sq"></span><span>{kicker}</span></span>
        {#if status}<span class="status" title="Current matrix brightness">{@html SUN}{brightText}</span>{/if}
      </div>
      {#key nowName}<h1 class="resolve">{nowName}</h1>{/key}
      {#if nowNote}<span class="muted path">{nowNote}</span>{/if}
      {#if auth?.enabled && status?.inRotation}
        <div class="actions">
          <button class="btn" class:busy={pausing} type="button" disabled={pausing || !cur} aria-pressed={!!status.paused}
            title={status.paused ? 'Let the matrix move on to the next app' : 'Stay on this app. It keeps updating, so a clock still tells the time'}
            onclick={togglePause}>{@html status.paused ? PLAY : PAUSE}<span class="label">{status.paused ? 'Play' : 'Pause'}</span></button>
          <button class="btn primary" class:busy={skipping} type="button" disabled={skipping} title={board ? `Move ${board.name} to the next app right now` : 'Move the matrix to the next app right now'} onclick={skip}>{@html icons.skip}<span class="label">Skip to next</span></button>
        </div>
      {/if}
    </div>
    <div class="hero-side">
      {#if admin && status.canSaveConfig}
        <form class="message" autocomplete="off" bind:this={messageForm} onsubmit={send}>
          <label for="message-text">{severalBoards() ? 'Send a message' : 'Send a message to the matrix'}</label>
          <div class="pill-field">
            <input class="input" id="message-text" maxlength="200" placeholder="Dinner’s ready!" required
              bind:value={messageText} bind:this={messageInput} style:color={messageColour}>
            <button class="btn primary" class:busy={sending} type="submit" disabled={sending}><span class="label">{sending ? 'Sending…' : 'Send'}</span></button>
          </div>
          {#if severalBoards()}
            <div class="row" style="align-items: center; gap: .6rem; flex-wrap: nowrap">
              <label for="message-to" class="muted" style="font-size: .8125rem; white-space: nowrap">Send to</label>
              <select class="input" id="message-to" style="height: 2.5rem" bind:value={messageTo}>
                <option value="">All boards</option>
                {#each boards.list as d (d.id)}<option value={d.id}>{d.name}{d.online ? '' : ' (offline)'}</option>{/each}
              </select>
            </div>
          {/if}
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

{#if status}
  <section class="section">
    <div class="section-head">
      <h2>Playlists</h2>
      <div class="note">
        <span>{playlistNote}</span>
        {#if admin}<button class="btn" type="button" onclick={() => editor.open(null)}>{@html icons.plus}<span class="label">New playlist</span></button>{/if}
      </div>
    </div>
    <div class="playlists">
      <article class="playlist" class:playing={allOn} aria-label={'All apps' + (allOn ? ', playing' : '')}>
        <div class="pl-head">
          <div class="pl-title">
            {#if allTag}<span class="tag">{allTag}</span>{/if}
            <h3>All apps</h3>
            <span class="muted">{allApps.length} app{allApps.length === 1 ? '' : 's'}</span>
          </div>
          {#if admin}
            <div class="actions">
              <button class="btn small ghost shuffle" type="button" aria-pressed={!!playlists.shuffleAll} title="Play in a random order"
                onclick={() => setShuffle(null, !playlists.shuffleAll)}>{@html SHUFFLE}<span class="label">Shuffle</span></button>
              {#if playlists.active}
                <button class="btn small primary" type="button" title="Play every app in the rotation" onclick={() => choosePlaylist('', '')}>Play</button>
              {/if}
              <a class="btn small ghost" href="/library">Library</a>
            </div>
          {:else if playlists.shuffleAll}
            <span class="muted shuffle-note">{@html SHUFFLE} Shuffled</span>
          {/if}
        </div>
        <div class="pl-apps">
          {#each allApps.slice(0, ALL_SHOWN) as a (a.id)}
            <figure class="pl-app" class:current={allOn && a.id === cur?.id}>
              <Thumb id={a.id} />
              <figcaption>{a.name}</figcaption>
            </figure>
          {/each}
          {#if allApps.length > ALL_SHOWN}
            <a class="pl-more" href="/library">+{allApps.length - ALL_SHOWN} more</a>
          {:else if !allApps.length}
            <span class="muted">No apps yet.{#if status.canInstall && auth?.enabled} <a href="/add">Add some</a>{/if}</span>
          {/if}
        </div>
      </article>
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
            {#if !admin && p.shuffle}<span class="muted shuffle-note">{@html SHUFFLE} Shuffled</span>{/if}
            {#if admin}
              <div class="actions">
                <button class="btn small ghost shuffle" type="button" aria-pressed={!!p.shuffle} title="Play in a random order"
                  onclick={() => setShuffle(p, !p.shuffle)}>{@html SHUFFLE}<span class="label">Shuffle</span></button>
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

{#if status}
  <section class="section">
    <a class="library-link" href="/library">
      <span class="stack" style="gap: .3rem">
        <h2>Library</h2>
        <span class="muted">{apps.length} app{apps.length === 1 ? '' : 's'} installed{apps.length - allApps.length ? ` · ${apps.length - allApps.length} out of rotation` : ''}</span>
      </span>
      <span class="btn">Open library{@html icons.back.replace('m15 18-6-6 6-6', 'm9 18 6-6-6-6')}</span>
    </a>
    {#if failed.length}
      <a class="notice" href="/library#failed" style="color: inherit; text-decoration: none">{failed.length} app{failed.length === 1 ? ' is' : 's are'} failing and paused. See why in the library.</a>
    {/if}
  </section>
{/if}

</main>

<Mark />

<PlaylistEditor bind:this={editor} {apps} {routines} brightness={status?.schedule.brightness ?? 30} onsaved={saved} ondeleted={refresh} />
