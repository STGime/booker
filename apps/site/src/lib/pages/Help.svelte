<!-- The help index: every guide, grouped, in the order to set up a venue. -->
<script>
  import { path } from '#lib/site.js';
  import HelpText from '../components/HelpText.svelte';

  let { lang, c } = $props();
  const h = $derived(c.pages.help);
  const g = (id) => c.pages[`help-${id}`];
</script>

<section class="intro">
  <div class="wrap">
    <h1>{h.h1}</h1>
    <p class="lead">{h.lead}</p>
  </div>
</section>

<section class="block">
  <div class="wrap groups">
    {#each h.groups as grp (grp.h)}
      <div class="group">
        <h2>{grp.h}</h2>
        <ol>
          {#each grp.ids as id (id)}
            <li>
              <a href={path(`help-${id}`, lang)}><strong>{g(id).h1}</strong></a>
              <span class="muted">{g(id).description}</span>
            </li>
          {/each}
        </ol>
      </div>
    {/each}
    <p class="ask"><HelpText s={h.ask} {lang} /></p>
  </div>
</section>

<style>
  .intro { padding: 64px 0 32px; }
  .groups { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 40px 56px; }
  .group h2 { font: 400 0.82rem/1.3 var(--mono); letter-spacing: 0.06em; text-transform: uppercase; color: var(--muted); border-bottom: 1px solid var(--ink); padding-bottom: 10px; margin: 0 0 6px; }
  ol { list-style: none; margin: 0; padding: 0; }
  li { border-bottom: 1px solid var(--line); }
  li a { display: block; padding: 14px 0 2px; color: var(--ink); text-decoration: none; font-size: 1.1rem; }
  li a:hover strong, li a:focus-visible strong { text-decoration: underline; }
  li .muted { display: block; padding: 0 0 14px; font-size: 0.95rem; line-height: 1.5; }
  .ask { grid-column: 1 / -1; margin: 8px 0 0; padding: 18px 20px; background: var(--paper-2); border-radius: 8px; max-width: 72ch; line-height: 1.6; }
  @media (max-width: 760px) { .groups { grid-template-columns: minmax(0, 1fr); } }
</style>
