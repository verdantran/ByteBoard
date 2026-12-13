<script>
  // An app in a repository being browsed: a screenshot or preview, what it
  // does, and a tick to pick it. The app object is shared with the page, so
  // what a tile learns (description, traits, preview asked for) outlives it.
  import { api, icons } from '../lib/api.js';
  import { scenes } from '../lib/led.js';
  import { describe, inspect, repoPreview, traitBadges, traitIcons } from '../lib/repo.js';
  import { visible, replay } from '../lib/actions.js';
  import Matrix from './Matrix.svelte';

  let { app, listing, selected = false, auto = false, ontoggle, onpreview } = $props();

  const TESTING = scenes.testing(), ADDED = scenes.added(), FAILED = scenes.failed();
  const LOADING = scenes.loading(), NO_PREVIEW = scenes.noPreview(), BLANK = new Uint8ClampedArray(64 * 32 * 4);

  let el;
  let seen = $state(false);
  let image = $state(null);
  let pixels = $state(BLANK);
  let previewError = $state('');
  let shotFailed = $state(false);
  let pixelated = $state(false);

  const query = () => new URLSearchParams({ repo: listing.owner + '/' + listing.repo, commit: listing.commit, dir: app.dir });
  const m = $derived(app.manifest || {});
  const name = $derived(m.name || app.name);
  const text = $derived(m.desc || m.summary || '');
  const title = $derived([name, m.summary && m.summary !== text ? m.summary : '', text, m.author ? 'By ' + m.author : ''].filter(Boolean).join('\n'));
  const badges = $derived(app.traits ? traitBadges(app.traits) : []);
  const settled = $derived(app.state === 'added' || app.state === 'installed');
  const canPreview = $derived((app.state === 'idle' || app.state === 'installed') && !app.previewed);
  const shot = $derived(app.image && !app.previewed && !shotFailed && (app.state === 'idle' || app.state === 'installed'));
  // The app's folder on GitHub at the commit listed: what would be installed.
  const codeURL = $derived('https://github.com/' + [listing.owner, listing.repo, 'tree', listing.commit, ...app.dir.split('/')].map(encodeURIComponent).join('/'));
  // A screenshot the repository ships with the app: just an image, so showing
  // it runs none of the app's code. It's pinned to the same commit as the listing.
  const shotURL = $derived(app.image
    ? 'https://raw.githubusercontent.com/' + [listing.owner, listing.repo, listing.commit, ...app.image.split('/')].map(encodeURIComponent).join('/') : '');

  const sub = $derived(app.state === 'installed' ? 'Installed' : app.state === 'added' ? 'Added to library'
    : app.state === 'failed' ? app.error : m.author ? 'by ' + m.author : app.dir);

  // Descriptions come from the app's manifest.yaml and traits from reading
  // its code as text: neither runs anything.
  async function learn() {
    seen = true;
    if (app.manifest === undefined) {
      app.manifest = null;
      try { app.manifest = await describe(() => api('/api/sources/manifest?' + query())); } catch { app.manifest = {}; }
    }
    if (app.traits === undefined) {
      app.traits = null;
      try { app.traits = await inspect(() => api('/api/sources/traits?' + query())); } catch { app.traits = false; }
    }
  }

  // With "always run previews" on, a tile previews once it has been seen.
  $effect(() => {
    if (auto && seen && app.state === 'idle' && !app.previewed) app.previewed = true;
  });

  // What the little matrix shows.
  $effect(() => {
    const state = app.state;
    if (state === 'testing') { image = null; pixels = TESTING; return; }
    if (state === 'added') { image = null; pixels = ADDED; return; }
    if (state === 'failed') { image = null; pixels = FAILED; return; }
    if (!app.previewed) { image = null; pixels = BLANK; return; }
    image = null; pixels = LOADING;
    let live = true;
    repoPreview(listing, app.dir).then(
      (blob) => { if (live) { pixels = null; image = blob; } },
      (e) => { if (live) { pixels = NO_PREVIEW; previewError = e.message; } });
    return () => { live = false; };
  });

  function toggle() {
    replay(el, 'pop');
    ontoggle();
  }
</script>

<div class="tile repo-tile" {title} bind:this={el} use:visible={learn}
  style:border-color={settled ? 'rgba(143, 227, 200, .45)' : app.state === 'failed' ? 'rgba(255, 122, 144, .45)' : selected ? 'var(--accent)' : ''}
  style:box-shadow={selected ? '0 0 0 4px rgba(255, 184, 102, .14)' : ''}>
  <button class="tile-select" type="button" aria-pressed={selected} aria-label="Select {name}"
    disabled={settled || app.state === 'testing'} onclick={toggle}></button>
  <div class="tile-media">
    <Matrix fps={10} {image} {pixels}>
      {#if shot}
        <img class="tile-shot" src={shotURL} alt="Screenshot of {name}" loading="lazy" decoding="async" referrerpolicy="no-referrer"
          style:image-rendering={pixelated ? 'pixelated' : null}
          onload={(e) => { pixelated = e.currentTarget.naturalWidth <= 128; }} onerror={() => { shotFailed = true; }}>
        <span class="shot-badge">Screenshot</span>
      {/if}
      {#if app.state === 'testing'}<span class="scan"></span>{/if}
    </Matrix>
    {#if canPreview}
      <button class="btn small tile-preview" class:corner={shot} type="button" aria-label="Preview {name} (runs its code)" onclick={onpreview}>
        <span class="label">{shot ? 'Live preview' : 'Preview'}</span>
      </button>
    {/if}
    <span class="tile-check" class:on={selected} aria-hidden="true">{@html icons.check}</span>
  </div>
  <div class="tile-body">
    <div class="tile-head">
      <span class="tile-name">{name}</span>
      <a class="tile-code" href={codeURL} target="_blank" rel="noopener noreferrer" title="View code on GitHub" aria-label="View {name} code on GitHub">{@html icons.external}</a>
    </div>
    {#if text}<span class="tile-desc">{text}</span>{/if}
    <span class="tile-path" title={app.state === 'failed' ? app.error : previewError || null}
      style:color={app.state === 'failed' ? 'var(--bad)' : app.state === 'added' ? 'var(--ok)' : null}>{sub}</span>
    {#if badges.length}
      <!-- The badges sit above the select overlay for their tooltips, so a click on them still selects. -->
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <span class="traits" onclick={toggle}>
        {#each badges as b (b.label)}
          <span class="trait" class:warn={b.warn} title={b.title} aria-label="{b.label}: {b.title}">{@html traitIcons[b.icon]}{b.label}</span>
        {/each}
      </span>
    {/if}
  </div>
</div>
