// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { mount, flushSync, tick } from 'svelte';
import MollieConnect from '../src/MollieConnect.svelte';
import { t as tr } from '../src/lib/i18n.js';

const t = (k, v) => tr('en', k, v);
async function settle() {
  for (let i = 0; i < 4; i++) { await tick(); await new Promise((r) => setTimeout(r, 0)); }
  flushSync();
}
const button = () => [...document.querySelectorAll('button')].find((b) => b.textContent.trim() === t('mollieConnect'));

beforeEach(() => { document.body.innerHTML = ''; });

describe('Mollie on plans without it', () => {
  it('Basic: the note, and the button leads to the plans', async () => {
    const client = { mollie: vi.fn(async () => ({ available: true, locked: true })), mollieConnect: vi.fn() };
    const onUpgrade = vi.fn();
    mount(MollieConnect, { target: document.body, props: { client, t, lang: 'en', tz: 'Europe/Berlin', onUpgrade } });
    await settle();
    expect(document.body.textContent).toContain(t('proMollie'));
    button().click();
    expect(onUpgrade).toHaveBeenCalled();
    expect(client.mollieConnect).not.toHaveBeenCalled();
  });
  it('demo: the button opens the prices on the website', async () => {
    const client = { mollie: vi.fn(async () => ({ available: true, locked: true })), mollieConnect: vi.fn() };
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    mount(MollieConnect, { target: document.body, props: { client, t, lang: 'de', tz: 'Europe/Berlin' } });
    await settle();
    button().click();
    expect(open).toHaveBeenCalledWith('/de/preise', '_blank', 'noopener');
    expect(client.mollieConnect).not.toHaveBeenCalled();
  });
  it('Pro: connects', async () => {
    const client = { mollie: vi.fn(async () => ({ available: true })), mollieConnect: vi.fn(async () => ({})) };
    mount(MollieConnect, { target: document.body, props: { client, t, lang: 'en', tz: 'Europe/Berlin', onUpgrade: vi.fn() } });
    await settle();
    expect(document.body.textContent).not.toContain(t('proMollie'));
    button().click();
    await settle();
    expect(client.mollieConnect).toHaveBeenCalled();
  });
});
