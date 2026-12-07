<script>
  // Settings → Emails: sending options and the venue's own email texts.
  // Texts are stored per kind and language only where they differ from the
  // default; "Reset to default" removes the venue's text again. Everything
  // is saved with the settings' save bar.
  import { hourLabel } from './lib/time.js';

  // mode "platform": the superusers' platform emails (no sending options;
  // texts saved by the platform area).
  let { emails, client, t, defaultLang = 'en', timeFormat = '24h', plan = 'paid', trialEnds = null, mode = 'venue' } = $props();
  const venue = mode === 'venue';
  const PLATFORM = ['platform_welcome', 'platform_trial_ending', 'platform_member_added', 'platform_message'];
  const groups = venue ? null : [['platformEmails', PLATFORM]];

  const GUEST = ['confirmation', 'request_received', 'request_accepted', 'request_declined', 'changed', 'cancelled', 'reminder', 'thank_you'];
  const SERIES = ['series_confirmation', 'series_changed', 'series_cancelled'];
  const STAFF = ['staff_new', 'staff_changed', 'staff_cancelled', 'staff_daily'];
  const BLOCKS = ['details', 'manage', 'refund', 'review', 'dates', 'bookings', 'message', 'button'];
  const HOURS = Array.from({ length: 24 }, (_, h) => h);

  let defs = $state(null);
  let loadError = $state('');
  let open = $state(null); // kind being edited
  let elang = $state(defaultLang === 'de' ? 'de' : 'en');
  let preview = $state(null);
  let previewError = $state('');
  let testMsg = $state('');
  let testError = $state('');
  let testing = $state(false);
  let staffText = $state((emails.staffTo || []).join(', '));
  let focused = $state('body'); // subject | body: where placeholders go
  let subjectEl = $state(null);
  let bodyEl = $state(null);

  $effect(() => {
    (venue ? client.emailDefaults() : client.platformEmails()).then((d) => (defs = d), (e) => (loadError = e.message || t('error')));
  });

  const tpl = (k) => emails.templates?.[k] || {};
  const text = (k, part, l) => tpl(k)[part]?.[l] ?? defs?.defaults?.[l]?.[k]?.[part] ?? '';
  const custom = (k, l) => tpl(k).subject?.[l] != null || tpl(k).body?.[l] != null;
  const customAny = (k) => defs?.langs?.some((l) => custom(k, l));
  const offByDefault = (k) => defs?.offByDefault?.includes(k);
  const isOff = (k) => (offByDefault(k) ? !tpl(k).on || !!tpl(k).off : !!tpl(k).off);

  // put back the template of a kind, dropping it when nothing is left
  function store(k, next) {
    emails.templates ??= {};
    if (!next.off && !next.on && !next.subject && !next.body) delete emails.templates[k];
    else emails.templates[k] = next;
  }
  function setText(k, part, l, value) {
    const cur = { ...tpl(k) };
    const map = { ...(cur[part] || {}) };
    // blank uses the default (as the server does), so show the default
    if (value === defs.defaults[l][k][part] || value.trim() === '') delete map[l];
    else map[l] = value;
    if (Object.keys(map).length) cur[part] = map;
    else delete cur[part];
    store(k, cur);
  }
  function setOff(k, off) {
    const cur = { ...tpl(k) };
    delete cur.off;
    delete cur.on;
    if (offByDefault(k)) {
      if (!off) cur.on = true;
    } else if (off) {
      cur.off = true;
    }
    store(k, cur);
  }
  function reset(k, l) {
    const cur = { ...tpl(k) };
    for (const part of ['subject', 'body']) {
      if (!cur[part]) continue;
      const map = { ...cur[part] };
      delete map[l];
      if (Object.keys(map).length) cur[part] = map;
      else delete cur[part];
    }
    store(k, cur);
  }
  function insert(ph) {
    const el = focused === 'subject' ? subjectEl : bodyEl;
    if (!el) return;
    const token = BLOCKS.includes(ph) && focused === 'body' ? `\n\n{${ph}}\n\n` : `{${ph}}`;
    const v = el.value;
    const at = el.selectionStart ?? v.length;
    const end = el.selectionEnd ?? at;
    setText(open, focused, elang, v.slice(0, at) + token + v.slice(end));
    requestAnimationFrame(() => {
      el.focus();
      el.selectionStart = el.selectionEnd = at + token.length;
    });
  }
  function setStaff(v) {
    staffText = v;
    const list = v.split(/[\s,;]+/).map((x) => x.trim()).filter(Boolean);
    if (list.length) emails.staffTo = list;
    else emails.staffTo = [];
  }
  function toggle(k) {
    open = open === k ? null : k;
    preview = null;
    previewError = '';
    testMsg = testError = '';
  }

  // live preview of the open email, including unsaved edits
  let seq = 0;
  $effect(() => {
    if (!open || !defs) return;
    const draft = { kind: open, lang: elang, template: $state.snapshot(tpl(open)) };
    const mine = ++seq;
    const timer = setTimeout(async () => {
      try {
        const r = await (venue ? client.emailPreview(draft) : client.platformPreview(draft));
        if (mine === seq) { preview = r; previewError = ''; }
      } catch (e) {
        if (mine === seq) previewError = e.code === 'invalid_config' ? t('emailInvalid') : e.message;
      }
    }, 350);
    return () => clearTimeout(timer);
  });

  async function sendTest() {
    testing = true;
    testMsg = testError = '';
    try {
      const draft = { kind: open, lang: elang, template: $state.snapshot(tpl(open)) };
      const r = await (venue ? client.emailTest(draft) : client.platformTest(draft));
      testMsg = t('emailTestSent', { to: r.to });
    } catch (e) {
      testError = e.code === 'email_failed' ? t('emailTestFailed') : e.message;
    } finally {
      testing = false;
    }
  }
  const reminderValue = $derived(emails.reminderHours || 24);
  const thankYouValue = $derived(emails.thankYouHours || 2);
  const daysLeft = $derived(trialEnds ? Math.max(0, Math.ceil((new Date(trialEnds) - Date.now()) / 86400000)) : null);
