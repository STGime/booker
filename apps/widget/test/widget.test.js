import { describe, it, expect, vi, beforeEach } from 'vitest';
import { mount, flushSync, tick } from 'svelte';
import Widget from '../src/Widget.svelte';
import en from '../src/i18n/en.json';

const venue = {
  id: 'v', name: 'Test Venue', timeZone: 'Europe/Berlin', defaultLang: 'en',
  offers: [
    { id: 'kids-party', name: { en: "Kids' party", de: 'Kindergeburtstag' }, durations: [60, 120], minGuests: 4, maxGuests: 24,
      price: { perPerson: 1250, deposit: 5000 }, requirements: [] },
  ],
};
const slot = (h) => ({ start: `2026-12-05T${h}:00:00+01:00`, end: `2026-12-05T${h + 2}:00:00+01:00`, price: 22500, deposit: 5000 });

function api(over = {}) {
  const calls = [];
  const f = vi.fn(async (url, init = {}) => {
    calls.push([url, init]);
    const path = new URL(url).pathname;
    let body;
    if (path === '/v1/venues/v') body = over.venue ?? venue;
    else if (path.endsWith('/availability')) body = { slots: over.slots ?? [slot(15), slot(16)] };
    else if (path.endsWith('/suggest')) body = { slots: [slot(18)] };
    else if (path.endsWith('/quote') && over.quoteFails) return { ok: false, status: 500, json: async () => ({ error: 'internal' }) };
    else if (path.endsWith('/quote') && !init.body.includes('categories')) body = { lines: [], total: 22500, deposit: 5000 };
    else if (path.endsWith('/quote')) {
      const q = JSON.parse(init.body);
      const kids = q.selection.categories?.kids ?? 0, adults = q.selection.categories?.adults ?? 0;
      const lines = [{ kind: 'category', id: 'kids', name: { en: 'Kids' }, quantity: kids, amount: kids * 1250 }, { kind: 'category', id: 'adults', name: { en: 'Adults' }, quantity: adults, amount: adults * 1590 }];
      if (q.selection.addOns?.snacks) lines.push({ kind: 'addon', id: 'snacks', name: { en: 'Snacks' }, quantity: q.selection.addOns.snacks, amount: q.selection.addOns.snacks * 1490 });
      body = { lines, total: lines.reduce((a, l) => a + l.amount, 0), deposit: 5000 };
    }
    else if (path.endsWith('/bookings')) {
      if (over.bookConflict) return { ok: false, status: 409, json: async () => ({ error: 'unavailable', details: { alternatives: [slot(18)] } }) };
      const b = JSON.parse(init.body);
      body = { id: 'b1', manageToken: 'tok', status: 'pending_payment', holdExpires: new Date(Date.now() + 10 * 60000).toISOString(), email: b.email, guests: b.guests, start: b.start, end: slot(16).end, deposit: 5000 };
    } else if (path.endsWith('/pay')) body = { id: 'b1', status: 'confirmed', email: 'g@example.com', guests: 9, start: slot(16).start, end: slot(16).end };
    return { ok: true, status: 200, json: async () => body };
  });
  return { f, calls };
}

async function settle() {
  for (let i = 0; i < 6; i++) { await tick(); await new Promise((r) => setTimeout(r, 0)); }
  flushSync();
}

const btn = (root, text) => [...root.querySelectorAll('button')].find((b) => b.textContent.trim() === text);

beforeEach(() => { document.body.innerHTML = ''; });

