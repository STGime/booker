import { describe, it, expect } from 'vitest';
import { minToTime, timeToMin, windowFromTimes, windowFromMinutes, eurosToCents, centsToEuros, uniqueId, describeError, weekdayName, isDirty, fillOffer, setChangeable, toCSV, newTimePrice, setTimePriceKind, timePriceKind, toggleDay, timePriceSummary, namesFor } from '../src/lib/config.js';
import { t } from '../src/lib/i18n.js';

describe('config helpers', () => {
  it('formats minutes as clock times, also past midnight', () => {
    expect(minToTime(0)).toBe('00:00');
    expect(minToTime(16 * 60 + 15)).toBe('16:15');
    expect(minToTime(26 * 60)).toBe('02:00');
  });
  it('turns a closing time before the opening time into the next day', () => {
    expect(timeToMin('11:00')).toBe(660);
    expect(windowFromTimes('11:00', '24:00')).toEqual({ from: 660, to: 1440 });
    expect(windowFromTimes('11:00', '00:00')).toEqual({ from: 660, to: 1440 });
    expect(windowFromTimes('18:00', '02:00')).toEqual({ from: 1080, to: 1560 });
    expect(windowFromTimes('14:00', '22:00')).toEqual({ from: 840, to: 1320 });
    expect(windowFromMinutes(1080, 120)).toEqual({ from: 1080, to: 1560 });
    expect(windowFromMinutes(660, 1440)).toEqual({ from: 660, to: 1440 });
  });
  it('converts euros and cents both ways, accepting comma', () => {
    expect(eurosToCents('31,90')).toBe(3190);
    expect(eurosToCents('12.5')).toBe(1250);
    expect(eurosToCents('')).toBe(0);
    expect(centsToEuros(3190)).toBe('31.90');
    expect(centsToEuros(0)).toBe('0.00');
  });
  it('makes unique ids from names', () => {
    expect(uniqueId('Bowlingbahn 7', ['lane-1'])).toBe('bowlingbahn-7');
    expect(uniqueId('Lane 1', ['lane-1'])).toBe('lane-1-2');
    expect(uniqueId('Kinder-Geburtstag & Bowling!', [])).toBe('kinder-geburtstag-bowling');
    expect(uniqueId('Süße Party', [])).toBe('susse-party');
    expect(uniqueId('', ['item'])).toBe('item-2');
  });
  it('names weekdays in the UI language', () => {
    expect(weekdayName(1, 'en')).toBe('Monday');
    expect(weekdayName(0, 'de')).toBe('Sonntag');
  });
  it('describes coded validation errors with names, not ids', () => {
    const venue = {
      resourceTypes: [{ id: 'lane', name: { en: 'Bowling lane', de: 'Bowlingbahn' } }],
      resources: [{ id: 'lane-1', typeId: 'lane', name: '1' }],
      offers: [{ id: 'bowling', name: { en: 'Bowling', de: 'Bowling' } }],
    };
    const err = { code: 'too_few_resources', args: { offer: 'bowling', type: 'lane', max: 36, needed: 6, have: 5 } };
    expect(describeError(err, venue, 'en', (k, v) => t('en', k, v))).toBe('Bowling: 36 guests need 6 × Bowling lane, but there are only 5.');
    expect(describeError(err, venue, 'de', (k, v) => t('de', k, v))).toBe('Bowling: 36 Personen brauchen 6 × Bowlingbahn, es gibt aber nur 5.');
    const w = { code: 'invalid_window', args: { kind: 'hours', day: 1, from: 1320, to: 600 } };
    expect(describeError(w, venue, 'en', (k, v) => t('en', k, v))).toBe('Opening hours Monday: 22:00–10:00 is not a valid time window (5-minute steps, end after start).');
  });
  it('detects unsaved changes', () => {
    expect(isDirty({ a: [1, 2] }, { a: [1, 2] })).toBe(false);
    expect(isDirty({ a: [1, 2] }, { a: [2, 1] })).toBe(true);
  });
});

describe('unsaved changes', () => {
  it('ignores key order and undefined fields', async () => {
    const { isDirty } = await import('../src/lib/config.js');
    expect(isDirty({ theme: { primary: '#ff0000', font: 'serif' } }, { theme: { font: 'serif', primary: '#ff0000' } })).toBe(false);
    expect(isDirty({ theme: { mode: '', font: undefined } }, { theme: { mode: '' } })).toBe(false);
    expect(isDirty({ theme: { primary: '#ff0000' } }, { theme: {} })).toBe(true);
    expect(isDirty({ a: [1, 2] }, { a: [2, 1] })).toBe(true);
  });
});

describe('fillOffer', () => {
  it('gives a new offer every field the editor shows', () => {
    const o = fillOffer({ id: 'x', name: { en: 'X', de: 'X' }, requirements: [{ typeId: 'lane' }], durations: [60], minGuests: 1, maxGuests: 6 });
    expect(o.price).toMatchObject({ perPerson: 0, perBooking: 0, perHour: false, perUnit: 0, deposit: 0, categories: [] });
    expect(o.addOns).toEqual([]);
    expect(o.policy).toEqual({ changeUntil: 0, cancelUntil: 0, refundUntil: 0, noRefund: false, noChange: false, noCancel: false, fixed: [] });
    expect(o.requirements[0]).toMatchObject({ offset: 0, duration: 0, count: { fixed: 1 } });
    expect(o.requestOnly).toBe(false);
  });
  it('keeps what an offer already has', () => {
    const o = fillOffer({ requirements: [], price: { perPerson: 900, categories: [{ id: 'kid' }] }, policy: { cancelUntil: 24 } });
    expect(o.price.perPerson).toBe(900);
    expect(o.price.categories).toHaveLength(1);
    expect(o.policy.cancelUntil).toBe(24);
  });
});

