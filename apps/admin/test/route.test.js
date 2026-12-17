import { describe, it, expect } from 'vitest';
import { parseRoute, routeHash, showRoute, onRouteBack, rememberOpen, takeOpen, startRoute, landingURL } from '../src/lib/route.js';

describe('start page', () => {
  it('sends superusers to the platform overview on a fresh start only', () => {
    expect(startRoute(parseRoute(''), { super: true })).toEqual({ tab: 'platform', sub: 'overview' });
    expect(startRoute(parseRoute(''), { super: false })).toEqual({ tab: 'day', sub: '' });
    expect(startRoute(parseRoute('#day'), { super: true })).toEqual({ tab: 'day', sub: '' });
    expect(startRoute(parseRoute('#guests'), { super: true })).toEqual({ tab: 'guests', sub: '' });
    expect(startRoute(parseRoute('#platform/users'), { super: true })).toEqual({ tab: 'platform', sub: 'users' });
  });
});

describe('route', () => {
  it('reads the tab and settings sub-tab from the hash', () => {
    expect(parseRoute('#settings/offers')).toEqual({ tab: 'settings', sub: 'offers' });
    expect(parseRoute('#/guests')).toEqual({ tab: 'guests', sub: '' });
    expect(parseRoute('#team')).toEqual({ tab: 'team', sub: '' });
    expect(parseRoute('#settings/nope')).toEqual({ tab: 'settings', sub: '' });
    expect(parseRoute('#guests/offers')).toEqual({ tab: 'guests', sub: '' });
    expect(parseRoute('')).toEqual({ tab: 'day', sub: '', fresh: true });
    expect(parseRoute('#day')).toEqual({ tab: 'day', sub: '' });
    expect(parseRoute('#hack')).toEqual({ tab: 'day', sub: '' });
    expect(parseRoute('#platform/nope')).toEqual({ tab: 'platform', sub: '' });
    expect(parseRoute('#platform/inbox')).toEqual({ tab: 'platform', sub: 'inbox' });
    expect(parseRoute('#messages')).toEqual({ tab: 'messages', sub: '' });
    expect(parseRoute('#platform/waitlist')).toEqual({ tab: 'platform', sub: 'waitlist' });
  });
  it('writes it back the same way', () => {
    for (const h of ['#settings/offers', '#guests', '#team', '#platform', '#settings', '#platform/overview', '#platform/users', '#day']) expect(routeHash(parseRoute(h))).toBe(h);
    // the day plan is written out, so an empty address means a fresh start
    expect(routeHash({ tab: 'day' })).toBe('#day');
    expect(routeHash({ tab: 'guests', sub: 'offers' })).toBe('#guests');
  });
  it('keeps the query and replaces the entry on the first write', () => {
    const calls = [];
    const loc = { pathname: '/', search: '?token=abc', hash: '' };
    const hist = { state: null, replaceState: (...a) => calls.push(['replace', ...a]), pushState: (...a) => calls.push(['push', ...a]) };
    showRoute({ tab: 'settings', sub: 'api' }, loc, hist);
    expect(calls).toEqual([['replace', null, '', '/?token=abc#settings/api']]);
    loc.hash = '#settings/api';
    showRoute({ tab: 'settings', sub: 'api' }, loc, hist);
    expect(calls).toHaveLength(1);
  });
  it('adds a history entry when moving to another view, so the browser back button returns to it', () => {
    const calls = [];
    const loc = { pathname: '/app/', search: '', hash: '#day' };
    const hist = { state: null, replaceState: (...a) => calls.push(['replace', ...a]), pushState: (...a) => calls.push(['push', ...a]) };
    showRoute({ tab: 'guests' }, loc, hist);
    expect(calls).toEqual([['push', null, '', '/app/#guests']]);
  });
  it('follows the back button', () => {
    const win = new EventTarget();
    const loc = { hash: '#settings/offers' };
    const seen = [];
    const stop = onRouteBack((r) => seen.push(r), win, loc);
    win.dispatchEvent(new Event('popstate'));
    loc.hash = '#day';
    win.dispatchEvent(new Event('popstate'));
    stop();
    win.dispatchEvent(new Event('popstate'));
    expect(seen).toEqual([{ tab: 'settings', sub: 'offers' }, { tab: 'day', sub: '' }]);
  });
});

describe('open booking on a history entry', () => {
  it('is kept on the current entry and taken (once) when coming back to it', () => {
    const hist = { state: { other: 1 }, replaceState(st) { this.state = st; } };
    const loc = { pathname: '/app/', search: '', hash: '#day' };
    rememberOpen({ id: 'b1', date: '2026-12-17' }, loc, hist);
    expect(hist.state).toEqual({ other: 1, open: { id: 'b1', date: '2026-12-17' } });
    expect(takeOpen(loc, hist)).toEqual({ id: 'b1', date: '2026-12-17' });
    expect(hist.state).toEqual({ other: 1 });
    expect(takeOpen(loc, hist)).toBe(null);
  });
});

describe('after signing out', () => {
  it('goes to the website in the admin language when the admin lives under it', () => {
    expect(landingURL('/app/', 'en')).toBe('/');
    expect(landingURL('/app/', 'de')).toBe('/de');
    // the admin on its own (development): stay on the sign-in
    expect(landingURL('/', 'de')).toBe(null);
  });
});
