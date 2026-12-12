import { describe, it, expect } from 'vitest';
import { minuteOf, isoAt, range, rows, bars, weekday, moveTarget, snapStart, earliestStart, freeByHour } from '../src/lib/timeline.js';

const tz = 'Europe/Berlin';
const venue = {
  resourceTypes: [{ id: 'lane', name: { en: 'Lane' } }, { id: 'table', name: { en: 'Table' } }],
  resources: [
    { id: 'lane-2', typeId: 'lane', sort: 2 }, { id: 'table-1', typeId: 'table', sort: 1 }, { id: 'lane-1', typeId: 'lane', sort: 1 },
  ],
  hours: { 6: [{ from: 660, to: 1440 }] },
  exceptions: { '2026-12-24': [] },
};

describe('timeline', () => {
  it('converts instants to venue wall-clock minutes', () => {
    expect(minuteOf('2026-12-05T15:00:00Z', tz, '2026-12-05')).toBe(16 * 60);
    expect(minuteOf('2026-12-05T23:30:00Z', tz, '2026-12-05')).toBe(1440 + 30);
  });
  it('round-trips wall-clock minutes, also on DST days', () => {
    expect(isoAt('2026-12-05', 16 * 60, tz)).toBe('2026-12-05T15:00:00.000Z');
    expect(isoAt('2026-07-04', 16 * 60, tz)).toBe('2026-07-04T14:00:00.000Z');
    expect(minuteOf(isoAt('2026-10-25', 18 * 60, tz), tz, '2026-10-25')).toBe(18 * 60);
    expect(minuteOf(isoAt('2026-03-29', 11 * 60, tz), tz, '2026-03-29')).toBe(11 * 60);
  });
  it('uses opening hours and exceptions for the visible range', () => {
    expect(weekday('2026-12-05')).toBe(6);
    expect(range(venue, '2026-12-05')).toEqual({ from: 660, to: 1440, closed: false });
    expect(range(venue, '2026-12-24').closed).toBe(true);
  });
  it('groups rows by type and sort order', () => {
    expect(rows(venue).map((r) => r.id)).toEqual(['lane-1', 'lane-2', 'table-1']);
  });
  it('positions booking and block bars and drops other-date bookings', () => {
    const day = {
      date: '2026-12-05',
      bookings: [{ id: 'b1', name: 'Stefan', guests: 9, status: 'confirmed' }],
      blocks: [{ id: 'k1', reason: 'Christmas party' }],
      allocations: [
        { id: 'a1', booking_id: 'b1', resource_id: 'lane-1', start_at: '2026-12-05T15:00:00Z', end_at: '2026-12-05T17:00:00Z', units: 1 },
        { id: 'a2', block_id: 'k1', resource_id: 'lane-2', start_at: '2026-12-05T16:00:00Z', end_at: '2026-12-05T17:00:00Z', units: 1 },
        { id: 'a3', booking_id: 'zz', resource_id: 'lane-2', start_at: '2026-12-06T10:00:00Z', end_at: '2026-12-06T11:00:00Z', units: 1 },
      ],
    };
    const b = bars(day, tz, { from: 600, to: 1440 });
    expect(b).toHaveLength(2);
    expect(b[0]).toMatchObject({ kind: 'booking', resourceId: 'lane-1' });
    expect(b[0].left).toBeCloseTo(((960 - 600) / 840) * 100);
    expect(b[0].width).toBeCloseTo((120 / 840) * 100);
    expect(b[1]).toMatchObject({ kind: 'block', block: { reason: 'Christmas party' } });
  });
});

