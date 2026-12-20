// Browsing a repository on Add apps: gentle queues for what each tile
// fetches, the badges that say what an app does, and its previews.

import { api, limiter } from './api.js';

const previewQueue = limiter(2); // previews fetch from GitHub and render, so go gently
export const describe = limiter(6); // manifests are small text files
export const inspect = limiter(4);  // reading an app's code as text

// One preview render per app and commit, kept while the page is open so a
// tile that scrolls away and back doesn't render again.
const previews = new Map();
export function repoPreview(listing, dir) {
  const key = listing.commit + '\n' + dir;
  let p = previews.get(key);
  if (!p) {
    const q = new URLSearchParams({ repo: listing.owner + '/' + listing.repo, commit: listing.commit, dir });
    p = previewQueue(() => api('/api/sources/preview?' + q));
    previews.set(key, p);
    p.catch(() => {}); // a failed preview stays failed until the page is reopened
  }
  return p;
}
export const forgetPreview = (listing, dir) => previews.delete(listing.commit + '\n' + dir);

// --- traits: what an app does, read from its code as text (none of it runs)

const traitIcon = (paths) => `<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${paths}</svg>`;
export const traitIcons = {
  internet: traitIcon('<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3a14 14 0 0 1 0 18a14 14 0 0 1 0-18"/>'),
  offline: traitIcon('<path d="M3 3l18 18"/><path d="M8.5 8.6A7 7 0 0 0 5 18h11"/><path d="M20.5 15.5A4.5 4.5 0 0 0 17 9.6 7 7 0 0 0 10.3 5"/>'),
  sends: traitIcon('<path d="M12 15V3"/><path d="m7 8 5-5 5 5"/><path d="M5 21h14"/>'),
  location: traitIcon('<path d="M12 21s-7-6.2-7-12a7 7 0 0 1 14 0c0 5.8-7 12-7 12z"/><circle cx="12" cy="9" r="2.5"/>'),
  account: traitIcon('<circle cx="7.5" cy="15.5" r="4.5"/><path d="m10.7 12.3 9.3-9.3"/><path d="m17 6 3 3"/><path d="m14 9 2 2"/>'),
  secret: traitIcon('<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>'),
  settings: traitIcon('<path d="M4 6h10"/><path d="M18 6h2"/><circle cx="16" cy="6" r="2"/><path d="M4 18h4"/><path d="M12 18h8"/><circle cx="10" cy="18" r="2"/>'),
  animated: traitIcon('<path d="m7 4 12 8-12 8z"/>'),
};

export function traitBadges(x) {
  const out = [];
  const add = (icon, label, title, warn = false) => out.push({ icon, label, title, warn });
  if (x.network) {
    const sites = x.hosts?.length ? ' Hosts found in code: ' + x.hosts.join(', ') + '.' : ' Connects to addresses chosen while running.';
    add('internet', 'Internet', 'Connects to the internet.' + sites);
  } else {
    add('offline', 'Offline', 'Runs completely offline on your server.');
  }
  if (x.sends) add('sends', 'Sends data', 'Sends data out (such as POST or PUT requests). Check the code before adding.', true);
  if (x.location) add('location', 'Location', 'Uses a location setting.');
  if (x.account) add('account', 'Needs key', 'Requires an API key, token, or account sign-in.');
  if (x.secret) add('secret', 'Bundled key', 'Uses an encrypted key built for another service. ByteBoard can’t decrypt it, so some features may not work.', true);
  if (x.settings) add('settings', `${x.settings} setting${x.settings === 1 ? '' : 's'}`, `Includes ${x.settings} configurable setting${x.settings === 1 ? '' : 's'}.`);
  if (x.animated) add('animated', 'Animated', 'Uses animation or scrolling text.');
  return out;
}
