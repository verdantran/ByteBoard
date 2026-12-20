<script>
  // The dashboard's own "are you sure?", in place of the browser's.
  import { asking, answered } from '../lib/ask.svelte.js';

  let dlg = $state();
  // The words stay while the dialog fades out, after the question is answered.
  let q = $state(null);

  $effect(() => {
    if (!asking.q || !dlg) return;
    q = asking.q;
    // A new question while one is up takes its place without reopening:
    // closing here would answer the new one when the close event arrives.
    if (dlg.open) return;
    dlg.returnValue = ''; // Escape leaves this empty, which is a no
    dlg.showModal();
  });
</script>

<dialog class="ask" aria-labelledby="ask-title" aria-describedby={q?.text ? 'ask-text' : undefined} bind:this={dlg}
  onclose={() => answered(dlg.returnValue === 'accept')}>
  <form method="dialog">
    <h2 id="ask-title">{q?.title}</h2>
    {#if q?.text}<p class="muted" id="ask-text">{q.text}</p>{/if}
    <div class="dialog-actions">
      <!-- svelte-ignore a11y_autofocus -->
      <button class="btn ghost" value="cancel" autofocus>{q?.cancel}</button>
      <button class="btn" class:primary={!q?.danger} class:danger={q?.danger} value="accept">{q?.confirm}</button>
    </div>
  </form>
</dialog>
