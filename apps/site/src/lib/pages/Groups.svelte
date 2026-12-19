<!-- Features and benefits: groups of short items, plus a closing note. -->
<script>
  import Cta from '../components/Cta.svelte';
  import made from '../feature-shots.json';

  let { lang, c, page } = $props();
  // screenshots per language (scripts/feature-shots.mjs), English where there are none
  const shotLang = $derived(made[lang] ? lang : 'en');
</script>

<section class="intro">
  <div class="wrap">
    <h1>{page.h1}</h1>
    <p class="lead">{page.lead}</p>
  </div>
</section>
{#each page.groups as g, i (g.h)}
  <section class="block">
    <div class="wrap split">
      <div><p class="label">0{i + 1}</p><h2>{g.h}</h2></div>
      <dl class="items">
        {#each g.items as it (it.h)}<div><dt>{it.h}</dt><dd>{it.p}</dd></div>{/each}
      </dl>
    </div>
    {#if g.shots}
      <div class="wrap shots">
        {#each g.shots as s (s.id)}
          <figure class:wide={s.wide}>
            <div class="frame"><img src="/features/{shotLang}/{s.id}.webp" alt={s.cap} loading="lazy" decoding="async" /></div>
            <figcaption>{s.cap}</figcaption>
          </figure>
        {/each}
      </div>
    {/if}
  </section>
{/each}
{#if page.setupTitle}
  <section class="block">
    <div class="wrap split">
      <div><h2>{page.setupTitle}</h2></div>
      <p class="lead">{page.setupText}</p>
    </div>
  </section>
{/if}
<Cta {lang} {c} />

<style>
  .intro { padding: 64px 0 48px; }
  .intro h1 { max-width: 20ch; }
  .shots { display: flex; flex-wrap: wrap; gap: 40px 48px; align-items: flex-start; justify-content: center; margin-top: 48px; }
  .shots figure { margin: 0; flex: 0 1 440px; max-width: 100%; display: flex; flex-direction: column; align-items: center; }
  .shots figure.wide { flex: 1 1 100%; max-width: 1100px; }
  .frame { border: 1px solid var(--line); border-radius: 12px; overflow: hidden; background: #fff; box-shadow: 0 12px 32px -18px rgba(20, 20, 40, 0.35); max-width: 100%; }
  .frame img { display: block; width: 100%; height: auto; }
  figcaption { margin-top: 12px; max-width: 52ch; text-align: center; color: var(--muted); font-size: 0.92rem; }
</style>
