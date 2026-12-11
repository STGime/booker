import { describe, it, expect } from 'vitest';
import { format, parse, pattern, monthGrid, addMonths, weekdays, monthTitle } from '../../../packages/dateinput/date.js';

describe('date fields', () => {
  it('shows dd.mm.yyyy in German and dd/mm/yyyy in English', () => {
    expect(format('2026-12-05', 'de')).toBe('05.12.2026');
    expect(format('2026-12-05', 'en')).toBe('05/12/2026');
    expect(format('', 'de')).toBe('');
  });

  it('shows dd/mm/yyyy in French, with a French placeholder and names', () => {
    expect(format('2026-12-05', 'fr')).toBe('05/12/2026');
    expect(pattern('fr')).toBe('jj/mm/aaaa');
    expect(monthTitle('2026-12-15', 'fr')).toBe('décembre 2026');
    expect(weekdays('fr')[0]).toMatch(/^lun/);
  });
  it('accepts common ways of typing a date', () => {
    for (const s of ['5.12.2026', '05.12.2026', '5/12/2026', '5-12-26', '2026-12-05', ' 05.12.2026 ']) expect(parse(s)).toBe('2026-12-05');
    expect(parse('5.12.', '2026-11-01')).toBe('2026-12-05');
    expect(parse('5.1.', '2026-12-20')).toBe('2027-01-05'); // short date in the past → next year
    for (const s of ['31.11.2026', '29.2.2026', '12/31/2026', 'abc', '', '5.12.']) expect(parse(s)).toBe('');
    expect(parse('29.2.2028')).toBe('2028-02-29');
  });
  it('builds a Monday-first month grid', () => {
    const g = monthGrid('2026-12-15');
    expect(g).toHaveLength(42);
    expect(g[0]).toMatchObject({ date: '2026-11-30', inMonth: false }); // 1 Dec 2026 is a Tuesday
    expect(g[1]).toMatchObject({ date: '2026-12-01', day: 1, inMonth: true });
    expect(weekdays('de')[0]).toMatch(/^Mo/);
    expect(weekdays('en')[6]).toMatch(/^Sun/);
    expect(monthTitle('2026-12-15', 'de')).toBe('Dezember 2026');
  });
  it('moves by months without overflowing short months', () => {
    expect(addMonths('2026-01-31', 1)).toBe('2026-02-28');
    expect(addMonths('2026-01-15', -1)).toBe('2025-12-15');
  });
});
