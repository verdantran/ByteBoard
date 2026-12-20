<script>
  // Adding apps: browse a GitHub repository and pick from it, or upload a file.
  import { onMount } from 'svelte';
  import { SvelteSet } from 'svelte/reactivity';
  import { api } from '../lib/api.js';
  import { forgetPreview } from '../lib/repo.js';
  import { navigate } from '../lib/router.svelte.js';
  import { setNav, loginURL } from '../lib/session.svelte.js';
  import { toast } from '../lib/toast.svelte.js';
  import { replay } from '../lib/actions.js';
  import RepoTile from '../components/RepoTile.svelte';

  const PAGE = 24;
  // Previewing runs the app's code on the server, so it only happens when asked:
  // per tile, or for every tile once someone accepts the risks (stored per browser).
  const AUTO_KEY = 'byteboard.autoPreview';
  const WARNED_KEY = 'byteboard.previewWarned';
  const WARNING = '<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3 2 20h20z"/><path d="M12 10v4"/><path d="M12 17h.01"/></svg>';

  let ready = $state(false);
  let canInstall = $state(true);

  let repo = $state('');
  let ref = $state('main');
  let fetching = $state(false);
  let sources = $state([]);
  let uploads = $state(0);
  let savedRepos = $state([]);
  let updating = $state('');

  let listing = $state.raw(null); // the last browse result: owner, repo, ref, commit
  let apps = $state([]);          // its apps, with what the tiles learn about them
  let catalog = $state.raw(null); // categories and descriptions for every app in it
  let catalogFailed = $state(false);
  let category = $state('all');
  let search = $state('');
  let shown = $state(PAGE);
  const selected = new SvelteSet();
  let installing = $state(false);

  let auto = $state(localStorage.getItem(AUTO_KEY) === 'on');
  let riskDlg, previewDlg;
  let pending = null; // the app waiting on the "previewing runs the app" dialog

  let drop = $state();
  let uploading = $state('');
  let over = $state(false);

  const q = $derived(search.trim().toLowerCase());
  const matches = $derived(apps.filter((a) => {
    if (category !== 'all' && a.category !== category) return false;
    if (!q) return true;
    const m = a.manifest || {};
    return [a.name, a.dir, m.name, m.summary, m.desc, m.author].some((x) => x && x.toLowerCase().includes(q));
  }));
  const counts = $derived.by(() => {
    const c = new Map();
    for (const a of apps) c.set(a.category, (c.get(a.category) || 0) + 1);
    return c;
  });
  const cats = $derived(!catalog ? [] : catalog.categories.filter((c) => counts.get(c.id))
    .sort((x, y) => (x.id === 'other') - (y.id === 'other') || counts.get(y.id) - counts.get(x.id)));
  const inCat = $derived(category !== 'all' ? ` in ${catalog?.categories.find((c) => c.id === category)?.label || category}` : '');
  const n = $derived(selected.size);

  onMount(() => {
    document.title = 'Add apps · ByteBoard';
    (async () => {
      const s = await api('/api/status');
      setNav(s.auth, s.canInstall);
      if (!s.auth.enabled || !s.auth.authenticated) {
        navigate(s.auth.enabled ? loginURL() : '/', { replace: true });
        return;
      }
      canInstall = s.canInstall;
      ready = true;
      if (canInstall) await loadSources(true);
    })().catch((e) => { ready = true; toast(e.message, { bad: true }); });
  });

  async function loadSources(prefill = false) {
    const res = await api('/api/sources');
    sources = res.sources;
    uploads = res.uploads;
    savedRepos = res.saved;
    const last = res.saved[0] || res.sources[0];
    if (prefill && last && !repo) {
      repo = 'https://github.com/' + last.owner + '/' + last.repo;
      ref = last.ref || 'main';
    }
  }

  async function update(src) {
    const name = src.owner + '/' + src.repo;
    updating = name;
    try {
      const res = await api('/api/sources/update', { method: 'POST', json: { repo: name } });
      if (!res.changed) toast(`${name} is already up to date`);
      else {
        const bad = res.results.filter((r) => !r.ok);
        toast(`Updated to ${res.commit.slice(0, 7)}` + (bad.length ? ` · ${bad.length} failed and kept ${bad.length === 1 ? 'its' : 'their'} previous version` : ''), { bad: bad.length > 0 });
      }
      await loadSources();
    } catch (e) {
      toast(e.message, { bad: true });
    } finally {
      updating = '';
    }
  }

  // Repositories fetched before, most recent first: one click to browse again.
  function openSaved(r) {
    repo = 'https://github.com/' + r.owner + '/' + r.repo;
    ref = r.ref || 'main';
    browse();
  }

  async function forget(r) {
    const name = r.owner + '/' + r.repo;
    try {
      await api('/api/sources/saved?repo=' + encodeURIComponent(name), { method: 'DELETE' });
      savedRepos = savedRepos.filter((x) => x !== r);
      toast(`Removed ${name} from saved`);
    } catch (e) {
      toast(e.message, { bad: true });
    }
  }

  // --- browsing

  async function browse(e) {
    e?.preventDefault();
    fetching = true;
    try {
      const res = await api('/api/sources/browse', { method: 'POST', json: { repo, ref: ref || 'main' } });
      listing = res;
      apps = res.apps.map((a) => ({ ...a, state: a.installed ? 'installed' : 'idle', previewed: false, error: '' }));
      selected.clear();
      shown = PAGE;
      catalog = null;
      catalogFailed = false;
      category = 'all';
      loadCatalog(res);
      loadSources().catch(() => {});
    } catch (err) {
      toast(err.message, { bad: true, ms: 6000 });
    } finally {
      fetching = false;
    }
  }

  // The catalog has every app's manifest text and a guessed category, so the
  // whole repository can be filtered and searched, not just the tiles on show.
  async function loadCatalog(forListing) {
    const query = new URLSearchParams({ repo: forListing.owner + '/' + forListing.repo, commit: forListing.commit });
    let c;
    try {
      c = await api('/api/sources/catalog?' + query);
    } catch {
      if (listing === forListing) catalogFailed = true; // search still works
      return;
    }
    if (listing !== forListing) return; // another repository was fetched meanwhile
    for (const a of apps) {
      const e = c.apps[a.dir];
      if (!e) continue;
      a.category = e.category;
      if (!a.manifest) a.manifest = e;
    }
    catalog = c;
  }

  function pick(id) {
    category = category === id && id !== 'all' ? 'all' : id;
    shown = PAGE;
  }

  function toggle(a) {
    if (selected.has(a.dir)) selected.delete(a.dir); else selected.add(a.dir);
  }

  // --- previews

  // The first live preview in a browser explains that it runs the app's code.
  function preview(a) {
    if (localStorage.getItem(WARNED_KEY) || auto) { a.previewed = true; return; }
    pending = a;
    previewDlg.returnValue = '';
    previewDlg.showModal();
  }

  function previewAnswered() {
    if (previewDlg.returnValue === 'accept' && pending) {
      localStorage.setItem(WARNED_KEY, '1');
      pending.previewed = true;
    }
    pending = null;
  }

  function autoChanged(e) {
    if (!e.currentTarget.checked) {
      localStorage.removeItem(AUTO_KEY);
      auto = false;
      toast('Previews will only run when you click Preview');
      return;
    }
    e.currentTarget.checked = false; // only on once the risks are accepted
    riskDlg.returnValue = '';
    riskDlg.showModal();
  }

  function riskAnswered() {
    if (riskDlg.returnValue !== 'accept') return;
    localStorage.setItem(AUTO_KEY, 'on');
    auto = true;
    toast('Auto-previews turned on for this browser');
  }

  // --- installing

  async function install() {
    const dirs = [...selected];
    if (!dirs.length) return;
    const byDir = new Map(apps.map((a) => [a.dir, a]));
    installing = true;
    for (const d of dirs) byDir.get(d).state = 'testing';
    try {
      const res = await api('/api/sources/install', {
        method: 'POST',
        json: { repo: listing.owner + '/' + listing.repo, ref: listing.ref, commit: listing.commit, apps: dirs },
      });
      let ok = 0;
      for (const r of res.results) {
        selected.delete(r.dir);
        if (r.ok) ok++;
        const a = byDir.get(r.dir);
        if (!a) continue;
        a.state = r.ok ? 'added' : 'failed';
        a.error = r.ok ? '' : r.error;
        a.installed = r.ok;
      }
      const failed = res.results.length - ok;
      toast(ok ? `Added ${ok} app${ok === 1 ? '' : 's'}` + (failed ? ` · ${failed} failed to render` : '') : `${failed} app${failed === 1 ? '' : 's'} failed to render`, { bad: failed > 0 && ok === 0 });
      await loadSources();
    } catch (e) {
      toast(e.message, { bad: true, ms: 6000 });
      for (const d of dirs) {
        const a = byDir.get(d);
        forgetPreview(listing, d);
        a.previewed = false;
        a.state = 'idle';
      }
    } finally {
      installing = false;
    }
  }

  // --- uploads

  async function upload(files) {
    const star = files.find((f) => f.name.toLowerCase().endsWith('.star'));
    const config = files.find((f) => f.name.toLowerCase().endsWith('.json'));
    if (!star) { toast('Choose a .star file', { bad: true }); replay(drop, 'shake'); return; }
    const form = new FormData();
    form.append('star', star);
    if (config) form.append('config', config);
    uploading = star.name;
    try {
      const res = await api('/api/uploads', { method: 'POST', body: form });
      toast(`Added ${res.name} ·`, { link: { href: '/app?id=' + encodeURIComponent(res.id), text: 'Open app' } });
      replay(drop, 'pop');
      await loadSources();
    } catch (e) {
      toast(e.message, { bad: true, ms: 7000 });
      replay(drop, 'shake');
    } finally {
      uploading = '';
    }
  }
