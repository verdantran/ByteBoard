<script>
  import { toasts } from '../lib/toast.svelte.js';
</script>

<div class="toasts" role="status" aria-live="polite">
  {#each toasts as t (t.id)}
    <div class="toast" class:bad={t.bad} class:out={t.out}>
      {#if t.link}<span>{t.message} <a href={t.link.href}>{t.link.text}</a></span>{:else}{t.message}{/if}
    </div>
  {/each}
</div>
