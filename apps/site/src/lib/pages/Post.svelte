<!-- One blog article. -->
<script>
  import { path, POSTS } from '#lib/site.js';
  import Cta from '../components/Cta.svelte';

  let { lang, c, key } = $props();
  const a = $derived(c.pages[key]);
  const date = $derived(POSTS.find((p) => p.key === key)?.date);
  const day = (iso) => new Intl.DateTimeFormat(c.locale.replace('_', '-'), { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${iso}T12:00:00Z`));
</script>

<article>
  <header class="intro">
    <div class="wrap narrow">
      <p class="back"><a href={path('blog', lang)}>← {a.back}</a></p>
      <h1>{a.h1}</h1>
      <p class="meta">{#if date}<time datetime={date}>{day(date)}</time>{' · '}{/if}{c.pages.blog.by} {a.author}</p>
      <p class="lead">{a.lead}</p>
    </div>
  </header>
  <div class="wrap narrow body">
    {#each a.sections as s (s.h)}
      <section>
        <h2>{s.h}</h2>
        {#each s.p as para (para)}<p>{para}</p>{/each}
      </section>
    {/each}
  </div>
</article>
<Cta {lang} {c} />

<style>
  .narrow { max-width: 720px; }
  .intro { padding: 56px 0 8px; }
  .intro h1 { max-width: 22ch; }
  .back { margin: 0 0 18px; font-size: 0.95rem; }
  .meta { font: 400 0.82rem/1.4 var(--mono); color: var(--muted); margin: 0 0 16px; }
  .body { padding-bottom: 40px; }
  .body section { margin-top: 36px; }
  .body h2 { font-size: 1.45rem; margin: 0 0 12px; }
  .body p { font-size: 1.08rem; line-height: 1.7; margin: 0 0 14px; }
</style>
