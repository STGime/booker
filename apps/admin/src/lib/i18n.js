import en from '../i18n/en.json';
import de from '../i18n/de.json';
import fr from '../i18n/fr.json';

export const messages = { en, de, fr };
export const languages = Object.keys(messages);

export function t(lang, key, vars = {}) {
  const s = messages[lang]?.[key] ?? messages.en[key] ?? key;
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}
