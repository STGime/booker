import { hourLabel } from './time.js';

// Pure helpers for the admin day timeline (tested in test/timeline.test.js).

function parts(iso, tz) {
  const p = Object.fromEntries(
    new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
      .formatToParts(new Date(iso)).map((x) => [x.type, x.value]),
  );
  return { date: `${p.year}-${p.month}-${p.day}`, min: Number(p.hour) * 60 + Number(p.minute) };
}

function addDays(date, n) {
  const d = new Date(`${date}T12:00:00Z`);
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
}

// Wall-clock minutes of an instant relative to midnight of `date` in the
// venue's time zone (next-day times count from 1440, previous day negative).
export function minuteOf(iso, tz, date) {
  const p = parts(iso, tz);
  if (p.date === date) return p.min;
  if (p.date === addDays(date, 1)) return p.min + 1440;
  if (p.date === addDays(date, -1)) return p.min - 1440;
  return p.date > date ? 2880 : -1440;
}

// ISO instant for a wall-clock minute of `date` in the venue time zone.
export function isoAt(date, minute, tz) {
  const day = addDays(date, Math.floor(minute / 1440));
  const m = ((minute % 1440) + 1440) % 1440;
  const hh = String(Math.floor(m / 60)).padStart(2, '0');
  const mm = String(m % 60).padStart(2, '0');
  // Find the offset of tz at that local time (two passes handle DST edges).
  let guess = new Date(`${day}T${hh}:${mm}:00Z`);
  for (let i = 0; i < 2; i++) {
    const p = parts(guess.toISOString(), tz);
    const diff = (minuteOf(guess.toISOString(), tz, day) - (Number(hh) * 60 + Number(mm)));
    if (diff === 0 && p.date === day) break;
    guess = new Date(guess.getTime() - diff * 60000);
  }
  return guess.toISOString();
}

export function weekday(date) {
  return new Date(`${date}T12:00:00Z`).getUTCDay();
}

// Visible range [from, to] in minutes: the opening windows of the day,
// rounded to full hours; 10–22 if the venue is closed that day.
export function range(venue, date) {
  const ws = venue.exceptions?.[date] ?? venue.hours?.[weekday(date)] ?? [];
  if (!ws.length) return { from: 600, to: 1320, closed: true };
  const from = Math.min(...ws.map((w) => w.from));
  const to = Math.max(...ws.map((w) => w.to));
  return { from: Math.floor(from / 60) * 60, to: Math.ceil(to / 60) * 60, closed: false };
}

// Rows: resources grouped by type, in type order then sort order.
export function rows(venue) {
  const out = [];
  for (const t of venue.resourceTypes) {
    const rs = venue.resources.filter((r) => r.typeId === t.id).sort((a, b) => a.sort - b.sort || a.id.localeCompare(b.id));
    for (const r of rs) out.push({ ...r, type: t });
  }
  return out;
}

// Bars to draw: one per allocation, positioned in percent of the range.
export function bars(day, tz, rng) {
  const span = rng.to - rng.from;
  const byId = Object.fromEntries((day.bookings || []).map((b) => [b.id, b]));
  const blocks = Object.fromEntries((day.blocks || []).map((b) => [b.id, b]));
  const out = [];
  for (const a of day.allocations || []) {
    const s = Math.max(minuteOf(a.start_at, tz, day.date), rng.from);
    const e = Math.min(minuteOf(a.end_at, tz, day.date), rng.to);
    if (e <= s) continue;
    const booking = a.booking_id ? byId[a.booking_id] : null;
    const block = a.block_id ? blocks[a.block_id] : null;
    if (a.booking_id && !booking) continue; // e.g. a booking of another date
    out.push({
      id: a.id, resourceId: a.resource_id, units: a.units,
      startMin: minuteOf(a.start_at, tz, day.date), endMin: minuteOf(a.end_at, tz, day.date),
      left: ((s - rng.from) / span) * 100, width: ((e - s) / span) * 100,
      kind: block ? 'block' : 'booking', booking, block,
    });
  }
  return out;
}

export function hoursLabels(rng, fmt = '24h') {
  const out = [];
  for (let m = rng.from; m < rng.to; m += 60) out.push({ min: m, label: hourLabel(m, fmt), left: ((m - rng.from) / (rng.to - rng.from)) * 100 });
  return out;
}

// Today's date (YYYY-MM-DD) in the venue's time zone (not UTC: before 01:00
// in Berlin UTC is still yesterday).
export function todayIn(tz, now = new Date()) {
  try {
    return new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' }).format(now);
  } catch {
    return now.toISOString().slice(0, 10);
  }
}

