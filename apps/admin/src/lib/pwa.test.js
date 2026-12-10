import { describe, it, expect } from 'vitest';
import { takeOpenLink, openDate, keyBytes } from './pwa.js';

const mem = () => {
  const m = new Map();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, String(v)), removeItem: (k) => m.delete(k) };
};

describe('notification links', () => {
  it('remembers venue and date, then drops them from the address', () => {
    const store = mem();
    let url = '';
    takeOpenLink({ search: '?venue=schwarzlicht-insel&date=2026-12-12', pathname: '/app/', hash: '#day' }, { state: null, replaceState: (_s, _t, u) => (url = u) }, store);
    expect(store.getItem('admin.venue')).toBe('schwarzlicht-insel');
    expect(url).toBe('/app/#day');
    expect(openDate(store)).toBe('2026-12-12');
    expect(openDate(store)).toBe(null); // once
  });
  it('ignores what is not a venue id or a date', () => {
    const store = mem();
    takeOpenLink({ search: '?venue=<x>&date=12.12.2026', pathname: '/app/', hash: '' }, { replaceState() {} }, store);
    expect(store.getItem('admin.venue')).toBe(null);
    expect(store.getItem('admin.openDate')).toBe(null);
  });
});

describe('keyBytes', () => {
  it('decodes base64url without padding', () => {
    expect(Array.from(keyBytes('AQID_w'))).toEqual([1, 2, 3, 255]);
  });
});
