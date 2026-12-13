import { describe, expect, it } from 'vitest';
import { locked, teamFull } from '../src/lib/plan.js';

describe('plan features', () => {
  const basic = { tier: 'basic', ai: false, api: false, webhooks: false, members: 5 };
  const pro = { tier: 'pro', ai: true, api: true, webhooks: true, members: 0 };
  it('locks what the plan lacks', () => {
    expect(locked(basic, 'api')).toBe(true);
    expect(locked(basic, 'ai')).toBe(true);
    expect(locked(pro, 'webhooks')).toBe(false);
    expect(locked(undefined, 'api')).toBe(false);
  });
  it('knows when the team is full', () => {
    expect(teamFull(basic, 4)).toBe(false);
    expect(teamFull(basic, 5)).toBe(true);
    expect(teamFull({ ...basic, members: 1, tier: 'trial' }, 1)).toBe(true);
    expect(teamFull(pro, 500)).toBe(false);
    expect(teamFull(null, 3)).toBe(false);
  });
});