describe('widget', () => {
  it('pays the deposit with Mollie and picks the booking up on the way back', async () => {
    const { f, calls } = api();
    let paid = false;
    const f2 = vi.fn(async (url, init) => {
      const path = new URL(url).pathname;
      if (path.endsWith('/pay')) return { ok: true, status: 200, json: async () => ({ checkoutUrl: 'https://www.mollie.com/checkout/tr_1' }) };
      if (path === '/v1/bookings/b1') {
        const st = paid ? 'confirmed' : 'pending_payment';
        paid = true; // the webhook arrives while the widget asks
        return { ok: true, status: 200, json: async () => ({ id: 'b1', venueId: 'v', offerId: 'kids-party', status: st, email: 'g@example.com', guests: 9, start: slot(16).start, end: slot(16).end, deposit: 5000 }) };
      }
      return f(url, init);
    });
    // back from Mollie
    sessionStorage.setItem('booking-widget.pay.b1', 'tok');
    history.replaceState(null, '', '/buchen?x=1&paid_booking=b1');
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', fetch: f2 } });
    await settle();
    await vi.advanceTimersByTimeAsync(2100);
    await settle();
    vi.useRealTimers();
    expect(target.textContent).toContain(en.confirmedTitle);
    expect(location.search).toBe('?x=1'); // the marker is gone
    expect(sessionStorage.getItem('booking-widget.pay.b1')).toBeNull();
    // the guest view was asked with the manage token
    const asked = f2.mock.calls.find(([u]) => new URL(u).pathname === '/v1/bookings/b1');
    expect(asked[1].headers['X-Manage-Token']).toBe('tok');
    expect(calls.length).toBeGreaterThan(0);
  });

  it('without online payment it books without "pay now" and shows the bank details', async () => {
    const tr = { holder: 'Schwarzlicht GmbH', iban: 'DE89 3704 0044 0532 0130 00', amount: 5000, due: '2026-12-11T23:00:00Z', reference: 'B1', chosen: true };
    const { f } = api({ venue: { ...venue, payLater: true } });
    const f2 = vi.fn(async (url, init) => {
      const r = await f(url, init);
      if (new URL(url).pathname.endsWith('/bookings')) {
        const b = await r.json();
        return { ...r, json: async () => ({ ...b, holdExpires: null, transfer: tr }) };
      }
      return r;
    });
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', fetch: f2 } });
    await settle();
    btn(target, '16:00').click();
    await settle();
    expect(target.textContent).not.toContain(en.deposit);
    expect(target.textContent).toContain(en.depositLater);
    expect(btn(target, en.book)).toBeTruthy();
    expect(btn(target, en.bookAndPay)).toBeFalsy();
    target.querySelector('input[autocomplete="name"]').value = 'Stefan';
    target.querySelector('input[autocomplete="name"]').dispatchEvent(new Event('input'));
    target.querySelector('input[type="email"]').value = 'g@example.com';
    target.querySelector('input[type="email"]').dispatchEvent(new Event('input'));
    target.querySelector('form').dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();
    expect(target.textContent).toContain(en.transferChosenTitle);
    expect(target.textContent).toContain('DE89 3704 0044 0532 0130 00');
    expect(btn(target, en.payNow)).toBeFalsy();
  });

  it('books the birthday in one go and pays the deposit', async () => {
    const { f, calls } = api();
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', fetch: f } });
    await settle();
    expect(target.textContent).toContain(en.title);
    // only times from the API are shown
    expect([...target.querySelectorAll('.slot')].map((b) => b.textContent)).toEqual(['15:00', '16:00']);
    // 9 guests: stepper from 4 → 9
    for (let i = 0; i < 5; i++) target.querySelector(`button[aria-label="${en.more}"]`).click();
    btn(target, '2 h').click();
    await settle();
    const lastAvail = calls.filter(([u]) => u.includes('/availability')).at(-1)[0];
    expect(lastAvail).toContain('guests=9');
    expect(lastAvail).toContain('duration=120');
    btn(target, '16:00').click();
    await settle();
    target.querySelector('input[autocomplete="name"]').value = 'Stefan';
    target.querySelector('input[autocomplete="name"]').dispatchEvent(new Event('input'));
    target.querySelector('input[type="email"]').value = 'g@example.com';
    target.querySelector('input[type="email"]').dispatchEvent(new Event('input'));
    target.querySelector('form').dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();
    const bookCall = calls.find(([u]) => u.endsWith('/bookings'));
    const sent = JSON.parse(bookCall[1].body);
    expect(sent).toMatchObject({ offer: 'kids-party', guests: 9, duration: 120, start: '2026-12-05T16:00:00+01:00', name: 'Stefan', email: 'g@example.com', lang: 'en' });
    expect(target.textContent).toContain(en.pendingTitle);
    expect(target.textContent).toContain('held for 10 minutes');
    btn(target, en.payNow).click();
    await settle();
    expect(target.textContent).toContain(en.confirmedTitle);
  });

  it('shows alternatives when the day is full', async () => {
    const { f } = api({ slots: [] });
    mount(Widget, { target: document.body, props: { api: 'https://api.example', venue: 'v', fetch: f } });
    await settle();
    expect(document.body.textContent).toContain(en.noSlots);
    expect(document.body.textContent).toContain(en.alternatives);
  });

  it('uses German when asked', async () => {
    const { f } = api();
    mount(Widget, { target: document.body, props: { api: 'https://api.example', venue: 'v', lang: 'de', fetch: f } });
    await settle();
    expect(document.body.textContent).toContain('Jetzt buchen');
    expect(document.body.textContent).toContain('Kindergeburtstag');
  });

  it('validates contact details before calling the API', async () => {
    const { f, calls } = api();
    mount(Widget, { target: document.body, props: { api: 'https://api.example', venue: 'v', fetch: f } });
    await settle();
    btn(document.body, '15:00').click();
    await settle();
    document.querySelector('form').dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();
    expect(document.body.textContent).toContain(en.required);
    expect(calls.some(([u]) => u.endsWith('/bookings'))).toBe(false);
  });
});

