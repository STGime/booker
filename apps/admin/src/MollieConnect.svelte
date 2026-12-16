<script>
  import { numDate, pricingPath } from './lib/lang.js';
  import { ask } from './lib/dialog.svelte.js';
  import ProNote from './ProNote.svelte';
  // The venue's own Mollie account for guests' deposits (Mollie Connect):
  // connect (off to Mollie and back), see who and since when, disconnect.
  // Coming back from Mollie, ?mollie=… in the address says how it went.
  // Deposits online are a Pro feature (st.locked): below Pro, and in the
  // demo, the section stays with a note, and its button leads to the plan
  // (onUpgrade: Settings → Billing; without one, the website's prices).
  let { client, t, lang, tz, onUpgrade = null } = $props();
  function toPlans() {
    if (onUpgrade) onUpgrade();
    else window.open(pricingPath(lang), '_blank', 'noopener');
  }

  let st = $state(null);
  let busy = $state(false);
  let err = $state('');
  let msg = $state('');
  let msgOk = $state(true);

  async function load() {
    try {
      st = await client.mollie();
    } catch {
      st = null;
    }
  }
  load();

  // the result of the trip to Mollie, once (then out of the address)
  $effect(() => {
    const q = new URLSearchParams(globalThis.location?.search || '');
    const r = q.get('mollie');
    if (!r) return;
    msg = t(`mollieResult_${['connected', 'declined', 'no_profile'].includes(r) ? r : 'error'}`);
    msgOk = r === 'connected';
    q.delete('mollie');
    const rest = q.toString();
    try {
      history.replaceState(history.state, '', location.pathname + (rest ? '?' + rest : '') + location.hash);
    } catch {}
  });

  async function connect() {
    busy = true;
    err = '';
    try {
      const r = await client.mollieConnect(lang);
      if (r?.url) location.href = r.url;
    } catch (e) {
      err = e?.message || t('error');
      busy = false;
    }
  }

  async function disconnect() {
    if (!(await ask(t('mollieDisconnectConfirm'), { ok: t('mollieDisconnect') }))) return;
    busy = true;
    err = '';
    try {
      st = await client.mollieDisconnect();
      msg = '';
    } catch (e) {
      err = e?.message || t('error');
    } finally {
      busy = false;
    }
  }
  const day = (iso) => {
    if (!iso) return '';
    const [y, m, d] = new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(iso)).split('-');
    return numDate(y, m, d, lang);
  };
</script>

{#if st?.available}
  <section aria-labelledby="mollie-h">
    <h3 id="mollie-h">{t('mollieTitle')}</h3>
    {#if msg}<p class={msgOk ? 'msg' : 'error'} role="status">{msg}</p>{/if}
    {#if st.locked && !st.connected}
      <ProNote {t} text={t('proMollie')} />
      <p class="hint">{t('mollieIntro')}</p>
      <button class="primary" onclick={toPlans}>{t('mollieConnect')}</button>
    {:else if st.connected}
      {#if st.locked}<ProNote {t} text={t('proMollieConnected')} onUpgrade={onUpgrade || toPlans} />{/if}
      <p class="on">
        <strong>{t('mollieConnected', { org: st.orgName })}</strong>
        {#if st.testmode}<span class="pill">{t('mollieTest')}</span>{/if}
        <span class="muted small">{t('mollieSince', { date: day(st.connectedAt), who: st.connectedBy || '–' })}</span>
      </p>
      <button class="danger ghost" disabled={busy} onclick={disconnect}>{t('mollieDisconnect')}</button>
    {:else}
      {#if st.failed}<p class="error">{t('mollieFailed')}</p>{:else}<p class="hint">{t('mollieIntro')}</p>{/if}
      <button class="primary" disabled={busy} onclick={connect}>{t('mollieConnect')}</button>
      <p class="hint small">{t('mollieNoAccount')}</p>
    {/if}
    {#if err}<p class="error" role="alert">{err}</p>{/if}
  </section>
{/if}

<style>
  .on { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
  .pill { background: #fff4d6; color: #7a5600; border-radius: 999px; padding: 2px 10px; font-size: 0.85rem; }
  .small { font-size: 0.9rem; }
</style>
