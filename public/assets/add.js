import { api, $, h, toast, busy, setLabel, replay, loginURL, icons, whenVisible, limiter } from './common.js';
import { Matrix, scenes } from './led.js';
import { setNav } from './shell.js';

const PAGE = 24;
const queue = limiter(2); // previews fetch from GitHub and render, so go gently
const describe = limiter(6); // manifests are small text files
const inspect = limiter(4);  // reading an app's code as text
let listing = null;       // the last browse result
let catalog = null;       // categories and descriptions for every app in it
let category = 'all';
let shown = PAGE;
const selected = new Set();
const tiles = new Map();  // dir -> { el, matrix, box, state }

async function init() {
  const s = await api('/api/status');
  setNav(s.auth, s.canInstall);
  if (!s.auth.enabled || !s.auth.authenticated) {
    location.replace(s.auth.enabled ? loginURL() : '/');
    return;
  }
  document.body.classList.remove('gated');
  if (!s.canInstall) {
    $('#unavailable').hidden = false;
    $('#content').hidden = true;
    return;
  }
  await loadSources(true);
}

async function loadSources(prefill = false) {
  const { sources, uploads, saved } = await api('/api/sources');
  const last = saved[0] || sources[0];
  if (prefill && last && !$('#repo').value) {
    $('#repo').value = 'https://github.com/' + last.owner + '/' + last.repo;
    $('#ref').value = last.ref || 'main';
  }
  renderSaved(saved);
  const box = $('#sources');
  box.replaceChildren(
    ...sources.map((src) => {
      const btn = h('button.btn.small.ghost', { type: 'button' }, h('span.label', { text: 'Update' }));
      btn.addEventListener('click', () => update(src, btn));
      return h('div', { style: 'display: flex; align-items: center; justify-content: space-between; gap: 12px; padding-bottom: 14px; border-bottom: 1px solid var(--line)' },
        h('span', { style: 'display: flex; flex-direction: column; gap: 2px; min-width: 0' },
          h('span.mono', { style: 'font-size: 14px', text: src.owner + '/' + src.repo }),
          h('span.faint', { style: 'font-size: 12px', text: `${src.ref} · ${src.commit.slice(0, 7)} · ${src.apps.length} app${src.apps.length === 1 ? '' : 's'}` })),
        btn);
    }),
    h('span', { style: 'display: flex; flex-direction: column; gap: 2px' },
      h('span', { style: 'font-size: 14px', text: 'Uploads' }),
      h('span.faint', { style: 'font-size: 12px', text: `${uploads} app${uploads === 1 ? '' : 's'}` })),
  );
  if (!sources.length) box.prepend(h('span.faint', { style: 'font-size: 13px', text: 'No repositories yet.' }));
}

// Repositories fetched before, most recent first: one click to browse again.
function renderSaved(saved) {
  $('#saved').hidden = saved.length === 0;
  $('#saved-list').replaceChildren(...saved.map((r) => {
    const name = r.owner + '/' + r.repo;
    const open = h('button.saved-open', { type: 'button', title: `Browse ${name} at ${r.ref}` },
      h('span.mono', { text: name }), r.ref && r.ref !== 'main' ? h('span.faint', { text: ' · ' + r.ref }) : null);
    open.addEventListener('click', () => {
      $('#repo').value = 'https://github.com/' + name;
      $('#ref').value = r.ref || 'main';
      $('#browse').requestSubmit();
    });
    const forget = h('button.saved-forget', { type: 'button', 'aria-label': `Remove ${name} from saved`, title: 'Remove from saved', text: '×' });
    forget.addEventListener('click', async () => {
      try {
        await api('/api/sources/saved?repo=' + encodeURIComponent(name), { method: 'DELETE' });
        chip.remove();
        if (!$('#saved-list').children.length) $('#saved').hidden = true;
        toast(`Removed ${name} from saved`);
      } catch (e) {
        toast(e.message, { bad: true });
      }
    });
    const chip = h('span.saved-chip', {}, open, forget);
    return chip;
  }));
}

