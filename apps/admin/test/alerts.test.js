import { describe, expect, it } from 'vitest';
import { freshOnline, setSound, soundOn } from '../src/lib/alerts.js';

describe('freshOnline', () => {
  const a = { id: 'a', channel: 'online', status: 'confirmed' };
  const b = { id: 'b', channel: 'staff', status: 'confirmed' };
  const c = { id: 'c', channel: 'online', status: 'requested' };
  const d = { id: 'd', channel: 'online', status: 'cancelled' };
  it('finds online bookings that are new since the last refresh', () => {
    expect(freshOnline(new Set(['a']), [a, b, c, d]).map((x) => x.id)).toEqual(['c']);
  });
  it('says nothing on the first load', () => {
    expect(freshOnline(null, [a, c])).toEqual([]);
  });
  it('ignores bookings staff made themselves', () => {
    expect(freshOnline(new Set(), [b])).toEqual([]);
  });
});

describe('sound switch', () => {
  const mem = () => { const m = new Map(); return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v) }; };
  it('is on by default and remembers off', () => {
    const s = mem();
    expect(soundOn(s)).toBe(true);
    setSound(false, s);
    expect(soundOn(s)).toBe(false);
    setSound(true, s);
    expect(soundOn(s)).toBe(true);
  });
  it('stays on when storage throws', () => {
    expect(soundOn({ getItem: () => { throw new Error('x'); } })).toBe(true);
  });
});
