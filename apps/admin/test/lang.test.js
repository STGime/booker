import { describe, it, expect, vi } from 'vitest';
import { locale, numDate, browserLang, sitePath, dayTitle } from '../src/lib/lang.js';

describe('languages', () => {
  it('formats per language', () => {
    expect(locale('fr')).toBe('fr-FR');
    expect(locale('de')).toBe('de-DE');
    expect(locale('en', 'en-IE')).toBe('en-IE');
    expect(locale('xx')).toBe('en-GB');
    expect(numDate('2026', '12', '05', 'de')).toBe('05.12.2026');
    expect(numDate('2026', '12', '05', 'fr')).toBe('05/12/2026');
  });
  it('picks the first browser language the product has', () => {
    expect(browserLang({ languages: ['fr-BE', 'nl'] })).toBe('fr');
    expect(browserLang({ languages: ['nl-NL', 'de-AT'] })).toBe('de');
    expect(browserLang({ language: 'es-ES' })).toBe('en');
  });
  it('links the website in the language', () => {
    expect(sitePath('fr')).toBe('/fr');
    expect(sitePath('de')).toBe('/de');
    expect(sitePath('en')).toBe('/');
  });
});

describe('French switched off (VITE_LANG_FR unset)', () => {
  it('offers only English and German', async () => {
    vi.resetModules();
    vi.stubEnv('VITE_LANG_FR', '');
    try {
      const lang = await import('../src/lib/lang.js');
      const i18n = await import('../src/lib/i18n.js');
      expect(lang.FRENCH).toBe(false);
      expect(lang.LANGS).toEqual(['en', 'de']);
      expect(lang.browserLang({ languages: ['fr-FR', 'de'] })).toBe('de');
      expect(lang.sitePath('fr')).toBe('/');
      expect(i18n.languages).toEqual(['en', 'de']);
    } finally {
      vi.unstubAllEnvs();
      vi.resetModules();
    }
  });
});

describe('the day plan title', () => {
  it('names the weekday and the full date', () => {
    expect(dayTitle('2026-12-17', 'en')).toBe('Thursday, 17 December 2026');
    expect(dayTitle('2026-12-17', 'de')).toBe('Donnerstag, 17. Dezember 2026');
    expect(dayTitle('2026-12-17', 'fr')).toBe('jeudi 17 décembre 2026');
  });
});
