<script>
  import { ask } from './lib/dialog.svelte.js';
  import { pageInfo } from './lib/paging.js';
  import { locale } from './lib/lang.js';
  import FieldInputs from './FieldInputs.svelte';
  import GuestImport from './GuestImport.svelte';
  // Guests: everyone who booked, grouped by email/phone, with their history,
  // a staff note, GDPR export and deletion, and restoring cancelled bookings.
  import { minuteOf } from './lib/timeline.js';
  import { shownStatus } from './lib/config.js';

  let { client, lang, t, tz, tf, fields = [], newsletter = false, canGdpr = true, query = '', errText = (e) => e.message, onOpenDay = () => {} } = $props();

  let q = $state(query);
  let list = $state(null);
  let error = $state('');
  let sel = $state(null); // { guest, bookings }
  let note = $state('');
  let busy = $state(false);
  let msg = $state('');
  let seq = 0;
  let openSeq = 0;
  // the guest record being edited (or created: creating = true)
  const FIELDS = ['name', 'company', 'street', 'zip', 'city', 'country', 'email', 'phone', 'phone2'];
  const blank = () => ({ ...Object.fromEntries([['salutation', ''], ...FIELDS.map((f) => [f, ''])]), fields: {} });
  const guestFields = $derived(fields.filter((f) => f.for === 'guest'));
  let rec = $state(blank());
  let creating = $state(false);
  let importing = $state(false);
  let newNote = $state('');
  let mergeQ = $state('');
  let mergeList = $state([]);

  const name = (i18n) => i18n?.[lang] || i18n?.en || '';
  const money = (cents) => new Intl.NumberFormat(locale(lang), { style: 'currency', currency: 'EUR' }).format((cents || 0) / 100);
  const dateFmt = (d) => new Intl.DateTimeFormat(locale(lang), { weekday: 'short', day: '2-digit', month: '2-digit', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${d}T12:00:00Z`));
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

  // the list in pages of PAGE guests; a new search starts on the first
  const PAGE = 50;
  let page = $state(0);
  let total = $state(0);
  const info = $derived(pageInfo(page, PAGE, total));
  async function search() {
    const s = ++seq;
    error = '';
    try {
      let r = await client.guestPage(q, tagFilter, page * PAGE, PAGE);
      // the page is gone (guests removed or merged): its last page
      if (!r.guests.length && r.total && page > 0) {
        page = Math.max(0, Math.ceil(r.total / PAGE) - 1);
        r = await client.guestPage(q, tagFilter, page * PAGE, PAGE);
      }
      if (s === seq) {
        list = r.guests;
        total = r.total;
      }
    } catch (e) {
      if (s === seq) error = errText(e);
    }
  }
  function goPage(n) {
    page = n;
    search();
    listTop?.scrollIntoView({ block: 'nearest' });
  }
  let listTop = $state();
  let timer;
  // the venue's tags: filter chips and suggestions
  let tagFilter = $state('');
  // the 12 most used tags, and the active filter even when it isn't one of them
  const shownTags = $derived.by(() => {
    const top = allTags.slice(0, 12);
    return !tagFilter || top.some((x) => x.tag === tagFilter) ? top : [...top, { tag: tagFilter, guests: allTags.find((x) => x.tag === tagFilter)?.guests || 0 }];
  });
  let allTags = $state([]);
  async function loadTags() {
    try {
      allTags = await client.venueTags();
    } catch {}
  }
  loadTags();
  let newTag = $state('');
  async function saveTags(tags) {
    await act(async () => {
      const g = await client.guestTags(sel.guest.key, tags);
      sel.guest = g;
      await Promise.all([search(), loadTags()]);
    }, '');
  }
  function addTag(e) {
    e?.preventDefault();
    const t = newTag.trim().replace(/[,#]/g, '');
    newTag = '';
    if (t && !(sel.guest.tags || []).some((x) => x.toLowerCase() === t.toLowerCase())) saveTags([...(sel.guest.tags || []), t]);
  }
  $effect(() => {
    q; tagFilter; // re-search 250 ms after typing stops, from the first page
    page = 0;
    clearTimeout(timer);
    timer = setTimeout(search, 250);
    return () => clearTimeout(timer);
  });

  let opening = $state(''); // the row being loaded, shown at once
  async function open(key) {
    const s = ++openSeq; // the last click wins
    msg = '';
    opening = key;
    try {
      const d = await client.guest(key);
      if (s !== openSeq) return;
      opening = '';
      sel = d;
      note = d.guest.note || '';
      rec = { ...blank(), ...(d.guest.profile || {}), name: d.guest.profile?.name || d.guest.name || '', email: d.guest.profile?.email || d.guest.email || '', phone: d.guest.profile?.phone || d.guest.phone || '', fields: { ...(d.guest.profile?.fields || {}) } };
      creating = false;
      mergeQ = '';
      mergeList = [];
    } catch (e) {
      if (s === openSeq) {
        opening = '';
        error = errText(e);
      }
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

  // the guest's language: of their latest booking, else the venue's
  const guestLang = $derived(sel?.bookings?.find((b) => b.lang)?.lang || '');
  function download(blob, name) {
    const url = URL.createObjectURL(blob);
    Object.assign(document.createElement('a'), { href: url, download: name }).click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  async function exportExcel() {
    await act(async () => {
      const { blob, name } = await client.guestExportXlsx(sel.guest.key, guestLang);
      download(blob, name);
    }, t('exportedExcel'));
  }

  // the guest's newsletter consent: only they give it, staff can withdraw it
  const consent = $derived(sel?.guest?.profile?.newsletter || null);
  async function withdrawNewsletter() {
    if (!(await ask(t('confirmNewsletterWithdraw')))) return;
    act(async () => {
      const g = await client.withdrawNewsletter(sel.guest.key);
      sel = { ...sel, guest: g };
    }, t('newsletterWithdrawn'));
  }
  function resendNewsletter() {
    act(() => client.resendNewsletter(sel.guest.key), t('newsletterResent'));
  }
  async function subscribersCsv() {
    await act(async () => download(await client.newsletterCsv(), 'newsletter-subscribers.csv'), t('newsletterExported'));
  }

  async function exportData() {
    await act(async () => {
      const data = await client.guestExport(sel.guest.key);
      const url = URL.createObjectURL(new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' }));
      const a = Object.assign(document.createElement('a'), { href: url, download: `guest-${sel.guest.key}.json` });
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    }, t('exported'));
  }

  async function forget() {
    if (!(await ask(t('confirmForget', { name: sel.guest.name || t('guestUnnamed') })))) return;
    act(async () => {
      await client.forgetGuest(sel.guest.key);
      sel = null;
      await Promise.all([search(), loadTags()]);
    }, t('forgotten'));
  }

  function startCreate() {
    sel = null;
    importing = false;
    creating = true;
    rec = blank();
    newNote = '';
    msg = '';
  }
  // a guest by hand; if the email or phone is known, open that guest
  const createGuest = () =>
    act(async () => {
      try {
        const g = await client.createGuest(clean(rec), newNote);
        await search();
        await open(g.key);
      } catch (e) {
        if (e?.code !== 'guest_exists') throw e;
        await open(e.details.key);
        throw e;
      }
    }, t('guestCreated'));
  // the record's fields only: tags are saved on their own (saveTags)
  const clean = (r) => {
    const out = Object.fromEntries(Object.entries(r).filter(([k, v]) => k !== 'manual' && k !== 'tags' && k !== 'fields' && v !== ''));
    if (guestFields.length) out.fields = Object.fromEntries(Object.entries(r.fields || {}).filter(([, x]) => String(x).trim() !== ''));
    return out;
  };
  // another guest has the new email/phone: say so (merging is the way)
  const saveRecord = () =>
    act(async () => {
      let g;
      try {
        g = await client.guestProfile(sel.guest.key, clean(rec));
      } catch (e) {
        if (e?.code === 'guest_exists') throw { code: 'guest_exists_edit' };
        throw e;
      }
      if (g.key !== sel.guest.key) return open(g.key); // a new email/phone moved the guest
      sel.guest = g;
      rec = { ...blank(), ...(g.profile || {}), name: g.profile?.name || g.name || '', email: g.profile?.email || g.email || '', phone: g.profile?.phone || g.phone || '', fields: { ...(g.profile?.fields || {}) } };
      await Promise.all([search(), loadTags()]);
    }, t('guestSaved'));
  let mergeTimer;
  $effect(() => {
    const term = mergeQ.trim();
    clearTimeout(mergeTimer);
    if (!sel || term.length < 2) { mergeList = []; return; }
    mergeTimer = setTimeout(async () => {
      try {
        mergeList = (await client.guests(term)).filter((g) => g.key !== sel?.guest.key).slice(0, 6);
      } catch {}
    }, 250);
    return () => clearTimeout(mergeTimer);
  });
  async function mergeFrom(g) {
    if (!(await ask(t('confirmMerge', { other: g.name || t('guestUnnamed'), name: sel.guest.name || t('guestUnnamed') })))) return;
    act(async () => {
      await client.mergeGuest(sel.guest.key, g.key);
      await open(sel.guest.key);
      await Promise.all([search(), loadTags()]);
    }, t('guestsMerged'));
  }

  const canRestore = (b) => b.status === 'cancelled' && new Date(b.start_at) > new Date();
</script>

<div class="guests">
  <div class="list">
    <div class="bar">
      <input type="search" bind:value={q} placeholder={t('searchGuests')} aria-label={t('searchGuests')} />
      <button onclick={startCreate}>+ {t('newGuest')}</button>
      {#if canGdpr}<button class="secondary" onclick={() => { sel = null; creating = false; importing = true; }}>{t('importGuests')}</button>{/if}
      {#if canGdpr && newsletter}<button class="secondary" onclick={subscribersCsv} title={t('newsletterCsvHint')}>{t('newsletterCsv')}</button>{/if}
    </div>
    {#if shownTags.length}
      <div class="filters" role="group" aria-label={t('filterByTag')}>
        {#each shownTags as x}
          <button class:on={tagFilter === x.tag} aria-pressed={tagFilter === x.tag} onclick={() => (tagFilter = tagFilter === x.tag ? '' : x.tag)}>{x.tag} · {x.guests}</button>
        {/each}
      </div>
    {/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    {#if !sel && !creating && msg}<p role="status" class="msg">{msg}</p>{/if}
    {#if list === null}
      <p class="muted">{t('loading')}</p>
    {:else if !list.length}
      <p class="muted">{t('noGuests')}</p>
    {:else}
      <table bind:this={listTop}>
        <thead>
          <tr><th>{t('guestName')}</th><th>{t('contact')}</th><th class="num">{t('visits')}</th><th>{t('lastNext')}</th><th class="num">{t('spent')}</th></tr>
        </thead>
        <tbody>
          {#each list as g (g.key)}
            <tr class:sel={(opening || sel?.guest.key) === g.key} class:opening={opening === g.key} aria-busy={opening === g.key}>
              <td><button class="link" onclick={() => open(g.key)}>{g.name || t('guestUnnamed')}</button>{#each g.tags || [] as tg}<span class="tag">{tg}</span>{/each}{#if g.company}<br /><small class="muted">{g.company}</small>{/if}</td>
              <td class="muted">{g.email || g.phone || '—'}</td>
              <td class="num">{g.visits}{#if g.upcoming} <small title={t('upcomingHint')}>· {t('upcomingN', { n: g.upcoming })}</small>{/if}</td>
              <td>{#if g.nextVisit}{instant(g.nextVisit)}{:else if g.lastVisit}<span class="muted">{instant(g.lastVisit)}</span>{:else}—{/if}</td>
              <td class="num">{money(g.spent)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
      {#if info.pages > 1}
        <nav class="pager" aria-label={t('guestPages')}>
          <button disabled={!info.hasPrev} onclick={() => goPage(info.page - 1)}>‹ {t('pagePrev')}</button>
          <span class="muted" aria-live="polite">{t('pageRange', { from: info.from, to: info.to, total })}</span>
          <button disabled={!info.hasNext} onclick={() => goPage(info.page + 1)}>{t('pageNext')} ›</button>
        </nav>
      {/if}
    {/if}
  </div>

  {#snippet record(manual)}
    <div class="rec">
      <label>{t('salutation')}
        <select bind:value={rec.salutation}>
          <option value="">–</option>
          {#each ['ms', 'mr', 'mx'] as s}<option value={s}>{t(`salutation_${s}`)}</option>{/each}
        </select>
      </label>
      <label>{t('guestName')} <input maxlength="200" bind:value={rec.name} autocomplete="off" /></label>
      <label class="wide">{t('company')} <input maxlength="200" bind:value={rec.company} autocomplete="off" /></label>
      <label class="wide">{t('street')} <input maxlength="200" bind:value={rec.street} autocomplete="off" /></label>
      <label>{t('zip')} <input maxlength="200" bind:value={rec.zip} autocomplete="off" /></label>
      <label>{t('city')} <input maxlength="200" bind:value={rec.city} autocomplete="off" /></label>
      <label>{t('country')} <input maxlength="200" bind:value={rec.country} autocomplete="off" /></label>
      <label title={manual ? null : t('phoneFixHint')}>{t('email')} <input type="email" maxlength="200" bind:value={rec.email} autocomplete="off" /></label>
      <label title={manual ? null : t('phoneFixHint')}>{t('phone')} <input type="tel" maxlength="40" bind:value={rec.phone} autocomplete="off" /></label>
      <label>{t('phone2')} <input maxlength="200" bind:value={rec.phone2} autocomplete="off" /></label>
      {#if guestFields.length}<FieldInputs fields={guestFields} bind:values={rec.fields} {t} {lang} />{/if}
    </div>
  {/snippet}

  {#if importing}
    <GuestImport {client} {t} {errText} onClose={() => (importing = false)} onDone={() => Promise.all([search(), loadTags()])} />
  {:else if creating}
    <aside class="detail" aria-label={t('newGuest')}>
      <h2>{t('newGuest')}</h2>
      <p class="hint">{t('newGuestHint')}</p>
      {@render record(true)}
      <label>{t('guestNote')} <textarea rows="2" maxlength="2000" bind:value={newNote}></textarea></label>
      <div class="buttons">
        <button onclick={() => (creating = false)}>{t('cancel')}</button>
        <button class="primary" disabled={busy || !(rec.name.trim() || rec.company.trim())} onclick={createGuest}>{t('createGuest')}</button>
      </div>
      <p role="status" class="msg">{msg}</p>
    </aside>
  {:else if sel}
    <aside class="detail" aria-label={t('guestDetails')}>
      <h2>{sel.guest.name || t('guestUnnamed')}</h2>
      <p class="muted">{[sel.guest.email, sel.guest.phone].filter(Boolean).join(' · ') || '—'}</p>
      <p>{t('guestStats', { visits: sel.guest.visits, upcoming: sel.guest.upcoming, cancelled: sel.guest.cancelled, spent: money(sel.guest.spent) })}{#if sel.guest.noShows} · <strong class="noshow">{t('noShowsCount', { n: sel.guest.noShows })}</strong>{/if}</p>
      <div class="tags" aria-label={t('tags')}>
        {#each sel.guest.tags || [] as tg}
          <span class="tag">{tg} <button class="x" disabled={busy} aria-label={t('removeTag', { tag: tg })} onclick={() => saveTags(sel.guest.tags.filter((x) => x !== tg))}>×</button></span>
        {/each}
        {#if (sel.guest.tags || []).length < 10}
          <form class="addtag" onsubmit={addTag}>
            <input list="guest-tags" maxlength="30" bind:value={newTag} placeholder={t('addTag')} aria-label={t('addTag')} onkeydown={(e) => e.key === ',' && addTag(e)} />
            <datalist id="guest-tags">{#each allTags as x}<option value={x.tag}></option>{/each}</datalist>
          </form>
        {/if}
      </div>
      {#if consent}
        <p class="consent" class:on={consent.status === 'confirmed'}>
          {t(`newsletter_${consent.status}`, { date: instant((consent.status === 'unsubscribed' && consent.unsubscribedAt) || (consent.status === 'confirmed' && consent.confirmedAt) || consent.askedAt) })}
          {#if consent.source === 'centralplanner'}<small class="muted">({t('newsletterFromCP')})</small>{:else if consent.source === 'api'}<small class="muted">({t('newsletterFromAPI')})</small>{/if}
          {#if consent.status === 'pending'}<button class="link" disabled={busy} onclick={resendNewsletter}>{t('newsletterResend')}</button>{/if}
          {#if consent.status !== 'unsubscribed'}<button class="link" disabled={busy} onclick={withdrawNewsletter}>{t('newsletterWithdraw')}</button>{/if}
        </p>
      {/if}
      <label>{t('guestNote')}
        <textarea rows="3" bind:value={note} maxlength="2000" placeholder={t('guestNoteHint')}></textarea>
      </label>
      <button disabled={busy || note.trim() === (sel.guest.note || '')} onclick={saveNote}>{t('save')}</button>
      <details class="recbox" open={FIELDS.some((f) => sel.guest.profile?.[f]) || !!sel.guest.profile?.salutation}>
        <summary>{t('guestRecord')}</summary>
        {@render record(!!sel.guest.profile?.manual)}
        {#if !sel.guest.profile?.manual}<p class="hint">{t('phoneFixHint')}</p>{/if}
        <button disabled={busy} onclick={saveRecord}>{t('save')}</button>
      </details>
      <details class="recbox">
        <summary>{t('mergeGuests')}</summary>
        <p class="hint">{t('mergeHint')}</p>
        <input type="search" bind:value={mergeQ} placeholder={t('searchGuests')} aria-label={t('mergeGuests')} />
        <ul class="merge">
          {#each mergeList as g (g.key)}
            <li><span>{g.name || t('guestUnnamed')} <small class="muted">{g.email || g.phone || ''}</small></span>
              <button disabled={busy} onclick={() => mergeFrom(g)}>{t('mergeHere')}</button></li>
          {/each}
        </ul>
      </details>
      <h3>{t('history')}</h3>
      <ul class="history">
        {#each sel.bookings as b (b.id)}
          <li class={b.status}>
            <button class="link" onclick={() => onOpenDay(b.date)}>{when(b)}</button>
            · {name(offers[b.offer_id]?.name) || b.offer_id} · {t('guestsCount', { n: b.guests })} · {money(b.price)}
            <span class="pill {b.status} {b.stage || ''}">{t(`status_${shownStatus(b)}`)}</span>
            {#if canRestore(b)}<button disabled={busy} onclick={() => restore(b)}>{t('restore')}</button>{/if}
          </li>
        {/each}
      </ul>
      <div class="buttons">
        {#if canGdpr}
          <button disabled={busy} onclick={exportExcel} title={t('exportExcelHint')}>{t('exportExcel')}</button>
          <button class="link" disabled={busy} onclick={exportData} title={t('exportJsonHint')}>{t('exportJson')}</button>
          <button class="danger" disabled={busy} onclick={forget}>{t('forgetGuest')}</button>
        {/if}
      </div>
      {#if canGdpr}<p class="hint">{t('forgetHint')}</p>{/if}
      <p role="status" class="msg">{msg}</p>
    </aside>
  {/if}
</div>

<style>
  .pager { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-top: 14px; flex-wrap: wrap; }
  .bar { display: flex; gap: 8px; margin-bottom: 10px; }
  .filters { display: flex; flex-wrap: wrap; gap: 6px; margin: -2px 0 10px; }
  .filters button { padding: 3px 10px; min-height: 28px; font-size: 0.8rem; border-radius: 14px; }
  .filters button.on { background: var(--primary); border-color: var(--primary); color: #fff; }
  .tag { display: inline-flex; align-items: center; gap: 2px; background: #efecfd; color: var(--primary-ink); border-radius: 10px; padding: 1px 8px; font-size: 0.75rem; margin-left: 6px; }
  .consent { margin: 0 0 10px; font-size: 0.9rem; color: var(--muted, #6b6878); }
  .consent.on { color: var(--ok, #1f7a44); }
  .consent .link { margin-left: 6px; }
  .tags { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin: 4px 0 10px; }
  .tags .tag { margin: 0; font-size: 0.85rem; padding: 2px 4px 2px 10px; }
  .tag .x { border: 0; background: none; color: inherit; padding: 0 4px; min-height: 0; cursor: pointer; }
  .addtag input { width: 9em; padding: 2px 8px; font-size: 0.85rem; min-height: 0; height: 26px; margin: 0 !important; box-sizing: border-box; }
  .bar input { flex: 1; margin: 0 !important; }
  .rec { display: grid; grid-template-columns: 1fr 1fr; gap: 0 10px; }
  .rec label { margin: 6px 0 2px !important; }
  .rec .wide { grid-column: 1 / -1; }
  .rec input, .rec select { min-width: 0; width: 100%; box-sizing: border-box; }
  .recbox { margin: 10px 0; border-top: 1px solid var(--line-soft); padding-top: 8px; }
  .recbox summary { cursor: pointer; font-weight: 600; font-size: 0.9rem; }
  .merge { list-style: none; padding: 0; margin: 6px 0; }
  .merge li { display: flex; justify-content: space-between; align-items: center; gap: 8px; padding: 4px 0; border-bottom: 1px solid var(--line-soft); }
  .guests { display: grid; grid-template-columns: 1fr minmax(320px, 420px); gap: 28px; align-items: start; margin-top: 28px; }
  .list { background: var(--card); border: 1px solid var(--line); border-radius: 14px; padding: 20px 22px; overflow-x: auto; }
  .list input[type='search'] { width: 100%; margin-bottom: 10px; }
  table { width: 100%; border-collapse: collapse; font-size: 0.9rem; }
  th { text-align: left; font-size: 0.75rem; color: var(--muted); font-weight: 600; padding: 6px; border-bottom: 1px solid var(--line); }
  td { padding: 6px; border-bottom: 1px solid var(--line-soft); }
  tr.sel td { background: var(--primary-soft); }
  tr.opening td { cursor: progress; animation: opening 0.9s ease-in-out infinite alternate; }
  @keyframes opening { to { background: #e4ddff; } }
  @media (prefers-reduced-motion: reduce) { tr.opening td { animation: none; } }
  .num { text-align: right; font-variant-numeric: tabular-nums; }
  .muted { color: var(--muted); }
  .link { background: none; border: 0; padding: 0; color: var(--primary-ink); cursor: pointer; font: inherit; text-align: left; }
  .detail { background: var(--card); border: 1px solid var(--line); border-radius: 14px; padding: 20px 22px; position: sticky; top: 10px; }
  .detail h2 { margin: 0; font-size: 1.15rem; }
  .detail label { display: flex; flex-direction: column; gap: 4px; margin: 10px 0 6px; font-size: 0.85rem; }
  .history { list-style: none; padding: 0; margin: 0; font-size: 0.85rem; max-height: 320px; overflow-y: auto; }
  .history li { padding: 6px 0; border-bottom: 1px solid var(--line-soft); }
  .history li.cancelled { color: var(--muted); }
  .pill { display: inline-block; font-size: 0.7rem; padding: 1px 6px; border-radius: 99px; background: var(--line-soft); margin-left: 4px; }
  .pill.cancelled { background: #fde8e8; color: #9b1c1c; }
  .pill.no_show, .noshow { color: #9b1c1c; }
  .buttons { display: flex; gap: 8px; margin-top: 12px; }
  .danger { color: var(--bad); }
  .hint { font-size: 0.78rem; color: var(--muted); }
  .msg { min-height: 1.2em; font-size: 0.85rem; }
  .error { color: var(--bad); }
  @media (max-width: 900px) { .guests { grid-template-columns: 1fr; } }
</style>
