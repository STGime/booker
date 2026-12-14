// Our own confirmation dialog instead of the browser's confirm(): the same
// question, in the app's look. ask() opens it and resolves to true (the
// action) or false (cancel, Esc, a click outside). One at a time: a new
// question answers the open one with false.
export const dialog = $state({ open: false, message: '', ok: '', cancel: '', danger: true });

let resolve = null;

/** ask(message, { ok, cancel, danger }) → Promise<boolean> */
export function ask(message, opts = {}) {
  resolve?.(false);
  Object.assign(dialog, { open: true, message, ok: opts.ok || '', cancel: opts.cancel || '', danger: opts.danger ?? true });
  return new Promise((r) => (resolve = r));
}

export function answer(yes) {
  dialog.open = false;
  const r = resolve;
  resolve = null;
  r?.(!!yes);
}
