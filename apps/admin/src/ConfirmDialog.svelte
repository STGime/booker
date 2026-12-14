<script>
  // The app's confirmation dialog (see lib/dialog.svelte.js): a modal
  // <dialog>, so focus stays inside and Esc cancels.
  import { dialog, answer } from './lib/dialog.svelte.js';

  let { t } = $props();
  let el = $state();
  let okBtn = $state();

  $effect(() => {
    if (!el) return;
    if (dialog.open && !el.open) {
      el.showModal?.();
      // the safe choice first for destructive questions
      queueMicrotask(() => (dialog.danger ? el.querySelector('.cancel') : okBtn)?.focus());
    } else if (!dialog.open && el.open) el.close?.();
  });
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={el} class="confirm" aria-labelledby="confirm-msg"
  oncancel={(e) => { e.preventDefault(); answer(false); }}
  onclick={(e) => { if (e.target === el) answer(false); }}>
  <div class="box">
    <p id="confirm-msg">{dialog.message}</p>
    <div class="acts">
      <button type="button" class="cancel" onclick={() => answer(false)}>{dialog.cancel || t('dialogCancel')}</button>
      <button type="button" bind:this={okBtn} class:danger={dialog.danger} class:primary={!dialog.danger} onclick={() => answer(true)}>{dialog.ok || t('dialogOk')}</button>
    </div>
  </div>
</dialog>

<style>
  .confirm { border: 0; padding: 0; border-radius: 16px; background: var(--card, #fff); color: var(--ink); width: min(440px, calc(100vw - 32px));
    box-shadow: 0 24px 60px -12px rgb(28 27 34 / 0.35), 0 0 0 1px var(--line); }
  .confirm::backdrop { background: rgb(28 27 34 / 0.38); backdrop-filter: blur(2px); }
  .confirm[open] { animation: pop 0.14s ease-out; }
  @keyframes pop { from { transform: translateY(6px) scale(0.98); opacity: 0; } }
  @media (prefers-reduced-motion: reduce) { .confirm[open] { animation: none; } }
  .box { padding: 22px 22px 18px; }
  p { margin: 0 0 20px; font-size: 1rem; line-height: 1.5; white-space: pre-line; }
  .acts { display: flex; justify-content: flex-end; gap: 10px; flex-wrap: wrap; }
  .acts button { min-width: 96px; }
  .acts button.danger { background: var(--bad); border-color: var(--bad); color: #fff; }
  .acts button.danger:hover { filter: brightness(1.08); }
</style>
