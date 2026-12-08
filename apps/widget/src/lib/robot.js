// The robot check in front of the free-text search: ALTCHA (altcha.org,
// open source), solved here with its own library against our API's
// challenge. No third party, no cookie. The browser's own PBKDF2
// (crypto.subtle) needs https, which every booking page has.
import { solveChallenge } from 'altcha-lib';
import { deriveKey } from 'altcha-lib/algorithms/web/pbkdf2';

/** Solves a challenge from GET …/challenge; resolves to the proof for /ask. */
export async function solve(challenge, timeout = 60_000) {
  const solution = await solveChallenge({ challenge, deriveKey, timeout });
  if (!solution) throw new Error('robot check not solved');
  return { challenge, solution };
}
