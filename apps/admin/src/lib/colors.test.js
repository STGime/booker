import { describe, it, expect } from 'vitest';
import { PALETTE, bookingColors, barBackground, barInk } from './colors.js';

const types = [
  { id: 'lane', color: '#3b82f6' },
  { id: 'table', color: '#2e9e5b' },
  { id: 'minigolf' },
  { id: 'laser', color: '#3B82F6' },
];

describe('booking colours', () => {
  it('no colours anywhere: normal bar', () => {
    expect(bookingColors(['minigolf'], types, '#5b3df5')).toEqual([]);
    expect(barBackground([])).toBe('');
  });
  it('one type: its colour', () => {
    expect(bookingColors(['lane', 'lane'], types, '#5b3df5')).toEqual(['#3b82f6']);
    expect(barBackground(['#3b82f6'])).toBe('#3b82f6');
  });
  it('a package: its types in the venue order, split in bands', () => {
    expect(bookingColors(['table', 'lane'], types, '#5b3df5')).toEqual(['#3b82f6', '#2e9e5b']);
    expect(barBackground(['#3b82f6', '#2e9e5b'])).toBe('linear-gradient(to bottom, #3b82f6 0.00% 50.00%, #2e9e5b 50.00% 100.00%)');
  });
  it('uncoloured parts of a coloured package use the fallback; equal colours once', () => {
    expect(bookingColors(['lane', 'minigolf', 'laser'], types, '#5b3df5')).toEqual(['#3b82f6', '#5b3df5']);
  });
  it('picks readable text', () => {
    expect(barInk(['#f0a33a'])).toBe('#1c1b22');
    expect(barInk(['#475a63'])).toBe('#fff');
  });
  it('palette is valid hex', () => {
    for (const c of PALETTE) expect(c).toMatch(/^#[0-9a-f]{6}$/);
  });
});
