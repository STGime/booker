<script>
  import DateInput from '../../../packages/dateinput/DateInput.svelte';
  import TimeInput from './TimeInput.svelte';
  import { locale } from './lib/lang.js';
  import { formatMinutes } from './lib/time.js';
  import { minuteOf } from './lib/timeline.js';
  import { needsGuests, checkQuery, missKey, resourcesText, slotAt } from './lib/quickcheck.js';
  import { refQuery } from './lib/reference.js';

  // Quick check for phone calls: "space for 8 for bowling on Wednesday at
  // 16:00 for an hour?" Answers as the fields change; Book opens the new
  // booking with everything filled in.
  let { client, venue, t, lang = 'en', tz, fmt = '24h', today, dateLabels, canBook = false, errText, onbook, onopen, onresult } = $props();

  const name = (i18n) => i18n?.[lang] || i18n?.en || Object.values(i18n || {})[0] || '';
  const tf = (m) => formatMinutes(m, fmt);
  const money = (cents) => new Intl.NumberFormat(locale(lang), { style: 'currency', currency: 'EUR' }).format(cents / 100);
  const dayText = (d) => new Intl.DateTimeFormat(locale(lang), { weekday: 'short', day: 'numeric', month: 'numeric', timeZone: 'UTC' }).format(new Date(`${d}T12:00:00Z`));

  const KEY = 'admin.quickOffer';
  const remembered = (() => { try { return sessionStorage.getItem(KEY); } catch { return null; } })();
  const offers = $derived(venue?.offers || []);
  // the next full hour in the venue's time zone
  const nextHour = () => Math.min(23 * 60, (Math.floor(minuteOf(new Date().toISOString(), tz, today) / 60) + 1) * 60);

  let f = $state({ offer: '', guests: '', date: '', start: 0, duration: 0 });
  $effect(() => {
    // fill in the defaults once the venue is there (and after a venue switch)
    if (!offers.length || offers.some((o) => o.id === f.offer)) return;
    const o = offers.find((x) => x.id === remembered) || offers[0];
    f = { offer: o.id, guests: f.guests, date: f.date || today, start: f.start || nextHour(), duration: o.durations[0] };
  });
  const offer = $derived(offers.find((o) => o.id === f.offer));
  let guestsInput = $state();
  function pickOffer() {
    if (offer && !offer.durations.includes(Number(f.duration))) f.duration = offer.durations[0];
    try { sessionStorage.setItem(KEY, f.offer); } catch {}
    if (!f.guests) guestsInput?.focus(); // the next thing to fill in
  }
  // everything but the number of people: say so and mark the field
  const askGuests = $derived(needsGuests(f, offers));

  // { q, key, fits, open, option, sameDay, otherDays } or { q, key, error };
  // key tells which question it answers (the state proxies q)
  let res = $state(null);
  let open = $state(false); // narrow screens: folded away until asked for
  let seq = 0;
  const query = $derived(checkQuery(f, offers));
  $effect(() => {
    const q = query;
    const n = ++seq;
    if (!q) { res = null; onresult?.(null); return; }
    const timer = setTimeout(async () => {
      try {
        const r = await client.check(q);
        if (n === seq) { res = { q, key: JSON.stringify(q), ...r }; onresult?.({ q, ...r }); }
      } catch (e) {
        if (n === seq) { res = { q, key: JSON.stringify(q), error: errText(e) }; onresult?.(null); }
      }
    }, 250);
    return () => clearTimeout(timer);
  });

  // "I have a question about E6EAE1E4": the booking by the reference in
  // the guest's emails. One match opens it; several are listed.
  let ref = $state('');
  let refRes = $state(null); // { msg } or { many: [bookings] }
  let refBusy = $state(false);
  async function findRef(e) {
    e.preventDefault();
    const q = refQuery(ref);
    if (!q) { refRes = { msg: t('qcRefInvalid') }; return; }
    refBusy = true;
    try {
      const bs = await client.byReference(q);
      if (!bs.length) refRes = { msg: t('qcRefNone', { ref: q }) };
      else if (bs.length === 1) { refRes = null; ref = ''; onopen?.(bs[0]); }
      else refRes = { many: bs, ref: q };
    } catch (err) {
      refRes = { msg: errText(err) };
    } finally {
      refBusy = false;
    }
  }
  function pickRef(b) { refRes = null; ref = ''; onopen?.(b); }
  const refDay = (b) => new Intl.DateTimeFormat(locale(lang), { weekday: 'short', day: 'numeric', month: 'numeric', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${b.date}T12:00:00Z`));

  const qMin = (hhmm) => Number(hhmm.slice(0, 2)) * 60 + Number(hhmm.slice(3));
  const slot = (s) => slotAt(s, tz);
  function book(s) {
    const x = slot(s);
    onbook?.({ date: x.date, offer: res.q.offer, guests: Number(res.q.guests), duration: Number(res.q.duration), start: x.start, resources: x.resources });
  }
</script>

<section class="qc" class:open aria-label={t('qcTitle')}>
  <button type="button" class="toggle" aria-expanded={open} onclick={() => (open = !open)}>{t('qcTitle')}</button>
  <div class="body">
    <form class="fields" onsubmit={(e) => e.preventDefault()}>
      <strong class="title">{t('qcTitle')}</strong>
      <label>{t('offer')}
        <select class="offer" bind:value={f.offer} onchange={pickOffer}>
          {#each offers as o (o.id)}<option value={o.id}>{name(o.name)}</option>{/each}
        </select>
      </label>
      <label class="num">{t('guests')} <input type="number" min="1" inputmode="numeric" bind:value={f.guests} bind:this={guestsInput} class:need={askGuests} aria-describedby={askGuests ? 'qc-need' : undefined} /></label>
      <div class="date"><span class="dl" aria-hidden="true">{t('date')}</span><DateInput bind:value={f.date} label={t('date')} {lang} {today} labels={dateLabels} /></div>
      <label>{t('start')} <TimeInput bind:value={f.start} {fmt} label={t('start')} invalidText={t('invalidTime')} /></label>
      <label>{t('duration')}
        <select bind:value={f.duration}>
          {#each offer?.durations || [] as d}<option value={d}>{t('minutes', { n: d })}</option>{/each}
        </select>
      </label>
    </form>
    <form class="ref" onsubmit={findRef} role="search">
      <label>{t('qcRefLabel')}
        <span class="refrow"><input bind:value={ref} placeholder="E6EAE1E4" autocomplete="off" autocapitalize="characters" spellcheck="false" maxlength="30" oninput={() => (refRes = null)} />
        <button type="submit" disabled={refBusy || !ref.trim()}>{t('qcRefOpen')}</button></span>
      </label>
    </form>
    {#if refRes}
      <div class="refres" role="status">
        {#if refRes.many}
          <span class="lbl">{t('qcRefMany', { ref: refRes.ref })}</span>
          {#each refRes.many as b (b.id)}<button type="button" class="chip" onclick={() => pickRef(b)}>{b.name} · {refDay(b)}{#if b.status === 'cancelled'} · {t('status_cancelled')}{/if}</button>{/each}
        {:else}<p class="no">{refRes.msg}</p>{/if}
      </div>
    {/if}
    <div class="answer" role="status" aria-live="polite">
      {#if askGuests}
        <p class="need" id="qc-need">{t('qcNeedGuests')}</p>
      {:else if !query}
        <p class="muted">{t('qcHint')}</p>
      {:else if !res || res.key !== JSON.stringify(query)}
        <p class="muted">{t('qcChecking')}</p>
      {:else if res.error}
        <p class="no">{res.error}</p>
      {:else}
        {#if res.fits}
          {@const s = slot(res.option)}
          <p class="yes"><span class="mark" aria-hidden="true">✓</span> <strong>{t('qcFits')}</strong>
            {tf(s.start)}–{tf(s.end)} · {resourcesText(s.resources, venue, name)}{#if s.price} · {money(s.price)}{/if}
            {#if canBook}<button type="button" class="primary" onclick={() => book(res.option)}>{t('qcBook')}</button>{/if}</p>
        {:else}
          <p class="no"><span class="mark" aria-hidden="true">✕</span> <strong>{t(missKey(res), { time: tf(qMin(res.q.start)) })}</strong></p>
        {/if}
        {#if !res.fits}
          <div class="alts">
            <span class="lbl">{t('qcSameDay')}</span>
            {#each res.sameDay as o}
              {@const s = slot(o)}
              <button type="button" class="chip" disabled={!canBook} title={resourcesText(s.resources, venue, name)} onclick={() => book(o)}>{tf(s.start)}</button>
            {:else}
              <span class="muted">{t('qcNoneDay')}</span>
            {/each}
          </div>
          <div class="alts">
            <span class="lbl">{t('qcOtherDays', { time: tf(qMin(res.q.start)) })}</span>
            {#each res.otherDays as o}
              {@const s = slot(o)}
              <button type="button" class="chip" disabled={!canBook} title={resourcesText(s.resources, venue, name)} onclick={() => book(o)}>{dayText(s.date)}</button>
            {:else}
              <span class="muted">{t('qcNoneDays')}</span>
            {/each}
          </div>
        {/if}
      {/if}
    </div>
  </div>
</section>

<style>
  input.need { border-color: var(--primary); box-shadow: 0 0 0 3px color-mix(in srgb, var(--primary) 18%, transparent); }
  p.need { margin: 0; font-weight: 600; color: var(--primary-ink, var(--primary)); }
  .qc { background: var(--card); border: 1px solid var(--line); border-radius: 12px; padding: 10px 14px; margin: 0 0 12px; }
  .toggle { display: none; }
  .fields { display: flex; flex-wrap: wrap; align-items: end; gap: 8px 12px; }
  .title { align-self: center; margin-right: 4px; }
  .fields label { display: flex; flex-direction: column; gap: 2px; font-size: 0.8rem; color: var(--muted); }
  .fields label.num input { width: 5.5em; }
  .date { display: flex; flex-direction: column; gap: 2px; }
  .dl { font-size: 0.8rem; color: var(--muted); }
  .fields :global(:is(input, select)) { height: 40px; box-sizing: border-box; padding-top: 4px; padding-bottom: 4px; font-size: 0.95rem; }
  .fields :global(.date button) { height: 40px; }
  .body { display: flex; flex-wrap: wrap; align-items: end; column-gap: 12px; }
  .fields { flex: 0 1 auto; }
  .fields select.offer { max-width: 18em; }
  .ref { margin-left: auto; padding-left: 12px; border-left: 1px solid var(--line); }
  .ref label { display: flex; flex-direction: column; gap: 2px; font-size: 0.8rem; color: var(--muted); }
  .refrow { display: flex; gap: 6px; }
  .ref input { width: 9.5em; height: 40px; box-sizing: border-box; font-family: var(--mono); font-size: 0.95rem; text-transform: uppercase; letter-spacing: 0.04em; }
  .ref input::placeholder { text-transform: none; letter-spacing: 0.04em; opacity: 0.5; }
  .ref button { height: 40px; }
  .refres { flex-basis: 100%; display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-top: 8px; font-size: 0.95rem; }
  .refres p { margin: 0; }
  .answer { flex-basis: 100%; margin-top: 8px; font-size: 0.95rem; }
  .answer p { margin: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .yes .mark { color: var(--ok); font-weight: 700; }
  .no .mark { color: var(--bad); font-weight: 700; }
  .yes strong { color: var(--ok); }
  .no strong { color: var(--bad); }
  .muted { color: var(--muted); }
  .alts { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-top: 6px; }
  .lbl { font-size: 0.8rem; color: var(--muted); margin-right: 2px; }
  .chip { border: 1px solid var(--line); background: var(--primary-soft); color: var(--primary-ink); border-radius: 999px; padding: 3px 10px; font: inherit; font-size: 0.85rem; cursor: pointer; }
  .chip:disabled { cursor: default; background: var(--paper-2, #f3f1ec); color: var(--ink); }
  @media (max-width: 700px) {
    .qc { padding: 6px 10px; }
    .toggle { display: block; width: 100%; text-align: left; background: none; border: 0; font: inherit; font-weight: 600; padding: 6px 0; cursor: pointer; }
    .toggle::after { content: ' ▾'; }
    .qc.open .toggle::after { content: ' ▴'; }
    .qc:not(.open) .body { display: none; }
    .title { display: none; }
    .ref { margin-left: 0; padding-left: 0; border-left: 0; margin-top: 8px; flex-basis: 100%; }
    .ref input { flex: 1; width: auto; }
  }
</style>
