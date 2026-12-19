<!-- One help guide: where in the app, numbered steps, tips, the next guide. -->
<script>
  import { path, HELP_GUIDES } from '#lib/site.js';
  import HelpText from '../components/HelpText.svelte';
  import shots from '../help-shots.json';

  let { lang, c, id } = $props();
  const h = $derived(c.pages.help);
  const g = $derived(c.pages[`help-${id}`]);
  // the next guide in the index's order
  const order = $derived(h.groups.flatMap((x) => x.ids));
  const next = $derived(order[order.indexOf(id) + 1]);
  // the step's screenshot (scripts/help-shots.mjs), in this language or
  // else English
  const shotLang = $derived(shots[lang] ? lang : 'en');
  const shot = (n) => (shots[shotLang]?.[id]?.includes(n) ? `/help/${shotLang}/${id}-${n}.webp` : '');
</script>

<article>
  <header class="intro">
    <div class="wrap narrow">
      <p class="back"><a href={path('help', lang)}>← {h.all}</a></p>
      <h1>{g.h1}</h1>
      <p class="lead">{g.intro}</p>
      <p class="where"><span class="lbl">{h.where}</span> <HelpText s={g.where} {lang} /></p>
      {#if id === 'import'}<p class="also"><a href={path('switch', lang)}>{c.pages.switch.h1}&nbsp;→</a></p>{/if}
    </div>
  </header>
  <div class="wrap narrow body">
    <ol class="steps">
      {#each g.steps as st, i (i)}
        <li>
          <span class="n" aria-hidden="true">{i + 1}</span>
          <div>
            <h2>{st.h}</h2>
            <p><HelpText s={st.p} {lang} /></p>
            {#if shot(i + 1)}<img class="shot" src={shot(i + 1)} alt={st.h} loading="lazy" decoding="async" />{/if}
          </div>
        </li>
      {/each}
    </ol>
    {#if g.tips.length}
      <aside class="tips">
        <h2>{h.tips}</h2>
        <ul>{#each g.tips as t (t)}<li><HelpText s={t} {lang} /></li>{/each}</ul>
      </aside>
    {/if}
    <nav class="more">
      {#if next}<a class="btn primary" href={path(`help-${next}`, lang)}>{h.next}: {c.pages[`help-${next}`].h1} →</a>{/if}
      <a class="btn" href={path('help', lang)}>{h.all}</a>
    </nav>
    <p class="ask"><HelpText s={h.ask} {lang} /></p>
  </div>
</article>

<style>
  .narrow { max-width: 760px; }
  .intro { padding: 56px 0 8px; }
  .back { margin: 0 0 18px; font-size: 0.95rem; }
  .where { margin: 18px 0 0; padding: 12px 16px; border: 1px solid var(--line); border-radius: 8px; background: #fff; line-height: 2; }
  .where .lbl { font: 400 0.78rem/1.3 var(--mono); letter-spacing: 0.06em; text-transform: uppercase; color: var(--muted); margin-right: 8px; }
  .body { padding-bottom: 56px; }
  .steps { list-style: none; margin: 32px 0 0; padding: 0; counter-reset: s; }
  .steps > li { display: grid; grid-template-columns: 44px minmax(0, 1fr); gap: 16px; padding: 22px 0; border-top: 1px solid var(--line); }
  .steps > li:last-child { border-bottom: 1px solid var(--line); }
  .n { width: 36px; height: 36px; border-radius: 50%; background: var(--ink); color: #fff; display: grid; place-items: center; font-weight: 700; font-size: 1.05rem; }
  .steps h2 { font-size: 1.2rem; margin: 5px 0 8px; }
  .steps p { margin: 0; font-size: 1.08rem; line-height: 1.75; }
  .shot { display: block; max-width: 100%; height: auto; margin: 14px 0 0; border: 1px solid var(--line); border-radius: 8px; background: #fff; }
  .tips { margin: 32px 0 0; padding: 20px 22px; background: var(--paper-2); border-radius: 8px; }
  .tips h2 { font-size: 1.05rem; margin: 0 0 10px; }
  .tips ul { margin: 0; padding-left: 20px; display: grid; gap: 10px; line-height: 1.7; }
  .more { display: flex; flex-wrap: wrap; gap: 12px; margin: 36px 0 0; }
  .ask { margin: 28px 0 0; color: var(--muted); line-height: 1.7; }
  @media (max-width: 480px) {
    .steps > li { grid-template-columns: 32px minmax(0, 1fr); gap: 12px; }
    .n { width: 30px; height: 30px; font-size: 0.95rem; }
    .steps p { font-size: 1.02rem; }
  }
</style>
