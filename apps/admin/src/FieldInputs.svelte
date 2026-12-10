<script>
  // Inputs for a venue's own fields (text, number, date, choice, yes/no).
  // values: field id → string, bound by the caller.
  import DateInput from '../../../packages/dateinput/DateInput.svelte';
  let { fields = [], values = $bindable({}), t, lang } = $props();
  const name = (i18n) => i18n?.[lang] || i18n?.en || Object.values(i18n || {})[0] || '';
  const labels = $derived({ open: t('chooseDate'), prev: t('prevMonth'), next: t('nextMonth'), invalid: t('invalidDate') });
  function set(id, v) {
    values = { ...values, [id]: v };
  }
</script>

{#each fields as f (f.id)}
  {#if f.type === 'check'}
    <label class="check"><input type="checkbox" checked={values?.[f.id] === 'yes'} onchange={(e) => set(f.id, e.currentTarget.checked ? 'yes' : '')} /> {name(f.name)}</label>
  {:else if f.type === 'date'}
    <div class="field"><span class="flabel">{name(f.name)}</span>
      <DateInput value={values?.[f.id] || ''} onchange={(v) => set(f.id, v || '')} label={name(f.name)} {lang} {labels} />
    </div>
  {:else if f.type === 'choice'}
    <label>{name(f.name)}
      <select value={values?.[f.id] || ''} onchange={(e) => set(f.id, e.currentTarget.value)}>
        <option value="">–</option>
        {#each f.options as o (o.id)}<option value={o.id}>{name(o.name)}</option>{/each}
      </select>
    </label>
  {:else}
    <label>{name(f.name)}
      <input value={values?.[f.id] || ''} inputmode={f.type === 'number' ? 'decimal' : undefined} maxlength="500" oninput={(e) => set(f.id, e.currentTarget.value)} />
    </label>
  {/if}
{/each}

<style>
  .field { display: flex; flex-direction: column; gap: 4px; }
  .flabel { font-size: 0.85rem; color: var(--muted); }
</style>
