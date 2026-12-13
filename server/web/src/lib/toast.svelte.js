// Short messages that rise from the corner and leave by themselves.

export const toasts = $state([]);
let n = 0;

// link: {href, text} adds a link after the message.
export function toast(message, { bad = false, ms = 3600, link = null } = {}) {
  const t = { id: ++n, message, bad, link, out: false };
  toasts.push(t);
  setTimeout(() => {
    const live = toasts.find((x) => x.id === t.id);
    if (live) live.out = true;
    setTimeout(() => {
      const i = toasts.findIndex((x) => x.id === t.id);
      if (i >= 0) toasts.splice(i, 1);
    }, 300);
  }, ms);
}
