// The library as it was last seen, so that coming back to it (from an app's
// page, or after removing one) puts you where you left off.

const kept = { data: null, view: null };

export const recall = () => kept;
export const keepData = (data) => { kept.data = data; };
export const keepView = (view) => { kept.view = view; };

// A removed app is gone from the list before the server is asked again.
export function forget(id) {
  if (!kept.data) return;
  kept.data.apps = kept.data.apps.filter((a) => a.id !== id);
  kept.data.failed = kept.data.failed.filter((f) => f.module.id !== id);
}
