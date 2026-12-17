// The product's languages and how each writes dates and numbers.
// French is built in only with VITE_LANG_FR=1 (the LANG_FR setting).
export const FRENCH = import.meta.env.VITE_LANG_FR === '1';
export const LANGS = FRENCH ? ['en', 'de', 'fr'] : ['en', 'de'];

const LOCALES = { en: 'en-GB', de: 'de-DE', fr: 'fr-FR' };

// locale for Intl formatting; `en` lets a caller pick its English locale.
export const locale = (lang, en = 'en-GB') => (lang in LOCALES && lang !== 'en' ? LOCALES[lang] : en);

// numDate: 05.12.2026 in German, 05/12/2026 in English and French.
export const numDate = (y, m, d, lang) => (lang === 'de' ? `${d}.${m}.${y}` : `${d}/${m}/${y}`);

// browserLang: the first of the browser's languages the product has.
export function browserLang(nav = globalThis.navigator) {
  for (const l of nav?.languages?.length ? nav.languages : [nav?.language]) {
    const base = String(l || '').slice(0, 2).toLowerCase();
    if (LANGS.includes(base)) return base;
  }
  return 'en';
}

// langName: the language's name in its own language, for pickers.
export const langName = (l) => ({ en: 'English', de: 'Deutsch', fr: 'Français' })[l] || l;

// sitePath: the website's start page in a language.
export const sitePath = (lang) => (lang !== 'en' && LANGS.includes(lang) ? `/${lang}` : '/');

// pricingPath: the website's pricing page in a language (apps/site site.js).
export const pricingPath = (lang) => ({ de: '/de/preise', fr: '/fr/tarifs' })[LANGS.includes(lang) ? lang : 'en'] || '/pricing';

// helpPath: the website's help guides in a language (apps/site site.js).
export const helpPath = (lang) => ({ de: '/de/hilfe', fr: '/fr/aide' })[LANGS.includes(lang) ? lang : 'en'] || '/help';

// dayTitle names a day (YYYY-MM-DD) in full for the day plan, e.g.
// "Thursday, 17 December 2026" / "Donnerstag, 17. Dezember 2026".
export const dayTitle = (iso, lang) =>
  new Intl.DateTimeFormat(locale(lang), { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${iso}T12:00:00Z`));
