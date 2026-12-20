// A question that needs a yes or no before something happens: removing an
// app, leaving unsaved changes. It shows in the dashboard's own dialog
// (components/Ask.svelte) and resolves to true or false.

// q: { title, text, confirm, cancel, danger }
export const asking = $state({ q: null });
let answer = null;

export function ask(q) {
  answer?.(false); // a second question replaces the first, which counts as a no
  return new Promise((resolve) => {
    answer = resolve;
    asking.q = { cancel: 'Cancel', confirm: 'OK', danger: false, text: '', ...q };
  });
}

export function answered(yes) {
  const resolve = answer;
  answer = null;
  asking.q = null;
  resolve?.(yes);
}
