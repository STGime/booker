<script>
  import { ask } from './lib/dialog.svelte.js';
  import { locale } from './lib/lang.js';
  // The platform area (superusers): venues and their plans, accounts
  // (suspend, message) and the platform's own emails.
  import DateInput from '../../../packages/dateinput/DateInput.svelte';
  import Emails from './Emails.svelte';
  import PlatformInbox from './PlatformInbox.svelte';
  import { normRole, toCSV } from './lib/config.js';
  import { showRoute, onRouteBack, PLATFORM_TABS } from './lib/route.js';

  let { client, t, lang, errText, sub: initial = '', onOpenVenue } = $props();

  // sub-tabs, each with its own address (#platform/users …)
  const TAB_LABEL = { overview: 'platformOverview', inbox: 'inboxTab', users: 'platformUsers', emails: 'platformEmailsTab', waitlist: 'waitlistTab', questions: 'questionsTab' };
  let sub = $state(PLATFORM_TABS.includes(initial) ? initial : 'overview');
  $effect(() => showRoute({ tab: 'platform', sub }));
  $effect(() => onRouteBack((r) => { if (r.tab === 'platform' && r.sub) sub = r.sub; }));

  // ---- key figures and what needs attention ----
  let ov = $state(null);
  let ovMsg = $state('');
  async function loadOverview() {
    try {
      ov = await client.platformOverview();
    } catch (e) {
      ovMsg = errText(e);
    }
  }
  async function snooze(x, days) {
    try {
      ov = await client.platformSnooze(x.key, days);
    } catch (e) {
      ovMsg = errText(e);
    }
  }
  const pct = (part, all) => (all ? Math.round((100 * part) / all) + ' %' : '–');
  function attentionText(x) {
    const p = { venue: x.venueName || x.venue || '', date: x.since ? fmtDate(x.since) : '', n: x.detail || '', email: x.detail || '' };
    if (x.kind === 'message') p.subject = x.detail || '';
    if (x.kind === 'setup') p.missing = (x.detail || '').split(',').map((m) => t(`attnMissing_${m}`)).join(', ');
    if (x.kind === 'closed') p.reason = t(`attnReason_${x.detail || 'trial_ended'}`);
    if ((x.kind === 'inactive' || x.kind === 'backup' || x.kind === 'housekeeping') && !x.since) return t(`attn_${x.kind}_never`, p);
    return t(`attn_${x.kind}`, p);
  }
  let inboxOpen = $state('');
  function openAttention(x) {
    if (x.kind === 'question') sub = 'questions';
    else if (x.kind === 'message') { inboxOpen = x.id; sub = 'inbox'; }
    else if (x.venue) onOpenVenue?.(x.venue);
  }

  // ---- venues ----
  let venues = $state(null);
  let venueMsg = $state('');
  async function loadVenues() {
    try {
      venues = (await client.platformVenues()).map((v) => ({ ...v, endDay: dayIn(v.trialEnds, v.timeZone), edit: { plan: v.plan, end: dayIn(v.trialEnds, v.timeZone) } }));
    } catch (e) {
      venues = [];
      venueMsg = errText(e);
    }
  }
  async function savePlan(v) {
    venueMsg = '';
    try {
      // the server ends the trial at the end of that day, venue time
      await client.setPlan(v.id, v.edit.plan, v.edit.plan === 'trial' ? v.edit.end : '');
      venueMsg = t('planSaved', { venue: v.name });
      await loadVenues();
    } catch (e) {
      venueMsg = errText(e);
    }
  }
  // a moment as the venue's calendar day (YYYY-MM-DD)
  const dayIn = (iso, tz) => (iso ? new Intl.DateTimeFormat('en-CA', { timeZone: tz || 'Europe/Berlin' }).format(new Date(iso)) : '');
  const changed = (v) => (v.edit.plan !== v.plan || (v.edit.plan === 'trial' && v.edit.end !== v.endDay)) && !(v.edit.plan === 'trial' && !v.edit.end);

  // ---- users ----
  let users = $state(null);
  let total = $state(0);
  let page = $state(1);
  let q = $state('');
  let userMsg = $state('');
  let picked = $state({});
  async function loadUsers() {
    try {
      const d = await client.platformUsers(q.trim(), page);
      users = d.users;
      total = d.total;
      userMsg = '';
      // only what is on screen stays selected
      picked = Object.fromEntries(Object.entries(picked).filter(([id, on]) => on && d.users.some((u) => u.id === id)));
    } catch (e) {
      users = [];
      userMsg = errText(e);
    }
  }
  async function suspend(u, on) {
    if (on && !(await ask(t('suspendConfirm', { email: u.email })))) return;
    userMsg = '';
    try {
      await client.suspendUser(u.id, on);
      await loadUsers();
    } catch (e) {
      userMsg = errText(e);
    }
  }
  const pickedIds = $derived(Object.keys(picked).filter((id) => picked[id]));

  // ---- message ----
  let msg = $state(null); // { to: 'users' | venue, label, subject, message, lang }
  let sending = $state(false);
  function messageUsers() {
    msg = { userIds: pickedIds, label: t('messageToUsers', { n: pickedIds.length }), subject: '', message: '', lang, result: '' };
  }
  function messageVenue(v) {
    msg = { venueId: v.id, label: t('messageToTeam', { venue: v.name }), subject: '', message: '', lang, result: '' };
  }
  async function sendMessage(e) {
    e.preventDefault();
    sending = true;
    try {
      const body = { subject: msg.subject, message: msg.message, lang: msg.lang, ...(msg.venueId ? { venueId: msg.venueId } : { userIds: msg.userIds }) };
      const r = await client.platformMessage(body);
      msg.result = r.failed ? t('messageSentPartly', { sent: r.sent, failed: r.failed }) : t('messageSent', { n: r.sent });
    } catch (err) {
      msg.result = errText(err);
    } finally {
      sending = false;
    }
  }

  // ---- platform emails ----
  let holder = $state(null); // { templates }
  let original = '';
  let emailMsg = $state('');
  let saving = $state(false);
  async function loadEmails() {
    try {
      const d = await client.platformEmails();
      holder = { templates: d.templates || {} };
      original = JSON.stringify(holder.templates);
    } catch (e) {
      emailMsg = errText(e);
    }
  }
  const emailsDirty = $derived(holder && JSON.stringify(holder.templates) !== original);
  async function saveEmails() {
    saving = true;
    emailMsg = '';
    try {
      const d = await client.savePlatformEmails($state.snapshot(holder.templates));
      holder = { templates: d.templates || {} };
      original = JSON.stringify(holder.templates);
      emailMsg = t('saved');
    } catch (e) {
      emailMsg = errText(e);
    } finally {
      saving = false;
    }
  }

  // ---- waiting list (confirmed sign-ups from the website) ----
  let waitlist = $state(null);
  let waitlistMsg = $state('');
  async function loadWaitlist() {
    waitlistMsg = '';
    try {
      waitlist = await client.platformWaitlist();
    } catch (e) {
      waitlist = [];
      waitlistMsg = errText(e);
    }
  }
  async function removeWaitlist(e) {
    if (!(await ask(t('waitlistRemoveConfirm', { email: e.email })))) return;
    try {
      await client.removeWaitlist(e.id);
      waitlist = waitlist.filter((x) => x.id !== e.id);
    } catch (err) {
      waitlistMsg = errText(err);
    }
  }
  const waitlistCSV = $derived(
    'data:text/csv;charset=utf-8,' + encodeURIComponent(toCSV(['email', 'lang', 'kind', 'source', 'confirmed_at'], (waitlist || []).map((e) => [e.email, e.lang, e.kind, e.source, e.confirmed_at]))),
  );

  // ---- questions from people trying the app ("Ask us!") ----
  let questions = $state(null);
  let questionsMsg = $state('');
  async function loadQuestions() {
    questionsMsg = '';
    try {
      questions = (await client.platformQuestions()) ?? [];
    } catch (e) {
      questions = [];
      questionsMsg = errText(e);
    }
  }
  async function answered(q) {
    try {
      await client.answerQuestion(q.id);
      q.answered_at = new Date().toISOString();
    } catch (e) {
      questionsMsg = errText(e);
    }
  }
  async function removeQuestion(q) {
    if (!(await ask(t('questionDeleteConfirm')))) return;
    try {
      await client.deleteQuestion(q.id);
      questions = questions.filter((x) => x.id !== q.id);
    } catch (e) {
      questionsMsg = errText(e);
    }
  }
  const replyLink = (q) => `mailto:${encodeURIComponent(q.email)}?subject=${encodeURIComponent(t('questionReplySubject'))}&body=${encodeURIComponent('\n\n> ' + q.message.replace(/\n/g, '\n> '))}`;
  const fmtWhen = (iso) => new Intl.DateTimeFormat(locale(lang), { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: 'Europe/Berlin' }).format(new Date(iso));

  $effect(() => {
    if (sub === 'questions' && questions === null) loadQuestions();
    if (sub === 'waitlist' && waitlist === null) loadWaitlist();
    if ((sub === 'overview' || sub === 'inbox') && venues === null) loadVenues();
    if (sub === 'overview' && ov === null && !ovMsg) loadOverview();
    if (sub === 'users' && users === null) loadUsers();
    if (sub === 'emails' && holder === null) loadEmails();
  });

  const fmtDate = (iso) => (iso ? new Intl.DateTimeFormat(locale(lang), { day: '2-digit', month: '2-digit', year: 'numeric', timeZone: 'Europe/Berlin' }).format(new Date(iso)) : '–');
  const todayISO = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Berlin' }).format(new Date());
  const dateLabels = $derived({ open: t('chooseDate'), prev: t('prevMonth'), next: t('nextMonth'), invalid: t('invalidDate') });
