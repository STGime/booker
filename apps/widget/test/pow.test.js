import { describe, it, expect } from 'vitest';
import { createHash } from 'node:crypto';
import { sha256, solve } from '../src/lib/pow.js';

const ref = (s) => createHash('sha256').update(s).digest('hex');

describe('robot check', () => {
  it('hashes like SHA-256', () => {
    for (const s of ['', 'abc', 'a'.repeat(55), 'a'.repeat(56), 'a'.repeat(64), 'x'.repeat(200), 'Grüße 1234', '3f9a?expires=1796770000&scope=demo49999']) {
      expect(sha256(s)).toBe(ref(s));
    }
  });
  it('finds the number', async () => {
    const salt = 'abc?expires=1&scope=demo';
    const ch = { algorithm: 'SHA-256', challenge: ref(salt + 1234), maxnumber: 5000, salt, signature: 'sig' };
    expect(await solve(ch, 500)).toEqual({ algorithm: 'SHA-256', challenge: ch.challenge, number: 1234, salt, signature: 'sig' });
  });
  it('gives up on a broken challenge', async () => {
    expect(await solve({ algorithm: 'SHA-256', challenge: 'x', maxnumber: 10, salt: 's' })).toBe(null);
    expect(await solve({ algorithm: 'MD5' })).toBe(null);
  });
  it('is fast enough', () => {
    const t0 = performance.now();
    for (let n = 0; n < 50000; n++) sha256('0123456789abcdef01234567?expires=1796770000&scope=schwarzlicht-insel' + n);
    expect(performance.now() - t0).toBeLessThan(2000);
  });
});
