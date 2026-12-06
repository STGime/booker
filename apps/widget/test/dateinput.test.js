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
