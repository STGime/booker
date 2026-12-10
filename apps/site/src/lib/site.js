// The website's pages, their addresses in both languages, and what is
// built from them (sitemap, robots.txt, alternates). English at /, German
// under /de with German slugs.
import brand from '../../../../packages/brand/brand.json';

/**
 * The site's own address. In the built HTML a placeholder that the web
 * server replaces with the real one; in the browser the page's origin.
 */
export const SITE_URL = import.meta.env.SSR || typeof location === 'undefined' ? 'https://site.invalid' : location.origin;
export const LANGS = ['en', 'de'];

/**
 * Every page: key, English and German path, sitemap priority. noindex
 * pages are left out of the sitemap and carry <meta name="robots">.
 */
export const PAGES = [
  { key: 'home', en: '/', de: '/de', priority: 1 },
  { key: 'features', en: '/features', de: '/de/funktionen', priority: 0.9 },
  { key: 'why', en: '/why', de: '/de/vorteile', priority: 0.8 },
  { key: 'pricing', en: '/pricing', de: '/de/preise', priority: 0.9 },
  { key: 'eu', en: '/eu-data', de: '/de/daten-in-der-eu', priority: 0.8 },
  { key: 'compare', en: '/compare', de: '/de/vergleich', priority: 0.8 },
  { key: 'vs-a', en: '/compare/provider-a', de: '/de/vergleich/anbieter-a', priority: 0.7 },
  { key: 'vs-b', en: '/compare/provider-b', de: '/de/vergleich/anbieter-b', priority: 0.7 },
  { key: 'vs-c', en: '/compare/provider-c', de: '/de/vergleich/anbieter-c', priority: 0.7 },
  { key: 'for-bowling', en: '/for/bowling', de: '/de/fuer/bowling', priority: 0.8 },
  { key: 'for-minigolf', en: '/for/minigolf', de: '/de/fuer/minigolf', priority: 0.7 },
  { key: 'for-activities', en: '/for/laser-tag-escape-rooms', de: '/de/fuer/lasertag-escape-rooms', priority: 0.7 },
  { key: 'for-party', en: '/for/party-venues', de: '/de/fuer/partyraeume', priority: 0.7 },
  { key: 'contact', en: '/contact', de: '/de/kontakt', priority: 0.4 },
  { key: 'legal-notice', en: '/legal-notice', de: '/de/impressum', priority: 0.2 },
  { key: 'privacy', en: '/privacy', de: '/de/datenschutz', priority: 0.2 },
  { key: 'terms', en: '/terms', de: '/de/agb', priority: 0.2 },
  { key: 'dpa', en: '/dpa', de: '/de/avv', priority: 0.2 },
  { key: 'confirm', en: '/waitlist/confirm', de: '/de/warteliste/bestaetigen', noindex: true },
];

/** When the words of the site last changed (sitemap lastmod); set by hand. */
export const SITE_UPDATED = '2026-12-10';

export const byKey = Object.fromEntries(PAGES.map((p) => [p.key, p]));

/** The page and language behind a path ("/de/preise" → pricing, de). */
export function pageOf(pathname) {
  const p = pathname.replace(/\/+$/, '') || '/';
  for (const page of PAGES) for (const lang of LANGS) if (page[lang] === p) return { page, lang };
  return null;
}

export function langOf(pathname) {
  return /^\/de(\/|$)/.test(pathname) ? 'de' : 'en';
}

/** Path of a page in a language. */
export const path = (key, lang) => byKey[key][lang];

/** Full URL of a page in a language. */
export const pageURL = (key, lang) => SITE_URL + (path(key, lang) === '/' ? '/' : path(key, lang));

const esc = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

/** sitemap.xml: every indexable page in both languages with its alternates. */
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
  return ['User-agent: *', 'Allow: /', 'Disallow: /app/', 'Disallow: /v1/', 'Disallow: /waitlist/', 'Disallow: /de/warteliste/', '', `Sitemap: ${SITE_URL}/sitemap.xml`, ''].join('\n');
}

/** A value for <script type="application/ld+json">. */
export const jsonLD = (v) => JSON.stringify(v).replace(/</g, '\\u003c');

export const BRAND = brand;

/** The demo venue the live widget books on (DEMO_VENUE of the API). */
export const DEMO_VENUE = 'demo';