describe('kids/adult prices and add-ons', () => {
  it('counts kids and adults, orders add-ons and sends the selection', async () => {
    const catVenue = structuredClone(venue);
    catVenue.offers[0].price.categories = [
      { id: 'kids', name: { en: 'Kids' }, perPerson: 1250 },
      { id: 'adults', name: { en: 'Adults' }, perPerson: 1590 },
    ];
    catVenue.offers[0].addOns = [
      { id: 'snacks', name: { en: 'Snack platter' }, price: 1490, max: 3 },
      { id: 'drinks', name: { en: 'Soft drink' }, price: 290, perPerson: true },
    ];
    const { f, calls } = api();
    const f2 = vi.fn((url, init) => (new URL(url).pathname === '/v1/venues/v' ? Promise.resolve({ ok: true, status: 200, json: async () => catVenue }) : f(url, init)));
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', fetch: f2 } });
    await settle();
    // starts with all guests as kids (min 4)
    const steppers = [...target.querySelectorAll('.stepper')];
    expect(steppers[0].querySelector('output').textContent).toBe('4');
    for (let i = 0; i < 3; i++) steppers[0].querySelector(`button[aria-label="${en.more}"]`).click(); // 7 kids
    for (let i = 0; i < 2; i++) steppers[1].querySelector(`button[aria-label="${en.more}"]`).click(); // 2 adults
    await settle();
    const addonStepper = target.querySelector('.addon .stepper');
    addonStepper.querySelector(`button[aria-label="${en.more}"]`).click();
    await settle();
    expect(target.textContent).toContain('€134.20'); // 7×12.50 + 2×15.90 + 14.90
    btn(target, '15:00').click();
    await settle();
    expect(target.querySelector('.lines').textContent).toContain('1 × Snacks');
    target.querySelector('input[autocomplete="name"]').value = 'Stefan';
    target.querySelector('input[autocomplete="name"]').dispatchEvent(new Event('input'));
    target.querySelector('input[type="email"]').value = 'g@example.com';
    target.querySelector('input[type="email"]').dispatchEvent(new Event('input'));
    target.querySelector('form').dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();
    const sent = JSON.parse(calls.find(([u]) => u.endsWith('/bookings'))[1].body);
    expect(sent.guests).toBe(9);
    expect(sent.selection).toEqual({ categories: { kids: 7, adults: 2 }, addOns: { snacks: 1 } });
  });
});

describe('price safety', () => {
  it('does not let the guest pick a time while the price is unknown', async () => {
    const { f, calls } = api({ quoteFails: true });
    mount(Widget, { target: document.body, props: { api: 'https://api.example', venue: 'v', fetch: f } });
    await settle();
    expect(document.body.textContent).toContain(en.priceUnavailable);
    const slots = [...document.querySelectorAll('.slot')];
    expect(slots.length).toBeGreaterThan(0);
    expect(slots.every((b) => b.disabled)).toBe(true);
    slots[0].click();
    await settle();
    expect(document.querySelector('form')).toBe(null);
    expect(calls.some(([u]) => u.endsWith('/bookings'))).toBe(false);
  });
});