async function update(src, btn) {
  busy(btn, true, 'Updating…');
  try {
    const res = await api('/api/sources/update', { method: 'POST', json: { repo: src.owner + '/' + src.repo } });
    if (!res.changed) toast(`${src.owner}/${src.repo} is already up to date`);
    else {
      const bad = res.results.filter((r) => !r.ok);
      toast(`Updated to ${res.commit.slice(0, 7)}` + (bad.length ? ` · ${bad.length} kept their old version` : ''), { bad: bad.length > 0 });
    }
    await loadSources();
  } catch (e) {
    toast(e.message, { bad: true });
  } finally {
    busy(btn, false);
  }
}

// --- browsing

$('#browse').addEventListener('submit', async (e) => {
  e.preventDefault();
  const btn = $('#fetch');
  busy(btn, true, 'Fetching…');
  try {
    listing = await api('/api/sources/browse', { method: 'POST', json: { repo: $('#repo').value, ref: $('#ref').value || 'main' } });
    selected.clear();
    shown = PAGE;
    catalog = null;
    category = 'all';
    $('#results').hidden = false;
    renderApps();
    loadCatalog(listing);
    loadSources().catch(() => {});
  } catch (err) {
    toast(err.message, { bad: true, ms: 6000 });
  } finally {
    busy(btn, false);
  }
});

$('#search').addEventListener('input', () => { shown = PAGE; renderApps(); });
$('#more').addEventListener('click', () => { shown += PAGE; renderApps(); });

// --- categories

// The catalog has every app's manifest text and a guessed category, so the
// whole repository can be filtered and searched, not just the tiles on show.
async function loadCatalog(forListing) {
  renderCats();
  const q = new URLSearchParams({ repo: forListing.owner + '/' + forListing.repo, commit: forListing.commit });
  let c;
  try {
    c = await api('/api/sources/catalog?' + q);
  } catch {
    if (listing === forListing) $('#cats').replaceChildren(); // search still works
    return;
  }
  if (listing !== forListing) return; // another repository was fetched meanwhile
  catalog = c;
  for (const a of listing.apps) {
    const e = c.apps[a.dir];
    if (!e) continue;
    a.category = e.category;
    if (!a.manifest) {
      a.manifest = e;
      const t = tiles.get(a.dir);
      if (t) showManifest(a, t);
    }
  }
  renderCats(true);
  renderApps();
}

function renderCats(arrive = false) {
  const bar = $('#cats');
  if (!catalog) {
    bar.replaceChildren(h('span.cats-loading', { text: 'Sorting apps into categories…' }));
    return;
  }
  const counts = new Map();
  for (const a of listing.apps) counts.set(a.category, (counts.get(a.category) || 0) + 1);
  const cats = catalog.categories.filter((c) => counts.get(c.id))
    .sort((x, y) => (x.id === 'other') - (y.id === 'other') || counts.get(y.id) - counts.get(x.id));
  const chip = (id, label, n, i) => {
    const b = h(arrive ? 'button.cat.arrive' : 'button.cat', { type: 'button', 'aria-pressed': String(category === id), style: arrive ? `animation-delay: ${Math.min(i, 14) * 25}ms` : null },
      label, h('span.cat-n', { text: String(n) }));
    b.addEventListener('click', () => {
      category = category === id && id !== 'all' ? 'all' : id;
      shown = PAGE;
      renderCats();
      renderApps();
    });
    return b;
  };
  bar.replaceChildren(
    chip('all', 'All', listing.apps.length, 0),
    ...cats.map((c, i) => chip(c.id, c.label, counts.get(c.id), i + 1)),
    h('span.cats-note', { text: 'Guessed from app descriptions', title: 'Apps don’t say what category they are, so ByteBoard guesses from the words in each app’s name and description.' }));
}

function categoryLabel(id) {
  return catalog?.categories.find((c) => c.id === id)?.label || id;
}

function matches() {
  const q = $('#search').value.trim().toLowerCase();
  return listing.apps.filter((a) => {
    if (category !== 'all' && a.category !== category) return false;
    if (!q) return true;
    const m = a.manifest || {};
    return [a.name, a.dir, m.name, m.summary, m.desc, m.author].some((x) => x && x.toLowerCase().includes(q));
  });
}

