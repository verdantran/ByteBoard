<script>
  // An app in the library: its preview, its name and where it came from, and
  // a badge when it is on the matrix, up next or sitting out.
  import { api } from '../lib/api.js';
  import { scenes } from '../lib/led.js';
  import { previewBlob } from '../lib/previews.js';
  import { visible } from '../lib/actions.js';
  import Matrix from './Matrix.svelte';

  let { app, n = 0, current = false, resting = false, label = '', renderedAt = null } = $props();
  let matrix = $state(null);
  let loaded = false;
  let shownAt = null;

  // Where an app came from, in words: "Local", "owner/repo" or "Uploaded".
  const source = $derived(app.source === 'github' ? app.id.split('/').slice(1, 3).join('/')
    : { local: 'Local', upload: 'Uploaded' }[app.source] || app.source);

  async function load() {
    try {
      await matrix.setImage(await previewBlob(app.id));
    } catch {
      matrix?.setPixels(scenes.err());
    }
    loaded = true;
  }

  // Keep the "Showing" tile in step with the big matrix.
  $effect(() => {
    if (!current || !renderedAt || renderedAt === shownAt) return;
    shownAt = renderedAt;
    if (loaded) api('/api/apps/current').then((b) => b && matrix?.setImage(b)).catch(() => {});
  });

  // Opening an app: this tile's matrix, not the big one, becomes the app page's.
  function open() {
    const hero = document.querySelector('.hero-display .bezel');
    if (hero) hero.style.viewTransitionName = 'none';
    matrix.el.style.viewTransitionName = 'matrix';
  }
</script>

<a class="tile" class:current class:resting href={'/app?id=' + encodeURIComponent(app.id)} title={app.id}
  style:animation-delay="{Math.min(n, 12) * 60}ms" onclick={open} use:visible={load}>
  <Matrix fps={10} bind:matrix />
  <div class="tile-meta">
    <span><span class="tile-name">{app.name}</span><span class="tile-sub">{source}</span></span>
    <span class="tile-label" class:next={label === 'Up next'}>{label}</span>
  </div>
</a>
