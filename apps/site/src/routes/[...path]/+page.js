import { error } from '@sveltejs/kit';
import { PAGES, LANGS, pageOf } from '#lib/site.js';

// One route for every page of the site; the registry in site.js says
// which addresses exist (both languages).
export function entries() {
  return PAGES.flatMap((p) => LANGS.map((l) => ({ path: p[l].slice(1) })));
}

export function load({ params }) {
  const found = pageOf('/' + (params.path || ''));
  if (!found) error(404, 'Not found');
  return { key: found.page.key, lang: found.lang };
}
