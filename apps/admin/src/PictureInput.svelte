<script>
  // A logo or offer photo: shows the current picture, uploads a new one
  // (JPEG, PNG or WebP; the server scales it and strips metadata) or
  // removes it. value is the picture id the settings keep.
  let { client, value = $bindable(''), label, hint = '', t, errText, kind = 'photo' } = $props();

  let busy = $state(false);
  let error = $state('');
  let input = $state();

  async function pick(e) {
    const file = e.currentTarget.files?.[0];
    e.currentTarget.value = '';
    if (!file) return;
    busy = true;
    error = '';
    try {
      value = (await client.uploadPicture(file)).id;
    } catch (err) {
      error = errText(err);
    } finally {
      busy = false;
    }
  }
</script>

<div class="pic {kind}">
  <span class="plabel">{label}</span>
  <div class="prow">
    {#if value}
      <img src={client.pictureURL(value)} alt={label} />
    {:else}
      <span class="empty" aria-hidden="true">{kind === 'logo' ? 'Logo' : '🖼'}</span>
    {/if}
    <div class="pbtns">
      <button type="button" disabled={busy} onclick={() => input.click()}>{busy ? t('pictureUploading') : value ? t('pictureReplace') : t('pictureUpload')}</button>
      {#if value}<button type="button" class="link" disabled={busy} onclick={() => (value = '')}>{t('remove')}</button>{/if}
      <input bind:this={input} type="file" accept="image/jpeg,image/png,image/webp" hidden onchange={pick} />
    </div>
  </div>
  {#if hint}<p class="hint">{hint}</p>{/if}
  {#if error}<p class="perr" role="alert">{error}</p>{/if}
</div>

<style>
  .pic { display: flex; flex-direction: column; gap: 4px; }
  .plabel { font-size: 0.85rem; color: var(--muted); }
  .prow { display: flex; align-items: center; gap: 12px; }
  img, .empty { width: 120px; height: 68px; border-radius: 8px; border: 1px solid var(--line); background: var(--paper); object-fit: cover; flex: none; }
  .logo img, .logo .empty { width: 120px; height: 56px; object-fit: contain; }
  .empty { display: grid; place-items: center; color: var(--muted); font-size: 0.85rem; }
  .pbtns { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
  .hint { margin: 0; font-size: 0.8rem; color: var(--muted); }
  .perr { margin: 0; color: var(--bad); font-size: 0.85rem; }
</style>