</script>

{#if ready}
<main class="page tight">

<div class="page-head">
  <div>
    <h1>Add apps</h1>
    <p class="lede">Browse a GitHub repository or upload a .star file. Apps are test-rendered before being added to your library.</p>
  </div>
</div>

{#if !canInstall}
  <div class="notice">
    {@html WARNING}
    <span>Adding apps requires a writable data folder on the server. Mount a volume at <span class="mono">/data</span> (or set <span class="mono">DATA_DIR</span>) and restart.</span>
  </div>
{:else}
<section class="split">
  <div class="main card">
    <h2>From GitHub</h2>

    <form class="row" onsubmit={browse}>
      <div class="field grow">
        <label for="repo">Repository</label>
        <input class="input mono" id="repo" placeholder="https://github.com/owner/repo" required autocomplete="off" spellcheck="false" bind:value={repo}>
      </div>
      <div class="field" style="flex: 1 1 7.5rem">
        <label for="ref">Branch or tag</label>
        <input class="input mono" id="ref" required autocomplete="off" spellcheck="false" bind:value={ref}>
      </div>
      <button class="btn" class:busy={fetching} type="submit" disabled={fetching}><span class="label">{fetching ? 'Loading…' : 'Browse'}</span></button>
    </form>

    {#if savedRepos.length}
      <div class="saved">
        <span class="faint" style="font-size: .8125rem">Saved</span>
        <div class="saved-list">
          {#each savedRepos as r (r.owner + '/' + r.repo)}
            {@const name = r.owner + '/' + r.repo}
            <span class="saved-chip">
              <button class="saved-open" type="button" title="Browse {name} at {r.ref}" onclick={() => openSaved(r)}>
                <span class="mono">{name}</span>{#if r.ref && r.ref !== 'main'}<span class="faint"> · {r.ref}</span>{/if}
              </button>
              <button class="saved-forget" type="button" aria-label="Remove {name} from saved" title="Remove from saved" onclick={() => forget(r)}>×</button>
            </span>
          {/each}
        </div>
      </div>
    {/if}

    {#if listing}
      <div class="stack">
        <div style="display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .75rem; padding-top: 1.25rem; border-top: 1px solid var(--line)">
          <span class="muted" style="font-size: .875rem">
            <span style="color: var(--text); font-weight: 500">{apps.length} app{apps.length === 1 ? '' : 's'}</span> in {listing.owner}/{listing.repo}
            (<span class="mono">{listing.commit.slice(0, 7)}</span>){listing.truncated ? ' · list truncated by GitHub' : ''}
          </span>
          <label class="switch" title="Automatically run app code on this server to show live previews">
            <input type="checkbox" role="switch" checked={auto} onchange={autoChanged}>
            Auto-run previews
          </label>
          <div style="position: relative; flex: 0 1 17.5rem; color: var(--text-3)">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true" style="position: absolute; left: .85rem; top: .875rem"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>
            <input class="input" type="search" aria-label="Search apps" placeholder="Search apps" style="padding-left: 2.4rem; font-size: .875rem; border-radius: 99px"
              bind:value={search} oninput={() => { shown = PAGE; }}>
          </div>
        </div>
        <div class="cats" role="group" aria-label="Filter by category" aria-live="polite">
          {#if catalog}
            <button class="cat arrive" type="button" aria-pressed={category === 'all'} onclick={() => pick('all')}>All<span class="cat-n">{apps.length}</span></button>
            {#each cats as c, i (c.id)}
              <button class="cat arrive" type="button" aria-pressed={category === c.id} style:animation-delay="{Math.min(i + 1, 14) * 25}ms" onclick={() => pick(c.id)}>
                {c.label}<span class="cat-n">{counts.get(c.id)}</span>
              </button>
            {/each}
            <span class="cats-note" title="Categories are guessed from each app’s name and description.">Auto-categorised</span>
          {:else if !catalogFailed}
            <span class="cats-loading">Loading categories…</span>
          {/if}
        </div>
        <div class="grid dense">
          {#each matches.slice(0, shown) as a (listing.commit + a.dir)}
            <RepoTile app={a} {listing} {auto} selected={selected.has(a.dir)} ontoggle={() => toggle(a)} onpreview={() => preview(a)} />
          {:else}
            <div class="empty" style="grid-column: 1 / -1">{search.trim() ? `No apps match “${search.trim()}”${inCat}.` : inCat ? `No apps${inCat}.` : 'No apps found in this repository.'}</div>
          {/each}
        </div>
        {#if matches.length > shown}
          <button class="btn ghost" type="button" onclick={() => { shown += PAGE; }}>Show more ({matches.length - shown} remaining)</button>
        {/if}
        <div style="display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .75rem; padding-top: 1.25rem; border-top: 1px solid var(--line)">
          <span class="muted" style="font-size: .875rem">{n} selected · showing {Math.min(shown, matches.length)} of {matches.length}</span>
          <button class="btn primary" class:busy={installing} type="button" disabled={installing || n === 0} style="min-width: 10.5rem" onclick={install}>
            {#if installing}<span class="fill"></span>{/if}
            <span class="label">{installing ? `Testing ${n} app${n === 1 ? '' : 's'}…` : n ? `Add ${n} app${n === 1 ? '' : 's'}` : 'Add apps'}</span>
          </button>
        </div>
      </div>
    {/if}
  </div>

  <div class="side">
    <div class="card tight">
      <h3>Upload a file</h3>
      <label class="drop" class:over class:busy={!!uploading} for="file" bind:this={drop}
        ondragover={(e) => { e.preventDefault(); over = true; }} ondragleave={() => { over = false; }}
        ondrop={(e) => { e.preventDefault(); over = false; upload([...e.dataTransfer.files]); }}>
        <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 15V4"/><path d="m7 9 5-5 5 5"/><path d="M5 15v4h14v-4"/></svg>
        <span style="font-size: .875rem; font-weight: 500">{uploading ? `Testing ${uploading}…` : 'Drop a .star file here, or browse'}</span>
        <span class="faint" style="font-size: .75rem">Optional config.json · max 256 KB each</span>
        <input id="file" type="file" accept=".star,.json" multiple class="sr-only"
          onchange={(e) => { upload([...e.currentTarget.files]); e.currentTarget.value = ''; }}>
      </label>
      <span class="hint">Uploaded files are stored on the server and added straight to your library.</span>
    </div>

    <div class="card tight">
      <h3>Installed sources</h3>
      <div class="stack" style="gap: .9rem">
        {#each sources as src (src.owner + '/' + src.repo)}
          {@const name = src.owner + '/' + src.repo}
          <div style="display: flex; align-items: center; justify-content: space-between; gap: 12px; padding-bottom: 14px; border-bottom: 1px solid var(--line)">
            <span style="display: flex; flex-direction: column; gap: 2px; min-width: 0">
              <span class="mono" style="font-size: 14px">{name}</span>
              <span class="faint" style="font-size: 12px">{src.ref} · {src.commit.slice(0, 7)} · {src.apps.length} app{src.apps.length === 1 ? '' : 's'}</span>
            </span>
            <button class="btn small ghost" class:busy={updating === name} type="button" disabled={updating === name} title="Update installed apps from this repository" onclick={() => update(src)}>
              <span class="label">{updating === name ? 'Updating…' : 'Update'}</span>
            </button>
          </div>
        {:else}
          <span class="faint" style="font-size: 13px">No apps installed from GitHub yet.</span>
        {/each}
        <span style="display: flex; flex-direction: column; gap: 2px">
          <span style="font-size: 14px">Uploaded files</span>
          <span class="faint" style="font-size: 12px">{uploads} app{uploads === 1 ? '' : 's'}</span>
        </span>
      </div>
    </div>

    <div class="notice">
      {@html WARNING}
      <span>Apps run on your server and can access the internet and your local network. Only add apps you trust.</span>
    </div>
  </div>
</section>
{/if}

</main>
{/if}

<dialog aria-labelledby="risk-title" bind:this={riskDlg} onclose={riskAnswered}>
  <form method="dialog">
    <h2 id="risk-title">Run previews automatically?</h2>
    <p class="muted">Live previews run each app’s code on your server. Turning this on downloads and runs every app you scroll past, including apps you haven’t reviewed or chosen.</p>
    <ul>
      <li>Apps can <b>connect to the internet and your local network</b>.</li>
      <li>A slow or broken app can <b>tie up the server</b> for up to 30 seconds.</li>
      <li>This applies to <b>every repository you browse</b>, so only turn it on if you trust them.</li>
    </ul>
    <p class="hint">Saved in this browser only. You can turn it off at any time.</p>
    <div class="dialog-actions">
      <!-- svelte-ignore a11y_autofocus -->
      <button class="btn ghost" value="cancel" autofocus>Keep off</button>
      <button class="btn primary" value="accept">Turn on auto-previews</button>
    </div>
  </form>
</dialog>

<dialog aria-labelledby="preview-title" bind:this={previewDlg} onclose={previewAnswered}>
  <form method="dialog">
    <h2 id="preview-title">Run live preview?</h2>
    <p class="muted">Live previews download and run this app’s code on your server. Because apps can access the internet and your local network, only preview apps from sources you trust.</p>
    <p class="hint">You’ll only be asked once in this browser. Screenshots and descriptions never run any code.</p>
    <div class="dialog-actions">
      <!-- svelte-ignore a11y_autofocus -->
      <button class="btn ghost" value="cancel" autofocus>Cancel</button>
      <button class="btn primary" value="accept">Run preview</button>
    </div>
  </form>
</dialog>
