<script>
  // Import guests from CentralPlanner's contacts export: choose the file,
  // see what would happen (a dry run), then import. Known guests only get
  // their empty fields filled; nothing is overwritten.
  let { client, t, errText = (e) => e.message, onClose = () => {}, onDone = () => {} } = $props();

  let file = $state(null);
  let plan = $state(null); // dry-run answer: { result, preview }
  let done = $state(null); // the import's result
  let busy = $state(false);
  let err = $state('');

  async function choose(e) {
    file = e.currentTarget.files?.[0] || null;
    plan = done = null;
    err = '';
    if (!file) return;
    busy = true;
    try {
      plan = await client.importGuests(file, true);
    } catch (x) {
      err = why(x);
    } finally {
      busy = false;
    }
  }
  async function run() {
    busy = true;
    err = '';
    try {
      done = (await client.importGuests(file, false)).result;
      onDone();
    } catch (x) {
      err = why(x);
    } finally {
      busy = false;
    }
  }
  const why = (x) => (x?.code === 'file_type' ? t('importNotXlsx') : x?.code === 'too_large' ? t('importTooLarge') : errText(x));
  const toWrite = (r) => r.created + r.updated;
</script>

<aside class="detail" aria-label={t('importGuests')}>
  <h2>{t('importGuests')}</h2>
  <p class="hint">{t('importGuestsHint')}</p>
  {#if !done}
    <label>{t('importFile')} <input type="file" accept=".xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" onchange={choose} disabled={busy} /></label>
  {/if}
  {#if busy}<p class="muted" role="status">{t(plan ? 'importRunning' : 'importReading')}</p>{/if}
  {#if err}<p class="error" role="alert">{err}</p>{/if}

  {#if done}
    <p class="msg" role="status">{t('importDone', { created: done.created, updated: done.updated })}</p>
    <p class="hint">{t('importNextBookings')}</p>
    <div class="buttons"><button class="primary" onclick={onClose}>{t('close')}</button></div>
  {:else if plan}
    {@const r = plan.result}
    <ul class="sum">
      <li><strong>{r.contacts}</strong> {t('importContacts')}</li>
      <li><strong>{r.created}</strong> {t('importNew')}</li>
      <li><strong>{r.updated}</strong> {t('importCompleted')}</li>
      {#if r.unchanged}<li><strong>{r.unchanged}</strong> {t('importUnchanged')}</li>{/if}
    </ul>
    {#if plan.preview?.length}
      <table class="prev">
        <thead><tr><th>{t('guestName')}</th><th>{t('contact')}</th></tr></thead>
        <tbody>
          {#each plan.preview as c}
            <tr><td>{c.profile.name || c.profile.company}{#if c.profile.name && c.profile.company}<br /><small class="muted">{c.profile.company}</small>{/if}</td><td class="muted">{c.profile.email || c.profile.phone || '—'}</td></tr>
          {/each}
        </tbody>
      </table>
    {/if}
    {#if r.newsletter}<p class="hint">{t('importNewsletter', { n: r.newsletter })}</p>{/if}
    {#if r.problems.length}
      <details>
        <summary>{t('importProblems', { n: r.problems.length })}</summary>
        <ul class="probs">
          {#each r.problems as p}<li>{t('importRow', { row: p.row })}: {t(`importProblem_${p.code}`)}{#if p.value} <code>{p.value}</code>{/if}</li>{/each}
        </ul>
      </details>
    {/if}
    <div class="buttons">
      <button onclick={onClose}>{t('cancel')}</button>
      <button class="primary" disabled={busy || !toWrite(r)} onclick={run}>{toWrite(r) ? t('importRun', { n: toWrite(r) }) : t('importNothing')}</button>
    </div>
  {:else if !busy}
    <div class="buttons"><button onclick={onClose}>{t('cancel')}</button></div>
  {/if}
</aside>

<style>
  .sum { list-style: none; padding: 0; margin: 12px 0; display: grid; grid-template-columns: 1fr 1fr; gap: 6px 14px; }
  .prev { width: 100%; border-collapse: collapse; font-size: 0.88rem; margin: 6px 0 10px; }
  .prev th { text-align: left; font-size: 0.75rem; text-transform: uppercase; color: var(--muted); padding: 4px 0; }
  .prev td { padding: 5px 8px 5px 0; border-top: 1px solid var(--line); vertical-align: top; }
  .probs { margin: 6px 0; padding-left: 18px; font-size: 0.85rem; max-height: 200px; overflow: auto; }
  details { margin: 8px 0; font-size: 0.9rem; }
  code { font-size: 0.8rem; }
</style>
