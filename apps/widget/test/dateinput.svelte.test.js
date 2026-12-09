import { describe, it, expect, afterEach } from 'vitest';
import { mount, unmount, flushSync } from 'svelte';
import DateInput from '../../../packages/dateinput/DateInput.svelte';

let app;
afterEach(() => {
  if (app) unmount(app);
  document.body.innerHTML = '';
});

function setup(props) {
  const changes = [];
  app = mount(DateInput, { target: document.body, props: { lang: 'de', today: '2026-12-05', onchange: (d) => changes.push(d), ...props } });
  flushSync();
  return { input: document.body.querySelector('input'), changes };
}

describe('DateInput', () => {
  it('shows the value as dd.mm.yyyy and takes typed dates', () => {
    const { input, changes } = setup({ value: '2026-12-05' });
    expect(input.value).toBe('05.12.2026');
    expect(input.type).toBe('text');
    input.value = '24.12.2026';
    input.dispatchEvent(new Event('input'));
    input.dispatchEvent(new Event('blur'));
    flushSync();
    expect(changes).toEqual(['2026-12-24']);
    expect(input.value).toBe('24.12.2026');
  });

  it('flags invalid or too early dates and keeps the old value', () => {
    const { input, changes } = setup({ value: '2026-12-05', min: '2026-12-05' });
    for (const bad of ['31.11.2026', '04.12.2026']) {
      input.value = bad;
      input.dispatchEvent(new Event('input'));
      input.dispatchEvent(new Event('blur'));
      flushSync();
      expect(document.body.querySelector('[role=alert]')).not.toBeNull();
      expect(input.getAttribute('aria-invalid')).toBe('true');
    }
    expect(changes).toEqual([]);
  });

  it('picks a date from a Monday-first calendar; past days are disabled', () => {
    const { input, changes } = setup({ value: '2026-12-05', min: '2026-12-05', lang: 'en' });
    document.body.querySelector('.di-open').click();
    flushSync();
    const days = [...document.body.querySelectorAll('.di-day')];
    expect(document.body.querySelector('.di-wd').textContent).toMatch(/^Mon/);
    expect(days.find((d) => d.getAttribute('aria-label').includes('4 December')).disabled).toBe(true);
    days.find((d) => d.getAttribute('aria-label').includes('18 December')).click();
    flushSync();
    expect(changes).toEqual(['2026-12-18']);
    expect(input.value).toBe('18/12/2026');
    expect(document.body.querySelector('.di-pop')).toBeNull();
  });

  it('moves with the keyboard and closes with Escape', () => {
    setup({ value: '2026-12-05' });
    document.body.querySelector('.di-open').click();
    flushSync();
    const focused = () => document.body.querySelector('[data-focus="1"]');
    focused().dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }));
    flushSync();
    expect(focused().textContent).toBe('12');
    focused().dispatchEvent(new KeyboardEvent('keydown', { key: 'PageDown', bubbles: true }));
    flushSync();
    expect(document.body.querySelector('.di-head span').textContent).toBe('Januar 2027');
    focused().dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    flushSync();
    expect(document.body.querySelector('.di-pop')).toBeNull();
  });
});

describe('DateInput review fixes', () => {
  const type = (input, s) => {
    input.value = '';
    for (const ch of s) {
      input.value += ch;
      input.dispatchEvent(new Event('input'));
      flushSync(); // effects run between keystrokes
    }
  };

  it('keeps what the user types, key by key', () => {
    const { input, changes } = setup({ value: '2026-12-05' });
    type(input, '24.12.2026');
    expect(input.value).toBe('24.12.2026');
    input.dispatchEvent(new Event('blur'));
    flushSync();
    expect(changes).toEqual(['2026-12-24']);
  });

  it('blocks form submit while the text is not a valid date', () => {
    const { input } = setup({ value: '2026-12-05', required: true });
    type(input, '31.11.2026');
    input.dispatchEvent(new Event('blur'));
    flushSync();
    expect(input.validity.valid).toBe(false);
    expect(input.getAttribute('aria-describedby')).toMatch(/^di-err-/);
    type(input, '30.11.2026');
    input.dispatchEvent(new Event('blur'));
    flushSync();
    expect(input.validity.valid).toBe(true);
  });

  it('short dates: next one for guests (future), this year for staff', () => {
    const g = setup({ value: '2026-12-10', future: true });
    type(g.input, '5.1.');
    g.input.dispatchEvent(new Event('blur'));
    flushSync();
    expect(g.changes).toEqual(['2027-01-05']);
    unmount(app);
    app = null;
    document.body.innerHTML = '';
    const s = setup({ value: '2026-12-10' });
    type(s.input, '5.12.');
    s.input.dispatchEvent(new Event('blur'));
    flushSync();
    expect(s.changes).toEqual(['2026-12-05']);
  });

  it('reformats when the language changes', async () => {
    const props = $state({ value: '2026-12-05', lang: 'de', today: '2026-12-05' });
    document.body.innerHTML = '';
    app = mount(DateInput, { target: document.body, props });
    flushSync();
    props.lang = 'en';
    flushSync();
    expect(document.body.querySelector('input').value).toBe('05/12/2026');
  });

  it('closes on a click outside; keyboard focus never lands on a disabled day', () => {
    setup({ value: '2026-12-05', min: '2026-12-05' });
    document.body.querySelector('.di-open').click();
    flushSync();
    const focused = () => document.body.querySelector('[data-focus="1"]');
    focused().dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
    flushSync();
    expect(focused().disabled).toBe(false);
    expect(focused().textContent).toBe('5');
    document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }));
    flushSync();
    expect(document.body.querySelector('.di-pop')).toBeNull();
  });
  it('steps a day back and forth with the arrow buttons, within min and max', () => {
    const { input, changes } = setup({ value: '2026-12-06', min: '2026-12-05', max: '2026-12-07', steps: true,
      labels: { open: 'Datum wählen', prev: 'Voriger Monat', next: 'Nächster Monat', prevDay: 'Vorheriger Tag', nextDay: 'Nächster Tag', invalid: 'Ungültig' } });
    const back = document.body.querySelector('button[aria-label="Vorheriger Tag"]');
    const fwd = document.body.querySelector('button[aria-label="Nächster Tag"]');
    fwd.click();
    flushSync();
    expect(input.value).toBe('07.12.2026');
    expect(fwd.disabled).toBe(true); // max reached
    back.click();
    back.click();
    flushSync();
    expect(input.value).toBe('05.12.2026');
    expect(back.disabled).toBe(true); // min reached
    expect(changes).toEqual(['2026-12-07', '2026-12-06', '2026-12-05']);
  });
  it('has no day buttons unless asked', () => {
    setup({ value: '2026-12-06' });
    expect(document.body.querySelectorAll('button')).toHaveLength(1);
  });
});
