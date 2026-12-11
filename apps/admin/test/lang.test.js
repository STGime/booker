import { describe, it, expect } from 'vitest';
import { locale, numDate, browserLang, sitePath } from '../src/lib/lang.js';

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
