// A small router: the address bar decides which page shows, and moving
// between pages is a view transition where the browser has them.

import { tick } from 'svelte';
import { ask } from './ask.svelte.js';

// Old addresses (/add.html) still work.
const clean = (path) => {
  const p = path.replace(/\.html$/, '').replace(/\/index$/, '/');
  return p === '' ? '/' : p;
};

export const route = $state({ path: clean(location.pathname), query: location.search });

// Whether the page now showing was come back to, rather than opened afresh.
export const arrival = { back: false };

// The overview is home; every other page is one step in.
const depth = (path) => (path === '/' ? 0 : 1);
const reduce = matchMedia('(prefers-reduced-motion: reduce)');
const small = matchMedia('(max-width: 820px)');
let index = history.state?.i ?? 0;

// A page with unsaved work registers a guard; it returns true to ask first.
const guards = new Set();
export function guard(fn) {
  guards.add(fn);
  return () => guards.delete(fn);
}
const unsaved = () => [...guards].some((g) => g());

function show(url, { back, top }) {
  const update = async () => {
    arrival.back = !top;
    route.path = clean(url.pathname);
    route.query = url.search;
    await tick();
    if (top) scrollTo(0, 0);
  };
  if (!document.startViewTransition || reduce.matches || small.matches) return void update();
  try {
    document.startViewTransition({ update, types: back ? ['back'] : [] });
  } catch {
    document.startViewTransition(update); // browsers without transition types
  }
}

export function navigate(href, { replace = false, force = false } = {}) {
  const url = new URL(href, location.href);
  if (clean(url.pathname) === route.path && url.search === route.query) return;
  const go = () => {
    const back = depth(clean(url.pathname)) < depth(route.path);
    if (replace) history.replaceState({ i: index, from: history.state?.from }, '', url);
    else history.pushState({ i: ++index, from: route.path }, '', url);
    show(url, { back, top: true });
  };
  if (force || !unsaved()) return go();
  // Unsaved work: ask first, in the dashboard's own dialog.
  ask({ title: 'Leave this page?', text: 'You have unsaved changes, and leaving will lose them.', confirm: 'Leave', cancel: 'Stay', danger: true })
    .then((yes) => { if (yes) go(); });
}

// Leave a page whose subject is gone: back to the list it was opened from, or
// to the fallback if it was opened some other way.
export function leave(fallback) {
  if (['/', '/library'].includes(history.state?.from)) history.back();
  else navigate(fallback, { replace: true, force: true });
}

addEventListener('popstate', (e) => {
  const i = e.state?.i ?? 0;
  const back = i < index;
  index = i;
  show(new URL(location.href), { back, top: false });
});

// Ordinary links to our own pages change the page without a reload.
document.addEventListener('click', (e) => {
  const a = e.target.closest?.('a[href]');
  if (!a || e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  if (a.target || a.hasAttribute('download') || a.origin !== location.origin || a.pathname.startsWith('/api/')) return;
  e.preventDefault();
  navigate(a.href);
});

addEventListener('beforeunload', (e) => {
  if ([...guards].some((g) => g())) e.preventDefault();
});