</script>

{#if venue}
<header class="panelhead"><h2>{t('emailsTab')}</h2><p>{t('emailsIntro')}</p></header>
{#if plan !== 'paid'}
  <p class="trial" role="note">{daysLeft === null ? t('trialEmailsNote') : daysLeft > 0 ? t('trialEmailsNoteDays', { days: daysLeft }) : t('trialEndedEmailsNote')}</p>
{/if}

<section>
  <h3>{t('emailSending')}</h3>
  <div class="grid">
    <label>{t('replyTo')}
      <input type="email" autocomplete="off" placeholder="info@…" bind:value={emails.replyTo} />
      <span class="hint">{t('replyToHint')}</span>
    </label>
    <label>{t('staffTo')}
      <input autocomplete="off" value={staffText} oninput={(e) => setStaff(e.currentTarget.value)} />
      <span class="hint">{t('staffToHint')}</span>
    </label>
    <label>{t('manageUrl')}
      <input type="url" placeholder="https://…" bind:value={emails.manageUrl} />
      <span class="hint">{t('manageUrlHint')}</span>
    </label>
    <label>{t('reminderHours')}
      <input type="number" min="1" max="168" value={reminderValue}
        onchange={(e) => { const n = Math.round(Number(e.currentTarget.value)); emails.reminderHours = n === 24 || !n ? 0 : n; }} />
      <span class="hint">{t('reminderHoursHint')}</span>
    </label>
    <label>{t('thankYouHours')}
      <input type="number" min="1" max="72" value={thankYouValue}
        onchange={(e) => { const n = Math.round(Number(e.currentTarget.value)); emails.thankYouHours = n === 2 || !n ? 0 : n; }} />
      <span class="hint">{t('thankYouHoursHint')}</span>
    </label>
    <label>{t('reviewUrl')}
      <input type="url" placeholder="https://…" bind:value={emails.reviewUrl} />
      <span class="hint">{t('reviewUrlHint')}</span>
    </label>
    <label>{t('summaryHour')}
      <select value={emails.summaryHour || 7} onchange={(e) => { const h = Number(e.currentTarget.value); emails.summaryHour = h === 7 ? 0 : h; }}>
        {#each HOURS.slice(1) as h}<option value={h}>{hourLabel(h * 60, timeFormat)}</option>{/each}
      </select>
      <span class="hint">{t('summaryHourHint')}</span>
    </label>
  </div>
</section>

{/if}

{#if loadError}
  <p class="error">{loadError}</p>
{:else if !defs}
  <p class="muted">{t('loading')}</p>
{:else}
  {#each groups || [['guestEmails', GUEST], ['seriesEmails', SERIES], ['staffEmails', STAFF]] as [title, kinds]}
    <section>
      <h3>{t(title)}</h3>
      {#if title === 'staffEmails' && !emails.staffTo?.length}<p class="hint">{t('staffEmailsNone')}</p>{/if}
      <ul class="kinds">
        {#each kinds as k}
          <li class:open={open === k}>
            <div class="row">
              <label class="switch" title={isOff(k) ? t('emailOff') : t('emailOn')} class:hidden={k === 'platform_message'}>
                <input type="checkbox" checked={!isOff(k)} onchange={(e) => setOff(k, !e.currentTarget.checked)} aria-label={t(`email_kind_${k}`)} />
              </label>
              <button class="kind" onclick={() => toggle(k)} aria-expanded={open === k}>
                <strong>{t(`email_kind_${k}`)}</strong>
                {#if customAny(k)}<span class="badge">{t('emailCustom')}</span>{/if}
                {#if isOff(k)}<span class="badge off">{t('emailOff')}</span>{/if}
                <span class="desc">{t(`email_desc_${k}`)}</span>
              </button>
              <button class="link" onclick={() => toggle(k)}>{open === k ? t('emailClose') : t('emailEdit')}</button>
            </div>
            {#if open === k}
              <div class="editor">
                <div class="form">
                  <div class="langs" role="group" aria-label={t('emailLanguage')}>
                    {#each defs.langs as l}
                      <button class:active={elang === l} onclick={() => (elang = l)}>{t(`lang_${l}`)}{#if custom(k, l)} •{/if}</button>
                    {/each}
                  </div>
                  <label>{t('emailSubject')}
                    <input bind:this={subjectEl} value={text(k, 'subject', elang)} maxlength="200"
                      onfocus={() => (focused = 'subject')} oninput={(e) => setText(k, 'subject', elang, e.currentTarget.value.replace(/[\r\n]+/g, ' '))} />
                  </label>
                  <label>{t('emailBody')}
                    <textarea bind:this={bodyEl} rows="14" value={text(k, 'body', elang)} maxlength="20000"
                      onfocus={() => (focused = 'body')} oninput={(e) => setText(k, 'body', elang, e.currentTarget.value)}></textarea>
                  </label>
                  <div class="chips">
                    <span class="hint">{t('emailPlaceholders')}</span>
                    {#each defs.placeholders as ph}
                      <button class="chip" title={t(`ph_${ph}`)} onmousedown={(e) => e.preventDefault()} onclick={() => insert(ph)}>{`{${ph}}`}</button>
                    {/each}
                  </div>
                  <p class="hint">{t(venue ? 'emailPlaceholdersHint' : 'platformPlaceholdersHint')}</p>
                  {#if venue && !emails.manageUrl && !k.startsWith('staff_') && k !== 'thank_you'}<p class="hint">{t('emailNoManageUrl')}</p>{/if}
                  {#if venue && k === 'thank_you' && !emails.reviewUrl}<p class="hint">{t('emailNoReviewUrl')}</p>{/if}
                  <div class="actions">
                    <button disabled={!custom(k, elang)} onclick={() => confirm(t('emailResetConfirm')) && reset(k, elang)}>{t('emailReset')}</button>
                    <button disabled={testing} onclick={sendTest}>{t('emailTest')}</button>
                  </div>
                  {#if testMsg}<p class="ok" role="status">{testMsg}</p>{/if}
                  {#if testError}<p class="error" role="alert">{testError}</p>{/if}
                </div>
                <div class="preview">
                  <span class="hint">{t('emailPreview')}</span>
                  {#if previewError}
                    <p class="error">{previewError}</p>
                  {:else if preview}
                    <p class="subject"><strong>{preview.subject}</strong></p>
                    <iframe title={t('emailPreview')} sandbox="" srcdoc={preview.html}></iframe>
                  {:else}
                    <p class="muted">{t('loading')}</p>
                  {/if}
                </div>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    </section>
  {/each}
  {#if venue}<p class="hint">{t('emailSaveHint')}</p>{/if}
{/if}

<style>
  section { background: #fff; border-radius: 12px; padding: 16px 18px; margin-top: 14px; }
  h3 { margin: 0 0 12px; font-size: 1.05rem; }
  .panelhead { margin: 18px 0 4px; }
  .panelhead h2 { font-size: 1.45rem; margin: 0 0 4px; }
  .panelhead p { margin: 0; color: #6b6878; max-width: 760px; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 12px 16px; }
  label { display: flex; flex-direction: column; gap: 4px; font-size: 0.9rem; }
  input:not([type=checkbox]), textarea { font: inherit; padding: 8px 10px; border: 1px solid #d4d1dc; border-radius: 8px; box-sizing: border-box; width: 100%; }
  textarea { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.85rem; resize: vertical; }
  .hint, .muted { color: #6b6878; font-size: 0.82rem; }
  .error { color: #b3261e; }
  .trial { background: #fff6d6; border-radius: 10px; padding: 10px 14px; margin: 12px 0 0; max-width: 760px; }
  select { font: inherit; padding: 8px 10px; border: 1px solid #d4d1dc; border-radius: 8px; background: #fff; }
  .ok { color: #1d7a3a; }
  .kinds { list-style: none; margin: 0; padding: 0; }
  .kinds > li { border-top: 1px solid #eeecf3; }
  .kinds > li:first-child { border-top: 0; }
  .row { display: flex; align-items: center; gap: 10px; padding: 8px 0; }
  .kind { flex: 1; min-width: 0; overflow-wrap: anywhere; text-align: left; background: none; border: 0; padding: 4px 0; cursor: pointer; display: flex; flex-wrap: wrap; gap: 4px 8px; align-items: baseline; font: inherit; color: inherit; }
  .desc { flex-basis: 100%; color: #6b6878; font-size: 0.85rem; }
  .badge { font-size: 0.72rem; background: #ece8ff; color: #3a26c9; border-radius: 999px; padding: 1px 8px; }
  .badge.off { background: #eee; color: #6b6878; }
  .link { background: none; border: 0; color: #3a26c9; cursor: pointer; font: inherit; }
  .switch input { width: 18px; height: 18px; accent-color: #5b3df5; }
  .switch.hidden { visibility: hidden; }
  .editor { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 18px; padding: 4px 0 18px; }
  @media (max-width: 900px) { .editor { grid-template-columns: 1fr; } }
  .form { display: flex; flex-direction: column; gap: 10px; }
  .langs { display: flex; gap: 4px; }
  .langs button { border: 1px solid #d4d1dc; background: #fff; border-radius: 8px; padding: 6px 12px; cursor: pointer; }
  .langs button.active { background: #5b3df5; border-color: #5b3df5; color: #fff; }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
  .chip { font-family: ui-monospace, Menlo, monospace; font-size: 0.78rem; border: 1px solid #d4d1dc; background: #f7f6fb; border-radius: 6px; padding: 3px 7px; cursor: pointer; }
  .actions { display: flex; gap: 8px; flex-wrap: wrap; }
  .actions button { border: 1px solid #d4d1dc; background: #fff; border-radius: 8px; padding: 8px 12px; cursor: pointer; }
  .actions button:disabled { opacity: 0.5; cursor: default; }
  .preview { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
  .preview .subject { margin: 0; }
  iframe { width: 100%; height: 560px; border: 1px solid #e4e2ea; border-radius: 10px; background: #f4f3f8; }
</style>