describe('manage booking (guest)', () => {
  const later = (h) => new Date(Date.now() + h * 3600e3).toISOString();
  function manageApi(over = {}) {
    const calls = [];
    let booking = { id: 'b1', venueId: 'v', offerId: 'kids-party', status: 'confirmed', guests: 6, start: slot(16).start, end: slot(16).end,
      duration: 120, price: 7500, deposit: 0, changeDeadline: later(48), cancelDeadline: later(24), ...over.booking };
    const f = vi.fn(async (url, init = {}) => {
      calls.push([url, init]);
      const u = new URL(url);
      if (u.pathname === '/v1/venues/v') return { ok: true, status: 200, json: async () => venue };
      if (u.pathname.endsWith('/availability')) {
        // the guest's own booking is excluded when the token is sent
        const own = u.searchParams.get('booking') === 'b1' && init.headers?.['X-Manage-Token'] === 'tok';
        return { ok: true, status: 200, json: async () => ({ slots: own ? [slot(15), slot(16), slot(18)] : [slot(15), slot(18)] }) };
      }
      if (u.pathname.endsWith('/quote')) return { ok: true, status: 200, json: async () => ({ lines: [], total: 7500, deposit: 0 }) };
      if (u.searchParams.has('token')) throw new Error('token must not be in the URL');
      if (init.headers?.['X-Manage-Token'] !== 'tok') return { ok: false, status: 403, json: async () => ({ error: 'forbidden' }) };
      if (u.pathname === '/v1/bookings/b1' && init.method === 'GET') return { ok: true, status: 200, json: async () => booking };
      if (u.pathname === '/v1/bookings/b1' && init.method === 'PATCH') {
        if (over.changeFails) return { ok: false, status: 409, json: async () => ({ error: over.changeFails }) };
        const b = JSON.parse(init.body);
        booking = { ...booking, start: b.start, end: slot(18).end, guests: b.guests ?? booking.guests };
        return { ok: true, status: 200, json: async () => booking };
      }
      if (u.pathname === '/v1/bookings/b1/cancel') {
        booking = { ...booking, status: 'cancelled', refundDue: over.refund || 0 };
        return { ok: true, status: 200, json: async () => booking };
      }
      throw new Error(`unexpected ${init.method} ${url}`);
    });
    return { f, calls };
  }

  it('shows the booking, deadlines and moves it to a new time', async () => {
    const { f, calls } = manageApi();
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', booking: 'b1', token: 'tok', fetch: f } });
    await settle();
    expect(target.textContent).toContain(en.yourBooking);
    expect(target.textContent).toContain('16:00');
    expect(target.querySelector('.deadlines').textContent).not.toMatch(/AM|PM/);
    btn(target, en.changeBooking).click();
    await settle();
    // its own time is offered too
    expect([...target.querySelectorAll('.slot')].map((b) => b.textContent)).toEqual(['15:00', '16:00', '18:00']);
    [...target.querySelectorAll('.slot')][2].click();
    await settle();
    expect(target.textContent).toContain(en.newTotal);
    await settle();
    [...target.querySelectorAll('button')].find((b) => b.textContent.startsWith('Move to')).click();
    await settle();
    const patch = calls.find(([, i]) => i.method === 'PATCH');
    expect(JSON.parse(patch[1].body)).toMatchObject({ start: slot(18).start, duration: 120, guests: 6 });
    expect(target.querySelector('.summary').textContent).toContain('18:00');
    expect(target.textContent).toContain('Moved to');
  });

  it('cancels and shows the refund', async () => {
    const { f, calls } = manageApi({ booking: { deposit: 5000 }, refund: 5000 });
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', booking: 'b1', token: 'tok', fetch: f } });
    await settle();
    btn(target, en.cancelBooking).click();
    await settle();
    // asks inside the widget first; "keep" does nothing
    btn(target, en.keepBooking).click();
    await settle();
    expect(calls.some(([u]) => u.includes('/cancel'))).toBe(false);
    btn(target, en.cancelBooking).click();
    await settle();
    btn(target, en.yesCancel).click();
    await settle();
    expect(target.textContent).toContain(en.cancelledText);
    expect(target.textContent).toContain('50.00');
  });

  it('disables change and cancel after the deadlines', async () => {
    const past = new Date(Date.now() - 3600e3).toISOString();
    const { f } = manageApi({ booking: { changeDeadline: past, cancelDeadline: past } });
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', booking: 'b1', token: 'tok', fetch: f } });
    await settle();
    expect(btn(target, en.changeBooking).disabled).toBe(true);
    expect(btn(target, en.cancelBooking).disabled).toBe(true);
    expect(target.textContent).toContain(en.changeClosed);
  });

  it('says when the venue takes no changes or cancellations online', async () => {
    const { f } = manageApi({ booking: { changeDeadline: undefined, cancelDeadline: undefined } });
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', booking: 'b1', token: 'tok', fetch: f } });
    await settle();
    expect(target.textContent).toContain(en.changeOffline);
    expect(target.textContent).toContain(en.cancelOffline);
    expect(btn(target, en.changeBooking)).toBeUndefined();
    expect(btn(target, en.cancelBooking)).toBeUndefined();
  });

  it('only lets the guest change what the venue allows', async () => {
    const { f, calls } = manageApi({ booking: { fixed: ['time', 'guests'] } });
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', booking: 'b1', token: 'tok', fetch: f } });
    await settle();
    btn(target, en.changeBooking).click();
    await settle();
    expect(target.querySelector('.stepper')).toBe(null);
    expect([...target.querySelectorAll('.manage .label')].map((l) => l.textContent)).not.toContain(en.date);
    // only its own start time
    expect([...target.querySelectorAll('.slot')].map((b) => b.textContent)).toEqual(['16:00']);
    [...target.querySelectorAll('.slot')][0].click();
    await settle();
    [...target.querySelectorAll('button')].find((b) => b.textContent.startsWith('Move to')).click();
    await settle();
    const body = JSON.parse(calls.find(([, i]) => i.method === 'PATCH')[1].body);
    expect(body.guests).toBeUndefined();
    expect(body.start).toBe(slot(16).start);
  });

  it('explains a too-late change from the server', async () => {
    const { f, calls } = manageApi({ changeFails: 'too_late' });
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', booking: 'b1', token: 'tok', fetch: f } });
    await settle();
    btn(target, en.changeBooking).click();
    await settle();
    [...target.querySelectorAll('.slot')][0].click();
    await settle();
    [...target.querySelectorAll('button')].find((b) => b.textContent.startsWith('Move to')).click();
    await settle();
    expect(target.textContent).toContain(en.tooLate);
    // and it re-reads the booking from the server
    expect(calls.filter(([u, i]) => u.endsWith('/v1/bookings/b1') && i.method === 'GET').length).toBe(2);
  });

  it('rejects a wrong link', async () => {
    const { f } = manageApi();
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', booking: 'b1', token: 'nope', fetch: f } });
    await settle();
    expect(target.textContent).toContain(en.manageNotFound);
  });
});

