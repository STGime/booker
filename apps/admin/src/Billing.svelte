<script>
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

  async function load() {
    try {
      info = await client.billing();
    } catch (e) {
      err = errText(e);
    }
  }
  load();

  const money = (cents, cur) => new Intl.NumberFormat(lang === 'de' ? 'de-DE' : 'en-IE', { style: 'currency', currency: cur || 'EUR' }).format(cents / 100);
  // a price's VAT (prices[tier] of the billing view, VAT on)
  const vatLine = (pr, cur) => pr.reverseCharge ? t('vatReverseCharge')
    : pr.vat ? t('vatIncluded', { net: money(pr.net, cur), rate: new Intl.NumberFormat(lang === 'de' ? 'de-DE' : 'en-IE', { maximumFractionDigits: 2 }).format(pr.rate / 100) + ' %', vat: money(pr.vat, cur) })
    : t('vatNone');
  const day = (iso) => {
    if (!iso) return '';
    const [y, m, d] = new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(iso)).split('-');
    return lang === 'de' ? `${d}.${m}.${y}` : `${d}/${m}/${y}`;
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
      err = e?.code === 'billing_offline' ? t('paywallOffline', { email: brand.supportEmail }) : errText(e);
    } finally {
      busy = false;
      confirmCancel = false;
    }
  }
</script>

<section aria-labelledby="bill-h">
  <h3 id="bill-h">{t('billingTitle')}</h3>
  {#if !info}
    {#if err}<p class="error" role="alert">{err}</p>{:else}<p class="muted">{t('loading')}</p>{/if}
  {:else}
    <dl class="facts">
      <dt>{t('plan')}</dt>
      <dd>{info.plan === 'paid' ? (info.tier ? tierName(info.tier) : t('plan_paid')) : t('plan_trial')}</dd>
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
      <div class="tiers">
        {#each info.tiers as x}
          {@const pr = info.vat ? info.prices?.[x.tier] : null}
          <div class="tier">
            <h4>{tierName(x.tier)}</h4>
            <p class="price">{money(pr ? pr.gross : x.amount, x.currency)} <span class="muted">{t('perMonth')}</span></p>
            {#if pr}<p class="muted small">{vatLine(pr, x.currency)}</p>{/if}
            <p class="muted">{t(`tierLead_${x.tier}`)}</p>
            <button class="primary" disabled={busy} onclick={() => go(() => client.billingCheckout(x.tier, lang))}>{t('paywallChoose', { tier: tierName(x.tier) })}</button>
          </div>
        {/each}
      </div>
      <p class="hint">{t(info.vat ? 'paywallVatOn' : 'paywallVat')}</p>
    {:else if info.canceledAt}
      <p>{t('billingCancelled', { date: day(info.paidUntil) })}</p>
      <button class="primary" disabled={busy} onclick={() => go(() => client.billingResume())}>{t('billingResume')}</button>
    {:else}
      <div class="buttons">
        <button disabled={busy} onclick={() => go(() => client.billingMethod(lang))}>{t('billingMethod')}</button>
        {#if !confirmCancel}
          <button class="danger ghost" disabled={busy} onclick={() => (confirmCancel = true)}>{t('billingCancel')}</button>
        {:else}
          <span>{t('billingCancelConfirm', { date: day(info.paidUntil) })}</span>
          <button class="danger" disabled={busy} onclick={() => go(() => client.billingCancel())}>{t('billingCancelYes')}</button>
          <button disabled={busy} onclick={() => (confirmCancel = false)}>{t('cancel')}</button>
        {/if}
      </div>
    {/if}
    {#if err}<p class="error" role="alert">{err}</p>{/if}
    {#if msg}<p class="msg" role="status">{msg}</p>{/if}

    <BillingDetails {client} {t} {lang} {info} {errText} onSaved={(r) => (info = r)} />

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
  .buttons { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
  .pays { border-collapse: collapse; margin-top: 6px; min-width: 420px; font-size: 0.92rem; }
  .pays th { text-align: left; font-size: 0.75rem; text-transform: uppercase; color: var(--muted); padding: 6px 14px 6px 0; }
  .pays td { padding: 6px 14px 6px 0; border-top: 1px solid var(--line); }
  .pays .num { text-align: right; }
</style>
