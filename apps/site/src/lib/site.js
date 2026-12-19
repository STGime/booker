// The website's pages, their addresses in every language, and what is
// built from them (sitemap, robots.txt, alternates). English at /, German
// under /de and French under /fr, each with its own slugs.
import brand from '../../../../packages/brand/brand.json';

/**
 * The site's own address. In the built HTML a placeholder that the web
 * server replaces with the real one; in the browser the page's origin.
 */
export const SITE_URL = import.meta.env.SSR || typeof location === 'undefined' ? 'https://site.invalid' : location.origin;
// French is built only with VITE_LANG_FR=1 (the LANG_FR setting): without it
// there are no /fr pages, no FR in the switch and no French in the sitemap.
export const FRENCH = import.meta.env.VITE_LANG_FR === '1';
export const LANGS = FRENCH ? ['en', 'de', 'fr'] : ['en', 'de'];

/** The language switch: each language named in itself. */
export const LANG_SWITCH = {
  en: { short: 'EN', label: 'This page in English' },
  de: { short: 'DE', label: 'Diese Seite auf Deutsch' },
  fr: { short: 'FR', label: 'Cette page en français' },
};

/**
 * Every page: key, its path in each language, sitemap priority. noindex
 * pages are left out of the sitemap and carry <meta name="robots">.
 */
export const PAGES = [
  { key: 'home', en: '/', de: '/de', fr: '/fr', priority: 1 },
  { key: 'features', en: '/features', de: '/de/funktionen', fr: '/fr/fonctionnalites', priority: 0.9 },
  { key: 'why', en: '/why', de: '/de/vorteile', fr: '/fr/avantages', priority: 0.8 },
  { key: 'pricing', en: '/pricing', de: '/de/preise', fr: '/fr/tarifs', priority: 0.9 },
  { key: 'eu', en: '/eu-data', de: '/de/daten-in-der-eu', fr: '/fr/donnees-dans-l-ue', priority: 0.8 },
  { key: 'compare', en: '/compare', de: '/de/vergleich', fr: '/fr/comparatif', priority: 0.8 },
  { key: 'vs-a', en: '/compare/provider-a', de: '/de/vergleich/anbieter-a', fr: '/fr/comparatif/fournisseur-a', priority: 0.7 },
  { key: 'vs-b', en: '/compare/provider-b', de: '/de/vergleich/anbieter-b', fr: '/fr/comparatif/fournisseur-b', priority: 0.7 },
  { key: 'vs-c', en: '/compare/provider-c', de: '/de/vergleich/anbieter-c', fr: '/fr/comparatif/fournisseur-c', priority: 0.7 },
  { key: 'for-bowling', en: '/for/bowling', de: '/de/fuer/bowling', fr: '/fr/pour/bowling', priority: 0.8 },
  { key: 'for-minigolf', en: '/for/minigolf', de: '/de/fuer/minigolf', fr: '/fr/pour/minigolf', priority: 0.8 },
  { key: 'for-activities', en: '/for/laser-tag-escape-rooms', de: '/de/fuer/lasertag-escape-rooms', fr: '/fr/pour/laser-game-escape-game', priority: 0.8 },
  { key: 'for-party', en: '/for/party-venues', de: '/de/fuer/partyraeume', fr: '/fr/pour/salles-de-fete', priority: 0.8 },
  { key: 'for-escape-rooms', en: '/for/escape-rooms', de: '/de/fuer/escape-rooms', fr: '/fr/pour/escape-game', priority: 0.7 },
  { key: 'for-indoor-playgrounds', en: '/for/indoor-playgrounds-trampoline-parks', de: '/de/fuer/indoorspielplatz-trampolinpark', fr: '/fr/pour/aire-de-jeux-trampoline-park', priority: 0.7 },
  { key: 'for-climbing', en: '/for/climbing-bouldering', de: '/de/fuer/klettern-bouldern', fr: '/fr/pour/escalade-bloc', priority: 0.7 },
  { key: 'for-courts', en: '/for/tennis-padel-squash', de: '/de/fuer/tennis-padel-squash', fr: '/fr/pour/tennis-padel-squash', priority: 0.7 },
  { key: 'for-karting', en: '/for/karting', de: '/de/fuer/kartbahn', fr: '/fr/pour/karting', priority: 0.7 },
  { key: 'for-water-sports', en: '/for/water-sports', de: '/de/fuer/wassersport', fr: '/fr/pour/sports-nautiques', priority: 0.7 },
  { key: 'for-tours', en: '/for/tours', de: '/de/fuer/fuehrungen-touren', fr: '/fr/pour/visites-guidees', priority: 0.7 },
  { key: 'switch', en: '/switch-from-centralplanner', de: '/de/wechsel-von-centralplanner', fr: '/fr/passer-de-centralplanner', priority: 0.8 },
  { key: 'blog', en: '/blog', de: '/de/blog', fr: '/fr/blog', priority: 0.6 },
  { key: 'blog-party', en: '/blog/kids-party-five-bookings', de: '/de/blog/kindergeburtstag-fuenf-buchungen', fr: '/fr/blog/anniversaire-cinq-reservations', priority: 0.6 },
  { key: 'contact', en: '/contact', de: '/de/kontakt', fr: '/fr/contact', priority: 0.4 },
  { key: 'legal-notice', en: '/legal-notice', de: '/de/impressum', fr: '/fr/mentions-legales', priority: 0.2 },
  { key: 'privacy', en: '/privacy', de: '/de/datenschutz', fr: '/fr/confidentialite', priority: 0.2 },
  { key: 'terms', en: '/terms', de: '/de/agb', fr: '/fr/conditions', priority: 0.2 },
  { key: 'dpa', en: '/dpa', de: '/de/avv', fr: '/fr/accord-traitement-donnees', priority: 0.2 },
  { key: 'confirm', en: '/waitlist/confirm', de: '/de/warteliste/bestaetigen', fr: '/fr/liste-attente/confirmer', noindex: true },
  { key: 'help', en: '/help', de: '/de/hilfe', fr: '/fr/aide', priority: 0.7 },
];

