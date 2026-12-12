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

// How bright a dashboard preview looks at a brightness setting. LEDs are far
// brighter than a screen and the eye is not linear, so a panel at 30% still
// looks bright: the preview follows a perceptual curve rather than the
// number. Never fully black above 0, so it stays readable at any setting.
export function dimFactor(pct) {
  return pct <= 0 ? 0.06 : 0.4 + 0.6 * Math.pow(pct / 100, 0.45);
}

export function applyBrightness(matrixEl, glowEl, pct) {
  matrixEl.classList.add('dimmable');
  matrixEl.style.setProperty('--dim', dimFactor(pct).toFixed(3));
  if (glowEl) {
    glowEl.classList.add('dimmable');
    glowEl.style.opacity = (pct <= 0 ? 0.03 : 0.07 + 0.15 * Math.pow(pct / 100, 0.45)).toFixed(3);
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
