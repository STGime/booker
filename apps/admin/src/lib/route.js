// The open tab lives in the address (#settings/offers), so a reload or a
// copied link opens the same view. Unknown parts fall back to the day plan.
export const TABS = ['day', 'guests', 'settings', 'team', 'platform'];
export const SETTINGS_TABS = ['general', 'resources', 'offers', 'widget', 'emails', 'backups', 'api'];

export function parseRoute(hash) {
  const [tab, sub] = String(hash || '').replace(/^#\/?/, '').split('/');
  if (!TABS.includes(tab)) return { tab: 'day', sub: '' };
  return { tab, sub: tab === 'settings' && SETTINGS_TABS.includes(sub) ? sub : '' };
}

export function routeHash({ tab, sub = '' }) {
  if (!TABS.includes(tab) || tab === 'day') return '';
  return '#' + tab + (tab === 'settings' && SETTINGS_TABS.includes(sub) ? '/' + sub : '');
}

// showRoute puts the view into the address without a new history entry and
// without touching the query (sign-in links use ?token=…).
export function showRoute(route, loc = globalThis.location, hist = globalThis.history) {
  const h = routeHash(route);
  if ((loc.hash || '') === h) return;
  try { hist.replaceState(hist.state, '', loc.pathname + loc.search + h); } catch {}
}
