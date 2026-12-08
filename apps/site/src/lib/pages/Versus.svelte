<script>
  import Cta from '../components/Cta.svelte';

  let { lang, c, page, them } = $props();
</script>

<section class="intro">
  <div class="wrap">
    <h1>{page.h1}</h1>
    <p class="lead">{page.lead}</p>
  </div>
</section>
<section class="block">
  <div class="wrap two">
    <div>
      <p class="label">{them}</p>
      <ul>{#each page.them as t (t)}<li>{t}</li>{/each}</ul>
      {#if page.example}<p class="note">{page.example}</p>{/if}
    </div>
    <div>
      <p class="label">{c.pages.compare.tableHead[1]}</p>
      <ul class="us">{#each page.us as t (t)}<li>{t}</li>{/each}</ul>
    </div>
  </div>
</section>
<section class="block">
  <div class="wrap split">
    <div><h2>{page.switchTitle}</h2></div>
    <div>
      <p class="lead">{page.switchText}</p>
      <div class="sources">
        <p>{c.common.asOf}</p>
        <p class="label">{c.common.sources}</p>
        <ul>{#each page.sources as s (s[1])}<li><a href={s[1]} rel="nofollow noopener">{s[0]}</a></li>{/each}</ul>
      </div>
    </div>
  </div>
</section>
<Cta {lang} {c} />

<style>
  .intro { padding: 64px 0 40px; }
  .intro h1 { max-width: 20ch; }
  .two { display: grid; grid-template-columns: 1fr 1fr; gap: 56px; }
  ul { padding-left: 1.1em; }
  li { margin: 0 0 10px; }
  .us li::marker { color: var(--primary); }
  @media (max-width: 860px) { .two { grid-template-columns: 1fr; gap: 32px; } }
</style>
