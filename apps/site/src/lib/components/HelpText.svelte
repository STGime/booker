<!-- A help text: the app's buttons and tabs ([[key]] in help.js) in bold, as the app names them. -->
<script>
  import { parts } from '#lib/help.js';

  let { s, lang } = $props();
</script>

{#each parts(s, lang) as x, i (i)}{#if x.label}<strong class="ui">{x.label}</strong>{:else}{x.text}{/if}{/each}

<style>
  .ui { font-weight: 600; background: var(--paper-2); border: 1px solid var(--line); border-radius: 4px; padding: 0 5px; white-space: nowrap; }
</style>
