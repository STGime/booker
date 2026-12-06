<script>
  import { client, ApiError } from './lib/api.js';
  import { pickLang, t as translate, languages } from './lib/i18n.js';
  import { money, time, day, today, durationKey } from './lib/format.js';

  let { api = '', venue = '', lang = '', offer: preselect = '', theme = 'light', fetch: fetchImpl = undefined } = $props();

  const c = $derived(client(api, venue, fetchImpl));

  let v = $state(null);
  let currentLang = $state('en');
  let step = $state('loading'); // loading | pick | details | done | error
  let offerId = $state('');
  let guests = $state(2);
  let duration = $state(60);
  let date = $state('');
  let slots = $state([]);
  let alternatives = $state([]);
  let slotsLoading = $state(false);
  let chosen = $state(null);
  let takenNotice = $state(false);
  let form = $state({ name: '', email: '', phone: '', notes: '' });
  let formError = $state('');
  let submitting = $state(false);
  let result = $state(null);
  let reqSeq = 0;

  const t = (key, vars) => translate(currentLang, key, vars);
  const offer = $derived(v?.offers.find((o) => o.id === offerId));
  const name = (i18n) => i18n?.[currentLang] || i18n?.en || Object.values(i18n || {})[0] || '';

  async function load() {
    try {
      v = await c.venue();
      currentLang = pickLang(lang, v.defaultLang);
      date = today(v.timeZone);
      const first = v.offers.find((o) => o.id === preselect) || v.offers[0];
      selectOffer(first.id);
      step = 'pick';
    } catch (e) {
      step = 'error';
    }
  }

  function selectOffer(id) {
    offerId = id;
    const o = v.offers.find((x) => x.id === id);
    guests = Math.min(Math.max(guests, o.minGuests), o.maxGuests);
    if (!o.durations.includes(duration)) duration = o.durations[0];
    chosen = null;
    refresh();
  }

  function params() {
    return { offer: offerId, guests, date, duration };
  }

  async function refresh() {
    if (!offerId || !date) return;
    const seq = ++reqSeq;
    slotsLoading = true;
    chosen = null;
    alternatives = [];
    try {
      const s = await c.availability(params());
      if (seq !== reqSeq) return;
      slots = s;
      if (s.length === 0) {
        const noon = new Date(`${date}T12:00:00Z`).toISOString();
        const alts = await c.suggest(params(), noon);
        if (seq === reqSeq) alternatives = alts;
      }
    } catch (e) {
      if (seq === reqSeq) slots = [];
    } finally {
      if (seq === reqSeq) slotsLoading = false;
    }
  }

  function changeGuests(d) {
    guests = Math.min(Math.max(guests + d, offer.minGuests), offer.maxGuests);
    refresh();
  }

  function choose(slot) {
    chosen = slot;
    takenNotice = false;
    step = 'details';
  }

  const emailOk = (s) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(s);

  async function submit(e) {
    e.preventDefault();
    if (!form.name.trim() || !emailOk(form.email.trim())) {
      formError = t('required');
      return;
    }
    formError = '';
    submitting = true;
    try {
      result = await c.book({ ...params(), start: chosen.start, ...form, lang: currentLang });
      step = 'done';
    } catch (err) {
      if (err instanceof ApiError && err.code === 'unavailable') {
        takenNotice = true;
        alternatives = err.details.alternatives || [];
        slots = [];
        step = 'pick';
        refresh();
      } else {
        formError = t('error');
      }
    } finally {
      submitting = false;
    }
  }

  const holdMinutes = (b) =>
    b.holdExpires ? Math.max(1, Math.round((new Date(b.holdExpires) - Date.now()) / 60000)) : 15;

  async function pay() {
    try {
      result = await c.pay(result.id, result.manageToken);
    } catch {
      formError = t('error');
    }
  }

  function restart() {
    result = null;
    chosen = null;
    form = { name: '', email: '', phone: '', notes: '' };
    step = 'pick';
    refresh();
  }

  function pickAlternative(slot) {
    date = slot.start.slice(0, 10);
    // the API returns venue-local offsets, so the local date is the prefix
    choose(slot);
  }

  $effect(() => {
    if (venue && api) load();
  });
</script>

