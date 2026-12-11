import { describe, it, expect } from 'vitest';
import { messages } from '../src/lib/i18n.js';

const vars = (s) => [...new Set(String(s).match(/\{\w+\}/g) || [])].sort();

// UC: every language is complete (German and French always), with the same
// placeholders as English.
describe('translations', () => {
  for (const [lang, m] of Object.entries(messages)) {
    if (lang === 'en') continue;
    it(`${lang} has every English key with the same placeholders`, () => {
      const missing = Object.keys(messages.en).filter((k) => !m[k]);
      expect(missing).toEqual([]);
      const extra = Object.keys(m).filter((k) => !(k in messages.en));
      expect(extra).toEqual([]);
      const wrong = Object.keys(messages.en).filter((k) => m[k] && vars(m[k]).join() !== vars(messages.en[k]).join());
      expect(wrong).toEqual([]);
    });
  }
  it('has French', () => expect(Object.keys(messages)).toContain('fr'));
});
