<script>
  // Guests: everyone who booked, grouped by email/phone, with their history,
  // a staff note, GDPR export and deletion, and restoring cancelled bookings.
  import { minuteOf } from './lib/timeline.js';

  let { client, lang, t, tz, tf, canGdpr = true, query = '', errText = (e) => e.message, onOpenDay = () => {} } = $props();

  let q = $state(query);
  let list = $state(null);
  let error = $state('');
  let sel = $state(null); // { guest, bookings }
  let note = $state('');
  let busy = $state(false);
  let msg = $state('');
  let seq = 0;
  let openSeq = 0;

  const name = (i18n) => i18n?.[lang] || i18n?.en || '';
  const money = (cents) => new Intl.NumberFormat(lang === 'de' ? 'de-DE' : 'en-GB', { style: 'currency', currency: 'EUR' }).format((cents || 0) / 100);
  const dateFmt = (d) => new Intl.DateTimeFormat(lang === 'de' ? 'de-DE' : 'en-GB', { weekday: 'short', day: '2-digit', month: '2-digit', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${d}T12:00:00Z`));
  const when = (b) => `${dateFmt(b.date)} ${tf(minuteOf(b.start_at, tz, b.date))}`;
  const instant = (iso) => {
    const d = new Intl.DateTimeFormat('en-CA', { timeZone: tz }).format(new Date(iso));
    return `${dateFmt(d)} ${tf(minuteOf(iso, tz, d))}`;
  };

  let offers = $state({});
  async function loadOffers() {
    try {
      const cfg = await client.config();
      offers = Object.fromEntries(cfg.offers.map((o) => [o.id, o]));
    } catch {}
  }
  loadOffers();

  async function search() {
    const s = ++seq;
    error = '';
    try {
      const r = await client.guests(q);
      if (s === seq) list = r;
    } catch (e) {
      if (s === seq) error = errText(e);
    }
  }
  let timer;
  $effect(() => {
    q; // re-search 250 ms after typing stops
    clearTimeout(timer);
    timer = setTimeout(search, 250);
    return () => clearTimeout(timer);
  });

  async function open(key) {
    const s = ++openSeq; // the last click wins
    msg = '';
    try {
      const d = await client.guest(key);
      if (s !== openSeq) return;
      sel = d;
      note = d.guest.note || '';
    } catch (e) {
      if (s === openSeq) error = errText(e);
    }
  }

  async function act(fn, done) {
    busy = true;
    msg = '';
    try {
      await fn();
      msg = done;
    } catch (e) {
      msg = errText(e);
    } finally {
      busy = false;
    }
  }

  const saveNote = () =>
    act(async () => {
      await client.guestNote(sel.guest.key, note);
      sel.guest.note = note.trim();
    }, t('noteSaved'));

  const restore = (b) =>
    act(async () => {
      await client.restore(b.id);
      await open(sel.guest.key);
      await search();
    }, t('restored'));

  async function exportData() {
    await act(async () => {
      const data = await client.guestExport(sel.guest.key);
      const url = URL.createObjectURL(new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' }));
      const a = Object.assign(document.createElement('a'), { href: url, download: `guest-${sel.guest.key}.json` });
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    }, t('exported'));
  }

  function forget() {
    if (!confirm(t('confirmForget', { name: sel.guest.name || t('guestUnnamed') }))) return;
    act(async () => {
      await client.forgetGuest(sel.guest.key);
      sel = null;
      await search();
    }, t('forgotten'));
  }

  const canRestore = (b) => b.status === 'cancelled' && new Date(b.start_at) > new Date();
</script>

<div class="guests">
  <div class="list">
    <input type="search" bind:value={q} placeholder={t('searchGuests')} aria-label={t('searchGuests')} />
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    {#if !sel && msg}<p role="status" class="msg">{msg}</p>{/if}
    {#if list === null}
      <p class="muted">{t('loading')}</p>
    {:else if !list.length}
      <p class="muted">{t('noGuests')}</p>
    {:else}
      <table>
        <thead>
          <tr><th>{t('guestName')}</th><th>{t('contact')}</th><th class="num">{t('visits')}</th><th>{t('lastNext')}</th><th class="num">{t('spent')}</th></tr>
        </thead>
        <tbody>
          {#each list as g (g.key)}
            <tr class:sel={sel?.guest.key === g.key}>
              <td><button class="link" onclick={() => open(g.key)}>{g.name || t('guestUnnamed')}</button></td>
              <td class="muted">{g.email || g.phone || '—'}</td>
              <td class="num">{g.visits}{#if g.upcoming} <small>+{g.upcoming}</small>{/if}</td>
              <td>{#if g.nextVisit}{instant(g.nextVisit)}{:else if g.lastVisit}<span class="muted">{instant(g.lastVisit)}</span>{:else}—{/if}</td>
              <td class="num">{money(g.spent)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </div>

  {#if sel}
    <aside class="detail" aria-label={t('guestDetails')}>
      <h2>{sel.guest.name || t('guestUnnamed')}</h2>
      <p class="muted">{[sel.guest.email, sel.guest.phone].filter(Boolean).join(' · ') || '—'}</p>
      <p>{t('guestStats', { visits: sel.guest.visits, upcoming: sel.guest.upcoming, cancelled: sel.guest.cancelled, spent: money(sel.guest.spent) })}{#if sel.guest.noShows} · <strong class="noshow">{t('noShowsCount', { n: sel.guest.noShows })}</strong>{/if}</p>
      <label>{t('guestNote')}
        <textarea rows="3" bind:value={note} maxlength="2000" placeholder={t('guestNoteHint')}></textarea>
      </label>
      <button disabled={busy || note.trim() === (sel.guest.note || '')} onclick={saveNote}>{t('save')}</button>
      <h3>{t('history')}</h3>
      <ul class="history">
        {#each sel.bookings as b (b.id)}
          <li class={b.status}>
            <button class="link" onclick={() => onOpenDay(b.date)}>{when(b)}</button>
            · {name(offers[b.offer_id]?.name) || b.offer_id} · {t('guestsCount', { n: b.guests })} · {money(b.price)}
            <span class="pill {b.status} {b.stage || ''}">{t(`status_${b.stage || b.status}`)}</span>
            {#if canRestore(b)}<button disabled={busy} onclick={() => restore(b)}>{t('restore')}</button>{/if}
          </li>
        {/each}
      </ul>
      <div class="buttons">
        {#if canGdpr}
          <button disabled={busy} onclick={exportData}>{t('exportData')}</button>
          <button class="danger" disabled={busy} onclick={forget}>{t('forgetGuest')}</button>
        {/if}
      </div>
      {#if canGdpr}<p class="hint">{t('forgetHint')}</p>{/if}
      <p role="status" class="msg">{msg}</p>
    </aside>
  {/if}
</div>

<style>
  .guests { display: grid; grid-template-columns: 1fr minmax(320px, 420px); gap: 16px; align-items: start; }
  .list { background: #fff; border-radius: 12px; padding: 12px; overflow-x: auto; }
  .list input[type='search'] { width: 100%; margin-bottom: 10px; }
  table { width: 100%; border-collapse: collapse; font-size: 0.9rem; }
  th { text-align: left; font-size: 0.75rem; color: #6b6878; font-weight: 600; padding: 6px; border-bottom: 1px solid #e4e2ea; }
  td { padding: 6px; border-bottom: 1px solid #f0eef4; }
  tr.sel td { background: #f3f0ff; }
  .num { text-align: right; font-variant-numeric: tabular-nums; }
  .muted { color: #6b6878; }
  .link { background: none; border: 0; padding: 0; color: #3a26c9; cursor: pointer; font: inherit; text-align: left; }
  .detail { background: #fff; border-radius: 12px; padding: 16px; position: sticky; top: 10px; }
  .detail h2 { margin: 0; font-size: 1.15rem; }
  .detail label { display: flex; flex-direction: column; gap: 4px; margin: 10px 0 6px; font-size: 0.85rem; }
  .history { list-style: none; padding: 0; margin: 0; font-size: 0.85rem; max-height: 320px; overflow-y: auto; }
  .history li { padding: 6px 0; border-bottom: 1px solid #f0eef4; }
  .history li.cancelled { color: #6b6878; }
  .pill { display: inline-block; font-size: 0.7rem; padding: 1px 6px; border-radius: 99px; background: #eceaf3; margin-left: 4px; }
  .pill.cancelled { background: #fde8e8; color: #9b1c1c; }
  .pill.no_show, .noshow { color: #9b1c1c; }
  .pill.seated, .pill.completed { background: #e6f4ea; color: #1e5b26; }
  .buttons { display: flex; gap: 8px; margin-top: 12px; }
  .danger { color: #c62828; }
  .hint { font-size: 0.78rem; color: #6b6878; }
  .msg { min-height: 1.2em; font-size: 0.85rem; }
  .error { color: #c62828; }
  @media (max-width: 900px) { .guests { grid-template-columns: 1fr; } }
</style>
