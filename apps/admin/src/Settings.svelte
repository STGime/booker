<script>
  import ProNote from './ProNote.svelte';
  import { locked } from './lib/plan.js';
  import { PRESETS, presetTheme, presetOf } from './lib/presets.js';
  import PictureInput from './PictureInput.svelte';
  import widgetEn from '../../widget/src/i18n/en.json';
  import widgetDe from '../../widget/src/i18n/de.json';
  import widgetFr from '../../widget/src/i18n/fr.json';
  import { locale, LANGS, langName, FRENCH } from './lib/lang.js';
  import { messages } from './lib/i18n.js';
  import OnlineSwitch from './OnlineSwitch.svelte';
  import { ApiError } from './lib/api.js';
  import TimeInput from './TimeInput.svelte';
  import EmbedGuide from './EmbedGuide.svelte';
  import BookingPage from './BookingPage.svelte';
  import DateInput from '../../../packages/dateinput/DateInput.svelte';
  import Widget from '../../widget/src/Widget.svelte';
  import Backups from './Backups.svelte';
  import BookingsExport from './BookingsExport.svelte';
  import CPImport from './CPImport.svelte';
  import Dpa from './Dpa.svelte';
  import Billing from './Billing.svelte';
  import MollieConnect from './MollieConnect.svelte';
  import { PALETTE } from './lib/colors.js';
  import ApiKeys from './ApiKeys.svelte';
  import Webhooks from './Webhooks.svelte';
  import Emails from './Emails.svelte';
  import { parseRoute, showRoute, onRouteBack, SETTINGS_TABS } from './lib/route.js';
  import brand from '../../../packages/brand/brand.json';
  import {
    windowFromMinutes, eurosToCents, centsToEuros, uniqueId, describeError,
    weekdayName, isDirty, fillOffer, setChangeable, CHANGE_PARTS, DURATION_CHOICES, STEP_CHOICES, WEEK,
    newTimePrice, timePriceKind, setTimePriceKind, toggleDay, timePriceSummary, namesFor,
  } from './lib/config.js';

  let { client, lang, t, onSaved = () => {}, api = '', venueId = '', plan = 'paid', trialEnds = null, demo = false, testing = false, onGuests = () => {}, features = null, onDpa = () => {} } = $props();

  let cfg = $state(null);
  let original = $state(null);
  let valid = $state(true);
  let cfgError = $state(null);
  let pending = $state(false);
  let message = $state('');
  let orphans = $state([]);
  let saving = $state(false);
  let loadError = $state('');
  let seq = 0;
  let timer;

  const name = (i18n) => i18n?.[lang] || i18n?.en || Object.values(i18n || {})[0] || '';
  const dirty = $derived(cfg && original && isDirty(cfg, original));
  const errorText = $derived(cfgError && cfg ? describeError(cfgError, cfg, lang, t) : '');
  const zones = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : ['Europe/Berlin'];

  // Fill in fields the API omits when empty, so binding a checkbox or select
  // doesn't count as an unsaved change.
  function normalize(c) {
    c.timeFormat ||= '24h';
    for (const ty of c.resourceTypes) ty.pool ??= false;
    c.assistantOff ??= false;
    c.contact ??= {};
    for (const k of ['street', 'zip', 'city', 'country', 'phone', 'email', 'website']) c.contact[k] ??= '';
    c.emails ??= {};
    c.emails.replyTo ??= '';
    c.emails.staffTo ??= [];
    c.emails.manageUrl ??= '';
    c.emails.look ??= {};
    c.emails.reminderHours ??= 0;
    c.emails.thankYouHours ??= 0;
    c.emails.reviewUrl ??= '';
    c.emails.summaryHour ??= 0;
    c.emails.templates ??= {};
    for (const o of c.offers) fillOffer(o);
  }

  async function load() {
    try {
      const c = await client.config();
      c.hours ||= {};
      c.exceptions ||= {};
      c.onlineBlackouts ||= {};
      c.theme ||= {};
      if (c.theme.mode !== 'dark') c.theme.mode = ''; // the select's value for light
      normalize(c);
      cfg = c;
      original = structuredClone($state.snapshot(c));
      message = '';
      orphans = [];
    } catch (e) {
      loadError = e.message;
    }
  }
  load();

  // ---- widget look ----
  // Own widget texts: the keys a venue may word itself (engine.WidgetTexts),
  // their length limit and the widget's default text shown as placeholder.
  const OWN_TEXTS = [['title', 60, 'title'], ['chooseOffer', 120, 'chooseOffer'], ['book', 40, 'book'], ['note', 300, ''], ['doneTitle', 80, 'confirmedTitle'], ['thanks', 300, '']];
  const widgetDefaults = { en: widgetEn, de: widgetDe, fr: widgetFr };
  let textLang = $state('');
  const ownLang = $derived(LANGS.includes(textLang) ? textLang : LANGS.includes(cfg?.defaultLang) ? cfg.defaultLang : 'en');
  function setOwnText(key, l, value) {
    const texts = { ...(cfg.theme.texts || {}) };
    const byLang = { ...(texts[key] || {}) };
    if (value.trim()) byLang[l] = value; else delete byLang[l];
    if (Object.keys(byLang).length) texts[key] = byLang; else delete texts[key];
    if (Object.keys(texts).length) cfg.theme.texts = texts; else delete cfg.theme.texts;
  }
  // the server's reasons in the admin's language
  const picErr = (e) => t(e?.status === 413 ? 'pictureTooLarge' : e?.status === 400 ? 'pictureNotUsable' : 'pictureFailed');
  // A preset replaces the whole look (nothing is saved until Save); the
  // venue's own texts stay.
  function applyPreset(id) {
    const th = presetTheme(id);
    if (th.mode !== 'dark') th.mode = ''; // the select's value for light
    if (cfg.theme.texts) th.texts = cfg.theme.texts;
    cfg.theme = th;
  }
  // Colours the venue can set; empty = the widget's default for the mode.
  const themeColors = [
    ['primary', '#5b3df5', '#ffd23f'], ['onPrimary', '#ffffff', '#121117'], ['background', '#ffffff', '#121117'],
    ['text', '#16151a', '#f2f1f6'], ['surface', '#f6f5f9', '#1c1b23'], ['line', '#e4e2ea', '#2b2934'],
  ];
  const cssVar = { primary: 'primary', onPrimary: 'on-primary', background: 'bg', text: 'fg', surface: 'surface', line: 'line' };
  const FONTS = {
    system: "system-ui, -apple-system, 'Segoe UI', sans-serif",
    inherit: 'inherit',
    serif: "Georgia, 'Times New Roman', serif",
    rounded: "ui-rounded, 'SF Pro Rounded', 'Nunito', system-ui, sans-serif",
    mono: "ui-monospace, 'SFMono-Regular', Menlo, monospace",
  };
  const dark = $derived(cfg?.theme?.mode === 'dark');
  // The preview gets the draft as CSS variables, which win over the saved
  // theme the widget loads: changes show at once, before saving.
  // Every variable is set (defaults for unset ones), so the saved theme the
  // widget loaded never shows through after "use default".
  const previewStyle = $derived.by(() => {
    const th = cfg?.theme || {};
    const out = themeColors.map(([k, light, darkDefault]) => `--w-${cssVar[k]}: ${th[k] || (dark ? darkDefault : light)}`);
    out.push(`--w-radius: ${Number.isInteger(th.radius) ? th.radius : 10}px`);
    out.push(`--w-font: ${FONTS[th.font] || FONTS.system}`);
    return out.join('; ');
  });
  // The preview is the real widget with real times, but read-only: it may
  // look up times and prices, never book.
  const previewFetch = (url, init = {}) => {
    const m = (init.method || 'GET').toUpperCase();
    // reading is allowed: prices and the free-text search
    const path = String(url).split('?')[0];
    // the free-text search answers only once it is saved as on
    if (m === 'POST' && /\/ask$/.test(path) && original?.assistantOff) return Promise.resolve(new Response(JSON.stringify({ error: 'preview', message: t('previewAskSave') }), { status: 409, headers: { 'Content-Type': 'application/json' } }));
    if (m === 'GET' || (m === 'POST' && /\/(quote|ask)$/.test(path))) return fetch(url, init);
    return Promise.resolve(new Response(JSON.stringify({ error: 'preview', message: t('previewNoBooking') }), { status: 403, headers: { 'Content-Type': 'application/json' } }));
  };
  const attr = (v) => String(v).replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;');
  let previewOffers = $state([]);
  let shownAs = $state(''); // '' full widget, 'button', 'floating'
  // (the closing script tag is split so the Svelte script block stays intact)
  const tag = (name) => `<${name}`;
  const embed = $derived(
    `${tag('script')} src="${attr(api.replace(/\/$/, ''))}/widget.js" defer></${'script'}>\n` +
      `${tag(brand.widgetTag)} api="${attr(api)}" venue="${attr(venueId)}"${previewOffers.length ? ` offers="${attr(previewOffers.join(','))}"` : ''}${shownAs ? ` mode="${shownAs}"` : ''}></${brand.widgetTag}>`,
  );

  // What goes to the API: combination groups still being picked (under 2
  // tables) are left out, without touching the form.
  function outgoing(c) {
    const out = JSON.parse(JSON.stringify(c));
    for (const ty of out.resourceTypes || []) {
      if (!ty.combos) continue;
      ty.combos = ty.combos.filter((g) => g.length >= 2);
      if (!ty.combos.length) delete ty.combos;
    }
    return out;
  }

  // Live validation through the API (same rules as saving), debounced.
  $effect(() => {
    if (!cfg) return;
    const snapshot = JSON.stringify(outgoing(cfg));
    clearTimeout(timer);
    pending = true;
    const my = ++seq;
    timer = setTimeout(async () => {
      try {
        const r = await client.validate(JSON.parse(snapshot));
        if (my === seq) { valid = r.valid; cfgError = r.error || null; }
      } catch {
        if (my === seq) { valid = false; cfgError = null; }
      } finally {
        if (my === seq) pending = false;
      }
    }, 350);
    return () => clearTimeout(timer);
  });

  async function save(force = false) {
    saving = true;
    message = '';
    try {
      await client.saveConfig(outgoing($state.snapshot(cfg)), force);
      original = structuredClone($state.snapshot(cfg));
      orphans = [];
      message = 'saved';
      onSaved();
    } catch (e) {
      if (e instanceof ApiError && e.code === 'config_conflict') orphans = e.details.orphans || [];
      else if (e instanceof ApiError && e.code === 'invalid_config') { valid = false; cfgError = e.details; }
      else message = e.message;
    } finally {
      saving = false;
    }
  }

  function reset() {
    cfg = structuredClone($state.snapshot(original));
    orphans = [];
    message = '';
  }

  // ---- opening hours / special days / pauses ----
  function windowsOf(map, key) {
    return map[key] || [];
  }
  function setWindow(map, key, i, from, to) {
    const ws = [...windowsOf(map, key)];
    ws[i] = windowFromMinutes(from, to);
    map[key] = ws;
  }
  const fmt = $derived(cfg?.timeFormat === '12h' ? '12h' : '24h');
  function addWindow(map, key) {
    const ws = windowsOf(map, key);
    const last = ws[ws.length - 1];
    map[key] = [...ws, last ? { from: Math.min(last.to + 60, 1380), to: Math.min(last.to + 120, 1440) } : { from: 600, to: 1320 }];
  }
  function removeWindow(map, key, i) {
    map[key] = windowsOf(map, key).filter((_, j) => j !== i);
  }
  function toggleClosed(key, closed) {
    if (closed) cfg.hours[key] = [];
    else cfg.hours[key] = [{ from: 600, to: 1320 }];
  }
  let newDay = $state('');
  function addSpecialDay() {
    if (!newDay || cfg.exceptions[newDay]) return;
    cfg.exceptions[newDay] = [];
    newDay = '';
  }
  const specialDays = $derived(cfg ? Object.keys(cfg.exceptions).sort() : []);

  // ---- resources ----
  const typeInUse = (id) => cfg.offers.some((o) => o.requirements.some((r) => r.typeId === id));
  // Sub-tabs; the save bar below covers all of them.
  // The sub-tab is in the address (#settings/offers), so a reload stays on it.
  // trying the app: no backups and API keys (they belong to real venues)
  const TABS = $derived(demo ? SETTINGS_TABS.filter((x) => x !== 'backups' && x !== 'api' && x !== 'import' && x !== 'billing' && x !== 'privacy') : testing ? SETTINGS_TABS.filter((x) => x !== 'billing') : SETTINGS_TABS);
  let sub = $state(parseRoute(location.hash).sub || (() => {
    try { const x = sessionStorage.getItem('admin.settingsTab'); return SETTINGS_TABS.includes(x) ? x : 'general'; } catch { return 'general'; }
  })());
  // plan limits: where to change the plan (no billing in the testing phase)
  const upgrade = $derived(testing || demo ? null : () => pick('billing'));

  function pick(x) {
    sub = x;
    try { sessionStorage.setItem('admin.settingsTab', x); } catch {}
  }
  $effect(() => { if (!TABS.includes(sub)) sub = 'general'; });
  $effect(() => showRoute({ tab: 'settings', sub }));
  $effect(() => onRouteBack((r) => { if (r.tab === 'settings' && r.sub) sub = r.sub; }));
  const tabLabel = (x) => t({ general: 'general', resources: 'resources', offers: 'offers', fields: 'fieldsTab', widget: 'widgetTab', emails: 'emailsTab', backups: 'backups', import: 'importTab', billing: 'billingTab', privacy: 'dpaTab', api: 'apiTab' }[x]);
  const count = (x) => (x === 'resources' ? cfg?.resourceTypes?.length : x === 'offers' ? cfg?.offers?.length : x === 'fields' ? cfg?.fields?.length || null : null);

  function addType() {
    const id = uniqueId(t('newType'), cfg.resourceTypes.map((x) => x.id));
    cfg.resourceTypes.push({ id, name: { en: t('newType'), de: t('newType'), fr: t('newType') }, rule: { startEvery: 60, unit: 60 }, pool: false });
  }
  function removeType(id) {
    cfg.resourceTypes = cfg.resourceTypes.filter((x) => x.id !== id);
    cfg.resources = cfg.resources.filter((r) => r.typeId !== id);
  }
  // the venue's own fields on bookings and guests
  const FIELD_TYPES = ['text', 'number', 'date', 'choice', 'check'];
  function addField(forWhat) {
    cfg.fields ??= [];
    const id = uniqueId(t('newField'), cfg.fields.map((f) => f.id)).replace(/[^a-z0-9_-]/g, '-');
    cfg.fields.push({ id, for: forWhat, type: 'text', name: { en: t('newField'), de: t('newField'), fr: t('newField') } });
  }
  function setFieldType(f, type) {
    f.type = type;
    if (type === 'choice') f.options = f.options?.length ? f.options : [{ id: 'a', name: { en: '', de: '', fr: '' } }];
    else delete f.options;
  }
  function addOption(f) {
    f.options.push({ id: uniqueId('option', f.options.map((o) => o.id)), name: { en: '', de: '', fr: '' } });
  }
  function removeField(id) {
    cfg.fields = cfg.fields.filter((f) => f.id !== id);
    if (!cfg.fields.length) delete cfg.fields;
  }
  function addResource(type) {
    const mine = cfg.resources.filter((r) => r.typeId === type.id);
    // the lowest number no unit of this type is called yet
    let nextNo = 1;
    while (mine.some((r) => r.name === String(nextNo))) nextNo++;
    const id = uniqueId(`${type.id}-${nextNo}`, cfg.resources.map((r) => r.id));
    cfg.resources.push({ id, typeId: type.id, name: type.pool ? name(type.name) : String(nextNo), capacity: type.pool ? 10 : 1, sort: Math.max(0, ...mine.map((r) => r.sort || 0)) + 1 });
  }
  function removeResource(id) {
    cfg.resources = cfg.resources.filter((r) => r.id !== id);
    for (const ty of cfg.resourceTypes) if (ty.combos) setCombos(ty, ty.combos.map((g) => g.filter((x) => x !== id)));
  }
  // ---- tables that can be pushed together ----
  // Empty groups are dropped on save (an empty list is no list).
  function setCombos(type, combos) {
    type.combos = combos.length ? combos : undefined;
  }
  function addCombo(type) {
    setCombos(type, [...(type.combos || []), []]);
  }
  function toggleCombo(type, i, id) {
    const g = type.combos[i];
    type.combos[i] = g.includes(id) ? g.filter((x) => x !== id) : [...g, id];
  }
  function removeCombo(type, i) {
    setCombos(type, type.combos.filter((_, j) => j !== i));
  }
  const MAX_COMBO = 12; // tables per group, as the API allows
  const comboSeats = (g) => g.reduce((a, id) => a + (cfg.resources.find((r) => r.id === id)?.seats || 0), 0);
  function setPool(type, pool) {
    type.pool = pool;
    if (pool) setCombos(type, []); // pools can't be pushed together
    for (const r of cfg.resources) if (r.typeId === type.id) r.capacity = pool ? Math.max(r.capacity, 10) : 1;
  }

  const hoursToMin = (v) => Math.max(0, Math.round(Number(String(v).replace(',', '.')) * 60) || 0);

  // ---- offers ----
  function addOffer() {
    const id = uniqueId(t('newOffer'), cfg.offers.map((o) => o.id));
    const type = cfg.resourceTypes[0];
    // filled like a loaded offer, so the editor finds every field it shows
    cfg.offers.push(fillOffer({
      id, name: { en: t('newOffer'), de: t('newOffer'), fr: t('newOffer') }, requirements: type ? [{ typeId: type.id, count: { fixed: 1 } }] : [],
      durations: [type?.rule.unit || 60], minGuests: 1, maxGuests: 6, price: { perPerson: 0, perBooking: 0 },
    }));
  }
  function removeOffer(id) {
    cfg.offers = cfg.offers.filter((o) => o.id !== id);
  }
  function toggleDuration(o, d) {
    o.durations = o.durations.includes(d) ? o.durations.filter((x) => x !== d) : [...o.durations, d].sort((a, b) => a - b);
  }
  // Resource types an offer can be priced per unit of: exclusive (non-pool)
  // types it books, e.g. "per lane".
  function unitTypes(o) {
    const ids = new Set(o.requirements.map((rq) => rq.typeId));
    return cfg.resourceTypes.filter((ty) => ids.has(ty.id) && !ty.pool);
  }
  function setUnitType(o, id) {
    if (id) o.price.unitType = id;
    else { delete o.price.unitType; o.price.perUnit = 0; }
  }

  function addCategory(o) {
    const id = uniqueId(t('newCategory'), o.price.categories.map((c) => c.id));
    o.price.categories.push({ id, name: namesFor('newCategory', messages), perPerson: o.price.perPerson || 0 });
  }
  function addAddOn(o) {
    const id = uniqueId(t('newAddOn'), o.addOns.map((a) => a.id));
    o.addOns.push({ id, name: namesFor('newAddOn', messages), price: 0, perPerson: false, max: 0 });
  }
  function addPart(o) {
    o.requirements.push({ typeId: cfg.resourceTypes[0].id, count: { fixed: 1 }, offset: 0, duration: 0 });
  }
  function setCountMode(rq, mode) {
    rq.count = mode === 'per' ? { perGuests: 6, max: 0 } : mode === 'seats' ? { bySeats: true } : { fixed: 1 };
  }
  // A pool type has no count; by capacity needs a capacity on each unit
  // (stored as seats). Start the new type plain.
  function setPartType(rq, typeId) {
    rq.typeId = typeId;
    if (isPool(typeId) || rq.count.bySeats) rq.count = { fixed: 1 };
    rq.alternatives = (rq.alternatives || []).filter((id) => altTypes(rq).some((x) => x.id === id));
    if (!rq.alternatives.length) delete rq.alternatives;
  }
  // Types that can stand in for a part's type (terrace for tables inside):
  // same kind, start grid and unit. Guests may choose between them.
  const altTypes = (rq) => {
    const main = cfg.resourceTypes.find((x) => x.id === rq.typeId);
    if (!main) return [];
    return cfg.resourceTypes.filter((x) => x.id !== main.id && !!x.pool === !!main.pool && x.rule.startEvery === main.rule.startEvery && x.rule.unit === main.rule.unit);
  };
  function toggleAlt(rq, id) {
    const alts = rq.alternatives || [];
    rq.alternatives = alts.includes(id) ? alts.filter((x) => x !== id) : [...alts, id];
    if (!rq.alternatives.length) delete rq.alternatives;
  }
  // Types an offer takes by capacity (or that have capacities set).
  const seatedType = (typeId) =>
    cfg.offers.some((o) => o.requirements.some((rq) => rq.typeId === typeId && rq.count.bySeats)) ||
    cfg.resources.some((r) => r.typeId === typeId && r.seats);
  // 0 or empty: no value, like the API sends it.
  // the line about the venue for guests; empty languages are left out
  // the bank account for deposits paid by transfer
  const hasAccount = $derived(!!cfg?.transfer?.iban?.trim());
  function setTransfer(k, val) {
    const tr = { payWithinDays: 7, ...(cfg.transfer || {}), [k]: val };
    if (!tr.remindAfterDays) delete tr.remindAfterDays;
    if (!tr.onMissed) delete tr.onMissed;
    if (!tr.bic) delete tr.bic;
    if (!tr.bank) delete tr.bank;
    cfg.transfer = tr.holder?.trim() || tr.iban?.trim() ? tr : undefined;
    // no account, no transfer on offers
    if (!cfg.transfer?.iban?.trim()) for (const o of cfg.offers) delete o.price.transfer;
  }
  function setDeposit(o, cents) {
    o.price.deposit = cents;
    if (!cents) delete o.price.transfer; // transfer is only for deposits
  }
  function setDescription(l, text) {
    const d = { ...(cfg.description || {}) };
    if (text.trim()) d[l] = text; else delete d[l];
    cfg.description = Object.keys(d).length ? d : undefined;
  }
  // newsletter consent text per language; empty = the default text
  function setNewsletter(on) {
    cfg.newsletter = { ...(cfg.newsletter || {}), on };
    if (!on && !Object.keys(cfg.newsletter.text || {}).length) cfg.newsletter = undefined;
  }
  function setNewsletterText(l, text) {
    const d = { ...(cfg.newsletter?.text || {}) };
    if (text.trim()) d[l] = text; else delete d[l];
    cfg.newsletter = { ...(cfg.newsletter || {}), text: Object.keys(d).length ? d : undefined };
  }
  const posInt = (v) => {
    const n = Math.floor(Number(v));
    return n > 0 ? n : undefined;
  };
  const todayLocal = $derived(new Intl.DateTimeFormat('en-CA', { timeZone: cfg?.timeZone || undefined }).format(new Date()));
  const isPool = (typeId) => cfg.resourceTypes.find((x) => x.id === typeId)?.pool;
  const resName = (id) => {
    const r = cfg.resources.find((x) => x.id === id) || original?.resources.find((x) => x.id === id);
    if (!r) return id;
    const ty = (cfg.resourceTypes.find((x) => x.id === r.typeId) || original?.resourceTypes.find((x) => x.id === r.typeId));
    return ty ? `${name(ty.name)} ${r.name}` : r.name;
  };
