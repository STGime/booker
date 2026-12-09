<script>
  // A date field that looks the same in every browser: dd.mm.yyyy (de) or
  // dd/mm/yyyy (en), typed or picked from a Monday-first calendar. The value
  // is YYYY-MM-DD. Replaces the browser's date input, which follows the
  // browser locale (mm/dd/yyyy in en-US).
  import { untrack } from 'svelte';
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
    // future: a short date like "5.1." means the next 5 January (guests);
    // otherwise this year's (staff looking at past days too)
    future = false,
    // steps: ‹ › buttons beside the field for the day before and after,
    // to look through the days without opening the calendar
    steps = false,
  } = $props();

  let text = $state(untrack(() => format(value, lang)));
  let bad = $state(false);
  let open = $state(false);

  // Keep the calendar on screen on narrow phones: shift it left when it
  // would stick out on the right (never past the left edge).
  function fit(node) {
    const r = node.getBoundingClientRect();
    const over = r.right - (document.documentElement.clientWidth - 8);
    if (over > 0) node.style.left = `${-Math.min(over, Math.max(0, r.left - 8))}px`;
  }
  let focus = $state(untrack(() => value || today));
  let wrap = $state();
  let input = $state();
  const errId = `di-err-${Math.random().toString(36).slice(2, 9)}`;

  // Only outside changes of value (‹ › buttons, other code) or of the
  // language rewrite the text, never the user's typing.
  let shown = untrack(() => [value, lang]);
  $effect(() => {
    const v = value, l = lang;
    if (v === shown[0] && l === shown[1]) return;
    shown = [v, l];
    untrack(() => {
      text = format(v, l);
      setBad(false);
    });
  });

  const allowed = (d) => (!min || d >= min) && (!max || d <= max);
  const clamp = (d) => (min && d < min ? min : max && d > max ? max : d);

  function setBad(b) {
    bad = b;
    input?.setCustomValidity?.(b ? labels.invalid : ''); // blocks form submit
  }

  function set(d) {
    setBad(false);
    text = format(d, lang);
    shown = [d, lang];
    if (d !== value) {
      value = d;
      onchange?.(d);
    }
  }

  function commit() {
    if (!text.trim()) {
      setBad(required);
      return !required;
    }
    if (parse(text, '') === value && value) return true; // unchanged
    const d = parse(text, future ? today || value : '') || (!future && parse(text, `${(value || today || '').slice(0, 4)}-01-01`));
    if (d && allowed(d)) {
      set(d);
      return true;
    }
    setBad(true);
    return false;
  }

  function startOf() {
    return clamp(value || today || min || new Date().toISOString().slice(0, 10));
  }

  function toggle() {
    open = !open;
    focus = startOf();
    if (open) queueMicrotask(() => wrap?.querySelector('[data-focus="1"]')?.focus());
  }

  function close(refocus = false) {
    open = false;
    if (refocus) input?.focus();
  }

  // a click or focus outside closes the calendar
  $effect(() => {
    if (!open) return;
    const away = (e) => wrap && !wrap.contains(e.target) && close();
    document.addEventListener('pointerdown', away, true);
    document.addEventListener('focusin', away, true);
    return () => {
      document.removeEventListener('pointerdown', away, true);
      document.removeEventListener('focusin', away, true);
    };
  });

  function step(n) {
    const d = clamp(addDays(value || startOf(), n));
    if (allowed(d)) set(d);
  }

  function pick(d) {
    if (!allowed(d)) return;
    set(d);
    close(true);
  }

  function key(e) {
    const moves = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 };
    if (moves[e.key]) focus = clamp(addDays(focus, moves[e.key]));
    else if (e.key === 'PageUp') focus = clamp(addMonths(focus, -1));
    else if (e.key === 'PageDown') focus = clamp(addMonths(focus, 1));
    else if (e.key === 'Enter' || e.key === ' ') pick(focus);
    else if (e.key === 'Escape') close(true);
    else return;
    e.preventDefault();
    queueMicrotask(() => wrap?.querySelector('[data-focus="1"]')?.focus());
  }

  const grid = $derived(open && partsOf(focus) ? monthGrid(focus) : []);
</script>

