<script>
  import { tick } from 'svelte';
  import { timeOff } from './lib/price.js';
  import { client, ApiError } from './lib/api.js';
  import { pickLang, t as translate, languages, ownText } from './lib/i18n.js';
  import { themeStyle } from './lib/theme.js';
  import { pictureUrl } from './lib/api.js';
  import { money, time, day, today, durationKey, phoneOk } from './lib/format.js';
  import { readLink, linkFor } from './lib/manage.js';
  import { solve } from './lib/robot.js';
  import DateInput from '../../../packages/dateinput/DateInput.svelte';

  let { api = '', venue = '', lang = '', offer: preselect = '', offers: offerFilter = '', theme = '', draft = null, booking: bookingAttr = '', token: tokenAttr = '', fetch: fetchImpl = undefined } = $props();

  const c = $derived(client(api, venue, fetchImpl));

  let v = $state(null);
  let currentLang = $state('en');
  let step = $state('loading'); // loading | pick | details | done | manage | error
  let offerId = $state('');
  let guests = $state(2);
  let cats = $state({}); // guests per price category (kids, adults)
  let addons = $state({}); // quantity per add-on
  let quote = $state(null);
  let quotePending = $state(false);
  let quoteError = $state(false);
  let quoteSeq = 0;
  // Times can only be chosen and booked once the price for the current
  // choice is known: never show or book against a stale or missing price.
  const priceReady = $derived(!quotePending && !quoteError && quote !== null);
  let duration = $state(60);
  // seating: the resource type the guest prefers among the offer's
  // alternatives (terrace or inside); '' = no preference
  let seating = $state('');
  let date = $state('');
  let slots = $state([]);
  let alternatives = $state([]);
  let slotsLoading = $state(false);
  // While times load, as many empty boxes as last time: the layout stays put.
  let slotGhosts = $state(5);
  let ghostMore = $state(false);
  // A long list of times overwhelms: the first few, then more on request.
  const FIRST_TIMES = 5;
  const MORE_TIMES = 10;
  let shown = $state(FIRST_TIMES);
  let mShown = $state(FIRST_TIMES);
  let grid = $state();
  let mGrid = $state();
  // reveal more and put the keyboard focus on the first new time
  async function showMore(which) {
    const from = which === 'm' ? mShown : shown;
    if (which === 'm') mShown += MORE_TIMES;
    else shown += MORE_TIMES;
    await tick();
    (which === 'm' ? mGrid : grid)?.querySelectorAll('.slot')[from]?.focus();
  }
  // placeholders while loading: what will show first
  function ghostsFor(list) {
    if (!list.length) return;
    slotGhosts = Math.min(list.length, FIRST_TIMES);
    ghostMore = list.length > FIRST_TIMES;
  }
  let chosen = $state(null);
  let takenNotice = $state(false);
  let form = $state({ name: '', email: '', phone: '', notes: '' });
  // answers to the venue's own questions (fields asked online)
  let answers = $state({});
  // the guest ticked the venue's newsletter (they confirm by email)
  let newsletter = $state(false);
  let askedNewsletter = $state(false);
  let formError = $state('');
  let submitting = $state(false);
  let result = $state(null);
  // free-text search
  let askText = $state('');
  let asking = $state(false);
  let askResult = $state(null); // { options } | { error }
  let expanded = $state({}); // offer id → all times shown
  let picked = $state(null); // the proposal the guest selected
  let reqSeq = 0;

  const t = (key, vars) => translate(currentLang, key, vars);
  // the venue's own wording and pictures; the admin preview passes its
  // unsaved draft ({ texts, logo, pictures: { offerId: pictureId },
  // assistantOn, newsletterOff }): the free-text search follows the
  // draft's switch; the newsletter shows only once saved (its texts and
  // links come from the server), but switching it off hides it at once
  const own = (key) => ownText(draft ? draft.texts : v?.theme?.texts, key, currentLang);
  const logo = $derived(draft ? draft.logo : v?.theme?.logo);
  // the draft's switch wins (the admin only turns it on where the plan allows)
  const askOn = $derived(draft && 'assistantOn' in draft ? !!draft.assistantOn : !!v?.assistant && !draft?.assistantOff);
  const newsletterOffer = $derived(draft?.newsletterOff ? null : v?.newsletter);
  const offerPicture = (o) => (draft?.pictures ? draft.pictures[o.id] : o.picture);
  const picUrl = (id) => pictureUrl(api, venue, id);
  const dateLabels = $derived({ open: t('chooseDate'), prev: t('prevMonth'), next: t('nextMonth'), prevDay: t('prevDay'), nextDay: t('nextDay'), invalid: t('invalidDate') });
  const offer = $derived(v?.offers.find((o) => o.id === offerId));
  const categories = $derived(offer?.price.categories || []);
  const selection = () => ({
    ...(categories.length ? { categories: { ...cats } } : {}),
    addOns: Object.fromEntries(Object.entries(addons).filter(([, n]) => n > 0)),
  });
  const name = (i18n) => i18n?.[currentLang] || i18n?.en || Object.values(i18n || {})[0] || '';

  // offers="a,b": only these offers (in the venue's order); unknown ids are
  // ignored, and if none match, all offers are shown.
  function limitOffers(venue, filter) {
    const ids = String(filter || '').split(',').map((x) => x.trim()).filter(Boolean);
    const only = venue.offers.filter((o) => ids.includes(o.id));
    // allOffers: the manage view needs the offer of any booking of the venue
    return { ...venue, allOffers: venue.offers, offers: ids.length && only.length ? only : venue.offers };
  }

  // The venue's theme (from its settings) as CSS defaults; CSS variables set
  // on the element by the page still win.
  const mode = $derived(theme || v?.theme?.mode || 'light');
  const venueStyle = $derived(themeStyle(v?.theme || {}, mode));

  // The manage link: attributes, else #booking=…&token=… on the page.
  function manageParams() {
    if (bookingAttr && tokenAttr) return { id: bookingAttr, token: tokenAttr };
    return readLink(venue);
  }

  async function load() {
    try {
      v = limitOffers(await c.venue(), offerFilter);
      currentLang = pickLang(lang, v.defaultLang);
      date = today(v.timeZone);
      const m = manageParams();
      const back = returnedBooking();
      if (back) await openReturned(back).catch(() => startBooking());
      else if (m) await openManage(m.id, m.token);
      else if (v.paused) step = 'paused';
      else startBooking();
    } catch (e) {
      step = 'error';
    }
  }

  function startBooking() {
    const first = v.offers.find((o) => o.id === preselect) || v.offers[0];
    selectOffer(first.id);
    step = 'pick';
  }

  // ---- manage an existing booking (guest) ----
  let mb = $state(null); // the booking, guest view
  let mToken = '';
  let mMode = $state('view'); // view | change | cancelled
  let mDate = $state('');
  let mDuration = $state(60);
  let mGuests = $state(2);
  let mSlots = $state([]);
  let mLoading = $state(false);
  let mChosen = $state(null);
  let mError = $state('');
  let mBusy = $state(false);
  let mSeq = 0;
  let mQuote = $state(null); // price for the new choice
  let mStatus = $state(''); // announced after a change
  let confirmCancel = $state(false);
  const mOffer = $derived(mb && (v?.allOffers || v?.offers || []).find((o) => o.id === mb.offerId));
  const future = (iso) => iso && new Date(iso) > new Date();
  const canChange = $derived(mb && mb.status !== 'cancelled' && future(mb.changeDeadline));
  const canCancel = $derived(mb && mb.status !== 'cancelled' && future(mb.cancelDeadline));
  // parts of the booking the venue lets guests change online
  const mayChange = (part) => !mb?.fixed?.includes(part);
  const when = (iso) => `${day(iso, v.timeZone, currentLang)} ${time(iso, v.timeZone, currentLang, v.timeFormat)}`;

  const manageError = (err) => {
    const code = err instanceof ApiError ? err.code : '';
    return t({ venue_paused: 'paused', too_late: 'tooLate', not_online: 'notOnline', unavailable: 'taken', busy: 'busy', forbidden: 'manageNotFound', not_found: 'manageNotFound', wrong_state: 'cannotChange' }[code] || 'error');
  };

  async function openManage(id, token) {
    mToken = token;
    mError = '';
    step = 'manage';
    mMode = 'view';
    try {
      mb = await c.booking(id, token);
      if (mb.venueId !== v.id) throw new ApiError(404, { error: 'not_found' });
    } catch (err) {
      mb = null;
      mError = manageError(err);
    }
  }

  // after a refused change/cancel: show what the server has now
  async function reloadBooking() {
    try {
      mb = await c.booking(mb.id, mToken);
    } catch {}
  }

  // the link guests keep (until confirmation emails deliver it)
  const manageLink = (b, token) => linkFor(b.id, token, v.id);
  let copied = $state(false);
  async function copyLink(link) {
    try {
      await navigator.clipboard.writeText(link);
      copied = true;
    } catch {}
  }

  function startChange() {
    mMode = 'change';
    mDate = mb.date > today(v.timeZone) ? mb.date : mb.date || today(v.timeZone); // business date
    mStatus = '';
    mQuote = null;
    mDuration = mb.duration;
    mGuests = mb.guests;
    mChosen = null;
    mError = '';
    loadManageSlots();
  }

  async function loadManageSlots() {
    const seq = ++mSeq;
    mLoading = true;
    mChosen = null;
    try {
      const s = await c.availability({ offer: mb.offerId, guests: mGuests, date: mDate, duration: mDuration, booking: mb.id }, mToken);
      if (seq === mSeq) {
        // a fixed time: only the booking's own start (e.g. for a longer stay)
        mSlots = mayChange('time') ? s : s.filter((sl) => new Date(sl.start).getTime() === new Date(mb.start).getTime());
        mShown = FIRST_TIMES;
        ghostsFor(s);
      }
    } catch {
      if (seq === mSeq) mSlots = [];
    } finally {
      if (seq === mSeq) mLoading = false;
    }
  }

  const hasCategories = $derived(!!mOffer?.price.categories?.length);

  async function pickManageSlot(sl) {
    mChosen = sl;
    mQuote = null;
    try {
      mQuote = await c.quote({ offer: mb.offerId, guests: hasCategories ? mb.guests : mGuests, duration: mDuration, selection: mb.selection || {}, date: mDate, start: sl.start });
    } catch {}
  }

  async function saveChange() {
    mBusy = true;
    mError = '';
    try {
      const body = { date: mDate, start: mChosen.start, duration: mDuration };
      if (!hasCategories && mayChange('guests')) body.guests = mGuests;
      const before = mb.status;
      mb = await c.change(mb.id, mToken, body);
      mMode = 'view';
      mStatus = mb.status === 'requested' && before !== 'requested' ? t('changeNeedsApproval') : t('changed', { when: when(mb.start) });
    } catch (err) {
      mError = manageError(err);
      if (err instanceof ApiError && err.code === 'unavailable') loadManageSlots();
      else reloadBooking();
    } finally {
      mBusy = false;
    }
  }

  // two-step cancel inside the widget (window.confirm is blocked in
  // sandboxed iframes)
  async function cancelBooking() {
    confirmCancel = false;
    mBusy = true;
    mError = '';
    mStatus = '';
    try {
      mb = await c.cancel(mb.id, mToken);
      mMode = 'cancelled';
    } catch (err) {
      mError = manageError(err);
      reloadBooking();
    } finally {
      mBusy = false;
    }
  }

  const holdOpen = $derived(mb?.status === 'pending_payment' && future(mb.holdExpires));
  async function payManaged() {
    mBusy = true;
    try {
      mb = await c.pay(mb.id, mToken);
    } catch (err) {
      mError = manageError(err);
    } finally {
      mBusy = false;
    }
  }

  function selectOffer(id) {
    offerId = id;
    seating = '';
    const o = v.offers.find((x) => x.id === id);
    guests = Math.min(Math.max(guests, o.minGuests), o.maxGuests);
    if (!o.durations.includes(duration)) duration = o.durations[0];
    cats = o.price.categories?.length ? { [o.price.categories[0].id]: guests } : {};
    addons = {};
    chosen = null;
    refresh();
  }

  function params() {
    return { offer: offerId, guests, date, duration, ...(seating ? { seating } : {}) };
  }
  // the types the guest can choose between for the offer, if any
  const seatingChoices = $derived.by(() => {
    const rq = offer?.requirements?.find((r) => r.alternatives?.length);
    if (!rq) return [];
    return [rq.typeId, ...rq.alternatives].map((id) => v.resourceTypes.find((x) => x.id === id)).filter(Boolean);
  });

  async function requote() {
    const my = ++quoteSeq;
    quotePending = true;
    try {
      // with a chosen time, its price by time
      const q = await c.quote({ offer: offerId, guests, duration, selection: selection(), ...(chosen ? { date, start: chosen.start } : {}) });
      if (my === quoteSeq) { quote = q; quoteError = false; }
    } catch {
      if (my === quoteSeq) { quote = null; quoteError = true; }
    } finally {
      if (my === quoteSeq) quotePending = false;
    }
  }

  async function refresh() {
    if (!offerId || !date) return;
    requote();
    const seq = ++reqSeq;
    slotsLoading = true;
    chosen = null;
    alternatives = [];
    try {
      const s = await c.availability(params());
      if (seq !== reqSeq) return;
      slots = s;
      shown = FIRST_TIMES;
      ghostsFor(s);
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

  // With categories the party size is the sum of the category counts.
  function changeCat(id, d) {
    const next = (cats[id] || 0) + d;
    const total = guests + d;
    if (next < 0 || total < offer.minGuests || total > offer.maxGuests) return;
    cats = { ...cats, [id]: next };
    guests = total;
    refresh();
  }

  function setAddon(a, n) {
    const max = a.perPerson ? 1 : a.max || 99;
    addons = { ...addons, [a.id]: Math.min(Math.max(n, 0), max) };
    requote();
  }

  function choose(slot) {
    chosen = slot;
    takenNotice = false;
    step = 'details';
    requote(); // the price of this time (prices by time)
  }

  const emailOk = (s) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(s);

  async function submit(e) {
    e.preventDefault();
    if (!form.name.trim() || !emailOk(form.email.trim())) {
      formError = t('required');
      return;
    }
    if (form.phone.trim() && !phoneOk(form.phone)) {
      formError = t('phoneInvalid');
      return;
    }
    formError = '';
    submitting = true;
    try {
      const fields = Object.fromEntries(Object.entries(answers).filter(([, x]) => String(x).trim() !== ''));
      result = await c.book({ ...params(), start: chosen.start, ...form, lang: currentLang, selection: selection(), ...(Object.keys(fields).length ? { fields } : {}), ...(newsletter && newsletterOffer ? { newsletter: true } : {}) });
      askedNewsletter = newsletter && !!newsletterOffer;
      step = 'done';
    } catch (err) {
      if (err instanceof ApiError && err.code === 'unavailable') {
        takenNotice = true;
        alternatives = err.details.alternatives || [];
        slots = [];
        step = 'pick';
        refresh();
      } else if (err instanceof ApiError && err.code === 'venue_paused') {
        step = 'paused';
      } else {
        formError = t('error');
      }
    } finally {
      submitting = false;
    }
  }

  const holdMinutes = (b) =>
    b.holdExpires ? Math.max(1, Math.round((new Date(b.holdExpires) - Date.now()) / 60000)) : 15;

  // Paying online: off to Mollie's payment page; Mollie brings the guest
  // back to this page (?paid_booking=…), where the booking is picked up
  // again (its manage token waits in sessionStorage). Without a payment
  // provider (development) the answer is the booking itself.
  const PAY_KEY = 'booking-widget.pay.';
  async function pay() {
    formError = '';
    paying = true;
    try {
      const token = result.manageToken;
      const here = new URL(location.href);
      here.searchParams.delete('paid_booking');
      here.hash = '';
      const r = await c.pay(result.id, token, { returnUrl: here.toString() });
      if (r?.checkoutUrl) {
        try {
          sessionStorage.setItem(PAY_KEY + result.id, token);
        } catch {}
        location.href = r.checkoutUrl;
        return;
      }
      result = { ...r, manageToken: token }; // keep the manage link
    } catch {
      formError = t('error');
    }
    paying = false;
  }
  let paying = $state(false);

  // back from Mollie: the booking as it is now (the payment is confirmed
  // by Mollie's webhook, often a moment later: asked again a few times)
  function returnedBooking() {
    try {
      const id = new URL(location.href).searchParams.get('paid_booking');
      const token = id && sessionStorage.getItem(PAY_KEY + id);
      return token ? { id, token } : null;
    } catch {
      return null;
    }
  }
  async function openReturned({ id, token }) {
    try {
      const here = new URL(location.href);
      here.searchParams.delete('paid_booking');
      history.replaceState(history.state, '', here.toString());
    } catch {}
    let b = await c.booking(id, token);
    if (b.venueId !== v.id) throw new Error('other venue');
    offerId = b.offerId;
    result = { ...b, manageToken: token };
    step = 'done';
    for (let i = 0; i < 10 && b.status === 'pending_payment' && !b.transfer?.chosen; i++) {
      checkingPay = true;
      await new Promise((r) => setTimeout(r, 2000));
      b = await c.booking(id, token);
      result = { ...b, manageToken: token };
    }
    checkingPay = false;
    if (b.status !== 'pending_payment') {
      try {
        sessionStorage.removeItem(PAY_KEY + id);
      } catch {}
    }
  }
  let checkingPay = $state(false);

  // the deposit by bank transfer instead (the booking stays reserved)
  let transferBusy = $state(false);
  async function chooseTransfer() {
    transferBusy = true;
    formError = '';
    try {
      const token = result.manageToken;
      result = { ...(await c.transfer(result.id, token)), manageToken: token };
    } catch {
      formError = t('error');
    } finally {
      transferBusy = false;
    }
  }
  async function chooseTransferManaged() {
    mBusy = true;
    try {
      mb = await c.transfer(mb.id, mToken);
    } catch (err) {
      mError = manageError(err);
    } finally {
      mBusy = false;
    }
  }

  function restart() {
    result = null;
    chosen = null;
    copied = false;
    mb = null;
    confirmCancel = false;
    if (!offerId) startBooking();
    form = { name: '', email: '', phone: '', notes: '' };
    answers = {};
    newsletter = false;
    askedNewsletter = false;
    step = 'pick';
    refresh();
  }

  // how long an offer takes: "2 h", or "1 h – 3 h" when the guest chooses
  const dur = (m) => t(...durationKey(m));
  const durations = (o) => {
    const d = [...o.durations].sort((a, b) => a - b);
    return d.length > 1 ? `${dur(d[0])} – ${dur(d[d.length - 1])}` : dur(d[0]);
  };

  // "15:00–17:00": the time with its end, for hover and screen readers
  const span = (sl) => (sl.end ? `${time(sl.start, v.timeZone, currentLang, v.timeFormat)}–${time(sl.end, v.timeZone, currentLang, v.timeFormat)}` : undefined);

  // The robot check uses the browser's PBKDF2, which needs https: on a page
  // without it the free-text search is left out (picking works as before).
  const robotReady = typeof globalThis.crypto?.subtle?.deriveBits === 'function';

  // The robot check for the next question: fetched and solved as soon as
  // the guest starts typing, so it is usually ready when they press Find.
  let proofJob = null;
  function prepareProof() {
    if (!proofJob) {
      const job = c.challenge().then(solve);
      job.catch(() => { if (proofJob === job) proofJob = null; }); // failed: try again next time
      proofJob = job;
    }
    return proofJob;
  }
  // ---- Find my booking: the manage links again, by email ----
  let findOpen = $state(false);
  let findEmail = $state('');
  let findState = $state(''); // '' | busy | sent | error text
  async function findBooking(e) {
    e.preventDefault();
    findState = 'busy';
    try {
      const proof = await c.findChallenge().then(solve);
      await c.findBooking(findEmail.trim(), proof);
      findState = 'sent';
    } catch (err) {
      findState = t(err?.code === 'rate_limited' ? 'findLimit' : err?.code === 'invalid_email' ? 'findInvalid' : 'error');
    }
  }

  async function askOnce() {
    const job = prepareProof();
    proofJob = null; // each answer works once
    return c.ask(askText.trim(), currentLang, v.offers.map((o) => o.id), await job);
  }

  async function ask(e) {
    e.preventDefault();
    if (!askText.trim() || asking) return;
    asking = true;
    askResult = null;
    picked = null;
    try {
      // a stale answer (the page sat open for a while): once more, fresh
      const a = await askOnce().catch((err) => {
        if (err instanceof ApiError && err.code === 'robot_check') return askOnce();
        throw err;
      });
      // only offers this widget shows
      // one option per offer with its times; flatten to proposals ({offer,
      // guests, date, duration, start, end, price, deposit}) for selecting
      const opts = (a.options || []).filter((o) => v.offers.some((x) => x.id === o.offer) && o.times?.length);
      askResult = { options: opts.map((o) => ({ ...o, times: o.times.map((tm) => ({ offer: o.offer, guests: o.guests, date: o.date, duration: o.duration, ...tm })) })) };
      expanded = {};
    } catch {
      askResult = { error: true };
    } finally {
      asking = false;
    }
  }

  // "Clear search": the text and its results go, ready for a new search
  let askInput = $state(null);
  function clearAsk() {
    askText = '';
    askResult = null;
    picked = null;
    expanded = {};
    askInput?.focus();
  }

  // a click selects a proposal (and fills in the form below), a second
  // click deselects it; "continue" takes it to the details step
  function toggleProposal(p) {
    if (picked === p) {
      picked = null;
      return;
    }
    const o = v.offers.find((x) => x.id === p.offer);
    if (!o) return;
    picked = p;
    offerId = o.id;
    guests = p.guests;
    duration = p.duration;
    date = p.date;
    cats = o.price.categories?.length ? { [o.price.categories[0].id]: p.guests } : {};
    addons = {};
    refresh();
  }

  function takeProposal(p) {
    const o = v.offers.find((x) => x.id === p.offer);
    if (!o) return;
    offerId = o.id;
    guests = p.guests;
    duration = p.duration;
    date = p.date;
    cats = o.price.categories?.length ? { [o.price.categories[0].id]: p.guests } : {};
    addons = {};
    refresh();
    choose({ start: p.start, end: p.end, price: p.price, deposit: p.deposit });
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

{#snippet bankDetails(tr)}
  <dl class="bank">
    <dt>{t('bankHolder')}</dt><dd>{tr.holder}</dd>
    <dt>{t('bankIban')}</dt><dd class="mono">{tr.iban}</dd>
    {#if tr.bic}<dt>{t('bankBic')}</dt><dd class="mono">{tr.bic}</dd>{/if}
    {#if tr.bank}<dt>{t('bankName')}</dt><dd>{tr.bank}</dd>{/if}
    <dt>{t('bankAmount')}</dt><dd>{money(tr.amount, currentLang)}</dd>
    <dt>{t('bankReference')}</dt><dd class="mono">{tr.reference}</dd>
    <dt>{t('bankDue')}</dt><dd>{day(tr.due, v.timeZone, currentLang)}</dd>
  </dl>
{/snippet}

<div class="w" class:dark={mode === 'dark'} lang={currentLang} style={venueStyle}>
  {#if step === 'loading'}
    <p class="muted">{t('loading')}</p>
  {:else if step === 'error'}
    <p class="error">{t('error')}</p>
  {:else}
    <header>
      {#if picUrl(logo)}<img class="logo" src={picUrl(logo)} alt={v.name} />{/if}
      <h2>{own('title') || t('title')} <span class="venue">{v.name}</span></h2>
      {#if name(v.description)}<p class="about">{name(v.description)}</p>{/if}
      <label class="lang">
        <span class="sr">{t('language')}</span>
        <select bind:value={currentLang}>
          {#each languages as l}<option value={l}>{l.toUpperCase()}</option>{/each}
        </select>
      </label>
    </header>

    {#if step === 'paused'}
      <p class="note" role="status">{t('paused')}</p>
      {#if v.contact?.phone || v.contact?.email}<p class="muted">{t('pausedContact')} {[v.contact.phone, v.contact.email].filter(Boolean).join(' · ')}</p>{/if}
    {:else if step === 'pick'}
      {#if askOn && robotReady}
        <section class="ask">
          <form onsubmit={ask}>
            <label for="ask-{venue}">{t('askTitle')}</label>
            <div class="askrow">
              <input id="ask-{venue}" maxlength="500" placeholder={t('askPlaceholder')} bind:value={askText} bind:this={askInput} onfocus={prepareProof} />
              <button type="submit" class="primary" disabled={asking || !askText.trim()}>{asking ? t('askBusy') : t('askButton')}</button>
            </div>
            <p class="muted small">{t('askHint')}</p>
          </form>
          {#if askResult}
            <div class="askclear"><button type="button" class="link" onclick={clearAsk}><span aria-hidden="true">✕ </span>{t('askClear')}</button></div>
          {/if}
          {#if askResult?.error}
            <p class="notice">{t('askError')}</p>
          {:else if askResult && !askResult.options.length}
            <p class="notice">{t('askNone')}</p>
          {:else if askResult}
            <div class="proposals">
              {#each askResult.options as op (op.offer)}
                {@const o = v.offers.find((x) => x.id === op.offer)}
                {@const first = op.times[0]}
                {@const inOp = picked && picked.offer === op.offer}
                <div class="proposal" class:active={inOp}>
                  <div class="phead">
                    <strong>{name(o.name)}</strong>
                    <span class="muted">{t('guestsN', { n: op.guests })} · {day(first.start, v.timeZone, currentLang)}</span>
                  </div>
                  {#if op.uses?.length}
                    <span class="small">{t('askIncludes')} {op.uses.map((u) => (u.count ? `${u.count} × ${name(u.name)}` : name(u.name))).join(', ')}</span>
                  {/if}
                  <div class="ptimes">
                    {#each expanded[op.offer] ? [...op.times].sort((x, y) => x.start.localeCompare(y.start)) : [first] as tm (tm.start)}
                      <button type="button" class="ptime" class:active={picked === tm} aria-pressed={picked === tm} onclick={() => toggleProposal(tm)}>
                        {time(tm.start, v.timeZone, currentLang, v.timeFormat)}–{time(tm.end, v.timeZone, currentLang, v.timeFormat)}
                      </button>
                    {/each}
                  </div>
                  <span class="muted small">{money((inOp ? picked : first).price, currentLang) + ((inOp ? picked : first).deposit ? ` · ${t(v.payLater ? 'depositLater' : 'deposit')} ${money((inOp ? picked : first).deposit, currentLang)}` : '')}</span>
                  {#if op.times.length > 1}
                    <button type="button" class="link" aria-expanded={!!expanded[op.offer]} onclick={() => (expanded = { ...expanded, [op.offer]: !expanded[op.offer] })}>
                      {expanded[op.offer] ? t('askFewer') : t('askMore', { n: op.times.length - 1 })}
                    </button>
                  {/if}
                </div>
              {/each}
            </div>
            {#if picked}
              <button type="button" class="primary next" onclick={() => takeProposal(picked)}>{t('askContinue')}</button>
            {/if}
          {/if}
          <p class="muted small or">{t('askOr')}</p>
        </section>
      {/if}
      <section>
        <h3>{own('chooseOffer') || t('chooseOffer')}</h3>
        <div class="offers" role="radiogroup">
          {#each v.offers as o}
            <button type="button" role="radio" aria-checked={o.id === offerId} class="offer" class:active={o.id === offerId} class:pictured={!!picUrl(offerPicture(o))} onclick={() => selectOffer(o.id)}>
              {#if picUrl(offerPicture(o))}<img class="ophoto" src={picUrl(offerPicture(o))} alt="" loading="lazy" />{/if}
              <span class="oname">{name(o.name)}</span>
              {#if o.durations?.length}<span class="muted">{durations(o)}</span>{/if}
              {#if o.price.categories?.length}<span class="muted">{t('fromPerPerson', { price: money(Math.min(...o.price.categories.map((c) => c.perPerson)), currentLang) })}</span>
              {:else if o.price.perPerson}<span class="muted">{t('pricePerPerson', { price: money(o.price.perPerson, currentLang) })}</span>{/if}
            </button>
          {/each}
        </div>
      </section>

      <section class="row">
        {#if categories.length}
          {#each categories as cat}
            <div class="field">
              <span class="label" id="cat-{cat.id}">{name(cat.name)} · {money(cat.perPerson, currentLang)}</span>
              <div class="stepper" role="group" aria-labelledby="cat-{cat.id}">
                <button type="button" aria-label={t('fewer')} onclick={() => changeCat(cat.id, -1)} disabled={!(cats[cat.id] > 0) || guests <= offer.minGuests}>−</button>
                <output>{cats[cat.id] || 0}</output>
                <button type="button" aria-label={t('more')} onclick={() => changeCat(cat.id, 1)} disabled={guests >= offer.maxGuests}>+</button>
              </div>
            </div>
          {/each}
        {:else}
        <div class="field">
          <span class="label" id="guests-label">{t('guests')}</span>
          <div class="stepper" role="group" aria-labelledby="guests-label">
            <button type="button" aria-label={t('fewer')} onclick={() => changeGuests(-1)} disabled={guests <= offer.minGuests}>−</button>
            <output>{guests}</output>
            <button type="button" aria-label={t('more')} onclick={() => changeGuests(1)} disabled={guests >= offer.maxGuests}>+</button>
          </div>
        </div>
        {/if}
        {#if offer.durations.length > 1}
          <div class="field">
            <span class="label">{t('duration')}</span>
            <div class="chips">
              {#each offer.durations as d}
                {@const [k, vars] = durationKey(d)}
                <button type="button" class="chip" class:active={d === duration} aria-pressed={d === duration} onclick={() => { duration = d; refresh(); }}>{t(k, vars)}</button>
              {/each}
            </div>
          </div>
        {/if}
        {#if seatingChoices.length}
          <div class="field">
            <span class="label">{t('seating')}</span>
            <div class="chips">
              <button type="button" class="chip" class:active={!seating} aria-pressed={!seating} onclick={() => { seating = ''; refresh(); }}>{t('seatingAny')}</button>
              {#each seatingChoices as ty (ty.id)}
                <button type="button" class="chip" class:active={seating === ty.id} aria-pressed={seating === ty.id} onclick={() => { seating = ty.id; refresh(); }}>{name(ty.name)}</button>
              {/each}
            </div>
          </div>
        {/if}
        <div class="field">
          <span class="label">{t('date')}</span>
          <DateInput bind:value={date} min={today(v.timeZone)} today={today(v.timeZone)} onchange={refresh} future steps lang={currentLang} label={t('date')} labels={dateLabels} />
        </div>
      </section>

      {#if offer.addOns?.length}
        <section>
          <h3>{t('addOns')}</h3>
          <div class="addons">
            {#each offer.addOns as a}
              <div class="addon">
                <span>{name(a.name)} <span class="muted">· {a.perPerson ? `${money(a.price, currentLang)} × ${guests}` : t('each', { price: money(a.price, currentLang) })}</span></span>
                {#if a.perPerson}
                  <label class="check"><input type="checkbox" checked={addons[a.id] > 0} onchange={(e) => setAddon(a, e.currentTarget.checked ? 1 : 0)} /> {t('forEveryone')}</label>
                {:else}
                  <div class="stepper small">
                    <button type="button" aria-label={t('fewer')} onclick={() => setAddon(a, (addons[a.id] || 0) - 1)} disabled={!(addons[a.id] > 0)}>−</button>
                    <output>{addons[a.id] || 0}</output>
                    <button type="button" aria-label={t('more')} onclick={() => setAddon(a, (addons[a.id] || 0) + 1)} disabled={a.max > 0 && addons[a.id] >= a.max}>+</button>
                  </div>
                {/if}
              </div>
            {/each}
          </div>
        </section>
      {/if}

      <section>
        <h3>{t('chooseTime')} <span class="muted dur">· {dur(duration)}</span></h3>
        {#if takenNotice}<p class="notice">{t('taken')}</p>{/if}
        {#if slotsLoading}
          <div class="slots" aria-busy="true">
            <span class="sr" role="status">{t('loading')}</span>
            {#each { length: slotGhosts } as _}<span class="slot ghost-slot" aria-hidden="true">00:00</span>{/each}
          </div>
          {#if ghostMore}<span class="more-times ghost-more" aria-hidden="true">…</span>{/if}
          <p class="total" aria-hidden="true">{t('total')}{t('colon')} <strong>…</strong></p>
        {:else if slots.length}
          <div class="slots" bind:this={grid}>
            {#each slots.slice(0, shown) as s}
              <button type="button" class="slot" disabled={!priceReady} title={span(s)} aria-label={span(s)} onclick={() => choose(s)}>{time(s.start, v.timeZone, currentLang, v.timeFormat)}{#if timeOff(quote, s)}<span class="off" aria-label={t('timeOff', { n: timeOff(quote, s) })}>−{timeOff(quote, s)}&nbsp;%</span>{/if}</button>
            {/each}
          </div>
          {#if slots.length > shown}
            <button type="button" class="more-times" onclick={() => showMore('')}>{t('moreTimes', { n: slots.length - shown })}</button>
          {/if}
          {#if quoteError}
            <p class="error" role="alert">{t('priceUnavailable')}</p>
          {:else}
            <p class="total">{t('total')}{t('colon')} <strong>{priceReady ? money(quote.total, currentLang) : '…'}</strong>
              {#if priceReady && quote.deposit}· {t(v.payLater ? 'depositLater' : 'deposit')}{t('colon')} {money(quote.deposit, currentLang)}{/if}</p>
          {/if}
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
      {#if v.findBooking}
        <section class="find">
          {#if !findOpen}
            <button type="button" class="link" onclick={() => (findOpen = true)}>{t('findTitle')}</button>
          {:else if findState === 'sent'}
            <p class="note" role="status">{t('findSent', { email: findEmail.trim() })}</p>
          {:else}
            <form onsubmit={findBooking}>
              <label for="find-{venue}">{t('findLead')}</label>
              <div class="askrow">
                <input id="find-{venue}" type="email" autocomplete="email" maxlength="200" required bind:value={findEmail} />
                <button type="submit" class="primary" disabled={findState === 'busy' || !findEmail.trim()}>{findState === 'busy' ? t('findBusy') : t('findButton')}</button>
              </div>
              {#if findState && findState !== 'busy'}<p class="error" role="alert">{findState}</p>{/if}
            </form>
          {/if}
        </section>
      {/if}
    {:else if step === 'details'}
      <section>
        <p class="summary">{t('summary', { offer: name(offer.name), guests, date: day(chosen.start, v.timeZone, currentLang), start: time(chosen.start, v.timeZone, currentLang, v.timeFormat), end: time(chosen.end, v.timeZone, currentLang, v.timeFormat) })}</p>
        {#if quote?.lines?.length}
          <table class="lines" aria-label={t('priceDetails')}>
            <tbody>
              {#each quote.lines as l}
                <tr><td>{l.kind === 'time' ? '' : `${l.quantity} × `}{l.name ? name(l.name) : t(`line_${l.kind}`)}</td><td class="num">{money(l.amount, currentLang)}</td></tr>
              {/each}
            </tbody>
          </table>
        {/if}
        <p class="total">{t('total')}{t('colon')} <strong>{priceReady ? money(quote.total, currentLang) : '…'}</strong>
          {#if priceReady && quote.deposit}· {t(v.payLater ? 'depositLater' : 'deposit')}{t('colon')} {money(quote.deposit, currentLang)}{/if}</p>
        <h3>{t('yourDetails')}</h3>
        <form onsubmit={submit} novalidate>
          <label class="field"><span class="label">{t('name')}</span><input autocomplete="name" bind:value={form.name} required /></label>
          <label class="field"><span class="label">{t('email')}</span><input type="email" autocomplete="email" bind:value={form.email} required /></label>
          <label class="field"><span class="label">{t('phone')}</span><input type="tel" autocomplete="tel" bind:value={form.phone} /></label>
          {#each v.fields || [] as f (f.id)}
            {#if f.type === 'check'}
              <label class="field check"><input type="checkbox" checked={answers[f.id] === 'yes'} onchange={(e) => (answers[f.id] = e.currentTarget.checked ? 'yes' : '')} required={f.required} /> <span>{name(f.name)}</span></label>
            {:else if f.type === 'choice'}
              <label class="field"><span class="label">{name(f.name)}{f.required ? '' : ` ${t('optionalMark')}`}</span>
                <select bind:value={answers[f.id]} required={f.required}>
                  <option value="">–</option>
                  {#each f.options as o (o.id)}<option value={o.id}>{name(o.name)}</option>{/each}
                </select>
              </label>
            {:else if f.type === 'date'}
              <div class="field"><span class="label">{name(f.name)}{f.required ? '' : ` ${t('optionalMark')}`}</span>
                <DateInput bind:value={answers[f.id]} required={f.required} lang={currentLang} label={name(f.name)} labels={dateLabels} />
              </div>
            {:else}
              <label class="field"><span class="label">{name(f.name)}{f.required ? '' : ` ${t('optionalMark')}`}</span>
                <input bind:value={answers[f.id]} inputmode={f.type === 'number' ? 'decimal' : undefined} maxlength="500" required={f.required} />
              </label>
            {/if}
          {/each}
          <label class="field"><span class="label">{t('notes')}</span><textarea rows="2" bind:value={form.notes}></textarea></label>
          {#if newsletterOffer}
            <label class="field check newsletter"><input type="checkbox" bind:checked={newsletter} /> <span>{name(newsletterOffer)}</span></label>
          {/if}
          {#if formError}<p class="error" role="alert">{formError}</p>{/if}
          {#if own('note')}<p class="ownnote">{own('note')}</p>{/if}
          <div class="actions">
            <button type="button" class="ghost" onclick={() => (step = 'pick')}>{t('back')}</button>
            <button type="submit" class="primary" disabled={submitting || !priceReady}>{own('book') || (chosen.deposit && !v.payLater ? t('bookAndPay') : t('book'))}</button>
          </div>
        </form>
      </section>
    {:else if step === 'done'}
      <section class="done" role="status">
        {#if result.status === 'pending_payment' && result.transfer?.chosen}
          <h3>{t('transferChosenTitle')}</h3>
          <p>{t('transferChosenText', { deposit: money(result.transfer.amount, currentLang), date: day(result.transfer.due, v.timeZone, currentLang) })}</p>
          {@render bankDetails(result.transfer)}
          <p class="muted">{t('transferEmailed')}</p>
        {:else if result.status === 'pending_payment'}
          <h3>{t('pendingTitle')}</h3>
          {#if checkingPay}
            <p role="status">{t('payChecking')}</p>
          {:else}
            <p>{t('pendingText', { minutes: holdMinutes(result), deposit: money(result.deposit, currentLang) })}</p>
          {/if}
          <button type="button" class="primary" disabled={paying || checkingPay} onclick={pay}>{t('payNow')}</button>
          {#if result.transfer}
            <div class="or" aria-hidden="true"><span>{t('or')}</span></div>
            <p>{t('transferOffer', { deposit: money(result.transfer.amount, currentLang), date: day(result.transfer.due, v.timeZone, currentLang) })}</p>
            <button type="button" class="ghost" disabled={transferBusy} onclick={chooseTransfer}>{t('transferChoose')}</button>
          {/if}
          {#if formError}<p class="error" role="alert">{formError}</p>{/if}
        {:else if result.status === 'requested'}
          <h3>{t('requestedTitle')}</h3>
          <p>{t('requestedText')}</p>
        {:else}
          <h3>{own('doneTitle') || t('confirmedTitle')}</h3>
          <p>{t('confirmedText', { email: result.email })}</p>
        {/if}
        {#if own('thanks')}<p class="ownthanks">{own('thanks')}</p>{/if}
        {#if askedNewsletter}<p class="muted">{t('newsletterCheckInbox')}</p>{/if}
        <p class="summary">{t('summary', { offer: name(offer.name), guests: result.guests, date: day(result.start, v.timeZone, currentLang), start: time(result.start, v.timeZone, currentLang, v.timeFormat), end: time(result.end, v.timeZone, currentLang, v.timeFormat) })}</p>
        {#if result.manageToken && manageLink(result, result.manageToken)}
          {@const link = manageLink(result, result.manageToken)}
          <div class="keep">
            <p class="muted">{t('keepLink')}</p>
            <div class="linkrow">
              <a href={link}>{t('manageBooking')}</a>
              <button type="button" class="ghost small" onclick={() => copyLink(link)}>{copied ? t('copied') : t('copyLink')}</button>
            </div>
          </div>
        {/if}
        <button type="button" class="ghost" onclick={restart}>{t('bookAnother')}</button>
      </section>
    {:else if step === 'manage'}
      <section class="manage">
        <h3>{t('yourBooking')}</h3>
        {#if !mb}
          <p class="error" role="alert">{mError}</p>
        {:else}
          {#if mMode === 'cancelled' || mb.status === 'cancelled'}
            <p class="notice" role="status">{t('cancelledText')}{#if mb.refundDue} {t('refundText', { amount: money(mb.refundDue, currentLang) })}{/if}</p>
          {/if}
          <p class="summary">{t('summary', { offer: name(mOffer?.name), guests: mb.guests, date: day(mb.start, v.timeZone, currentLang), start: time(mb.start, v.timeZone, currentLang, v.timeFormat), end: time(mb.end, v.timeZone, currentLang, v.timeFormat) })}</p>
          <p class="muted">{mb.transfer?.chosen ? t('status_awaiting_transfer') : t(`status_${mb.status}`)} · {t('total')}{t('colon')} {money(mb.price, currentLang)}{#if mb.deposit && !mb.transfer?.chosen} · {t('deposit')}{t('colon')} {money(mb.deposit, currentLang)}{/if}</p>
          {#if mb.status !== 'cancelled'}
            <ul class="deadlines">
              <li>{!mb.changeDeadline ? t('changeOffline') : canChange ? t('changeUntil', { when: when(mb.changeDeadline) }) : t('changeClosed')}</li>
              <li>{!mb.cancelDeadline ? t('cancelOffline') : canCancel ? t('cancelUntil', { when: when(mb.cancelDeadline) }) : t('cancelClosed')}</li>
            </ul>
          {/if}
          {#if mMode === 'change'}
            <div class="row">
              {#if !hasCategories && mayChange('guests')}
                <div class="field">
                  <span class="label" id="m-guests">{t('guests')}</span>
                  <div class="stepper" role="group" aria-labelledby="m-guests">
                    <button type="button" aria-label={t('fewer')} onclick={() => { mGuests = Math.max(mGuests - 1, mOffer.minGuests); loadManageSlots(); }} disabled={mGuests <= mOffer.minGuests}>−</button>
                    <output>{mGuests}</output>
                    <button type="button" aria-label={t('more')} onclick={() => { mGuests = Math.min(mGuests + 1, mOffer.maxGuests); loadManageSlots(); }} disabled={mGuests >= mOffer.maxGuests}>+</button>
                  </div>
                </div>
              {/if}
              {#if mOffer.durations.length > 1 && mayChange('duration')}
                <div class="field">
                  <span class="label">{t('duration')}</span>
                  <div class="chips">
                    {#each mOffer.durations as d}
                      {@const [k, vars] = durationKey(d)}
                      <button type="button" class="chip" class:active={d === mDuration} aria-pressed={d === mDuration} onclick={() => { mDuration = d; loadManageSlots(); }}>{t(k, vars)}</button>
                    {/each}
                  </div>
                </div>
              {/if}
              {#if mayChange('time')}
                <div class="field">
                  <span class="label">{t('date')}</span>
                  <DateInput bind:value={mDate} min={mb.date && mb.date < today(v.timeZone) ? mb.date : today(v.timeZone)} today={today(v.timeZone)} onchange={loadManageSlots} future steps lang={currentLang} label={t('date')} labels={dateLabels} />
                </div>
              {/if}
            </div>
            {#if mLoading}
              <div class="slots" aria-busy="true">
                <span class="sr" role="status">{t('loading')}</span>
                {#each { length: slotGhosts } as _}<span class="slot ghost-slot" aria-hidden="true">00:00</span>{/each}
              </div>
              {#if ghostMore}<span class="more-times ghost-more" aria-hidden="true">…</span>{/if}
            {:else if mSlots.length}
              <div class="slots" bind:this={mGrid}>
                {#each mSlots.slice(0, mShown) as sl}
                  <button type="button" class="slot" class:picked={mChosen?.start === sl.start} aria-pressed={mChosen?.start === sl.start} onclick={() => pickManageSlot(sl)}>{time(sl.start, v.timeZone, currentLang, v.timeFormat)}</button>
                {/each}
              </div>
              {#if mSlots.length > mShown}
                <button type="button" class="more-times" onclick={() => showMore('m')}>{t('moreTimes', { n: mSlots.length - mShown })}</button>
              {/if}
            {:else}
              <p class="muted">{t('noSlots')}</p>
            {/if}
            {#if mChosen && mQuote}<p class="total">{t('newTotal')}{t('colon')} <strong>{money(mQuote.total, currentLang)}</strong></p>{/if}
            {#if mError}<p class="error" role="alert">{mError}</p>{/if}
            <div class="actions">
              <button type="button" class="ghost" onclick={() => { mMode = 'view'; mError = ''; }}>{t('back')}</button>
              <button type="button" class="primary" disabled={!mChosen || mBusy} onclick={saveChange}>{mChosen ? t('moveTo', { when: when(mChosen.start) }) : t('pickNewTime')}</button>
            </div>
          {:else}
            <p class="sr" role="status">{mStatus}</p>
            {#if mStatus}<p class="notice">{mStatus}</p>{/if}
            {#if mError}<p class="error" role="alert">{mError}</p>{/if}
            {#if holdOpen}
              <button type="button" class="primary" disabled={mBusy} onclick={payManaged}>{t('payNow')}</button>
              {#if mb.transfer && !mb.transfer.chosen}
                <button type="button" class="ghost" disabled={mBusy} onclick={chooseTransferManaged}>{t('transferChoose')}</button>
              {/if}
            {/if}
            {#if mb.status === 'pending_payment' && mb.transfer?.chosen}
              <p>{t('transferChosenText', { deposit: money(mb.transfer.amount, currentLang), date: day(mb.transfer.due, v.timeZone, currentLang) })}</p>
              {@render bankDetails(mb.transfer)}
            {/if}
            {#if mb.status !== 'cancelled'}
              {#if confirmCancel}
                <div class="confirm" role="group" aria-label={t('cancelConfirm')}>
                  <p>{t('cancelConfirm')}</p>
                  <div class="actions">
                    <button type="button" class="ghost" onclick={() => (confirmCancel = false)}>{t('keepBooking')}</button>
                    <button type="button" class="primary danger" disabled={mBusy} onclick={cancelBooking}>{t('yesCancel')}</button>
                  </div>
                </div>
              {:else}
                {#if mb.cancelDeadline || mb.changeDeadline}
                  <div class="actions">
                    {#if mb.cancelDeadline}<button type="button" class="ghost" disabled={!canCancel || mBusy} onclick={() => (confirmCancel = true)}>{t('cancelBooking')}</button>{/if}
                    {#if mb.changeDeadline}<button type="button" class="primary" disabled={!canChange || mBusy} onclick={startChange}>{t('changeBooking')}</button>{/if}
                  </div>
                {/if}
              {/if}
            {/if}
          {/if}
        {/if}
        <button type="button" class="ghost" onclick={restart}>{t('bookAnother')}</button>
      </section>
    {/if}
  {/if}
</div>

<style>
  .w {
    --_primary: var(--w-primary, var(--v-primary, #5b3df5));
    --_on-primary: var(--w-on-primary, var(--v-on-primary, #fff));
    --_bg: var(--w-bg, var(--v-bg, #fff));
    --_fg: var(--w-fg, var(--v-fg, #16151a));
    --_muted: var(--w-muted, #6b6878);
    --_line: var(--w-line, var(--v-line, #e4e2ea));
    --_surface: var(--w-surface, var(--v-surface, #f6f5f9));
    --_radius: var(--w-radius, var(--v-radius, 10px));
    font-family: var(--w-font, var(--v-font, system-ui, -apple-system, 'Segoe UI', sans-serif));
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
    --_bg: var(--w-bg, var(--v-bg, #121117));
    --_fg: var(--w-fg, var(--v-fg, #f2f1f6));
    --_muted: var(--w-muted, #a19eaf);
    --_line: var(--w-line, var(--v-line, #2b2934));
    --_surface: var(--w-surface, var(--v-surface, #1c1b23));
    --_primary: var(--w-primary, var(--v-primary, #ffd23f));
    --_on-primary: var(--w-on-primary, var(--v-on-primary, #121117));
  }
  .w :global(*) { box-sizing: border-box; }
  header { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 4px 12px; }
  h2 { font-size: 1.25rem; margin: 0; }
  .venue { font-weight: 400; color: var(--_muted); font-size: 0.95rem; }
  .about { flex-basis: 100%; order: 3; margin: 2px 0 0; color: var(--_muted); font-size: 0.9rem; }
  h3 { font-size: 0.95rem; margin: 18px 0 8px; }
  h4 { font-size: 0.9rem; margin: 12px 0 6px; }
  section { margin-top: 4px; }
  .muted { color: var(--_muted); font-size: 0.9rem; }
  .error { color: #c62828; font-size: 0.9rem; }
  .notice { background: var(--_surface); border-left: 3px solid var(--_primary); padding: 8px 10px; font-size: 0.9rem; }
  button { font: inherit; cursor: pointer; color: inherit; }
  button:disabled { opacity: 0.4; cursor: default; }
  .field :global(.di-input:focus-visible), .field :global(.di-day:focus-visible), .field :global(.di-step:focus-visible), button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-visible { outline: 2px solid var(--_primary); outline-offset: 2px; }
  .ask label { font-weight: 600; display: block; margin-bottom: 6px; }
  .askrow { display: flex; gap: 6px; }
  .askclear { display: flex; justify-content: flex-end; margin: 4px 0 6px; }
  .askrow input { flex: 1; min-width: 0; }
  .small { font-size: 0.8em; margin: 4px 0 0; }
  .proposals { display: grid; gap: 6px; margin-top: 8px; }
  .proposal { background: var(--_surface); border: 2px solid transparent; border-radius: var(--_radius); padding: 10px 12px; display: flex; flex-direction: column; gap: 6px; color: var(--_fg); }
  .proposal.active { border-color: var(--_primary); }
  .phead { display: flex; flex-wrap: wrap; gap: 2px 8px; align-items: baseline; }
  .ptimes { display: flex; flex-wrap: wrap; gap: 6px; }
  .ptime { border: 1px solid var(--_line); background: var(--_bg); color: var(--_fg); border-radius: var(--_radius); padding: 6px 12px; min-height: 36px; font-variant-numeric: tabular-nums; cursor: pointer; }
  .ptime.active { background: var(--_primary); color: var(--_on-primary); border-color: var(--_primary); }
  .link { background: none; border: 0; padding: 0; color: var(--_primary); text-align: left; cursor: pointer; font: inherit; font-size: 0.9em; }
  .next { margin-top: 8px; width: 100%; }
  .or { text-align: center; margin-top: 10px; }
  .offers { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 8px; }
  .offer { text-align: left; background: var(--_surface); border: 2px solid transparent; border-radius: var(--_radius); padding: 10px 12px; display: flex; flex-direction: column; gap: 2px; }
  .offer.active { border-color: var(--_primary); }
  .oname { font-weight: 600; font-size: 0.92rem; }
  .row { display: flex; flex-wrap: wrap; gap: 16px; margin-top: 14px; }
  .field { --di-accent: var(--_primary); --di-on-accent: var(--_on-primary, #fff); --di-bg: var(--_bg); --di-fg: var(--_fg); --di-border: var(--_line); --di-hover: color-mix(in srgb, var(--_primary) 15%, transparent); }
  .field { display: flex; flex-direction: column; gap: 4px; margin-bottom: 10px; }
  .label { font-size: 0.8rem; color: var(--_muted); }
  input, textarea, select, .field :global(.di-input), .field :global(.di-open), .field :global(.di-step) { font: inherit; color: var(--_fg); background: var(--_bg); border: 1px solid var(--_line); border-radius: var(--_radius); padding: 8px 10px; min-height: 40px; }
  .stepper { display: flex; align-items: center; border: 1px solid var(--_line); border-radius: var(--_radius); }
  .stepper button { background: none; border: 0; width: 40px; height: 40px; font-size: 1.2rem; }
  .stepper output { min-width: 32px; text-align: center; font-weight: 600; }
  .stepper.small button { width: 34px; height: 34px; }
  .addons { display: flex; flex-direction: column; gap: 6px; }
  .addon { display: flex; justify-content: space-between; align-items: center; gap: 10px; background: var(--_surface); border-radius: var(--_radius); padding: 6px 10px; font-size: 0.92rem; }
  .check { display: flex; align-items: center; gap: 6px; font-size: 0.9rem; }
  .field.check { flex-direction: row; align-items: flex-start; gap: 8px; }
  .field.check input { min-height: 0; padding: 0; margin: 2px 0 0; flex: none; width: 16px; height: 16px; accent-color: var(--_primary); }
  .newsletter span { font-size: 0.85rem; color: var(--_muted); }
  .lines { width: 100%; border-collapse: collapse; font-size: 0.9rem; margin-top: 6px; }
  .lines td { padding: 3px 0; border-bottom: 1px dashed var(--_line); }
  .lines .num { text-align: right; font-variant-numeric: tabular-nums; }
  .chips { display: flex; gap: 6px; flex-wrap: wrap; }
  .chip { border: 1px solid var(--_line); background: var(--_bg); border-radius: 999px; padding: 8px 14px; min-height: 40px; }
  .chip.active { background: var(--_primary); color: var(--_on-primary); border-color: var(--_primary); }
  .slots { display: grid; grid-template-columns: repeat(auto-fill, minmax(76px, 1fr)); gap: 6px; }
  .slot { border: 1px solid var(--_line); background: var(--_bg); border-radius: var(--_radius); padding: 10px 0; font-variant-numeric: tabular-nums; font-weight: 600; }
  .slot:hover:not(:disabled) { border-color: var(--_primary); }
  .slot.wide { grid-column: span 2; }
  .slot .off { display: block; font-size: 0.72em; font-weight: 600; color: var(--_primary); }
  .dur { font-weight: 400; }
  .more-times { display: block; width: 100%; margin-top: 6px; padding: 10px 0; border: 1px dashed var(--_line); border-radius: var(--_radius); background: none; color: var(--_primary); font: inherit; font-weight: 600; cursor: pointer; }
  .more-times:hover { border-style: solid; }
  .ghost-more { color: transparent; text-align: center; box-sizing: border-box; }
  .ghost-slot { display: block; text-align: center; color: transparent; background: var(--_surface); border-color: transparent; user-select: none; }
  .total { font-size: 0.9rem; margin: 10px 0 0; }
  .summary { font-weight: 600; }
  .actions { display: flex; justify-content: space-between; gap: 8px; margin-top: 6px; }
  .primary { background: var(--_primary); color: var(--_on-primary); border: 0; border-radius: var(--_radius); padding: 10px 18px; min-height: 44px; font-weight: 600; }
  .ghost { background: none; border: 1px solid var(--_line); border-radius: var(--_radius); padding: 10px 14px; min-height: 44px; }
  .done { text-align: left; }
  .or { display: flex; align-items: center; gap: 10px; margin: 18px 0 8px; color: var(--_muted); font-size: 0.85em; text-transform: uppercase; letter-spacing: 0.05em; }
  .or::before, .or::after { content: ''; flex: 1; border-top: 1px solid var(--_line); }
  .bank { display: grid; grid-template-columns: max-content 1fr; gap: 6px 16px; margin: 12px 0; padding: 12px 14px; border-radius: 10px; background: var(--_surface); }
  .bank dt { color: var(--_muted); }
  .bank dd { margin: 0; font-weight: 600; overflow-wrap: anywhere; }
  .bank .mono { font-family: ui-monospace, Menlo, monospace; }
  .done .ghost, .manage > .ghost { margin-top: 12px; }
  .keep { margin-top: 12px; padding: 10px; background: var(--_surface); border-radius: var(--_radius); }
  .keep .muted { margin: 0 0 6px; }
  .linkrow { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
  .linkrow a { color: var(--_primary); font-weight: 600; }
  .ghost.small { min-height: 34px; padding: 4px 10px; font-size: 0.85rem; }
  .deadlines { margin: 6px 0 10px; padding-left: 18px; font-size: 0.9rem; }
  .confirm { background: var(--_surface); border-radius: var(--_radius); padding: 10px; margin-top: 8px; }
  .confirm p { margin: 0 0 6px; font-size: 0.92rem; }
  .primary.danger { background: #c62828; color: #fff; }
  .slot.picked { background: var(--_primary); color: var(--_on-primary); border-color: var(--_primary); }
  .lang select { min-height: 32px; padding: 4px 6px; }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); }
  @media (max-width: 420px) { .w { padding: 14px; } .row { gap: 10px; } }
  .find { margin-top: 18px; font-size: 0.92rem; }
  .find .link { background: none; border: 0; padding: 0; color: inherit; text-decoration: underline; cursor: pointer; font: inherit; }
  .ownnote { margin: 4px 0 10px; font-size: 0.9em; color: var(--_fg); opacity: 0.85; white-space: pre-line; }
  .ownthanks { white-space: pre-line; }
  /* its own line above the heading, left-aligned, never taller than 56px */
  header:has(.logo) { flex-wrap: wrap; }
  .logo { display: block; flex: 0 0 100%; width: 100%; height: 56px; object-fit: contain; object-position: left center; margin: 0 0 8px; }
  .offer.pictured { padding-top: 0; overflow: hidden; }
  .ophoto { display: block; width: calc(100% + 2 * var(--_pad, 12px)); margin: 0 calc(-1 * var(--_pad, 12px)) 8px; aspect-ratio: 16 / 9; object-fit: cover; background: var(--_line); }
</style>
