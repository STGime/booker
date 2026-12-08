import { describe, it, expect } from 'vitest';
import { createChallenge, verifySolution } from 'altcha-lib';
import { deriveKey } from 'altcha-lib/algorithms/pbkdf2';
import { solve } from '../src/lib/robot.js';

describe('robot check', () => {
  it('solves a challenge the way the API checks it', async () => {
    const secret = 'test-secret-test-secret-test-secret';
    const challenge = await createChallenge({
      algorithm: 'PBKDF2/SHA-256', cost: 5000, keyLength: 32, counter: 30, deriveKey,
      hmacSignatureSecret: secret, data: { venue: 'demo' },
    });
    const proof = await solve(JSON.parse(JSON.stringify(challenge)));
    expect(proof.solution.counter).toBe(30);
    const res = await verifySolution({ challenge: proof.challenge, solution: proof.solution, deriveKey, hmacSignatureSecret: secret });
    expect(res.verified).toBe(true);
  });
  it('gives up on a challenge it cannot solve', async () => {
    const challenge = { parameters: { algorithm: 'PBKDF2/SHA-256', nonce: '00', salt: '00', cost: 1, keyLength: 32, keyPrefix: 'ffffffffffff' } };
    await expect(solve(challenge, 50)).rejects.toThrow();
  });
});