/** The help guides (texts: help.js), in order, with their slugs. */
export const HELP_GUIDES = [
  { id: 'first-steps', en: 'first-steps', de: 'erste-schritte', fr: 'premiers-pas' },
  { id: 'general', en: 'opening-hours', de: 'oeffnungszeiten', fr: 'horaires' },
  { id: 'resources', en: 'lanes-and-tables', de: 'bahnen-und-tische', fr: 'pistes-et-tables' },
  { id: 'offers', en: 'offers', de: 'angebote', fr: 'offres' },
  { id: 'packages', en: 'packages', de: 'pakete', fr: 'forfaits' },
  { id: 'prices', en: 'prices-and-extras', de: 'preise-und-extras', fr: 'prix-et-supplements' },
  { id: 'widget', en: 'booking-widget', de: 'buchungs-widget', fr: 'widget-de-reservation' },
  { id: 'widget-look', en: 'widget-design', de: 'widget-gestalten', fr: 'personnaliser-le-widget' },
  { id: 'booking-page', en: 'booking-page', de: 'buchungsseite', fr: 'page-de-reservation' },
  { id: 'deposits', en: 'deposits', de: 'anzahlungen', fr: 'acomptes' },
  { id: 'free-text', en: 'ai-search', de: 'ki-suche', fr: 'recherche-ia' },
  { id: 'day-plan', en: 'day-plan', de: 'tagesplan', fr: 'planning' },
  { id: 'phone', en: 'phone-calls', de: 'anrufe', fr: 'appels' },
  { id: 'guests', en: 'guests', de: 'gaeste', fr: 'clients' },
  { id: 'emails', en: 'emails', de: 'e-mails', fr: 'e-mails' },
  { id: 'team', en: 'team', de: 'team', fr: 'equipe' },
  { id: 'import', en: 'switch-from-centralplanner', de: 'umstieg-von-centralplanner', fr: 'passer-de-centralplanner' },
];
for (const g of HELP_GUIDES) {
  PAGES.push({ key: `help-${g.id}`, en: `/help/${g.en}`, de: `/de/hilfe/${g.de}`, fr: `/fr/aide/${g.fr}`, priority: 0.6 });
}

