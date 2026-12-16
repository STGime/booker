<script>
  // The venue's booking page on the platform (/book/<venue>), for venues
  // without a website: switch it on, its link to share, and the legal and
  // privacy notices it shows. The look comes from the widget settings, the
  // address and hours from the general settings.
  import brand from '../../../packages/brand/brand.json';

  let { t, api = '', venueId = '', page = $bindable(), savedOn = false, contact = {}, logo = '', manageUrl = '', onGeneral } = $props();

  const MAX_IMPRINT = 3000;
  const MAX_PRIVACY = 20000;

  const url = $derived.by(() => {
    let origin = api;
    try {
      origin = new URL(api || location.href).origin;
    } catch {}
    return `${origin}/book/${encodeURIComponent(venueId)}`;
  });
  const on = $derived(!!page?.on);
  const noContact = $derived(!contact?.street && !contact?.city && !contact?.phone && !contact?.email);

  function set(key, value) {
    page = { ...(page || {}), [key]: value };
    if (!page.on && !page.imprint && !page.privacy) page = undefined;
  }

  let copied = $state(false);
  async function copy() {
    try {
      await navigator.clipboard.writeText(url);
      copied = true;
      setTimeout(() => (copied = false), 2000);
    } catch {}
  }
</script>

<section class="bp" aria-labelledby="bp-title">
  <h3 id="bp-title">{t('bookingPageTitle')}</h3>
  <p class="lead">{t('bookingPageLead', { brand: brand.name })}</p>
  <label class="check"><input type="checkbox" checked={on} onchange={(e) => set('on', e.currentTarget.checked)} /> {t('bookingPageOn')}</label>

  {#if on}
    {#if savedOn}
      <div class="link">
        <input readonly value={url} aria-label={t('bookingPageLink')} onfocus={(e) => e.currentTarget.select()} />
        <div class="buttons">
          <button type="button" class="primary" onclick={copy}>{t('bookingPageCopy')}</button>
          <a class="button" href={url} target="_blank" rel="noopener">{t('bookingPageOpen')}</a>
        </div>
      </div>
      <p class="hint" aria-live="polite">{copied ? t('copied') : t('bookingPageShare')}</p>
    {:else}
      <p class="note">{t('bookingPageSaveFirst')}</p>
    {/if}

    <ul class="facts">
      <li>{t('bookingPageLook')}</li>
      {#if !logo}<li class="todo">{t('bookingPageNoLogo')}</li>{/if}
      {#if noContact}<li class="todo">{t('bookingPageNoContact')} <button type="button" class="link-btn" onclick={onGeneral}>{t('bookingPageToGeneral')}</button></li>{/if}
      {#if !manageUrl}<li>{t('bookingPageManage')}</li>{/if}
    </ul>

    <label class="field">{t('bookingPageImprint')}
      <textarea rows="6" maxlength={MAX_IMPRINT} value={page?.imprint || ''} oninput={(e) => set('imprint', e.currentTarget.value)}></textarea>
    </label>
    <p class="hint">{t('bookingPageImprintHint')}</p>
    <label class="field">{t('bookingPagePrivacy')}
      <textarea rows="8" maxlength={MAX_PRIVACY} value={page?.privacy || ''} oninput={(e) => set('privacy', e.currentTarget.value)}></textarea>
    </label>
    <p class="hint">{t('bookingPagePrivacyHint')}</p>
  {/if}
</section>

<style>
  .bp { background: var(--card); border: 1px solid var(--line); border-radius: 14px; padding: 26px 30px 28px; margin-top: 28px; }
  h3 { font-size: 1.15rem; margin: 0 0 6px; }
  .lead { color: var(--muted); margin: 0 0 16px; max-width: 72ch; line-height: 1.5; }
  .check { display: flex; align-items: center; gap: 10px; font-weight: 600; }
  .check input { width: 18px; height: 18px; margin: 0; }
  .link { display: flex; flex-wrap: wrap; gap: 8px; margin: 18px 0 6px; }
  .link input { flex: 1 1 280px; min-width: 0; font: inherit; font-family: var(--mono); font-size: 0.9rem; padding: 9px 12px; border: 1px solid var(--line); border-radius: 8px; background: var(--card); color: inherit; }
  .buttons { display: flex; gap: 8px; }
  .button { display: inline-flex; align-items: center; padding: 9px 16px; border: 1px solid var(--line); border-radius: 8px; color: inherit; text-decoration: none; font-weight: 600; }
  .hint { color: var(--muted); font-size: 0.85rem; margin: 4px 0 16px; max-width: 72ch; line-height: 1.5; }
  .note { margin: 16px 0; padding: 10px 14px; border-radius: 8px; background: var(--paper); border: 1px dashed var(--line); }
  .facts { margin: 12px 0 20px; padding-left: 20px; line-height: 1.6; max-width: 72ch; }
  .facts .todo { font-weight: 600; }
  .link-btn { background: none; border: 0; padding: 0; color: var(--primary-ink); text-decoration: underline; cursor: pointer; font: inherit; }
  .field { display: flex; flex-direction: column; gap: 6px; font-weight: 600; margin-top: 8px; }
  textarea { font: inherit; font-weight: 400; padding: 10px 12px; border: 1px solid var(--line); border-radius: 8px; resize: vertical; width: 100%; box-sizing: border-box; }
  @media (max-width: 600px) { .bp { padding: 20px 16px; } .buttons { flex: 1 1 100%; } .buttons > * { flex: 1; justify-content: center; } }
</style>
