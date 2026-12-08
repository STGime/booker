<script>
  import { path } from '#lib/site.js';
  import Cta from '../components/Cta.svelte';

  let { lang, c } = $props();
  const pg = $derived(c.pages.compare);
</script>

<section class="intro">
  <div class="wrap">
    <h1>{pg.h1}</h1>
    <p class="lead">{pg.lead}</p>
  </div>
</section>
<section class="block">
  <div class="wrap">
    <div class="scroll">
      <table class="data">
        <thead><tr>{#each pg.tableHead as th, i (i)}<th scope="col">{th}</th>{/each}</tr></thead>
        <tbody>
          {#each pg.rows as row (row[0])}
            <tr><th scope="row">{row[0]}</th>{#each row.slice(1) as v, i (i)}<td class:us={i === 0}>{v}</td>{/each}</tr>
          {/each}
        </tbody>
      </table>
    </div>
    <p class="note">{c.common.asOf}</p>
  </div>
</section>
<section class="block">
  <div class="wrap split">
    <div><h2>{pg.pagesTitle}</h2></div>
    <dl class="items">
      {#each pg.pages as it (it.key)}<div><dt><a href={path(it.key, lang)}>{it.h}</a></dt><dd>{it.p}</dd></div>{/each}
    </dl>
  </div>
</section>
<Cta {lang} {c} />

<style>
  .intro { padding: 64px 0 40px; }
  th[scope='row'] { font-weight: 500; white-space: nowrap; }
  td.us { font-weight: 500; }
</style>
