<script>
  import { ask } from './lib/dialog.svelte.js';
  import ProNote from './ProNote.svelte';
  import { numDate } from './lib/lang.js';
  // API keys for integrators (a POS, the venue's website, a script), each
  // with an access level like a team member (view, book, admin). A secret
  // is shown once, right after it is made.
  import { formatMinutes } from './lib/time.js';
  import { normRole } from './lib/config.js';

  let { client, lang, t, tz, fmt = '24h', venueId, locked = false, onUpgrade = null } = $props();

  let list = $state(null);
  let name = $state('');
  let scope = $state('view');
  let busy = $state(false);
  let err = $state('');
  let secret = $state(''); // the new key's secret, until the page is left
  let secretId = ''; // which key the secret belongs to
  let copied = $state(false);
  let copyFailed = $state(false);

  const when = (iso) => {
    if (!iso) return '–';
    const p = Object.fromEntries(new Intl.DateTimeFormat('en-GB', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
      .formatToParts(new Date(iso)).map((x) => [x.type, x.value]));
    const date = numDate(p.year, p.month, p.day, lang);
    return `${date} ${formatMinutes(Number(p.hour) * 60 + Number(p.minute), fmt)}`;
  };
  const errText = (e) => {
    const k = `err_${e?.code}`;
    return t(k) !== k ? t(k) : e?.message || t('error');
  };

  async function load() {
    try {
      list = await client.apiKeys();
    } catch (e) {
      err = errText(e);
    }
  }
  load();

  async function create(e) {
    e.preventDefault();
    busy = true;
    err = '';
    try {
      const r = await client.createApiKey(name.trim(), scope);
      secret = r.secret;
      secretId = r.key?.id || '';
      copied = copyFailed = false;
      name = '';
      await load();
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
  async function revoke(k) {
    if (!(await ask(t('confirmRevokeKey', { name: k.name })))) return;
    busy = true;
    err = '';
    try {
      await client.revokeApiKey(k.id);
      if (k.id === secretId) secret = secretId = '';
      await load();
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
  async function copy() {
    try {
      await navigator.clipboard.writeText(secret);
      copied = true;
      copyFailed = false;
    } catch {
      copyFailed = true;
    }
  }
  const active = $derived((list || []).filter((k) => !k.revokedAt));
  const docs = $derived(`${client.base || ''}/v1/docs`);
</script>

<header class="panelhead"><h2>{t('apiTab')}</h2><p>{t('apiIntro')}</p></header>
<section>
  {#if locked}<ProNote {t} text={t('proApi')} {onUpgrade} />{/if}
  {#if secret}
    <div class="secret" role="status">
      <p><strong>{t('apiSecretOnce')}</strong></p>
      <code>{secret}</code>
      <button onclick={copy}>{copied ? t('copied') : t('copy')}</button>
      {#if copyFailed}<p class="copyfail" role="alert">{t('copyFailed')}</p>{/if}
    </div>
  {/if}
  <form class="new" onsubmit={create}>
    <label>{t('apiKeyName')} <input required maxlength="60" bind:value={name} placeholder={t('apiKeyNameHint')} /></label>
    <label>{t('apiKeyScope')}
      <select bind:value={scope}>
        {#each ['view', 'book', 'admin'] as r}<option value={r}>{t(`role_${r}`)}</option>{/each}
      </select>
    </label>
    <button class="primary" disabled={locked || busy || !name.trim() || active.length >= 10}>{t('apiCreate')}</button>
  </form>
  {#if err}<p class="error" role="alert">{err}</p>{/if}
  {#if list === null}
    <p class="muted">{t('loading')}</p>
  {:else if !list.length}
    <p class="muted">{t('apiNone')}</p>
  {:else}
    <table>
      <thead><tr><th>{t('apiKeyName')}</th><th>{t('apiKeyScope')}</th><th>{t('apiKey')}</th><th>{t('apiLastUsed')}</th><th></th></tr></thead>
      <tbody>
        {#each list as k (k.id)}
          <tr class:revoked={k.revokedAt}>
            <td>{k.name}<br /><small class="muted">{t('apiCreatedBy', { who: k.createdBy || '–', when: when(k.createdAt) })}</small></td>
            <td>{t(`role_${normRole(k.scope) || 'view'}`)}</td>
            <td><code>{k.prefix}…</code></td>
            <td>{k.revokedAt ? t('apiRevokedAt', { when: when(k.revokedAt) }) : when(k.lastUsedAt)}</td>
            <td>{#if !k.revokedAt}<button class="danger" disabled={busy} onclick={() => revoke(k)}>{t('apiRevoke')}</button>{/if}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
  <p class="hint">{t('apiHowTo', { header: 'Authorization: Bearer vk_…', venue: venueId })} <a href={docs} target="_blank" rel="noopener">{t('apiDocs')}</a></p>
  <p class="hint">{t('apiCpHint', { header: 'x-api-key: vk_…' })}</p>
</section>

<style>
  .secret { background: #fff8e6; border: 1px solid #f0c060; border-radius: 8px; padding: 10px 12px; margin-bottom: 12px; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  .secret p { margin: 0; flex-basis: 100%; }
  .secret .copyfail { color: #a33; }
  .secret code { font-size: 0.85rem; word-break: break-all; background: #fff; padding: 4px 6px; border-radius: 4px; flex: 1 1 260px; }
  .new { display: flex; flex-wrap: wrap; gap: 10px; align-items: flex-end; margin-bottom: 12px; }
  .new label { display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: var(--muted); }
  table { width: 100%; border-collapse: collapse; font-size: 0.9rem; }
  th, td { text-align: left; padding: 6px 8px; border-bottom: 1px solid var(--line-soft); vertical-align: top; }
  th { font-size: 0.75rem; color: var(--muted); font-weight: 600; }
  tr.revoked td { color: #9a97a6; }
  .hint { color: var(--muted); font-size: 0.85rem; margin-top: 12px; }
  .muted { color: var(--muted); }
  .error { color: var(--bad); }
</style>
