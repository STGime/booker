<script>
  // The venue's billing country and VAT number (invoices; with VAT on, an
  // EU business outside Estonia with a VAT number pays no VAT: reverse
  // charge). Saves through the API; onSaved gets the new billing view.
  let { client, t, lang, info, errText = (e) => e.message, onSaved = () => {} } = $props();

  // the EU, then the neighbours venues are most likely in
  const CODES = ['AT', 'BE', 'BG', 'HR', 'CY', 'CZ', 'DK', 'EE', 'FI', 'FR', 'DE', 'GR', 'HU', 'IE', 'IT', 'LV', 'LT', 'LU', 'MT', 'NL',
    'PL', 'PT', 'RO', 'SK', 'SI', 'ES', 'SE', 'CH', 'GB', 'IS', 'LI', 'NO', 'US'];
  const names = $derived.by(() => {
    let dn;
    try { dn = new Intl.DisplayNames([lang || 'en'], { type: 'region' }); } catch { dn = null; }
    return CODES.map((c) => ({ code: c, name: dn?.of(c) || c })).sort((a, b) => a.name.localeCompare(b.name, lang));
  });

  let country = $state(info?.country || '');
  let vatId = $state(info?.vatId || '');
  let busy = $state(false);
  let err = $state('');
  let saved = $state(false);
  const dirty = $derived(country !== (info?.country || '') || vatId.replace(/[\s.-]/g, '').toUpperCase() !== (info?.vatId || ''));

  async function save(e) {
    e.preventDefault();
    busy = true;
    err = '';
    saved = false;
    try {
      const r = await client.billingDetails({ country, vatId });
      vatId = r.vatId || '';
      country = r.country || '';
      saved = true;
      onSaved(r);
    } catch (x) {
      err = x?.code === 'invalid_vat_id' ? t('billingVatIdInvalid') : errText(x);
    } finally {
      busy = false;
    }
  }
</script>

<form class="details" onsubmit={save}>
  <h4>{t('billingDetails')}</h4>
  <p class="hint">{t('billingDetailsHint')}</p>
  <div class="row">
    <label>{t('country')}
      <select bind:value={country}>
        <option value="">–</option>
        {#each names as c (c.code)}<option value={c.code}>{c.name}</option>{/each}
      </select>
    </label>
    <label>{t('billingVatId')}
      <input bind:value={vatId} maxlength="20" autocomplete="off" spellcheck="false" placeholder={t('billingVatIdPlaceholder')} />
    </label>
    <button type="submit" disabled={busy || !dirty}>{t('save')}</button>
  </div>
  {#if err}<p class="error" role="alert">{err}</p>{/if}
  {#if saved && !dirty}<p class="msg" role="status">{t('saved')}</p>{/if}
</form>

<style>
  .details { margin: 18px 0 8px; max-width: 620px; }
  .details h4 { margin: 0 0 4px; }
  .row { display: flex; gap: 12px; align-items: flex-end; flex-wrap: wrap; }
  .row label { display: flex; flex-direction: column; gap: 4px; }
  .row input { width: 19ch; text-transform: uppercase; }
  /* select, field and button the same height, on one line */
  .row select, .row input, .row button { height: 42px; min-height: 42px; box-sizing: border-box; margin: 0; }
</style>
