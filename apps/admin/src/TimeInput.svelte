<script>
  // Time field that always shows the venue's format (24-hour by default)
  // instead of the browser's locale, and accepts 16:30, 1630, 16.30 or 4:30 pm.
  import { formatMinutes, parseTime } from './lib/time.js';

  let { value = $bindable(0), fmt = '24h', label = '', invalidText = '', step = 5, onchange = () => {} } = $props();

  let text = $state(formatMinutes(value, fmt));
  let invalid = $state(false);
  let editing = $state(false);

  $effect(() => {
    const shown = formatMinutes(value, fmt);
    if (!editing) text = shown;
  });

  function commit() {
    const m = parseTime(text);
    if (m === null) {
      invalid = true;
      return;
    }
    const rounded = Math.round(m / step) * step;
    invalid = false;
    value = rounded;
    text = formatMinutes(rounded, fmt);
    onchange(rounded);
  }
</script>

<input
  class="time"
  class:invalid
  type="text"
  inputmode="decimal"
  autocomplete="off"
  placeholder={fmt === '12h' ? '4:30 PM' : '16:30'}
  bind:value={text}
  onfocus={() => (editing = true)}
  onblur={() => { editing = false; commit(); }}
  onkeydown={(e) => { if (e.key === 'Enter') { e.preventDefault(); commit(); } }}
  aria-label={label}
  aria-invalid={invalid}
  title={invalid ? invalidText : ''}
/>

<style>
  .time { width: 84px; height: 34px; min-height: 34px; padding: 4px 6px; box-sizing: border-box; font-variant-numeric: tabular-nums; text-align: center; }
  .invalid { border-color: var(--bad) !important; background: #fff5f5; }
</style>
