<!-- The waiting-list form: email, optional kind of venue, one button. The API
     emails a link to confirm (double opt-in). -->
<script>
  import { path } from '#lib/site.js';

  let { lang, c, id = 'waitlist' } = $props();
  const f = $derived(c.form);
  const kinds = ['bowling', 'minigolf', 'activity', 'party', 'restaurant', 'other'];

  let email = $state('');
  let kind = $state('');
  let website = $state(''); // honeypot: people never see it
  let busy = $state(false);
  let sent = $state('');
  let error = $state('');

  async function submit(e) {
    e.preventDefault();
    if (busy) return;
    busy = true;
    error = '';
    try {
      const res = await fetch('/v1/waitlist', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email: email.trim(), lang, kind, source: location.pathname, website }),
      });
      if (res.status === 202) sent = email.trim();
      else if (res.status === 400) error = f.badEmail;
      else if (res.status === 429 || res.status === 503) error = f.slow;
      else error = f.failed;
    } catch {
      error = f.failed;
    } finally {
      busy = false;
    }
  }
</script>

{#if sent}
  <div class="sent" role="status">
    <p class="big">{f.sent(sent)}</p>
    <p class="muted">{f.sentHint}</p>
    <button type="button" class="again" onclick={() => { sent = ''; email = ''; }}>{f.again}</button>
  </div>
{:else}
  <form onsubmit={submit} novalidate>
    <div class="row">
      <div class="field grow">
        <label for="{id}-email">{f.email}</label>
        <input id="{id}-email" type="email" autocomplete="email" inputmode="email" placeholder={f.placeholder} required maxlength="254" bind:value={email} />
      </div>
      <div class="field">
        <label for="{id}-kind">{f.kind}</label>
        <select id="{id}-kind" bind:value={kind}>
          <option value="">{f.kindNone}</option>
          {#each kinds as k (k)}<option value={k}>{f.kinds[k]}</option>{/each}
        </select>
      </div>
    </div>
    <div class="trap" aria-hidden="true">
      <label for="{id}-website">Website</label>
      <input id="{id}-website" tabindex="-1" autocomplete="off" bind:value={website} />
    </div>
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <div class="go">
      <button class="btn primary" type="submit" disabled={busy}>{busy ? f.sending : f.submit}</button>
      <p class="small muted consent">{f.consent} {f.consentMore} <a href={path('privacy', lang)}>{f.privacy}</a>.</p>
    </div>
  </form>
{/if}

<style>
  .row { display: flex; gap: 16px; flex-wrap: wrap; }
  .field { min-width: 220px; }
  .grow { flex: 1 1 320px; }
  .trap { position: absolute; left: -9999px; width: 1px; height: 1px; overflow: hidden; }
  .go { display: flex; gap: 20px; align-items: flex-start; margin-top: 16px; flex-wrap: wrap; }
  .go .btn { flex: none; }
  .consent { flex: 1 1 300px; margin: 0; }
  .error { color: var(--bad); margin: 12px 0 0; }
  .sent .big { font-size: 1.25rem; font-weight: 600; margin-bottom: 6px; }
  .again { background: none; border: 0; padding: 0; font: inherit; color: var(--primary-ink); text-decoration: underline; cursor: pointer; }
</style>
