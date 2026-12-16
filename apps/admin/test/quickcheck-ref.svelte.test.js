// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { mount, flushSync, tick } from 'svelte';
import QuickCheck from '../src/QuickCheck.svelte';
import { t as tr } from '../src/lib/i18n.js';

const t = (k, v) => tr('en', k, v);
async function settle() {
  for (let i = 0; i < 4; i++) { await tick(); await new Promise((r) => setTimeout(r, 0)); }
  flushSync();
}
const venue = { offers: [{ id: 'bowling', name: { en: 'Bowling' }, durations: [60], minGuests: 1 }] };
const b1 = { id: 'e6eae1e4aa', name: 'Stefan', date: '2026-12-16', status: 'confirmed' };
const b2 = { id: 'e6eae1e4bb', name: 'Heike', date: '2027-01-02', status: 'cancelled' };

function show(byReference) {
  const onopen = vi.fn();
  const client = { check: vi.fn(async () => ({ fits: false, sameDay: [], otherDays: [] })), byReference: vi.fn(byReference) };
  mount(QuickCheck, { target: document.body, props: { client, venue, t, lang: 'en', tz: 'Europe/Berlin', today: '2026-12-16', dateLabels: {}, errText: (e) => e.message, onopen } });
  return { client, onopen };
}
async function search(text) {
  const input = document.querySelector('form.ref input');
  input.value = text;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  await settle();
  document.querySelector('form.ref button').click();
  await settle();
}

beforeEach(() => { document.body.innerHTML = ''; });

describe('quick check: booking number', () => {
  it('one match opens the booking', async () => {
    const { client, onopen } = show(async () => [b1]);
    await settle();
    await search(' #e6ea-e1e4 ');
    expect(client.byReference).toHaveBeenCalledWith('E6EAE1E4');
    expect(onopen).toHaveBeenCalledWith(b1);
    expect(document.querySelector('form.ref input').value).toBe('');
  });
  it('none, several and nonsense', async () => {
    let res = [];
    const { onopen } = show(async () => res);
    await settle();
    await search('ZZZZ0000');
    expect(document.body.textContent).toContain(t('qcRefNone', { ref: 'ZZZZ0000' }));
    res = [b1, b2];
    await search('E6EAE1E4');
    const chips = [...document.querySelectorAll('.refres .chip')];
    expect(chips.map((c) => c.textContent)).toEqual([expect.stringContaining('Stefan'), expect.stringContaining('Cancelled')]);
    chips[1].click();
    expect(onopen).toHaveBeenCalledWith(b2);
    await search('x*');
    expect(document.body.textContent).toContain(t('qcRefInvalid'));
  });
});
