<script>
  import Cta from '../components/Cta.svelte';

  let { lang, c } = $props();
  const pg = $derived(c.pages.eu);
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
        <thead><tr>{#each pg.tableHead as th (th)}<th scope="col">{th}</th>{/each}</tr></thead>
        <tbody>
          {#each pg.table as row (row[0])}<tr><th scope="row">{row[0]}</th><td>{row[1]}</td><td>{row[2]}</td></tr>{/each}
        </tbody>
      </table>
    </div>
    <p class="note">{pg.honest}</p>
  </div>
</section>
<section class="block">
  <div class="wrap">
    <dl class="items">
      {#each pg.points as it (it.h)}<div><dt>{it.h}</dt><dd>{it.p}</dd></div>{/each}
    </dl>
  </div>
</section>
<Cta {lang} {c} />

<style>
  .intro { padding: 64px 0 40px; }
  th[scope='row'] { font-weight: 500; }
</style>
