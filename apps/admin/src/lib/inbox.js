// Shared bits of the inbox views: when, in 24-hour time.
export function fmtWhen(iso, lang, tz = 'Europe/Berlin') {
  if (!iso) return '';
  return new Intl.DateTimeFormat(lang === 'de' ? 'de-DE' : 'en-GB', {
    day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: tz,
  }).format(new Date(iso));
}
