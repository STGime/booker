<script>
  import { locale } from './lib/lang.js';
  // The week around the chosen date, each day coloured by how full it is
  // (green mostly free, yellow medium, red busy). Clicking a day opens it.
  let { client, date, lang = 'en', today = '', t, version = 0, onpick } = $props();

  let days = $state([]);
  let err = $state(false);

  const iso = (d) => d.toISOString().slice(0, 10);
  const add = (s, n) => {
    const d = new Date(`${s}T12:00:00Z`);
    d.setUTCDate(d.getUTCDate() + n);
    return iso(d);
  };
  // Monday of the date's week
  const monday = (s) => add(s, -((new Date(`${s}T12:00:00Z`).getUTCDay() + 6) % 7));
  let start = $state(monday(date));
  // follow the day plan's date when it changes (only then: the arrows page
  // through weeks without changing the date, and must not be undone here)
  let shownFor = date;
  $effect(() => {
    if (date === shownFor) return;
    shownFor = date;
    start = monday(date);
  });

  const loc = $derived(locale(lang));
  const wd = (s) => new Intl.DateTimeFormat(loc, { weekday: 'short', timeZone: 'UTC' }).format(new Date(`${s}T12:00:00Z`));
  const dm = (s) => new Intl.DateTimeFormat(loc, { day: 'numeric', month: 'short', timeZone: 'UTC' }).format(new Date(`${s}T12:00:00Z`));
  function level(d) {
    if (!d || !d.open) return 'closed';
    return d.rate >= 0.75 ? 'busy' : d.rate >= 0.4 ? 'medium' : 'free';
  }

  let seq = 0;
  async function load(from) {
    const my = ++seq;
    try {
      const r = await client.load(from, add(from, 6));
      if (my !== seq) return;
      days = r.days;
      err = false;
    } catch {
      if (my === seq) err = true;
    }
  }
  $effect(() => {
    void version; // reload after changes on the day plan
    load(start);
  });

  const week = $derived(Array.from({ length: 7 }, (_, i) => add(start, i)));
  // the arrows left the shown day's week: offer the way back to it
  const away = $derived(!week.includes(date));
  const info = (s) => days.find((d) => d.date === s);
  const pct = (r) => Math.round(r * 100);
  const nameOf = (n) => (n && (n[lang] || n.en || Object.values(n)[0])) || '';
  const title = (d) => {
    if (!d) return '';
    if (!d.open) return t('loadClosed');
    const head = t('loadTitle', { pct: pct(d.rate), n: d.bookings, g: d.guests });
    const types = (d.types || []).map((x) => t('loadType', { name: nameOf(x.name), pct: pct(x.rate) }));
    return [head, ...types].join('\n');
  };
</script>

<nav class="strip" aria-label={t('weekStrip')}>
  <button class="arrow" onclick={() => (start = add(start, -7))} aria-label={t('prevWeek')}>‹</button>
  {#each week as s (s)}
    {@const d = info(s)}
    <button class="day {level(d)}" class:sel={s === date} class:today={s === today} aria-current={s === date ? 'date' : undefined}
      title={title(d)} onclick={() => onpick(s)}>
      <span class="wd">{wd(s)}</span>
      <span class="dm">{dm(s)}</span>
      <span class="dd">{Number(s.slice(8))}</span>
      <span class="bar" aria-hidden="true"><span style:width={d && d.open && d.rate > 0 ? `${Math.max(4, Math.round(d.rate * 100))}%` : "0"}></span></span>
      {#if d && d.open}<span class="sr">{title(d)}</span>{/if}
    </button>
  {/each}
  <button class="arrow" onclick={() => (start = add(start, 7))} aria-label={t('nextWeek')}>›</button>
  <div class="legend">
    {#if away}<button class="back" onclick={() => (start = monday(date))}>{t('weekBackTo', { day: `${wd(date)} ${dm(date)}` })}</button>{/if}
    <span aria-hidden="true"><i class="free"></i>{t('loadFree')}</span>
    <span aria-hidden="true"><i class="medium"></i>{t('loadMedium')}</span>
    <span aria-hidden="true"><i class="busy"></i>{t('loadBusy')}</span>
    {#if err}<span class="err">{t('error')}</span>{/if}
  </div>
</nav>

<style>
  .strip { display: flex; align-items: stretch; gap: 6px; margin: 4px 0 14px; flex-wrap: wrap; }
  .arrow { background: var(--card); border: 1px solid var(--line); border-radius: 10px; padding: 0 12px; font-size: 1.2rem; cursor: pointer; color: var(--ink); }
  .day { --c: var(--line); --bg: var(--card); flex: 1 1 0; min-width: 84px; display: flex; flex-direction: column; align-items: center; gap: 2px; padding: 8px 6px 9px; cursor: pointer;
    background: var(--bg); border: 1px solid var(--line); border-top: 4px solid var(--c); border-radius: 10px; font: inherit; color: var(--ink); }
  .day.free { --c: #2e9e5b; --bg: #f1faf4; }
  .day.medium { --c: #e0a800; --bg: #fff9e5; }
  .day.busy { --c: #d33b30; --bg: #fdf0ef; }
  .day.closed { --c: var(--line); --bg: var(--paper-2); color: var(--muted); }
  .day:hover { border-color: var(--muted); border-top-color: var(--c); }
  .day.sel { outline: 2px solid var(--primary); outline-offset: 1px; }
  .wd { font-weight: 600; font-size: 0.95rem; }
  .dm { font-size: 0.8rem; color: var(--muted); }
  .day.today .wd::after { content: ' •'; color: var(--primary); }
  .bar { width: 70%; height: 4px; border-radius: 2px; background: color-mix(in srgb, var(--c) 18%, transparent); margin-top: 4px; overflow: hidden; }
  .bar span { display: block; height: 100%; background: var(--c); }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); }
  .legend { flex-basis: 100%; display: flex; gap: 14px; justify-content: flex-end; font-size: 0.75rem; color: var(--muted); }
  .legend i { display: inline-block; width: 10px; height: 10px; border-radius: 3px; margin-right: 5px; vertical-align: -1px; }
  .legend i.free { background: #2e9e5b; }
  .legend i.medium { background: #e0a800; }
  .legend i.busy { background: #d33b30; }
  .err { color: var(--bad); }
  .back { margin-right: auto; background: none; border: 0; padding: 0; font: inherit; font-size: 0.85rem; font-weight: 600; color: var(--primary-ink); text-decoration: underline; cursor: pointer; }
  .dd { display: none; font-size: 0.8rem; color: var(--muted); }
  @media (max-width: 640px) {
    .strip { flex-wrap: wrap; gap: 4px; }
    .day { min-width: 0; padding: 6px 2px 7px; }
    .arrow { padding: 0 6px; }
    .dm { display: none; }
    .dd { display: block; }
    .wd { font-size: 0.85rem; }
    .bar { width: 80%; }
  }
</style>
