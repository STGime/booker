import { describe, it, expect, vi, beforeEach } from 'vitest';
import { mount, flushSync, tick } from 'svelte';

vi.mock('../src/lib/robot.js', () => ({ solve: async (challenge) => ({ challenge, solution: {} }) }));
const { default: Widget } = await import('../src/Widget.svelte');
const de = (await import('../src/i18n/de.json')).default;

const venue = {
  id: 'v', name: 'Test Venue', timeZone: 'Europe/Berlin', defaultLang: 'de', assistant: true,
  offers: [{ id: 'bowling', name: { de: 'Bowling' }, durations: [60], minGuests: 1, maxGuests: 8, price: { perPerson: 750 }, requirements: [] }],
};
const slot = { start: '2027-01-08T14:00:00+01:00', end: '2027-01-08T15:00:00+01:00', price: 3000, deposit: 0 };

function api() {
  return vi.fn(async (url) => {
    const path = new URL(url).pathname;
    let body = {};
    if (path === '/v1/venues/v') body = venue;
    else if (path.endsWith('/availability') || path.endsWith('/suggest')) body = { slots: [] };
    else if (path.endsWith('/challenge')) body = { parameters: {} };
    else if (path.endsWith('/ask')) body = { options: [{ offer: 'bowling', guests: 4, date: '2027-01-08', duration: 60, times: [slot] }] };
    return { ok: true, status: 200, json: async () => body };
  });
}

async function settle() {
  for (let i = 0; i < 8; i++) { await tick(); await new Promise((r) => setTimeout(r, 0)); }
  flushSync();
}

beforeEach(() => { document.body.innerHTML = ''; });

describe('free-text search', () => {
  it('clears the search and its results', async () => {
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', fetch: api(), lang: 'de' } });
    await settle();
    const input = target.querySelector('.ask input');
    expect(input).not.toBeNull();
    expect([...target.querySelectorAll('button')].some((b) => b.textContent.includes(de.askClear))).toBe(false);
    input.value = 'bowling für 4 am 8. januar';
    input.dispatchEvent(new Event('input'));
    target.querySelector('.ask form').dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();
    expect(target.querySelectorAll('.proposal').length).toBe(1);
    // pick the time: a cleared search also drops the choice
    target.querySelector('.ptime').click();
    await settle();
    const clear = [...target.querySelectorAll('button')].find((b) => b.textContent.includes(de.askClear));
    expect(clear).toBeTruthy();
    clear.click();
    await settle();
    expect(target.querySelectorAll('.proposal').length).toBe(0);
    expect(target.querySelector('.ask input').value).toBe('');
    expect(document.activeElement).toBe(target.querySelector('.ask input'));
    expect([...target.querySelectorAll('button')].some((b) => b.textContent.includes(de.askContinue))).toBe(false);
  });

  it('is hidden in the admin preview once switched off there (before saving)', async () => {
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', fetch: api(), lang: 'de', draft: { texts: {}, assistantOn: false } } });
    await settle();
    expect(target.querySelector('.ask')).toBeNull();
  });
  it('shows once switched on there, though saved off', async () => {
    const target = document.body;
    const f = api();
    const off = vi.fn(async (url, init) => {
      const r = await f(url, init);
      return new URL(url).pathname === '/v1/venues/v' ? { ...r, json: async () => ({ ...venue, assistant: false }) } : r;
    });
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', fetch: off, lang: 'de', draft: { texts: {}, assistantOn: true } } });
    await settle();
    expect(target.querySelector('.ask')).not.toBeNull();
  });
});
