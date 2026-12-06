<script>
  // A date field that looks the same in every browser: dd.mm.yyyy (de) or
  // dd/mm/yyyy (en), typed or picked from a Monday-first calendar. The value
  // is YYYY-MM-DD. Replaces <input type="date">, which follows the browser
  // locale (mm/dd/yyyy in en-US).
  import { format, parse, pattern, monthGrid, monthTitle, weekdays, addDays, addMonths, longDate, partsOf } from './date.js';

  let {
    value = $bindable(''),
    lang = 'en',
    min = '',
    max = '',
    today = '',
    required = false,
    label = '',
    labels = { open: 'Choose date', prev: 'Previous month', next: 'Next month', invalid: 'Not a valid date' },
    onchange = undefined,
    id = undefined,
  } = $props();

  let text = $state(format(value, lang));
  let bad = $state(false);
  let open = $state(false);
  let focus = $state(value || today);
  let wrap;

  // outside changes (‹ › buttons, other code) update the text
  $effect(() => {
    const v = value;
    if (parse(text, today) !== v) text = format(v, lang);
  });

  const allowed = (d) => (!min || d >= min) && (!max || d <= max);

  function set(d) {
    bad = false;
    text = format(d, lang);
    if (d !== value) {
      value = d;
      onchange?.(d);
    }
  }

  function commit() {
    if (!text.trim() && !required) {
      bad = false;
      return;
    }
    const d = parse(text, today || value);
    if (d && allowed(d)) set(d);
    else bad = true;
  }

  function toggle() {
    open = !open;
    focus = value || today || min || new Date().toISOString().slice(0, 10);
    if (open) queueMicrotask(() => wrap?.querySelector('[data-focus="1"]')?.focus());
  }

  function pick(d) {
    if (!allowed(d)) return;
    set(d);
    open = false;
    wrap?.querySelector('input')?.focus();
  }

  function key(e) {
    const moves = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 };
    if (moves[e.key]) focus = addDays(focus, moves[e.key]);
    else if (e.key === 'PageUp') focus = addMonths(focus, -1);
    else if (e.key === 'PageDown') focus = addMonths(focus, 1);
    else if (e.key === 'Enter' || e.key === ' ') pick(focus);
    else if (e.key === 'Escape') {
      open = false;
      wrap?.querySelector('input')?.focus();
    } else return;
    e.preventDefault();
    queueMicrotask(() => wrap?.querySelector('[data-focus="1"]')?.focus());
  }

  const grid = $derived(open && partsOf(focus) ? monthGrid(focus) : []);
</script>

<span class="di" bind:this={wrap}>
  <input
    {id}
    type="text"
    inputmode="numeric"
    autocomplete="off"
    placeholder={pattern(lang)}
    aria-label={label || undefined}
    aria-invalid={bad}
    {required}
    bind:value={text}
    onblur={commit}
    onkeydown={(e) => e.key === 'Enter' && (e.preventDefault(), commit())}
  />
  <button type="button" class="di-open" aria-label={labels.open} aria-expanded={open} onclick={toggle}>
    <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path fill="currentColor" d="M4 1h1v2h6V1h1v2h2.5v12h-13V3H4V1zm-2.5 5v8h13V6h-13z" /></svg>
  </button>
  {#if bad}<span class="di-err" role="alert">{labels.invalid}</span>{/if}
  {#if open}
    <div class="di-pop" role="dialog" aria-label={label || labels.open}>
      <div class="di-head">
        <button type="button" aria-label={labels.prev} onclick={() => (focus = addMonths(focus, -1))}>‹</button>
        <span aria-live="polite">{monthTitle(focus, lang)}</span>
        <button type="button" aria-label={labels.next} onclick={() => (focus = addMonths(focus, 1))}>›</button>
      </div>
      <div class="di-grid" role="grid">
        {#each weekdays(lang) as w}<span class="di-wd" role="columnheader">{w}</span>{/each}
        {#each grid as c (c.date)}
          <button
            type="button"
            role="gridcell"
            class="di-day"
            class:out={!c.inMonth}
            class:sel={c.date === value}
            class:today={c.date === today}
            disabled={!allowed(c.date)}
            tabindex={c.date === focus ? 0 : -1}
            data-focus={c.date === focus ? '1' : '0'}
            aria-label={longDate(c.date, lang)}
            aria-selected={c.date === value}
            onclick={() => pick(c.date)}
            onkeydown={key}>{c.day}</button>
        {/each}
      </div>
    </div>
  {/if}
</span>

<style>
  .di { position: relative; display: inline-flex; align-items: center; gap: 4px; }
  .di input { width: 8.5em; font-variant-numeric: tabular-nums; }
  .di input[aria-invalid='true'] { border-color: #c62828; }
  .di-open { display: inline-flex; align-items: center; justify-content: center; min-width: 36px; min-height: 36px; padding: 0; background: none; border: 1px solid var(--di-border, #d6d3e0); border-radius: 8px; color: inherit; cursor: pointer; }
  .di-err { position: absolute; top: 100%; left: 0; font-size: 0.75rem; color: #c62828; white-space: nowrap; }
  .di-pop { position: absolute; top: calc(100% + 4px); left: 0; z-index: 30; background: var(--di-bg, #fff); color: var(--di-fg, #1d1b26); border: 1px solid var(--di-border, #d6d3e0); border-radius: 10px; padding: 8px; box-shadow: 0 8px 24px rgba(0, 0, 0, 0.15); width: 17.5em; }
  .di-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 6px; font-weight: 600; }
  .di-head button { background: none; border: 0; font-size: 1.2rem; min-width: 32px; min-height: 32px; cursor: pointer; color: inherit; }
  .di-grid { display: grid; grid-template-columns: repeat(7, 1fr); gap: 2px; text-align: center; }
  .di-wd { font-size: 0.7rem; opacity: 0.7; padding: 2px 0; }
  .di-day { min-height: 32px; border: 0; border-radius: 6px; background: none; color: inherit; cursor: pointer; font-variant-numeric: tabular-nums; }
  .di-day:hover:not(:disabled) { background: var(--di-hover, rgba(91, 61, 245, 0.12)); }
  .di-day.out { opacity: 0.45; }
  .di-day.today { outline: 1px solid var(--di-accent, #5b3df5); }
  .di-day.sel { background: var(--di-accent, #5b3df5); color: var(--di-on-accent, #fff); }
  .di-day:disabled { opacity: 0.25; cursor: default; }
</style>
