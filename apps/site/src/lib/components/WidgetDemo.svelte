<!-- The real booking widget on a demo venue with test data ("this is how it
     looks for your guests"). The script comes from our own server. -->
<script>
  import { onMount } from 'svelte';
  import { BRAND, DEMO_VENUE } from '#lib/site.js';

  let { lang, c } = $props();
  let api = $state('');
  let state = $state('loading'); // loading | ready | failed

  onMount(() => {
    api = location.origin;
    if (customElements.get(BRAND.widgetTag)) {
      state = 'ready';
      return;
    }
    const s = document.createElement('script');
    s.src = '/widget.js';
    s.async = true;
    s.onload = () => (state = 'ready');
    s.onerror = () => (state = 'failed');
    document.head.appendChild(s);
  });
</script>

<figure class="demo" aria-labelledby="demo-label">
  <figcaption>
    <span id="demo-label" class="label">{c.widget.label}</span>
  </figcaption>
  <div class="frame">
    {#if state === 'failed'}
      <p class="muted state">{c.widget.failed}</p>
    {:else if state === 'loading' || !api}
      <p class="muted state">{c.widget.loading}</p>
    {/if}
    {#if api && state !== 'failed'}
      <svelte:element this={BRAND.widgetTag} {api} venue={DEMO_VENUE} {lang} theme="light"></svelte:element>
    {/if}
  </div>
  <p class="small muted note">{c.widget.note}</p>
</figure>

<style>
  .demo { margin: 0; }
  figcaption { margin-bottom: 10px; }
  .frame { border: 1px solid var(--ink); border-radius: 8px; background: #fff; padding: 18px; min-height: 420px; box-shadow: 8px 8px 0 var(--paper-2); }
  .state { margin: 0; }
  .note { margin-top: 14px; }
</style>