// snapStart: the start nearest to `want` (5-minute steps) at which every
// part of the offer sits on its resource type's start grid, offsets
// included: the same rule the engine checks, so the preview never offers a
// time the server would refuse.
export function snapStart(venue, offer, want) {
  const types = Object.fromEntries(venue.resourceTypes.map((t) => [t.id, t]));
  const reqs = offer?.requirements?.length ? offer.requirements : [];
  const ok = (s) => reqs.every((r) => {
    const g = types[r.typeId]?.rule?.startEvery || 5;
    return (((s + (r.offset || 0)) % g) + g) % g === 0;
  });
  const base = Math.round(want / 5) * 5;
  for (let d = 0; d <= 1440; d += 5) {
    const lo = ok(base - d), hi = ok(base + d);
    if (lo && hi) return want - (base - d) <= base + d - want ? base - d : base + d;
    if (lo) return base - d;
    if (hi) return base + d;
  }
  return null;
}

// Where a booking bar lands when dragged: dxMinutes along the time axis
// (snapped, see snapStart) and, for exclusive resources, onto the row
// targetId of the same type. A time-only move sends no resources (the
// server keeps each date's lanes where it can); a lane change sends the
// booking's resources with the dragged one swapped (exact).
export function moveTarget(venue, day, tz, bar, dxMinutes, targetId) {
  const bk = bar.booking;
  const offer = venue.offers.find((o) => o.id === bk.offer_id);
  const types = Object.fromEntries(venue.resourceTypes.map((t) => [t.id, t]));
  const old = minuteOf(bk.start_at, tz, day.date);
  const start = snapStart(venue, offer, old + dxMinutes) ?? old;

  const own = [...new Set((day.allocations || []).filter((a) => a.booking_id === bk.id).map((a) => a.resource_id))];
  const res = Object.fromEntries(venue.resources.map((r) => [r.id, r]));
  const from = res[bar.resourceId];
  const to = res[targetId];
  let swapped = own;
  if (to && from && to.typeId === from.typeId && to.id !== from.id && !types[from.typeId]?.pool && !own.includes(to.id)) {
    swapped = own.map((id) => (id === from.id ? to.id : id));
  }
  const resourceChanged = swapped.join() !== own.join();
  return {
    start, startIso: isoAt(day.date, start, tz),
    resources: resourceChanged ? swapped : [],
    moved: start !== old || resourceChanged, resourceChanged,
  };
}

// earliestStart: the first minute of business date `date` (venue time zone)
// at which staff can still start a booking on a `step`-minute grid: the
// slot running now. Past days give 2880 (nothing), future days -1440.
export function earliestStart(date, tz, step, now = new Date()) {
  const m = minuteOf(now.toISOString(), tz, date);
  if (m <= -1440 || m >= 2880) return m;
  return Math.floor(m / step) * step;
}

// The capacity row of the day plan: per resource type and hour of the range,
// how much is still free. Lanes and tables: resources with nothing booked
// or blocked in that hour. Pools (minigolf): the fewest free places at any
// moment of the hour. null outside the opening times.
export function freeByHour(venue, date, rng, barList) {
  const ws = venue.exceptions?.[date] ?? venue.hours?.[weekday(date)] ?? [];
  const isOpen = (m) => ws.some((w) => w.from < m + 60 && w.to > m);
  const out = [];
  for (const t of venue.resourceTypes || []) {
    const rs = (venue.resources || []).filter((r) => r.typeId === t.id);
    if (!rs.length) continue;
    const ids = new Set(rs.map((r) => r.id));
    const mine = barList.filter((b) => ids.has(b.resourceId));
    const total = t.pool ? rs.reduce((n, r) => n + (r.capacity || 0), 0) : rs.length;
    const hours = [];
    for (let m = rng.from; m < rng.to; m += 60) {
      let free = null;
      if (isOpen(m)) {
        const over = mine.filter((b) => b.startMin < m + 60 && b.endMin > m);
        if (t.pool) {
          let most = 0;
          for (let x = m; x < m + 60; x += 5) most = Math.max(most, over.filter((b) => b.startMin <= x && b.endMin > x).reduce((n, b) => n + (b.units || 0), 0));
          free = Math.max(0, total - most);
        } else {
          free = rs.filter((r) => !over.some((b) => b.resourceId === r.id)).length;
        }
      }
      hours.push({ min: m, free, total });
    }
    out.push({ typeId: t.id, type: t, pool: !!t.pool, hours });
  }
  return out;
}
