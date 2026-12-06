<script>
  // Self-service signup: the user's own venue, started from a template
  // (four bowling lanes, one offer) to adapt in Settings.
  let { client, t, lang, onCreated = () => {}, onCancel = null } = $props();

  const zones = ['Europe/Berlin', 'Europe/Vienna', 'Europe/Zurich', 'Europe/Amsterdam', 'Europe/Brussels', 'Europe/Luxembourg', 'Europe/Paris',
    'Europe/Copenhagen', 'Europe/Stockholm', 'Europe/Oslo', 'Europe/Helsinki', 'Europe/Warsaw', 'Europe/Prague', 'Europe/Budapest',
    'Europe/Madrid', 'Europe/Lisbon', 'Europe/Rome', 'Europe/Dublin', 'Europe/London', 'Europe/Tallinn', 'Europe/Riga', 'Europe/Vilnius', 'Europe/Athens'];
  const guess = Intl.DateTimeFormat().resolvedOptions().timeZone;
  let name = $state('');
  let timeZone = $state(zones.includes(guess) ? guess : 'Europe/Berlin');
  let venueLang = $state(lang);
  let busy = $state(false);
  let err = $state('');

  async function submit(e) {
    e.preventDefault();
    busy = true;
    err = '';
    try {
      onCreated(await client.createVenue({ name: name.trim(), timeZone, lang: venueLang }));
    } catch (e) {
      const k = `err_${e?.code}`;
      err = t(k) !== k ? t(k) : t('error');
    } finally {
      busy = false;
    }
  }
</script>

<form class="card" onsubmit={submit}>
  <h2>{t('createVenue')}</h2>
  <p class="hint">{t('createVenueHint')}</p>
  <label>{t('venueName')} <input required maxlength="80" bind:value={name} /></label>
  <label>{t('timeZone')}
    <select bind:value={timeZone}>{#each zones as z}<option value={z}>{z.replace('Europe/', '').replace('_', ' ')}</option>{/each}</select>
  </label>
  <label>{t('venueLanguage')}
    <select bind:value={venueLang}><option value="de">Deutsch</option><option value="en">English</option></select>
  </label>
  <div class="row">
    <button class="primary" disabled={busy || !name.trim()}>{t('createVenue')}</button>
    {#if onCancel}<button type="button" onclick={onCancel}>{t('cancel')}</button>{/if}
  </div>
  {#if err}<p class="error" role="alert">{err}</p>{/if}
</form>

<style>
  .card { max-width: 420px; margin-top: 24px; display: flex; flex-direction: column; gap: 10px; background: #fff; padding: 20px; border-radius: 12px; }
  .card h2 { margin: 0; font-size: 1.1rem; }
  label { display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: #6b6878; }
  .row { display: flex; gap: 8px; }
  .hint { color: #6b6878; font-size: 0.85rem; margin: 0; }
  .error { color: #c62828; margin: 0; }
</style>
