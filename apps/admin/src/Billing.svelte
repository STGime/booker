<script>
  import { locale, numDate } from './lib/lang.js';
  // The venue's plan and payments (admins): choose a plan, pay what's
  // overdue, change the payment method, cancel or resume, past payments.
  import brand from '../../../packages/brand/brand.json';
  import BillingDetails from './BillingDetails.svelte';

  let { client, t, lang, tz = 'Europe/Berlin', errText = (e) => e.message } = $props();

  let info = $state(null);
  let busy = $state(false);
  let err = $state('');
  let msg = $state('');
  let confirmCancel = $state(false);
  // cancelling from a higher tier: first the offer of a cheaper one
  let offerLower = $state(false);
  // a tier switch waiting for "yes" (its id)
  let switchTo = $state('');
  // a plan chosen before the billing details were complete: paid for
  // once they are saved
  let pendingTier = $state('');
  let details = $state(null);
  function checkout(tier) {
    if (!info.detailsComplete) {
      pendingTier = tier;
      details?.focus();
      return;
    }
    pendingTier = '';
    go(() => client.billingCheckout(tier, lang));
  }
  function detailsSaved(r) {
    info = r;
    if (pendingTier && r.detailsComplete) checkout(pendingTier);
  }

  async function load() {
    try {
      info = await client.billing();
    } catch (e) {
      err = errText(e);
    }
  }
  load();

  const money = (cents, cur) => new Intl.NumberFormat(locale(lang, 'en-IE'), { style: 'currency', currency: cur || 'EUR' }).format(cents / 100);
  // a price's VAT (prices[tier] of the billing view, VAT on)
  const vatLine = (pr, cur) => pr.reverseCharge ? t('vatReverseCharge')
    : pr.vat ? t('vatIncluded', { net: money(pr.net, cur), rate: new Intl.NumberFormat(locale(lang, 'en-IE'), { maximumFractionDigits: 2 }).format(pr.rate / 100) + ' %', vat: money(pr.vat, cur) })
    : t('vatNone');
  const day = (iso) => {
    if (!iso) return '';
    const [y, m, d] = new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(iso)).split('-');
    return numDate(y, m, d, lang);
  };
  const tierName = (x) => t(`tier_${x}`);

  async function invoice(inv) {
    try {
      const blob = await client.invoicePdf(inv.number);
      const url = URL.createObjectURL(blob);
      Object.assign(document.createElement('a'), { href: url, download: `${inv.no}.pdf` }).click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (e) {
      err = errText(e);
    }
  }

  async function go(fn) {
    busy = true;
    err = msg = '';
    try {
      const r = await fn();
      if (r?.url) { location.href = r.url; return; }
      if (r) info = r;
    } catch (e) {
      err = e?.code === 'billing_offline' ? t('paywallOffline', { email: brand.supportEmail }) : e?.code === 'billing_details_missing' ? t('billingDetailsNeeded') : errText(e);
    } finally {
      busy = false;
      confirmCancel = offerLower = false;
      switchTo = '';
    }
  }

  // tiers are listed cheapest first
  const rank = (id) => info.tiers.findIndex((x) => x.tier === id);
  const tierOf = (id) => info.tiers.find((x) => x.tier === id);
  const priceOf = (id) => {
    const x = tierOf(id);
    return money(info.vat && info.prices?.[id] ? info.prices[id].gross : x.amount, x.currency);
  };
  // a cheaper tier to offer instead of cancelling
  const lower = $derived(info?.subscribed && info.tier ? info.tiers.filter((x) => rank(x.tier) < rank(info.tier)).at(-1)?.tier || '' : '');
  // a plan we set up (paid, nothing subscribed): no payments
  const granted = $derived(info?.plan === 'paid' && !info.subscribed);

  function startCancel() {
    if (lower && !offerLower) offerLower = true;
    else { offerLower = false; confirmCancel = true; }
  }
  async function switchTier(id) {
    await go(() => client.billingTier(id));
    if (!err) msg = t('billingTierChanged', { tier: tierName(id) });
  }
</script>

<section aria-labelledby="bill-h">
  <h3 id="bill-h">{t('billingTitle')}</h3>
  {#if !info}
    {#if err}<p class="error" role="alert">{err}</p>{:else}<p class="muted">{t('loading')}</p>{/if}
  {:else}
    <p class="current">{t('billingCurrentPlan')} <strong class="pill">{info.plan === 'paid' ? (info.tier ? tierName(info.tier) : t('plan_paid')) : t('plan_trial')}</strong></p>
    <dl class="facts">
      {#if info.plan !== 'paid' && info.trialEnds}<dt>{t('trialEndsCol')}</dt><dd>{day(info.trialEnds)}</dd>{/if}
      {#if info.subscribed && info.paidUntil}
        <dt>{info.canceledAt ? t('billingEndsOn') : t('billingNextCharge')}</dt><dd>{day(info.paidUntil)}</dd>
      {/if}
      {#if info.access.state === 'grace'}<dt>{t('billingOverdue')}</dt><dd class="bad">{t('billingLocksOn', { date: day(info.access.lockAt) })}</dd>{/if}
    </dl>

    {#if !info.online}
      <p class="note">{t('paywallOffline', { email: brand.supportEmail })}</p>
    {:else if info.access.state === 'grace' || info.access.state === 'locked'}
      <button class="primary" disabled={busy} onclick={() => go(() => client.billingPayNow(lang))}>{t('paywallPayNow')}</button>
      <p class="hint">{t('paywallPayNowHint')}</p>
    {:else if !info.subscribed || info.canceledAt && info.access.state === 'frozen'}
      {#if granted && !info.canceledAt}<p class="note">{t('billingGranted')}</p>{/if}
      <div class="tiers">
        {#each info.tiers.filter((x) => !(granted && x.tier === info.tier)) as x}
          {@const pr = info.vat ? info.prices?.[x.tier] : null}
          <div class="tier">
            <h4>{tierName(x.tier)}</h4>
            <p class="price">{money(pr ? pr.gross : x.amount, x.currency)} <span class="muted">{t('perMonth')}</span></p>
            {#if pr}<p class="muted small">{vatLine(pr, x.currency)}</p>{/if}
            <p class="muted">{t(`tierLead_${x.tier}`)}</p>
            <button class="primary" disabled={busy} onclick={() => checkout(x.tier)}>{granted && info.tier && rank(x.tier) > rank(info.tier) ? t('billingUpgrade', { tier: tierName(x.tier) }) : t('paywallChoose', { tier: tierName(x.tier) })}</button>
          </div>
        {/each}
      </div>
      <p class="hint">{t(info.vat ? 'paywallVatOn' : 'paywallVat')}</p>
    {:else if info.canceledAt}
      <p>{t('billingCancelled', { date: day(info.paidUntil) })}</p>
      <button class="primary" disabled={busy} onclick={() => go(() => client.billingResume())}>{t('billingResume')}</button>
    {:else}
      <div class="buttons">
        {#each info.tiers.filter((x) => x.tier !== info.tier) as x}
          <button class={rank(x.tier) > rank(info.tier) ? 'primary' : ''} disabled={busy} onclick={() => { switchTo = x.tier; confirmCancel = offerLower = false; }}>
            {rank(x.tier) > rank(info.tier) ? t('billingUpgrade', { tier: tierName(x.tier) }) : t('billingDowngrade', { tier: tierName(x.tier) })}
          </button>
        {/each}
        <button disabled={busy} onclick={() => go(() => client.billingMethod(lang))}>{t('billingMethod')}</button>
        <button class="danger ghost" disabled={busy} onclick={() => { switchTo = ''; startCancel(); }}>{t('billingCancel')}</button>
      </div>
      {#if switchTo}
        <div class="confirm" role="group">
          <p>{t(rank(switchTo) > rank(info.tier) ? 'billingUpgradeConfirm' : 'billingDowngradeConfirm', { tier: tierName(switchTo), date: day(info.paidUntil), price: priceOf(switchTo) })}</p>
          <div class="buttons">
            <button class="primary" disabled={busy} onclick={() => switchTier(switchTo)}>{t('billingSwitchYes')}</button>
            <button disabled={busy} onclick={() => (switchTo = '')}>{t('cancel')}</button>
          </div>
        </div>
      {:else if offerLower}
        <div class="confirm" role="group">
          <p>{t('billingKeepOffer', { tier: tierName(lower), price: priceOf(lower) })}</p>
          <div class="buttons">
            <button class="primary" disabled={busy} onclick={() => switchTier(lower)}>{t('billingDowngrade', { tier: tierName(lower) })}</button>
            <button class="danger ghost" disabled={busy} onclick={startCancel}>{t('billingCancelAnyway')}</button>
            <button disabled={busy} onclick={() => (offerLower = false)}>{t('billingKeep', { tier: tierName(info.tier) })}</button>
          </div>
        </div>
      {:else if confirmCancel}
        <div class="confirm" role="group">
          <p>{t('billingCancelConfirm', { date: day(info.paidUntil) })}</p>
          <div class="buttons">
            <button class="danger" disabled={busy} onclick={() => go(() => client.billingCancel())}>{t('billingCancelYes')}</button>
            <button disabled={busy} onclick={() => (confirmCancel = false)}>{t('cancel')}</button>
          </div>
        </div>
      {/if}
    {/if}
    {#if err}<p class="error" role="alert">{err}</p>{/if}
    {#if msg}<p class="msg" role="status">{msg}</p>{/if}

    <BillingDetails bind:this={details} {client} {t} {lang} {info} ask={!!pendingTier} {errText} onSaved={detailsSaved} />

    {#if info.payments.length}
      <h4>{t('billingPayments')}</h4>
      <table class="pays">
        <thead><tr><th>{t('date')}</th><th>{t('billingWhat')}</th><th class="num">{t('billingAmount')}</th><th>{t('billingStatus')}</th><th>{t('billingInvoice')}</th></tr></thead>
        <tbody>
          {#each info.payments as p (p.id)}
            <tr>
              <td>{day(p.paidAt || p.createdAt)}</td>
              <td>{tierName(p.tier)}</td>
              <td class="num">{money(p.amount, p.currency)}</td>
              <td class:bad={p.status === 'failed' || p.status === 'charged_back'}>{t(`payStatus_${p.status}`)}</td>
              <td>{#if p.invoice}<button class="link" onclick={() => invoice(p.invoice)}>{p.invoice.no}</button>{:else}–{/if}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  {/if}
</section>

<style>
  .current { margin: 12px 0 4px; display: flex; align-items: center; gap: 10px; }
  .pill { background: var(--primary); color: #fff; border-radius: 999px; padding: 3px 12px; font-size: 0.95rem; }
  .facts { display: grid; grid-template-columns: max-content 1fr; gap: 6px 18px; margin: 12px 0 16px; }
  .facts dt { color: var(--muted); }
  .facts dd { margin: 0; }
  .bad { color: #b3261e; }
  .note { background: var(--paper-2, #f4f2ee); padding: 10px 12px; border-radius: 8px; }
  .tiers { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 14px; margin: 12px 0 8px; max-width: 620px; }
  .tier { border: 1px solid var(--line); border-radius: 12px; padding: 16px; display: flex; flex-direction: column; gap: 6px; }
  .tier h4 { margin: 0; }
  .small { font-size: 0.85rem; margin: 0; }
  .price { font-size: 1.3rem; font-weight: 600; margin: 0; }
  .tier button { margin-top: auto; }
  .confirm { margin-top: 12px; padding: 12px 14px; border: 1px solid var(--line); border-radius: 10px; max-width: 620px; }
  .confirm p { margin: 0 0 10px; }
  .buttons { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
  .pays { border-collapse: collapse; margin-top: 6px; min-width: 420px; font-size: 0.92rem; }
  .pays th { text-align: left; font-size: 0.75rem; text-transform: uppercase; color: var(--muted); padding: 6px 14px 6px 0; }
  .pays td { padding: 6px 14px 6px 0; border-top: 1px solid var(--line); }
  .pays .num { text-align: right; }
</style>
