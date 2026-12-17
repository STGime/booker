<script>
  import { path } from '#lib/site.js';
  import Cta from '../components/Cta.svelte';
  import Faq from '../components/Faq.svelte';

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
<section class="block">
  <div class="wrap split">
    <div><h2>{page.more.h}</h2></div>
    <div class="prose">{#each page.more.p as t (t)}<p>{t}</p>{/each}</div>
  </div>
</section>
<section class="block facts" aria-labelledby="facts-h">
  <div class="wrap">
    <h2 id="facts-h">{c.common.factsTitle}</h2>
    <ul class="figures">
      {#each page.facts as f (f.n + f.url)}
        <li><span class="n">{f.n}</span><p>{f.p}</p><p class="src">{c.common.source}: <a href={f.url} rel="noopener" target="_blank">{f.src}</a></p></li>
      {/each}
    </ul>
    <p class="muted note">{c.common.factsNote}</p>
  </div>
</section>
<section class="block">
  <div class="wrap split">
    <div><h2>{c.faqTitle}</h2></div>
    <Faq items={page.faq} />
  </div>
</section>
<Cta {lang} {c} />

<style>
  .intro { padding: 64px 0 40px; }
  .intro h1 { max-width: 20ch; }
  .prose p { margin: 0 0 1em; max-width: 65ch; }
  .figures { list-style: none; padding: 0; margin: 0; display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 24px; }
  .figures li { border-top: 2px solid currentColor; padding-top: 12px; }
  .figures .n { display: block; font-size: 2rem; font-weight: 700; line-height: 1.1; margin-bottom: 6px; }
  .figures p { margin: 0 0 8px; }
  .figures .src { font-size: 0.8rem; opacity: 0.75; }
  .note { font-size: 0.85rem; margin-top: 20px; }
</style>