<div class="w" class:dark={theme === 'dark'} lang={currentLang}>
  {#if step === 'loading'}
    <p class="muted">{t('loading')}</p>
  {:else if step === 'error'}
    <p class="error">{t('error')}</p>
  {:else}
    <header>
      <h2>{t('title')} <span class="venue">{v.name}</span></h2>
      <label class="lang">
        <span class="sr">{t('language')}</span>
        <select bind:value={currentLang}>
          {#each languages as l}<option value={l}>{l.toUpperCase()}</option>{/each}
        </select>
      </label>
    </header>

    {#if step === 'pick'}
      <section>
        <h3>{t('chooseOffer')}</h3>
        <div class="offers" role="radiogroup">
          {#each v.offers as o}
            <button type="button" role="radio" aria-checked={o.id === offerId} class="offer" class:active={o.id === offerId} onclick={() => selectOffer(o.id)}>
              <span class="oname">{name(o.name)}</span>
              {#if o.price.perPerson}<span class="muted">{t('pricePerPerson', { price: money(o.price.perPerson, currentLang) })}</span>{/if}
            </button>
          {/each}
        </div>
      </section>

      <section class="row">
        <div class="field">
          <span class="label" id="guests-label">{t('guests')}</span>
          <div class="stepper" aria-labelledby="guests-label">
            <button type="button" aria-label={t('fewer')} onclick={() => changeGuests(-1)} disabled={guests <= offer.minGuests}>−</button>
            <output>{guests}</output>
            <button type="button" aria-label={t('more')} onclick={() => changeGuests(1)} disabled={guests >= offer.maxGuests}>+</button>
          </div>
        </div>
        {#if offer.durations.length > 1}
          <div class="field">
            <span class="label">{t('duration')}</span>
            <div class="chips">
              {#each offer.durations as d}
                {@const [k, vars] = durationKey(d)}
                <button type="button" class="chip" class:active={d === duration} onclick={() => { duration = d; refresh(); }}>{t(k, vars)}</button>
              {/each}
            </div>
          </div>
        {/if}
        <label class="field">
          <span class="label">{t('date')}</span>
          <input type="date" bind:value={date} min={today(v.timeZone)} onchange={refresh} />
        </label>
      </section>

      <section>
        <h3>{t('chooseTime')}</h3>
        {#if takenNotice}<p class="notice">{t('taken')}</p>{/if}
        {#if slotsLoading}
          <p class="muted">{t('loading')}</p>
        {:else if slots.length}
          <div class="slots">
            {#each slots as s}
              <button type="button" class="slot" onclick={() => choose(s)}>{time(s.start, v.timeZone, currentLang, v.timeFormat)}</button>
            {/each}
          </div>
          <p class="total">{t('total')}: <strong>{money(slots[0].price, currentLang)}</strong>
            {#if slots[0].deposit}· {t('deposit')}: {money(slots[0].deposit, currentLang)}{/if}</p>
        {:else}
          <p class="muted">{t('noSlots')}</p>
          {#if alternatives.length}
            <h4>{t('alternatives')}</h4>
            <div class="slots">
              {#each alternatives as s}
                <button type="button" class="slot wide" onclick={() => pickAlternative(s)}>{day(s.start, v.timeZone, currentLang)} {time(s.start, v.timeZone, currentLang, v.timeFormat)}</button>
              {/each}
            </div>
          {/if}
        {/if}
      </section>
    {:else if step === 'details'}
      <section>
        <p class="summary">{t('summary', { offer: name(offer.name), guests, date: day(chosen.start, v.timeZone, currentLang), start: time(chosen.start, v.timeZone, currentLang, v.timeFormat), end: time(chosen.end, v.timeZone, currentLang, v.timeFormat) })}</p>
        <p class="total">{t('total')}: <strong>{money(chosen.price, currentLang)}</strong>
          {#if chosen.deposit}· {t('deposit')}: {money(chosen.deposit, currentLang)}{/if}</p>
        <h3>{t('yourDetails')}</h3>
        <form onsubmit={submit} novalidate>
          <label class="field"><span class="label">{t('name')}</span><input autocomplete="name" bind:value={form.name} required /></label>
          <label class="field"><span class="label">{t('email')}</span><input type="email" autocomplete="email" bind:value={form.email} required /></label>
          <label class="field"><span class="label">{t('phone')}</span><input type="tel" autocomplete="tel" bind:value={form.phone} /></label>
          <label class="field"><span class="label">{t('notes')}</span><textarea rows="2" bind:value={form.notes}></textarea></label>
          {#if formError}<p class="error" role="alert">{formError}</p>{/if}
          <div class="actions">
            <button type="button" class="ghost" onclick={() => (step = 'pick')}>{t('back')}</button>
            <button type="submit" class="primary" disabled={submitting}>{chosen.deposit ? t('bookAndPay') : t('book')}</button>
          </div>
        </form>
      </section>
    {:else if step === 'done'}
      <section class="done" role="status">
        {#if result.status === 'pending_payment'}
          <h3>{t('pendingTitle')}</h3>
          <p>{t('pendingText', { minutes: holdMinutes(result), deposit: money(result.deposit, currentLang) })}</p>
          <button type="button" class="primary" onclick={pay}>{t('payNow')}</button>
          {#if formError}<p class="error" role="alert">{formError}</p>{/if}
        {:else if result.status === 'requested'}
          <h3>{t('requestedTitle')}</h3>
          <p>{t('requestedText')}</p>
        {:else}
          <h3>{t('confirmedTitle')}</h3>
          <p>{t('confirmedText', { email: result.email })}</p>
        {/if}
        <p class="summary">{t('summary', { offer: name(offer.name), guests: result.guests, date: day(result.start, v.timeZone, currentLang), start: time(result.start, v.timeZone, currentLang, v.timeFormat), end: time(result.end, v.timeZone, currentLang, v.timeFormat) })}</p>
        <button type="button" class="ghost" onclick={restart}>{t('bookAnother')}</button>
      </section>
    {/if}
  {/if}
</div>

<style>
  .w {
    --_primary: var(--w-primary, #5b3df5);
    --_on-primary: var(--w-on-primary, #fff);
    --_bg: var(--w-bg, #fff);
    --_fg: var(--w-fg, #16151a);
    --_muted: var(--w-muted, #6b6878);
    --_line: var(--w-line, #e4e2ea);
    --_surface: var(--w-surface, #f6f5f9);
    --_radius: var(--w-radius, 10px);
    font-family: var(--w-font, system-ui, -apple-system, 'Segoe UI', sans-serif);
    color: var(--_fg);
    background: var(--_bg);
    border: 1px solid var(--_line);
    border-radius: calc(var(--_radius) * 1.4);
    padding: 20px;
    max-width: 640px;
    box-sizing: border-box;
    line-height: 1.4;
  }
  .w.dark {
    --_bg: var(--w-bg, #121117);
    --_fg: var(--w-fg, #f2f1f6);
    --_muted: var(--w-muted, #a19eaf);
    --_line: var(--w-line, #2b2934);
    --_surface: var(--w-surface, #1c1b23);
    --_primary: var(--w-primary, #ffd23f);
    --_on-primary: var(--w-on-primary, #121117);
  }
  .w :global(*) { box-sizing: border-box; }
  header { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
  h2 { font-size: 1.25rem; margin: 0; }
  .venue { font-weight: 400; color: var(--_muted); font-size: 0.95rem; }
  h3 { font-size: 0.95rem; margin: 18px 0 8px; }
  h4 { font-size: 0.9rem; margin: 12px 0 6px; }
  section { margin-top: 4px; }
  .muted { color: var(--_muted); font-size: 0.9rem; }
  .error { color: #c62828; font-size: 0.9rem; }
  .notice { background: var(--_surface); border-left: 3px solid var(--_primary); padding: 8px 10px; font-size: 0.9rem; }
  button { font: inherit; cursor: pointer; color: inherit; }
  button:disabled { opacity: 0.4; cursor: default; }
  button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-visible { outline: 2px solid var(--_primary); outline-offset: 2px; }
  .offers { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 8px; }
  .offer { text-align: left; background: var(--_surface); border: 2px solid transparent; border-radius: var(--_radius); padding: 10px 12px; display: flex; flex-direction: column; gap: 2px; }
  .offer.active { border-color: var(--_primary); }
  .oname { font-weight: 600; font-size: 0.92rem; }
  .row { display: flex; flex-wrap: wrap; gap: 16px; margin-top: 14px; }
  .field { display: flex; flex-direction: column; gap: 4px; margin-bottom: 10px; }
  .label { font-size: 0.8rem; color: var(--_muted); }
  input, textarea, select { font: inherit; color: var(--_fg); background: var(--_bg); border: 1px solid var(--_line); border-radius: var(--_radius); padding: 8px 10px; min-height: 40px; }
  .stepper { display: flex; align-items: center; border: 1px solid var(--_line); border-radius: var(--_radius); }
  .stepper button { background: none; border: 0; width: 40px; height: 40px; font-size: 1.2rem; }
  .stepper output { min-width: 32px; text-align: center; font-weight: 600; }
  .chips { display: flex; gap: 6px; flex-wrap: wrap; }
  .chip { border: 1px solid var(--_line); background: var(--_bg); border-radius: 999px; padding: 8px 14px; min-height: 40px; }
  .chip.active { background: var(--_primary); color: var(--_on-primary); border-color: var(--_primary); }
  .slots { display: grid; grid-template-columns: repeat(auto-fill, minmax(76px, 1fr)); gap: 6px; }
  .slot { border: 1px solid var(--_line); background: var(--_bg); border-radius: var(--_radius); padding: 10px 0; font-variant-numeric: tabular-nums; font-weight: 600; }
  .slot:hover { border-color: var(--_primary); }
  .slot.wide { grid-column: span 2; }
  .total { font-size: 0.9rem; margin: 10px 0 0; }
  .summary { font-weight: 600; }
  .actions { display: flex; justify-content: space-between; gap: 8px; margin-top: 6px; }
  .primary { background: var(--_primary); color: var(--_on-primary); border: 0; border-radius: var(--_radius); padding: 10px 18px; min-height: 44px; font-weight: 600; }
  .ghost { background: none; border: 1px solid var(--_line); border-radius: var(--_radius); padding: 10px 14px; min-height: 44px; }
  .done { text-align: left; }
  .done .ghost { margin-top: 12px; }
  .lang select { min-height: 32px; padding: 4px 6px; }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); }
  @media (max-width: 420px) { .w { padding: 14px; } .row { gap: 10px; } }
</style>
