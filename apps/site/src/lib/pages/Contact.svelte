<script>
  let { c } = $props();
  const pg = $derived(c.pages.contact);
</script>

<section class="intro">
  <div class="wrap">
    <h1>{pg.h1}</h1>
    <p class="lead">{pg.lead}</p>
    <table class="data">
      <tbody>
        {#each pg.items as it (it[1] + it[0])}<tr><th scope="row">{it[0]}</th><td><a href={`mailto:${it[1]}`}>{it[1]}</a></td></tr>{/each}
      </tbody>
    </table>
    <p class="muted addr">{pg.address}</p>
  </div>
</section>

<style>
  .intro { padding: 64px 0 80px; }
  th[scope='row'] { font-weight: 500; }
  .addr { margin-top: 24px; }
</style>
