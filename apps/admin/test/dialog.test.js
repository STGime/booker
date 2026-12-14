import { describe, it, expect } from 'vitest';
import { ask, answer, dialog } from '../src/lib/dialog.svelte.js';

describe('confirmation dialog', () => {
  it('opens with the question and resolves to the answer', async () => {
    const p = ask('Delete it?', { ok: 'Delete' });
    expect(dialog.open).toBe(true);
    expect(dialog.message).toBe('Delete it?');
    expect(dialog.ok).toBe('Delete');
    answer(true);
    expect(await p).toBe(true);
    expect(dialog.open).toBe(false);
  });
  it('cancels the open question when a new one comes', async () => {
    const first = ask('A?');
    const second = ask('B?');
    expect(await first).toBe(false);
    expect(dialog.message).toBe('B?');
    answer(false);
    expect(await second).toBe(false);
  });
});