describe('manage link', () => {
  it('lives in the fragment, is claimed by one widget of its venue and removed from the address bar', async () => {
    const { readLink, linkFor, _reset } = await import('../src/lib/manage.js');
    _reset();
    const link = linkFor('b1', 'sec', 'v', { href: 'https://venue.example/book?x=1' });
    expect(link).toBe('https://venue.example/book?x=1#booking=b1&token=sec&venue=v');
    const loc = { hash: '#booking=b1&token=sec&venue=v', pathname: '/book', search: '?x=1' };
    const replaced = [];
    const hist = { state: null, replaceState: (_s, _t, url) => replaced.push(url) };
    expect(readLink('other-venue', loc, hist)).toBe(null); // another venue's widget
    expect(readLink('v', loc, hist)).toEqual({ id: 'b1', token: 'sec', venue: 'v' });
    expect(replaced).toEqual(['/book?x=1']);
    expect(readLink('v', loc, hist)).toBe(null); // a second widget of the same venue
    _reset();
  });

  it('keeps the manage link after paying the deposit', async () => {
    const { f } = api();
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', fetch: f } });
    await settle();
    [...target.querySelectorAll('.slot')][1].click();
    await settle();
    target.querySelector('input[autocomplete=name]').value = 'Pat';
    target.querySelector('input[autocomplete=name]').dispatchEvent(new Event('input'));
    target.querySelector('input[type=email]').value = 'pat@example.com';
    target.querySelector('input[type=email]').dispatchEvent(new Event('input'));
    target.querySelector('form').dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();
    btn(target, en.payNow).click();
    await settle();
    expect(target.textContent).toContain(en.confirmedTitle);
    expect(target.querySelector('.keep a')?.getAttribute('href')).toContain('#booking=b1&token=tok');
  });
});

