<script>
  import { ask } from './lib/dialog.svelte.js';
  import { numDate } from './lib/lang.js';
  // Backups of the venue's data: daily ones (kept a few weeks), "back up
  // now", download, and restore (which first saves the current state).
  import { formatMinutes } from './lib/time.js';

  let { client, lang, t, tz, fmt = '24h', venueName = '', onRestored = () => {} } = $props();

  let list = $state(null);
  let keepDays = $state(30);
  let busy = $state(false);
  let msg = $state('');
  let err = $state('');
  let confirming = $state(null); // { name } or { file }
  let typed = $state('');

  const when = (iso) => {
    const d = new Date(iso);
    const p = Object.fromEntries(new Intl.DateTimeFormat('en-GB', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
      .formatToParts(d).map((x) => [x.type, x.value]));
    const date = numDate(p.year, p.month, p.day, lang);
    return `${date} ${formatMinutes(Number(p.hour) * 60 + Number(p.minute), fmt)}`;
  };
  const size = (n) => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`);
  const errText = (e) => {
    const k = `err_${e?.code}`;
    const x = t(k);
    return x !== k ? x : e?.message || t('error');
  };

  async function load() {
    try {
      const r = await client.backups();
      list = r.backups;
      keepDays = r.keepDays;
    } catch (e) {
      err = errText(e);
    }
  }
  load();

  async function run(fn, done) {
    busy = true;
    msg = '';
    err = '';
    try {
      await fn();
      if (done !== undefined) msg = done;
      await load();
    } catch (e) {
      err = e.details?.safetyBackup ? t('restoreHalfway', { name: e.details.safetyBackup }) : errText(e);
    } finally {
      busy = false;
    }
  }

  const backupNow = () => run(() => client.backupNow(), t('backupDone'));

  async function download(b) {
    await run(async () => {
      const blob = await client.backupFile(b.name);
      const url = URL.createObjectURL(blob);
      Object.assign(document.createElement('a'), { href: url, download: b.name }).click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    });
  }

  const remove = async (b) => (await ask(t('confirmDeleteBackup', { when: when(b.created) }))) && run(() => client.deleteBackup(b.name), t('backupDeleted'));

  async function restore() {
    const c = confirming;
    confirming = null;
    typed = '';
    await run(async () => {
      const r = c.file ? await client.restoreFile(c.file) : await client.restoreBackup(c.name);
      msg = t('restoreDone', { when: when(r.safetyBackup.created) });
      onRestored();
    });
  }
</script>

<section aria-labelledby="backups-h">
  <h2 id="backups-h">{t('backups')}</h2>
  <p class="hint">{t('backupsHint', { days: keepDays })}</p>
  <div class="actions">
    <button disabled={busy} onclick={backupNow}>{t('backupNow')}</button>
    <label class="filebtn" class:disabled={busy}>
      {t('restoreFromFile')}…
      <input class="vh" type="file" accept=".gz,application/gzip" disabled={busy}
        onchange={(e) => { const f = e.currentTarget.files[0]; e.currentTarget.value = ''; if (f) confirming = { file: f, label: f.name }; }} />
    </label>
  </div>

  {#if confirming}
    <div class="confirm" role="alertdialog" aria-labelledby="restore-q">
      <p id="restore-q"><strong>{t('restoreQuestion', { what: confirming.label })}</strong></p>
      <p>{t('restoreWarning')}</p>
      <label>{t('typeVenueName', { name: venueName })} <input bind:value={typed} autocomplete="off" /></label>
      <div class="actions">
        <button onclick={() => { confirming = null; typed = ''; }}>{t('cancel')}</button>
        <button class="danger" disabled={busy || !venueName.trim() || typed.trim() !== venueName.trim()} onclick={restore}>{t('restoreNow')}</button>
      </div>
    </div>
  {/if}

  {#if err}<p class="error" role="alert">{err}</p>{/if}
  {#if msg}<p class="ok" role="status">{msg}</p>{/if}

  {#if list === null}
    <p class="muted">{t('loading')}</p>
  {:else if !list.length}
    <p class="muted">{t('noBackups')}</p>
  {:else}
    <table>
      <thead><tr><th>{t('backupWhen')}</th><th>{t('backupKind')}</th><th class="num">{t('backupSize')}</th><th></th></tr></thead>
      <tbody>
        {#each list as b (b.name)}
          <tr>
            <td>{when(b.created)}</td>
            <td>{t(`backupKind_${b.kind}`)}</td>
            <td class="num">{size(b.size)}</td>
            <td class="row-actions">
              <button class="link" disabled={busy} onclick={() => download(b)}>{t('download')}</button>
              <button class="link" disabled={busy} onclick={() => (confirming = { name: b.name, label: `${when(b.created)} (${t(`backupKind_${b.kind}`)})` })}>{t('restoreEllipsis')}</button>
              <button class="link danger" disabled={busy} aria-label={t('deleteBackupAt', { when: when(b.created) })} onclick={() => remove(b)}>{t('deleteFile')}</button>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</section>

<style>
  .actions { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; margin: 8px 0; }
  .filebtn { display: inline-block; border: 1px solid #d6d3de; border-radius: 8px; padding: 6px 12px; background: #fff; cursor: pointer; }
  .filebtn:focus-within { outline: 2px solid var(--primary-ink); outline-offset: 2px; }
  .filebtn.disabled { opacity: 0.5; pointer-events: none; }
  .vh { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
  .confirm { border: 1px solid #f0b4b4; background: #fff6f6; border-radius: 10px; padding: 10px 12px; margin: 8px 0; }
  .confirm p { margin: 0 0 6px; }
  .confirm label { display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; max-width: 360px; }
  table { width: 100%; border-collapse: collapse; font-size: 0.9rem; }
  th { text-align: left; font-size: 0.75rem; color: var(--muted); padding: 4px 6px; border-bottom: 1px solid var(--line); }
  td { padding: 4px 6px; border-bottom: 1px solid var(--line-soft); }
  .num { text-align: right; font-variant-numeric: tabular-nums; }
  .row-actions { display: flex; gap: 10px; justify-content: flex-end; }
  .link { background: none; border: 0; padding: 0; color: var(--primary-ink); cursor: pointer; font: inherit; }
  .danger { color: var(--bad); }
  .muted, .hint { color: var(--muted); font-size: 0.85rem; }
  .ok { color: #1b7a3a; }
  .error { color: var(--bad); }
</style>
