<!-- Legal notice, privacy policy, terms: headings, paragraphs and lists. -->
<script>
  let { doc } = $props();
</script>

<article class="wrap legal">
  <h1>{doc.h1}</h1>
  <p class="muted">{doc.updated}</p>
  {#each doc.sections as s, i (i)}
    <section>
      {#if s.h}<h2>{s.h}</h2>{/if}
      {#each s.blocks as b, j (j)}
        {#if typeof b === 'string'}<p>{b}</p>{:else}<ul>{#each b.list as li (li)}<li>{li}</li>{/each}</ul>{/if}
      {/each}
    </section>
  {/each}
</article>

<style>
  .legal { max-width: 820px; padding-top: 56px; padding-bottom: 80px; }
  h2 { font-size: 1.25rem; margin-top: 2em; }
  ul { padding-left: 1.2em; }
</style>
