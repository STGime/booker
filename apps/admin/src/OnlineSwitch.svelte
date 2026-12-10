<script>
  // A large on/off switch for "bookable online", for card headers.
  // on: the current state; onchange(next) is called with the new state.
  let { on = true, label, onLabel, offLabel, onchange } = $props();
</script>

<button type="button" class="switch" class:off={!on} role="switch" aria-checked={on} aria-label={label}
  onclick={() => onchange(!on)}>
  <span class="text">{on ? onLabel : offLabel}</span>
  <span class="track" aria-hidden="true"><span class="knob"></span></span>
</button>

<style>
  .switch { margin-left: auto; display: inline-flex; align-items: center; gap: 10px; background: none; border: 0; padding: 4px 2px; cursor: pointer; font: inherit; font-size: 0.9rem; font-weight: 600; color: var(--ok, #1f7a44); align-self: center; }
  .switch.off { color: var(--muted); }
  .track { position: relative; width: 52px; height: 30px; border-radius: 999px; background: var(--primary, #5b3df5); transition: background 0.15s; flex: none; }
  .switch.off .track { background: var(--line, #d9d6e3); }
  .knob { position: absolute; top: 3px; left: 25px; width: 24px; height: 24px; border-radius: 50%; background: #fff; box-shadow: 0 1px 3px #0003; transition: left 0.15s; }
  .switch.off .knob { left: 3px; }
  .switch:focus-visible { outline: 2px solid var(--primary, #5b3df5); outline-offset: 3px; border-radius: 8px; }
</style>
