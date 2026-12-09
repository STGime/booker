<!-- The link from the waiting-list email: confirms the address. -->
<script>
  import { onMount } from 'svelte';
  import { path } from '#lib/site.js';
  import WaitlistForm from '../components/WaitlistForm.svelte';

  let { lang, c } = $props();
  let state = $state('checking'); // checking | ok | bad

  onMount(async () => {
    const t = new URLSearchParams(location.search).get('t') || '';
    // the token stays out of the address bar and the browser history
    history.replaceState(null, '', location.pathname);
    try {
      const res = await fetch('/v1/waitlist/confirm', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token: t }),
      });
      state = res.ok ? 'ok' : 'bad';
    } catch {
      state = 'bad';
    }
  });
</script>

<section class="wrap box" aria-live="polite">
  {#if state === 'checking'}
    <h1>{c.confirm.checking}</h1>
  {:else if state === 'ok'}
    <h1>{c.confirm.ok}</h1>
    <p class="lead">{c.confirm.okHint}</p>
    <p class="acts"><a class="btn" href="/app/">{c.confirm.openDemo}</a> <a href={path('home', lang)}>{c.confirm.back}</a></p>
  {:else}
    <h1>{c.confirm.bad}</h1>
    <p class="lead">{c.confirm.badHint}</p>
    <WaitlistForm {lang} {c} id="again" />
  {/if}
</section>

<style>
  .acts { display: flex; gap: 20px; align-items: center; flex-wrap: wrap; }
  .box { padding-top: 72px; padding-bottom: 96px; max-width: 820px; }
</style>