function renderApps() {
  const list = matches();
  const q = $('#search').value.trim();
  $('#summary').replaceChildren(
    h('span', { style: 'color: var(--text); font-weight: 500', text: `${listing.apps.length} apps` }),
    ` in ${listing.owner}/${listing.repo} at `, h('span.mono', { text: listing.commit.slice(0, 7) }),
    listing.truncated ? ' (GitHub truncated the listing)' : '');
  const grid = $('#apps');
  grid.replaceChildren(...list.slice(0, shown).map((a) => tileFor(a).el));
  const inCat = category !== 'all' ? ` in ${categoryLabel(category)}` : '';
  if (!list.length) grid.append(h('div.empty', { style: 'grid-column: 1 / -1', text: q ? `No apps${inCat} match “${q}”.` : inCat ? `No apps${inCat}.` : 'No apps found in this repository.' }));
  $('#more').hidden = list.length <= shown;
  setLabel($('#more'), `Show more (${list.length - shown} left)`);
  renderSelection();
}

// Previewing runs the app's code on the server, so it only happens when asked:
// per tile, or for every tile once someone accepts the risks (stored per browser).
const AUTO_KEY = 'byteboard.autoPreview';
const autoPreview = () => localStorage.getItem(AUTO_KEY) === 'on';

function tileFor(a) {
  let t = tiles.get(listing.commit + a.dir);
  if (t) { syncTile(a, t); return t; }
  const m = h('div.matrix');
  const box = h('span', { style: 'width: 18px; height: 18px; flex: none; border-radius: 50%; display: grid; place-items: center; border: 1.5px solid rgba(255, 255, 255, .3); transition: background .15s, border-color .15s', 'aria-hidden': 'true' });
  const sub = h('span.tile-path', { text: a.dir });
  const desc = h('span.tile-desc');
  const traits = h('span.traits', { hidden: true });
  // The app's folder on GitHub at the commit listed: what would be installed.
  const codeURL = 'https://github.com/' + [listing.owner, listing.repo, 'tree', listing.commit, ...a.dir.split('/')].map(encodeURIComponent).join('/');
  const code = h('a.tile-code', { href: codeURL, target: '_blank', rel: 'noopener noreferrer', title: 'View the code on GitHub', 'aria-label': `View ${a.name} code on GitHub` });
  code.innerHTML = icons.external;
  const select = h('button.tile-select', { type: 'button', 'aria-pressed': 'false', 'aria-label': `Select ${a.name}` });
  const preview = h('button.btn.small.tile-preview', { type: 'button', 'aria-label': `Preview ${a.name} (runs its code)` }, h('span.label', { text: 'Preview' }));
  const shot = a.image ? screenshot(a, m, preview) : null;
  const el = h('div.tile.repo-tile', {},
    select,
    h('div', { style: 'position: relative' }, m, preview),
    h('span', { style: 'display: flex; align-items: center; gap: 10px; padding: 0 4px; min-width: 0' }, box,
      h('span', { style: 'display: flex; flex-direction: column; gap: 2px; min-width: 0; flex: 1' }, h('span.tile-name', { style: 'font-size: 14px', text: a.name }), desc, traits, sub), code));
  t = { el, select, preview, shot, desc, traits, name: el.querySelector('.tile-name'), matrix: new Matrix(m, { fps: 10 }), m, box, sub, state: a.installed ? 'installed' : 'idle', loaded: false };
  tiles.set(listing.commit + a.dir, t);
  select.addEventListener('click', () => toggle(a, t));
  preview.addEventListener('click', () => confirmPreview(() => loadPreview(a, t)));
  traits.addEventListener('click', () => select.click()); // the badges sit above the select overlay for their tooltips
  whenVisible(el, () => {
    loadManifest(a, t);
    loadTraits(a, t);
    if (autoPreview()) loadPreview(a, t);
  });
  syncTile(a, t);
  return t;
}

// A screenshot the repository ships with the app: just an image, so showing it
// runs none of the app's code. It's pinned to the same commit as the listing.
function screenshot(a, m, preview) {
  const parts = [listing.owner, listing.repo, listing.commit, ...a.image.split('/')].map(encodeURIComponent);
  const img = h('img.tile-shot', { src: 'https://raw.githubusercontent.com/' + parts.join('/'), alt: `Screenshot of ${a.name}`, loading: 'lazy', decoding: 'async', referrerpolicy: 'no-referrer' });
  const badge = h('span.shot-badge', { text: 'Screenshot' });
  img.addEventListener('load', () => {
    if (img.naturalWidth <= 128) img.style.imageRendering = 'pixelated';
  });
  img.addEventListener('error', () => { img.remove(); badge.remove(); preview.classList.remove('corner'); });
  preview.classList.add('corner');
  setLabel(preview, 'Live preview');
  m.append(img, badge);
  return { img, badge };
}

