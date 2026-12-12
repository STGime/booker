import { describe, it, expect, vi, beforeEach } from 'vitest';
import { mount, flushSync, tick } from 'svelte';
import Launcher from '../src/Launcher.svelte';

const venue = { id: 'v', name: 'Test Venue', timeZone: 'Europe/Berlin', defaultLang: 'de', offers: [], theme: { primary: '#ff2bd6', mode: 'light' } };
const fetchV = (v = venue) => vi.fn(async () => ({ ok: true, status: 200, json: async () => v }));
async function settle() {
  for (let i = 0; i < 6; i++) { await tick(); await new Promise((r) => setTimeout(r, 0)); }
  flushSync();
}
beforeEach(() => { document.body.innerHTML = ''; });

describe('button mode', () => {
  it('shows a button in the venue language and colour, the widget only after a click', async () => {
    mount(Launcher, { target: document.body, props: { api: 'https://api.example', venue: 'v', fetch: fetchV() } });
    await settle();
    const b = document.querySelector('button.launch');
    expect(b.textContent).toBe('Jetzt buchen');
    expect(document.querySelector('.launcher').getAttribute('style')).toContain('--v-primary: #ff2bd6');
    expect(document.querySelector('dialog .w')).toBeNull();
    b.click();
    await settle();
    expect(document.querySelector('dialog .w')).not.toBeNull();
  });
  it('uses the label attribute, else the venue heading', async () => {
    mount(Launcher, { target: document.body, props: { api: 'https://api.example', venue: 'v', label: 'Bahn sichern', fetch: fetchV() } });
    await settle();
    expect(document.querySelector('button.launch').textContent).toBe('Bahn sichern');
    document.body.innerHTML = '';
    mount(Launcher, { target: document.body, props: { api: 'https://api.example', venue: 'v', lang: 'en', fetch: fetchV({ ...venue, theme: { texts: { title: { en: 'Reserve a lane' } } } }) } });
    await settle();
    expect(document.querySelector('button.launch').textContent).toBe('Reserve a lane');
  });
  it('floats when asked', async () => {
    mount(Launcher, { target: document.body, props: { api: 'https://api.example', venue: 'v', mode: 'floating', fetch: fetchV() } });
    await settle();
    expect(document.querySelector('button.launch').classList.contains('floating')).toBe(true);
  });
});