<span class="di" bind:this={wrap}>
  {#if steps}
    <button type="button" class="di-step" aria-label={labels.prevDay} disabled={!value || (min && value <= min)} onclick={() => step(-1)}>
      <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path fill="none" stroke="currentColor" stroke-width="1.8" d="M10 3 5 8l5 5" /></svg>
    </button>
  {/if}
  <input
    {id}
    bind:this={input}
    class="di-input"
    type="text"
    inputmode="numeric"
    autocomplete="off"
    placeholder={pattern(lang)}
    aria-label={label || undefined}
    aria-invalid={bad}
    aria-describedby={bad ? errId : undefined}
    {required}
    bind:value={text}
    onblur={commit}
    onkeydown={(e) => {
      if (e.key === 'Escape' && open) close();
      // Enter takes the typed date; a valid one lets the form submit as before
      if (e.key === 'Enter' && !commit()) e.preventDefault();
    }}
  />
  {#if steps}
    <button type="button" class="di-step" aria-label={labels.nextDay} disabled={!!max && value >= max} onclick={() => step(1)}>
      <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path fill="none" stroke="currentColor" stroke-width="1.8" d="m6 3 5 5-5 5" /></svg>
    </button>
  {/if}
  <button type="button" class="di-open" aria-label={labels.open} aria-expanded={open} onclick={toggle}>
    <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path fill="currentColor" d="M4 1h1v2h6V1h1v2h2.5v12h-13V3H4V1zm-2.5 5v8h13V6h-13z" /></svg>
  </button>
  {#if bad}<span class="di-err" id={errId} role="alert">{labels.invalid}</span>{/if}
  {#if open}
    <div class="di-pop" role="dialog" use:fit aria-label={label || labels.open}>
      <div class="di-head">
        <button type="button" aria-label={labels.prev} onclick={() => (focus = addMonths(focus, -1))}>‹</button>
        <span aria-live="polite">{monthTitle(focus, lang)}</span>
        <button type="button" aria-label={labels.next} onclick={() => (focus = addMonths(focus, 1))}>›</button>
      </div>
      <div class="di-grid">
        {#each weekdays(lang) as w}<span class="di-wd" aria-hidden="true">{w}</span>{/each}
        {#each grid as c (c.date)}
          <button
            type="button"
            class="di-day"
            class:out={!c.inMonth}
            class:sel={c.date === value}
            class:today={c.date === today}
            disabled={!allowed(c.date)}
            tabindex={c.date === focus ? 0 : -1}
            data-focus={c.date === focus ? '1' : '0'}
            aria-label={longDate(c.date, lang)}
            aria-current={c.date === value ? 'date' : undefined}
            onclick={() => pick(c.date)}
            onkeydown={key}>{c.day}</button>
        {/each}
      </div>
    </div>
  {/if}
</span>

<style>
  .di { position: relative; display: inline-flex; align-items: center; gap: 4px; }
  .di-input { width: 8.5em; font-variant-numeric: tabular-nums; }
  .di-input[aria-invalid='true'] { border-color: #c62828; }
  .di-open { display: inline-flex; align-items: center; justify-content: center; min-width: 36px; min-height: 36px; padding: 0; background: none; border: 1px solid var(--di-border, #d6d3e0); border-radius: 8px; color: inherit; cursor: pointer; }
  .di-step { display: inline-flex; align-items: center; justify-content: center; min-width: 36px; min-height: 36px; padding: 0; background: none; border: 1px solid var(--di-border, #d6d3e0); border-radius: 8px; color: inherit; cursor: pointer; }
  .di-step:disabled { opacity: 0.35; cursor: default; }
  .di-err { position: absolute; top: 100%; left: 0; font-size: 0.75rem; color: #c62828; white-space: nowrap; }
  .di-pop { position: absolute; top: calc(100% + 4px); left: 0; z-index: 30; background: var(--di-bg, #fff); color: var(--di-fg, #1d1b26); border: 1px solid var(--di-border, #d6d3e0); border-radius: 10px; padding: 8px; box-shadow: 0 8px 24px rgba(0, 0, 0, 0.15); width: 17.5em; max-width: calc(100vw - 24px); box-sizing: border-box; }
  /* narrow phones: the calendar spans the screen instead of sticking out */
  .di-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 6px; font-weight: 600; }
  .di-head button { background: none; border: 0; padding: 0; font-size: 1.2rem; min-width: 32px; min-height: 32px; cursor: pointer; color: inherit; }
  .di-grid { display: grid; grid-template-columns: repeat(7, 1fr); gap: 2px; text-align: center; }
  .di-wd { font-size: 0.7rem; opacity: 0.7; padding: 2px 0; }
  .di-day { min-height: 32px; min-width: 0; padding: 0; border: 0; border-radius: 6px; background: none; color: inherit; cursor: pointer; font-variant-numeric: tabular-nums; }
  .di-day:hover:not(:disabled) { background: var(--di-hover, rgba(91, 61, 245, 0.12)); }
  .di-day.out { opacity: 0.45; }
  .di-day.today { outline: 1px solid var(--di-accent, #5b3df5); }
  .di-day.sel { background: var(--di-accent, #5b3df5); color: var(--di-on-accent, #fff); }
  .di-day:disabled { opacity: 0.25; cursor: default; }
</style>
