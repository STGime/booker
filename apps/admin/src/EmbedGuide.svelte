<script>
  // How to put the booking widget on the venue's website: which offers,
  // the code to copy, where to paste it on common website builders, the
  // booking page for email links, a test booking, and options for web
  // developers. All text is in the translation files.
  import brand from '../../../packages/brand/brand.json';

  let { t, lang, embed, offers = [], selected = $bindable([]), manageUrl = '', api = '', onEmails } = $props();

  let copied = $state(false);
  async function copy() {
    try {
      await navigator.clipboard.writeText(embed);
      copied = true;
      setTimeout(() => (copied = false), 2000);
    } catch {}
  }

  const PLATFORMS = ['html', 'wordpress', 'wix', 'squarespace', 'webflow', 'other'];
  const host = $derived.by(() => {
    try {
      return new URL(api).origin;
    } catch {
      return api;
    }
  });
  const tag = brand.widgetTag;
</script>

<section class="guide" aria-labelledby="guide-title">
  <h3 id="guide-title">{t('embedGuideTitle')}</h3>
  <p class="hint">{t('embedGuideLead')}</p>

  <ol class="steps">
    <li>
      <h4>{t('embedStepOffers')}</h4>
      <p class="hint">{t('embedOffersHint')}</p>
      <div class="offers">
        {#each offers as o (o.id)}
          <label class="check"><input type="checkbox" value={o.id} bind:group={selected} /> {o.name?.[lang] || o.name?.en || o.id}</label>
        {/each}
      </div>
    </li>
    <li>
      <h4>{t('embedStepCopy')}</h4>
      <pre class="code">{embed}</pre>
      <button class="primary" onclick={copy}>{t('copyCode')}</button> <span aria-live="polite" class="hint">{copied ? t('copied') : ''}</span>
    </li>
    <li>
      <h4>{t('embedStepPaste')}</h4>
      <p class="hint">{t('embedStepPasteHint')}</p>
      {#each PLATFORMS as p}
        <details>
          <summary>{t(`embedOn_${p}`)}</summary>
          <p>{t(`embedHow_${p}`)}</p>
        </details>
      {/each}
    </li>
    <li>
      <h4>{t('embedStepLink')}</h4>
      <p class="hint">{t('embedStepLinkHint')}</p>
      {#if manageUrl}
        <p class="ok">✓ {t('embedLinkSet', { url: manageUrl })}</p>
      {:else}
        <button onclick={onEmails}>{t('embedGoEmails')}</button>
      {/if}
    </li>
    <li>
      <h4>{t('embedStepTest')}</h4>
      <p class="hint">{t('embedStepTestHint')}</p>
    </li>
  </ol>

  <details class="dev">
    <summary>{t('embedDevTitle')}</summary>
    <dl>
      <dt><code>lang="de"</code></dt><dd>{t('embedDevLang')}</dd>
      <dt><code>theme="dark"</code></dt><dd>{t('embedDevTheme')}</dd>
      <dt><code>offers="…"</code> / <code>offer="…"</code></dt><dd>{t('embedDevOffers')}</dd>
      <dt><code>{`${tag} { --w-primary: #0a7; --w-font: inherit; }`}</code></dt><dd>{t('embedDevCss')}</dd>
      <dt><code>{`script-src ${host}; connect-src ${host}`}</code></dt><dd>{t('embedDevCsp')}</dd>
      <dt><code>{`<script src="${host}/widget.es.js" type="module">`}</code></dt><dd>{t('embedDevModule')}</dd>
    </dl>
  </details>
</section>

<style>
  .guide { background: var(--card); border: 1px solid var(--line); border-radius: 14px; padding: 26px 30px 28px; margin-top: 28px; }
  .guide h3 { margin: 0 0 4px; }
  .steps { margin: 14px 0 0; padding-left: 1.4em; display: grid; gap: 14px; }
  .steps h4 { margin: 0 0 4px; font-size: 0.98rem; }
  .steps p { margin: 0 0 6px; }
  .offers { display: flex; flex-wrap: wrap; gap: 4px 18px; }
  .code { white-space: pre-wrap; word-break: break-all; background: var(--paper); border-radius: 8px; padding: 10px; font-size: 0.82rem; margin: 0 0 8px; }
  details { border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; margin-bottom: 6px; }
  details[open] summary { margin-bottom: 4px; }
  summary { cursor: pointer; font-weight: 600; }
  details p { margin: 0; line-height: 1.5; }
  .ok { color: #1d7a3a; word-break: break-all; }
  .dev { margin-top: 14px; }
  .dev dl { margin: 6px 0 0; display: grid; grid-template-columns: max-content 1fr; gap: 6px 14px; align-items: baseline; }
  .dev dt code { background: var(--paper); border-radius: 4px; padding: 1px 5px; font-size: 0.8rem; }
  .dev dd { margin: 0; }
  @media (max-width: 720px) { .dev dl { grid-template-columns: 1fr; } .dev dd { margin-bottom: 6px; } }
</style>
