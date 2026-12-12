import { describe, it, expect, vi } from 'vitest';
import { pickLang, t } from '../src/lib/i18n.js';
import { money, time, today, durationKey } from '../src/lib/format.js';
import { client, ApiError } from '../src/lib/api.js';

describe('i18n', () => {
  it('defaults to English, honours venue default and attribute', () => {
    expect(pickLang('', '')).toBe('en');
    expect(pickLang('', 'de')).toBe('de');
    expect(pickLang('en', 'de')).toBe('en');
    expect(pickLang('de-AT', '')).toBe('de');
    expect(pickLang('fr', '')).toBe('fr');
    expect(pickLang('', 'fr')).toBe('fr');
    expect(pickLang('es', '')).toBe('en');
  });
  it('interpolates and falls back to English', () => {
    expect(t('de', 'confirmedText', { email: 'a@b.de' })).toBe('Wir haben eine Bestätigung an a@b.de geschickt.');
    expect(t('xx', 'book')).toBe('Book');
  });
});

describe('format', () => {
  it('formats euro per language', () => {
    expect(money(3190, 'de').replace(/\s/g, ' ')).toBe('31,90 €');
    expect(money(3190, 'en')).toBe('€31.90');
  });
  it('shows times in the venue time zone, 24h', () => {
    expect(time('2026-12-05T15:00:00Z', 'Europe/Berlin', 'en')).toBe('16:00');
    expect(time('2026-12-05T15:00:00Z', 'Europe/Berlin', 'de')).toBe('16:00');
    // 24h even where the language would default to 12h, and midnight as 00:00
    expect(time('2026-12-05T23:00:00Z', 'Europe/Berlin', 'en', '24h')).toBe('00:00');
  });
  it('can show 12-hour time when the venue asks for it', () => {
    expect(time('2026-12-05T15:30:00Z', 'Europe/Berlin', 'en', '12h')).toBe('4:30 PM');
    expect(time('2026-12-05T15:30:00Z', 'Europe/Berlin', 'de', '12h')).toBe('4:30 PM');
    expect(time('2026-12-05T23:15:00Z', 'Europe/Berlin', 'en', '12h')).toBe('12:15 AM');
  });
  it('computes today in the venue time zone', () => {
    // 23:30 UTC on 5 Dec is already 6 Dec in Berlin
    expect(today('Europe/Berlin', new Date('2026-12-05T23:30:00Z'))).toBe('2026-12-06');
  });
  it('labels durations', () => {
    expect(durationKey(120)).toEqual(['hours', { n: 2 }]);
    expect(durationKey(45)).toEqual(['minutes', { n: 45 }]);
  });
});

describe('api client', () => {
  it('builds URLs and surfaces API errors with details', async () => {
    const f = vi.fn(async (url) => ({
      ok: false, status: 409,
      json: async () => ({ error: 'unavailable', message: 'taken', details: { alternatives: [{ start: 'x' }] } }),
    }));
    const c = client('https://api.example/', 'v 1', f);
    await expect(c.book({})).rejects.toMatchObject({ status: 409, code: 'unavailable', details: { alternatives: [{ start: 'x' }] } });
    expect(f.mock.calls[0][0]).toBe('https://api.example/v1/venues/v%201/bookings');
    expect(new ApiError(500, null).code).toBe('error');
  });
});

import { phoneOk } from '../src/lib/format.js';
describe('phoneOk', () => {
  it('takes phone numbers as people write them', () => {
    for (const p of ['+49 30 1234567', '030/123 45 67', '(0)176-000000', '0301']) expect(phoneOk(p)).toBe(true);
  });
  it('refuses what is not one', () => {
    for (const p of ['2234e5r65643', 'call me', '12', '++49 1234', '49+1234']) expect(phoneOk(p)).toBe(false);
  });
});

describe('French switched off (VITE_LANG_FR unset)', () => {
  it('falls back to the venue default, then English', async () => {
    vi.resetModules();
    vi.stubEnv('VITE_LANG_FR', '');
    try {
      const i18n = await import('../src/lib/i18n.js');
      expect(i18n.languages).toEqual(['en', 'de']);
      expect(i18n.pickLang('fr', 'de')).toBe('de');
      expect(i18n.pickLang('', 'fr')).toBe('en');
    } finally {
      vi.unstubAllEnvs();
      vi.resetModules();
    }
  });
});
