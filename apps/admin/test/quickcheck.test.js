import { describe, it, expect } from 'vitest';
import { needsGuests, checkQuery, missKey, resourcesText, slotAt } from '../src/lib/quickcheck.js';

const offers = [{ id: 'bowling', durations: [60, 120] }];
const venue = {
  resourceTypes: [{ id: 'lane', name: { en: 'Lane', de: 'Bahn' } }, { id: 'table', name: { en: 'Table' } }],
  resources: [{ id: 'l1', typeId: 'lane', name: '1' }, { id: 't2', typeId: 'table', name: '2' }, { id: 'l3', typeId: 'lane', name: '3' }, { id: 'l4', typeId: 'lane', name: '4' }],
};
const name = (n) => n.en;

describe('quick check', () => {
  it('builds the query only when everything is there', () => {
    const f = { offer: 'bowling', guests: 8, date: '2026-12-16', start: 960, duration: 60 };
    expect(checkQuery(f, offers)).toEqual({ offer: 'bowling', guests: '8', date: '2026-12-16', duration: '60', start: '16:00' });
    expect(checkQuery({ ...f, start: 965 }, offers).start).toBe('16:05');
    expect(checkQuery({ ...f, guests: '' }, offers)).toBeNull();
    expect(checkQuery({ ...f, guests: 0 }, offers)).toBeNull();
    expect(checkQuery({ ...f, start: null }, offers)).toBeNull();
    expect(checkQuery({ ...f, duration: 45 }, offers)).toBeNull();
    expect(checkQuery({ ...f, offer: 'x' }, offers)).toBeNull();
    expect(checkQuery({ ...f, date: '' }, offers)).toBeNull();
    expect(checkQuery({ ...f, resources: ['l3', 'l4'] }, offers).resources).toBe('l3,l4');
    expect(checkQuery({ ...f, resources: [] }, offers)).not.toHaveProperty('resources');
  });
  it('names the resources by type in the venue order', () => {
    expect(resourcesText(['t2', 'l4', 'l3'], venue, name)).toBe('Lane 3 + 4 · Table 2');
    expect(resourcesText([], venue, name)).toBe('');
  });
  it('reads a slot in the venue time zone', () => {
    expect(slotAt({ start: '2026-12-16T15:00:00Z', end: '2026-12-16T16:00:00Z', resources: ['l3'] }, 'Europe/Berlin'))
      .toEqual({ date: '2026-12-16', start: 960, end: 1020, resources: ['l3'], price: undefined });
  });
});

describe('missKey', () => {
  it('says closed, past or taken', () => {
    expect(missKey({ open: false, past: false })).toBe('qcClosed');
    expect(missKey({ open: true, past: true })).toBe('qcPast');
    expect(missKey({ open: true, past: false })).toBe('qcNotAt');
  });
});

describe('needsGuests', () => {
  const offers = [{ id: 'bowling', durations: [60, 120] }];
  const f = { offer: 'bowling', guests: '', date: '2026-12-14', start: 1020, duration: 120 };
  it('asks for the number of people when only that is missing', () => {
    expect(needsGuests(f, offers)).toBe(true);
    expect(needsGuests({ ...f, guests: '8' }, offers)).toBe(false);
    expect(needsGuests({ ...f, date: '' }, offers)).toBe(false);
  });
});
