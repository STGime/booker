<!-- Features and benefits: groups of short items, plus a closing note. -->
<script>
  import Cta from '../components/Cta.svelte';

  let { lang, c, page } = $props();
</script>

<section class="intro">
  <div class="wrap">
    <h1>{page.h1}</h1>
    <p class="lead">{page.lead}</p>
  </div>
</section>
{#each page.groups as g, i (g.h)}
  <section class="block">
    <div class="wrap split">
      <div><p class="label">0{i + 1}</p><h2>{g.h}</h2></div>
      <dl class="items">
        {#each g.items as it (it.h)}<div><dt>{it.h}</dt><dd>{it.p}</dd></div>{/each}
      </dl>
    </div>
  </section>
{/each}
{#if page.setupTitle}
  <section class="block">
    <div class="wrap split">
      <div><h2>{page.setupTitle}</h2></div>
      <p class="lead">{page.setupText}</p>
    </div>
  </section>
{/if}
<Cta {lang} {c} />

<style>
  .intro { padding: 64px 0 48px; }
  .intro h1 { max-width: 20ch; }
</style>
