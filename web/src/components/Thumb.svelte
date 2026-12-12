<script>
  // A small matrix playing an app from the library.
  import { scenes } from '../lib/led.js';
  import { previewBlob } from '../lib/previews.js';
  import { visible } from '../lib/actions.js';
  import Matrix from './Matrix.svelte';

  let { id, known = true } = $props();
  let matrix = $state(null);
  let image = $state(null);
  let failed = $state(false);
  const ERR = scenes.err();

  // Render only once it scrolls into view.
  $effect(() => {
    if (!matrix) return;
    const seen = visible(matrix.el, load);
    return () => seen.destroy();
  });

  function load() {
    if (!known) return;
    previewBlob(id).then((blob) => { image = blob; }, () => { failed = true; });
  }
</script>

<Matrix fps={10} bind:matrix {image} pixels={!known || failed ? ERR : null} />