/** Blog articles, newest first: page key and publication date. */
export const POSTS = [{ key: 'blog-party', date: '2026-12-14' }];

/** When the words of the site last changed (sitemap lastmod); set by hand. */
export const SITE_UPDATED = '2026-12-16';

export const byKey = Object.fromEntries(PAGES.map((p) => [p.key, p]));

/** The page and language behind a path ("/de/preise" → pricing, de; "/fr/tarifs" → pricing, fr). */
export function pageOf(pathname) {
  const p = pathname.replace(/\/+$/, '') || '/';
  for (const page of PAGES) for (const lang of LANGS) if (page[lang] === p) return { page, lang };
  return null;
}

export function langOf(pathname) {
  const m = /^\/([a-z]{2})(\/|$)/.exec(pathname);
  return m && m[1] !== 'en' && LANGS.includes(m[1]) ? m[1] : 'en';
}

/** Path of a page in a language. */
export const path = (key, lang) => byKey[key][lang];

/** Full URL of a page in a language. */
export const pageURL = (key, lang) => SITE_URL + (path(key, lang) === '/' ? '/' : path(key, lang));

const esc = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

/** sitemap.xml: every indexable page in every language with its alternates. */
export function sitemap() {
  const urls = PAGES.filter((p) => !p.noindex).flatMap((p) =>
    LANGS.map((lang) =>
      [
        '  <url>',
        `    <loc>${esc(pageURL(p.key, lang))}</loc>`,
        ...LANGS.map((l) => `    <xhtml:link rel="alternate" hreflang="${l}" href="${esc(pageURL(p.key, l))}"/>`),
        `    <xhtml:link rel="alternate" hreflang="x-default" href="${esc(pageURL(p.key, 'en'))}"/>`,
        `    <lastmod>${SITE_UPDATED}</lastmod>`,
        `    <priority>${p.priority.toFixed(1)}</priority>`,
        '  </url>',
      ].join('\n'),
    ),
  );
  return ['<?xml version="1.0" encoding="UTF-8"?>', '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">', ...urls, '</urlset>', ''].join('\n');
}

/** robots.txt: open (production) or closed (staging). AI crawlers are welcome. */
export function robots(open) {
  if (!open) return 'User-agent: *\nDisallow: /\n';
  // Only the JSON API is closed, except the public API docs (linked in the footer) and the
  // OpenAPI file they load: the longer Allow rule wins over Disallow: /v1/.
  // The app (/app/) and the waitlist pages send noindex, which Google can only see
  // when it may crawl them, so they are not disallowed here.
  return ['User-agent: *', 'Allow: /', 'Allow: /v1/docs', 'Allow: /v1/openapi.json', 'Disallow: /v1/', '', `Sitemap: ${SITE_URL}/sitemap.xml`, ''].join('\n');
}

/** A value for <script type="application/ld+json">. */
export const jsonLD = (v) => JSON.stringify(v).replace(/</g, '\\u003c');

export const BRAND = brand;

/** The demo venue the live widget books on (DEMO_VENUE of the API). */
export const DEMO_VENUE = 'demo';

// Other booking systems for leisure venues, linked small in the footer
// (rel="nofollow"). Names are their own brands, not translated.
export const OTHER_SYSTEMS = [
  { name: 'CentralPlanner', url: 'https://centralplanner.de' },
  { name: 'bookingkit', url: 'https://www.bookingkit.com' },
  { name: 'Regiondo', url: 'https://www.regiondo.com' },
  { name: 'ROLLER', url: 'https://www.roller.software' },
  { name: 'Anolla', url: 'https://anolla.com' },
];

// Pages for kinds of venue, the four core ones first.
export const FOR_CORE = ['for-bowling', 'for-minigolf', 'for-activities', 'for-party'];
export const FOR_PAGES = [...FOR_CORE, 'for-escape-rooms', 'for-indoor-playgrounds', 'for-climbing', 'for-courts', 'for-karting', 'for-water-sports', 'for-tours'];
