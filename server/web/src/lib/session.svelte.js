// Who is looking: whether sign-in is on, whether they are signed in, and
// whether the server can take new apps. The header links follow it.

import { api } from './api.js';
import { navigate, route } from './router.svelte.js';

const root = document.documentElement;
const KEY = 'byteboard.nav';

// Start as the last visit left it, so the links don't pop in on a reload.
let kept = null;
try { kept = JSON.parse(sessionStorage.getItem(KEY)); } catch { /* no storage: the links appear when the server answers */ }

export const session = $state({ auth: kept?.[0] ?? 'unknown', canInstall: kept?.[1] === '1' });
root.dataset.auth = session.auth;
root.dataset.install = session.canInstall ? '1' : '0';

// auth is the server's {enabled, authenticated}.
export function setNav(auth, canInstall) {
  session.auth = !auth.enabled ? 'off' : auth.authenticated ? 'admin' : 'guest';
  if (canInstall !== undefined) session.canInstall = !!canInstall;
  root.dataset.auth = session.auth;
  root.dataset.install = session.canInstall ? '1' : '0';
  try {
    sessionStorage.setItem(KEY, JSON.stringify([session.auth, root.dataset.install]));
  } catch { /* private mode: the links still work */ }
}

export const loginURL = () => '/login?next=' + encodeURIComponent(route.path + route.query);

// A page that can carry on signed out (the overview) listens here; the rest
// go back to the overview.
const listeners = new Set();
export function onSignOut(fn) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export async function signOut() {
  await api('/api/logout', { method: 'POST' }).catch(() => {});
  setNav({ enabled: true, authenticated: false });
  if (listeners.size) for (const fn of listeners) fn();
  else navigate('/', { force: true });
}
