import { describe, it, expect } from 'vitest';
import { formatMinutes, parseTime, hourLabel } from '../src/lib/time.js';

describe('time formatting', () => {
  it('uses 24-hour time by default', () => {
    expect(formatMinutes(16 * 60 + 30)).toBe('16:30');
    expect(formatMinutes(0)).toBe('00:00');
    expect(formatMinutes(9 * 60 + 5, '24h')).toBe('09:05');
    expect(formatMinutes(26 * 60)).toBe('02:00');
  });
  it('can show 12-hour time', () => {
    expect(formatMinutes(16 * 60 + 30, '12h')).toBe('4:30 PM');
    expect(formatMinutes(0, '12h')).toBe('12:00 AM');
    expect(formatMinutes(12 * 60, '12h')).toBe('12:00 PM');
  });
  it('labels timeline hours', () => {
    expect(hourLabel(16 * 60)).toBe('16:00');
    expect(hourLabel(16 * 60, '12h')).toBe('4 PM');
    expect(hourLabel(24 * 60)).toBe('00:00');
  });
  it('parses 24-hour input in many shapes', () => {
    expect(parseTime('16:30')).toBe(990);
    expect(parseTime('16.30')).toBe(990);
    expect(parseTime('1630')).toBe(990);
    expect(parseTime('16')).toBe(960);
    expect(parseTime('9:05')).toBe(545);
    expect(parseTime(' 07:00 ')).toBe(420);
    expect(parseTime('24:00')).toBe(1440);
  });
  it('still accepts am/pm', () => {
    expect(parseTime('4pm')).toBe(960);
    expect(parseTime('4:30 PM')).toBe(990);
    expect(parseTime('12 am')).toBe(0);
    expect(parseTime('12:15pm')).toBe(735);
    expect(parseTime('11.45 a.m.')).toBe(705);
  });
  it('rejects nonsense', () => {
    for (const s of ['', 'abc', '25:00', '16:60', '13pm', '0am', '24:30', '7:5']) expect(parseTime(s), s).toBe(null);
  });
});
