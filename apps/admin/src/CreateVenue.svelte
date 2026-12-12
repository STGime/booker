<script>
  // Self-service signup as a short wizard: what kind of venue, a few facts,
  // size and opening hours. The server builds a working setup from the
  // chosen template, to adapt in Settings afterwards.
  import TimeInput from './TimeInput.svelte';
  import { weekdayName } from './lib/config.js';
  import { FRENCH } from './lib/lang.js';

  let { client, t, lang, onCreated = () => {}, onCancel = null } = $props();

  const zones = ['Europe/Berlin', 'Europe/Vienna', 'Europe/Zurich', 'Europe/Amsterdam', 'Europe/Brussels', 'Europe/Luxembourg', 'Europe/Paris',
    'Europe/Copenhagen', 'Europe/Stockholm', 'Europe/Oslo', 'Europe/Helsinki', 'Europe/Warsaw', 'Europe/Prague', 'Europe/Budapest',
    'Europe/Madrid', 'Europe/Lisbon', 'Europe/Rome', 'Europe/Dublin', 'Europe/London', 'Europe/Tallinn', 'Europe/Riga', 'Europe/Vilnius', 'Europe/Athens'];
  const guess = Intl.DateTimeFormat().resolvedOptions().timeZone;

  // the templates, with the defaults the server uses (fixture.Kinds,
  // defaultHours, MinOpen: shortest opening so every offer fits)
  const kinds = [
    { id: 'bowling', units: 6, opens: 14 * 60, closes: 23 * 60, minOpen: 120 },
    { id: 'party', units: 3, opens: 10 * 60, closes: 22 * 60, minOpen: 180 },
    { id: 'restaurant', units: 12, opens: 12 * 60, closes: 23 * 60, minOpen: 90 },
  ];
  const MAX_UNITS = 60;
  const days = [1, 2, 3, 4, 5, 6, 0]; // Monday first

  let step = $state(1);
  let kind = $state('');
  let name = $state('');
  let description = $state('');
  let timeZone = $state(zones.includes(guess) ? guess : 'Europe/Berlin');
  let venueLang = $state(lang);
  let units = $state(6);
  let opens = $state(14 * 60);
  let closes = $state(23 * 60);
  let closed = $state([]);
  let busy = $state(false);
  let err = $state('');

  function pick(k) {
    kind = k.id;
    units = k.units;
    opens = k.opens;
    closes = k.closes;
    step = 2;
  }
  const hhmm = (m) => `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
  const unitsOk = $derived(Number.isInteger(+units) && +units >= 1 && +units <= MAX_UNITS);
  const openSomeDay = $derived(closed.length < 7);
  // minutes open a day (a close before the open runs past midnight)
  const openFor = $derived(opens === closes % 1440 && closes !== 1440 ? 0 : ((closes - opens + 1440) % 1440) || 1440);
  const minOpen = $derived(kinds.find((k) => k.id === kind)?.minOpen || 0);
  const hoursOk = $derived(opens < 1440 && openFor >= minOpen);
  function toggleDay(d) {
    closed = closed.includes(d) ? closed.filter((x) => x !== d) : [...closed, d];
  }

  async function submit(e) {
    e.preventDefault();
    if (!unitsOk || !openSomeDay || !hoursOk) return;
    busy = true;
    err = '';
    try {
      onCreated(await client.createVenue({
        name: name.trim(), timeZone, lang: venueLang, kind, units: +units,
        opens: hhmm(opens), closes: hhmm(closes === 0 ? 1440 : closes), closedDays: closed, description: description.trim(),
      }));
    } catch (e) {
      const k = `err_${e?.code}`;
      err = t(k) !== k ? t(k) : e?.message || t('error');
    } finally {
      busy = false;
    }
  }
</script>

<div class="card">
  <p class="steps" aria-label={t('wizardStep', { n: step, of: 3 })}>{#each [1, 2, 3] as n}<span class:on={n <= step}></span>{/each}</p>
  {#if step === 1}
    <h2>{t('createVenue')}</h2>
    <p class="hint">{t('wizardKind')}</p>
    <div class="kinds">
      {#each kinds as k}
        <button type="button" class="kind" class:chosen={kind === k.id} onclick={() => pick(k)}>
          <strong>{t(`kind_${k.id}`)}</strong>
          <span>{t(`kindHint_${k.id}`)}</span>
        </button>
      {/each}
    </div>
    {#if onCancel}<div class="row"><button type="button" onclick={onCancel}>{t('cancel')}</button></div>{/if}
  {:else if step === 2}
    <h2>{t('wizardAbout')}</h2>
    <form onsubmit={(e) => { e.preventDefault(); step = 3; }}>
      <label>{t('venueName')} <input required maxlength="80" bind:value={name} /></label>
      <label>{t('wizardDescription')} <input maxlength="300" bind:value={description} placeholder={t('descriptionHint')} /></label>
      <label>{t('timeZone')}
        <select bind:value={timeZone}>{#each zones as z}<option value={z}>{z.replace('Europe/', '').replace('_', ' ')}</option>{/each}</select>
      </label>
      <label>{t('venueLanguage')}
        <select bind:value={venueLang}><option value="de">Deutsch</option><option value="en">English</option>{#if FRENCH}<option value="fr">Français</option>{/if}</select>
      </label>
      <div class="row">
        <button type="button" onclick={() => (step = 1)}>{t('back')}</button>
        <button class="primary" disabled={!name.trim()}>{t('wizardNext')}</button>
      </div>
    </form>
  {:else}
    <h2>{t('wizardSize')}</h2>
    <form onsubmit={submit}>
      <label>{t(`units_${kind}`)}
        <input type="number" min="1" max={MAX_UNITS} required bind:value={units} aria-invalid={!unitsOk} />
      </label>
      <fieldset>
        <legend>{t('wizardHours')}</legend>
        <div class="hours">
          <TimeInput bind:value={opens} label={t('opens')} invalidText={t('invalidTime')} step={15} />
          <span>–</span>
          <TimeInput bind:value={closes} label={t('closes')} invalidText={t('invalidTime')} step={15} />
        </div>
        <p class="hint">{t('wizardHoursHint')}</p>
        <div class="days">
          {#each days as d}
            <label class="day"><input type="checkbox" checked={!closed.includes(d)} onchange={() => toggleDay(d)} /> {weekdayName(d, lang)}</label>
          {/each}
        </div>
        {#if !hoursOk}<p class="error">{t('wizardHoursShort', { h: minOpen / 60 })}</p>{/if}
        {#if !openSomeDay}<p class="error">{t('wizardNoDay')}</p>{/if}
      </fieldset>
      <p class="hint">{t('wizardAfter')}</p>
      <div class="row">
        <button type="button" onclick={() => (step = 2)}>{t('back')}</button>
        <button class="primary" disabled={busy || !unitsOk || !openSomeDay || !hoursOk}>{busy ? t('creating') : t('createVenue')}</button>
      </div>
    </form>
  {/if}
  {#if err}<p class="error" role="alert">{err}</p>{/if}
</div>

<style>
  .card { max-width: 560px; margin: 48px auto 0; display: flex; flex-direction: column; gap: 10px; background: var(--card); border: 1px solid var(--line); padding: 26px 28px; border-radius: 14px; box-sizing: border-box; }
  .card h2 { margin: 0; font-size: 1.1rem; }
  form { display: flex; flex-direction: column; gap: 10px; }
  label { display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: var(--muted); }
  .row { display: flex; gap: 8px; justify-content: space-between; margin-top: 4px; }
  .hint { color: var(--muted); font-size: 0.85rem; margin: 0; }
  .error { color: var(--bad); margin: 0; }
  .steps { display: flex; gap: 6px; margin: 0; }
  .steps span { flex: 1; height: 4px; border-radius: 2px; background: var(--paper-2); }
  .steps span.on { background: var(--primary); }
  .kinds { display: grid; gap: 8px; }
  .kind { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; text-align: left; padding: 12px 14px; border-radius: 10px; }
  .kind span { color: var(--muted); font-size: 0.85rem; }
  .kind.chosen, .kind:hover { border-color: var(--primary); }
  fieldset { border: 1px solid var(--paper-2); border-radius: 10px; padding: 10px 12px; display: flex; flex-direction: column; gap: 8px; margin: 0; }
  legend { font-size: 0.85rem; color: var(--muted); padding: 0 4px; }
  .hours { display: flex; align-items: center; gap: 8px; }
  .days { display: flex; flex-wrap: wrap; gap: 6px 14px; }
  .day { flex-direction: row; align-items: center; gap: 6px; color: var(--ink); }
</style>
