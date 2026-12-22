<script>
  import ResendList from './ResendList.svelte';
  import { tick } from 'svelte';
  import { ask } from './lib/dialog.svelte.js';
  import { reference } from './lib/reference.js';
  import { depositState } from './lib/deposit.js';
  import { locale, numDate, browserLang, sitePath, helpPath, dayTitle } from './lib/lang.js';
  import { adminClient, ApiError } from './lib/api.js';
  import { t as translate, languages } from './lib/i18n.js';
  import { range, rows, bars, hoursLabels, isoAt, minuteOf, moveTarget, todayIn, earliestStart, freeByHour } from './lib/timeline.js';
  import Platform from './Platform.svelte';
  import Settings from './Settings.svelte';
  import Guests from './Guests.svelte';
  import Login from './Login.svelte';
  import CreateVenue from './CreateVenue.svelte';
  import Team from './Team.svelte';
  import AskUs from './AskUs.svelte';
  import Tour from './Tour.svelte';
  import { createSession } from './lib/session.js';
  import brand from '../../../packages/brand/brand.json';
  import Paywall from './Paywall.svelte';
  import Messages from './Messages.svelte';
  import TimeInput from './TimeInput.svelte';
  import WeekStrip from './WeekStrip.svelte';
  import QuickCheck from './QuickCheck.svelte';
  import { checkQuery, missKey, resourcesText, slotAt } from './lib/quickcheck.js';
  import GuestSearch from './GuestSearch.svelte';
  import AppMenu from './AppMenu.svelte';
  import ConfirmDialog from './ConfirmDialog.svelte';
  import { openDate } from './lib/pwa.js';
  import { bookingColors, barBackground } from './lib/colors.js';
  import FieldInputs from './FieldInputs.svelte';
  import DateInput from '../../../packages/dateinput/DateInput.svelte';
  import { formatMinutes } from './lib/time.js';
  import { freshOnline, soundOn, chime } from './lib/alerts.js';
  import { weekdayName, shownStatus, normRole, roleLevel } from './lib/config.js';
  import { parseRoute, showRoute, onRouteBack, rememberOpen, takeOpen, startRoute, landingURL } from './lib/route.js';
  // phones and tablets: bookings are moved by tapping, not dragging
  const touch = typeof matchMedia === 'function' && matchMedia('(pointer: coarse)').matches;

  const saved = (k, d) => {
    try { return sessionStorage.getItem(k) ?? d; } catch { return d; }
  };
  const save = (k, v) => {
    try { sessionStorage.setItem(k, v); } catch {}
  };

  // deployed, the admin app and the API share one address (nginx forwards /v1)
  let apiUrl = $state(saved('admin.api', import.meta.env.DEV ? 'http://localhost:8080' : location.origin));
  let venueId = $state(saved('admin.venue', 'schwarzlicht-insel'));
  try { sessionStorage.removeItem('admin.token'); } catch {} // replaced by sign-in
  let lang = $state(languages.includes(saved('admin.lang', '')) ? saved('admin.lang', '') : browserLang());
  let connected = $state(false);
  // the staff device's local date until the venue's time zone is known
  let date = $state(openDate() || todayIn(Intl.DateTimeFormat().resolvedOptions().timeZone));
  let day = $state(null);
  // the data processing agreement: until an admin accepts it the venue
  // takes no bookings; the banner leads there
  let settingsKey = $state(0);
  function openDpa() {
    showRoute({ tab: 'settings', sub: 'privacy' });
    tab = 'settings';
    settingsKey++;
  }

  // venues without staff emails: offer to send them to me (once per venue)
  let staffAsked = $state((() => { try { return JSON.parse(localStorage.getItem('admin.staffAsked') || '{}'); } catch { return {}; } })());
  async function staffMailToMe() {
    try {
      const cfg = await c.config();
      cfg.emails = { ...(cfg.emails || {}), staffTo: [me.user.email] };
      await c.saveConfig(cfg);
      status = t('staffMailOn', { email: me.user.email });
      load(true);
    } catch (e) {
      status = errText(e);
    }
  }
  // new online bookings since the last refresh: chime and highlight
  let seen = null; // { key: venue|date, ids: Set }
  let fresh = $state(new Set());
  let freshNote = $state('');
  let status = $state('');
  let panel = $state(null); // {kind:'booking'|'block'|'detail', ...}
  let busy = $state(false);
  let firstRoute = parseRoute(location.hash); // from the address, so a reload stays here
  let tab = $state(firstRoute.tab);
  let platformSub = $state(firstRoute.tab === 'platform' ? firstRoute.sub : '');
  let started = false; // the start page is chosen once, on the first sign-in of this page
  let guestQuery = $state(''); // opens the Guests tab searching for a booking's guest

  const t = (k, v) => translate(lang, k, v);
  const session = $derived(createSession({ apiUrl }));
  const c = $derived(adminClient(apiUrl, venueId, (force) => session.token(force)));
  let me = $state(null); // { user, super, venues }
  // a stored session is being checked: show nothing yet (not the sign-in
  // form, which would flash before the app on every reload)
  let checking = $state(!!session.current());
  let creating = $state(false);
  const myVenue = $derived(me?.venues?.find((v) => v.id === venueId));
  // a closed venue (trial over, plan ended, payment overdue): the paywall
  const closed = $derived(!!myVenue && !me?.super && !me?.demo && ['frozen', 'locked'].includes(myVenue.access?.state));
  const role = $derived(normRole(myVenue?.role));
  const isAdmin = $derived(role === 'admin');
  const canBook = $derived(roleLevel(role) >= 2); // view only sees the day plan
  // trying the app (waiting list): an own copy of the demo venue, without
  // team, API keys, backups and GDPR tools; changes go with the session
  const demo = $derived(!!me?.demo);
  const demoEnds = $derived(demo && myVenue?.trialEnds ? new Intl.DateTimeFormat(locale(lang), { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(new Date(myVenue.trialEnds)) : '');
  const TOUR_KEY = 'admin.tourDone';
  let touring = $state(false);
  const tourSteps = [
    { target: '[data-tour="day"]', title: 'tourDayTitle', text: 'tourDay' },
    { target: '[data-tour="guests"]', title: 'tourGuestsTitle', text: 'tourGuests' },
    { target: '[data-tour="settings"]', title: 'tourSettingsTitle', text: 'tourSettings' },
    { target: '.askus .fab', title: 'tourAskTitle', text: 'tourAsk' },
  ];
  function endTour() {
    touring = false;
    try { localStorage.setItem(TOUR_KEY, '1'); } catch {}
  }
  $effect(() => {
    // the first time someone opens the demo
    if (demo && connected) {
      let done = false;
      try { done = !!localStorage.getItem(TOUR_KEY); } catch {}
      if (!done) setTimeout(() => (touring = true), 400);
    }
  });

  // back from Mollie (?billing=…&venue=…): the payment is confirmed by its
  // webhook in a few seconds; look again until the venue is open
  let billingBack = $state(new URLSearchParams(location.search).get('billing') || '');
  if (billingBack) {
    const q = new URLSearchParams(location.search);
    if (q.get('venue')) venueId = q.get('venue');
    history.replaceState(null, '', location.pathname + location.hash);
    let tries = 0;
    const again = setInterval(async () => {
      tries++;
      await start();
      if (tries >= 10 || myVenue?.access?.state === 'ok') { clearInterval(again); billingBack = ''; }
    }, 3000);
  }

  // a link from an email opens a venue (?venue=…#messages)
  {
    const q = new URLSearchParams(location.search);
    if (q.get('venue') && !q.get('billing')) {
      venueId = q.get('venue');
      q.delete('venue');
      history.replaceState(null, '', location.pathname + (q.toString() ? '?' + q : '') + location.hash);
    }
  }

  // unread messages from the platform (admins), looked at now and then
  let unread = $state(0);
  async function loadUnread() {
    if (!me || me.demo || me.dev || !venueId || !isAdminOf(venueId)) { unread = 0; return; }
    try { unread = (await c.messages()).unread; } catch {}
  }
  setInterval(loadUnread, 120000);

  // after sign-in (or on start with a kept session): who am I, which venues
  async function start() {
    if (!session.current()) { me = null; connected = false; checking = false; return; }
    try {
      me = await c.me();
    } catch (e) {
      checking = false;
      me = null;
      connected = false;
      if (e instanceof ApiError && (e.status === 401 || e.status === 403)) {
        if (e.code === 'account_suspended') status = t('err_account_suspended');
        if (e.code === 'email_not_confirmed') status = t('auth_email_not_confirmed');
        session.signOut();
      } else status = t('error');
      return;
    }
    checking = false;
    if (!me.venues.some((v) => v.id === venueId)) venueId = me.venues[0]?.id || '';
    save('admin.venue', venueId);
    if (!started) {
      started = true;
      const r = startRoute(firstRoute, me);
      tab = r.tab;
      if (r.tab === 'platform') platformSub = r.sub;
    }
    if (tab === 'platform' && !me.super || (tab === 'settings' || tab === 'team' || tab === 'messages') && !isAdminOf(venueId) || tab === 'guests' && roleLevel(me.venues.find((v) => v.id === venueId)?.role) < 2) tab = 'day';
    creating = !venueId;
    if (venueId) load();
    loadUnread();
    // a new demo copy gets its sample bookings in the background: show
    // them as they come (unless someone is busy with a booking)
    if (me.demo) for (const ms of [3000, 8000, 16000, 30000, 60000]) setTimeout(() => { if (me?.demo && tab === 'day' && !panel && !drag) load(); }, ms);
  }

  function pickVenue(id) {
    if (id === '+') { creating = true; return; }
    venueId = id;
    save('admin.venue', id);
    creating = false;
    day = null;
    if (!isAdminOf(id) && (tab === 'settings' || tab === 'team' || tab === 'messages') || roleLevel(me?.venues?.find((v) => v.id === id)?.role) < 2 && tab === 'guests') tab = 'day';
    load();
    loadUnread();
  }
  const trialText = (v) => {
    if (!v.trialEnds) return t('trialBannerOpen');
    const days = Math.ceil((new Date(v.trialEnds) - Date.now()) / 86400000);
    return days > 0 ? t('trialBanner', { days }) : t('trialEndedBanner');
  };
  // a day as the venue writes it (dd.mm.yyyy / dd/mm/yyyy)
  // the deposit pill next to the status (lib/deposit.js)
  function depositText(d) {
    if (d.state === 'paid') return t(d.how === 'transfer' ? 'depPaidTransfer' : 'depPaid');
    if (d.state === 'refund') return t('depRefund', { amount: money(d.amount) });
    // a transfer is due on a day, an online payment within minutes
    const when = !d.due ? '' : d.how === 'transfer' ? fmtDay(d.due) : tf(minuteOf(d.due, tz, todayIn(tz, new Date(d.due))));
    if (d.state === 'late') return t('depLate', { date: when });
    return when ? t(d.how === 'transfer' ? 'depOpenUntilDate' : 'depOpenUntilTime', { when }) : t('depOpen');
  }
  const fmtDay = (iso) => {
    if (!iso) return '';
    const [y, m, d] = new Intl.DateTimeFormat('en-CA', { timeZone: tz || 'Europe/Berlin', year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(iso)).split('-');
    return numDate(y, m, d, lang);
  };
  const isAdminOf = (id) => normRole(me?.venues?.find((v) => v.id === id)?.role) === 'admin';

  function signOut() {
    session.signOut();
    me = null;
    connected = false;
    day = null;
    tab = 'day';
    // the next sign-in on this page starts like a fresh one
    started = false;
    firstRoute = parseRoute('');
    // signed out on purpose: back to the website
    const home = landingURL(import.meta.env.BASE_URL, lang);
    if (home) location.assign(home);
  }
  $effect(() => {
    if (me && tab !== 'settings' && tab !== 'platform') showRoute({ tab });
  });
  // browser back/forward: show the view in the address; a booking that was
  // open when we left this view (e.g. for the guest's history) opens again
  $effect(() => onRouteBack((r) => {
    if (!me) return;
    panel = null;
    if (r.tab === 'platform') platformSub = r.sub;
    tab = r.tab;
    const open = takeOpen();
    if (open && r.tab === 'day') reopen(open);
  }));
  async function reopen({ id, date: d }) {
    if (date !== d) { date = d; await load(); }
    await tick();
    const bar = barList.find((x) => x.kind === 'booking' && x.booking.id === id);
    if (bar) openBar(bar);
  }
  const venue = $derived(day?.venue);
  // the shown day is over: no new bookings or blocks (checked when it is shown)
  const pastDay = $derived(!!(day && rng) && earliestStart(date, tz, 1) >= rng.to);
  const tz = $derived(venue?.timeZone || 'Europe/Berlin');
  const rng = $derived(venue ? range(venue, date) : null);
  const resourceRows = $derived(venue ? rows(venue) : []);
  const barList = $derived(day && rng ? bars(day, tz, rng) : []);
  // each booking's colours: of all the resource types it takes (a package
  // with lanes and a table shows both, on every one of its bars)
  const barColors = $derived.by(() => {
    const out = {};
    if (!venue) return out;
    const typeOf = Object.fromEntries((venue.resources || []).map((r) => [r.id, r.typeId]));
    const byBooking = {};
    for (const a of day?.allocations || []) if (a.booking_id) (byBooking[a.booking_id] ||= []).push(typeOf[a.resource_id]);
    const primary = getComputedStyle(document.documentElement).getPropertyValue('--primary').trim();
    const fallback = /^#[0-9a-fA-F]{6}$/.test(primary) ? primary : brand.colors.primary;
    for (const [id, ts] of Object.entries(byBooking)) {
      const cs = bookingColors(ts, venue.resourceTypes || [], fallback);
      if (cs.length) out[id] = { bg: barBackground(cs) };
    }
    return out;
  });
  // colours only for plain bookings: requests, unpaid and no-shows keep their look
  const plainBooking = (b) => b.kind === 'booking' && b.booking.status === 'confirmed' && !b.booking.stage;
  const fmt = $derived(venue?.timeFormat === '12h' ? '12h' : '24h');
  const labels = $derived(rng ? hoursLabels(rng, fmt) : []);
  // the capacity row of each resource type: what is still free per hour
  const capacity = $derived(venue && rng && !rng.closed ? freeByHour(venue, date, rng, barList) : []);
  const capOf = (typeId) => capacity.find((g) => g.typeId === typeId);
  const capLevel = (h) => (h.free === 0 ? 'full' : h.free / h.total < 0.34 ? 'low' : 'ok');
  const hourPct = $derived(rng ? (60 / (rng.to - rng.from)) * 100 : 0);
  // the quick check's answer for the shown date: its starts marked on the hours
  let qc = $state(null);
  const qcMarks = $derived(qc && !qc.error && qc.q.date === date && rng ? (qc.starts || []).map((iso) => minuteOf(iso, tz, date)).filter((m) => m >= rng.from && m < rng.to) : []);
  const tf = (min) => formatMinutes(min, fmt);
  const dateLabels = $derived({ open: t('chooseDate'), prev: t('prevMonth'), next: t('nextMonth'), invalid: t('invalidDate') });
  const name = (i18n) => i18n?.[lang] || i18n?.en || Object.values(i18n || {})[0] || '';
  const money = (cents) => new Intl.NumberFormat(locale(lang), { style: 'currency', currency: 'EUR' }).format(cents / 100);
  const totals = $derived({
    n: day?.bookings?.length || 0,
    g: (day?.bookings || []).reduce((s, b) => s + b.guests, 0),
  });

  let loadSeq = 0;
  let loadVersion = $state(0); // bumps the week strip after each refresh
  // superusers: the venue whose data needs a logged reason first
  let needReason = $state('');
  let reason = $state('');
  async function giveReason(e) {
    e.preventDefault();
    try {
      await c.grantAccess(venueId, reason);
      reason = '';
      needReason = '';
      load();
    } catch (x) {
      status = errText(x);
    }
  }

  // quiet: the automatic refresh every 30 s shows no "Loading…" line (it
  // pushed the day plan down for a moment); only a failure is shown.
  function alertNew(d) {
    const key = `${venueId}|${date}`;
    const news = freshOnline(seen?.key === key ? seen.ids : null, d.bookings);
    seen = { key, ids: new Set((d.bookings || []).map((b) => b.id)) };
    if (news.length) {
      fresh = new Set([...fresh, ...news.map((b) => b.id)]);
      freshNote = news.length === 1 ? t('freshOne', { time: tf(minuteOf(news[0].start_at, d.venue?.timeZone || tz, d.date || date)), name: news[0].name || '' }) : t('freshMany', { n: news.length });
      if (soundOn()) chime();
      const ids = news.map((b) => b.id);
      setTimeout(() => { fresh = new Set([...fresh].filter((id) => !ids.includes(id))); }, 120000);
    }
  }

  async function load(quiet) {
    if (closed) { status = ''; return; }
    const seq = ++loadSeq;
    // "Loading…" only when it takes a moment (no flash on every reload)
    const slow = quiet === true ? null : setTimeout(() => { if (seq === loadSeq) status = t('loading'); }, 400);
    try {
      const d = await c.day(date);
      if (seq !== loadSeq) return; // a newer request (another date) wins
      // alerts never stop the day plan from loading
      try { alertNew(d); } catch {}
      day = d;
      needReason = '';
      loadVersion++;
      drag = null; // the dragged bar may be gone after a refresh
      connected = true;
      status = '';
    } catch (e) {
      if (seq !== loadSeq) return;
      if (e instanceof ApiError && e.status === 402) { start(); return; } // closed meanwhile: the paywall
      // a superuser opening a venue they don't belong to: first say why
      if (e instanceof ApiError && e.code === 'access_reason_required') { needReason = venueId; connected = true; status = ''; return; }
      status = e instanceof ApiError && e.status === 401 ? t('unauthorized') : t('error');
      if (e instanceof ApiError && e.status === 401) { connected = false; start(); }
    } finally {
      clearTimeout(slow);
    }
  }


  function shift(n) {
    const d = new Date(`${date}T12:00:00Z`);
    d.setUTCDate(d.getUTCDate() + n);
    date = d.toISOString().slice(0, 10);
    load();
  }

  $effect(() => { save('admin.lang', lang); });
  $effect(() => {
    if (!connected) return;
    const id = setInterval(() => load(true), 30000);
    return () => clearInterval(id);
  });
  start();

  // ---- new booking ----
  function offersFor(typeId) {
    return venue.offers.filter((o) => !typeId || o.requirements.some((r) => r.typeId === typeId));
  }

  function newBooking(typeId, minute) {
    const offer = offersFor(typeId)[0] || venue.offers[0];
    const type = venue.resourceTypes.find((x) => x.id === (typeId || offer.requirements[0].typeId));
    const step = type?.rule.startEvery || 15;
    // nothing before the slot that is running now
    const earliest = earliestStart(date, tz, step);
    if (earliest >= rng.to) { status = t('pastDay'); return; }
    const start = Math.max(minute == null ? rng.from : Math.floor(minute / step) * step, earliest);
    panel = { kind: 'booking', offer: offer.id, guests: Math.max(offer.minGuests, 2), duration: offer.durations[0], start, name: '', phone: '', email: '', notes: '', fields: {}, resources: [], repeat: '', every: 1, ends: 'count', count: 10, until: '', check: null, notify: true, seriesId: crypto.randomUUID?.() || `s${Date.now()}${Math.random().toString(36).slice(2)}`, error: '' };
  }

  // New booking: whether it fits, checked while staff fill in the form
  // (series have their own check).
  let live = $state(null);
  let liveSeq = 0;
  const liveQuery = $derived(panel?.kind === 'booking' && !panel.repeat && venue
    ? checkQuery({ offer: panel.offer, guests: panel.guests, date, start: panel.start, duration: panel.duration, resources: panel.resources }, venue.offers) : null);
  $effect(() => {
    const q = liveQuery;
    const n = ++liveSeq;
    if (!q) { live = null; return; }
    const timer = setTimeout(async () => {
      try {
        const r = await c.check(q);
        if (n === liveSeq) live = { key: JSON.stringify(q), ...r };
      } catch (err) {
        if (n === liveSeq) live = { key: JSON.stringify(q), error: errText(err) };
      }
    }, 300);
    return () => clearTimeout(timer);
  });

  // A booking found by its reference (quick check): its day, then its
  // details. Cancelled bookings aren't in the day plan: their details open
  // on their own.
  async function openBooking(bk) {
    tab = 'day';
    date = bk.date;
    await load();
    await tick();
    const bar = barList.find((x) => x.kind === 'booking' && x.booking.id === bk.id);
    openBar(bar || { kind: 'booking', id: bk.id, resourceId: '', booking: bk });
  }

  // Book from the quick check: open that day and the new booking with the
  // offer, party, time and resources filled in.
  async function bookFromCheck(x) {
    tab = 'day';
    if (date !== x.date) { date = x.date; await load(); }
    newBooking(null, null);
    if (panel?.kind !== 'booking') return;
    Object.assign(panel, { offer: x.offer, guests: x.guests, duration: x.duration, start: x.start, resources: x.resources });
  }

  // what we know about the returning guest picked in a new booking
  const knownSummary = $derived.by(() => {
    const g = panel?.known;
    if (!g) return '';
    return [g.visits === 1 ? t('guestVisitOne') : g.visits ? t('guestVisitsN', { n: g.visits }) : '',
      g.lastVisit ? t('guestLastVisit', { date: fmtDate(todayIn(tz, new Date(g.lastVisit))) }) : '',
      g.upcoming ? t('guestUpcomingN', { n: g.upcoming }) : ''].filter(Boolean).join(' · ');
  });

  // the venue's own booking fields, and what was entered (empty left out)
  const bookingFields = $derived((venue?.fields || []).filter((f) => f.for === 'booking'));
  const cleanFields = (v) => Object.fromEntries(Object.entries(v || {}).filter(([, x]) => String(x).trim() !== ''));
  const fieldText = (f, val) => (f.type === 'choice' ? name(f.options?.find((o) => o.id === val)?.name) || val : f.type === 'check' ? t('yes') : f.type === 'date' ? fmtDate(val) : val);
  const fmtDate = (d) => { const [y, m, dd] = String(d).split('-'); return y && m && dd ? (numDate(y, m, dd, lang)) : d; };
  async function saveFields(p) {
    busy = true;
    try {
      const b = await c.setBookingFields(p.bar.booking.id, cleanFields(p.fieldEdit));
      p.bar.booking.fields = b.fields;
      p.fieldEdit = null;
      await load();
    } catch (err) {
      p.error = errText(err);
    } finally {
      busy = false;
    }
  }
  const bookingBody = (p) => ({ offer: p.offer, guests: Number(p.guests), duration: Number(p.duration), date, start: isoAt(date, p.start, tz), name: p.name, phone: p.phone, email: p.email, notes: p.notes, lang, resources: p.resources, fields: cleanFields(p.fields) });
  // seriesId makes "Book series" safe to retry after a network error
  const seriesBody = (p, dryRun) => ({ ...bookingBody(p), repeat: p.repeat, every: Number(p.every), ...(p.ends === 'until' ? { until: p.until } : { count: Number(p.count) }), dryRun, ...(dryRun ? {} : { seriesId: p.seriesId }) });
  // what the chosen first date offers to repeat on: the 15th, the 2nd
  // Tuesday, and (in a month's last week) the last Tuesday
  const firstDay = $derived.by(() => {
    const [y, m, d] = date.split('-').map(Number);
    const last = new Date(Date.UTC(y, m, 0)).getUTCDate();
    return { d, wd: weekdayName(new Date(Date.UTC(y, m - 1, d)).getUTCDay(), lang), nth: Math.floor((d - 1) / 7) + 1, isLast: d + 7 > last };
  });
  const EVERY_MAX = { daily: 30, weekly: 8, monthly: 12, monthly_nth: 12, monthly_last: 12 };
  const everyUnit = (r) => (r === 'daily' ? 'days' : r === 'weekly' ? 'weeks' : 'months');
  // staff can change the day while the panel is open: drop a pattern the
  // new first date doesn't have (a last Tuesday) and a stale check
  let seenDate = date;
  $effect(() => {
    const p = panel;
    if (p?.kind !== 'booking' || seenDate === date) return;
    seenDate = date;
    p.check = null;
    if ((p.repeat === 'monthly_last' && !firstDay.isLast) || (p.repeat === 'monthly_nth' && firstDay.nth > 4)) p.repeat = '';
  });
  const seriesReady = (p) => p.repeat && Number(p.every) >= 1 && Number(p.every) <= EVERY_MAX[p.repeat] && (p.ends === 'until' ? !!p.until : Number(p.count) >= 2 && Number(p.count) <= 52);

  async function saveBooking(e) {
    e.preventDefault();
    busy = true;
    const p = panel;
    try {
      if (p.repeat) {
        const res = await c.series(seriesBody(p, false), p.notify);
        panel = { kind: 'report', title: t('seriesBooked', { n: res.ok, total: res.occurrences.length }), res };
      } else {
        await c.book(bookingBody(p), p.notify);
        panel = null;
      }
      await load();
    } catch (err) {
      p.error = errText(err);
    } finally {
      busy = false;
    }
  }

  async function checkSeries() {
    busy = true;
    const p = panel;
    p.error = '';
    try {
      p.check = await c.series(seriesBody(p, true));
    } catch (err) {
      p.error = errText(err);
    } finally {
      busy = false;
    }
  }

  // one line of a series report: "Tue 22.12. 19:00 – lanes taken"
  // the business date (a 01:00 start after a Saturday night stays Saturday)
  const occDate = (d) => new Intl.DateTimeFormat(locale(lang), { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${d}T12:00:00Z`));
  const occTime = (o) => tf(minuteOf(o.start, tz, o.date));

  // ---- discount on an open slot (prices by time) ----
  function newDiscount(start, offerId) {
    const from = start ?? (rng.from + 360 >= rng.to ? rng.from : rng.from + 360);
    panel = { kind: 'discount', from, to: Math.min(from + 60, rng.to), offers: offerId ? [offerId] : venue.offers.map((o) => o.id), percent: 20, name: t('discountName'), error: '' };
  }
  function saveDiscount(e) {
    e.preventDefault();
    const n = panel.name.trim() || t('discountName');
    act(() => c.addSlotDiscount({ date, from: panel.from, to: panel.to, percent: -Math.min(100, Math.abs(Math.round(Number(panel.percent) || 0))),
      offers: panel.offers.length === venue.offers.length ? [] : panel.offers, name: { en: n, de: n, fr: n } }));
  }
  const dayDiscounts = $derived((venue?.slotDiscounts || []).filter((d) => d.date === date));
  const discountOffers = (d) => (d.offers?.length ? d.offers.map((id) => name(venue.offers.find((o) => o.id === id)?.name)).filter(Boolean).join(', ') : t('discountAllOffers'));
  async function removeDiscount(id) {
    busy = true;
    try { await c.removeSlotDiscount(id); await load(); } catch (err) { status = errText(err); } finally { busy = false; }
  }

  // ---- block ----
  function newBlock(resourceId) {
    panel = { kind: 'block', resources: resourceId ? [resourceId] : [], from: rng.from + 360 >= rng.to ? rng.from : rng.from + 360, to: Math.min(rng.from + 420, rng.to), reason: '', conflicts: [], error: '' };
  }

  async function saveBlock(e, force = false) {
    e?.preventDefault();
    busy = true;
    const p = panel;
    try {
      await c.block({ resource_ids: p.resources, start: isoAt(date, p.from, tz), end: isoAt(date, p.to > p.from ? p.to : p.to + 1440, tz), reason: p.reason, force });
      panel = null;
      await load();
    } catch (err) {
      if (err.code === 'block_overlap') p.conflicts = err.details.conflicts || [];
      else p.error = err.message;
    } finally {
      busy = false;
    }
  }

  // ---- details ----
  function openBar(b) {
    if (justDragged) return; // the click that ends a drag
    panel = { kind: 'detail', bar: b, error: '', files: null, fileMsg: '', notify: true, mails: null, mailMsg: '', history: null };
    if (b.kind === 'booking') {
      loadFiles(panel);
      loadEmails(panel);
      loadHistory(panel);
    }
  }

  // ---- who did what (#29) ----
  async function loadHistory(p) {
    try {
      p.history = await c.history(p.bar.booking.id);
    } catch {
      p.history = [];
    }
  }
  const actorName = (a) => (a === 'guest' ? t('actorGuest') : a === 'system' ? t('actorSystem') : a === 'demo' ? t('actorDemo') : a === 'admin token' ? t('developer') : a);
  // what the booking looked like after the change: "Sa., 12.12. 16:00–18:00 · 6"
  function historyDetail(h) {
    try {
      const d = JSON.parse(h.detail || '{}');
      if (!d.start) return '';
      const s = minuteOf(d.start, tz, d.date), e = minuteOf(d.end, tz, d.date);
      return `${fmtDate(d.date)} ${formatMinutes(s, fmt)}–${formatMinutes(e, fmt)} · ${t('guestsCount', { n: d.guests })}`;
    } catch {
      return '';
    }
  }

  // ---- emails ----
  async function loadEmails(p) {
    try {
      const d = await c.emails(p.bar.booking.id);
      p.mails = { emails: d.emails ?? [], resendable: d.resendable ?? [] };
    } catch (e) {
      p.mails = { emails: [], resendable: [] };
      p.mailMsg = errText(e);
    }
  }
  async function resendEmail(p, kind) {
    p.mailMsg = '';
    try {
      const rec = await c.resendEmail(p.bar.booking.id, kind);
      p.mailMsg = rec.status === 'sent' ? t('emailResent') : t('err_email_failed');
      await loadEmails(p);
    } catch (e) {
      p.mailMsg = errText(e);
    }
  }
  const mailTime = (iso) => new Intl.DateTimeFormat(locale(lang), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: venue?.timeFormat === '12h' ? 'h12' : 'h23', timeZone: tz }).format(new Date(iso));

  // ---- attachments ----
  async function loadFiles(p) {
    try {
      p.files = await c.attachments(p.bar.booking.id);
    } catch (e) {
      p.fileMsg = errText(e);
    }
  }
  const fileSize = (n) => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`);
  async function uploadFiles(p, list) {
    const errs = [];
    p.fileMsg = '';
    p.uploading = true;
    for (const f of list) {
      if (f.size > 20 * 1024 * 1024) {
        errs.push(t('fileTooBig', { name: f.name }));
        continue;
      }
      try {
        await c.attach(p.bar.booking.id, f);
        await loadFiles(p); // show each file as soon as it is stored
      } catch (e) {
        errs.push(e.code === 'file_type' ? t('err_file_type', { name: f.name }) : e.status === 413 ? t('fileTooBig', { name: f.name }) : `${f.name}: ${errText(e)}`);
      }
    }
    p.uploading = false;
    p.fileMsg = errs.join(' ');
  }
  async function downloadFile(p, f) {
    try {
      const blob = await c.attachmentFile(p.bar.booking.id, f.id);
      const url = URL.createObjectURL(blob);
      const link = Object.assign(document.createElement('a'), { href: url, download: f.name });
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (e) {
      p.fileMsg = errText(e);
    }
  }
  async function removeFile(p, f) {
    if (!(await ask(t('confirmRemoveFile', { name: f.name })))) return;
    try {
      await c.removeAttachment(p.bar.booking.id, f.id);
    } catch (e) {
      p.fileMsg = errText(e);
    }
    await loadFiles(p);
  }

  // ---- drag & drop: move a booking to another time or lane ----
  // (keyboard / screen reader alternative: the "Change / move" panel)
  let drag = $state(null);
  let justDragged = false;
  const canDrag = (b) => canBook && b.kind === 'booking' && b.booking.status !== 'cancelled';

  function dragStart(e, b) {
    // touch: a swipe scrolls the timeline; tap → details → Change / move
    if (e.button !== 0 || e.pointerType === 'touch' || !canDrag(b)) return;
    e.preventDefault(); // no text selection while dragging
    const track = e.currentTarget.parentElement.getBoundingClientRect();
    drag = { bar: b, x0: e.clientX, y0: e.clientY, width: track.width, active: false, dxPx: 0, overId: b.resourceId, preview: null };
    e.currentTarget.setPointerCapture?.(e.pointerId);
  }

  function dragMove(e) {
    if (!drag) return;
    const dx = e.clientX - drag.x0, dy = e.clientY - drag.y0;
    if (!drag.active && Math.abs(dx) + Math.abs(dy) < 6) return;
    drag.active = true;
    drag.dxPx = dx;
    const over = document.elementFromPoint?.(e.clientX, e.clientY)?.closest?.('[data-resource]');
    drag.overId = over?.dataset.resource || drag.overId;
    drag.preview = moveTarget(venue, day, tz, drag.bar, (dx / drag.width) * (rng.to - rng.from), drag.overId);
  }

  function cancelDrag() {
    if (drag?.active) {
      justDragged = true;
      setTimeout(() => (justDragged = false), 0);
    }
    drag = null;
  }

  function dragEnd() {
    if (!drag) return;
    const d = drag;
    drag = null;
    if (!d.active) return;
    justDragged = true;
    setTimeout(() => (justDragged = false), 0);
    if (!d.preview?.moved) return;
    panel = { kind: 'move', bar: d.bar, target: d.preview, following: false, notify: true, error: '' };
  }

  // where the ghost of the dragged part (this lane/table/course) is drawn:
  // its own offset and length within the booking, clipped to the timeline
  const ghost = $derived.by(() => {
    if (!drag?.active || !drag.preview) return null;
    const b = drag.bar;
    const old = minuteOf(b.booking.start_at, tz, day.date);
    const s = drag.preview.start + (b.startMin - old);
    const e = s + (b.endMin - b.startMin);
    const from = Math.max(s, rng.from), to = Math.min(e, rng.to);
    if (to <= from) return null;
    const span = rng.to - rng.from;
    const row = drag.preview.resourceChanged ? drag.overId : b.resourceId;
    return { row, left: ((from - rng.from) / span) * 100, width: ((to - from) / span) * 100, label: tf(drag.preview.start) };
  });

  const dateLabel = (d) => new Intl.DateTimeFormat(locale(lang), { weekday: 'short', day: 'numeric', month: 'short', timeZone: 'UTC' }).format(new Date(`${d}T12:00:00Z`));

  async function saveMove() {
    busy = true;
    const p = panel;
    const bk = p.bar.booking;
    try {
      const body = { date: day.date, start: p.target.startIso, resources: p.target.resources };
      if (p.following) {
        const res = await c.change(bk.id, body, true, p.notify);
        panel = { kind: 'report', title: t('seriesChanged', { n: res.ok, total: res.occurrences.length }), res };
      } else {
        await c.change(bk.id, body, false, p.notify);
        panel = null;
      }
      await load();
    } catch (err) {
      p.error = errText(err);
    } finally {
      busy = false;
    }
  }

  // API error → translated text (falls back to the server message)
  const errText = (err) => {
    if (err?.code === 'unavailable') return t('unavailable');
    const k = `err_${err?.code}`;
    const txt = t(k);
    return txt !== k ? txt : err?.message || t('error');
  };

  // ---- change / move ----
  function openChange(bk) {
    const offer = venue.offers.find((o) => o.id === bk.offer_id);
    panel = {
      kind: 'change', id: bk.id, name: bk.name, offer, date,
      start: minuteOf(bk.start_at, tz, date), duration: bk.duration, guests: bk.guests,
      selection: bk.selection,
      cats: Object.fromEntries((offer.price.categories || []).map((ct) => [ct.id, bk.selection?.categories?.[ct.id] || 0])),
      resources: [], following: false, series: !!bk.series_id, email: bk.email, notify: true, error: '',
    };
  }

  async function saveChange(e) {
    e.preventDefault();
    busy = true;
    const p = panel;
    try {
      const body = { date: p.date, start: isoAt(p.date, p.start, tz), duration: Number(p.duration), guests: Number(p.guests), resources: p.resources };
      if (p.offer.price.categories?.length) {
        const cats = Object.fromEntries(Object.entries(p.cats).map(([k, n]) => [k, Number(n) || 0]));
        body.guests = Object.values(cats).reduce((a, n) => a + n, 0);
        body.selection = { ...(p.selection || {}), categories: cats }; // keep the guest's extras
      }
      if (p.following) {
        const res = await c.change(p.id, body, true, p.notify);
        panel = { kind: 'report', title: t('seriesChanged', { n: res.ok, total: res.occurrences.length }), res };
      } else {
        await c.change(p.id, body, false, p.notify);
        panel = null;
        date = p.date;
      }
      await load();
    } catch (err) {
      p.error = errText(err);
    } finally {
      busy = false;
    }
  }

  // mark a no-show (or undo it) and keep the panel open
  async function setStage(bk, st) {
    busy = true;
    try {
      const nb = await c.stage(bk.id, st);
      panel.bar = { ...panel.bar, booking: nb };
      panel.error = '';
      await load();
    } catch (err) {
      panel.error = errText(err);
    } finally {
      busy = false;
    }
  }

  async function act(fn) {
    busy = true;
    try {
      await fn();
      panel = null;
      await load();
    } catch (err) {
      panel.error = errText(err);
      if (err instanceof ApiError && err.status === 403) refreshMe(); // role changed meanwhile
    } finally {
      busy = false;
    }
  }

  // after a 403: maybe an admin changed this person's level; show what is allowed now
  async function refreshMe() {
    try {
      me = await c.me();
      if (!canBook && tab === 'guests' || !isAdmin && (tab === 'settings' || tab === 'team' || tab === 'messages')) tab = 'day';
    } catch {}
  }

  // switched off for online booking on the shown day (type or unit)
  const offOn = (o) => !!o && (!o.until || o.until >= day?.date);
  const offOnline = (r) => offOn(r.type.onlineOff) || offOn(r.onlineOff);
  const offNote = (r) => (offOn(r.onlineOff) ? r.onlineOff.note : r.type.onlineOff?.note) || '';
  function clickRow(e, r) {
    if (e.target !== e.currentTarget || justDragged || !canBook) return;
    const rect = e.currentTarget.getBoundingClientRect();
    const minute = rng.from + ((e.clientX - rect.left) / rect.width) * (rng.to - rng.from);
    newBooking(r.typeId, minute);
  }

  const resName = (id) => {
    const r = resourceRows.find((x) => x.id === id);
    return r ? `${name(r.type.name)} ${r.name}` : id;
  };
  const bookingFor = (id) => day?.bookings.find((b) => b.id === id);
  const conflictName = (c) => bookingFor(c.booking_id)?.name || c.booking_id;
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && drag && cancelDrag()} />

<div class="app">
  <header>
    <p class="brand"><span class="mark" aria-hidden="true"></span>{brand.name}</p>
    {#if me && (me.venues.length > 1 || me.venues.length && !creating)}
      <label class="venuepick"><span class="sr">{t('venue')}</span>
        <select value={creating ? '+' : venueId} onchange={(e) => pickVenue(e.currentTarget.value)}>
          {#each me.venues as v (v.id)}<option value={v.id}>{v.name}</option>{/each}
          {#if !me.dev && !me.demo && !me.signupsClosed}<option value="+">+ {t('createVenue')}</option>{/if}
        </select>
      </label>
    {/if}
    {#if connected && !creating && !closed}
      <nav class="tabs" aria-label="tabs">
        <button data-tour="day" data-label={t('tabDay')} class:active={tab === 'day'} aria-current={tab === 'day'} onclick={() => { tab = 'day'; load(); }}>{t('tabDay')}</button>
        {#if canBook}<button data-tour="guests" data-label={t('tabGuests')} class:active={tab === 'guests'} aria-current={tab === 'guests'} onclick={() => { guestQuery = ''; tab = 'guests'; }}>{t('tabGuests')}</button>{/if}
        {#if isAdmin}
          <button data-tour="settings" data-label={t('tabSettings')} class:active={tab === 'settings'} aria-current={tab === 'settings'} onclick={() => (tab = 'settings')}>{t('tabSettings')}</button>
          {#if !demo}<button data-label={t('team')} class:active={tab === 'team'} aria-current={tab === 'team'} onclick={() => (tab = 'team')}>{t('team')}</button>{/if}
          {#if !demo}<button data-label={t('msgTab')} class:active={tab === 'messages'} aria-current={tab === 'messages'} onclick={() => (tab = 'messages')}>{t('msgTab')}{#if unread}<span class="nbadge" aria-label={t('msgUnreadCount', { n: unread })}>{unread}</span>{/if}</button>{/if}
        {/if}
        {#if me?.super}
          <button data-label={t('platformTab')} class:active={tab === 'platform'} aria-current={tab === 'platform'} onclick={() => (tab = 'platform')}>{t('platformTab')}</button>
        {/if}
      </nav>
    {/if}
    <span class="grow"></span>
    <label class="lang"><span class="sr">{t('language')}</span>
      <select bind:value={lang}>{#each languages as l}<option value={l}>{l.toUpperCase()}</option>{/each}</select>
    </label>
    {#if me}
      {#if connected && !me.dev && !me.demo}<AppMenu client={c} venue={venueId} {lang} {t} />{/if}
      <a class="helplink" href={helpPath(lang)} target="_blank" rel="noopener">{t('helpLink')}</a>
      <span class="who" title={me.user.email || t('developer')}>{me.user.email || t('developer')}</span>
      <button class="signout" onclick={signOut}>{t('signOut')}</button>
    {/if}
  </header>
  {#if me && !closed}<div class="pagebar">
    <h1>{creating ? t('createVenue') : tab === 'settings' && connected ? t('tabSettings') : tab === 'guests' && connected ? t('tabGuests') : tab === 'team' && connected ? t('team') : tab === 'messages' && connected ? t('msgTab') : tab === 'platform' && connected ? t('platformTab') : t('title')}</h1>
    {#if connected && !creating && tab === 'day'}
      <div class="nav">
        <button onclick={() => shift(-1)} aria-label={t('prev')}>‹</button>
        <DateInput bind:value={date} onchange={load} label={t('date')} {lang} today={todayIn(tz)} labels={dateLabels} />
        <button onclick={() => shift(1)} aria-label={t('next')}>›</button>
        <button onclick={() => { date = todayIn(tz); load(); }}>{t('today')}</button>
        <button onclick={load} title={t('refresh')}><span class="ico" aria-hidden="true">↻</span><span class="txt">{t('refresh')}</span></button>
      </div>
      {#if canBook}
        <div class="actions">
          <button class="primary" disabled={pastDay} title={pastDay ? t('pastDay') : null} onclick={() => newBooking(null, null)}>{t('newBooking')}</button>
          <button disabled={pastDay} title={pastDay ? t('pastDay') : null} onclick={() => newBlock(null)}>{t('block')}</button>
          {#if isAdmin}<button disabled={pastDay} title={pastDay ? t('pastDay') : t('discountHint')} onclick={() => newDiscount(null, null)}>{t('discount')}</button>{/if}
        </div>
      {:else}
        <p class="viewonly" title={t('viewOnlyHint')}>{t('viewOnly')}</p>
      {/if}
    {/if}
  </div>{/if}
  {#if me && connected && !creating && !closed && venue && ['day', 'guests'].includes(tab)}
    {#key venueId}<QuickCheck client={c} {venue} {t} {lang} {tz} {fmt} today={todayIn(tz)} {dateLabels} {canBook} {errText} onbook={bookFromCheck} onopen={openBooking} onresult={(r) => (qc = r)} />{/key}
  {/if}
  {#if me && connected && !creating && !closed && tab === 'day'}
    <WeekStrip client={c} {date} {lang} today={todayIn(tz)} {t} version={loadVersion} onpick={(d) => { date = d; load(); }} />
  {/if}
  {#if billingBack}
    <p class="trialbar" role="status">{t('billingReturned')}</p>
  {/if}
  {#if demo}
    <p class="trialbar demobar" role="note">{t('demoBanner', { time: demoEnds })} <button class="linkish" onclick={() => (touring = true)}>{t('tourAgain')}</button></p>
  {:else if me && myVenue && !closed && myVenue.access?.state === 'grace'}
    <p class="trialbar overdue" role="alert">{t('overdueBanner', { date: fmtDay(myVenue.access.lockAt) })}{#if isAdmin} <button class="linkish" onclick={async () => { try { const r = await c.billingPayNow(lang); if (r?.url) location.href = r.url; } catch (e) { status = errText(e); } }}>{t('paywallPayNow')}</button>{/if}</p>
  {:else if me && myVenue && !closed && myVenue.plan !== 'paid'}
    <p class="trialbar" role="note">{trialText(myVenue)}</p>
  {/if}
  {#if me && myVenue && !closed && !creating && !demo && myVenue.dpa === false}
    <p class="trialbar dpabar" role="alert">{t(isAdmin ? 'dpaBanner' : 'dpaBannerStaff')}
      {#if isAdmin && !(tab === 'settings' && location.hash.includes('privacy'))} <button class="linkish" onclick={openDpa}>{t('dpaBannerGo')}</button>{/if}</p>
  {/if}
  {#if me && connected && !closed && !creating && tab === 'day' && freshNote}
    <p class="freshnote" role="status">{freshNote} <button class="linkish" onclick={() => { freshNote = ''; fresh = new Set(); }}>{t('freshSeen')}</button></p>
  {/if}
  {#if me && connected && !closed && !creating && !demo && tab === 'day' && isAdmin && venue && !(venue.emails?.staffTo?.length) && me.user?.email && !staffAsked[venueId]}
    <p class="trialbar" role="note">{t('staffMailPrompt')}
      <button class="linkish" onclick={staffMailToMe}>{t('staffMailToMe', { email: me.user.email })}</button>
      · <button class="linkish" onclick={() => { staffAsked = { ...staffAsked, [venueId]: true }; save('admin.staffAsked', JSON.stringify(staffAsked)); }}>{t('notNow')}</button></p>
  {/if}

  {#if !me && checking}
    <!-- checking the stored session: nothing to show yet -->
  {:else if !me}
    <Login {session} {t} {lang} bind:apiUrl onDone={() => { save('admin.api', apiUrl); status = ''; start(); }} />
    {#if status}<p class="status">{status}</p>{/if}
  {:else if closed && !creating}
    <Paywall client={c} {t} {lang} venue={myVenue} isAdmin={isAdmin} {errText} onPaid={start} onSignOut={signOut} />
    {#if isAdmin && !demo}<div class="paywall-msgs">{#key venueId}<Messages client={c} {t} {lang} {errText} compact onUnread={(n) => (unread = n)} />{/key}</div>{/if}
  {:else if creating && me.signupsClosed}
    <section class="testing">
      <h2>{t('testingTitle')}</h2>
      <p>{t('testingLead')}</p>
      <p class="row"><a class="btn primary" href={`${sitePath(lang)}#demo`}>{t('testingDemo')}</a> <a class="btn" href={`${sitePath(lang)}#waitlist`}>{t('testingWaitlist')}</a></p>
      <button class="link" onclick={signOut}>{t('signOut')}</button>
    </section>
  {:else if creating}
    <CreateVenue client={c} {t} {lang} onCancel={me.venues.length ? () => (creating = false) : null}
      onCreated={async (v) => { venueId = v.id; save('admin.venue', v.id); tab = 'settings'; await start(); }} />
  {:else if !connected}
    {#if status}<p class="status">{status}</p>{/if}
  {:else if needReason === venueId && me.super && tab !== 'platform'}
    <form class="reason" onsubmit={giveReason}>
      <h2>{t('accessReasonTitle', { venue: myVenue?.name || venueId })}</h2>
      <p>{t('accessReasonLead')}</p>
      <label>{t('accessReason')} <input bind:value={reason} minlength="5" maxlength="300" required /></label>
      <button class="primary" disabled={reason.trim().length < 5}>{t('accessReasonOpen')}</button>
      {#if status}<p class="status">{status}</p>{/if}
    </form>
  {:else if tab === 'guests' && canBook}
    {#key guestQuery}
      <Guests client={c} {lang} {t} {tz} {tf} {errText} fields={venue?.fields || []} newsletter={!!venue?.newsletter?.on} canGdpr={isAdmin && !demo} query={guestQuery} onOpenDay={(d) => { date = d; tab = 'day'; load(); }} />
    {/key}
  {:else if tab === 'settings' && isAdmin}
    {#key settingsKey}<Settings client={c} {lang} {t} {demo} onGuests={() => { guestQuery = ''; tab = 'guests'; }} onSaved={() => { load(); start(); }} onDpa={() => start()} api={apiUrl} {venueId} plan={myVenue?.plan} trialEnds={myVenue?.trialEnds} testing={!!me?.testing} features={myVenue?.features} />{/key}
  {:else if tab === 'platform' && me.super}
    <Platform client={c} {t} {lang} {errText} sub={platformSub} onOpenVenue={(id) => { pickVenue(id); tab = 'day'; }} />
  {:else if tab === 'messages' && isAdmin && !demo}
    {#key venueId}<Messages client={c} {t} {lang} tz={venue?.timeZone} {errText} onUnread={(n) => (unread = n)} />{/key}
  {:else if tab === 'team' && isAdmin && !demo}
    {#key venueId}<Team client={c} {t} {lang} tz={venue?.timeZone} me={me.user.id} features={myVenue?.features} />{/key}
  {:else if day && rng}
    <h2 class="daytitle">{dayTitle(date, lang)}</h2>
    <p class="meta">{venue.name} · {t('bookings', totals)} {#if rng.closed}· <strong>{t('closed')}</strong>{/if} <span class="hint">{canBook ? t(touch ? 'hintTouch' : 'hint') : t('viewOnlyHint')}</span></p>
    {#if status}<p class="status">{status}</p>{/if}
    {#if day.over?.length}<p class="overlimit" role="status">⚠ {t('overLimit', { limit: day.venue.maxGuestsAtOnce, times: day.over.map((o) => t('overLimitAt', { from: tf(minuteOf(o.start, tz, day.date)), to: tf(minuteOf(o.end, tz, day.date)), guests: o.guests })).join(', ') })}</p>{/if}
    {#if qcMarks.length}<p class="qcnote"><span class="fitmark inline" aria-hidden="true"></span> {t('qcMarksNote', { n: qc.q.guests, offer: name(venue.offers.find((o) => o.id === qc.q.offer)?.name) })}</p>{/if}
    {#if dayDiscounts.length}
      <p class="discounts" role="status"><span class="lbl">{t('discountsToday')}:</span>
        {#each dayDiscounts as d (d.id)}
          <span class="dchip">{tf(d.from)}–{tf(d.to)} · −{Math.abs(d.percent)}&nbsp;% · {discountOffers(d)}{#if isAdmin}<button type="button" class="x" disabled={busy} onclick={() => removeDiscount(d.id)} aria-label={t('removeDiscount')}>×</button>{/if}</span>
        {/each}
      </p>
    {/if}
    <div class="timeline" class:movable={canBook} role="grid">
      <div class="head" role="row">
        <div class="label"></div>
        <div class="track">
          {#each labels as l}<span class="hour" style:left="{l.left}%">{l.label}</span>{/each}
          {#each qcMarks as m}<span class="fitmark" style:left="{((m - rng.from) / (rng.to - rng.from)) * 100}%" title={t('qcMarkTitle', { time: tf(m) })}></span>{/each}
        </div>
      </div>
      {#each resourceRows as r, i (r.id)}
        {#if i === 0 || resourceRows[i - 1].typeId !== r.typeId}
          {@const cap = capOf(r.typeId)}
          <div class="row caprow" role="row">
            <div class="label group">{name(r.type.name)}</div>
            <div class="track captrack" aria-label={t('capRow')}>
              {#each cap?.hours || [] as h}
                {#if h.free !== null}
                  <span class="cap {capLevel(h)}" style:left="{((h.min - rng.from) / (rng.to - rng.from)) * 100}%" style:width="{hourPct}%"
                    title={t(cap.pool ? 'capPlaces' : 'capUnits', { free: h.free, total: h.total, from: tf(h.min), to: tf(h.min + 60) })}>{h.free}{#if !cap.pool}<small>/{h.total}</small>{/if}</span>
                {/if}
              {/each}
            </div>
          </div>
        {/if}
        <div class="row" role="row">
          <div class="label">{r.name}{#if r.type.pool}<small> · {r.capacity}</small>{/if}{#if offOnline(r)}<span class="offline" title={offNote(r) || t('offlineHint')}>{t('offline')}</span>{/if}</div>
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <div class="track" data-resource={r.id} onclick={(e) => clickRow(e, r)}>
            {#each labels as l}<span class="grid" style:left="{l.left}%"></span>{/each}
            {#each barList.filter((b) => b.resourceId === r.id) as b (b.id)}
              <button class="bar {b.kind} {b.booking?.status} {b.booking?.stage || ''}" class:fresh={!!b.booking && fresh.has(b.booking.id)} class:dragging={drag?.active && drag.bar.booking?.id === b.booking?.id && drag.bar.id === b.id}
                style:left="{b.left}%" style:width="{b.width}%" style:background={plainBooking(b) ? barColors[b.booking.id]?.bg : undefined} class:colored={plainBooking(b) && !!barColors[b.booking.id]} onclick={() => openBar(b)}
                onpointerdown={(e) => dragStart(e, b)} onpointermove={dragMove} onpointerup={dragEnd} onpointercancel={cancelDrag} onlostpointercapture={() => drag && !drag.active && (drag = null)}
                title={b.kind === 'block' ? b.block.reason : `${b.booking.name} · ${t('guestsCount', { n: b.booking.guests })}`}>
                {#if b.kind === 'block'}{b.block.reason || t('blocked')}{:else}{b.booking.name}{#if r.type.pool}{` (${b.units})`}{:else}{` · ${b.booking.guests}`}{/if}{/if}
              </button>
            {/each}
            {#if ghost && ghost.row === r.id}
              <div class="ghost" style:left="{ghost.left}%" style:width="{ghost.width}%" aria-hidden="true">{ghost.label}</div>
            {/if}
          </div>
        </div>
      {/each}
    </div>
  {:else}
    <p class="status">{status}</p>
  {/if}

  {#if panel}
    <aside class="panel" role="dialog" aria-modal="false">
      {#if panel.kind === 'booking'}
        <form onsubmit={saveBooking}>
          <h2>{t('newBooking')}</h2>
          <label>{t('offer')}
            <select bind:value={panel.offer} onchange={() => { const o = venue.offers.find((x) => x.id === panel.offer); panel.resources = []; panel.check = null; panel.duration = o.durations[0]; panel.guests = Math.min(Math.max(panel.guests, o.minGuests), o.maxGuests); }}>
              {#each venue.offers as o}<option value={o.id}>{name(o.name)}</option>{/each}
            </select>
          </label>
          <div class="two">
            <label>{t('guests')} <input type="number" min="1" bind:value={panel.guests} /></label>
            <label>{t('duration')}
              <select bind:value={panel.duration}>
                {#each venue.offers.find((o) => o.id === panel.offer).durations as d}<option value={d}>{t('minutes', { n: d })}</option>{/each}
              </select>
            </label>
          </div>
          <label>{t('start')} <TimeInput bind:value={panel.start} {fmt} label={t('start')} invalidText={t('invalidTime')} /></label>
          {#if isAdmin && !panel.repeat}<button type="button" class="linkish" onclick={() => newDiscount(panel.start, panel.offer)}>{t('discountHere')}</button>{/if}
          {#if liveQuery}
            <div class="live" role="status" aria-live="polite">
              {#if !live || live.key !== JSON.stringify(liveQuery)}
                <span class="lmuted">{t('qcChecking')}</span>
              {:else if live.error}
                <span class="lno">{live.error}</span>
              {:else if live.fits}
                <span class="lyes">✓ {t('liveFits', { what: resourcesText(slotAt(live.option, tz).resources, venue, name) })}</span>
              {:else}
                <span class="lno">✕ {t(missKey(live), { time: tf(panel.start) })}</span>
                {#each live.sameDay as o}
                  {@const s = slotAt(o, tz)}
                  <button type="button" class="lchip" title={resourcesText(s.resources, venue, name)} onclick={() => (panel.start = s.start)}>{tf(s.start)}</button>
                {:else}
                  {#if live.open}<span class="lmuted">{t('qcNoneDay')}</span>{/if}
                {/each}
              {/if}
            </div>
          {/if}
          <GuestSearch client={c} {t} bind:value={panel.name} label={t('name')} dateText={(iso) => fmtDate(todayIn(tz, new Date(iso)))}
            onpick={(g) => { panel.phone = g.phone || panel.phone; panel.email = g.email || panel.email; panel.known = g; }} />
          {#if panel.known && panel.known.name === panel.name}
            <div class="known" role="note">
              <span class="kt">{t('returningGuest')}</span>
              {#if knownSummary}<span>{knownSummary}</span>{/if}
              {#if panel.known.noShows}<span class="warn">{t('noShowsCount', { n: panel.known.noShows })}</span>{/if}
              {#if panel.known.note}<span class="kn">{panel.known.note}</span>{/if}
            </div>
          {/if}
          <label>{t('phone')} <input type="tel" bind:value={panel.phone} /></label>
          <label>{t('email')} <input type="email" bind:value={panel.email} /></label>
          <label>{t('notes')} <textarea rows="2" bind:value={panel.notes}></textarea></label>
          {#if bookingFields.length}<FieldInputs fields={bookingFields} bind:values={panel.fields} {t} {lang} />{/if}
          <fieldset>
            <legend>{t('chooseResources')}</legend>
            <p class="hint-text">{t('chooseResourcesHint')}</p>
            <div class="checks">
              {#each resourceRows.filter((r) => venue.offers.find((o) => o.id === panel.offer).requirements.some((q) => q.typeId === r.typeId)) as r}
                <label class="check"><input type="checkbox" value={r.id} bind:group={panel.resources} /> {name(r.type.name)} {r.name}</label>
              {/each}
            </div>
          </fieldset>
          <div class="two">
            <label>{t('repeat')}
              <select bind:value={panel.repeat} onchange={() => { panel.check = null; panel.every = Math.min(panel.every, EVERY_MAX[panel.repeat] || 1); }}>
                <option value="">{t('repeatNone')}</option>
                <option value="daily">{t('repeatDaily')}</option>
                <option value="weekly">{t('repeatWeeklyOn', { day: firstDay.wd })}</option>
                <option value="monthly">{t('repeatMonthlyDay', { d: firstDay.d })}</option>
                {#if firstDay.nth <= 4}<option value="monthly_nth">{t('repeatMonthlyNth', { nth: t(`ord${firstDay.nth}`), day: firstDay.wd })}</option>{/if}
                {#if firstDay.isLast}<option value="monthly_last">{t('repeatMonthlyLast', { day: firstDay.wd })}</option>{/if}
              </select>
            </label>
            {#if panel.repeat}
              <label>{t(`every_${everyUnit(panel.repeat)}`)}
                <input type="number" min="1" max={EVERY_MAX[panel.repeat]} bind:value={panel.every} oninput={() => (panel.check = null)} />
              </label>
            {/if}
          </div>
          {#if panel.repeat}
            <div class="two">
              <label>{t('seriesEnds')}
                <select bind:value={panel.ends} onchange={() => (panel.check = null)}>
                  <option value="count">{t('endsAfter')}</option>
                  <option value="until">{t('endsOn')}</option>
                </select>
              </label>
              {#if panel.ends === 'until'}
                <DateInput bind:value={panel.until} onchange={() => (panel.check = null)} label={t('seriesUntil')} {lang} labels={dateLabels} />
              {:else}
                <label>{t('repeatCount')} <input type="number" min="2" max="52" bind:value={panel.count} oninput={() => (panel.check = null)} /></label>
              {/if}
            </div>
          {/if}
          {#if panel.repeat}
            <button type="button" disabled={busy || !seriesReady(panel)} onclick={checkSeries}>{t('checkDates')}</button>
            {#if panel.check}
              <p class="hint-text">{t('seriesFree', { n: panel.check.occurrences.length - panel.check.failed, total: panel.check.occurrences.length })}</p>
              <ul class="occ">
                {#each panel.check.occurrences as o}
                  <li class:bad={o.error}>{occDate(o.date)} {occTime(o)} {#if o.error}– {errText({ code: o.error, message: o.message })}{:else}✓{/if}</li>
                {/each}
              </ul>
            {/if}
          {/if}
          {#if panel.email}
            <label class="check"><input type="checkbox" bind:checked={panel.notify} /> {t('sendConfirmation')}</label>
          {/if}
          {#if panel.error}<p class="error" role="alert">{panel.error}</p>{/if}
          <div class="buttons">
            <button type="button" onclick={() => (panel = null)}>{t('cancel')}</button>
            <button class="primary" disabled={busy || (panel.repeat && !seriesReady(panel))}>{panel.repeat ? t('bookSeries') : t('save')}</button>
          </div>
        </form>
      {:else if panel.kind === 'move'}
        {@const bk = panel.bar.booking}
        <h2>{t('moveBookingTitle')}</h2>
        <p>{panel.target.resourceChanged
          ? t('moveBookingText', { name: bk.name, date: dateLabel(day.date), time: tf(panel.target.start), resources: panel.target.resources.map(resName).join(', ') })
          : t('moveBookingTime', { name: bk.name, date: dateLabel(day.date), time: tf(panel.target.start) })}</p>
        {#if bk.series_id}
          <label class="check"><input type="checkbox" bind:checked={panel.following} /> {t('applyFollowing')}</label>
        {/if}
        {#if bk.email}
          <label class="check"><input type="checkbox" bind:checked={panel.notify} /> {t('notifyGuest')}</label>
        {/if}
        {#if panel.error}<p class="error" role="alert">{panel.error}</p>{/if}
        <div class="buttons">
          <button type="button" onclick={() => (panel = null)}>{t('cancel')}</button>
          <button class="primary" disabled={busy} onclick={saveMove}>{t('move')}</button>
        </div>
      {:else if panel.kind === 'report'}
        <h2>{panel.title}</h2>
        {#if panel.res.failed}<p class="hint-text">{t('seriesConflictsHint')}</p>{/if}
        <ul class="occ">
          {#each panel.res.occurrences as o}
            <li class:bad={o.error}>{occDate(o.date)} {occTime(o)} {#if o.error}– {errText({ code: o.error, message: o.message })}{:else}✓{/if}</li>
          {/each}
        </ul>
        <div class="buttons"><button class="primary" onclick={() => (panel = null)}>{t('close')}</button></div>
      {:else if panel.kind === 'discount'}
        <form onsubmit={saveDiscount}>
          <h2>{t('discountTitle')}</h2>
          <p class="hint">{t('discountHint')}</p>
          <div class="two">
            <label>{t('discountFrom')} <TimeInput bind:value={panel.from} {fmt} label={t('discountFrom')} invalidText={t('invalidTime')} /></label>
            <label>{t('discountTo')} <TimeInput bind:value={panel.to} {fmt} label={t('discountTo')} invalidText={t('invalidTime')} /></label>
          </div>
          <label>{t('discountPercent')} <input type="number" min="1" max="100" step="1" bind:value={panel.percent} /></label>
          <fieldset>
            <legend>{t('discountOffers')}</legend>
            <div class="checks">
              {#each venue.offers as o (o.id)}<label class="check"><input type="checkbox" value={o.id} bind:group={panel.offers} /> {name(o.name)}</label>{/each}
            </div>
          </fieldset>
          <label>{t('discountLabel')} <input bind:value={panel.name} maxlength="80" /></label>
          {#if panel.error}<p class="error" role="alert">{panel.error}</p>{/if}
          <div class="buttons">
            <button type="button" onclick={() => (panel = null)}>{t('cancel')}</button>
            <button class="primary" disabled={busy || !panel.offers.length || !(panel.percent > 0) || panel.to <= panel.from}>{t('save')}</button>
          </div>
        </form>
      {:else if panel.kind === 'block'}
        <form onsubmit={(e) => saveBlock(e)}>
          <h2>{t('block')}</h2>
          <fieldset>
            <legend>{t('resources')}</legend>
            <div class="checks">
              {#each resourceRows as r}
                <label class="check"><input type="checkbox" value={r.id} bind:group={panel.resources} /> {name(r.type.name)} {r.name}</label>
              {/each}
            </div>
          </fieldset>
          <div class="two">
            <label>{t('start')} <TimeInput bind:value={panel.from} {fmt} label={t('start')} invalidText={t('invalidTime')} /></label>
            <label>{t('end')} <TimeInput bind:value={panel.to} {fmt} label={t('end')} invalidText={t('invalidTime')} /></label>
          </div>
          <label>{t('reason')} <input bind:value={panel.reason} /></label>
          {#if panel.conflicts.length}
            <div class="conflicts" role="alert">
              <p>{t('conflicts')}</p>
              <ul>{#each panel.conflicts as cf}<li>{conflictName(cf)} · {resName(cf.resource_id)} · {tf(minuteOf(cf.start, tz, date))}–{tf(minuteOf(cf.end, tz, date))}</li>{/each}</ul>
              <button type="button" class="danger" onclick={(e) => saveBlock(e, true)}>{t('blockAnyway')}</button>
            </div>
          {/if}
          {#if panel.error}<p class="error" role="alert">{panel.error}</p>{/if}
          <div class="buttons">
            <button type="button" onclick={() => (panel = null)}>{t('cancel')}</button>
            <button class="primary" disabled={busy || !panel.resources.length}>{t('save')}</button>
          </div>
        </form>
      {:else if panel.kind === 'change'}
        {@const types = panel.offer.requirements.map((r) => r.typeId)}
        <form onsubmit={saveChange}>
          <h2>{t('changeBooking')} · {panel.name}</h2>
          <div class="lbl">{t('date')} <DateInput bind:value={panel.date} required label={t('date')} {lang} today={todayIn(tz)} labels={dateLabels} /></div>
          <div class="two">
            <label>{t('start')} <TimeInput bind:value={panel.start} {fmt} label={t('start')} invalidText={t('invalidTime')} /></label>
            <label>{t('duration')}
              <select bind:value={panel.duration}>
                {#each panel.offer.durations as d}<option value={d}>{t('minutes', { n: d })}</option>{/each}
              </select>
            </label>
          </div>
          {#if panel.offer.price.categories?.length}
            <div class="two">
              {#each panel.offer.price.categories as ct (ct.id)}
                <label>{name(ct.name)} <input type="number" min="0" bind:value={panel.cats[ct.id]} /></label>
              {/each}
            </div>
          {:else}
            <label>{t('guests')} <input type="number" min={panel.offer.minGuests} max={panel.offer.maxGuests} bind:value={panel.guests} /></label>
          {/if}
          <fieldset>
            <legend>{t('moveTo')}</legend>
            <p class="hint-text">{t('moveToHint')}</p>
            <div class="checks">
              {#each resourceRows.filter((r) => types.includes(r.typeId)) as r}
                <label class="check"><input type="checkbox" value={r.id} bind:group={panel.resources} /> {name(r.type.name)} {r.name}</label>
              {/each}
            </div>
          </fieldset>
          {#if panel.series}
            <label class="check"><input type="checkbox" bind:checked={panel.following} /> {t('applyFollowing')}</label>
          {/if}
          {#if panel.email}
            <label class="check"><input type="checkbox" bind:checked={panel.notify} /> {t('notifyGuest')}</label>
          {/if}
          {#if panel.error}<p class="error" role="alert">{panel.error}</p>{/if}
          <div class="buttons">
            <button type="button" onclick={() => (panel = null)}>{t('cancel')}</button>
            <button class="primary" disabled={busy}>{t('save')}</button>
          </div>
        </form>
      {:else if panel.kind === 'detail'}
        {@const b = panel.bar}
        {#if b.kind === 'block'}
          <h2>{b.block.reason || t('blocked')}</h2>
          <p>{b.block.resource_ids.map(resName).join(', ')} · {tf(minuteOf(b.block.start_at, tz, date))}–{tf(minuteOf(b.block.end_at, tz, date))}</p>
          <div class="buttons">
            <button onclick={() => (panel = null)}>{t('close')}</button>
            {#if canBook}<button class="danger" disabled={busy} onclick={() => act(() => c.removeBlock(b.block.id))}>{t('removeBlock')}</button>{/if}
          </div>
        {:else}
          {@const bk = b.booking}
          {@const offer = venue.offers.find((o) => o.id === bk.offer_id)}
          <h2>{bk.name}</h2>
          {@const dep = depositState(bk)}
          <p class="pill {bk.status} {bk.stage || ''}">{t(`status_${shownStatus(bk)}`)}</p>{#if dep} <p class="pill dep {dep.state}">{depositText(dep)}</p>{/if}{#if bk.series_id} <p class="pill">{t('partOfSeries')}</p>{/if}
          <dl>
            <dt>{t('bookingRef')}</dt><dd class="ref">{reference(bk.id)}</dd>
            <dt>{t('offer')}</dt><dd>{name(offer?.name)}</dd>
            <dt>{t('guests')}</dt><dd>{bk.guests}</dd>
            <dt>{t('start')}</dt><dd>{tf(minuteOf(bk.start_at, tz, date))}–{tf(minuteOf(bk.end_at, tz, date))}</dd>
            <dt>{t('resources')}</dt><dd>{day.allocations.filter((a) => a.booking_id === bk.id).map((a) => resName(a.resource_id)).join(', ')}</dd>
            {#if bk.phone}<dt>{t('phone')}</dt><dd><a href="tel:{bk.phone}">{bk.phone}</a></dd>{/if}
            {#if bk.email}<dt>{t('email')}</dt><dd><a href="mailto:{bk.email}">{bk.email}</a></dd>{/if}
            {#if bk.notes}<dt>{t('notes')}</dt><dd>{bk.notes}</dd>{/if}
            {#each bookingFields.filter((f) => bk.fields?.[f.id]) as f (f.id)}<dt>{name(f.name)}</dt><dd>{fieldText(f, bk.fields[f.id])}</dd>{/each}
            <dt>{t('price')}</dt><dd>{money(bk.price)}{#if bk.deposit}{' · '}{t('deposit')} {money(bk.deposit)}{/if}</dd>
            {#if bk.refund_due}<dt>{t('refundDue')}</dt><dd>{money(bk.refund_due)}</dd>{/if}
            {#if bk.lines?.length}
              <dt>{t('lines')}</dt>
              <dd>
                {#each bk.lines as l}
                  <div class="line"><span>{l.kind === 'time' ? '' : `${l.quantity} × `}{l.name ? name(l.name) : t(`line_${l.kind}`)}</span><span>{money(l.amount)}</span></div>
                {/each}
              </dd>
            {/if}
          </dl>
          {#if bookingFields.length && canBook && panel.bar.kind === 'booking'}
            {#if panel.fieldEdit}
              <div class="fieldedit">
                <FieldInputs fields={bookingFields} bind:values={panel.fieldEdit} {t} {lang} />
                <div class="buttons"><button onclick={() => (panel.fieldEdit = null)}>{t('cancel')}</button><button class="primary" disabled={busy} onclick={() => saveFields(panel)}>{t('save')}</button></div>
              </div>
            {:else}
              <button class="linkish" onclick={() => (panel.fieldEdit = { ...(bk.fields || {}) })}>{t('editFields')}</button>
            {/if}
          {/if}
          {#if panel.error}<p class="error" role="alert">{panel.error}</p>{/if}
          {#if panel.bar.kind === 'booking'}
            <section class="files" aria-label={t('attachments')}>
              <h3>{t('attachments')}</h3>
              {#if panel.files === null}
                <p class="hint-text">{t('loading')}</p>
              {:else}
                {#if !panel.files.length}<p class="hint-text">{t('noAttachments')}</p>{/if}
                <ul>
                  {#each panel.files as f (f.id)}
                    <li>
                      <button class="linkish" onclick={() => downloadFile(panel, f)}>{f.name}</button>
                      <span class="hint-text">{fileSize(f.size)}</span>
                      {#if canBook}<button class="linkish danger" aria-label={t('removeFileNamed', { name: f.name })} onclick={() => removeFile(panel, f)}>{t('deleteFile')}</button>{/if}
                    </li>
                  {/each}
                </ul>
                {#if canBook}
                <label class="upload">
                  {t('addFiles')}
                  <input type="file" multiple accept=".pdf,.png,.jpg,.jpeg,.webp,.gif,.heic,.txt,.csv,.doc,.docx,.xls,.xlsx,.odt,.ods"
                    onchange={(e) => { const fs = [...e.currentTarget.files]; e.currentTarget.value = ''; uploadFiles(panel, fs); }} />
                </label>
                {#if panel.uploading}<p class="hint-text" role="status">{t('uploading')}</p>{/if}
                <p class="hint-text">{t('attachmentsHint')}</p>
                {/if}
              {/if}
              {#if panel.fileMsg}<p class="error" role="alert">{panel.fileMsg}</p>{/if}
            </section>
            <section class="files" aria-label={t('historySection')}>
              <h3>{t('historySection')}</h3>
              {#if panel.history === null}
                <p class="hint-text">{t('loading')}</p>
              {:else if !panel.history.length}
                <p class="hint-text">{t('historyEmpty')}</p>
              {:else}
                <ul class="history">
                  {#each panel.history as h (h.id)}
                    <li>
                      <span>{t(`audit_${h.action}`)} <span class="hint-text">· {actorName(h.actor)}</span></span>
                      <span class="hint-text">{mailTime(h.at)}{#if historyDetail(h)}{" · "}{historyDetail(h)}{/if}</span>
                    </li>
                  {/each}
                </ul>
              {/if}
            </section>
            {#if bk.email}
              <section class="files" aria-label={t('emailsSection')}>
                <h3>{t('emailsSection')}</h3>
                {#if panel.mails === null}
                  <p class="hint-text">{t('loading')}</p>
                {:else}
                  {#if !panel.mails.emails.length}<p class="hint-text">{t('noEmails')}</p>{/if}
                  <ul>
                    {#each panel.mails.emails as m (m.id)}
                      <li>
                        <span>{t(`email_kind_${m.kind}`)}</span>
                        <span class="hint-text">{mailTime(m.sent_at || m.created_at)} · {t(`emailStatus_${m.status}`)}</span>
                      </li>
                    {/each}
                  </ul>
                  {#if canBook}<ResendList kinds={panel.mails.resendable} {t} onsend={(k) => resendEmail(panel, k)} />{/if}
                {/if}
                {#if panel.mailMsg}<p class="hint-text" role="status">{panel.mailMsg}</p>{/if}
              </section>
            {/if}
          {/if}
          {#if canBook && bk.email && (bk.status === 'requested' || bk.status !== 'cancelled')}
            <label class="check"><input type="checkbox" bind:checked={panel.notify} /> {t('notifyGuest')}</label>
          {/if}
          {#if bk.status === 'pending_payment' && bk.pay_method === 'transfer' && bk.transfer_due_at}
            {@const overdue = new Date(bk.transfer_due_at) < new Date()}
            <p class="transfer" class:overdue>{t(overdue ? 'transferOverdue' : 'transferOpen', { date: fmtDate(todayIn(tz, new Date(bk.transfer_due_at))) })}</p>
          {/if}
          {#if canBook && bk.status === 'confirmed' && new Date(bk.start_at) <= new Date()}
            <div class="stages">
              <button class:on={bk.stage === 'no_show'} aria-pressed={bk.stage === 'no_show'} disabled={busy} onclick={() => setStage(bk, bk.stage === 'no_show' ? '' : 'no_show')}>{t('mark_no_show')}</button>
            </div>
          {/if}
          <div class="buttons">
            <button onclick={() => (panel = null)}>{t('close')}</button>
            {#if canBook}
            {#if bk.status !== 'cancelled'}<button disabled={busy} onclick={() => openChange(bk)}>{t('changeBooking')}</button>{/if}
            {#if bk.email || bk.phone || bk.name}<button disabled={busy} onclick={() => { rememberOpen({ id: bk.id, date }); guestQuery = bk.email || bk.phone || bk.name; panel = null; tab = 'guests'; }}>{t('guestHistory')}</button>{/if}
            {#if bk.status === 'pending_payment' && bk.pay_method === 'transfer'}
              <button class="primary" disabled={busy} onclick={() => act(() => c.transferReceived(bk.id, panel.notify))}>{t('transferReceived')}</button>
            {/if}
            {#if bk.status === 'requested'}
              <button class="primary" disabled={busy} onclick={() => act(() => c.confirm(bk.id, panel.notify))}>{t('confirmRequest')}</button>
              <button class="danger" disabled={busy} onclick={() => ask(t('confirmDecline')).then((ok) => ok && act(() => c.decline(bk.id, panel.notify)))}>{t('declineRequest')}</button>
            {/if}
            <button class="danger" disabled={busy || bk.status === 'cancelled' || bk.status === 'requested'} onclick={() => ask(t('confirmCancel')).then((ok) => ok && act(() => c.cancel(bk.id, false, panel.notify)))}>{bk.series_id ? t('cancelThisDate') : t('cancelBooking')}</button>
            {#if bk.series_id && bk.status !== 'cancelled'}<button class="danger" disabled={busy} onclick={() => ask(t('confirmCancelFollowing')).then((ok) => ok && act(() => c.cancel(bk.id, true, panel.notify)))}>{t('cancelFollowing')}</button>{/if}
            {/if}
          </div>
        {/if}
      {/if}
    </aside>
  {/if}
  {#if demo && connected}
    <AskUs client={c} {t} {lang} {errText} lift={tab === 'settings'} />
    {#if touring}<Tour {t} steps={tourSteps} onDone={endTour} />{/if}
  {/if}
</div>

<ConfirmDialog {t} />

<style>
  .demobar .linkish { background: none; border: 0; padding: 0; min-height: 0; color: var(--primary-ink); text-decoration: underline; cursor: pointer; font: inherit; }
  .row .label .offline { margin-left: 6px; font-size: 0.7rem; padding: 1px 6px; border-radius: 999px; background: var(--paper-2); color: var(--muted); border: 1px solid var(--line); }
  .fieldedit { display: flex; flex-direction: column; gap: 10px; margin: 8px 0 12px; }
  .trialbar { background: #fff6d6; border-radius: 10px; padding: 8px 14px; margin: 10px 0 0; font-size: 0.9rem; }
  .trialbar.overdue { background: #fde2e0; color: #8c1d18; }
  .trialbar.demobar { background: var(--primary-soft); display: flex; gap: 4px 12px; flex-wrap: wrap; align-items: center; }
  :global(body) { margin: 0; font: 400 16px/1.5 var(--sans); color: var(--ink); background: var(--paper); }
  .app { max-width: var(--wrap); margin: 0 auto; padding: 28px 32px 56px; }
  /* the bar stays put on every tab; the page's title and tools sit under it */
  header { display: flex; flex-wrap: wrap; align-items: center; gap: 14px; padding-bottom: 18px; border-bottom: 1px solid var(--line); }
  .brand { display: inline-flex; align-items: center; gap: 10px; margin: 0 10px 0 0; font-weight: 700; font-size: 1.3rem; letter-spacing: -0.02em; }
  .brand .mark { width: 14px; height: 14px; border-radius: 3px; background: var(--primary); box-shadow: 4px 4px 0 var(--accent); margin-bottom: 4px; }
  .grow { flex: 1; }
  .pagebar { display: flex; flex-wrap: wrap; align-items: center; gap: 14px; min-height: 48px; margin: 24px 0 8px; }
  h1 { font-size: 1.9rem; font-weight: 600; letter-spacing: -0.015em; margin: 0 12px 0 0; }
  h2 { font-size: 1.1rem; margin: 0 0 12px; }
  .nav, .actions { display: flex; gap: 6px; align-items: center; }
  .nav :global(.di-input) { height: 40px; box-sizing: border-box; }
  .tabs { display: flex; gap: 2px; background: var(--paper-2); border-radius: 10px; padding: 4px; }
  .tabs button { border: 0; background: none; border-radius: 8px; min-height: 34px; padding: 6px 14px; color: var(--muted); }
  .tabs button::after { content: attr(data-label); display: block; height: 0; overflow: hidden; visibility: hidden; font-weight: 600; } /* bold or not, the same width */
  .tabs button.active { background: var(--card); color: var(--ink); font-weight: 600; box-shadow: 0 1px 2px rgba(28,27,34,0.08); }
  .actions, .viewonly { margin-left: auto; }
  .viewonly { margin-top: 0; margin-bottom: 0; font-size: .85rem; color: #555; border: 1px solid #ccc; border-radius: 999px; padding: 2px 10px; }
  :global(button), :global(input), :global(select), :global(textarea) { font: inherit; }
  :global(button) { border: 1px solid var(--line); background: var(--card); color: var(--ink); border-radius: 8px; padding: 7px 14px; cursor: pointer; min-height: 40px; }
  :global(button:hover:not(:disabled)) { border-color: var(--ink); }
  :global(button.primary) { background: var(--primary); border-color: var(--primary); color: #fff; font-weight: 600; }
  :global(button.primary:hover:not(:disabled)) { background: var(--primary-ink); border-color: var(--primary-ink); }
  :global(button.danger) { border-color: var(--bad); color: var(--bad); }
  :global(button:disabled) { opacity: 0.5; cursor: default; }
  :global(input), :global(select), :global(textarea) { border: 1px solid var(--line); border-radius: 8px; padding: 8px 11px; background: var(--card); color: var(--ink); min-height: 40px; }
  :global(input:hover), :global(select:hover), :global(textarea:hover) { border-color: #c9c4b8; }
  :global(input[type='checkbox']) { min-height: 0; width: 16px; height: 16px; accent-color: var(--primary); }
  :global(:focus-visible) { outline: 2px solid var(--primary); outline-offset: 2px; }
  :global(h1), :global(h2), :global(h3) { letter-spacing: -0.01em; font-weight: 600; }
  .who { font-size: 0.8rem; color: var(--muted); max-width: 180px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .signout { font-size: 0.8rem; }
  .helplink { font-size: 0.85rem; font-weight: 600; color: var(--primary-ink); text-decoration: none; padding: 6px 4px; }
  .helplink:hover { text-decoration: underline; }
  .ico { display: none; }
  .connect { max-width: 400px; margin: 64px auto 0; display: flex; flex-direction: column; gap: 10px; background: var(--card); border: 1px solid var(--line); padding: 26px 28px; border-radius: 14px; }
  .connect label, .panel label { display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: var(--muted); }
  .meta { color: var(--muted); font-size: 0.9rem; }
  .daytitle { margin: 0 0 2px; font-size: 1.25rem; }
  .hint { margin-left: 8px; font-size: 0.8rem; }
  .status { color: var(--muted); }
  .error { color: var(--bad); }
  .overlimit { background: #fff4e0; border: 1px solid #f0b45a; color: #7a4b00; border-radius: 6px; padding: 6px 10px; margin: 4px 0 8px; }
  .timeline { background: var(--card); border: 1px solid var(--line); border-radius: 14px; padding: 12px 16px 16px; overflow-x: auto; }
  .head, .row { display: grid; grid-template-columns: 110px 1fr; min-width: 900px; }
  .head .track { height: 22px; }
  .hour { position: absolute; transform: translateX(-50%); font-size: 0.72rem; color: var(--muted); font-variant-numeric: tabular-nums; }
  /* names and group headings stay in view while the hours scroll sideways */
  .group { font-size: 0.75rem; font-weight: 700; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); padding: 10px 0 4px; position: sticky; left: 0; }
  /* capacity row: per hour what is still free (green, yellow under a third, red none) */
  .caprow .track.captrack { height: 30px; border-bottom: 0; cursor: default; margin-top: 6px; }
  .cap { position: absolute; top: 4px; bottom: 4px; display: flex; align-items: center; justify-content: center; font-size: 0.75rem; font-weight: 600; font-variant-numeric: tabular-nums; border-radius: 6px; box-sizing: border-box; border: 2px solid var(--card); }
  .cap small { font-weight: 400; opacity: 0.7; }
  .cap.ok { background: #eaf6ee; color: #1f7a4d; }
  .cap.low { background: #fff6d9; color: #7a5a00; }
  .cap.full { background: #fdecea; color: #b3261e; }
  .fitmark { position: absolute; bottom: 0; width: 8px; height: 8px; margin-left: -4px; border-radius: 50%; background: #2e9e5b; box-shadow: 0 0 0 2px var(--card); }
  .fitmark.inline { position: static; display: inline-block; margin: 0 2px 0 0; vertical-align: 0; }
  .live { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; font-size: 0.85rem; margin: -2px 0 4px; }
  .lyes { color: var(--ok); font-weight: 600; }
  .lno { color: var(--bad); font-weight: 600; }
  .lmuted { color: var(--muted); }
  .lchip { border: 1px solid var(--line); background: var(--primary-soft); color: var(--primary-ink); border-radius: 999px; padding: 2px 10px; font: inherit; font-size: 0.85rem; cursor: pointer; min-height: 0; }
  .qcnote { margin: 0 0 6px; font-size: 0.85rem; color: var(--muted); }
  .label { font-size: 0.85rem; display: flex; align-items: center; position: sticky; left: 0; z-index: 2; background: #fff; overflow: hidden; }
  .label small { color: var(--muted); white-space: nowrap; }
  .label { flex-wrap: wrap; line-height: 1.15; }
  .head .label { z-index: 3; }
  .head .track .hour:first-child { transform: none; } /* the first hour starts at the line, not under the names */
  .track { position: relative; height: 34px; border-bottom: 1px solid var(--line-soft); cursor: copy; }
  .grid { position: absolute; top: 0; bottom: 0; border-left: 1px solid var(--line-soft); pointer-events: none; }
  .bar.fresh { outline: 3px solid var(--accent, #f5b301); outline-offset: 1px; animation: freshpulse 1.2s ease-in-out 3; }
  @keyframes freshpulse { 50% { outline-color: transparent; } }
  @media (prefers-reduced-motion: reduce) { .bar.fresh { animation: none; } }
  .trialbar.dpabar { background: #fde8e4; border: 1px solid #f3b4a8; }
  .freshnote { margin: 8px 0 0; padding: 8px 14px; border-radius: 10px; background: #fff6d6; font-size: 0.9rem; display: flex; gap: 12px; align-items: center; }
  .bar { position: absolute; top: 3px; bottom: 3px; border-radius: 6px; padding: 0 6px; font-size: 0.75rem; text-align: left; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; min-height: 0; border: 0; color: #fff; background: var(--primary); cursor: pointer; }
  @media (pointer: fine) { .timeline.movable .bar.booking { touch-action: none; cursor: grab; } }
  /* phones: tabs scroll sideways, the date bar wraps, narrower names */
  @media (max-width: 640px) {
    .app { padding: 14px 14px 40px; }
    header { gap: 6px; }
    .signout { padding: 7px 9px; }
    h1 { font-size: 1.4rem; margin-right: 4px; flex: 1 1 100%; }
    .pagebar { margin: 16px 0 6px; gap: 8px; }
    .brand { font-size: 1.1rem; margin-right: 4px; }
    .grow { display: none; }
    .venuepick { flex: 1 1 0; min-width: 0; }
    .venuepick select { width: 100%; min-width: 0; }
    .tabs { order: 5; flex: 1 1 100%; overflow-x: auto; scrollbar-width: none; mask-image: linear-gradient(to right, #000 85%, transparent); }
    .tabs:has(button:last-child.active) { mask-image: none; }
    .tabs button { flex: 0 0 auto; white-space: nowrap; }
    .nav { order: 2; flex: 1 1 100%; flex-wrap: wrap; }
    .nav :global(.di) { flex: 1 0 150px; }
    .nav .txt { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); }
    .nav .ico { display: inline; }
    .nav button { padding: 7px 9px; }
    .nav :global(.di-input) { width: 100%; min-width: 0; }
    .actions { order: 3; margin-left: 0; }
    .lang, .who, .signout, .helplink { order: 4; }
    .who { display: none; }
    .lang { margin-left: auto; }
    .head, .row { grid-template-columns: 64px 1fr; min-width: 720px; }
    .timeline { padding: 6px 8px 10px; }
    .hint { display: block; margin: 4px 0 0; }
  }
  .bar.dragging { opacity: 0.35; cursor: grabbing; }
  /* coloured bars: white text with a dark outline, readable on any colour mix */
  .bar.colored { color: #fff; font-weight: 600; text-shadow: -1px -1px 0 rgba(0,0,0,0.55), 1px -1px 0 rgba(0,0,0,0.55), -1px 1px 0 rgba(0,0,0,0.55), 1px 1px 0 rgba(0,0,0,0.55), 0 0 3px rgba(0,0,0,0.5); }
  .files .history li { flex-direction: column; align-items: flex-start; gap: 1px; }
  .files .history li + li { margin-top: 6px; }
  .transfer { margin: 8px 0; padding: 8px 12px; border-radius: 8px; background: #fff4dc; color: #7a4b00; font-size: 0.9rem; }
  .transfer.overdue { background: #fdeceb; color: var(--bad); }
  .known { display: flex; flex-direction: column; gap: 3px; padding: 10px 12px; border-radius: 10px; background: var(--primary-soft); font-size: 0.85rem; color: var(--ink); }
  .known .kt { font-weight: 600; color: var(--primary-ink); }
  .known .warn { color: var(--bad); }
  .known .kn { font-style: italic; color: var(--muted); white-space: pre-line; }
  .ghost { position: absolute; top: 3px; bottom: 3px; border: 2px dashed var(--primary-ink); border-radius: 6px; background: rgba(91, 61, 245, 0.15); font-size: 0.75rem; padding: 0 6px; color: var(--primary-ink); pointer-events: none; display: flex; align-items: center; }
  .bar.pending_payment { background: #f0a020; }
  /* nobody came: faded, struck through */
  .bar.no_show { background: repeating-linear-gradient(45deg, var(--bad), var(--bad) 6px, #d84848 6px, #d84848 12px); opacity: 0.7; text-decoration: line-through; }
  .stages { display: flex; flex-wrap: wrap; gap: 6px; margin: 10px 0; }
  .stages button.on { background: var(--bad); border-color: var(--bad); color: #fff; }
  .bar.requested { background: #8a7cf8; border: 2px dashed var(--primary-ink); }
  .bar.block { background: repeating-linear-gradient(45deg, var(--muted), var(--muted) 6px, var(--muted) 6px, var(--muted) 12px); }
  .panel { position: fixed; top: 0; right: 0; bottom: 0; width: min(380px, 100vw); box-sizing: border-box; z-index: 10; background: #fff; box-shadow: -8px 0 24px rgba(0,0,0,0.12); padding: 20px; overflow-y: auto; }
  .panel form { display: flex; flex-direction: column; gap: 10px; }
  .two { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 8px; }
  .two :global(select), .two :global(input) { width: 100%; min-width: 0; box-sizing: border-box; }
  .buttons { display: flex; justify-content: space-between; gap: 8px; margin-top: 8px; flex-wrap: wrap; }
  fieldset { border: 1px solid var(--line); border-radius: 8px; }
  .checks { display: grid; grid-template-columns: 1fr 1fr; gap: 2px 8px; max-height: 220px; overflow-y: auto; }
  .panel .check { flex-direction: row; align-items: center; gap: 6px; color: var(--ink); }
  .conflicts { background: #fff4e5; border-radius: 8px; padding: 8px 10px; font-size: 0.85rem; }
  .conflicts ul { margin: 4px 0 8px; padding-left: 18px; }
  dl { display: grid; grid-template-columns: 100px 1fr; gap: 6px; font-size: 0.9rem; }
  dt { color: var(--muted); }
  dd { margin: 0; }
  .line { display: flex; justify-content: space-between; gap: 10px; font-variant-numeric: tabular-nums; }
  .pill { display: inline-block; padding: 2px 10px; border-radius: 999px; background: #eeebfe; color: var(--primary-ink); font-size: 0.8rem; }
  .pill.pending_payment { background: #fff0d6; color: #8a5a00; }
  .pill.dep::before { content: ''; display: inline-block; width: 7px; height: 7px; border-radius: 50%; background: currentColor; margin-right: 6px; vertical-align: 1px; }
  .pill.dep.paid { background: #e3f4e8; color: #1d6b35; }
  .pill.dep.open, .pill.dep.refund { background: #fff0d6; color: #8a5a00; }
  .pill.dep.late { background: #fde4e1; color: #a3261b; }
  .occ { margin: 0; padding-left: 18px; font-size: 0.85rem; max-height: 240px; overflow-y: auto; font-variant-numeric: tabular-nums; }
  .occ li.bad { color: var(--bad); }
  .lbl { display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; }
  .files { margin-top: 10px; border-top: 1px solid var(--line-soft); padding-top: 8px; }
  .files h3 { font-size: 0.85rem; margin: 0 0 4px; }
  .files ul { list-style: none; margin: 0 0 6px; padding: 0; font-size: 0.85rem; }
  .files li { display: flex; gap: 8px; align-items: center; padding: 2px 0; }
  .linkish { background: none; border: 0; padding: 0; color: var(--primary-ink); cursor: pointer; font: inherit; text-align: left; overflow-wrap: anywhere; }
  .linkish.danger { color: var(--bad); margin-left: auto; }
  .upload { display: inline-flex; flex-direction: column; gap: 4px; font-size: 0.85rem; }
  .hint-text { margin: 0 0 6px; font-size: 0.8rem; color: var(--muted); }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); }
  .reason { max-width: 520px; margin: 48px auto; display: flex; flex-direction: column; gap: 12px; }
  .reason label { display: flex; flex-direction: column; gap: 4px; }
  .nbadge { display: inline-block; min-width: 18px; padding: 0 5px; margin-left: 6px; border-radius: 999px; background: var(--primary); color: #fff; font-size: 0.72rem; line-height: 18px; text-align: center; }
  .paywall-msgs { max-width: 760px; margin: 24px auto; }
  .testing { max-width: 560px; margin: 48px auto; display: flex; flex-direction: column; gap: 12px; }
  .testing .row { display: flex; gap: 10px; flex-wrap: wrap; }
  dd.ref { font-family: var(--mono); letter-spacing: 0.04em; user-select: all; }
  .linkish { align-self: flex-start; border: 0; background: none; padding: 0; color: var(--primary, #4f46e5); cursor: pointer; font: inherit; font-size: 0.9rem; }
  .discounts { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; margin: 6px 0 10px; font-size: 0.9rem; }
  .discounts .lbl { color: var(--muted, #666); }
  .dchip { display: inline-flex; align-items: center; gap: 4px; padding: 3px 4px 3px 10px; border-radius: 999px; background: #eef7ee; border: 1px solid #bfe0bf; color: #1f5a1f; font-variant-numeric: tabular-nums; }
  .dchip .x { border: 0; background: none; cursor: pointer; color: inherit; font-size: 1rem; line-height: 1; padding: 0 6px; }
</style>