</script>

{#if loadError}
  <p class="error">{loadError}</p>
{:else if !cfg}
  <p class="muted">{t('loading')}</p>
{:else}
  <div class="settings">
    <div class="subtabs" role="tablist" aria-label={t('tabSettings')}>
      {#each TABS as x}
        <button role="tab" id="st-{x}" aria-selected={sub === x} aria-controls="sp-{x}" class:active={sub === x} onclick={() => pick(x)}>
          {tabLabel(x)}{#if count(x) != null}<span class="count">{count(x)}</span>{/if}
        </button>
      {/each}
    </div>

    <div role="tabpanel" id="sp-{sub}" aria-labelledby="st-{sub}">
    {#if sub === 'general'}
    <header class="panelhead"><h2>{t('general')}</h2><p>{t('generalIntro')}</p></header>
    <section>
      <h3>{t('venueBasics')}</h3>
      <div class="grid3">
        <label>{t('venueName')} <input bind:value={cfg.name} /></label>
        <label>{t('timeZone')}
          <select bind:value={cfg.timeZone}>{#each zones as z}<option value={z}>{z}</option>{/each}</select>
        </label>
        <label>{t('defaultLang')}
          <select bind:value={cfg.defaultLang}>{#each LANGS as l}<option value={l}>{langName(l)}</option>{/each}</select>
        </label>
        <label>{t('timeFormat')}
          <select value={fmt} onchange={(e) => (cfg.timeFormat = e.currentTarget.value)}>
            <option value="24h">{t('time24')}</option>
            <option value="12h">{t('time12')}</option>
          </select>
        </label>
        <label title={t('maxGuestsAtOnceHint')}>{t('maxGuestsAtOnce')}
          <input type="number" min="0" placeholder="–" value={cfg.maxGuestsAtOnce || ''} oninput={(e) => (cfg.maxGuestsAtOnce = posInt(e.currentTarget.value))} />
        </label>
        <label>{t('industry')}
          <select value={cfg.industry || ''} onchange={(e) => (cfg.industry = e.currentTarget.value || undefined)}>
            <option value="">–</option>
            {#each ['bowling', 'party', 'restaurant', 'other'] as k}<option value={k}>{t(`kind_${k}`)}</option>{/each}
          </select>
        </label>
      </div>
      <p class="hint fieldnote">{t('maxGuestsAtOnceHint')}</p>
      <div class="grid2">
        {#each LANGS as l}
          <label>{t('descriptionIn', { lang: langName(l) })}
            <input maxlength="300" value={cfg.description?.[l] || ''} oninput={(e) => setDescription(l, e.currentTarget.value)} placeholder={t('descriptionHint')} />
          </label>
        {/each}
      </div>
    </section>
    <section>
      <h3>{t('venueContact')}</h3>
      <p class="hint">{t('venueContactHint')}</p>
      <div class="grid3">
        <label>{t('street')} <input autocomplete="street-address" bind:value={cfg.contact.street} /></label>
        <label>{t('zip')} <input autocomplete="postal-code" bind:value={cfg.contact.zip} /></label>
        <label>{t('city')} <input autocomplete="address-level2" bind:value={cfg.contact.city} /></label>
        <label>{t('country')} <input autocomplete="country-name" bind:value={cfg.contact.country} /></label>
        <label>{t('phone')} <input type="tel" bind:value={cfg.contact.phone} /></label>
        <label>{t('contactEmail')} <input type="email" bind:value={cfg.contact.email} /></label>
        <label>{t('website')} <input type="url" placeholder="https://…" bind:value={cfg.contact.website} /></label>
      </div>
    </section>
    <MollieConnect {client} {t} {lang} tz={cfg.timeZone} onUpgrade={upgrade} />
    <section aria-labelledby="transfer-h">
      <h3 id="transfer-h">{t('transferTitle')}</h3>
      <p class="hint">{t('transferIntro')}</p>
      <div class="grid3">
        <label>{t('transferHolder')} <input maxlength="70" autocomplete="off" value={cfg.transfer?.holder || ''} oninput={(e) => setTransfer('holder', e.currentTarget.value)} /></label>
        <label>{t('transferIban')} <input class="mono" maxlength="42" autocomplete="off" spellcheck="false" placeholder="DE.. .... .... .... .... .." value={cfg.transfer?.iban || ''} oninput={(e) => setTransfer('iban', e.currentTarget.value)} /></label>
        <label>{t('transferBic')} <input class="mono" maxlength="11" autocomplete="off" spellcheck="false" value={cfg.transfer?.bic || ''} oninput={(e) => setTransfer('bic', e.currentTarget.value.toUpperCase())} /></label>
        <label>{t('transferBank')} <input maxlength="70" value={cfg.transfer?.bank || ''} oninput={(e) => setTransfer('bank', e.currentTarget.value)} /></label>
        <label>{t('transferPayWithin')} <input type="number" min="1" max="60" disabled={!hasAccount} value={cfg.transfer?.payWithinDays || 7} oninput={(e) => setTransfer('payWithinDays', posInt(e.currentTarget.value) || 1)} /></label>
      </div>
      <div class="rules" class:off={!hasAccount}>
        <div class="remind">
          <label class="check"><input type="checkbox" disabled={!hasAccount} checked={!!cfg.transfer?.remindAfterDays}
            onchange={(e) => setTransfer('remindAfterDays', e.currentTarget.checked ? Math.max(1, Math.min(3, (cfg.transfer?.payWithinDays || 7) - 1)) : 0)} /> {t('transferRemind')}</label>
          {#if cfg.transfer?.remindAfterDays}
            <label class="inline">{t('transferRemindAfter')} <input type="number" class="num" min="1" max={(cfg.transfer?.payWithinDays || 7) - 1} value={cfg.transfer.remindAfterDays}
              oninput={(e) => setTransfer('remindAfterDays', posInt(e.currentTarget.value) || 1)} /></label>
          {/if}
        </div>
        <fieldset class="missed" disabled={!hasAccount}>
          <legend>{t('transferOnMissed')}</legend>
          <label class="check"><input type="radio" name="on-missed" checked={!cfg.transfer?.onMissed} onchange={() => setTransfer('onMissed', '')} /> {t('transferMissedNothing')}</label>
          <label class="check"><input type="radio" name="on-missed" checked={cfg.transfer?.onMissed === 'cancel'} onchange={() => setTransfer('onMissed', 'cancel')} /> {t('transferMissedCancel')}</label>
        </fieldset>
        <p class="hint">{t('transferRulesHint')}</p>
      </div>
    </section>

    {/if}
    {#if sub === 'widget'}
    <header class="panelhead"><h2>{t('widgetTab')}</h2><p>{t('widgetIntro')}</p></header>
    <BookingPage {t} {api} {venueId} bind:page={cfg.bookingPage} savedOn={!!original?.bookingPage?.on} contact={cfg.contact} logo={cfg.theme?.logo} manageUrl={cfg.emails?.manageUrl} onGeneral={() => (sub = 'general')} />
    <EmbedGuide {t} {lang} {embed} {api} offers={cfg.offers} bind:selected={previewOffers} bind:shownAs manageUrl={cfg.emails?.manageUrl} onEmails={() => (sub = 'emails')} />
    <section>
      <h3>{t('assistantTitle')}</h3>
      {#if locked(features, 'ai')}<ProNote {t} text={t('proAi')} onUpgrade={upgrade} />{/if}
      <label class="check"><input type="checkbox" checked={!cfg.assistantOff} onchange={(e) => (cfg.assistantOff = !e.currentTarget.checked)} /> {t('assistantOn')}</label>
      <p class="hint">{t('assistantHint')}</p>
      {#if !cfg.assistantOff}
        <label class="inline">{t('assistantMax')}
          <select value={cfg.assistantMax || 0} onchange={(e) => (cfg.assistantMax = +e.currentTarget.value)}>
            <option value={0}>{t('assistantMaxAll')}</option>
            {#each [1, 2, 3, 4, 5] as n}<option value={n}>{n}</option>{/each}
          </select>
        </label>
        <p class="hint">{t('assistantMaxHint')}</p>
      {/if}
    </section>
    <section>
      <h3>{t('newsletterTitle')}</h3>
      <label class="check"><input type="checkbox" checked={!!cfg.newsletter?.on} onchange={(e) => setNewsletter(e.currentTarget.checked)} /> {t('newsletterOn')}</label>
      <p class="hint">{t('newsletterHint')}</p>
      {#if cfg.newsletter?.on}
        <div class="grid2">
          {#each LANGS as l}
            <label>{t('newsletterTextIn', { lang: langName(l) })}
              <textarea rows="3" maxlength="500" value={cfg.newsletter?.text?.[l] || ''} oninput={(e) => setNewsletterText(l, e.currentTarget.value)} placeholder={t('newsletterTextHint')}></textarea>
            </label>
          {/each}
        </div>
      {/if}
    </section>
    <section>
      <h3>{t('widgetLook')}</h3>
      <p class="hint">{t('widgetLookHint')}</p>
      <div class="presets" role="group" aria-label={t('themePresets')}>
        <span class="plabel">{t('themePresets')}</span>
        {#each Object.keys(PRESETS) as id}
          {@const p = PRESETS[id]}
          <button type="button" class="preset" class:on={presetOf(cfg.theme) === id} aria-pressed={presetOf(cfg.theme) === id} onclick={() => applyPreset(id)}>
            <span class="sw" style:background={p.background || '#ffffff'} style:border-color={p.line || '#e4e2ea'} style:border-radius="{Math.min(p.radius ?? 10, 12)}px" aria-hidden="true">
              <b style:color={p.text || '#16151a'} style:font-family={p.font === 'serif' ? 'Georgia, serif' : p.font === 'rounded' ? "ui-rounded, 'Nunito', system-ui" : 'system-ui'}>Aa</b><i style:background={p.primary || '#5b3df5'}></i>
            </span>
            {t(`preset_${id}`)}
          </button>
        {/each}
        <p class="hint">{t('themePresetsHint')}</p>
      </div>
      <div class="look">
        <div class="look-controls">
          <label>{t('themeMode')}
            <select bind:value={cfg.theme.mode}>
              <option value="">{t('themeLight')}</option>
              <option value="dark">{t('themeDark')}</option>
            </select>
          </label>
          {#each themeColors as [k, light, darkDefault]}
            <div class="color">
              <label>{t(`themeColor_${k}`)}
                <input type="color" value={cfg.theme[k] || (dark ? darkDefault : light)} oninput={(e) => (cfg.theme[k] = e.currentTarget.value)} />
              </label>
              {#if cfg.theme[k]}<button class="link" aria-label={t('themeResetOne', { what: t(`themeColor_${k}`) })} onclick={() => delete cfg.theme[k]}>{t('themeReset')}</button>{:else}<span class="hint">{t('themeDefault')}</span>{/if}
            </div>
          {/each}
          <label>{t('themeRadius')} ({Number.isInteger(cfg.theme.radius) ? cfg.theme.radius : 10} px)
            <input type="range" min="0" max="24" step="1" value={Number.isInteger(cfg.theme.radius) ? cfg.theme.radius : 10} oninput={(e) => (cfg.theme.radius = Number(e.currentTarget.value))} />
          </label>
          {#if Number.isInteger(cfg.theme.radius)}<button class="link" onclick={() => delete cfg.theme.radius}>{t('themeResetOne', { what: t('themeRadius') })}</button>{/if}
          <PictureInput {client} {t} errText={picErr} kind="logo" label={t('widgetLogo')} hint={t('widgetLogoHint')}
            bind:value={() => cfg.theme.logo || '', (id) => { if (id) cfg.theme.logo = id; else delete cfg.theme.logo; }} />
          <fieldset class="owntexts">
            <legend>{t('ownTexts')}</legend>
            <p class="hint">{t('ownTextsHint')}</p>
            {#if LANGS.length > 1}
              <div class="langtabs" role="tablist">
                {#each LANGS as l}<button type="button" role="tab" class:on={ownLang === l} aria-selected={ownLang === l} onclick={() => (textLang = l)}>{langName(l)}</button>{/each}
              </div>
            {/if}
            {#each OWN_TEXTS as [key, max, wkey]}
              {@const val = cfg.theme.texts?.[key]?.[ownLang] || ''}
              <label>{t(`ownText_${key}`)}
                <small class="where">{t(`ownTextWhere_${key}`)}</small>
                {#if max > 100}
                  <textarea rows="2" maxlength={max} value={val} placeholder={wkey ? widgetDefaults[ownLang]?.[wkey] : t('ownTextEmpty')} oninput={(e) => setOwnText(key, ownLang, e.currentTarget.value)}></textarea>
                {:else}
                  <input maxlength={max} value={val} placeholder={wkey ? widgetDefaults[ownLang]?.[wkey] : ''} oninput={(e) => setOwnText(key, ownLang, e.currentTarget.value)} />
                {/if}
              </label>
            {/each}
          </fieldset>
          <label>{t('themeFont')}
            <select value={cfg.theme.font || 'system'} onchange={(e) => { if (e.currentTarget.value === 'system') delete cfg.theme.font; else cfg.theme.font = e.currentTarget.value; }}>
              {#each Object.keys(FONTS) as f}<option value={f}>{t(`themeFont_${f}`)}</option>{/each}
            </select>
          </label>
        </div>
        <div class="look-preview" style={previewStyle} role="region" aria-label={t('preview')}>
          <span class="label">{t('preview')}{#if dirty} · {t('previewUnsaved')}{/if}</span>
          {#if !cfg.assistantOff && original?.assistantOff && !locked(features, 'ai')}<small class="muted">{t('previewAskSave')}</small>{/if}
          <p class="hint">{t('previewNoBooking')}</p>
          {#key `${previewOffers.join(',')}|${lang}`}
            <Widget {api} venue={venueId} lang={ownLang} theme={cfg.theme.mode || 'light'} offers={previewOffers.join(',')} fetch={previewFetch}
              draft={{ texts: cfg.theme.texts || {}, logo: cfg.theme.logo || '', pictures: Object.fromEntries(cfg.offers.map((o) => [o.id, o.picture || ''])), assistantOn: !cfg.assistantOff && !locked(features, 'ai'), newsletterOff: !cfg.newsletter?.on }} />
          {/key}
        </div>
      </div>
    </section>

    {/if}
    {#if sub === 'general'}
    <section>
      <h3>{t('openingHours')}</h3>
      <p class="hint">{t('nextDayHint')}</p>
      {#each WEEK as d}
        {@const ws = windowsOf(cfg.hours, d)}
        <div class="dayrow">
          <span class="day">{weekdayName(d, lang)}</span>
          <label class="check"><input type="checkbox" checked={ws.length === 0} onchange={(e) => toggleClosed(d, e.currentTarget.checked)} /> {t('closedDay')}</label>
          <div class="windows">
            {#each ws as w, i}
              <span class="window">
                <TimeInput value={w.from} {fmt} label={t('start')} invalidText={t('invalidTime')} onchange={(v) => setWindow(cfg.hours, d, i, v, w.to)} />
                –
                <TimeInput value={w.to} {fmt} label={t('end')} invalidText={t('invalidTime')} onchange={(v) => setWindow(cfg.hours, d, i, w.from, v)} />
                {#if ws.length > 1}<button class="x" onclick={() => removeWindow(cfg.hours, d, i)} aria-label={t('remove')}>×</button>{/if}
              </span>
            {/each}
            {#if ws.length}<button class="link" onclick={() => addWindow(cfg.hours, d)}>+ {t('addWindow')}</button>{/if}
          </div>
        </div>
      {/each}
    </section>

    <section>
      <h3>{t('specialDays')}</h3>
      <p class="hint">{t('specialDaysHint')}</p>
      {#each specialDays as date (date)}
        {@const ws = cfg.exceptions[date]}
        <div class="dayrow">
          <span class="day">{new Intl.DateTimeFormat(locale(lang), { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${date}T12:00:00Z`))}</span>
          <label class="check"><input type="checkbox" checked={ws.length === 0} onchange={(e) => (cfg.exceptions[date] = e.currentTarget.checked ? [] : [{ from: 600, to: 1080 }])} /> {t('closedDay')}</label>
          <div class="windows">
            {#each ws as w, i}
              <span class="window">
                <TimeInput value={w.from} {fmt} label={t('start')} invalidText={t('invalidTime')} onchange={(v) => setWindow(cfg.exceptions, date, i, v, w.to)} />
                –
                <TimeInput value={w.to} {fmt} label={t('end')} invalidText={t('invalidTime')} onchange={(v) => setWindow(cfg.exceptions, date, i, w.from, v)} />
              </span>
            {/each}
          </div>
          <button class="x" onclick={() => { delete cfg.exceptions[date]; cfg.exceptions = { ...cfg.exceptions }; }} aria-label={t('remove')}>×</button>
        </div>
      {/each}
      <div class="add">
        <DateInput bind:value={newDay} label={t('date')} {lang} today={new Intl.DateTimeFormat('en-CA', { timeZone: cfg.timeZone || undefined }).format(new Date())} future labels={{ open: t('chooseDate'), prev: t('prevMonth'), next: t('nextMonth'), invalid: t('invalidDate') }} />
        <button onclick={addSpecialDay} disabled={!newDay}>{t('addSpecialDay')}</button>
      </div>
    </section>

    <section>
      <h3>{t('onlinePauses')}</h3>
      <p class="hint">{t('onlinePausesHint')}</p>
      {#each WEEK as d}
        {@const ws = windowsOf(cfg.onlineBlackouts, d)}
        <div class="dayrow pause">
          <span class="day">{weekdayName(d, lang)}</span>
          <div class="windows">
            {#each ws as w, i}
              <span class="window">
                <TimeInput value={w.from} {fmt} label={t('start')} invalidText={t('invalidTime')} onchange={(v) => setWindow(cfg.onlineBlackouts, d, i, v, w.to)} />
                –
                <TimeInput value={w.to} {fmt} label={t('end')} invalidText={t('invalidTime')} onchange={(v) => setWindow(cfg.onlineBlackouts, d, i, w.from, v)} />
                <button class="x" onclick={() => removeWindow(cfg.onlineBlackouts, d, i)} aria-label={t('remove')}>×</button>
              </span>
            {/each}
            <button class="link" onclick={() => addWindow(cfg.onlineBlackouts, d)}>+ {t('addWindow')}</button>
          </div>
        </div>
      {/each}
    </section>

    {/if}
    {#if sub === 'fields'}
    <header class="panelhead"><h2>{t('fieldsTab')}</h2><p>{t('fieldsIntro')}</p></header>
    {#each [['booking', 'fieldsBooking', 'fieldsBookingHint'], ['guest', 'fieldsGuest', 'fieldsGuestHint']] as [forWhat, title, hint]}
      <section>
        <h3 class="cardtitle">{t(title)}</h3>
        <p class="hint">{t(hint)}</p>
        {#each (cfg.fields || []).filter((f) => f.for === forWhat) as f (f.id)}
          <div class="card fieldcard">
            <div class="grid3">
              <label>{t('nameEn')} <input bind:value={f.name.en} maxlength="100" /></label>
              <label>{t('nameDe')} <input bind:value={f.name.de} maxlength="100" /></label>
              {#if FRENCH}<label>{t('nameFr')} <input bind:value={f.name.fr} maxlength="100" /></label>{:else}<span></span>{/if}
              <label>{t('fieldType')}
                <select value={f.type} onchange={(e) => setFieldType(f, e.currentTarget.value)}>
                  {#each FIELD_TYPES as ty}<option value={ty}>{t(`fieldType_${ty}`)}</option>{/each}
                </select>
              </label>
            </div>
            {#if f.type === 'choice'}
              <div class="options">
                <span class="label">{t('fieldOptions')}</span>
                {#each f.options as o, i (o.id)}
                  <span class="res">
                    <input class="short" bind:value={o.name.en} placeholder={t('nameEn')} aria-label={t('nameEn')} />
                    <input class="short" bind:value={o.name.de} placeholder={t('nameDe')} aria-label={t('nameDe')} />
                    {#if FRENCH}<input class="short" bind:value={o.name.fr} placeholder={t('nameFr')} aria-label={t('nameFr')} />{/if}
                    {#if f.options.length > 1}<button class="x" onclick={() => (f.options = f.options.filter((_, j) => j !== i))} aria-label={t('remove')}>×</button>{/if}
                  </span>
                {/each}
                {#if f.options.length < 20}<button class="link" onclick={() => addOption(f)}>+ {t('addOption')}</button>{/if}
              </div>
            {/if}
            <div class="cardfoot fieldfoot">
              {#if forWhat === 'booking'}
                <label class="check"><input type="checkbox" checked={!!f.online} onchange={(e) => { f.online = e.currentTarget.checked || undefined; if (!f.online) delete f.required; }} /> {t('fieldOnline')}</label>
                {#if f.online}<label class="check"><input type="checkbox" checked={!!f.required} onchange={(e) => (f.required = e.currentTarget.checked || undefined)} /> {t('fieldRequired')}</label>{/if}
              {/if}
              <span class="grow"></span>
              <button class="link danger" onclick={() => removeField(f.id)}>{t('removeField')}</button>
            </div>
          </div>
        {/each}
        {#if (cfg.fields || []).length < 30}<button onclick={() => addField(forWhat)}>+ {t('addField')}</button>{/if}
      </section>
    {/each}
    {/if}

    {#if sub === 'resources'}
    <header class="panelhead"><h2>{t('resources')}</h2><p>{t('resourcesIntro')}</p></header>
    <section>
      {#each cfg.resourceTypes as type (type.id)}
        <div class="card">
          <h3 class="cardtitle">{#if type.color}<span class="dot" style:background={type.color} aria-hidden="true"></span>{/if}{name(type.name) || t('newType')}
            <span class="meta">{type.pool ? t('poolSummary', { n: cfg.resources.filter((r) => r.typeId === type.id).reduce((a, r) => a + (+r.capacity || 0), 0) }) : (cfg.resources.filter((r) => r.typeId === type.id).length === 1 ? t('unitsSummaryOne') : t('unitsSummary', { n: cfg.resources.filter((r) => r.typeId === type.id).length }))} · {t('everyMinutes', { n: type.rule.startEvery })}</span>
            <OnlineSwitch on={!type.onlineOff} label={t('onlineBookable')} onLabel={t('onlineOn')} offLabel={t('onlineOffLabel')}
              onchange={(on) => (type.onlineOff = on ? undefined : { until: '', note: '' })} />
          </h3>
          <div class="grid3">
            <label>{t('nameEn')} <input bind:value={type.name.en} /></label>
            <label>{t('nameDe')} <input bind:value={type.name.de} /></label>
            {#if FRENCH}<label>{t('nameFr')} <input bind:value={type.name.fr} /></label>{:else}<span></span>{/if}
            <label class="check pool"><input type="checkbox" checked={type.pool} onchange={(e) => setPool(type, e.currentTarget.checked)} /> {t('pool')}</label>
            <label>{t('startEvery')}
              <select bind:value={type.rule.startEvery}>{#each STEP_CHOICES as m}<option value={m}>{t('minutes', { n: m })}</option>{/each}</select>
            </label>
            <label>{t('unit')}
              <select bind:value={type.rule.unit}>{#each STEP_CHOICES as m}<option value={m}>{t('minutes', { n: m })}</option>{/each}</select>
            </label>
          </div>
          <div class="colors" role="radiogroup" aria-label={t('typeColor')}>
            <span class="label">{t('typeColor')}</span>
            <div class="swatches">
              <button class="swatch none" role="radio" aria-checked={!type.color} title={t('typeColorNone')} aria-label={t('typeColorNone')} onclick={() => (type.color = undefined)}></button>
              {#each PALETTE as c}
                <button class="swatch" role="radio" aria-checked={type.color === c} style:background={c} title={c} aria-label={c} onclick={() => (type.color = c)}></button>
              {/each}
            </div>
            <p class="hint">{t('typeColorHint')}</p>
          </div>
          {#if type.onlineOff}
          <div class="online">
              <div class="until"><span class="label">{t('offUntil')}</span><DateInput bind:value={type.onlineOff.until} label={t('offUntil')} {lang} today={todayLocal} future labels={{ open: t('chooseDate'), prev: t('prevMonth'), next: t('nextMonth'), invalid: t('invalidDate') }} /></div>
              <label class="note">{t('offNote')} <input bind:value={type.onlineOff.note} maxlength="200" placeholder={t('offNotePlaceholder')} /></label>
              <p class="hint">{t('offHint')}</p>
          </div>
          {/if}
          <p class="hint">{type.pool ? t('capacityHint') : t('seatsFieldHint')}</p>
          <div class="chips">
            {#each cfg.resources.filter((r) => r.typeId === type.id) as r (r.id)}
              <span class="res">
                <input class="short" bind:value={r.name} aria-label={t('name')} />
                {#if type.pool}<input class="num" type="number" min="1" bind:value={r.capacity} aria-label={t('capacity')} title={t('capacity')} />
                {:else}<label class="seats"><input class="num" type="number" min="0" placeholder="–" value={r.seats || ''} oninput={(e) => (r.seats = posInt(e.currentTarget.value))} aria-label={t('seatsOf', { name: r.name })} title={t('seatsHint')} /> {t('seatsShort')}</label>{/if}
                <button class="tog on-off" class:off={r.onlineOff} aria-pressed={!r.onlineOff} title={r.onlineOff ? t('unitOffline') : t('unitOnline')} onclick={() => (r.onlineOff = r.onlineOff ? undefined : { until: '', note: '' })}>{r.onlineOff ? t('offline') : t('online')}</button>
                <button class="x" onclick={() => removeResource(r.id)} aria-label={t('remove')}>×</button>
              </span>
            {/each}
            <button class="link" onclick={() => addResource(type)}>+ {t('addResource', { type: name(type.name) })}</button>
          </div>
          {#if !type.pool && (seatedType(type.id) || type.combos?.length)}
            <div class="field combos">
              <span class="label">{t('combos')}</span>
              <p class="hint">{t('combosHint')}</p>
              {#each type.combos || [] as g, i}
                <div class="combo">
                  {#each cfg.resources.filter((r) => r.typeId === type.id) as r (r.id)}
                    <button class="tog" class:on={g.includes(r.id)} aria-pressed={g.includes(r.id)} disabled={!g.includes(r.id) && g.length >= MAX_COMBO} onclick={() => toggleCombo(type, i, r.id)}>{r.name || r.id}</button>
                  {/each}
                  <span class="muted">{g.length < 2 ? t('comboEmpty') : t('seatsTotal', { n: comboSeats(g) })}</span>
                  <button class="x" onclick={() => removeCombo(type, i)} aria-label={t('remove')}>×</button>
                </div>
              {/each}
              <button class="link" onclick={() => addCombo(type)}>{t('addCombo')}</button>
            </div>
          {/if}
          <div class="cardfoot">
            <button class="link danger" disabled={typeInUse(type.id)} title={typeInUse(type.id) ? t('typeInUse') : ''} onclick={() => removeType(type.id)}>{t('removeType')}</button>
          </div>
        </div>
      {/each}
      <button onclick={addType}>+ {t('addType')}</button>
    </section>

    {/if}
    {#if sub === 'offers'}
    <header class="panelhead"><h2>{t('offers')}</h2><p>{t('offersIntro')}</p></header>
    <section>
      {#each cfg.offers as o (o.id)}
        <div class="card">
          <h3 class="cardtitle">{name(o.name) || t('newOffer')}
            <span class="meta">{o.requirements.length > 1 ? t('packageOf', { n: o.requirements.length }) : t('singleOffer')} · {t('guestsRange', { min: o.minGuests, max: o.maxGuests })}</span>
            <OnlineSwitch on={!o.onlineOff} label={t('offerOnlineBookable')} onLabel={t('onlineOn')} offLabel={t('onlineOffLabel')}
              onchange={(on) => (o.onlineOff = on ? undefined : { until: '', note: '' })} />
          </h3>
          <PictureInput {client} {t} errText={picErr} label={t('offerPhoto')} hint={t('offerPhotoHint')}
            bind:value={() => o.picture || '', (id) => { if (id) o.picture = id; else delete o.picture; }} />
          <div class="grid3">
            <label>{t('nameEn')} <input bind:value={o.name.en} /></label>
            <label>{t('nameDe')} <input bind:value={o.name.de} /></label>
            {#if FRENCH}<label>{t('nameFr')} <input bind:value={o.name.fr} /></label>{:else}<span></span>{/if}
            <span></span>
            <label>{t('minGuests')} <input type="number" min="1" bind:value={o.minGuests} /></label>
            <label>{t('maxGuests')} <input type="number" min="1" bind:value={o.maxGuests} /></label>
            <label>{t('leadTime')} <input type="number" min="0" value={(o.leadTime || 0) / 60} onchange={(e) => (o.leadTime = Math.round(Number(e.currentTarget.value) * 60))} /></label>
            <label>{t('pricePerPerson')} <input inputmode="decimal" value={centsToEuros(o.price.perPerson)} onchange={(e) => (o.price.perPerson = eurosToCents(e.currentTarget.value))} /></label>
            <label>{t('pricePerBooking')} <input inputmode="decimal" value={centsToEuros(o.price.perBooking)} onchange={(e) => (o.price.perBooking = eurosToCents(e.currentTarget.value))} /></label>
            <label>{t('depositEur')} <input inputmode="decimal" value={centsToEuros(o.price.deposit)} onchange={(e) => setDeposit(o, eurosToCents(e.currentTarget.value))} /></label>
            <label>{t('price_per_unit')}
              <select value={o.price.unitType || ''} onchange={(e) => setUnitType(o, e.currentTarget.value)}>
                <option value="">{t('price_unit_none')}</option>
                {#each unitTypes(o) as ty}<option value={ty.id}>{name(ty.name)}</option>{/each}
              </select>
            </label>
            {#if o.price.unitType}
              <label>{t('price_unit_amount', { type: name(cfg.resourceTypes.find((ty) => ty.id === o.price.unitType)?.name) || o.price.unitType })} <input inputmode="decimal" value={centsToEuros(o.price.perUnit)} onchange={(e) => (o.price.perUnit = eurosToCents(e.currentTarget.value))} /></label>
            {/if}
          </div>
          <div class="flags">
            <label class="check"><input type="checkbox" bind:checked={o.price.perHour} /> {t('perHour')}</label>
            <label class="check"><input type="checkbox" bind:checked={o.requestOnly} /> {t('requestOnly')}</label>
            <label class="check" class:disabled={!hasAccount || !o.price.deposit} title={!hasAccount ? t('offerTransferNoAccount') : !o.price.deposit ? t('offerTransferNoDeposit') : null}>
              <input type="checkbox" disabled={!hasAccount || !o.price.deposit} checked={!!o.price.transfer && hasAccount && !!o.price.deposit}
                onchange={(e) => (o.price.transfer = e.currentTarget.checked || undefined)} /> {t('offerTransfer')}</label>
          </div>
          {#if o.onlineOff}
          <div class="online">
              <div class="until"><span class="label">{t('offUntil')}</span><DateInput bind:value={o.onlineOff.until} label={t('offUntil')} {lang} today={todayLocal} future labels={{ open: t('chooseDate'), prev: t('prevMonth'), next: t('nextMonth'), invalid: t('invalidDate') }} /></div>
              <label class="note">{t('offNote')} <input bind:value={o.onlineOff.note} maxlength="200" placeholder={t('offNotePlaceholder')} /></label>
              <p class="hint">{t('offerOffHint')}</p>
          </div>
          {/if}
          <div class="field">
            <span class="label">{t('guestCategories')}</span>
            {#if o.price.categories.length}<p class="hint">{t('categoryHint')}</p>{/if}
            {#each o.price.categories as cat, i (cat.id)}
              <div class="part">
                <label class="lname"><span class="tag" title={t('nameEn')}>EN</span><input class="mid" bind:value={cat.name.en} aria-label={t('nameEn')} placeholder={t('nameEn')} /></label>
                <label class="lname"><span class="tag" title={t('nameDe')}>DE</span><input class="mid" bind:value={cat.name.de} aria-label={t('nameDe')} placeholder={t('nameDe')} /></label>
                {#if FRENCH}<label class="lname"><span class="tag" title={t('nameFr')}>FR</span><input class="mid" bind:value={cat.name.fr} aria-label={t('nameFr')} placeholder={t('nameFr')} /></label>{/if}
                <label class="inline">{t('pricePerPerson')} <input class="num" inputmode="decimal" value={centsToEuros(cat.perPerson)} onchange={(e) => (cat.perPerson = eurosToCents(e.currentTarget.value))} /></label>
                <button class="x" onclick={() => (o.price.categories = o.price.categories.filter((_, j) => j !== i))} aria-label={t('remove')}>×</button>
              </div>
            {/each}
            <button class="link" onclick={() => addCategory(o)}>+ {t('addCategory')}</button>
          </div>
          <div class="field">
            <span class="label">{t('addOns')}</span>
            {#each o.addOns as a, i (a.id)}
              <div class="part">
                <label class="lname"><span class="tag" title={t('nameEn')}>EN</span><input class="mid" bind:value={a.name.en} aria-label={t('nameEn')} placeholder={t('nameEn')} /></label>
                <label class="lname"><span class="tag" title={t('nameDe')}>DE</span><input class="mid" bind:value={a.name.de} aria-label={t('nameDe')} placeholder={t('nameDe')} /></label>
                {#if FRENCH}<label class="lname"><span class="tag" title={t('nameFr')}>FR</span><input class="mid" bind:value={a.name.fr} aria-label={t('nameFr')} placeholder={t('nameFr')} /></label>{/if}
                <label class="inline">{t('addOnPrice')} <input class="num" inputmode="decimal" value={centsToEuros(a.price)} onchange={(e) => (a.price = eurosToCents(e.currentTarget.value))} /></label>
                <label class="check"><input type="checkbox" bind:checked={a.perPerson} /> {t('perPersonAddOn')}</label>
                {#if !a.perPerson}<label class="inline">{t('maxQty')} <input class="num" type="number" min="0" bind:value={a.max} /></label>{/if}
                <button class="x" onclick={() => (o.addOns = o.addOns.filter((_, j) => j !== i))} aria-label={t('remove')}>×</button>
              </div>
            {/each}
            <button class="link" onclick={() => addAddOn(o)}>+ {t('addAddOn')}</button>
          </div>
          <div class="field">
            <span class="label">{t('timePrices')}</span>
            <p class="hint">{t('timePricesHint')}</p>
            {#each o.timePrices as tp, i (tp.id)}
              <div class="part timeprice" class:off={tp.off}>
                <label class="check active"><input type="checkbox" checked={!tp.off} onchange={(e) => (tp.off = !e.currentTarget.checked || undefined)} /> {t('timePriceActive')}</label>
                <label class="lname"><span class="tag" title={t('nameEn')}>EN</span><input class="mid" bind:value={tp.name.en} aria-label={t('nameEn')} placeholder={t('nameEn')} /></label>
                <label class="lname"><span class="tag" title={t('nameDe')}>DE</span><input class="mid" bind:value={tp.name.de} aria-label={t('nameDe')} placeholder={t('nameDe')} /></label>
                {#if FRENCH}<label class="lname"><span class="tag" title={t('nameFr')}>FR</span><input class="mid" bind:value={tp.name.fr} aria-label={t('nameFr')} placeholder={t('nameFr')} /></label>{/if}
                <span class="days" role="group" aria-label={t('timePriceDays')}>
                  {#each WEEK as d}
                    <label class="check"><input type="checkbox" checked={tp.days.includes(d)} onchange={() => toggleDay(tp, d)} /> {weekdayName(d, lang).slice(0, 2)}</label>
                  {/each}
                </span>
                <span class="window">
                  {t('timePriceStarts')}
                  <TimeInput value={tp.from} {fmt} label={t('start')} invalidText={t('invalidTime')} onchange={(v) => { const w = windowFromMinutes(v, tp.to || v + 60); tp.from = w.from; tp.to = w.to; }} />
                  –
                  <TimeInput value={tp.to % 1440} {fmt} label={t('end')} invalidText={t('invalidTime')} onchange={(v) => { const w = windowFromMinutes(tp.from, v); tp.to = w.to; }} />
                </span>
                <span class="inline">
                  <select value={timePriceKind(tp)} onchange={(e) => setTimePriceKind(tp, e.currentTarget.value)} aria-label={t('timePriceKind')}>
                    <option value="percent">{t('timePricePercent')}</option>
                    <option value="perPerson">{t('timePricePerPerson')}</option>
                  </select>
                  {#if timePriceKind(tp) === 'percent'}
                    <input class="num" type="number" min="-100" max="200" step="1" bind:value={tp.percent} aria-label={t('timePricePercent')} />&nbsp;%
                  {:else}
                    <input class="num" inputmode="decimal" value={centsToEuros(tp.perPerson)} onchange={(e) => (tp.perPerson = eurosToCents(e.currentTarget.value))} aria-label={t('timePricePerPerson')} />
                  {/if}
                </span>
                <span class="dates">
                  <span class="label">{t('timePriceFrom')}</span><DateInput bind:value={tp.dateFrom} label={t('timePriceFrom')} {lang} today={todayLocal} labels={{ open: t('chooseDate'), prev: t('prevMonth'), next: t('nextMonth'), invalid: t('invalidDate') }} />
                  <span class="label">{t('timePriceTo')}</span><DateInput bind:value={tp.dateTo} label={t('timePriceTo')} {lang} today={todayLocal} labels={{ open: t('chooseDate'), prev: t('prevMonth'), next: t('nextMonth'), invalid: t('invalidDate') }} />
                </span>
                <button class="x" onclick={() => (o.timePrices = o.timePrices.filter((_, j) => j !== i))} aria-label={t('remove')}>×</button>
                <p class="summary" class:muted={tp.off}>{t(tp.off ? 'timePriceOffNote' : 'timePriceOn', { summary: timePriceSummary(tp, lang, fmt, t) })}</p>
              </div>
            {/each}
            <button class="link" onclick={() => o.timePrices.push(newTimePrice(namesFor('newTimePrice', messages), o.timePrices.map((x) => x.id)))}>+ {t('addTimePrice')}</button>
          </div>
          <div class="field">
            <span class="label">{t('policy')}</span>
            <p class="hint">{t('policyHint')}</p>
            <div class="part">
              <label class="check"><input type="checkbox" checked={!o.policy.noChange} onchange={(e) => (o.policy.noChange = !e.currentTarget.checked)} /> {t('guestsMayChange')}</label>
              {#if !o.policy.noChange}
                <label class="inline">{t('changeUntil')} <input class="num" type="number" min="0" step="1" value={o.policy.changeUntil / 60} onchange={(e) => (o.policy.changeUntil = hoursToMin(e.currentTarget.value))} /></label>
                <span class="inline">{t('guestsMayChangeWhat')}</span>
                {#each CHANGE_PARTS as part}
                  <label class="check"><input type="checkbox" checked={!o.policy.fixed.includes(part)} onchange={(e) => setChangeable(o.policy, part, e.currentTarget.checked)} /> {t(`changePart_${part}`)}</label>
                {/each}
              {/if}
            </div>
            <div class="part">
              <label class="check"><input type="checkbox" checked={!o.policy.noCancel} onchange={(e) => (o.policy.noCancel = !e.currentTarget.checked)} /> {t('guestsMayCancel')}</label>
              {#if !o.policy.noCancel}
                <label class="inline">{t('cancelUntil')} <input class="num" type="number" min="0" step="1" value={o.policy.cancelUntil / 60} onchange={(e) => (o.policy.cancelUntil = hoursToMin(e.currentTarget.value))} /></label>
                <label class="check"><input type="checkbox" bind:checked={o.policy.noRefund} /> {t('noRefund')}</label>
                {#if !o.policy.noRefund}<label class="inline">{t('refundUntil')} <input class="num" type="number" min="0" step="1" value={o.policy.refundUntil / 60} onchange={(e) => (o.policy.refundUntil = hoursToMin(e.currentTarget.value))} /></label>{/if}
              {/if}
            </div>
          </div>
          <div class="field">
            <span class="label">{t('durations')}</span>
            <div class="chips">
              {#each [...new Set([...DURATION_CHOICES, ...o.durations])].sort((a, b) => a - b) as d}
                <button class="chip" class:active={o.durations.includes(d)} onclick={() => toggleDuration(o, d)}>{t('minutes', { n: d })}</button>
              {/each}
            </div>
          </div>
          <div class="field">
            <span class="label">{t('parts')}</span>
            {#each o.requirements as rq, i}
              <div class="part">
                <select value={rq.typeId} onchange={(e) => setPartType(rq, e.currentTarget.value)} aria-label={t('resourceType')}>{#each cfg.resourceTypes as ty}<option value={ty.id}>{name(ty.name)}</option>{/each}</select>
                {#if !isPool(rq.typeId)}
                  <select value={rq.count.bySeats ? 'seats' : rq.count.perGuests ? 'per' : 'fixed'} onchange={(e) => setCountMode(rq, e.currentTarget.value)} title={rq.count.bySeats ? t('seatsHint') : undefined}>
                    <option value="fixed">{t('countFixed')}</option>
                    <option value="per">{t('countPerGuests')}</option>
                    <option value="seats">{t('countBySeats')}</option>
                  </select>
                  {#if rq.count.bySeats}
                  {:else if rq.count.perGuests}
                    <input class="num" type="number" min="1" bind:value={rq.count.perGuests} aria-label={t('countPerGuests')} />
                    <span class="muted">{t('maxCount')}</span>
                    <input class="num" type="number" min="0" bind:value={rq.count.max} aria-label={t('maxCount')} />
                  {:else}
                    <input class="num" type="number" min="1" bind:value={rq.count.fixed} aria-label={t('countFixed')} />
                  {/if}
                {/if}
                <label class="inline">{t('offset')} <input class="num" type="number" min="0" step="5" value={rq.offset || 0} onchange={(e) => (rq.offset = Number(e.currentTarget.value) || 0)} /></label>
                <label class="inline">{t('partDuration')} <input class="num wide" type="number" min="0" step="5" placeholder={t('partDurationHint')} value={rq.duration || ''} onchange={(e) => (rq.duration = Number(e.currentTarget.value) || 0)} /></label>
                <button class="x" onclick={() => (o.requirements = o.requirements.filter((_, j) => j !== i))} aria-label={t('remove')}>×</button>
              </div>
              {#if altTypes(rq).length}
                <div class="alts">
                  <span class="muted" title={t('altHint')}>{t('altLabel')}</span>
                  {#each altTypes(rq) as ty (ty.id)}
                    <button class="tog" class:on={rq.alternatives?.includes(ty.id)} aria-pressed={!!rq.alternatives?.includes(ty.id)} onclick={() => toggleAlt(rq, ty.id)}>{name(ty.name)}</button>
                  {/each}
                  {#if rq.alternatives?.length}<span class="hint">{t('altHint')}</span>{/if}
                </div>
              {/if}
            {/each}
            <button class="link" onclick={() => addPart(o)} disabled={!cfg.resourceTypes.length}>+ {t('addPart')}</button>
          </div>
          <div class="cardfoot"><button class="link danger" onclick={() => removeOffer(o.id)}>{t('removeOffer')}</button></div>
        </div>
      {/each}
      <button onclick={addOffer}>+ {t('addOffer')}</button>
    </section>

    {/if}
    {#if sub === 'emails'}
      {#key cfg}<Emails emails={cfg.emails} {client} {t} defaultLang={cfg.defaultLang} timeFormat={cfg.timeFormat} {plan} {trialEnds} theme={cfg.theme} bookingPageOn={!!original?.bookingPage?.on} />{/key}
    {/if}
    {#if sub === 'backups'}
    <Backups {client} {lang} {t} tz={cfg.timeZone} {fmt} venueName={original?.name || cfg.name} onRestored={() => { load(); onSaved(); }} />
    <BookingsExport {client} {lang} {t} today={todayLocal} />
    {/if}
    {#if sub === 'billing'}
    <Billing {client} {t} {lang} tz={cfg?.timeZone} />
    {/if}
    {#if sub === 'privacy'}
    <Dpa {client} {t} {lang} tz={cfg?.timeZone} onAccepted={onDpa} />
    {/if}
    {#if sub === 'import'}
    <CPImport {client} {t} {lang} {onGuests} onTab={pick} onImported={onSaved} />
    {/if}
    {#if sub === 'api'}
    <ApiKeys {client} {lang} {t} tz={cfg.timeZone} {fmt} venueId={cfg.id} locked={locked(features, 'api')} onUpgrade={upgrade} />
    <Webhooks {client} {lang} {t} tz={cfg.timeZone} {fmt} locked={locked(features, 'webhooks')} onUpgrade={upgrade} />
    {/if}
    </div>

    <div class="savebar" role="status">
      <span class="state">
        {#if pending}<span class="muted">{t('loading')}</span>
        {:else if valid}<span class="ok">✓ {t('valid')}</span>
        {:else}<span class="error">{errorText || t('error')}</span>{/if}
        {#if dirty}<span class="muted"> · {t('unsaved')}</span>{/if}
        {#if message}<span class="muted"> · {message === 'saved' ? t('saved') : message}</span>{/if}
      </span>
      {#if orphans.length}
        <div class="orphans" role="alert">
          {t('orphans')}
          {[...new Set(orphans.map((x) => resName(x.resource_id)))].join(', ')}
          <button class="danger" onclick={() => save(true)} disabled={saving}>{t('saveAnyway')}</button>
        </div>
      {/if}
      <span class="spacer"></span>
      <button onclick={reset} disabled={!dirty || saving}>{t('reset')}</button>
      <button class="primary" onclick={() => save(false)} disabled={!dirty || !valid || pending || saving}>{t('saveSettings')}</button>
    </div>
  </div>
{/if}

<style>
  .fieldcard .options { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-top: 14px; }
  .fieldcard .options .label { flex-basis: 100%; font-size: 0.85rem; color: var(--muted); }
  .fieldfoot { display: flex; gap: 18px; align-items: center; flex-wrap: wrap; }
  .fieldfoot .grow { flex: 1; }
  .alts { display: flex; flex-wrap: wrap; gap: 6px 8px; align-items: center; margin: -4px 0 10px 4px; font-size: 0.9rem; }
  .alts .hint { flex-basis: 100%; margin: 0; }
  .online { display: flex; flex-wrap: wrap; gap: 10px 18px; align-items: flex-end; margin: 14px 0 4px; padding: 12px 14px; border-radius: 10px; background: var(--paper-2, #f4f3f8); }
  .online .note { flex: 1 1 240px; }
  .online .hint { flex-basis: 100%; margin: 0 0 6px; }
  .online .until { display: flex; flex-direction: column; gap: 6px; font-size: 0.85rem; color: var(--muted); }
  .online > .check { align-self: center; }
  .check.disabled { color: var(--muted); cursor: help; }
  .mono { font-family: 'IBM Plex Mono', ui-monospace, monospace; letter-spacing: 0.02em; }
  .rules { margin-top: 14px; display: flex; flex-direction: column; gap: 12px; }
  .rules.off { opacity: 0.55; }
  .remind { display: flex; align-items: center; gap: 16px; flex-wrap: wrap; }
  .remind .inline { flex-direction: row; align-items: center; gap: 8px; color: var(--ink); font-size: 0.95rem; }
  .remind .num { width: 70px; }
  .missed { border: 0; padding: 0; margin: 0; display: flex; flex-direction: column; gap: 8px; }
  .missed legend { font-size: 0.85rem; color: var(--muted); margin-bottom: 6px; padding: 0; }
  .cardtitle .dot { display: inline-block; width: 12px; height: 12px; border-radius: 3px; margin-right: 8px; vertical-align: 1px; }
  .colors { margin: 14px 0 18px; padding-bottom: 14px; border-bottom: 1px solid var(--line-soft); }
  .colors > .label { display: block; font-size: 0.85rem; color: var(--muted); margin-bottom: 6px; }
  .swatches { display: flex; flex-wrap: wrap; gap: 8px; }
  .swatch { width: 30px; height: 30px; padding: 0; border-radius: 8px; border: 2px solid transparent; cursor: pointer; box-shadow: inset 0 0 0 1px rgba(0,0,0,0.08); }
  .swatch[aria-checked='true'] { border-color: var(--ink); box-shadow: inset 0 0 0 2px #fff; }
  .swatch.none { background: repeating-linear-gradient(135deg, #fff, #fff 5px, var(--line) 5px, var(--line) 7px); }
  .colors .hint { margin: 8px 0 0; font-size: 0.85rem; }
  .online + .hint { margin-top: 10px; }
  .grid3 + .hint { margin-top: 8px; }
  .on-off { font-size: 0.75rem; min-height: 28px; padding: 2px 8px; }
  .on-off.off { background: var(--paper-2); color: var(--bad); border-color: var(--bad); }
  .settings { padding-bottom: 110px; }
  section { background: var(--card); border: 1px solid var(--line); border-radius: 14px; padding: 26px 30px 28px; margin-top: 28px; }
  h2 { font-size: 1.05rem; margin: 0 0 10px; }
  h3 { font-size: 1.15rem; margin: 0 0 18px; }
  .subtabs { display: flex; gap: 4px; flex-wrap: wrap; border-bottom: 2px solid var(--line); margin-top: 6px; position: sticky; top: 0; background: var(--paper); z-index: 4; padding-top: 10px; }
  .subtabs button { background: none; border: 0; border-bottom: 3px solid transparent; border-radius: 0; margin-bottom: -2px; padding: 10px 14px; font-size: 0.95rem; color: var(--muted); cursor: pointer; display: inline-flex; gap: 6px; align-items: center; }
  .subtabs button:hover { color: var(--ink); }
  .subtabs button.active { color: var(--primary-ink); border-bottom-color: var(--primary); font-weight: 600; }
  @media (max-width: 640px) {
    .subtabs { flex-wrap: nowrap; overflow-x: auto; scrollbar-width: none; mask-image: linear-gradient(to right, #000 85%, transparent); }
    .subtabs button { flex: 0 0 auto; white-space: nowrap; padding: 10px 10px; }
  }
  .count { background: var(--primary-soft); color: var(--primary-ink); border-radius: 999px; font-size: 0.75rem; padding: 1px 7px; font-weight: 600; }
  .panelhead { margin: 40px 0 4px; }
  .panelhead h2 { font-size: 1.9rem; margin: 0 0 6px; }
  .panelhead p { margin: 0; color: var(--muted); max-width: 760px; font-size: 1.05rem; }
  .cardtitle { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; font-size: 1.15rem; margin: 0 0 16px; padding-bottom: 12px; border-bottom: 1px solid var(--line-soft); }
  .cardtitle .meta { font-size: 0.8rem; font-weight: 400; color: var(--muted); }
  .hint, .muted { color: var(--muted); font-size: 0.85rem; }
  .hint { margin: -8px 0 16px; }
  .label + .hint { margin: 3px 0 8px; }
  /* a hint under a checkbox: below it, lined up with the label text */
  .check + .hint { margin: 6px 0 16px 28px; font-size: 0.95rem; line-height: 1.5; max-width: 72ch; }
  .fieldnote { margin: 10px 0 0; max-width: 70ch; }  /* under a field label: no overlap */
  label { display: flex; flex-direction: column; gap: 6px; font-size: 0.85rem; color: var(--muted); }
  .check { flex-direction: row; align-items: center; gap: 10px; color: var(--ink); font-size: 0.95rem; line-height: 1.4; }
  .check input[type='checkbox'] { width: 18px; height: 18px; margin: 0; flex: none; }
  .inline { flex-direction: row; align-items: center; gap: 6px; }
  .grid3 input:not([type=checkbox]), .grid3 select { height: 42px; box-sizing: border-box; }
  .grid3 { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 18px 20px; align-items: end; }
  .grid2 { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 18px 20px; margin-top: 18px; }
  .grid2 label { display: flex; flex-direction: column; gap: 4px; }
  .dayrow { display: grid; grid-template-columns: 150px 130px 1fr auto; align-items: center; gap: 10px; padding: 10px 0; border-bottom: 1px solid var(--line-soft); }
  .dayrow.pause { grid-template-columns: 150px 1fr; }
  .day { font-weight: 600; font-size: 0.9rem; }
  .windows { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  .window { display: inline-flex; align-items: center; gap: 4px; }
  .add { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 10px; }
  .card { border: 1px solid var(--line); border-radius: 12px; padding: 18px 20px; margin-bottom: 16px; }
  .cardfoot { display: flex; justify-content: flex-end; margin-top: 6px; }
  .combos { margin-top: 12px; }
  .combo { display: flex; flex-wrap: wrap; gap: 4px; align-items: center; margin: 4px 0; }
  .tog { border: 1px solid var(--line); background: #fff; border-radius: 6px; padding: 3px 9px; min-height: 28px; font-size: 0.85rem; }
  .tog.on { background: var(--primary); border-color: var(--primary); color: #fff; }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; margin-top: 10px; }
  .res { display: inline-flex; align-items: center; gap: 4px; background: var(--paper); border-radius: 8px; padding: 4px 6px; }
  .res .seats { display: inline-flex; flex-direction: row; align-items: center; gap: 4px; font-size: 0.8rem; color: var(--muted); }
  .short { width: 110px; }
  .res input, .part input, .part select, .window input { min-height: 32px; padding: 4px 8px; font-size: 0.9rem; }
  .link { font-size: 0.88rem; white-space: nowrap; }
  .num { width: 70px; }
  .part .wide { width: 130px; }
  .part .mid { width: 170px; }
  .chip { border-radius: 999px; padding: 6px 12px; min-height: 32px; }
  .chip.active { background: var(--primary); border-color: var(--primary); color: #fff; }
  .flags { display: flex; gap: 18px; margin-top: 10px; }
  .field { margin-top: 12px; }
  .label { font-size: 0.82rem; color: var(--muted); }
  .part { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; padding: 6px 0; border-bottom: 1px dashed var(--line-soft); }
  .x { border: 0; background: none; font-size: 1.1rem; color: var(--muted); min-height: 28px; padding: 0 6px; }
  .link { border: 0; background: none; color: var(--primary); padding: 4px 6px; min-height: 28px; }
  .link.danger, .danger { color: var(--bad); }
  .link:disabled { color: #b5b2bf; }
  .savebar { position: fixed; left: 0; right: 0; bottom: 0; background: var(--card); border-top: 1px solid var(--line); padding: 12px max(20px, calc((100vw - var(--wrap)) / 2 + 32px)); display: flex; gap: 10px; align-items: center; flex-wrap: wrap; z-index: 5; }
  .spacer { flex: 1; }
  .ok { color: #1b7f3b; }
  .error { color: var(--bad); }
  .orphans { background: #fff4e5; border-radius: 8px; padding: 6px 10px; font-size: 0.85rem; display: flex; gap: 8px; align-items: center; }
  @media (max-width: 700px) { .dayrow { grid-template-columns: 1fr 1fr; } }
  @media (max-width: 400px) { .dayrow, .dayrow.pause { grid-template-columns: minmax(0, 1fr); } .dayrow > * { min-width: 0; } }
  .look { display: grid; grid-template-columns: minmax(260px, 340px) 1fr; gap: 20px; align-items: start; }
  .look-controls { display: flex; flex-direction: column; gap: 10px; }
  .color { display: grid; grid-template-columns: 1fr auto 8em; align-items: center; gap: 8px; }
  .color label { display: flex; align-items: center; justify-content: space-between; gap: 8px; grid-column: 1 / 3; }
  .color .hint, .color .link { justify-self: start; }
  .color input[type='color'] { width: 48px; height: 32px; padding: 0; border: 1px solid var(--line); border-radius: 6px; }
  .look-preview { position: sticky; top: 10px; }
  .embed pre { white-space: pre-wrap; word-break: break-all; background: var(--paper); border-radius: 8px; padding: 8px; font-size: 0.8rem; }
  @media (max-width: 900px) { .look { grid-template-columns: 1fr; } }
  .presets { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin: 4px 0 14px; }
  .presets .plabel { font-weight: 600; margin-right: 4px; }
  .presets .hint { flex-basis: 100%; margin: 0; }
  .preset { display: flex; flex-direction: column; align-items: center; gap: 4px; padding: 6px 8px; border: 1px solid var(--line); border-radius: 10px; background: var(--card); font: inherit; font-size: 0.8rem; cursor: pointer; color: var(--ink); }
  .preset.on { outline: 2px solid var(--primary); outline-offset: 1px; }
  .preset .sw { display: flex; align-items: center; justify-content: space-between; gap: 6px; width: 64px; height: 34px; padding: 0 7px; border: 1px solid; box-sizing: border-box; }
  .preset .sw b { font-size: 0.95rem; }
  .preset .sw i { width: 18px; height: 12px; border-radius: 4px; }
  .owntexts { border: 1px solid var(--line); border-radius: 10px; padding: 8px 12px 12px; margin: 10px 0; display: flex; flex-direction: column; gap: 8px; }
  .owntexts legend { font-weight: 600; padding: 0 4px; }
  .owntexts .hint { margin: 0; }
  .langtabs { display: flex; gap: 4px; }
  .langtabs button { border: 1px solid var(--line); background: var(--card); border-radius: 999px; padding: 3px 12px; font: inherit; font-size: 0.85rem; cursor: pointer; }
  .langtabs button.on { background: var(--primary-soft); border-color: var(--primary); color: var(--primary-ink); }
  .owntexts .where { font-size: 0.78rem; color: var(--muted); font-weight: 400; margin-top: -2px; }
  .timeprice { flex-wrap: wrap; row-gap: 8px; }
  .part .lname { display: inline-flex; flex-direction: row; align-items: center; gap: 5px; margin: 0; }
  .lname .tag { font-size: 0.72rem; font-weight: 600; letter-spacing: 0.03em; color: var(--muted); }
  .timeprice .active { font-weight: 600; }
  .timeprice.off input:not([type='checkbox']), .timeprice.off select { opacity: 0.6; }
  .timeprice .summary { flex-basis: 100%; margin: 0; font-size: 0.92em; color: var(--ok); }
  .timeprice .summary.muted { color: var(--muted); }
  .timeprice .days, .timeprice .dates { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; }
</style>
