<script>
  // One setting from an app's schema, as the right kind of control. Values
  // are strings, the way pixlet takes them (id=value).
  let { field: f, value = '', onchange } = $props();

  const fid = $derived('f-' + f.id);
  const title = $derived(f.name || f.id);

  // Keep a saved value the app's options don't list, rather than showing a blank.
  const options = $derived.by(() => {
    const opts = [...(f.options || [])];
    if (value && !opts.some((o) => o.value === value)) opts.push({ value, display: value + ' (saved)' });
    return opts;
  });
  const optionText = (o) => o.display || o.text || o.value;

  // A location is stored as a JSON string, the way pixlet's location field sends it.
  const zones = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : [];
  const loc = $derived.by(() => {
    let v = {};
    try { v = JSON.parse(value || '{}'); } catch { /* start empty */ }
    return {
      place: v.locality || v.description || '', lat: v.lat ?? '', lng: v.lng ?? '',
      tz: v.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone,
    };
  });
  function setLoc(part, v) {
    const next = { ...loc, [part]: v };
    onchange(next.lat && next.lng
      ? JSON.stringify({ lat: next.lat, lng: next.lng, description: next.place, locality: next.place, timezone: next.tz })
      : '');
  }
</script>

{#snippet label()}
  <label for={fid}>{title}<span class="field-id">{f.id}</span></label>
{/snippet}

<div class="field">
  {#if f.type === 'onoff' || f.type === 'toggle'}
    <label class="check" for={fid}>
      <span style="display: flex; flex-direction: column; gap: 2px">{title}<span class="field-id">{f.id}</span></span>
      <input id={fid} type="checkbox" checked={value === 'true'} onchange={(e) => onchange(e.target.checked ? 'true' : 'false')}>
    </label>
  {:else if f.type === 'dropdown' && options.length && options.length <= 3}
    <span id="{fid}-l" style="font-size: 14px; font-weight: 500; display: flex; justify-content: space-between">{title}<span class="field-id">{f.id}</span></span>
    <div class="seg" role="group" aria-labelledby="{fid}-l">
      {#each options as o (o.value)}
        <button type="button" aria-pressed={value === o.value} onclick={() => onchange(o.value)}>{optionText(o)}</button>
      {/each}
    </div>
  {:else if f.type === 'dropdown'}
    {@render label()}
    <select class="input" id={fid} {value} onchange={(e) => onchange(e.target.value)}>
      {#each options as o (o.value)}<option value={o.value}>{optionText(o)}</option>{/each}
    </select>
  {:else if f.type === 'color'}
    {@render label()}
    <input id={fid} type="color" value={/^#[0-9a-f]{6}$/i.test(value) ? value : '#ffffff'} oninput={(e) => onchange(e.target.value)}
      style="width: 4rem; height: 2.75rem; padding: 4px; border-radius: .75rem; border: 1px solid var(--line); background: var(--sunken)">
  {:else if f.type === 'datetime'}
    {@render label()}
    <input class="input" id={fid} type="datetime-local" value={value ? new Date(value).toISOString().slice(0, 16) : ''}
      onchange={(e) => onchange(e.target.value ? new Date(e.target.value).toISOString() : '')}>
  {:else if f.type === 'location'}
    {@render label()}
    <input class="input" id={fid} value={loc.place} placeholder="Place name" oninput={(e) => setLoc('place', e.target.value)}>
    <div style="display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px">
      <input class="input" aria-label="Latitude" value={loc.lat} placeholder="Latitude" inputmode="decimal" oninput={(e) => setLoc('lat', e.target.value)}>
      <input class="input" aria-label="Longitude" value={loc.lng} placeholder="Longitude" inputmode="decimal" oninput={(e) => setLoc('lng', e.target.value)}>
    </div>
    <input class="input" aria-label="Time zone" placeholder="Time zone" value={loc.tz} list="{fid}-tz" oninput={(e) => setLoc('tz', e.target.value)}>
    <datalist id="{fid}-tz">{#each zones as z (z)}<option value={z}></option>{/each}</datalist>
  {:else}
    {@render label()}
    <input class="input" id={fid} {value} oninput={(e) => onchange(e.target.value)}>
    {#if f.type && f.type !== 'text'}<span class="hint">This app uses a “{f.type}” field. Enter the value as text.</span>{/if}
  {/if}
  {#if f.description && (!f.type || ['text', 'onoff', 'toggle', 'dropdown', 'color', 'datetime', 'location'].includes(f.type))}<span class="hint">{f.description}</span>{/if}
</div>
