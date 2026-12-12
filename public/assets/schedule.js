// Helpers shared by the schedule pages and the overview.

// Days in display order (Monday first), as time.Weekday numbers.
export const DAYS = [[1, 'Mon'], [2, 'Tue'], [3, 'Wed'], [4, 'Thu'], [5, 'Fri'], [6, 'Sat'], [0, 'Sun']];

export function daysLabel(days) {
  const set = new Set(days);
  if (set.size === 7) return 'Every day';
  if (set.size === 5 && [1, 2, 3, 4, 5].every((d) => set.has(d))) return 'Weekdays';
  if (set.size === 2 && set.has(0) && set.has(6)) return 'Weekends';
  return DAYS.filter(([d]) => set.has(d)).map(([, n]) => n).join(', ');
}

// How bright a dashboard preview looks at a brightness setting: never fully
// black above 0, so the preview stays readable while still showing the change.
export function dimFactor(pct) {
  return pct <= 0 ? 0.06 : 0.25 + 0.75 * (pct / 100);
}

export function applyBrightness(matrixEl, glowEl, pct) {
  matrixEl.classList.add('dimmable');
  matrixEl.style.setProperty('--dim', dimFactor(pct).toFixed(3));
  if (glowEl) {
    glowEl.classList.add('dimmable');
    glowEl.style.opacity = (0.04 + 0.16 * (pct / 100)).toFixed(3);
  }
}

export function fmtDayTime(iso, zone) {
  const d = new Date(iso);
  try {
    return d.toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit', timeZone: zone });
  } catch {
    return d.toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit' });
  }
}
