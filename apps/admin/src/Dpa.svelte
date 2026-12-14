<script>
  import { locale, numDate } from './lib/lang.js';
  // The data processing agreement (Art. 28 GDPR): read it on the site,
  // accept the current version (admins); who accepted which version when.
  import brand from '../../../packages/brand/brand.json';

  let { client, t, lang, tz = 'Europe/Berlin', errText = (e) => e.message, onAccepted = () => {} } = $props();

  let info = $state(null);
  let busy = $state(false);
  let err = $state('');
  let read = $state(false);

  let log = $state(null);
  async function load() {
    try {
      log = await client.accessLog();
    } catch {
      log = [];
    }
    try {
      info = await client.dpa();
    } catch (e) {
      err = errText(e);
    }
  }
  load();

  const when = (iso) => new Intl.DateTimeFormat(locale(lang), { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: tz }).format(new Date(iso));
  const url = $derived(`https://${brand.domain}${({ de: '/de/avv', fr: '/fr/accord-traitement-donnees' })[lang] || '/dpa'}`);
  const day = (iso) => {
    const [y, m, d] = new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(iso)).split('-');
    return numDate(y, m, d, lang);
  };

  async function accept() {
    busy = true;
    err = '';
    try {
      info = await client.dpaAccept(info.version);
      onAccepted();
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

  <h3 class="logh">{t('accessLogTitle')}</h3>
  <p class="muted">{t('accessLogLead', { product: brand.name })}</p>
  {#if log === null}
    <p class="muted">{t('loading')}</p>
  {:else if !log.length}
    <p class="muted">{t('accessLogNone')}</p>
  {:else}
    <table class="log">
      <thead><tr><th>{t('accessLogWhen')}</th><th>{t('accessLogWho')}</th><th>{t('accessLogWhy')}</th></tr></thead>
      <tbody>
        {#each log as e (e.id)}<tr><td>{when(e.at)}</td><td>{e.email}</td><td>{e.reason}</td></tr>{/each}
      </tbody>
    </table>
  {/if}
</section>

<style>
  .logh { margin-top: 28px; }
  .log { border-collapse: collapse; font-size: 0.9rem; }
  .log th { text-align: left; font-size: 0.75rem; text-transform: uppercase; color: var(--muted); padding: 6px 14px 6px 0; }
  .log td { padding: 6px 14px 6px 0; border-top: 1px solid var(--line); vertical-align: top; }
  section { max-width: 680px; }
  .ok { color: #1b7f3b; }
  .note { background: var(--paper-2, #f4f2ee); padding: 10px 12px; border-radius: 8px; }
  .check { display: flex; gap: 8px; align-items: flex-start; margin: 10px 0; }
</style>
