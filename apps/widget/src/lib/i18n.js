import en from '../i18n/en.json';
import de from '../i18n/de.json';
import fr from '../i18n/fr.json';

export const messages = { en, de, fr };
export const languages = Object.keys(messages);

// English is the product default; a venue may set its own default, and the
// embedding page may force one with the `lang` attribute.
export function pickLang(attr, venueDefault) {
  for (const l of [attr, venueDefault]) {
    const base = (l || '').toLowerCase().slice(0, 2);
    if (messages[base]) return base;
  }
  return 'en';
}

export function t(lang, key, vars = {}) {
  const s = messages[lang]?.[key] ?? messages.en[key] ?? key;
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}
