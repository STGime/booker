// @vitest-environment jsdom
import { describe, it, expect, beforeEach } from 'vitest';
import { mount, flushSync, tick } from 'svelte';
import WeekStrip from '../src/WeekStrip.svelte';

const t = (k) => k;
beforeEach(() => { document.body.innerHTML = ''; });
const shown = () => [...document.querySelectorAll('.day .dd')].map((x) => x.textContent);

describe('week strip', () => {
  it('pages through the weeks with the arrows and follows a new date', async () => {
    const loads = [];
    const client = { load: async (from, to) => { loads.push([from, to]); return { days: [] }; } };
    const props = $state({ client, date: '2026-12-17', lang: 'en', t, onpick: () => {} });
    mount(WeekStrip, { target: document.body, props });
    flushSync();
    expect(shown()).toEqual(['14', '15', '16', '17', '18', '19', '20']);
    const [prev, next] = document.querySelectorAll('.arrow');
    next.click(); flushSync(); await tick();
    expect(shown()).toEqual(['21', '22', '23', '24', '25', '26', '27']);
    expect(loads.at(-1)).toEqual(['2026-12-21', '2026-12-27']);
    prev.click(); prev.click(); flushSync();
    expect(shown()).toEqual(['7', '8', '9', '10', '11', '12', '13']);
    // the day plan moves to another week: the strip follows
    props.date = '2027-01-05'; flushSync();
    expect(shown()[0]).toBe('4');
  });
});
