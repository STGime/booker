// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { mount, flushSync, tick } from 'svelte';
import Billing from '../src/Billing.svelte';
import { t as tr } from '../src/lib/i18n.js';

const t = (k, v) => tr('en', k, v);
const tiers = [{ tier: 'basic', amount: 3900, currency: 'EUR' }, { tier: 'pro', amount: 5900, currency: 'EUR' }];
const view = (over) => ({ access: { state: 'open' }, plan: 'paid', tier: 'pro', subscribed: true, paidUntil: '2027-01-10T00:00:00Z', online: true,
  tiers, prices: {}, payments: [], vat: false, detailsComplete: true,
  details: { name: 'Ada', street: 'Hauptstr. 1', zip: '10115', city: 'Berlin', country: 'DE', company: '', vatId: '' }, suggest: {}, ...over });

async function settle() {
  for (let i = 0; i < 5; i++) { await tick(); await new Promise((r) => setTimeout(r, 0)); }
  flushSync();
}
const buttons = () => [...document.body.querySelectorAll('button')].map((b) => b.textContent.trim());
const click = async (text) => { [...document.body.querySelectorAll('button')].find((b) => b.textContent.trim() === text).click(); await settle(); };

beforeEach(() => { document.body.innerHTML = ''; });

describe('plan and billing', () => {
  it('on Pro: downgrade, and cancelling offers Basic first', async () => {
    const client = { billing: vi.fn(async () => view()), billingTier: vi.fn(async (x) => view({ tier: x })), billingCancel: vi.fn(async () => view({ canceledAt: '2026-12-15T00:00:00Z' })) };
    mount(Billing, { target: document.body, props: { client, t, lang: 'en' } });
    await settle();
    expect(buttons()).not.toContain('Choose Pro');
    expect(buttons()).toContain('Switch to Basic');
    expect(buttons()).not.toContain('Upgrade to Pro');
    await click('Cancel plan');
    expect(document.body.textContent).toContain('Before you cancel');
    await click('Cancel anyway');
    expect(document.body.textContent).toContain('Cancel? Everything keeps working');
    await click('Yes, cancel');
    expect(client.billingCancel).toHaveBeenCalled();
  });
  it('on Pro: the offer switches to Basic', async () => {
    const client = { billing: vi.fn(async () => view()), billingTier: vi.fn(async (x) => view({ tier: x })) };
    mount(Billing, { target: document.body, props: { client, t, lang: 'en' } });
    await settle();
    await click('Cancel plan');
    [...document.body.querySelectorAll('.confirm button')].find((b) => b.textContent.trim() === 'Switch to Basic').click();
    await settle();
    expect(client.billingTier).toHaveBeenCalledWith('basic');
    expect(document.body.textContent).toContain('you are now on Basic');
  });
  it('on Basic: upgrade (after a yes) and a plain cancel', async () => {
    const client = { billing: vi.fn(async () => view({ tier: 'basic' })), billingTier: vi.fn(async (x) => view({ tier: x })) };
    mount(Billing, { target: document.body, props: { client, t, lang: 'en' } });
    await settle();
    expect(buttons()).toContain('Upgrade to Pro');
    await click('Cancel plan');
    expect(document.body.textContent).not.toContain('Before you cancel');
    expect(document.body.textContent).toContain('Cancel? Everything keeps working');
    await click('Upgrade to Pro');
    expect(document.body.textContent).toContain('Switch to Pro now?');
    await click('Yes, switch');
    expect(client.billingTier).toHaveBeenCalledWith('pro');
  });
  it('a plan we set up: no payment for it, the higher tier to buy', async () => {
    const client = { billing: vi.fn(async () => view({ tier: 'basic', subscribed: false, paidUntil: null })) };
    mount(Billing, { target: document.body, props: { client, t, lang: 'en' } });
    await settle();
    expect(document.body.textContent).toContain('nothing to pay');
    expect(buttons()).toContain('Upgrade to Pro');
    expect(buttons()).not.toContain('Choose Basic');
  });

  it('asks who the invoices go to before paying, then goes on to pay', async () => {
    const empty = { company: '', name: '', street: '', zip: '', city: '', country: '', vatId: '' };
    const trial = view({ plan: 'trial', tier: '', subscribed: false, paidUntil: null, detailsComplete: false, details: empty,
      suggest: { company: 'Kegelwelt', street: 'Hauptstr. 1', zip: '10115', city: 'Berlin', country: 'DE' } });
    const client = {
      billing: vi.fn(async () => trial),
      billingDetails: vi.fn(async (d) => ({ ...trial, details: d, detailsComplete: true })),
      billingCheckout: vi.fn(async () => null),
    };
    mount(Billing, { target: document.body, props: { client, t, lang: 'en' } });
    await settle();
    // the form starts from the venue's name and address
    expect(document.body.querySelector('input[autocomplete="organization"]').value).toBe('Kegelwelt');
    await click('Choose Basic');
    expect(client.billingCheckout).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain('Before you pay');
    document.body.querySelector('form.details').dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();
    expect(client.billingDetails).toHaveBeenCalledWith(expect.objectContaining({ company: 'Kegelwelt', city: 'Berlin', country: 'DE' }));
    expect(client.billingCheckout).toHaveBeenCalledWith('basic', 'en');
  });
});
