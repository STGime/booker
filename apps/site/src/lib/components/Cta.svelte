<!-- The closing call to action of a page: demo and waiting list. -->
<script>
  import { path } from '#lib/site.js';

  let { lang, c } = $props();
</script>

<section class="block cta">
  <div class="wrap row">
    <h2>{c.form.title}</h2>
    <p class="btns">
      <a class="btn primary" href={`${path('home', lang)}#waitlist`}>{c.common.waitlistCta}</a>
      <a class="btn" href={`${path('home', lang)}#demo`}>{c.common.demoCta}</a>
    </p>
  </div>
</section>

<style>
  .cta { background: var(--paper-2); }
  .row { display: flex; justify-content: space-between; align-items: center; gap: 24px; flex-wrap: wrap; }
  .row h2 { margin: 0; }
  .btns { display: flex; gap: 12px; margin: 0; flex-wrap: wrap; }
</style>
