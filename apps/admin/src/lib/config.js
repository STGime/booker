import { locale } from './lang.js';
import { formatMinutes } from './time.js';
import { format as formatDate } from '../../../../packages/dateinput/date.js';

// Helpers for the venue settings screen (tested in test/config.test.js).

export function minToTime(m) {
  const x = ((m % 1440) + 1440) % 1440;
  return `${String(Math.floor(x / 60)).padStart(2, '0')}:${String(x % 60).padStart(2, '0')}`;
}

export function timeToMin(s) {
  const [h, m] = String(s || '0:0').split(':').map(Number);
  return (h || 0) * 60 + (m || 0);
}

// A closing time at or before the opening time is on the next day.
export function windowFromMinutes(from, to) {
  const f = ((from % 1440) + 1440) % 1440;
  let t = ((to % 1440) + 1440) % 1440;
  if (t <= f) t += 1440;
  return { from: f, to: t };
}

export function windowFromTimes(from, to) {
  return windowFromMinutes(timeToMin(from), timeToMin(to));
}

export function eurosToCents(s) {
  const n = Number(String(s ?? '').trim().replace(',', '.'));
  return Number.isFinite(n) ? Math.round(n * 100) : 0;
}

export function centsToEuros(c) {
  return ((c || 0) / 100).toFixed(2);
}

export function uniqueId(name, existing) {
  let base = String(name || '')
    .normalize('NFKD')
    .replace(/ß/g, 'ss')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 40) || 'item';
  const taken = new Set(existing);
  if (!taken.has(base)) return base;
  for (let i = 2; ; i++) if (!taken.has(`${base}-${i}`)) return `${base}-${i}`;
}

export function weekdayName(d, lang) {
  // 2026-01-04 is a Sunday (weekday 0).
  const date = new Date(Date.UTC(2026, 0, 4 + d, 12));
  return new Intl.DateTimeFormat(locale(lang), { weekday: 'long', timeZone: 'UTC' }).format(date);
}

const nameOf = (i18n, lang) => i18n?.[lang] || i18n?.en || Object.values(i18n || {})[0] || '';

// Turns a coded validation error from the API into a sentence with the
// venue's names instead of ids.
export function describeError(err, venue, lang, t) {
  if (!err) return '';
  const a = { ...(err.args || {}) };
  if (a.offer) a.offer = nameOf(venue.offers?.find((o) => o.id === a.offer)?.name, lang) || a.offer;
  if (a.type) a.type = nameOf(venue.resourceTypes?.find((x) => x.id === a.type)?.name, lang) || a.type;
  if (a.resource) {
    const r = venue.resources?.find((x) => x.id === a.resource);
    a.resource = r ? r.name || r.id : a.resource;
  }
  if (err.code === 'invalid_window') {
    const day = typeof a.day === 'number' ? weekdayName(a.day, lang) : a.day;
    a.where = t({ hours: 'hoursWhere', exception: 'specialWhere', blackout: 'pauseWhere' }[a.kind] || 'hoursWhere', { day });
    a.from = formatMinutes(a.from, venue.timeFormat);
    a.to = formatMinutes(a.to, venue.timeFormat);
  }
  if (err.code === 'email_kind' || err.code === 'email_template') {
    const k = t(`email_kind_${a.kind}`);
    if (k !== `email_kind_${a.kind}`) a.kind = k;
  }
  return t(`cfg_${err.code}`, a);
}

// Same content, whatever the key order (re-adding a removed key puts it
// last) and ignoring undefined fields.
function canonical(v) {
  if (Array.isArray(v)) return v.map(canonical);
  if (v && typeof v === 'object') {
    return Object.fromEntries(Object.keys(v).filter((k) => v[k] !== undefined).sort().map((k) => [k, canonical(v[k])]));
  }
  return v;
}

export function isDirty(a, b) {
  return JSON.stringify(canonical(a)) !== JSON.stringify(canonical(b));
}

export const DURATION_CHOICES = [15, 30, 45, 60, 90, 120, 150, 180, 240];
export const STEP_CHOICES = [5, 10, 15, 30, 60, 90, 120, 180, 240];
export const WEEK = [1, 2, 3, 4, 5, 6, 0];

// The label of a booking's status: a no-show or a declined request, else
// the status itself (stages from older versions show as their status).
export const shownStatus = (b) => (b.stage === 'no_show' || b.stage === 'declined' ? b.stage : b.status);

// Access levels at a venue, lowest first. The older names (owner, staff)
// still come from servers that have not been updated.
const roleNames = { view: 'view', book: 'book', admin: 'admin', owner: 'admin', staff: 'book' };
export const normRole = (r) => roleNames[r] || '';
export const roleLevel = (r) => ({ view: 1, book: 2, admin: 3 })[normRole(r)] || 0;

// The parts of a booking guests may change online unless the offer's policy
// fixes them.
export const CHANGE_PARTS = ['time', 'duration', 'guests'];

