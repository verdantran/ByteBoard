// The service worker: keeps the dashboard's own files so it opens without
// the server (as an app on a phone, off the network). Only over trusted
// HTTPS or localhost; browsers don't run service workers anywhere else.
//
// What the matrix is doing always comes fresh from the server: nothing
// under /api/ is ever kept or answered from here.

const FILES = __FILES__; // filled in by the build (vite.config.js)
const CACHE = 'byteboard-' + __VERSION__;
const PAGES = ['/', '/library', '/app', '/add', '/settings', '/react', '/login'];

self.addEventListener('install', (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(FILES)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', (e) => {
  e.waitUntil(caches.keys()
    .then((keys) => Promise.all(keys.filter((k) => k.startsWith('byteboard-') && k !== CACHE).map((k) => caches.delete(k))))
    .then(() => self.clients.claim()));
});

// The page itself: the server's copy if it answers within a few seconds
// (so a new version shows up at once), otherwise the copy kept here.
async function page(request) {
  const kept = await caches.match('/');
  try {
    const fresh = await fetch(request, { signal: AbortSignal.timeout(kept ? 3000 : 30000) });
    if (fresh.ok && !fresh.redirected) (await caches.open(CACHE)).put('/', fresh.clone());
    return fresh;
  } catch (err) {
    if (kept) return kept;
    throw err;
  }
}

self.addEventListener('fetch', (e) => {
  const url = new URL(e.request.url);
  if (e.request.method !== 'GET' || url.origin !== location.origin || url.pathname.startsWith('/api/')) return;
  if (e.request.mode === 'navigate') {
    if (PAGES.includes(url.pathname)) e.respondWith(page(e.request));
    return;
  }
  // Built files never change under the same name, so the kept copy is right.
  e.respondWith(caches.match(e.request).then((kept) => kept || fetch(e.request)));
});
