const locales = { en: 'en-GB', de: 'de-DE', fr: 'fr-FR' };
const loc = (lang) => locales[lang] || 'en-GB';

export function money(cents, lang) {
  return new Intl.NumberFormat(loc(lang), { style: 'currency', currency: 'EUR' }).format(cents / 100);
}

// Times are shown in the venue's time zone, whatever the visitor's is, and
// in the venue's format: 24-hour by default (Europe), 12-hour as an option.
// The same output in every browser locale: "16:30" or "4:30 PM".
export function time(iso, tz, lang, fmt = '24h') {
  const p = Object.fromEntries(new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: tz })
    .formatToParts(new Date(iso)).map((x) => [x.type, x.value]));
  const h = Number(p.hour) % 24;
  if (fmt === '12h') return `${h % 12 || 12}:${p.minute} ${h < 12 ? 'AM' : 'PM'}`;
  return `${String(h).padStart(2, '0')}:${p.minute}`;
}

export function day(iso, tz, lang) {
  return new Intl.DateTimeFormat(loc(lang), { weekday: 'short', day: 'numeric', month: 'short', timeZone: tz }).format(new Date(iso));
}

// Today's date (YYYY-MM-DD) in the venue's time zone.
export function today(tz, now = new Date()) {
  const p = Object.fromEntries(new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' })
    .formatToParts(now).map((x) => [x.type, x.value]));
  return `${p.year}-${p.month}-${p.day}`;
}

export function durationKey(min) {
  return min % 60 === 0 ? ['hours', { n: min / 60 }] : ['minutes', { n: min }];
}

// phoneOk: a phone number as people write it (the server checks the same):
// digits with spaces and ( ) - / . between them, a + only in front, 3 to 20 digits.
export function phoneOk(s) {
  const t = String(s || '').trim();
  if (t.length > 40 || !/^\+?[0-9 ()./-]+$/.test(t)) return false;
  const n = (t.match(/[0-9]/g) || []).length;
  return n >= 3 && n <= 20;
}
