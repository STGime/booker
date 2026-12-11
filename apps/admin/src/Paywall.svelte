<script>
  import { locale } from './lib/lang.js';
  // A closed venue (trial over, cancelled plan ended, payment overdue past
  // the grace days): its team sees only this. Admins choose a plan or pay;
  // the others are asked to tell an admin. Data and bookings are kept.
  import brand from '../../../packages/brand/brand.json';
  import BillingDetails from './BillingDetails.svelte';
  import BookingsExport from './BookingsExport.svelte';

  let { client, t, lang, venue, isAdmin, errText = (e) => e.message, onPaid = () => {}, onSignOut = () => {} } = $props();

  let info = $state(null);
  let busy = $state(false);
  let err = $state('');

  async function loadInfo() {
    if (!isAdmin) return;
    try {
      info = await client.billing();
    } catch (e) {
      err = errText(e);
    }
  }
  loadInfo();

  const reason = $derived(venue?.access?.reason || 'trial_ended');
  const money = (cents, cur) => new Intl.NumberFormat(locale(lang, 'en-IE'), { style: 'currency', currency: cur || 'EUR' }).format(cents / 100);
  // a price's VAT (prices[tier] of the billing view, VAT on)
  const vatLine = (pr, cur) => pr.reverseCharge ? t('vatReverseCharge')
    : pr.vat ? t('vatIncluded', { net: money(pr.net, cur), rate: new Intl.NumberFormat(locale(lang, 'en-IE'), { maximumFractionDigits: 2 }).format(pr.rate / 100) + ' %', vat: money(pr.vat, cur) })
    : t('vatNone');

  async function choose(tier) {
    busy = true;
    err = '';
    try {
      const r = reason === 'payment_failed' ? await client.billingPayNow(lang) : await client.billingCheckout(tier, lang);
      if (r?.url) location.href = r.url;
      else onPaid();
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
</script>

<section class="paywall" aria-labelledby="pw-h">
  <h2 id="pw-h">{t(`paywall_${reason}_title`, { venue: venue?.name })}</h2>
  <p>{t(`paywall_${reason}_text`, { venue: venue?.name })}</p>
  <p class="muted">{t('paywallKept')}</p>

  {#if !isAdmin}
    <p class="note">{t('paywallAskAdmin')}</p>
  {:else if info && !info.online}
    <p class="note">{t('paywallOffline', { email: brand.supportEmail })}</p>
  {:else if info && reason === 'payment_failed'}
    <div class="buttons"><button class="primary" disabled={busy} onclick={() => choose(info.tier)}>{t('paywallPayNow')}</button></div>
    <p class="hint">{t('paywallPayNowHint')}</p>
  {:else if info}
    <div class="tiers">
      {#each info.tiers as x}
        {@const pr = info.vat ? info.prices?.[x.tier] : null}
        <div class="tier" class:current={x.tier === info.tier}>
          <h3>{t(`tier_${x.tier}`)}</h3>
          <p class="price">{money(pr ? pr.gross : x.amount, x.currency)} <span class="muted">{t('perMonth')}</span></p>
          {#if pr}<p class="muted small">{vatLine(pr, x.currency)}</p>{/if}
          <p class="muted">{t(`tierLead_${x.tier}`)}</p>
          <button class="primary" disabled={busy} onclick={() => choose(x.tier)}>{t('paywallChoose', { tier: t(`tier_${x.tier}`) })}</button>
        </div>
      {/each}
    </div>
    <p class="hint">{t(info.vat ? 'paywallVatOn' : 'paywallVat')}</p>
    {#if info.vat}<BillingDetails {client} {t} {lang} {info} {errText} onSaved={(r) => (info = r)} />{/if}
  {/if}
  {#if err}<p class="error" role="alert">{err}</p>{/if}
  {#if isAdmin}
    <details class="data">
      <summary>{t('paywallData')}</summary>
      <p class="hint">{t('paywallDataHint')}</p>
      <BookingsExport {client} {lang} {t} today={new Date().toISOString().slice(0, 10)} />
    </details>
  {/if}
  <p><button class="link" onclick={onSignOut}>{t('signOut')}</button></p>
</section>

<style>
  .paywall { max-width: 720px; margin: 32px auto; padding: 28px; background: var(--paper, #fff); border: 1px solid var(--line); border-radius: 14px; }
  .paywall h2 { margin-top: 0; }
  .note { background: var(--paper-2, #f4f2ee); padding: 10px 12px; border-radius: 8px; }
  .tiers { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 14px; margin: 18px 0 8px; }
  .tier { border: 1px solid var(--line); border-radius: 12px; padding: 16px; display: flex; flex-direction: column; gap: 6px; }
  .tier.current { border-color: var(--primary, #5b3df5); }
  .tier h3 { margin: 0; }
  .small { font-size: 0.85rem; margin: 0; }
  .price { font-size: 1.4rem; font-weight: 600; margin: 0; }
  .tier button { margin-top: auto; }
  .buttons { margin: 16px 0 8px; }
  .data { margin: 18px 0 8px; }
</style>