async function loadPreview(a, t) {
  if (t.loaded) return;
  t.loaded = true;
  t.preview.hidden = true;
  t.shot?.img.remove();
  t.shot?.badge.remove();
  if (t.state === 'idle' || t.state === 'installed') {
    t.matrix.setPixels(scenes.loading());
  }
  const q = new URLSearchParams({ repo: listing.owner + '/' + listing.repo, commit: listing.commit, dir: a.dir });
  try {
    const blob = await queue(() => api('/api/sources/preview?' + q));
    if (t.state === 'idle' || t.state === 'installed') await t.matrix.setImage(blob);
  } catch (e) {
    if (t.state === 'idle') t.matrix.setPixels(scenes.noPreview());
    t.previewError = e.message;
    t.sub.title = e.message;
  }
}

function previewVisible() {
  for (const [key, t] of tiles) {
    if (!key.startsWith(listing.commit) || t.loaded || !t.el.isConnected) continue;
    const r = t.el.getBoundingClientRect();
    if (r.bottom > -200 && r.top < innerHeight + 200) loadPreview(listing.apps.find((a) => listing.commit + a.dir === key), t);
  }
}

function syncTile(a, t) {
  const on = selected.has(a.dir);
  t.select.setAttribute('aria-pressed', String(on));
  t.select.disabled = t.state === 'installed' || t.state === 'added' || t.state === 'testing';
  t.el.style.borderColor = t.state === 'added' || t.state === 'installed' ? 'rgba(143, 227, 200, .45)' : t.state === 'failed' ? 'rgba(255, 122, 144, .45)' : on ? 'var(--accent)' : '';
  t.el.style.boxShadow = on ? '0 0 0 4px rgba(255, 184, 102, .14)' : '';
  t.box.style.background = on ? 'var(--accent)' : 'transparent';
  t.box.style.borderColor = on ? 'var(--accent)' : 'rgba(255, 255, 255, .3)';
  t.box.innerHTML = on ? icons.check.replace('currentColor', '#000').replace('width="16" height="16"', 'width="12" height="12"') : '';
  if (t.state !== 'idle' && t.state !== 'installed') t.preview.hidden = true;
  if (t.state === 'installed') t.sub.textContent = 'Installed';
}

// Descriptions come from the app's manifest.yaml: plain text, so safe to show.
async function loadManifest(a, t) {
  if (a.manifest !== undefined) return showManifest(a, t);
  a.manifest = null;
  const q = new URLSearchParams({ repo: listing.owner + '/' + listing.repo, commit: listing.commit, dir: a.dir });
  try {
    a.manifest = await describe(() => api('/api/sources/manifest?' + q));
  } catch { a.manifest = {}; }
  showManifest(a, t);
}

function showManifest(a, t) {
  const m = a.manifest;
  if (!m) return;
  if (m.name) {
    t.name.textContent = m.name;
    t.select.setAttribute('aria-label', `Select ${m.name}`);
  }
  const text = m.desc || m.summary || '';
  t.desc.textContent = text;
  t.desc.hidden = !text;
  t.el.title = [m.name || a.name, m.summary && m.summary !== text ? m.summary : '', text, m.author ? 'By ' + m.author : ''].filter(Boolean).join('\n');
  if (m.author && t.state === 'idle') t.sub.textContent = 'by ' + m.author;
}

// --- traits: what an app does, read from its code as text (none of it runs)

const traitIcon = (paths) => `<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${paths}</svg>`;
const traitIcons = {
  internet: traitIcon('<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3a14 14 0 0 1 0 18a14 14 0 0 1 0-18"/>'),
  offline: traitIcon('<path d="M3 3l18 18"/><path d="M8.5 8.6A7 7 0 0 0 5 18h11"/><path d="M20.5 15.5A4.5 4.5 0 0 0 17 9.6 7 7 0 0 0 10.3 5"/>'),
  sends: traitIcon('<path d="M12 15V3"/><path d="m7 8 5-5 5 5"/><path d="M5 21h14"/>'),
  location: traitIcon('<path d="M12 21s-7-6.2-7-12a7 7 0 0 1 14 0c0 5.8-7 12-7 12z"/><circle cx="12" cy="9" r="2.5"/>'),
  account: traitIcon('<circle cx="7.5" cy="15.5" r="4.5"/><path d="m10.7 12.3 9.3-9.3"/><path d="m17 6 3 3"/><path d="m14 9 2 2"/>'),
  secret: traitIcon('<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>'),
  settings: traitIcon('<path d="M4 6h10"/><path d="M18 6h2"/><circle cx="16" cy="6" r="2"/><path d="M4 18h4"/><path d="M12 18h8"/><circle cx="10" cy="18" r="2"/>'),
  animated: traitIcon('<path d="m7 4 12 8-12 8z"/>'),
};

