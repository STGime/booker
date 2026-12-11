// Dates as YYYY-MM-DD strings (the API's format), shown as dd.mm.yyyy (de)
// or dd/mm/yyyy (en, European) whatever the browser's locale. No time zones
// involved: these are calendar dates.

const SEP = { de: '.', en: '/', fr: '/' };

const pad = (n) => String(n).padStart(2, '0');

export function iso(y, m, d) {
  return `${String(y).padStart(4, '0')}-${pad(m)}-${pad(d)}`;
}

export function partsOf(v) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(v || '');
  return m ? { y: +m[1], m: +m[2], d: +m[3] } : null;
}

export function valid(y, m, d) {
  if (!(y >= 1000 && y <= 9999 && m >= 1 && m <= 12 && d >= 1)) return false;
  return d <= daysIn(y, m);
}

export function daysIn(y, m) {
  return new Date(Date.UTC(y, m, 0)).getUTCDate();
}

export function format(v, lang = 'en') {
  const p = partsOf(v);
  if (!p) return '';
  const s = SEP[lang] || SEP.en;
  return `${pad(p.d)}${s}${pad(p.m)}${s}${p.y}`;
}

// The placeholder shown in the field: "dd/mm/yyyy" / "TT.MM.JJJJ" / "jj/mm/aaaa".
export function pattern(lang = 'en') {
  return { de: 'TT.MM.JJJJ', fr: 'jj/mm/aaaa' }[lang] || 'dd/mm/yyyy';
}

// parse accepts "5.12.2026", "05/12/2026", "5-12-26", "2026-12-05" and
// "5.12." (the next such date from `today`). Returns YYYY-MM-DD or ''.
export function parse(text, today = '') {
  const t = String(text || '').trim();
  let m = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(t);
  if (m) return valid(+m[1], +m[2], +m[3]) ? iso(+m[1], +m[2], +m[3]) : '';
  m = /^(\d{1,2})[./-](\d{1,2})(?:[./-](\d{2}|\d{4})?)?$/.exec(t);
  if (!m) return '';
  const d = +m[1], mo = +m[2];
  let y;
  if (m[3]) y = m[3].length === 2 ? 2000 + +m[3] : +m[3];
  else {
    const tp = partsOf(today);
    if (!tp) return '';
    y = tp.y;
    if (valid(y, mo, d) && iso(y, mo, d) < today) y++; // "5.1." in December: next year
  }
  return valid(y, mo, d) ? iso(y, mo, d) : '';
}

export function addDays(v, n) {
  const p = partsOf(v);
  const dt = new Date(Date.UTC(p.y, p.m - 1, p.d + n));
  return iso(dt.getUTCFullYear(), dt.getUTCMonth() + 1, dt.getUTCDate());
}

export function addMonths(v, n) {
  const p = partsOf(v);
  const t = p.m - 1 + n;
  const y = p.y + Math.floor(t / 12);
  const m = ((t % 12) + 12) % 12 + 1;
  return iso(y, m, Math.min(p.d, daysIn(y, m)));
}

// The month grid (Monday first): 6 rows of 7 dates, with `inMonth`.
export function monthGrid(v) {
  const p = partsOf(v);
  const first = iso(p.y, p.m, 1);
  const dow = (new Date(Date.UTC(p.y, p.m - 1, 1)).getUTCDay() + 6) % 7; // Mon = 0
  const start = addDays(first, -dow);
  const out = [];
  for (let i = 0; i < 42; i++) {
    const d = addDays(start, i);
    out.push({ date: d, day: partsOf(d).d, inMonth: partsOf(d).m === p.m });
  }
  return out;
}

const loc = (lang) => ({ de: 'de-DE', fr: 'fr-FR' })[lang] || 'en-GB';

export function monthTitle(v, lang) {
  const p = partsOf(v);
  return new Intl.DateTimeFormat(loc(lang), { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(Date.UTC(p.y, p.m - 1, 1)));
}

// Short weekday names, Monday first.
export function weekdays(lang) {
  const f = new Intl.DateTimeFormat(loc(lang), { weekday: 'short', timeZone: 'UTC' });
  return Array.from({ length: 7 }, (_, i) => f.format(new Date(Date.UTC(2024, 0, 1 + i)))); // 1 Jan 2024 = Monday
}

export function longDate(v, lang) {
  const p = partsOf(v);
  return new Intl.DateTimeFormat(loc(lang), { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(Date.UTC(p.y, p.m - 1, p.d)));
}
