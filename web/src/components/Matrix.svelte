<script>
  // A 64x32 LED matrix. Give it an image (a WebP from the API) or pixels (a
  // scene), or bind `matrix` to drive it directly (transitions, flashes).
  import { onMount } from 'svelte';
  import { Matrix } from '../lib/led.js';

  let { fps = 20, image = null, pixels = null, matrix = $bindable(null), class: cls = '', children, ...rest } = $props();
  let el;
  let m = $state(null);

  onMount(() => {
    m = new Matrix(el, { fps });
    matrix = m;
    return () => { m.destroy(); matrix = null; };
  });

  $effect(() => {
    if (!m) return;
    if (image) m.setImage(image).catch(() => {});
    else if (pixels) m.setPixels(pixels);
  });
</script>

<div class="matrix {cls}" bind:this={el} {...rest}>{@render children?.()}</div>
