<script>
  // Making or changing a playlist: its name, the apps picked from the
  // library, and (folded away until wanted) when it plays on a schedule.
  //
  // A playlist's schedule is stored as a routine that plays it (/api/routines).
  import { SvelteSet } from 'svelte/reactivity';
  import { api } from '../lib/api.js';
  import { DAYS, whenText } from '../lib/schedule.js';
  import { replay } from '../lib/actions.js';
  import { toast } from '../lib/toast.svelte.js';
  import { ask } from '../lib/ask.svelte.js';
  import Thumb from './Thumb.svelte';

  let { apps, routines, brightness = 30, onsaved, ondeleted } = $props();

  let dlg, form, nameInput;
  let editing = $state(null);
  let shown = $state(false); // the tiles are only built while the dialog is open
  let name = $state('');
  let shuffle = $state(false);
  let search = $state('');
  let error = $state('');
  let saving = $state(false);
  let schedOpen = $state(false);
  const picks = new SvelteSet();
  const days = new SvelteSet();
  let sched = $state({ on: false, start: '07:00', end: '09:00', hide: false, useBrightness: false, brightness: 30 });

  const scheduleOf = (p) => routines.find((r) => r.playlist === p.id) || null;

  // The library, plus anything picked that has since been removed from it.
  const library = $derived.by(() => {
    const list = apps.map((a) => ({ id: a.id, name: a.name, known: true }));
    for (const id of editing?.apps ?? []) if (!list.some((a) => a.id === id)) list.push({ id, name: 'Removed app', known: false });
    return list;
  });
  const q = $derived(search.trim().toLowerCase());
  const matching = $derived(library.filter((a) => !q || a.name.toLowerCase().includes(q)));
  const summary = $derived(sched.on && days.size && sched.start && sched.end
    ? whenText({ days: [...days], start: sched.start, end: sched.end }) : sched.on ? 'On' : 'Off');
  const overnight = $derived(!!(sched.start && sched.end && sched.start > sched.end));

  export function open(p) {
    editing = p;
    name = p?.name ?? '';
    shuffle = !!p?.shuffle;
    search = '';
    error = '';
    picks.clear();
    for (const id of p?.apps ?? []) picks.add(id);
    const r = p ? scheduleOf(p) : null;
    days.clear();
    for (const d of r?.days ?? [1, 2, 3, 4, 5]) days.add(d);
    sched = {
      on: !!r?.enabled, start: r?.start ?? '07:00', end: r?.end ?? '09:00', hide: r?.hideOutside ?? false,
      useBrightness: r?.brightness != null, brightness: r?.brightness ?? brightness,
    };
    schedOpen = false;
    shown = true;
    dlg.showModal();
    nameInput.focus();
  }

  export const isOpen = () => shown;

  function toggle(set, v) {
    if (set.has(v)) set.delete(v); else set.add(v);
    error = '';
  }

  function setDays(list) {
    days.clear();
    for (const d of list) days.add(d);
    error = '';
  }

  async function save(e) {
    e.preventDefault();
    const body = { name: name.trim(), apps: [...picks], shuffle };
    const schedProblem = !sched.on ? '' : !days.size ? 'Choose at least one day for the schedule.'
      : !sched.start || !sched.end ? 'Set a start and end time for the schedule.' : '';
    const problem = !body.name ? 'Enter a playlist name.' : !body.apps.length ? 'Select at least one app.' : schedProblem;
    if (problem) {
      if (problem === schedProblem) schedOpen = true;
      error = problem;
      replay(form, 'shake');
      return;
    }
    saving = true;
    try {
      const saved = editing
        ? await api('/api/playlists/' + encodeURIComponent(editing.id), { method: 'PUT', json: body })
        : await api('/api/playlists', { method: 'POST', json: body });
      // Its schedule is a routine that plays it and carries its name. One that
      // was never set up and isn't wanted is left alone.
      const [first, ...rest] = routines.filter((x) => x.playlist === saved.id);
      const json = {
        name: saved.name, playlist: saved.id, apps: [], enabled: sched.on, days: [...days], start: sched.start, end: sched.end,
        hideOutside: sched.hide, brightness: sched.useBrightness ? Number(sched.brightness) : undefined,
      };
      if (first) await api('/api/routines/' + encodeURIComponent(first.id), { method: 'PUT', json });
      else if (sched.on) await api('/api/routines', { method: 'POST', json });
      for (const r of rest.filter((x) => x.name !== saved.name)) {
        await api('/api/routines/' + encodeURIComponent(r.id), { method: 'PUT', json: { ...r, name: saved.name } }).catch(() => {});
      }
      const created = !editing;
      dlg.close();
      toast(created ? `Created ${saved.name}` : `Saved ${saved.name}`);
      onsaved?.(saved, created);
    } catch (err) {
      error = err.message;
    } finally {
      saving = false;
    }
  }

  async function remove() {
    const p = editing;
    if (!p || !await ask({ title: `Delete “${p.name}”${scheduleOf(p) ? ' and its schedule' : ''}?`, text: 'Its apps will stay in your library.', confirm: 'Delete', danger: true })) return;
    try {
      // The server keeps a playlist that still has a schedule, so those go first.
      for (const r of routines.filter((x) => x.playlist === p.id)) await api('/api/routines/' + encodeURIComponent(r.id), { method: 'DELETE' });
      await api('/api/playlists/' + encodeURIComponent(p.id), { method: 'DELETE' });
      dlg.close();
      toast(`Deleted ${p.name}`);
      ondeleted?.(p);
    } catch (err) {
      error = err.message;
    }
  }
