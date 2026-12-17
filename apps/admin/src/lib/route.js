import { sitePath } from './lang.js';
// The open tab lives in the address (#settings/offers), so a reload or a
// copied link opens the same view. Unknown parts fall back to the day plan;
// an empty address means a fresh start (see startRoute).
export const TABS = ['day', 'guests', 'settings', 'team', 'messages', 'platform'];
export const SETTINGS_TABS = ['general', 'resources', 'offers', 'fields', 'widget', 'emails', 'backups', 'import', 'billing', 'privacy', 'api'];
export const PLATFORM_TABS = ['overview', 'inbox', 'users', 'emails', 'waitlist', 'questions'];

const SUBS = { settings: SETTINGS_TABS, platform: PLATFORM_TABS };

export function parseRoute(hash) {
  const raw = String(hash || '').replace(/^#\/?/, '');
  if (!raw) return { tab: 'day', sub: '', fresh: true };
  const [tab, sub] = raw.split('/');
  if (!TABS.includes(tab)) return { tab: 'day', sub: '' };
  return { tab, sub: SUBS[tab]?.includes(sub) ? sub : '' };
}

export function routeHash({ tab, sub = '' }) {
  if (!TABS.includes(tab)) return '';
  return '#' + tab + (SUBS[tab]?.includes(sub) ? '/' + sub : '');
}

// startRoute: where a signed-in user starts. Superusers coming in fresh
// land on the platform overview, not on some venue's day plan; a reload or
// a link keeps its place.
export function startRoute(route, me) {
  if (route.fresh && me?.super) return { tab: 'platform', sub: 'overview' };
  return { tab: route.tab, sub: route.sub };
}

// showRoute puts the view into the address without touching the query
// (sign-in links use ?token=…). Moving from one view to another adds a history
// entry, so the browser's back button returns to the previous view instead of
// leaving the app; the first write (empty address) replaces the entry.
export function showRoute(route, loc = globalThis.location, hist = globalThis.history) {
  const h = routeHash(route);
  const now = loc.hash || '';
  if (now === h) return;
  const url = loc.pathname + loc.search + h;
  try {
    if (now && now !== '#') hist.pushState(hist.state, '', url);
    else hist.replaceState(hist.state, '', url);
  } catch {}
}

// onRouteBack calls fn with the route in the address whenever the browser
// goes back or forward. Returns a function that stops listening.
export function onRouteBack(fn, win = globalThis, loc = globalThis.location) {
  const h = () => fn(parseRoute(loc.hash));
  win.addEventListener('popstate', h);
  return () => win.removeEventListener('popstate', h);
}

// rememberOpen keeps an open booking ({id, date}) on the current history
// entry before leaving it (e.g. for the guest's history); takeOpen reads it
// once when the browser comes back to that entry, so Back reopens it.
export function rememberOpen(open, loc = globalThis.location, hist = globalThis.history) {
  try { hist.replaceState({ ...(hist.state || {}), open }, '', loc.pathname + loc.search + loc.hash); } catch {}
}
export function takeOpen(loc = globalThis.location, hist = globalThis.history) {
  const open = hist.state?.open || null;
  if (open) {
    const { open: _, ...rest } = hist.state;
    try { hist.replaceState(rest, '', loc.pathname + loc.search + loc.hash); } catch {}
  }
  return open;
}

// landingURL: where signing out leads. The admin app lives under the
// website (/app/), so back to the website's start page in the admin's
// language; on its own (served at /) it stays on the sign-in.
export function landingURL(base, lang) {
  if (!base || base === '/' || base === './') return null;
  return sitePath(lang);
}
