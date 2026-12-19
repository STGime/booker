<!-- Switching from CentralPlanner: what comes over, example exports to
     try, what goes where, and the import in real screenshots (the ones of
     the import guide, scripts/help-shots.mjs). -->
<script>
  import { path } from '#lib/site.js';
  import Cta from '../components/Cta.svelte';
  import Faq from '../components/Faq.svelte';
  import sample from '../switch-sample.json';
  import shots from '../help-shots.json';

  let { lang, c } = $props();
  const pg = $derived(c.pages.switch);
  const shotLang = $derived(shots[lang] ? lang : 'en');
  const shot = (n) => (shots[shotLang]?.import?.includes(n) ? `/help/${shotLang}/import-${n}.webp` : '');

  // a few of CentralPlanner's columns, so the tables fit on a page
  const pick = (part, cols) => {
    const idx = cols.map((col) => sample[part].head.indexOf(col));
    return { head: cols, rows: sample[part].rows.map((r) => idx.map((i) => r[i])), total: sample[part].total };
  };
  const contacts = pick('contacts', ['CentralPlanner Kontakt ID', 'Anrede', 'Vorname', 'Nachname', 'E-Mail', 'Firmenname', 'Schlagworte', 'Newsletter']);
  const bookings = pick('bookings', ['ID', 'Datum', 'Uhrzeit', 'Anzahl Gäste', 'Dauer in Minuten', 'Raum', 'Tisch', 'Status']);
</script>

<section class="intro">
  <div class="wrap">
    <h1>{pg.h1}</h1>
    <p class="lead">{pg.lead}</p>
    <p class="links">
      <a class="btn primary" href={path('help-import', lang)}>{pg.guideLink}&nbsp;→</a>
      {#each pg.files as f (f.href)}<a class="btn" href={f.href} download>{f.label}</a>{/each}
    </p>
  </div>
</section>

<section class="block">
  <div class="wrap">
    <h2>{pg.comes.h}</h2>
    <dl class="items">
      {#each pg.comes.points as it (it.h)}<div><dt>{it.h}</dt><dd>{it.p}</dd></div>{/each}
    </dl>
  </div>
</section>

<section class="block" aria-labelledby="sample-h">
  <div class="wrap">
    <h2 id="sample-h">{pg.sample.h}</h2>
    <p class="text">{pg.sample.p}</p>
    {#each [[pg.sample.contactsH, contacts, pg.files[0]], [pg.sample.bookingsH, bookings, pg.files[1]]] as [h, t, f] (h)}
      <h3>{h}</h3>
      <div class="scroll">
        <table class="data sample" lang="de">
          <thead><tr>{#each t.head as th (th)}<th scope="col">{th}</th>{/each}</tr></thead>
          <tbody>{#each t.rows as r, i (i)}<tr>{#each r as v, j (j)}<td>{v}</td>{/each}</tr>{/each}</tbody>
        </table>
      </div>
      <p class="muted small">{t.total} {pg.sample.rows} · <a href={f.href} download>{f.label}</a></p>
    {/each}
  </div>
</section>

<section class="block" aria-labelledby="map-h">
  <div class="wrap">
    <h2 id="map-h">{pg.map.h}</h2>
    <p class="text">{pg.map.p}</p>
    <div class="maps">
      {#each ['contacts', 'bookings', 'status'] as part (part)}
        {@const m = pg.map[part]}
        <div>
          <h3>{m.h}</h3>
          <table class="data map">
            <thead><tr>{#each pg.map.head as th (th)}<th scope="col">{th}</th>{/each}</tr></thead>
            <tbody>{#each m.rows as r (r[0])}<tr><th scope="row" lang="de"><code>{r[0]}</code></th><td>{r[1]}</td></tr>{/each}</tbody>
          </table>
          {#if m.unused}<p class="muted small">{m.unused}</p>{/if}
        </div>
      {/each}
    </div>
  </div>
</section>

<section class="block" aria-labelledby="steps-h">
  <div class="wrap">
    <h2 id="steps-h">{pg.steps.h}</h2>
    <p class="text">{pg.steps.p}</p>
    <ol class="pics">
      {#each pg.steps.items as st (st.n)}
        <li>
          <div><h3>{st.h}</h3><p class="muted">{st.p}</p></div>
          {#if shot(st.n)}<figure class="frame"><img src={shot(st.n)} alt={st.h} loading="lazy" decoding="async" /></figure>{/if}
        </li>
      {/each}
    </ol>
    <p><a class="btn" href={path('help-import', lang)}>{pg.guideLink}&nbsp;→</a></p>
  </div>
</section>

<section class="block">
  <div class="wrap">
    <h2>{pg.rules.h}</h2>
    <ul class="rules">{#each pg.rules.items as t (t)}<li>{t}</li>{/each}</ul>
  </div>
</section>

<section class="block">
  <div class="wrap split">
    <div><h2>{c.faqTitle}</h2></div>
    <Faq items={pg.faq} />
  </div>
</section>
<Cta {lang} {c} />

<style>
  .intro { padding: 64px 0 40px; }
  .intro h1 { max-width: 22ch; }
  .links { display: flex; flex-wrap: wrap; gap: 10px; }
  .text { max-width: 70ch; }
  h3 { margin: 28px 0 10px; }
  .sample { font-size: 0.85rem; white-space: nowrap; }
  .sample td, .sample th { padding-right: 18px; }
  .small { font-size: 0.85rem; }
  .maps { display: grid; grid-template-columns: repeat(auto-fit, minmax(360px, 1fr)); gap: 0 40px; align-items: start; }
  .map { font-size: 0.92rem; }
  .map th[scope='row'] { font-weight: 400; width: 42%; }
  .map code { font-size: 0.85rem; }
  .pics { list-style: none; padding: 0; margin: 0; display: grid; gap: 40px; }
  .pics li { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 2fr); gap: 32px; align-items: start; }
  .pics h3 { margin-top: 0; }
  .frame { margin: 0; justify-self: start; max-width: 100%; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; background: #fff; }
  .frame img { display: block; max-width: 100%; max-height: 640px; width: auto; height: auto; }
  .rules { max-width: 70ch; padding-left: 20px; }
  .rules li { margin: 0 0 8px; }
  @media (max-width: 760px) { .pics li { grid-template-columns: minmax(0, 1fr); gap: 12px; } .maps { grid-template-columns: minmax(0, 1fr); } }
</style>
