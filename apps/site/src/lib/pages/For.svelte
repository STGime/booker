<script>
  import { path } from '#lib/site.js';
  import Cta from '../components/Cta.svelte';

  let { lang, c, page } = $props();
</script>

<section class="intro">
  <div class="wrap">
    <h1>{page.h1}</h1>
    <p class="lead">{page.lead}</p>
    <p><a class="btn" href={`${path('home', lang)}#demo`}>{c.common.demoCta}</a></p>
  </div>
</section>
<section class="block">
  <div class="wrap">
    <dl class="items">
      {#each page.points as it (it.h)}<div><dt>{it.h}</dt><dd>{it.p}</dd></div>{/each}
    </dl>
    <p><a href={path('features', lang)}>{c.common.learnMore}</a></p>
  </div>
</section>
<Cta {lang} {c} />

<style>
  .intro { padding: 64px 0 40px; }
  .intro h1 { max-width: 20ch; }
</style>
