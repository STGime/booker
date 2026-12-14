// Quick check: does a party fit at a time? (phone calls). The API answers;
// these helpers build the question and turn the answer into lines to show.
import { minuteOf, todayIn } from './timeline.js';

// The query for GET /check, or null while something is missing.
export function checkQuery(f, offers) {
  const o = offers.find((x) => x.id === f.offer);
  const g = Number(f.guests);
  if (!o || !Number.isInteger(g) || g < 1 || !/^\d{4}-\d\d-\d\d$/.test(f.date || '') || f.start == null || f.start < 0 || f.start >= 1440) return null;
  if (!o.durations.includes(Number(f.duration))) return null;
  const hh = String(Math.floor(f.start / 60)).padStart(2, '0');
  const mm = String(f.start % 60).padStart(2, '0');
  const q = { offer: o.id, guests: String(g), date: f.date, duration: String(Number(f.duration)), start: `${hh}:${mm}` };
  if (f.resources?.length) q.resources = f.resources.join(','); // chosen by hand in a new booking
  return q;
}

// needsGuests: everything is filled in but the number of people, the one
// field the quick check can't guess (the answer asks for it).
export function needsGuests(f, offers) {
  return !checkQuery(f, offers) && !!checkQuery({ ...f, guests: '1' }, offers);
}

// "Lane 3 + 4 · Table 2": the resources of a possible booking, by type in
// the venue's order. name(i18n) picks the language.
export function resourcesText(ids, venue, name) {
  const byType = new Map();
  for (const r of venue.resources || []) {
    if (!ids.includes(r.id)) continue;
    if (!byType.has(r.typeId)) byType.set(r.typeId, []);
    byType.get(r.typeId).push(r.name);
  }
  return (venue.resourceTypes || []).filter((t) => byType.has(t.id)).map((t) => `${name(t.name)} ${byType.get(t.id).join(' + ')}`).join(' · ');
}

// A slot of the answer as what the day plan needs to book it: the date and
// minute in the venue's time zone, the resources.
export function slotAt(s, tz) {
  const date = todayIn(tz, new Date(s.start));
  return { date, start: minuteOf(s.start, tz, date), end: minuteOf(s.end, tz, date), resources: s.resources || [], price: s.price };
}

// The headline when it doesn't fit: the venue is closed that day, the
// time has already gone by (earlier today), or it is taken.
export function missKey(res) {
  if (!res.open) return 'qcClosed';
  if (res.past) return 'qcPast';
  return 'qcNotAt';
}
