<!-- "Ask us!": a floating button in the bottom right corner; a short form
     (email address and question) goes to the team, who answer by email. -->
<script>
  import { path } from '#lib/site.js';

  let { lang, c } = $props();
  const a = $derived(c.ask);
  let open = $state(false);
  let email = $state('');
  let text = $state('');
  let website = $state(''); // honeypot: people never see it
  let busy = $state(false);
  let sent = $state(false);
  let error = $state('');

  async function send(e) {
    e.preventDefault();
    if (busy || !text.trim()) return;
    busy = true;
    error = '';
    try {
      const res = await fetch('/v1/questions', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email: email.trim(), message: text.trim(), page: location.pathname, lang, website }),
      });
      if (res.status === 202) {
        sent = true;
        text = '';
      } else if (res.status === 400) error = a.badEmail;
      else if (res.status === 429) error = a.slow;
      else error = a.failed;
    } catch {
      error = a.failed;
    } finally {
      busy = false;
    }
  }
  function toggle() {
    open = !open;
    if (open) sent = false;
  }
</script>

<div class="askus">
  {#if open}
    <form class="panel" onsubmit={send} aria-label={a.title} novalidate>
      <h2>{a.title}</h2>
      {#if sent}
        <p role="status">{a.sent}</p>
        <div class="acts">
          <button type="button" class="btn" onclick={() => (sent = false)}>{a.another}</button>
          <button type="button" class="btn primary" onclick={() => (open = false)}>{a.close}</button>
        </div>
      {:else}
        <p class="muted small">{a.intro}</p>
        <label for="ask-email">{a.email}</label>
        <input id="ask-email" type="email" autocomplete="email" inputmode="email" maxlength="254" required bind:value={email} />
        <label for="ask-text" class="sr">{a.title}</label>
        <textarea id="ask-text" rows="5" maxlength="2000" placeholder={a.placeholder} bind:value={text}></textarea>
        <div class="trap" aria-hidden="true">
          <label for="ask-website">Website</label>
          <input id="ask-website" tabindex="-1" autocomplete="off" bind:value={website} />
        </div>
        {#if error}<p class="error" role="alert">{error}</p>{/if}
        <p class="tiny muted"><a href={path('privacy', lang)}>{a.privacy}</a></p>
        <div class="acts">
          <button type="button" class="btn" onclick={() => (open = false)}>{a.cancel}</button>
          <button class="btn primary" disabled={busy || !text.trim() || !email.trim()}>{busy ? a.sending : a.send}</button>
        </div>
      {/if}
    </form>
  {/if}
  <button type="button" class="fab" class:quiet={open} aria-expanded={open} onclick={toggle}>{a.button}</button>
</div>

<style>
  .askus { position: fixed; right: 22px; bottom: 22px; z-index: 40; display: flex; flex-direction: column; align-items: flex-end; gap: 12px; }
  .fab { border: 0; border-radius: 999px; background: var(--primary); color: #fff; font: inherit; font-weight: 600; font-size: 1rem; padding: 12px 22px; min-height: 48px; cursor: pointer;
    box-shadow: 4px 4px 0 var(--accent), 0 6px 20px rgb(91 61 245 / 0.25); animation: pulse 2.4s ease-in-out infinite; }
  .fab:hover { background: var(--primary-ink); }
  .fab.quiet { animation: none; }
  @keyframes pulse {
    0%, 100% { transform: scale(1); box-shadow: 4px 4px 0 var(--accent), 0 0 0 0 rgb(91 61 245 / 0.35); }
    50% { transform: scale(1.04); box-shadow: 4px 4px 0 var(--accent), 0 0 0 12px rgb(91 61 245 / 0); }
  }
  @media (prefers-reduced-motion: reduce) { .fab { animation: none; } }
  .panel { width: min(360px, calc(100vw - 44px)); background: #fff; border: 1px solid var(--line); border-radius: 14px; padding: 18px 20px;
    box-shadow: 0 12px 40px rgb(28 27 34 / 0.16); display: flex; flex-direction: column; gap: 8px; }
  .panel h2 { margin: 0; font-size: 1.15rem; }
  .panel p { margin: 0; }
  .small { font-size: 0.92rem; }
  .tiny { font-size: 0.8rem; }
  label { font-size: 0.9rem; font-weight: 600; }
  input, textarea { width: 100%; box-sizing: border-box; font: inherit; }
  textarea { resize: vertical; }
  .acts { display: flex; gap: 8px; justify-content: flex-end; margin-top: 4px; }
  .error { color: #b3261e; font-size: 0.9rem; }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); }
  .trap { position: absolute; left: -9999px; width: 1px; height: 1px; overflow: hidden; }
</style>
