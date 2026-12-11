<script>
  import { numDate } from './lib/lang.js';
  // Moving over from CentralPlanner: the three steps, and the bookings
  // import (choose the file → say which offer each area and which
  // resource each table is → check → import). Best effort: what doesn't
  // fit is listed and can be downloaded.
  let { client, t, lang, onGuests = () => {}, onTab = () => {}, onImported = () => {} } = $props();

  let file = $state(null);
  let scan = $state(null);
  let unreadable = $state([]);
  let areas = $state({}); // area → offer id, '' = skip, null = not chosen
  let tables = $state({}); // table → resource id, '' = any
  let plan = $state(null); // dry-run result
  let done = $state(null);
  let busy = $state(false);
  let err = $state('');
  let offers = $state([]);
  let resources = $state([]);

  const name = (i18n) => i18n?.[lang] || i18n?.en || '';
  async function loadConfig() {
    try {
      const c = await client.config();
      offers = c.offers || [];
      const types = Object.fromEntries((c.resourceTypes || []).map((x) => [x.id, name(x.name)]));
      resources = (c.resources || []).map((r) => ({ id: r.id, label: `${types[r.typeId] || r.typeId}: ${r.name}` }));
    } catch {}
  }
  loadConfig();

  const why = (x) => {
    const k = x?.code === 'file_type' ? 'importNotXlsx' : x?.code === 'too_large' ? 'importTooLarge' : `err_${x?.code}`;
    return t(k) !== k ? t(k) : x?.message || t('error');
  };
  const mapping = () => ({
    areas: Object.fromEntries(Object.entries(areas).filter(([, v]) => v !== null)),
    tables: Object.fromEntries(Object.entries(tables).filter(([, v]) => v)),
  });
  const ready = $derived(scan && scan.areas.every((a) => areas[a.name] !== null && areas[a.name] !== undefined));

  async function choose(e) {
    file = e.currentTarget.files?.[0] || null;
    scan = plan = done = null;
    err = '';
    if (!file) return;
    busy = true;
    try {
      const r = await client.importBookings(file, null, true);
      scan = r.scan;
      unreadable = r.unreadable || [];
      areas = Object.fromEntries(scan.areas.map((a) => [a.name, a.suggest || null]));
      tables = Object.fromEntries(scan.tables.map((x) => [x.name, x.suggest || '']));
    } catch (x) {
      err = why(x);
    } finally {
      busy = false;
    }
  }
  async function check() {
    busy = true;
    err = '';
    plan = null;
    try {
      plan = (await client.importBookings(file, mapping(), true)).result;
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
      done = (await client.importBookings(file, mapping(), false)).result;
      plan = null;
      onImported();
    } catch (x) {
      err = why(x);
    } finally {
      busy = false;
    }
  }
  const day = (iso) => {
    const [y, m, d] = String(iso || '').split('-');
    return d ? (numDate(y, m, d, lang)) : iso || '';
  };
  const reason = (code) => {
    const k = `bookImportWhy_${code}`;
    return t(k) !== k ? t(k) : code;
  };
  // the bookings that weren't imported, for working through by hand
  function downloadFailed(list) {
    const cell = (v) => {
      let s = String(v ?? '');
      if (/^[=+\-@\t\r]/.test(s)) s = "'" + s;
      return /[";,\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
    };
    const head = [t('importRowCol'), 'CentralPlanner ID', t('date'), t('time'), t('guestName'), t('bookImportArea'), t('guests'), t('bookImportReason')];
    const lines = [head, ...list.map((f) => [f.row, f.sourceId, day(f.date), f.time, f.name, f.area, f.guests || '', reason(f.code)])].map((r) => r.map(cell).join(';'));
    const blob = new Blob(['﻿' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    Object.assign(document.createElement('a'), { href: url, download: 'centralplanner-not-imported.csv' }).click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
</script>

<section aria-labelledby="cp-steps-h">
  <h3 id="cp-steps-h">{t('cpMoveTitle')}</h3>
  <p class="intro">{t('cpMoveIntro')}</p>
  <ol class="steps">
    <li>
      <strong>{t('cpStep1')}</strong> <span class="muted">({t('optional')})</span>
      <p>{t('cpStep1Text')}</p>
      <button class="link" onclick={onGuests}>{t('cpStep1Go')}</button>
    </li>
    <li>
      <strong>{t('cpStep2')}</strong>
      <p>{t('cpStep2Text')}</p>
      <button class="link" onclick={() => onTab('resources')}>{t('resources')}</button> · <button class="link" onclick={() => onTab('offers')}>{t('offers')}</button>
    </li>
    <li>
      <strong>{t('cpStep3')}</strong>
      <p>{t('cpStep3Text')}</p>
    </li>
  </ol>
</section>

<section aria-labelledby="cp-book-h">
  <h3 id="cp-book-h">{t('bookImportTitle')}</h3>
  <p class="intro">{t('bookImportIntro')}</p>
  <label class="file">{t('bookImportFile')} <input type="file" accept=".xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" onchange={choose} disabled={busy} /></label>
  {#if busy}<p class="muted" role="status">{t(done || plan ? 'importRunning' : 'importReading')}</p>{/if}
  {#if err}<p class="error" role="alert">{err}</p>{/if}

  {#if done}
    <p class="msg" role="status">{t('bookImportDone', { upcoming: done.upcoming, history: done.history + done.historyOnly, cancelled: done.cancelled })}</p>
    {#if done.failed.length}
      <p>{t('bookImportFailedN', { n: done.failed.length })} <button class="link" onclick={() => downloadFailed(done.failed)}>{t('bookImportDownload')}</button></p>
    {/if}
  {:else if scan}
    <p>{t('bookImportFound', { n: scan.bookings })}</p>
    {#if unreadable.length}<p class="hint">{t('bookImportUnreadable', { n: unreadable.length })}</p>{/if}
    <h4>{t('bookImportAreas')}</h4>
    <p class="hint">{t('bookImportAreasHint')}</p>
    <table class="map">
      <thead><tr><th>{t('bookImportArea')}</th><th class="num">{t('bookImportCount')}</th><th>{t('offer')}</th></tr></thead>
      <tbody>
        {#each scan.areas as a}
          <tr>
            <td>{a.name || '—'}</td>
            <td class="num">{a.bookings}</td>
            <td>
              <select aria-label={t('offerFor', { name: a.name })} value={areas[a.name] ?? '?'} onchange={(e) => { areas[a.name] = e.currentTarget.value === '?' ? null : e.currentTarget.value; plan = null; }}>
                <option value="?">{t('pleaseChoose')}</option>
                {#each offers as o}<option value={o.id}>{name(o.name)}</option>{/each}
                <option value="">{t('bookImportSkipArea')}</option>
              </select>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
    {#if scan.tables.length}
      <h4>{t('bookImportTables')}</h4>
      <p class="hint">{t('bookImportTablesHint')}</p>
      <table class="map">
        <thead><tr><th>{t('bookImportTable')}</th><th class="num">{t('bookImportCount')}</th><th>{t('resource')}</th></tr></thead>
        <tbody>
          {#each scan.tables as x}
            <tr>
              <td>{x.name}</td>
              <td class="num">{x.bookings}</td>
              <td>
                <select aria-label={t('resourceFor', { name: x.name })} value={tables[x.name]} onchange={(e) => { tables[x.name] = e.currentTarget.value; plan = null; }}>
                  <option value="">{t('bookImportAnyResource')}</option>
                  {#each resources as r}<option value={r.id}>{r.label}</option>{/each}
                </select>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
    <div class="buttons">
      <button disabled={busy || !ready} onclick={check}>{t('bookImportCheck')}</button>
      {#if !ready}<span class="hint">{t('bookImportMapAll')}</span>{/if}
    </div>

    {#if plan}
      <ul class="sum">
        <li><strong>{plan.upcoming}</strong> {t('bookImportUpcoming')}</li>
        <li><strong>{plan.history}</strong> {t('bookImportHistory')}</li>
        {#if plan.historyOnly}<li><strong>{plan.historyOnly}</strong> {t('bookImportHistoryOnly')}</li>{/if}
        {#if plan.cancelled}<li><strong>{plan.cancelled}</strong> {t('bookImportCancelled')}</li>{/if}
        {#if plan.existing}<li><strong>{plan.existing}</strong> {t('bookImportExisting')}</li>{/if}
        {#if plan.skipped}<li><strong>{plan.skipped}</strong> {t('bookImportSkipped')}</li>{/if}
        <li><strong>{plan.guests.created}</strong> {t('importNew')}, <strong>{plan.guests.updated}</strong> {t('importCompleted')}</li>
      </ul>
      {#if plan.failed.length}
        <h4>{t('bookImportFailedN', { n: plan.failed.length })}</h4>
        <table class="map">
          <thead><tr><th>{t('importRowCol')}</th><th>{t('date')}</th><th>{t('time')}</th><th>{t('guestName')}</th><th>{t('bookImportReason')}</th></tr></thead>
          <tbody>
            {#each plan.failed.slice(0, 50) as f}
              <tr><td>{f.row}</td><td>{day(f.date)}</td><td>{f.time}</td><td>{f.name}</td><td>{reason(f.code)}</td></tr>
            {/each}
          </tbody>
        </table>
        <button class="link" onclick={() => downloadFailed(plan.failed)}>{t('bookImportDownload')}</button>
      {/if}
      <p class="hint">{t('bookImportNoEmails')}</p>
      <div class="buttons">
        <button class="primary" disabled={busy || !(plan.upcoming + plan.history + plan.historyOnly + plan.cancelled)} onclick={run}>{t('bookImportRun', { n: plan.upcoming + plan.history + plan.historyOnly + plan.cancelled })}</button>
      </div>
    {/if}
  {/if}
</section>

<style>
  .steps { margin: 12px 0 0; padding-left: 22px; display: grid; gap: 12px; }
  .steps p { margin: 4px 0; color: var(--muted); }
  .file { display: flex; flex-direction: column; gap: 6px; max-width: 420px; margin: 12px 0; }
  .map { width: 100%; border-collapse: collapse; margin: 6px 0 14px; font-size: 0.92rem; }
  .map th { text-align: left; font-size: 0.75rem; text-transform: uppercase; color: var(--muted); padding: 6px 8px 6px 0; }
  .map td { padding: 6px 8px 6px 0; border-top: 1px solid var(--line); }
  .map .num { text-align: right; }
  .map select { min-width: 240px; }
  .sum { list-style: none; padding: 0; margin: 14px 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(230px, 1fr)); gap: 6px 14px; }
  .buttons { display: flex; gap: 10px; align-items: center; margin-top: 8px; }
  h4 { margin: 18px 0 4px; }
</style>
