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

// showRoute puts the view into the address without a new history entry and
// without touching the query (sign-in links use ?token=…).
export function showRoute(route, loc = globalThis.location, hist = globalThis.history) {
  const h = routeHash(route);
  if ((loc.hash || '') === h) return;
  try { hist.replaceState(hist.state, '', loc.pathname + loc.search + h); } catch {}
}

// landingURL: where signing out leads. The admin app lives under the
// website (/app/), so back to the website's start page in the admin's
// language; on its own (served at /) it stays on the sign-in.
export function landingURL(base, lang) {
  if (!base || base === '/' || base === './') return null;
  return sitePath(lang);
}