describe('drag & drop target', () => {
  const v = {
    resourceTypes: [{ id: 'lane', rule: { startEvery: 60 } }, { id: 'table', rule: { startEvery: 30 } }, { id: 'golf', rule: { startEvery: 15 }, pool: true }],
    resources: [{ id: 'lane-1', typeId: 'lane' }, { id: 'lane-2', typeId: 'lane' }, { id: 'lane-3', typeId: 'lane' }, { id: 'table-1', typeId: 'table' }, { id: 'golf', typeId: 'golf' }],
    offers: [{ id: 'party', requirements: [{ typeId: 'table' }, { typeId: 'lane' }] }, { id: 'golf', requirements: [{ typeId: 'golf' }] }],
  };
  const bk = { id: 'b1', offer_id: 'party', start_at: '2026-12-05T15:00:00Z' }; // 16:00 Berlin
  const day = {
    date: '2026-12-05',
    allocations: [
      { booking_id: 'b1', resource_id: 'table-1' }, { booking_id: 'b1', resource_id: 'lane-1' }, { booking_id: 'b1', resource_id: 'lane-2' },
      { booking_id: 'x', resource_id: 'lane-3' },
    ],
  };
  const bar = { booking: bk, resourceId: 'lane-1' };

  it('snaps to the coarsest grid of the offer (full hours with lanes)', () => {
    expect(moveTarget(v, day, tz, bar, 70, 'lane-1')).toMatchObject({ start: 17 * 60, moved: true, resourceChanged: false });
    expect(moveTarget(v, day, tz, bar, 25, 'lane-1')).toMatchObject({ start: 16 * 60, moved: false });
    expect(moveTarget(v, day, tz, bar, 70, 'lane-1').startIso).toBe('2026-12-05T16:00:00.000Z');
  });
  it('swaps the dragged lane and keeps the others; a time-only move sends no lanes', () => {
    expect(moveTarget(v, day, tz, bar, 0, 'lane-3')).toMatchObject({ resources: ['table-1', 'lane-3', 'lane-2'], moved: true, resourceChanged: true });
    expect(moveTarget(v, day, tz, bar, 60, 'lane-1')).toMatchObject({ resources: [], moved: true, resourceChanged: false });
  });
  it('snaps so that every part of the offer is on its grid, offsets included', () => {
    const types = (...g) => ({ resourceTypes: g.map((e, i) => ({ id: `t${i}`, rule: { startEvery: e } })) });
    const offer = (...rs) => ({ requirements: rs.map(([i, offset]) => ({ typeId: `t${i}`, offset })) });
    const aligned = (vv, o, s) => o.requirements.every((r) => (s + (r.offset || 0)) % vv.resourceTypes.find((t) => t.id === r.typeId).rule.startEvery === 0);
    const cases = [
      [types(10), offer([0, 0]), 970],            // grid 10: 16:10, not 16:15
      [types(60, 45), offer([0, 0], [1, 0]), 1000], // 60 and 45 → multiples of 180
      [types(30, 60), offer([0, 0], [1, 30]), 970], // lane 30 min after start on full hours → :30 starts
      [types(5), offer([0, 0]), 963],
      [types(60, 15), offer([0, 0], [1, 60], [1, 105]), 1010],
    ];
    for (const [vv, o, want] of cases) {
      const s = snapStart(vv, o, want);
      expect(aligned(vv, o, s), `${want} → ${s}`).toBe(true);
      expect(Math.abs(s - want)).toBeLessThanOrEqual(Math.max(...vv.resourceTypes.map((t) => t.rule.startEvery)) * 3);
    }
    expect(snapStart(types(30, 60), offer([0, 0], [1, 30]), 970)).toBe(990); // 16:30
    expect(snapStart(types(10), offer([0, 0]), 974)).toBe(970);
    expect(snapStart(types(60, 45), offer([0, 0], [1, 0]), 1000)).toBe(1080);
  });
  it('ignores rows of another type, its own other lanes and pools', () => {
    expect(moveTarget(v, day, tz, bar, 0, 'table-1').moved).toBe(false);
    expect(moveTarget(v, day, tz, bar, 0, 'lane-2').moved).toBe(false);
    const g = { booking: { id: 'g', offer_id: 'golf', start_at: '2026-12-05T15:00:00Z' }, resourceId: 'golf' };
    expect(moveTarget(v, { date: day.date, allocations: [{ booking_id: 'g', resource_id: 'golf' }] }, tz, g, 20, 'golf')).toMatchObject({ start: 16 * 60 + 15, resources: [], moved: true });
  });
});

describe('earliestStart', () => {
  const now = new Date('2026-12-05T13:30:00Z'); // 14:30 in Berlin
  it('is the running slot today', () => {
    expect(earliestStart('2026-12-05', 'Europe/Berlin', 60, now)).toBe(14 * 60);
    expect(earliestStart('2026-12-05', 'Europe/Berlin', 15, now)).toBe(14 * 60 + 30);
  });
  it('blocks past days and leaves future days open', () => {
    expect(earliestStart('2026-12-04', 'Europe/Berlin', 60, now)).toBeGreaterThanOrEqual(1440 + 14 * 60);
    expect(earliestStart('2026-12-01', 'Europe/Berlin', 60, now)).toBe(2880);
    expect(earliestStart('2026-12-06', 'Europe/Berlin', 60, now)).toBeLessThan(0);
  });
});

describe('freeByHour (capacity row)', () => {
  const venue = {
    resourceTypes: [{ id: 'lane', name: { en: 'Lane' } }, { id: 'golf', name: { en: 'Minigolf' }, pool: true }],
    resources: [{ id: 'l1', typeId: 'lane', name: '1' }, { id: 'l2', typeId: 'lane', name: '2' }, { id: 'l3', typeId: 'lane', name: '3' }, { id: 'g', typeId: 'golf', name: 'Course', capacity: 40 }],
    hours: { 3: [{ from: 960, to: 1260 }] }, // Wednesday 16–21
  };
  const rng = { from: 960, to: 1260 };
  const bars = [
    { resourceId: 'l1', startMin: 960, endMin: 1080 }, // 16–18
    { resourceId: 'l2', startMin: 1020, endMin: 1050 }, // 17:00–17:30
    { resourceId: 'g', startMin: 960, endMin: 1005, units: 12 },
    { resourceId: 'g', startMin: 975, endMin: 1020, units: 20 }, // 16:15–17:00: 32 at once
  ];
  it('counts free lanes and the fewest free places per hour', () => {
    const out = freeByHour(venue, '2026-12-16', rng, bars);
    expect(out.map((g) => g.typeId)).toEqual(['lane', 'golf']);
    const lane = out[0].hours, golf = out[1].hours;
    expect(lane.map((h) => h.free)).toEqual([2, 1, 3, 3, 3]);
    expect(lane[0]).toMatchObject({ min: 960, total: 3 });
    expect(golf.map((h) => h.free)).toEqual([8, 40, 40, 40, 40]);
    expect(golf[0].total).toBe(40);
  });
  it('leaves hours outside the opening times empty', () => {
    const out = freeByHour({ ...venue, hours: { 3: [{ from: 1020, to: 1140 }] } }, '2026-12-16', rng, []);
    expect(out[0].hours.map((h) => h.free)).toEqual([null, 3, 3, null, null]);
  });
  it('a special day replaces the weekday hours', () => {
    const out = freeByHour({ ...venue, exceptions: { '2026-12-16': [] } }, '2026-12-16', rng, []);
    expect(out[0].hours.every((h) => h.free === null)).toBe(true);
  });
});
