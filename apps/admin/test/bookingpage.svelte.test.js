// @vitest-environment jsdom
import { describe, it, expect, beforeEach } from 'vitest';
import { mount, flushSync, tick } from 'svelte';
import BookingPage from '../src/BookingPage.svelte';
import { t as tr } from '../src/lib/i18n.js';

const t = (k, v) => tr('en', k, v);
async function settle() {
  for (let i = 0; i < 3; i++) { await tick(); await new Promise((r) => setTimeout(r, 0)); }
  flushSync();
}
function show(props) {
  const box = $state({ page: props.page });
  mount(BookingPage, { target: document.body, props: { t, api: 'https://staging.example/', venueId: 'my venue', ...props,
    get page() { return box.page; }, set page(v) { box.page = v; } } });
  return box;
}
const text = () => document.body.textContent;

beforeEach(() => { document.body.innerHTML = ''; });

describe('booking page settings', () => {
  it('switching on asks to save first, then shows the link to share', async () => {
    const box = show({ page: undefined, savedOn: false });
    await settle();
    expect(document.querySelector('textarea')).toBeNull();
    document.querySelector('input[type=checkbox]').click();
    await settle();
    expect(box.page).toEqual({ on: true });
    expect(text()).toContain(t('bookingPageSaveFirst'));
    expect(document.querySelector('input[readonly]')).toBeNull();
    expect(text()).toContain(t('bookingPageNoLogo'));
    expect(text()).toContain(t('bookingPageNoContact'));
    expect(text()).toContain(t('bookingPageManage'));
  });

  it('saved: the link, and the notices are kept when switched off', async () => {
    const box = show({ page: { on: true, imprint: 'Insel GmbH' }, savedOn: true, logo: 'a.png', contact: { city: 'Berlin' }, manageUrl: 'https://venue.example/book' });
    await settle();
    expect(document.querySelector('input[readonly]').value).toBe('https://staging.example/book/my%20venue');
    expect(document.querySelector('a[target=_blank]').getAttribute('href')).toBe('https://staging.example/book/my%20venue');
    expect(text()).not.toContain(t('bookingPageNoLogo'));
    expect(text()).not.toContain(t('bookingPageNoContact'));
    expect(text()).not.toContain(t('bookingPageManage'));
    const [imprint, privacy] = document.querySelectorAll('textarea');
    expect(imprint.value).toBe('Insel GmbH');
    privacy.value = 'We care.';
    privacy.dispatchEvent(new Event('input', { bubbles: true }));
    await settle();
    expect(box.page).toEqual({ on: true, imprint: 'Insel GmbH', privacy: 'We care.' });
    document.querySelector('input[type=checkbox]').click();
    await settle();
    expect(box.page).toEqual({ on: false, imprint: 'Insel GmbH', privacy: 'We care.' });
  });
});
