<script>
  // The bell in the header: push notifications for this venue on this
  // device, and installing the app.
  import { onMount } from 'svelte';
  import { soundOn, setSound, chime } from './lib/alerts.js';
  import { pushSupported, pushOn, enablePush, disablePush, canInstall, install, onInstallChange, standalone, isIOS } from './lib/pwa.js';

  let { client, venue, lang, t } = $props();

  let open = $state(false);
  let on = $state(false);
  let sound = $state(soundOn());
  let busy = $state(false);
  let msg = $state('');
  let installable = $state(canInstall());
  const supported = pushSupported();
  const iosBrowser = isIOS() && !standalone();
  const denied = () => supported && Notification.permission === 'denied';

  onMount(() => onInstallChange(() => (installable = canInstall())));
  $effect(() => {
    void venue;
    pushOn(venue).then((x) => (on = x)).catch(() => (on = false));
  });

  async function toggle() {
    busy = true;
    msg = '';
    try {
      if (on) {
        await disablePush(client, venue);
        on = false;
        msg = t('pushOffDone');
      } else {
        await enablePush(client, venue, lang);
        on = true;
        msg = t('pushOnDone');
      }
    } catch (e) {
      msg = e?.message === 'denied' ? t('pushDenied') : e?.message === 'dismissed' ? '' : t('error');
    } finally {
      busy = false;
    }
  }
  function keydown(e) {
    if (e.key === 'Escape') open = false;
  }
</script>

<svelte:window onkeydown={keydown} />
<div class="appmenu">
  <button class="bell" class:on aria-expanded={open} aria-haspopup="dialog" title={t('appMenu')} aria-label={t('appMenu')} onclick={() => (open = !open)}>
    <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path fill="currentColor" d="M12 22a2.5 2.5 0 0 0 2.45-2h-4.9A2.5 2.5 0 0 0 12 22Zm7-6V11a7 7 0 0 0-5.5-6.84V3.5a1.5 1.5 0 0 0-3 0v.66A7 7 0 0 0 5 11v5l-1.7 1.7A1 1 0 0 0 4 19.4h16a1 1 0 0 0 .7-1.7Z"/></svg>
    {#if on}<span class="dot" aria-hidden="true"></span>{/if}
  </button>
  {#if open}
    <!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
    <div class="backdrop" onclick={() => (open = false)}></div>
    <div class="pop" role="dialog" aria-label={t('appMenu')}>
      <h3>{t('pushTitle')}</h3>
      {#if iosBrowser}
        <p>{t('pushIosInstall')}</p>
      {:else if !supported}
        <p>{t('pushUnsupported')}</p>
      {:else if denied()}
        <p>{t('pushDenied')}</p>
      {:else}
        <p>{on ? t('pushIsOn') : t('pushIntro')}</p>
        <button class:primary={!on} disabled={busy} onclick={toggle}>{on ? t('pushTurnOff') : t('pushTurnOn')}</button>
      {/if}
      {#if msg}<p class="msg" role="status">{msg}</p>{/if}
      <hr />
      <label class="check"><input type="checkbox" checked={sound} onchange={(e) => { sound = e.currentTarget.checked; setSound(sound); if (sound) chime(); }} /> {t('soundTitle')}</label>
      <p class="hint">{t('soundHint')}</p>
      {#if installable}
        <hr />
        <h3>{t('installTitle')}</h3>
        <p>{t('installIntro')}</p>
        <button onclick={install}>{t('installApp')}</button>
      {/if}
    </div>
  {/if}
</div>

<style>
  .appmenu { position: relative; }
  .bell { position: relative; display: grid; place-items: center; width: 38px; height: 38px; padding: 0; border-radius: 10px; color: var(--muted); }
  .bell.on { color: var(--primary); }
  .dot { position: absolute; top: 7px; right: 8px; width: 8px; height: 8px; border-radius: 50%; background: var(--primary); box-shadow: 0 0 0 2px var(--card); }
  .backdrop { position: fixed; inset: 0; z-index: 30; }
  .pop { position: absolute; right: 0; top: calc(100% + 8px); z-index: 31; width: min(320px, 86vw); padding: 16px; background: var(--card); border: 1px solid var(--line);
    border-radius: 12px; box-shadow: 0 12px 32px rgba(0,0,0,0.14); font-size: 0.9rem; line-height: 1.45; }
  h3 { margin: 0 0 6px; font-size: 0.95rem; }
  p { margin: 0 0 10px; color: var(--ink); }
  .msg { color: var(--muted); margin: 10px 0 0; }
  .check { display: flex; gap: 8px; align-items: center; font-weight: 600; margin: 0 0 4px; }
  .hint { color: var(--muted); font-size: 0.85rem; }
  hr { border: 0; border-top: 1px solid var(--line-soft); margin: 14px 0; }
</style>
