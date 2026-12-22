<script>
  // The library: every installed app, with search, and the apps that are
  // failing. Tiles are added a screenful at a time as the page is scrolled,
  // and each renders its preview only once it comes into view, so a large
  // library costs no more than the part being looked at.
  import { onMount, untrack } from 'svelte';
  import { api, icons, retryText } from '../lib/api.js';
  import { scenes } from '../lib/led.js';
  import { arrival, navigate } from '../lib/router.svelte.js';
  import { keepData, keepView, recall } from '../lib/library.js';
  import { setNav, loginURL, onSignOut } from '../lib/session.svelte.js';
  import { toast } from '../lib/toast.svelte.js';
  import { clearPreviews } from '../lib/previews.js';
  import Matrix from '../components/Matrix.svelte';
  import LibraryTile from '../components/LibraryTile.svelte';

  const ERR = scenes.err();
  const STEP = 36; // tiles added at a time
  const ROTATE_ON = '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M17 2l4 4-4 4"/><path d="M3 11V9a3 3 0 0 1 3-3h15"/><path d="M7 22l-4-4 4-4"/><path d="M21 13v2a3 3 0 0 1-3 3H3"/></svg>';
  const ROTATE_OFF = '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M17 2l4 4-4 4"/><path d="M3 11V9a3 3 0 0 1 3-3h15"/><path d="M7 22l-4-4 4-4"/><path d="M21 13v2a3 3 0 0 1-3 3H3"/><path d="M4 3l16 18"/></svg>';

  // Coming back to the library: start from how it was left.
  const { data, view } = arrival.back ? recall() : {};

  let status = $state(data?.status ?? null);
  let apps = $state(data?.apps ?? []);
  let failed = $state(data?.failed ?? []);
  let generation = $state(0); // bumped by a rescan, so tiles power up again
  let scanning = $state(false);
  let query = $state(view?.query ?? '');
  let show = $state(view?.show ?? 'all'); // all | on | off
  let limit = $state(view?.limit ?? STEP);
  let more = $state();

  const auth = $derived(status?.auth);
  const admin = $derived(!!auth?.authenticated);
  const cur = $derived(status?.current ?? null);
  const offCount = $derived(apps.filter((a) => a.off).length);

  const found = $derived.by(() => {
    const q = query.trim().toLowerCase();
    return apps.filter((a) => (show === 'all' || (show === 'off') === !!a.off)
      && (!q || a.name.toLowerCase().includes(q) || a.id.toLowerCase().includes(q)));
  });
  const shown = $derived(found.slice(0, limit));

  // A new search starts from the top again.
  let searched = untrack(() => query + show);
  $effect(() => {
    if (query + show === searched) return;
    searched = query + show;
    limit = STEP;
  });

  // Where the page is, for coming back to.
  let y = view?.y ?? 0;
  $effect(() => keepView({ query, show, limit, y }));
  const scrolled = () => { y = scrollY; keepView({ query, show, limit, y }); };

  // More tiles as the end of the list comes near.
  $effect(() => {
    if (!more) return;
    const io = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) limit += STEP;
    }, { rootMargin: '600px' });
    io.observe(more);
    return () => io.disconnect();
  });

  const label = (a) => (cur?.id === a.id ? 'Showing' : a.off ? 'Out of rotation' : a.id === status.next[0]?.id ? 'Up next' : '');

  async function refresh() {
    try {
      const [st, list, bad] = await Promise.all([api('/api/status'), api('/api/apps'), api('/api/apps/failed')]);
      status = st;
      apps = list;
      failed = bad;
      keepData({ status: st, apps: list, failed: bad });
      setNav(st.auth, st.canInstall);
    } catch { /* keep what is on the page; the next poll retries */ }
  }

  onMount(() => {
    document.title = 'Library · ByteBoard';
    if (y) scrollTo(0, y);
    addEventListener('scroll', scrolled, { passive: true });
    refresh();
    const timer = setInterval(() => { if (!document.hidden) refresh(); }, 5000);
    const off = onSignOut(() => { toast('Signed out'); refresh(); });
    return () => { clearInterval(timer); off(); removeEventListener('scroll', scrolled); };
  });

  const adminOrLogin = (fn) => (admin ? fn() : navigate(loginURL()));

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

  // In or out of the rotation, straight from the tile.
  async function setRotation(app, on) {
    app.off = !on; // show it at once
    try {
      await api('/api/apps/rotation?id=' + encodeURIComponent(app.id), { method: 'PUT', json: { on } });
      toast(on ? `${app.name} is back in rotation` : `${app.name} is out of rotation`);
      refresh();
    } catch (e) {
      app.off = on;
      toast(e.message, { bad: true });
    }
  }