</script>

<dialog aria-labelledby="pl-title" class="wide-dialog" bind:this={dlg} onclose={() => { shown = false; }}>
  <form method="dialog" novalidate bind:this={form} onsubmit={save}>
    <h2 id="pl-title">{editing ? `Edit ${editing.name}` : 'New playlist'}</h2>
    <div class="field">
      <label for="pl-name">Name</label>
      <input class="input" id="pl-name" maxlength="60" placeholder="e.g. Morning" required autocomplete="off"
        bind:value={name} bind:this={nameInput} oninput={() => { error = ''; }}>
    </div>
    <fieldset class="field">
      <legend>Choose apps <span class="field-id">{picks.size} selected</span></legend>
      <input class="input" type="search" id="pl-search" placeholder="Filter apps" aria-label="Filter apps" autocomplete="off"
        bind:value={search} onkeydown={(e) => { if (e.key === 'Enter') e.preventDefault(); }}>
      <div class="lib-picks">
        {#if shown}
          {#each library as a (a.id)}
            <button class="pick-tile" type="button" aria-pressed={picks.has(a.id)} title={a.id}
              hidden={!!q && !a.name.toLowerCase().includes(q)} onclick={() => toggle(picks, a.id)}>
              <Thumb id={a.id} known={a.known} />
              <span class="pick-name"><span class="pick-box" aria-hidden="true"></span><span>{a.name}</span></span>
            </button>
          {:else}
            <span class="hint">Your library is empty. Add some apps first.</span>
          {/each}
        {/if}
      </div>
      {#if q && !matching.length}<span class="hint">No matching apps.</span>{/if}
    </fieldset>

    <label class="check">
      <span class="stack" style="gap: 2px">Shuffle<span class="hint" style="font-weight: 400">Plays these apps in a random order, each once before any repeats.</span></span>
      <input type="checkbox" bind:checked={shuffle}>
    </label>

    <details class="accordion" bind:open={schedOpen}>
      <summary><span>Schedule</span><span class="acc-value">{summary}</span></summary>
      <div class="acc-body">
        <label class="check">
          <span class="stack" style="gap: 2px">Play on a schedule<span class="hint" style="font-weight: 400">Automatically switches to this playlist during these times, then returns to what was playing before.</span></span>
          <span class="switch"><input type="checkbox" role="switch" bind:checked={sched.on} onchange={() => { error = ''; }}></span>
        </label>
        <div class="stack dims" style="gap: 1.5rem" inert={!sched.on}>
          <fieldset class="field">
            <legend>Days</legend>
            <div class="days">
              {#each DAYS as [d, n] (d)}
                <button type="button" aria-pressed={days.has(d)} aria-label={n} onclick={() => toggle(days, d)}>{n.slice(0, 2)}</button>
              {/each}
            </div>
            <div class="presets">
              <button type="button" class="link" onclick={() => setDays([1, 2, 3, 4, 5])}>Weekdays</button>
              <button type="button" class="link" onclick={() => setDays([0, 6])}>Weekends</button>
              <button type="button" class="link" onclick={() => setDays([0, 1, 2, 3, 4, 5, 6])}>Every day</button>
            </div>
          </fieldset>
          <div class="row">
            <div class="field grow" style="flex-basis: 7.5rem"><label for="sc-start">From</label><input class="input" id="sc-start" type="time" required bind:value={sched.start}></div>
            <div class="field grow" style="flex-basis: 7.5rem"><label for="sc-end">Until</label><input class="input" id="sc-end" type="time" required bind:value={sched.end}></div>
          </div>
          <div class="reveal" class:open={overnight}><span class="hint">Runs past midnight and ends the next day.</span></div>
          <label class="check"><span class="stack" style="gap: 2px">Only play during this schedule<span class="hint" style="font-weight: 400">Hides these apps from normal rotation the rest of the time.</span></span><input type="checkbox" bind:checked={sched.hide}></label>
          <label class="check"><span class="stack" style="gap: 2px">Custom brightness<span class="hint" style="font-weight: 400">Overrides normal brightness and quiet hours while this schedule runs.</span></span><input type="checkbox" bind:checked={sched.useBrightness}></label>
          <div class="reveal" class:open={sched.useBrightness}>
            <div class="field">
              <label for="sc-brightness">Brightness <span class="mono">{sched.brightness === 0 ? 'Off' : sched.brightness + '%'}</span></label>
              <input type="range" class="slider" id="sc-brightness" min="0" max="100" step="1" bind:value={sched.brightness}>
            </div>
          </div>
        </div>
      </div>
    </details>

    <span role="alert" class="error-text" style="font-family: var(--sans); font-size: .8125rem">{error}</span>
    <div class="dialog-actions" style="justify-content: space-between">
      {#if editing}<button class="btn ghost danger" type="button" onclick={remove}>Delete playlist</button>{/if}
      <span style="display: flex; gap: .5rem; margin-left: auto">
        <button class="btn ghost" type="button" onclick={() => dlg.close()}>Cancel</button>
        <button class="btn primary" class:busy={saving} type="submit" disabled={saving}><span class="label">{saving ? 'Saving…' : 'Save playlist'}</span></button>
      </span>
    </div>
  </form>
</dialog>
