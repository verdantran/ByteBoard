// Small things done to an element.

// Run fn when the element first scrolls into view.
export function visible(el, fn) {
  const io = new IntersectionObserver((entries) => {
    if (entries.some((e) => e.isIntersecting)) { io.disconnect(); fn(); }
  }, { rootMargin: '200px' });
  io.observe(el);
  return { destroy: () => io.disconnect() };
}

// Restart a CSS animation class on an element.
export function replay(el, cls) {
  if (!el) return;
  el.classList.remove(cls);
  void el.offsetWidth;
  el.classList.add(cls);
}
