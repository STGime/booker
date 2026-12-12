<script>
  import Widget from './Widget.svelte';
  import { client } from './lib/api.js';
  import { pickLang, t as translate, ownText } from './lib/i18n.js';
  import { themeStyle } from './lib/theme.js';

  // Button mode: a "Book now" button (mode="button", in the page) or a
  // floating one (mode="floating", bottom right) that opens the booking
  // widget in a popup. For sites without room for the full widget.
  let { mode = 'button', label = '', api = '', venue = '', lang = '', theme = '', fetch: fetchImpl = undefined, ...rest } = $props();

  let v = $state(null);
  let open = $state(false);
  let dialog = $state();

  $effect(() => {
    let gone = false;
    client(api, venue, fetchImpl).venue().then((x) => { if (!gone) v = x; }).catch(() => {});
    return () => { gone = true; };
  });

  const currentLang = $derived(pickLang(lang, v?.defaultLang));
  const shownMode = $derived(theme || v?.theme?.mode || 'light');
  const text = $derived(label || ownText(v?.theme?.texts, 'title', currentLang) || translate(currentLang, 'title'));
  const style = $derived(themeStyle(v?.theme || {}, shownMode));

  function show() {
    open = true;
    dialog?.showModal?.();
  }
  function close() {
    dialog?.close?.();
  }
</script>

<span class="launcher" {style}>
  <button type="button" class="launch" class:floating={mode === 'floating'} aria-haspopup="dialog" onclick={show}>{text}</button>
  <dialog bind:this={dialog} class="pop" aria-label={text} onclose={() => (open = false)}
    onclick={(e) => { if (e.target === dialog) close(); }}>
    <div class="box">
      <div class="bar"><button type="button" class="x" aria-label={translate(currentLang, 'close')} onclick={close}>×</button></div>
      {#if open}
        <Widget {api} {venue} {lang} {theme} fetch={fetchImpl} {...rest} />
      {/if}
    </div>
  </dialog>
</span>

<style>
  .launcher { display: contents; }
  .launch {
    font-family: var(--w-font, var(--v-font, system-ui, -apple-system, 'Segoe UI', sans-serif));
    font-size: 1rem; font-weight: 600; line-height: 1.2;
    color: var(--w-on-primary, var(--v-on-primary, #fff));
    background: var(--w-primary, var(--v-primary, #5b3df5));
    border: 0; border-radius: var(--w-radius, var(--v-radius, 10px));
    padding: 0.8em 1.4em; cursor: pointer;
    box-shadow: 0 2px 10px rgb(0 0 0 / 0.15);
  }
  .launch:hover { filter: brightness(1.08); }
  .launch:focus-visible { outline: 3px solid var(--w-primary, var(--v-primary, #5b3df5)); outline-offset: 3px; }
  .launch.floating { position: fixed; right: 20px; bottom: 20px; z-index: 2147483000; border-radius: 999px; padding: 0.95em 1.6em; box-shadow: 0 6px 24px rgb(0 0 0 / 0.25); }
  .pop { border: 0; padding: 0; background: transparent; width: min(640px, calc(100vw - 24px)); max-height: calc(100vh - 24px); overflow: auto; }
  .box { position: relative; }
  .bar { display: flex; justify-content: flex-end; margin-bottom: 6px; }
  .pop::backdrop { background: rgb(0 0 0 / 0.5); }
  .x {
    width: 36px; height: 36px; border-radius: 50%; border: 0; cursor: pointer; font-size: 1.4rem; line-height: 1;
    background: rgb(0 0 0 / 0.55); color: #fff;
  }
  @media (max-width: 560px) {
    .pop { width: 100vw; max-width: 100vw; height: 100dvh; max-height: 100dvh; margin: 0; padding: 8px; box-sizing: border-box; }
    .launch.floating { right: 14px; bottom: 14px; }
  }
</style>
