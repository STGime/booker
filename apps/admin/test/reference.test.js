import { describe, it, expect } from 'vitest';
import { reference, refQuery } from '../src/lib/reference.js';

describe('booking references', () => {
  it('is the start of the id in capitals', () => {
    expect(reference('e6eae1e4aa01bb02cc03dd04')).toBe('E6EAE1E4');
    expect(reference('cp0011aabbccdd')).toBe('CP0011AA');
    expect(reference(undefined)).toBe('');
  });
  it('normalises what was typed', () => {
    expect(refQuery(' #e6ea-e1e4 ')).toBe('E6EAE1E4');
    expect(refQuery('E6EA E1E4')).toBe('E6EAE1E4');
    expect(refQuery('e6e')).toBe('');
    expect(refQuery('e6eae1e4*')).toBe('');
  });
});
