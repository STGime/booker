<script>
  // The data processing agreement (Art. 28 GDPR): read it on the site,
  // accept the current version (admins); who accepted which version when.
  import brand from '../../../packages/brand/brand.json';

  let { client, t, lang, tz = 'Europe/Berlin', errText = (e) => e.message } = $props();

  let info = $state(null);
  let busy = $state(false);
  let err = $state('');
  let read = $state(false);

  async function load() {
    try {
      info = await client.dpa();
    } catch (e) {
      err = errText(e);
    }
  }
  load();

  const url = $derived(`https://${brand.domain}${lang === 'de' ? '/de/avv' : '/dpa'}`);
  const day = (iso) => {
    const [y, m, d] = new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(iso)).split('-');
    return lang === 'de' ? `${d}.${m}.${y}` : `${d}/${m}/${y}`;
  };

  async function accept() {
    busy = true;
    err = '';
    try {
      info = await client.dpaAccept(info.version);
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
</script>

<section aria-labelledby="dpa-h">
  <h3 id="dpa-h">{t('dpaTitle')}</h3>
  <p>{t('dpaLead', { product: brand.name })}</p>
  <p><a href={url} target="_blank" rel="noopener">{t('dpaRead')}</a></p>
  {#if !info}
    {#if err}<p class="error" role="alert">{err}</p>{:else}<p class="muted">{t('loading')}</p>{/if}
  {:else if info.current}
    <p class="ok" role="status">{t('dpaAccepted', { date: day(info.acceptedAt), by: info.acceptedBy })}</p>
  {:else}
    {#if info.accepted}<p class="note">{t('dpaNewVersion', { date: day(info.acceptedAt) })}</p>{/if}
    <label class="check"><input type="checkbox" bind:checked={read} /> {t('dpaConfirm')}</label>
    <button class="primary" disabled={busy || !read} onclick={accept}>{t('dpaAccept')}</button>
    {#if err}<p class="error" role="alert">{err}</p>{/if}
  {/if}
</section>

<style>
  section { max-width: 680px; }
  .ok { color: #1b7f3b; }
  .note { background: var(--paper-2, #f4f2ee); padding: 10px 12px; border-radius: 8px; }
  .check { display: flex; gap: 8px; align-items: flex-start; margin: 10px 0; }
</style>
