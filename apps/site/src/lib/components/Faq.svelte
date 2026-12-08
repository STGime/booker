<!-- Questions and answers as plain text (open by default: no hidden
     content for readers or search engines). -->
<script>
  let { items } = $props();
</script>

<dl class="faq">
  {#each items as it (it.q)}
    <div><dt>{it.q}</dt><dd>{it.a}</dd></div>
  {/each}
</dl>

<style>
  .faq { margin: 0; }
  .faq > div { border-top: 1px solid var(--line); padding: 18px 0; }
  dt { font-weight: 600; margin-bottom: 6px; }
  dd { margin: 0; color: var(--muted); max-width: 70ch; }
</style>