</script>

<div class="platform">
  <header class="panelhead"><h2>{t('platformTab')}</h2><p>{t('platformIntro')}</p></header>
  <div class="subtabs" role="tablist" aria-label={t('platformTab')}>
    {#each PLATFORM_TABS as x}
      <button role="tab" aria-selected={sub === x} class:active={sub === x} onclick={() => (sub = x)}>{t(TAB_LABEL[x])}</button>
    {/each}
  </div>

  {#if sub === 'overview'}
    <section aria-labelledby="ov-h">
      <h3 id="ov-h">{t('ovTitle')}</h3>
      {#if ovMsg}<p class="error" role="alert">{ovMsg}</p>{/if}
      {#if ov}
        <div class="figs">
          <div class="fig"><span class="n">{ov.venues.total}</span><span class="l">{t('ovVenues')}</span><span class="s">{t('ovVenuesSplit', { paid: ov.venues.paid, trial: ov.venues.trial, ending: ov.venues.trialEnding })}</span></div>
          <div class="fig"><span class="n">{ov.bookings.today}</span><span class="l">{t('ovBookingsToday')}</span><span class="s">{t('ovBookings7', { n: ov.bookings.days7 })} · {t('ovBookings30', { n: ov.bookings.days30 })}</span></div>
          <div class="fig"><span class="n">{pct(ov.bookings.online30, ov.bookings.days30)}</span><span class="l">{t('ovOnline')}</span><span class="s">{t('ovOnline7', { p: pct(ov.bookings.online7, ov.bookings.days7) })}</span></div>
          <div class="fig"><span class="n">{ov.guests30}</span><span class="l">{t('ovGuests')}</span></div>
          <div class="fig"><span class="n">{ov.freeText.used}<small> / {ov.freeText.cap}</small></span><span class="l">{t('ovFreeText')}</span></div>
          <div class="fig"><span class="n">{ov.waitlist.confirmed}</span><span class="l">{t('ovWaitlist')}</span><span class="s">{t('ovWaitlistPending', { n: ov.waitlist.pending })}</span></div>
          {#if ov.venues.grace || ov.venues.closed}<div class="fig warn"><span class="n">{ov.venues.grace + ov.venues.closed}</span><span class="l">{t('ovPaymentIssues')}</span><span class="s">{t('ovGraceClosed', { grace: ov.venues.grace, closed: ov.venues.closed })}</span></div>{/if}
        </div>
        <h4>{t('ovAttention')}{#if ov.attention.length} <span class="badge warn">{ov.attention.length}</span>{/if}</h4>
        {#if !ov.attention.length}
          <p class="muted">{t('ovAllGood')}</p>
        {:else}
          <ul class="attn">
            {#each ov.attention as x (x.key)}
              <li class="k-{x.kind}">
                <span class="what">{attentionText(x)}</span>
                <span class="acts">
                  {#if x.venue || x.kind === 'question'}<button onclick={() => openAttention(x)}>{t(x.kind === 'question' ? 'attnOpenQuestion' : x.kind === 'message' ? 'attnOpenMessage' : 'openDayPlan')}</button>{/if}
                  <button onclick={() => snooze(x, 1)}>{t('attnSnooze1')}</button>
                  <button onclick={() => snooze(x, 7)}>{t('attnSnooze7')}</button>
                </span>
              </li>
            {/each}
          </ul>
        {/if}
        {#if ov.snoozed}<p class="muted">{t('ovSnoozed', { n: ov.snoozed })}</p>{/if}
      {:else if !ovMsg}
        <p class="muted">{t('loading')}</p>
      {/if}
    </section>
    <section>
      {#if venueMsg}<p class="note" role="status">{venueMsg}</p>{/if}
      {#if venues === null}
        <p class="muted">{t('loading')}</p>
      {:else}
        <table>
          <thead><tr><th>{t('venueName')}</th><th>{t('owners')}</th><th>{t('plan')}</th><th>{t('trialEndsCol')}</th><th></th></tr></thead>
          <tbody>
            {#each venues as v (v.id)}
              <tr>
                <td><strong>{v.name}</strong>{#if v.demo} <span class="badge">{t('demoBadge')}</span>{/if}<br /><span class="muted">{v.id} · {t('membersCount', { n: v.members })}</span></td>
                <td>{v.owners.join(', ') || '–'}</td>
                <td>
                  {#if v.access && v.access.state !== 'ok'}<span class="badge warn">{t(`access_${v.access.state}`)}</span><br />{/if}
                  {#if v.tier}<span class="muted">{t(`tier_${v.tier}`)}</span><br />{/if}
                  <select bind:value={v.edit.plan} aria-label={t('plan')}>
                    <option value="trial">{t('plan_trial')}</option>
                    <option value="paid">{t('plan_paid')}</option>
                  </select>
                </td>
                <td>
                  {#if v.edit.plan === 'trial'}
                    <DateInput bind:value={v.edit.end} {lang} today={todayISO} label={t('trialEndsCol')} labels={dateLabels} future />
                  {:else}–{/if}
                </td>
                <td class="acts">
                  <button class="primary" disabled={!changed(v)} onclick={() => savePlan(v)}>{t('save')}</button>
                  <button onclick={() => messageVenue(v)}>{t('messageTeam')}</button>
                  <button onclick={() => onOpenVenue?.(v.id)}>{t('openDayPlan')}</button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}
    </section>
  {:else if sub === 'users'}
    <section>
      <form class="search" onsubmit={(e) => { e.preventDefault(); page = 1; loadUsers(); }}>
        <input type="search" placeholder={t('searchEmail')} bind:value={q} aria-label={t('searchEmail')} />
        <button>{t('search')}</button>
        <button type="button" disabled={!pickedIds.length} onclick={messageUsers}>{t('messageSelected', { n: pickedIds.length })}</button>
      </form>
      {#if userMsg}<p class="note" role="status">{userMsg}</p>{/if}
      {#if users === null}
        <p class="muted">{t('loading')}</p>
      {:else}
        <table>
          <thead><tr><th></th><th>{t('email')}</th><th>{t('venues')}</th><th>{t('signedUp')}</th><th>{t('lastSignIn')}</th><th></th></tr></thead>
          <tbody>
            {#each users as u (u.id)}
              <tr class:off={u.suspended}>
                <td><input type="checkbox" aria-label={u.email} bind:checked={picked[u.id]} /></td>
                <td>
                  {u.email}
                  {#if u.super}<span class="badge">{t('superuser')}</span>{/if}
                  {#if u.suspended}<span class="badge warn">{t('suspended')}</span>{/if}
                  {#if !u.confirmedAt}<span class="badge">{t('unconfirmed')}</span>{/if}
                </td>
                <td>{u.venues.map((v) => `${v.name} (${t(`role_${normRole(v.role) || "view"}`)})`).join(', ') || '–'}</td>
                <td>{fmtDate(u.createdAt)}</td>
                <td>{fmtDate(u.lastSignIn)}</td>
                <td class="acts">
                  {#if !u.super}
                    {#if u.suspended}
                      <button onclick={() => suspend(u, false)}>{t('unsuspend')}</button>
                    {:else}
                      <button class="danger" onclick={() => suspend(u, true)}>{t('suspend')}</button>
                    {/if}
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
        <div class="pager">
          <button disabled={page <= 1} onclick={() => { page--; loadUsers(); }}>‹</button>
          <span class="muted">{t('pageOf', { page, pages: Math.max(1, Math.ceil(total / 50)) })}</span>
          <button disabled={page * 50 >= total} onclick={() => { page++; loadUsers(); }}>›</button>
        </div>
      {/if}
    </section>
  {:else if sub === 'emails'}
    {#if holder}
      <Emails emails={holder} {client} {t} defaultLang={lang} mode="platform" />
      <div class="savebar">
        {#if emailMsg}<span class="muted">{emailMsg}</span>{/if}
        {#if emailsDirty}<span class="muted">{t('unsaved')}</span>{/if}
        <button class="primary" disabled={!emailsDirty || saving} onclick={saveEmails}>{t('save')}</button>
      </div>
    {:else if emailMsg}
      <p class="note">{emailMsg}</p>
    {:else}
      <p class="muted">{t('loading')}</p>
    {/if}
  {:else if sub === 'inbox'}
    {#key inboxOpen}<PlatformInbox {client} {t} {lang} {errText} venues={venues || []} openId={inboxOpen} />{/key}
  {:else if sub === 'waitlist'}
    <section>
      {#if waitlist === null}
        <p class="muted">{t('loading')}</p>
      {:else}
        {#if waitlistMsg}<p class="note" role="alert">{waitlistMsg}</p>{/if}
        <p class="muted">{waitlist.length === 1 ? t('waitlistCountOne') : t('waitlistCount', { n: waitlist.length })} {#if waitlist.length}· <a href={waitlistCSV} download="waitlist.csv">{t('downloadCsv')}</a>{/if}</p>
        {#if waitlist.length}
          <table>
            <thead><tr><th>{t('contactEmail')}</th><th>{t('waitlistKind')}</th><th>{t('language')}</th><th>{t('waitlistConfirmed')}</th><th></th></tr></thead>
            <tbody>
              {#each waitlist as e (e.id)}
                <tr><td>{e.email}</td><td>{e.kind ? t(`waitlistKind_${e.kind}`) : '–'}</td><td>{e.lang}</td><td>{fmtDate(e.confirmed_at)}</td><td><button class="linkish danger" onclick={() => removeWaitlist(e)}>{t('remove')}</button></td></tr>
              {/each}
            </tbody>
          </table>
        {/if}
      {/if}
    </section>
  {/if}

  {#if sub === 'questions'}
    <section>
      {#if questionsMsg}<p class="note" role="alert">{questionsMsg}</p>{/if}
      {#if questions === null}
        <p class="muted">{t('loading')}</p>
      {:else if !questions.length}
        <p class="muted">{t('questionsNone')}</p>
      {:else}
        <p class="muted">{t('questionsHint')}</p>
        <ul class="questions">
          {#each questions as q (q.id)}
            <li class:done={q.answered_at}>
              <p class="qhead"><strong>{q.email}</strong> · {fmtWhen(q.created_at)} · {q.lang.toUpperCase()}{#if q.page} · #{q.page}{/if}
                {#if q.answered_at}<span class="badge">{t('questionAnswered')}</span>{/if}</p>
              <p class="qtext">{q.message}</p>
              <p class="qacts">
                <a href={replyLink(q)}>{t('questionReply')}</a>
                {#if !q.answered_at}<button class="linkish" onclick={() => answered(q)}>{t('questionMarkAnswered')}</button>{/if}
                <button class="linkish danger" onclick={() => removeQuestion(q)}>{t('remove')}</button>
              </p>
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  {/if}

  {#if msg}
    <div class="overlay" role="dialog" aria-modal="true" aria-label={msg.label}>
      <form class="dialog" onsubmit={sendMessage}>
        <h3>{msg.label}</h3>
        <label>{t('emailSubject')} <input required maxlength="200" bind:value={msg.subject} /></label>
        <label>{t('messageText')} <textarea required rows="8" maxlength="5000" bind:value={msg.message}></textarea></label>
        <label>{t('emailLanguage')}
          <select bind:value={msg.lang}><option value="en">{t('lang_en')}</option><option value="de">{t('lang_de')}</option></select>
        </label>
        <p class="muted">{t('messageHint')}</p>
        {#if msg.result}<p class="note" role="status">{msg.result}</p>{/if}
        <div class="acts">
          <button type="button" onclick={() => (msg = null)}>{t('close')}</button>
          <button class="primary" disabled={sending || !!msg.result}>{t('send')}</button>
        </div>
      </form>
    </div>
  {/if}
</div>

<style>
  .figs { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 12px; margin: 12px 0 22px; }
  .fig { border: 1px solid var(--line); border-radius: 12px; padding: 12px 14px; display: flex; flex-direction: column; gap: 2px; }
  .fig.warn { border-color: #f1b8b3; }
  .fig .n { font-size: 1.5rem; font-weight: 600; }
  .fig .n small { font-size: 0.9rem; color: var(--muted); font-weight: 400; }
  .fig .l { font-size: 0.85rem; }
  .fig .s { font-size: 0.78rem; color: var(--muted); }
  .attn { list-style: none; margin: 0; padding: 0; }
  .attn li { display: flex; justify-content: space-between; gap: 12px; align-items: center; border-top: 1px solid var(--line-soft); padding: 8px 0; flex-wrap: wrap; }
  .attn .k-housekeeping .what, .attn .k-backup .what, .attn .k-payment .what { color: #b3261e; }
  .questions { list-style: none; margin: 0; padding: 0; }
  .questions li { border-top: 1px solid var(--line-soft); padding: 14px 0; }
  .questions li.done { opacity: 0.6; }
  .qhead { margin: 0 0 6px; font-size: 0.9rem; color: var(--muted); display: flex; gap: 6px; flex-wrap: wrap; align-items: center; }
  .qhead strong { color: var(--ink); }
  .qtext { margin: 0 0 8px; white-space: pre-wrap; }
  .qacts { margin: 0; display: flex; gap: 16px; align-items: center; font-size: 0.9rem; }
  .badge { background: var(--paper-2); border-radius: 999px; padding: 1px 8px; font-size: 0.8rem; }
  .platform { max-width: 1120px; }
  .panelhead { margin: 18px 0 4px; }
  .panelhead h2 { font-size: 1.45rem; margin: 0 0 4px; }
  .panelhead p { margin: 0; color: var(--muted); max-width: 760px; }
  .subtabs { display: flex; gap: 4px; border-bottom: 2px solid var(--line); margin-top: 10px; }
  .subtabs button { background: none; border: 0; border-bottom: 3px solid transparent; margin-bottom: -2px; padding: 10px 14px; font-size: 0.95rem; color: var(--muted); cursor: pointer; }
  .subtabs button.active { color: var(--primary-ink); border-bottom-color: var(--primary); font-weight: 600; }
  section { background: var(--card); border: 1px solid var(--line); border-radius: 14px; padding: 26px 30px 28px; margin-top: 28px; overflow-x: auto; }
  table { width: 100%; border-collapse: collapse; font-size: 0.9rem; }
  th { text-align: left; color: var(--muted); font-weight: 500; padding: 6px 8px; border-bottom: 1px solid var(--line-soft); }
  td { padding: 8px; border-bottom: 1px solid var(--line-soft); vertical-align: top; }
  tr.off td { color: #8a8794; }
  .acts { display: flex; gap: 6px; flex-wrap: wrap; justify-content: flex-end; }
  button { border: 1px solid var(--line); background: #fff; border-radius: 8px; padding: 6px 12px; cursor: pointer; font: inherit; }
  button.primary { background: var(--primary); border-color: var(--primary); color: #fff; }
  button.danger { color: #b3261e; }
  button:disabled { opacity: 0.5; cursor: default; }
  select, input:not([type=checkbox]), textarea { font: inherit; padding: 7px 10px; border: 1px solid var(--line); border-radius: 8px; box-sizing: border-box; }
  .search { display: flex; gap: 8px; margin-bottom: 12px; flex-wrap: wrap; }
  .search input { flex: 1; min-width: 200px; }
  .badge { font-size: 0.72rem; background: var(--primary-soft); color: var(--primary-ink); border-radius: 999px; padding: 1px 8px; margin-left: 4px; }
  .badge.warn { background: #fde2e0; color: #b3261e; }
  .muted { color: var(--muted); font-size: 0.85rem; }
  .note { background: var(--paper); border-radius: 8px; padding: 8px 12px; }
  .pager { display: flex; gap: 10px; align-items: center; justify-content: flex-end; margin-top: 10px; }
  .savebar { position: sticky; bottom: 0; display: flex; gap: 12px; justify-content: flex-end; align-items: center; background: var(--card); border: 1px solid var(--line); padding: 12px 16px; margin-top: 28px; border-radius: 14px; box-shadow: 0 -2px 10px rgba(0,0,0,.05); }
  .overlay { position: fixed; inset: 0; background: rgba(22, 21, 26, 0.35); display: flex; align-items: center; justify-content: center; z-index: 50; }
  .dialog { background: #fff; border-radius: 14px; padding: 20px; width: min(560px, 92vw); display: flex; flex-direction: column; gap: 10px; }
  .dialog label { display: flex; flex-direction: column; gap: 4px; font-size: 0.9rem; }
  .dialog h3 { margin: 0; }
</style>
