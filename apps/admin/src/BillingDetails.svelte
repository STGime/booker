<script>
  // Who the venue's invoices are made out to: company, name, address,
  // country and VAT number (with VAT on, an EU business outside Estonia
  // with a VAT number pays no VAT: reverse charge). Needed before the
  // first payment (ask: it was just asked for). Saves through the API;
  // onSaved gets the new billing view.
  let { client, t, lang, info, ask = false, errText = (e) => e.message, onSaved = () => {} } = $props();

  // the EU, then the neighbours venues are most likely in
  const CODES = ['AT', 'BE', 'BG', 'HR', 'CY', 'CZ', 'DK', 'EE', 'FI', 'FR', 'DE', 'GR', 'HU', 'IE', 'IT', 'LV', 'LT', 'LU', 'MT', 'NL',
    'PL', 'PT', 'RO', 'SK', 'SI', 'ES', 'SE', 'CH', 'GB', 'IS', 'LI', 'NO', 'US'];
  const names = $derived.by(() => {
    let dn;
    try { dn = new Intl.DisplayNames([lang || 'en'], { type: 'region' }); } catch { dn = null; }
    return CODES.map((c) => ({ code: c, name: dn?.of(c) || c })).sort((a, b) => a.name.localeCompare(b.name, lang));
  });

  // saved details, else the venue's name and address to start from
  const start = () => {
    const d = info?.details || {};
    const has = d.name || d.company || d.street || d.city;
    return { ...(has ? d : { ...(info?.suggest || {}), country: d.country || info?.suggest?.country || '', vatId: d.vatId || '' }) };
  };
  let f = $state(start());
  let busy = $state(false);
  let err = $state('');
  let saved = $state(false);
  let form = $state(null);
  const KEYS = ['company', 'name', 'street', 'zip', 'city', 'country', 'vatId'];
  const norm = (k, v) => (k === 'vatId' ? (v || '').replace(/[\s.-]/g, '').toUpperCase() : (v || '').trim());
  const dirty = $derived(KEYS.some((k) => norm(k, f[k]) !== norm(k, info?.details?.[k])));
  const complete = $derived((f.name?.trim() || f.company?.trim()) && f.street?.trim() && f.zip?.trim() && f.city?.trim() && f.country);

  // asked before paying: the form comes into view
  export function focus() {
    if (typeof form?.scrollIntoView === 'function') form.scrollIntoView({ behavior: 'smooth', block: 'center' });
    form?.querySelector('input')?.focus();
  }

  async function save(e) {
    e.preventDefault();
    if (!complete) { err = t('billingDetailsNeeded'); return; }
    busy = true;
    err = '';
    saved = false;
    try {
      const r = await client.billingDetails(Object.fromEntries(KEYS.map((k) => [k, f[k] || ''])));
      f = { ...r.details };
      saved = true;
      onSaved(r);
    } catch (x) {
      err = x?.code === 'invalid_vat_id' ? t('billingVatIdInvalid') : errText(x);
    } finally {
      busy = false;
    }
  }
</script>

<form class="details" class:ask onsubmit={save} bind:this={form}>
  <h4>{t('billingDetails')}</h4>
  {#if ask}<p class="note" role="status">{t('billingDetailsFirst')}</p>{:else}<p class="hint">{t('billingDetailsHint')}</p>{/if}
  <div class="grid">
    <label class="wide">{t('billingCompany')} <input bind:value={f.company} maxlength="120" autocomplete="organization" /></label>
    <label class="wide">{t('billingName')} <input bind:value={f.name} maxlength="120" autocomplete="name" /></label>
    <label class="wide">{t('billingStreet')} <input bind:value={f.street} maxlength="160" autocomplete="street-address" /></label>
    <label>{t('billingZip')} <input bind:value={f.zip} maxlength="16" autocomplete="postal-code" /></label>
    <label>{t('billingCity')} <input bind:value={f.city} maxlength="80" autocomplete="address-level2" /></label>
    <label>{t('country')}
      <select bind:value={f.country}>
        <option value="">–</option>
        {#each names as c (c.code)}<option value={c.code}>{c.name}</option>{/each}
      </select>
    </label>
    <label>{t('billingVatId')}
      <input class="vat" bind:value={f.vatId} maxlength="20" autocomplete="off" spellcheck="false" placeholder={t('billingVatIdPlaceholder')} />
    </label>
  </div>
  <button type="submit" class:primary={ask} disabled={busy || !dirty}>{t('save')}</button>
  {#if err}<p class="error" role="alert">{err}</p>{/if}
  {#if saved && !dirty}<p class="msg" role="status">{t('saved')}</p>{/if}
</form>

<style>
  .details { margin: 18px 0 8px; max-width: 620px; }
  .details.ask { border: 2px solid var(--primary); border-radius: 12px; padding: 14px 16px; }
  .details h4 { margin: 0 0 4px; }
  .grid { display: grid; grid-template-columns: 1fr 1fr; gap: 10px 14px; margin: 8px 0 12px; }
  .grid label { display: flex; flex-direction: column; gap: 4px; }
  .grid .wide { grid-column: 1 / -1; }
  .grid input, .grid select { height: 42px; min-height: 42px; box-sizing: border-box; margin: 0; width: 100%; }
  .vat { text-transform: uppercase; }
  .note { background: var(--paper-2, #f4f2ee); padding: 10px 12px; border-radius: 8px; }
  @media (max-width: 520px) { .grid { grid-template-columns: 1fr; } }
</style>
