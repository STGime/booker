<script>
  import { ask } from './lib/dialog.svelte.js';
  import ProNote from './ProNote.svelte';
  import { numDate } from './lib/lang.js';
  // Webhooks: the venue's own endpoints that get booking events (a CRM, a
  // POS, an automation tool). A secret is shown once, when made or
  // renewed; the last deliveries show what was sent and how it went.
  import { formatMinutes } from './lib/time.js';

  let { client, lang, t, tz, fmt = '24h', locked = false, onUpgrade = null } = $props();

  let list = $state(null);
  let events = $state([]);
  let url = $state('');
  let chosen = $state(['booking.created', 'booking.changed', 'booking.cancelled']);
  let description = $state('');
  let busy = $state(false);
  let err = $state('');
  let secret = $state('');
  let copied = $state(false);
  let open = $state(''); // the webhook whose deliveries are shown
  let log = $state([]);
  let msg = $state('');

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
  const evName = (e) => t(`hook_${e.replace('.', '_')}`);

  async function load() {
    try {
      const r = await client.webhooks();
      list = r.webhooks;
      events = r.events;
    } catch (e) {
      err = errText(e);
    }
  }
  load();

  async function run(fn, done = '') {
    busy = true;
    err = msg = '';
    try {
      await fn();
      msg = done;
      await load();
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
  function toggle(e) {
    chosen = chosen.includes(e) ? chosen.filter((x) => x !== e) : [...chosen, e];
  }
  function create(ev) {
    ev.preventDefault();
    run(async () => {
      const w = await client.createWebhook({ url: url.trim(), events: chosen, description: description.trim() });
      secret = w.secret;
      copied = false;
      url = description = '';
    });
  }
  const setOn = (w, on) => run(() => client.updateWebhook(w.id, { disabled: !on }));
  const remove = async (w) => (await ask(t('hookConfirmDelete', { url: w.url }))) && run(() => client.deleteWebhook(w.id));
  const rotate = async (w) => (await ask(t('hookConfirmRotate'))) && run(async () => {
    secret = (await client.rotateWebhook(w.id)).secret;
    copied = false;
  });
  function test(w) {
    run(async () => {
      const d = await client.testWebhook(w.id);
      if (d.status !== 'sent') throw new Error(t('hookTestFailed', { why: d.code ? `HTTP ${d.code}` : d.error || '–' }));
      if (open === w.id) log = await client.webhookDeliveries(w.id);
    }, t('hookTestOk'));
  }
  async function showLog(w) {
    if (open === w.id) {
      open = '';
      return;
    }
    try {
      log = await client.webhookDeliveries(w.id);
      open = w.id;
    } catch (e) {
      err = errText(e);
    }
  }
  async function copy() {
    try {
      await navigator.clipboard.writeText(secret);
      copied = true;
    } catch {
      copied = false;
    }
  }
</script>

<section>
  <h3>{t('hooksTitle')}</h3>
  {#if locked}<ProNote {t} text={t('proHooks')} {onUpgrade} />{/if}
  <p class="hint">{t('hooksIntro')}</p>
  {#if secret}
    <div class="secret" role="status">
      <p><strong>{t('hookSecretOnce')}</strong></p>
      <code>{secret}</code>
      <button onclick={copy}>{copied ? t('copied') : t('copy')}</button>
    </div>
  {/if}
  <form class="new" onsubmit={create}>
    <label class="grow">{t('hookUrl')} <input type="url" required maxlength="500" placeholder="https://…" bind:value={url} /></label>
    <label>{t('hookDescription')} <input maxlength="100" bind:value={description} placeholder={t('hookDescriptionHint')} /></label>
    <fieldset>
      <legend>{t('hookEvents')}</legend>
      {#each events as e}
        <label class="check"><input type="checkbox" checked={chosen.includes(e)} onchange={() => toggle(e)} /> {evName(e)}</label>
      {/each}
    </fieldset>
    <button class="primary" disabled={locked || busy || !url.trim() || !chosen.length || (list || []).length >= 10}>{t('hookAdd')}</button>
  </form>
  {#if err}<p class="error" role="alert">{err}</p>{/if}
  {#if msg}<p class="ok" role="status">{msg}</p>{/if}
  {#if list === null}
    <p class="muted">{t('loading')}</p>
  {:else if !list.length}
    <p class="muted">{t('hooksNone')}</p>
  {:else}
    {#each list as w (w.id)}
      <div class="hook" class:off={w.disabled}>
        <div class="row">
          <div class="what">
            <code>{w.url}</code>
            {#if w.description}<span class="desc">{w.description}</span>{/if}
            <small class="muted">{w.events.map(evName).join(' · ')}</small>
          </div>
          <label class="check"><input type="checkbox" checked={!w.disabled} disabled={busy} onchange={(e) => setOn(w, e.currentTarget.checked)} /> {t('hookOn')}</label>
        </div>
        <div class="actions">
          <button disabled={locked || busy || w.disabled} onclick={() => test(w)}>{t('hookTest')}</button>
          <button onclick={() => showLog(w)}>{open === w.id ? t('hookHideLog') : t('hookLog')}</button>
          <button disabled={locked || busy} onclick={() => rotate(w)}>{t('hookRotate')}</button>
          <button class="danger" disabled={busy} onclick={() => remove(w)}>{t('hookDelete')}</button>
        </div>
        {#if open === w.id}
          {#if !log.length}
            <p class="muted">{t('hookLogEmpty')}</p>
          {:else}
            <table>
              <thead><tr><th>{t('hookWhen')}</th><th>{t('hookEvent')}</th><th>{t('hookResult')}</th></tr></thead>
              <tbody>
                {#each log as d (d.id)}
                  <tr>
                    <td>{when(d.created_at)}</td>
                    <td>{d.event === 'ping' ? t('hookPing') : evName(d.event)}</td>
                    <td class={d.status === 'sent' ? 'ok' : d.status === 'gave_up' ? 'bad' : ''}>
                      {t(`hookStatus_${d.status}`)}{d.code ? ` · HTTP ${d.code}` : ''}{d.attempts > 1 ? ` · ${t('hookAttempts', { n: d.attempts })}` : ''}
                      {#if d.error && d.status !== 'sent'}<br /><small class="muted">{d.error}</small>{/if}
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          {/if}
        {/if}
      </div>
    {/each}
  {/if}
  <p class="hint">{t('hooksSigning')}</p>
</section>

<style>
  .secret { background: #fff8e6; border: 1px solid #f0c060; border-radius: 8px; padding: 10px 12px; margin-bottom: 12px; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  .secret p { margin: 0; flex-basis: 100%; }
  .secret code { font-size: 0.85rem; word-break: break-all; background: #fff; padding: 4px 6px; border-radius: 4px; flex: 1 1 260px; }
  .new { display: flex; flex-wrap: wrap; gap: 10px; align-items: flex-end; margin-bottom: 12px; }
  .new label { display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: var(--muted); }
  .new .grow { flex: 1 1 280px; }
  fieldset { border: 1px solid var(--line-soft); border-radius: 8px; padding: 6px 10px; display: flex; flex-wrap: wrap; gap: 4px 14px; flex-basis: 100%; }
  legend { font-size: 0.8rem; color: var(--muted); padding: 0 4px; }
  .new .check, .check { flex-direction: row; align-items: center; gap: 6px; color: inherit; font-size: 0.9rem; display: flex; }
  .hook { border: 1px solid var(--line-soft); border-radius: 8px; padding: 10px 12px; margin-bottom: 10px; }
  .hook.off { opacity: 0.65; }
  .row { display: flex; justify-content: space-between; gap: 12px; align-items: flex-start; }
  .what { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
  .what code { word-break: break-all; font-size: 0.85rem; }
  .desc { font-weight: 600; }
  .actions { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
  table { width: 100%; border-collapse: collapse; font-size: 0.85rem; margin-top: 8px; }
  th, td { text-align: left; padding: 4px 6px; border-bottom: 1px solid var(--line-soft); vertical-align: top; }
  th { font-size: 0.75rem; color: var(--muted); font-weight: 600; }
  .hint { color: var(--muted); font-size: 0.85rem; margin-top: 12px; }
  .muted { color: var(--muted); }
  .error, .bad { color: var(--bad); }
  .ok { color: var(--ok, #1f7a44); }
</style>
