// One preview render per installed app, shared by its library tile, the
// playlists it is in and the playlist editor.

import { api, limiter } from './api.js';

const queue = limiter(3);
const previews = new Map(); // app id -> promise of its preview image

export function previewBlob(id) {
  let p = previews.get(id);
  if (!p) {
    p = queue(() => api('/api/apps/preview?id=' + encodeURIComponent(id)));
    previews.set(id, p);
    p.catch(() => previews.delete(id));
  }
  return p;
}

export const clearPreviews = () => previews.clear();
