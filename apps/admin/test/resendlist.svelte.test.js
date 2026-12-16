// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { mount, flushSync } from 'svelte';
import ResendList from '../src/ResendList.svelte';
import { t as tr } from '../src/lib/i18n.js';

const t = (k, v) => tr('de', k, v);
beforeEach(() => { document.body.innerHTML = ''; });

describe('resend e-mails list', () => {
  it('shows one list item per e-mail with a heading', () => {
    const onsend = vi.fn();
    mount(ResendList, { target: document.body, props: { kinds: ['confirmation', 'request_accepted', 'changed', 'reminder'], t, onsend } });
    flushSync();
    expect(document.querySelector('.resend h4').textContent).toBe('Erneut senden');
    const items = [...document.querySelectorAll('.resend ul > li')];
    expect(items.map((li) => li.textContent.trim())).toEqual(['Buchungsbestätigung', 'Anfrage bestätigt', 'Buchung geändert', 'Erinnerung']);
    items[2].querySelector('button').click();
    expect(onsend).toHaveBeenCalledWith('changed');
  });

  it('renders nothing without e-mails', () => {
    mount(ResendList, { target: document.body, props: { kinds: [], t, onsend: () => {} } });
    flushSync();
    expect(document.querySelector('.resend')).toBeNull();
  });
});
