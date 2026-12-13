<script>
  // The matrix in the pairing dialog: hex digits churn until `connected`
  // turns true, then settle into the certificate's fingerprint and a padlock
  // (see lib/pairing.js). With reduced motion it shows two still pictures.
  import Matrix from './Matrix.svelte';
  import { scenes } from '../lib/led.js';
  import { PairingAnimation, pairedScene } from '../lib/pairing.js';

  let { fingerprint = '', connected = false, name = 'the matrix' } = $props();
  let matrix = $state(null);

  const still = matchMedia('(prefers-reduced-motion: reduce)');

  $effect(() => {
    if (!matrix) return;
    if (still.matches) {
      matrix.setPixels(connected ? pairedScene() : scenes.waiting(), { animate: false });
      return;
    }
    const m = matrix;
    const anim = new PairingAnimation(fingerprint);
    const timer = setInterval(() => {
      const now = performance.now();
      if (connected) anim.lock(now);
      m.setPixels(anim.frame(now), { animate: false });
      if (anim.done(now)) clearInterval(timer);
    }, 66);
    return () => clearInterval(timer);
  });
</script>

<div class="bezel">
  <Matrix class="glowing" bind:matrix role="img"
    aria-label={connected ? `${name} is paired` : `Waiting for ${name} to connect`} />
</div>