describe('toCSV', () => {
  it('keeps formulas as text and suits German Excel', () => {
    const csv = toCSV(['a', 'b'], [['=HYPERLINK("x")', '+1'], ['ä"b', null], ['-x@y.de', '@z']]);
    expect(csv.startsWith('﻿"a";"b"\r\n')).toBe(true);
    expect(csv).toContain(`"'=HYPERLINK(""x"")";"'+1"`);
    expect(csv).toContain('"ä""b";""');
    expect(csv).toContain(`"'-x@y.de";"'@z"`);
  });
});

describe('setChangeable', () => {
  it('fixes and frees parts of a booking, in a stable order', () => {
    const p = { fixed: [] };
    setChangeable(p, 'guests', false);
    setChangeable(p, 'time', false);
    expect(p.fixed).toEqual(['time', 'guests']);
    setChangeable(p, 'guests', false);
    expect(p.fixed).toEqual(['time', 'guests']);
    setChangeable(p, 'time', true);
    expect(p.fixed).toEqual(['guests']);
  });
});

describe('prices by time in the offer editor', () => {
  it('fillOffer gives time prices their fields', () => {
    const o = fillOffer({ requirements: [], timePrices: [{ id: 'afternoon', percent: -20 }] });
    expect(o.timePrices[0]).toMatchObject({ days: [], from: 0, to: 0, dateFrom: '', dateTo: '', percent: -20, perPerson: 0 });
    expect(fillOffer({ requirements: [] }).timePrices).toEqual([]);
  });
  it('a new one: Monday to Thursday afternoons, 10 % off', () => {
    const tp = newTimePrice({ en: 'Afternoon price', de: 'Nachmittagspreis', fr: 'Prix après-midi' }, ['afternoon-price']);
    expect(tp).toMatchObject({ id: 'afternoon-price-2', days: [1, 2, 3, 4], from: 14 * 60, to: 17 * 60, percent: -10, perPerson: 0 });
    // not active until staff confirm it
    expect(tp.off).toBe(true);
    // each language gets its own name, not the English one three times
    expect(tp.name).toEqual({ en: 'Afternoon price', de: 'Nachmittagspreis', fr: 'Prix après-midi' });
  });
  it('switching between percent and an amount per person keeps one of them', () => {
    const tp = { percent: -20, perPerson: 0 };
    setTimePriceKind(tp, 'perPerson');
    expect(tp).toEqual({ percent: 0, perPerson: -200 });
    setTimePriceKind(tp, 'percent');
    expect(tp).toEqual({ percent: -10, perPerson: 0 });
    expect(timePriceKind({ percent: 0, perPerson: 500 })).toBe('perPerson');
    expect(timePriceKind({ percent: -5, perPerson: 0 })).toBe('percent');
  });
  it('a new name in every language, from each language\'s own texts', () => {
    const messages = { en: { newAddOn: 'Add-on' }, de: { newAddOn: 'Extra' }, fr: {} };
    expect(namesFor('newAddOn', messages)).toEqual({ en: 'Add-on', de: 'Extra', fr: 'Add-on' });
  });
  it('a summary says when it applies and what it does', () => {
    const t = (k, a = {}) => ({ timePriceEveryDay: 'every day', timePriceFromTime: `from ${a.time}`, timePricePerPersonAmount: `${a.amount} € per person`, timePriceDates: `${a.from} to ${a.to}` })[k];
    const base = { days: [1, 2, 3, 4], from: 14 * 60, to: 17 * 60, dateFrom: '', dateTo: '', percent: -10, perPerson: 0 };
    expect(timePriceSummary(base, 'en', '24h', t)).toBe('Mo–Th · 14:00–17:00 · −10\u00a0%');
    expect(timePriceSummary(base, 'de', '24h', t)).toBe('Mo–Do · 14:00–17:00 · −10\u00a0%');
    expect(timePriceSummary({ ...base, days: [5, 6], from: 18 * 60, to: 0, percent: 0, perPerson: 500 }, 'en', '12h', t)).toBe('Fr, Sa · from 6:00 PM · +5.00 € per person');
    expect(timePriceSummary({ ...base, days: [], percent: 15, dateFrom: '2027-02-01', dateTo: '2027-02-07' }, 'de', '24h', t)).toBe('every day · 14:00–17:00 · +15\u00a0% · 01.02.2027 to 07.02.2027');
    expect(timePriceSummary({ ...base, days: [1, 3, 5] }, 'en', '24h', t)).toBe('Mo, We, Fr · 14:00–17:00 · −10\u00a0%');
  });
  it('weekdays toggle and stay in order', () => {
    const tp = { days: [1, 4] };
    toggleDay(tp, 2);
    expect(tp.days).toEqual([1, 2, 4]);
    toggleDay(tp, 1);
    expect(tp.days).toEqual([2, 4]);
  });
});
