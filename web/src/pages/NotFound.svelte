<script>
  import { scenes } from '../lib/led.js';
  import Matrix from '../components/Matrix.svelte';

  $effect(() => { document.title = 'Not found · ByteBoard'; });
</script>

<main class="page tight login">
  <div class="display login-display">
    <div class="glow" aria-hidden="true"></div>
    <div class="bezel morph"><Matrix class="glowing" pixels={scenes.err()} role="img" aria-label="Error" /></div>
  </div>
  <div class="login-copy">
    <h1>Page not found</h1>
    <p class="lede">That page doesn’t exist.</p>
  </div>
  <a class="link" href="/">Back to overview</a>
</main>