describe('offers filter and venue theme', () => {
  const two = { ...venue, offers: [...venue.offers, { ...venue.offers[0], id: 'bowling', name: { en: 'Bowling lane', de: 'Bowlingbahn' } }] };
  const twoApi = () => vi.fn(async (url) => {
    const u = new URL(url);
    if (u.pathname === '/v1/venues/v') return { ok: true, status: 200, json: async () => two };
    if (u.pathname.endsWith('/availability')) return { ok: true, status: 200, json: async () => ({ slots: [] }) };
    return { ok: true, status: 200, json: async () => ({ slots: [], lines: [], total: 0, deposit: 0 }) };
  });

  it('shows only the listed offers', async () => {
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', offers: 'bowling', fetch: twoApi() } });
    await settle();
    expect(target.textContent).toContain('Bowling lane');
    expect(target.textContent).not.toContain("Kids' party");
  });

  it('ignores an offers filter that matches nothing', async () => {
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', offers: 'nope', fetch: twoApi() } });
    await settle();
    expect(target.textContent).toContain('Bowling lane');
    expect(target.textContent).toContain("Kids' party");
  });

  it("applies the venue's theme as defaults and its mode unless the page sets one", async () => {
    const themed = { ...venue, theme: { mode: 'dark', primary: '#ff0066', radius: 4, font: 'serif', line: 'red;x:y' } };
    const f = vi.fn(async (url) => {
      const u = new URL(url);
      if (u.pathname === '/v1/venues/v') return { ok: true, status: 200, json: async () => themed };
      if (u.pathname.endsWith('/availability')) return { ok: true, status: 200, json: async () => ({ slots: [] }) };
      return { ok: true, status: 200, json: async () => ({ slots: [], lines: [], total: 0, deposit: 0 }) };
    });
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', fetch: f } });
    await settle();
    const root = target.querySelector('.w');
    expect(root.classList.contains('dark')).toBe(true);
    expect(root.getAttribute('style')).toContain('--v-primary: #ff0066');
    expect(root.getAttribute('style')).toContain('--v-radius: 4px');
    expect(root.getAttribute('style')).toContain('Georgia');
    expect(root.getAttribute('style')).not.toContain('red;'); // only #rrggbb gets through
    document.body.innerHTML = '';
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', theme: 'light', fetch: f } });
    await settle();
    expect(target.querySelector('.w').classList.contains('dark')).toBe(false);
    // dark colours are not used in the forced light mode (radius and font are)
    expect(target.querySelector('.w').getAttribute('style')).not.toContain('--v-primary');
    expect(target.querySelector('.w').getAttribute('style')).toContain('--v-radius: 4px');
  });

  it('manages a booking whose offer is filtered out of this widget', async () => {
    const booking = { id: 'b1', venueId: 'v', offerId: 'kids-party', status: 'confirmed', guests: 6, start: slot(16).start, end: slot(16).end,
      duration: 120, price: 7500, deposit: 0, date: '2026-12-05', changeDeadline: new Date(Date.now() + 864e5).toISOString(), cancelDeadline: new Date(Date.now() + 864e5).toISOString() };
    const f = vi.fn(async (url) => {
      const u = new URL(url);
      if (u.pathname === '/v1/venues/v') return { ok: true, status: 200, json: async () => two };
      if (u.pathname === '/v1/bookings/b1') return { ok: true, status: 200, json: async () => booking };
      return { ok: true, status: 200, json: async () => ({ slots: [slot(15)], lines: [], total: 0, deposit: 0 }) };
    });
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', offers: 'bowling', booking: 'b1', token: 'tok', fetch: f } });
    await settle();
    expect(target.querySelector('.summary').textContent).toContain("Kids' party");
    btn(target, en.changeBooking).click();
    await settle();
    expect(target.querySelectorAll('.slot').length).toBe(1);
  });
});

describe('many start times', () => {
  it('shows the first five, then more on request', async () => {
    const hours = [10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22];
    const { f } = api({ slots: hours.map(slot) });
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', fetch: f } });
    await settle();
    const times = () => [...target.querySelectorAll('.slot')].map((b) => b.textContent);
    expect(times()).toEqual(['10:00', '11:00', '12:00', '13:00', '14:00']);
    const more = () => target.querySelector('.more-times');
    expect(more().textContent).toBe(en.moreTimes.replace('{n}', '8'));
    more().click();
    await settle();
    expect(times()).toHaveLength(13);
    expect(more()).toBeNull();
    // the keyboard lands on the first new time
    expect(document.activeElement.textContent).toBe('15:00');
  });
  it('shows no button when five or fewer', async () => {
    const { f } = api({ slots: [15, 16, 17, 18, 19].map(slot) });
    const target = document.body;
    mount(Widget, { target, props: { api: 'https://api.example', venue: 'v', fetch: f } });
    await settle();
    expect(target.querySelectorAll('.slot')).toHaveLength(5);
    expect(target.querySelector('.more-times')).toBeNull();
  });
});