function traitBadges(x) {
  const out = [];
  const add = (icon, label, title, warn = false) => out.push({ icon, label, title, warn });
  if (x.network) {
    const sites = x.hosts?.length ? 'Sites named in its code: ' + x.hosts.join(', ') + '.' : 'No sites are named in its code; it builds addresses as it runs.';
    add('internet', 'Internet', 'Fetches data from the internet, so those sites see your server’s address. ' + sites);
  } else {
    add('offline', 'Offline', 'Doesn’t use the internet: everything it shows is worked out on your server.');
  }
  if (x.sends) add('sends', 'Sends data', 'Sends data to a site (not just fetching), for example a POST request. Check what it sends before adding it.', true);
  if (x.location) add('location', 'Location', 'Asks for a location in its settings.');
  if (x.account) add('account', 'Needs key', 'Asks for an API key, token, password or sign-in to a service in its settings.');
  if (x.secret) add('secret', 'Bundled key', 'Uses a key encrypted for the service the app was written for. ByteBoard can’t decrypt it, so the parts that need it may not work.', true);
  if (x.settings) add('settings', `${x.settings} setting${x.settings === 1 ? '' : 's'}`, `Has ${x.settings} setting${x.settings === 1 ? '' : 's'} you can change after adding it.`);
  if (x.animated) add('animated', 'Animated', 'Moves: an animation or scrolling text.');
  return out;
}

async function loadTraits(a, t) {
  if (a.traits === undefined) {
    a.traits = null;
    const q = new URLSearchParams({ repo: listing.owner + '/' + listing.repo, commit: listing.commit, dir: a.dir });
    try {
      a.traits = await inspect(() => api('/api/sources/traits?' + q));
    } catch { a.traits = false; }
  }
  if (!a.traits) return;
  const badges = traitBadges(a.traits);
  t.traits.replaceChildren(...badges.map((b) => {
    const el = h('span.trait' + (b.warn ? '.warn' : ''), { title: b.title, 'aria-label': b.label + ': ' + b.title });
    el.innerHTML = traitIcons[b.icon];
    el.append(b.label);
    return el;
  }));
  t.traits.hidden = !badges.length;
}

// The first live preview in a browser explains that it runs the app's code.
const WARNED_KEY = 'byteboard.previewWarned';
function confirmPreview(run) {
  if (localStorage.getItem(WARNED_KEY) || autoPreview()) return run();
  const d = $('#preview-dialog');
  d.addEventListener('close', () => {
    if (d.returnValue !== 'accept') return;
    localStorage.setItem(WARNED_KEY, '1');
    run();
  }, { once: true });
  d.returnValue = '';
  d.showModal();
}

// --- the "always preview" setting

const autoToggle = $('#auto-preview');
const dialog = $('#risk-dialog');
autoToggle.checked = autoPreview();
autoToggle.addEventListener('change', () => {
  if (!autoToggle.checked) {
    localStorage.removeItem(AUTO_KEY);
    toast('Previews now run only when you click Preview');
    return;
  }
  autoToggle.checked = false; // only on once the risks are accepted
  dialog.showModal();
});
dialog.addEventListener('close', () => {
  if (dialog.returnValue !== 'accept') return;
  localStorage.setItem(AUTO_KEY, 'on');
  autoToggle.checked = true;
  toast('Previews will run automatically in this browser');
  if (listing) previewVisible();
});

function toggle(a, t) {
  if (selected.has(a.dir)) selected.delete(a.dir); else selected.add(a.dir);
  replay(t.el, 'pop');
  syncTile(a, t);
  renderSelection();
}

