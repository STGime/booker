<script>
  // "Ask us!": a gently pulsing button in the bottom right corner for
  // people trying the app; a short form sends the question to the team.
  let { client, t, lang, errText = (e) => e.message, lift = false } = $props(); // lift: above the settings' save bar
  let open = $state(false);
  let text = $state('');
  let busy = $state(false);
  let sent = $state(false);
  let err = $state('');
  const MAX = 2000;

  async function send(e) {
    e.preventDefault();
    if (!text.trim()) return;
    busy = true;
    err = '';
    try {
      // where they are (e.g. settings/offers), so we can answer to the point
      await client.demoQuestion(text.trim(), location.hash.replace(/^#/, '').toLowerCase().replace(/[^a-z/]/g, '').slice(0, 40), lang);
      sent = true;
      text = '';
    } catch (x) {
      err = errText(x);
    } finally {
      busy = false;
    }
  }
  function toggle() {
    open = !open;
    if (open) sent = false;
  }
</script>

<div class="askus" class:lift>
  {#if open}
    <form class="panel" onsubmit={send} aria-label={t('askUs')}>
      <h3>{t('askUsTitle')}</h3>
      {#if sent}
        <p role="status">{t('askUsSent')}</p>
        <div class="acts"><button type="button" onclick={() => (sent = false)}>{t('askUsAnother')}</button><button type="button" class="primary" onclick={() => (open = false)}>{t('close')}</button></div>
      {:else}
        <p class="muted">{t('askUsIntro')}</p>
        <label><span class="sr">{t('askUsTitle')}</span>
          <!-- svelte-ignore a11y_autofocus -->
          <textarea rows="5" maxlength={MAX} bind:value={text} placeholder={t('askUsPlaceholder')} autofocus></textarea>
        </label>
        {#if err}<p class="err" role="alert">{err}</p>{/if}
        <div class="acts">
          <button type="button" onclick={() => (open = false)}>{t('cancel')}</button>
          <button class="primary" disabled={busy || !text.trim()}>{t('send')}</button>
        </div>
      {/if}
    </form>
  {/if}
  <button class="fab" class:quiet={open} aria-expanded={open} onclick={toggle}>{t('askUs')}</button>
</div>

<style>
  .askus { position: fixed; right: 22px; bottom: 22px; z-index: 40; display: flex; flex-direction: column; align-items: flex-end; gap: 12px; }
  .askus.lift { bottom: 88px; }
  .fab { border: 0; border-radius: 999px; background: var(--primary); color: #fff; font-weight: 600; font-size: 1rem; padding: 12px 22px; min-height: 48px;
    box-shadow: 4px 4px 0 var(--accent), 0 6px 20px rgb(91 61 245 / 0.25); animation: pulse 2.4s ease-in-out infinite; }
  .fab:hover:not(:disabled) { background: var(--primary-ink); border-color: transparent; }
  .fab.quiet { animation: none; }
  @keyframes pulse {
    0%, 100% { transform: scale(1); box-shadow: 4px 4px 0 var(--accent), 0 0 0 0 rgb(91 61 245 / 0.35); }
    50% { transform: scale(1.04); box-shadow: 4px 4px 0 var(--accent), 0 0 0 12px rgb(91 61 245 / 0); }
  }
  @media (prefers-reduced-motion: reduce) { .fab { animation: none; } }
  .panel { width: min(360px, calc(100vw - 44px)); background: var(--card); border: 1px solid var(--line); border-radius: 14px; padding: 18px 20px;
    box-shadow: 0 12px 40px rgb(28 27 34 / 0.16); display: flex; flex-direction: column; gap: 10px; }
  .panel h3 { margin: 0; font-size: 1.1rem; }
  .panel p { margin: 0; }
  .muted { color: var(--muted); font-size: 0.9rem; }
  textarea { width: 100%; box-sizing: border-box; resize: vertical; font: inherit; }
  .acts { display: flex; gap: 8px; justify-content: flex-end; }
  .err { color: var(--bad); font-size: 0.9rem; }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); }
</style>
