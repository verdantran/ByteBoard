// Which board the dashboard is talking to: one paired board, or all of them.
// The choice only exists once two or more are paired; with one board (or
// none) everything goes to all, as it always did. It is kept per browser.

import { api } from './api.js';

const KEY = 'byteboard.board';

let kept = '';
try { kept = localStorage.getItem(KEY) || ''; } catch { /* no storage: all boards */ }

// list: the paired boards, as /api/devices gives them. chosen: a board's id,
// or '' for all.
export const boards = $state({ list: [], chosen: kept });

// Needs a signed-in session; signed out, the list stays as it was.
export async function loadBoards() {
  try { boards.list = await api('/api/devices'); } catch { /* keep the last list */ }
}

export function chooseBoard(id) {
  boards.chosen = id;
  try { localStorage.setItem(KEY, id); } catch { /* it still holds for this visit */ }
}

export const severalBoards = () => boards.list.length > 1;

// The chosen board, or null when things go to all boards.
export const chosenBoard = () => (severalBoards() ? boards.list.find((d) => d.id === boards.chosen) || null : null);

// For a request: "&device=…" or "?device=…", empty for all boards.
export const boardQuery = (lead = '?') => {
  const b = chosenBoard();
  return b ? `${lead}device=${encodeURIComponent(b.id)}` : '';
};