function renderSelection() {
  const n = selected.size;
  $('#selected').textContent = `${n} selected` + (listing ? ` · showing ${Math.min(shown, matches().length)} of ${matches().length}` : '');
  const btn = $('#install');
  btn.disabled = n === 0;
  setLabel(btn, n ? `Add ${n} app${n === 1 ? '' : 's'}` : 'Add apps');
}

$('#install').addEventListener('click', async () => {
  const dirs = [...selected];
  if (!dirs.length) return;
  const btn = $('#install');
  const fill = h('span.fill');
  btn.prepend(fill);
  busy(btn, true, `Testing ${dirs.length} app${dirs.length === 1 ? '' : 's'}…`);
  const byDir = new Map(listing.apps.map((a) => [a.dir, a]));
  for (const d of dirs) {
    const t = tiles.get(listing.commit + d);
    if (!t) continue;
    t.state = 'testing';
    t.matrix.setPixels(scenes.testing());
    t.scan = h('span.scan');
    t.m.append(t.scan);
    syncTile(byDir.get(d), t);
  }
  try {
    const res = await api('/api/sources/install', {
      method: 'POST',
      json: { repo: listing.owner + '/' + listing.repo, ref: listing.ref, commit: listing.commit, apps: dirs },
    });
    let ok = 0;
    for (const r of res.results) {
      const t = tiles.get(listing.commit + r.dir);
      selected.delete(r.dir);
      if (r.ok) ok++;
      if (!t) continue;
      t.scan?.remove();
      t.state = r.ok ? 'added' : 'failed';
      t.matrix.setPixels(r.ok ? scenes.added() : scenes.failed());
      if (!r.ok) { t.sub.textContent = r.error; t.sub.title = r.error; t.sub.style.color = 'var(--bad)'; }
      else { t.sub.textContent = 'Added to rotation'; t.sub.style.color = 'var(--ok)'; }
      byDir.get(r.dir).installed = r.ok;
      syncTile(byDir.get(r.dir), t);
    }
    const failed = res.results.length - ok;
    toast(`Added ${ok} app${ok === 1 ? '' : 's'}` + (failed ? ` · ${failed} didn’t render` : ''), { bad: failed > 0 && ok === 0 });
    await loadSources();
  } catch (e) {
    toast(e.message, { bad: true, ms: 6000 });
    for (const d of dirs) {
      const t = tiles.get(listing.commit + d);
      if (t) {
        t.scan?.remove();
        t.state = 'idle';
        t.loaded = false;
        t.preview.hidden = false;
        t.matrix.setPixels(new Uint8ClampedArray(64 * 32 * 4));
        syncTile(byDir.get(d), t);
        if (autoPreview()) loadPreview(byDir.get(d), t);
      }
    }
  } finally {
    fill.remove();
    busy(btn, false);
    renderSelection();
  }
});

// --- uploads

const drop = $('#drop');
drop.addEventListener('dragover', (e) => { e.preventDefault(); drop.classList.add('over'); });
drop.addEventListener('dragleave', () => drop.classList.remove('over'));
drop.addEventListener('drop', (e) => { e.preventDefault(); drop.classList.remove('over'); uploadFiles([...e.dataTransfer.files]); });
$('#file').addEventListener('change', (e) => { uploadFiles([...e.target.files]); e.target.value = ''; });

async function uploadFiles(files) {
  const star = files.find((f) => f.name.toLowerCase().endsWith('.star'));
  const config = files.find((f) => f.name.toLowerCase().endsWith('.json'));
  if (!star) { toast('Choose a .star file', { bad: true }); replay(drop, 'shake'); return; }
  const form = new FormData();
  form.append('star', star);
  if (config) form.append('config', config);
  const text = $('#drop-text');
  text.textContent = `Testing ${star.name}…`;
  drop.classList.add('busy');
  try {
    const res = await api('/api/uploads', { method: 'POST', body: form });
    toast(h('span', {}, `Added ${res.name} · `, h('a', { href: '/app.html?id=' + encodeURIComponent(res.id), text: 'open it' })));
    replay(drop, 'pop');
    await loadSources();
  } catch (e) {
    toast(e.message, { bad: true, ms: 7000 });
    replay(drop, 'shake');
  } finally {
    text.textContent = 'Drop a .star file, or browse';
    drop.classList.remove('busy');
  }
}

init().catch((e) => {
  document.body.classList.remove('gated');
  toast(e.message, { bad: true });
});