// setChangeable lets guests change a part online (on) or fixes it.
export function setChangeable(policy, part, on) {
  const fixed = (policy.fixed || []).filter((f) => f !== part);
  policy.fixed = on ? fixed : CHANGE_PARTS.filter((p) => p === part || fixed.includes(p));
}

// fillOffer gives an offer every field the settings editor shows (defaults
// for the ones an older config or a new offer leaves out) and returns it.
export function fillOffer(o) {
  o.requestOnly ??= false;
  o.leadTime ??= 0;
  o.price ??= {};
  o.price.perPerson ??= 0;
  o.price.perBooking ??= 0;
  o.price.perHour ??= false;
  o.price.perUnit ??= 0;
  o.price.deposit ??= 0;
  o.price.categories ??= [];
  o.addOns ??= [];
  o.policy ??= {};
  o.policy.changeUntil ??= 0;
  o.policy.cancelUntil ??= 0;
  o.policy.refundUntil ??= 0;
  o.policy.noRefund ??= false;
  o.policy.noChange ??= false;
  o.policy.noCancel ??= false;
  o.policy.fixed ??= [];
  for (const a of o.addOns) {
    a.perPerson ??= false;
    a.max ??= 0;
  }
  o.timePrices ??= [];
  for (const tp of o.timePrices) {
    tp.days ??= [];
    tp.from ??= 0;
    tp.to ??= 0;
    tp.dateFrom ??= '';
    tp.dateTo ??= '';
    tp.percent ??= 0;
    tp.perPerson ??= 0;
  }
  for (const rq of o.requirements) {
    rq.offset ??= 0;
    rq.duration ??= 0;
    rq.count ??= { fixed: 1 };
  }
  return o;
}

// Prices by time (engine.TimePrice): a new one is Monday to Thursday
// afternoons, 10 % off; the change is either percent or an amount per person.
// A new thing's name in every language, each from that language's texts
// (English where one is missing).
export function namesFor(key, messages) {
  return Object.fromEntries(Object.keys(messages).map((l) => [l, messages[l][key] || messages.en[key] || key]));
}
export function newTimePrice(names, ids) {
  return { id: uniqueId(names.en, ids), name: { ...names }, days: [1, 2, 3, 4], from: 14 * 60, to: 17 * 60, dateFrom: '', dateTo: '', percent: -10, perPerson: 0, off: true };
}
// One line on what a time price does, e.g. "Mo–Th · 14:00–17:00 · −10 %".
export function timePriceSummary(tp, lang, fmt, t) {
  const order = WEEK.filter((d) => tp.days.includes(d));
  const short = (d) => weekdayName(d, lang).slice(0, 2).replace(/^./, (c) => c.toUpperCase());
  let days = t('timePriceEveryDay');
  if (order.length && order.length < 7) {
    const runs = [];
    for (const d of order) {
      const last = runs.at(-1);
      if (last && WEEK.indexOf(d) === WEEK.indexOf(last.at(-1)) + 1) last.push(d); else runs.push([d]);
    }
    days = runs.flatMap((r) => (r.length >= 3 ? [`${short(r[0])}–${short(r.at(-1))}`] : r.map(short))).join(', ');
  }
  const time = tp.to ? `${formatMinutes(tp.from, fmt)}–${formatMinutes(tp.to, fmt)}` : t('timePriceFromTime', { time: formatMinutes(tp.from, fmt) });
  const sign = (n) => (n < 0 ? '−' : '+');
  const change = tp.percent
    ? `${sign(tp.percent)}${Math.abs(tp.percent)}\u00a0%`
    : t('timePricePerPersonAmount', { amount: sign(tp.perPerson) + new Intl.NumberFormat(locale(lang), { minimumFractionDigits: 2 }).format(Math.abs(tp.perPerson) / 100) });
  const parts = [days, time, change];
  if (tp.dateFrom || tp.dateTo) parts.push(t('timePriceDates', { from: tp.dateFrom ? formatDate(tp.dateFrom, lang) : '…', to: tp.dateTo ? formatDate(tp.dateTo, lang) : '…' }));
  return parts.join(' · ');
}
export const timePriceKind = (tp) => (tp.perPerson && !tp.percent ? 'perPerson' : 'percent');
export function setTimePriceKind(tp, kind) {
  if (kind === 'perPerson') { tp.percent = 0; tp.perPerson ||= -200; } else { tp.perPerson = 0; tp.percent ||= -10; }
}
export function toggleDay(tp, d) {
  tp.days = tp.days.includes(d) ? tp.days.filter((x) => x !== d) : [...tp.days, d].sort((a, b) => a - b);
}

// A CSV file for spreadsheets (Excel in Germany too): UTF-8 with BOM, ";"
// between cells, and cells that start like a formula (= + - @, tab, CR)
// prefixed with ' so a spreadsheet shows them as text.
export function toCSV(head, rows) {
  const cell = (v) => {
    let s = String(v ?? '');
    if (/^[=+\-@\t\r]/.test(s)) s = "'" + s;
    return `"${s.replace(/"/g, '""')}"`;
  };
  return '\ufeff' + [head, ...rows].map((r) => r.map(cell).join(';')).join('\r\n') + '\r\n';
}
