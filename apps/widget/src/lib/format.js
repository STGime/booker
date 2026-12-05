const locales = { en: 'en-GB', de: 'de-DE' };
const loc = (lang) => locales[lang] || 'en-GB';

export function money(cents, lang) {
  return new Intl.NumberFormat(loc(lang), { style: 'currency', currency: 'EUR' }).format(cents / 100);
}

// Times are shown in the venue's time zone, whatever the visitor's is.
export function time(iso, tz, lang) {
  return new Intl.DateTimeFormat(loc(lang), { hour: '2-digit', minute: '2-digit', hour12: false, timeZone: tz }).format(new Date(iso));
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
