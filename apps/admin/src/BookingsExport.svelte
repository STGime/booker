<script>
  // All bookings, or a period, as an Excel file (venue admins).
  import DateInput from '../../../packages/dateinput/DateInput.svelte';

  let { client, lang, t, today = '' } = $props();

  let all = $state(true);
  let from = $state('');
  let to = $state('');
  let cancelled = $state(false);
  let busy = $state(false);
  let err = $state('');

  const labels = $derived({ open: t('chooseDate'), prev: t('prevMonth'), next: t('nextMonth'), invalid: t('invalidDate') });
  const badRange = $derived(!all && from && to && to < from);

  async function go() {
    busy = true;
    err = '';
    try {
      const { blob, name } = await client.bookingsExport({ from: all ? '' : from, to: all ? '' : to, cancelled, lang });
      const url = URL.createObjectURL(blob);
      Object.assign(document.createElement('a'), { href: url, download: name }).click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (e) {
      const k = `err_${e?.code}`;
      err = t(k) !== k ? t(k) : e?.message || t('error');
    } finally {
      busy = false;
    }
  }
</script>

<section aria-labelledby="export-h">
  <h3 id="export-h">{t('exportTitle')}</h3>
  <p class="intro">{t('exportIntro')}</p>
  <fieldset>
    <legend>{t('exportRange')}</legend>
    <label class="opt"><input type="radio" name="export-range" checked={all} onchange={() => (all = true)} /> {t('exportAll')}</label>
    <label class="opt"><input type="radio" name="export-range" checked={!all} onchange={() => { all = false; from ||= today.slice(0, 8) + '01'; to ||= today; }} /> {t('exportPick')}</label>
    {#if !all}
      <div class="range">
        <div><span class="lbl">{t('exportFrom')}</span><DateInput bind:value={from} label={t('exportFrom')} {lang} {today} {labels} /></div>
        <div><span class="lbl">{t('exportTo')}</span><DateInput bind:value={to} label={t('exportTo')} {lang} {today} {labels} /></div>
      </div>
    {/if}
  </fieldset>
  <label class="opt"><input type="checkbox" bind:checked={cancelled} /> {t('exportCancelled')}</label>
  <div class="go">
    <button class="primary" disabled={busy || badRange} onclick={go}>{busy ? t('exportBusy') : t('exportGo')}</button>
    {#if err}<span class="err" role="alert">{err}</span>{/if}
  </div>
</section>

<style>
  section { margin-top: 28px; }
  h3 { margin: 0 0 6px; }
  .intro { color: var(--muted); font-size: 0.95rem; line-height: 1.5; margin: 0 0 14px; max-width: 72ch; }
  fieldset { border: 0; padding: 0; margin: 0 0 10px; display: flex; flex-direction: column; gap: 8px; }
  legend { font-size: 0.85rem; color: var(--muted); margin-bottom: 6px; }
  .opt { display: flex; align-items: center; gap: 10px; font-size: 0.95rem; color: var(--ink); }
  .opt input { width: 18px; height: 18px; margin: 0; }
  .range { display: flex; gap: 16px; flex-wrap: wrap; margin: 4px 0 0 28px; }
  .range > div { display: flex; flex-direction: column; gap: 4px; }
  .lbl { font-size: 0.85rem; color: var(--muted); }
  .go { display: flex; align-items: center; gap: 12px; margin-top: 14px; }
  .err { color: var(--bad); }
</style>
