import { describe, it, expect } from 'vitest';
import { parseRoute, routeHash, showRoute } from '../src/lib/route.js';

describe('route', () => {
  it('reads the tab and settings sub-tab from the hash', () => {
    expect(parseRoute('#settings/offers')).toEqual({ tab: 'settings', sub: 'offers' });
    expect(parseRoute('#/guests')).toEqual({ tab: 'guests', sub: '' });
    expect(parseRoute('#team')).toEqual({ tab: 'team', sub: '' });
    expect(parseRoute('#settings/nope')).toEqual({ tab: 'settings', sub: '' });
    expect(parseRoute('#guests/offers')).toEqual({ tab: 'guests', sub: '' });
    expect(parseRoute('')).toEqual({ tab: 'day', sub: '' });
    expect(parseRoute('#hack')).toEqual({ tab: 'day', sub: '' });
  });
  it('writes it back the same way', () => {
    for (const h of ['#settings/offers', '#guests', '#team', '#platform', '#settings']) expect(routeHash(parseRoute(h))).toBe(h);
    expect(routeHash({ tab: 'day' })).toBe('');
    expect(routeHash({ tab: 'guests', sub: 'offers' })).toBe('#guests');
  });
  it('keeps the query and adds no history entry', () => {
    const calls = [];
    const loc = { pathname: '/', search: '?token=abc', hash: '' };
    const hist = { state: null, replaceState: (...a) => calls.push(a) };
    showRoute({ tab: 'settings', sub: 'api' }, loc, hist);
    expect(calls).toEqual([[null, '', '/?token=abc#settings/api']]);
    loc.hash = '#settings/api';
    showRoute({ tab: 'settings', sub: 'api' }, loc, hist);
    expect(calls).toHaveLength(1);
  });
});