describe('own widget texts', () => {
  it('uses the venue wording in its language, the default elsewhere', async () => {
    venue.theme = { texts: { title: { en: 'Reserve a lane' }, chooseOffer: { en: '  ', de: 'Was darf es sein?' } } };
    try {
      const { f } = api();
      mount(Widget, { target: document.body, props: { api: 'https://api.example', venue: 'v', fetch: f } });
      await settle();
      expect(document.querySelector('header h2').textContent).toContain('Reserve a lane');
      expect(document.body.textContent).toContain(en.chooseOffer); // blank = default
      document.body.innerHTML = '';
      mount(Widget, { target: document.body, props: { api: 'https://api.example', venue: 'v', lang: 'de', fetch: f } });
      await settle();
      expect(document.body.textContent).toContain('Was darf es sein?');
      expect(document.querySelector('header h2').textContent).not.toContain('Reserve a lane');
    } finally {
      delete venue.theme;
    }
  });
  it('the admin preview shows draft texts before saving', async () => {
    const { f } = api();
    mount(Widget, { target: document.body, props: { api: 'https://api.example', venue: 'v', fetch: f, draft: { texts: { title: { en: 'Draft title' } } } } });
    await settle();
    expect(document.querySelector('header h2').textContent).toContain('Draft title');
  });
});

describe('pictures', () => {
  it('shows the logo and offer photos from the API, never other addresses', async () => {
    venue.theme = { logo: '0123456789abcdef0123.png' };
    venue.offers[0].picture = '0123456789abcdef0123.jpg';
    try {
      const { f } = api();
      mount(Widget, { target: document.body, props: { api: 'https://api.example/', venue: 'v', fetch: f } });
      await settle();
      expect(document.querySelector('img.logo').getAttribute('src')).toBe('https://api.example/v1/venues/v/pictures/0123456789abcdef0123.png');
      expect(document.querySelector('img.logo').getAttribute('alt')).toBe('Test Venue');
      expect(document.querySelector('.offer img.ophoto').getAttribute('src')).toBe('https://api.example/v1/venues/v/pictures/0123456789abcdef0123.jpg');
      document.body.innerHTML = '';
      venue.theme = { logo: 'https://evil.example/x.png' };
      venue.offers[0].picture = '../x.jpg';
      mount(Widget, { target: document.body, props: { api: 'https://api.example', venue: 'v', fetch: f } });
      await settle();
      expect(document.querySelector('img')).toBeNull();
    } finally {
      delete venue.theme;
      delete venue.offers[0].picture;
    }
  });
  it('the admin preview shows a draft logo and photo before saving', async () => {
    const { f } = api();
    mount(Widget, { target: document.body, props: { api: 'https://api.example', venue: 'v', fetch: f, draft: { logo: 'aaaaaaaaaaaaaaaaaaaa.png', pictures: { 'kids-party': 'bbbbbbbbbbbbbbbbbbbb.jpg' } } } });
    await settle();
    expect(document.querySelector('img.logo').getAttribute('src')).toContain('aaaaaaaaaaaaaaaaaaaa.png');
    expect(document.querySelector('.ophoto').getAttribute('src')).toContain('bbbbbbbbbbbbbbbbbbbb.jpg');
  });
});

describe('own booking button text', () => {
  it('is used also when a deposit is due (the amount is shown above it)', async () => {
    const { f } = api();
    mount(Widget, { target: document.body, props: { api: 'https://api.example', venue: 'v', fetch: f, draft: { texts: { book: { en: 'Rocket' } } } } });
    await settle();
    btn(document.body, '15:00').click();
    await settle();
    const submit = document.querySelector('form button[type="submit"]');
    expect(submit.textContent).toBe('Rocket');
    expect(document.body.textContent).toContain(en.deposit);
  });
});