</script>

<main class="page">

<section class="section">
  <div class="section-head">
    <div class="stack" style="gap: .35rem">
      <h1 class="library-title">Library</h1>
      {#if status}<span class="muted">{apps.length} app{apps.length === 1 ? '' : 's'}{offCount ? ` · ${offCount} out of rotation` : ''}{failed.length ? ` · ${failed.length} failing` : ''}</span>{/if}
    </div>
    <div class="actions">
      {#if auth?.enabled}
        <button class="btn ghost" class:busy={scanning} type="button" disabled={scanning} title="Check for new or changed apps and retry failed ones" onclick={rescan}>
          <span class:spin={scanning} style="display: inline-flex">{@html icons.rescan}</span><span class="label">{scanning ? 'Scanning…' : 'Rescan'}</span>
        </button>
      {/if}
      <a class="btn primary" href="/add" data-nav="install">{@html icons.plus}<span class="label">Add apps</span></a>
    </div>
  </div>

  {#if apps.length > 6}
    <div class="library-find">
      <input class="input" type="search" placeholder="Search your apps" aria-label="Search your apps" bind:value={query}>
      {#if offCount}
        <div class="seg" role="group" aria-label="Which apps to show">
          {#each [['all', 'All'], ['on', 'In rotation'], ['off', 'Out']] as [v, name] (v)}
            <button type="button" aria-pressed={show === v} onclick={() => { show = v; }}>{name}</button>
          {/each}
        </div>
      {/if}
    </div>
  {/if}

  <div class="grid">
    {#if status}
      {#key generation}
        {#each shown as app, n (app.id)}
          <div class="tile-wrap">
            <LibraryTile {app} n={n % STEP} current={cur?.id === app.id} resting={!!app.off && cur?.id !== app.id} label={label(app)} renderedAt={status.renderedAt} />
            {#if admin && status.canSaveConfig}
              <button class="tile-rotation" class:off={app.off} type="button" aria-pressed={!app.off}
                title={app.off ? `Put ${app.name} back in rotation` : `Take ${app.name} out of rotation`}
                aria-label={app.off ? `Put ${app.name} back in rotation` : `Take ${app.name} out of rotation`}
                onclick={() => setRotation(app, !!app.off)}>{@html app.off ? ROTATE_OFF : ROTATE_ON}</button>
            {/if}
          </div>
        {:else}
          <div class="empty">
            {#if apps.length}No apps match.
              <button class="link" type="button" onclick={() => { query = ''; show = 'all'; }}>Show them all</button>
            {:else}No apps in your library yet.
              {#if status.canInstall && auth.enabled}<a href="/add">Add apps</a>{:else if auth.enabled}Place .star files in star_modules and click Rescan.{:else}Place .star files in star_modules and restart the server.{/if}
            {/if}
          </div>
        {/each}
      {/key}
    {/if}
  </div>
  {#if shown.length < found.length}
    <div class="library-more" bind:this={more}>
      <button class="btn ghost" type="button" onclick={() => { limit += STEP; }}>Show more · {found.length - shown.length} to go</button>
    </div>
  {/if}
</section>

{#if failed.length}
  <section class="section" id="failed">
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
