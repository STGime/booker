<script>
  import { path, FOR_CORE, FOR_PAGES } from '#lib/site.js';
  import WidgetDemo from '../components/WidgetDemo.svelte';
  import WaitlistForm from '../components/WaitlistForm.svelte';
  import Faq from '../components/Faq.svelte';
  import WidgetLooks from '../components/WidgetLooks.svelte';
  import VideoEmbed from '../components/VideoEmbed.svelte';

  let { lang, c } = $props();
  const h = $derived(c.pages.home);
  const p = (k) => path(k, lang);
  // product screenshots (static/shots, made from the demo venue): sizes
  // screenshots exist per language in SHOT_LANGS; others show the English ones
  const SHOT_LANGS = ['en', 'de', 'fr'];
  const shotLang = () => (SHOT_LANGS.includes(lang) ? lang : 'en');
  const size = (img) => (Array.isArray(SHOT[img]) ? SHOT[img] : SHOT[img][shotLang()]);
  const SHOT = {
    resources: { en: [1600, 1660], de: [1600, 1660], fr: [1536, 1660] },
    package: { en: [1600, 1252], de: [1600, 1252], fr: [1398, 1089] },
    dayplan: [1600, 1000],
    guests: [1600, 1000],
    import: { en: [1445, 903], de: [1445, 903], fr: [1445, 903] },
    quickcheck: { en: [1600, 1000], de: [1600, 1000], fr: [1600, 956] },
  };
  // the widget looks carousel (static/shots/widget-<look>-<lang>.webp)
  const LOOK = {
    standard: { en: [1120, 1548], de: [1120, 1632], fr: [1120, 1632] },
    blacklight: { en: [1120, 2096], de: [1120, 2096], fr: [1120, 2096] },
    kids: { en: [1120, 1538], de: [1120, 1580], fr: [1120, 1580] },
    minimal: { en: [1120, 1354], de: [1120, 1396], fr: [1120, 1396] },
    elegant: { en: [1120, 1076], de: [1120, 1118], fr: [1120, 1076] },
    button: { en: [1680, 1050], de: [1680, 1050], fr: [1680, 1050] },
  };
  const lookSize = (id) => LOOK[id][shotLang()];
</script>

<section class="hero">
  <div class="wrap grid">
    <div class="text">
      <p class="audience">{h.eyebrow}</p>
      <h1>{h.h1}</h1>
      <VideoEmbed video={h.video} {lang} poster="/video/kindergeburtstag.webp" />
      <p class="lead">{h.lead}</p>
      <ul class="points">
        {#each h.points as pt (pt)}<li>{pt}</li>{/each}
      </ul>
      <p class="ctas">
        <a class="btn primary" href="#waitlist">{c.common.waitlistCta}</a>
        <a class="btn" href={p('features')}>{c.nav.features}</a>
      </p>
    </div>
    <div id="demo"><WidgetDemo {lang} {c} /></div>
    <div class="benefits">
      <h2 class="label">{h.benefitsTitle}</h2>
      <dl>
        {#each h.benefits as b (b.h)}<div><dt>{b.h}</dt><dd>{b.p}</dd></div>{/each}
      </dl>
    </div>
  </div>
</section>

<section class="block pain" aria-labelledby="pain-h">
  <div class="wrap pgrid">
    <figure>
      <p class="label" id="pain-h">{h.pain.label}</p>
      <blockquote><p>{h.pain.quote}</p></blockquote>
      <figcaption>{h.pain.who}</figcaption>
    </figure>
    <div class="ptext">
      <p class="lead">{h.pain.problem}</p>
      <p class="fixline">{h.pain.fix}</p>
      <p><a class="btn" href={p('blog-party')}>{h.pain.link}&nbsp;→</a></p>
    </div>
  </div>
</section>

<section class="block see">
  <div class="wrap">
    <p class="label">{h.seeLabel}</p>
    <h2 class="wide">{h.seeTitle}</h2>
    <ol class="shots">
      {#each h.see as s, i (s.img)}
        <li class:flip={i % 2 === 1}>
          <div class="text">
            <span class="num" aria-hidden="true">0{i + 1}</span><h3>{s.h}</h3><p class="muted">{s.p}</p>
            {#if s.steps}<ol class="mini">{#each s.steps as st (st)}<li>{st}</li>{/each}</ol>{/if}
            {#if s.link}<p><a class="btn" href={p(s.link.key)}>{s.link.t}&nbsp;→</a></p>{/if}
          </div>
          {#if s.img === 'widget'}
            <figure class="frame widget looks"><WidgetLooks looks={h.looks} lang={shotLang()} sizes={lookSize} /></figure>
          {:else}
            <figure class="frame {s.img}">
              <img src="/shots/{s.img}-{shotLang()}.webp" alt={s.alt} width={size(s.img)[0]} height={size(s.img)[1]} loading="lazy" decoding="async" />
            </figure>
          {/if}
        </li>
        {#if s.img === 'widget' && h.ai}
          <li class="ai" aria-labelledby="ai-title">
            <div class="aihead">
              <span class="badge">{h.ai.badge}</span>
              <h3 id="ai-title">{h.ai.h}</h3>
              <p class="muted">{h.ai.p}</p>
            </div>
            <ol class="aisteps">
              {#each h.ai.steps as st, j (st.h)}
                <li>
                  <span class="num" aria-hidden="true">{j + 1}</span>
                  <h4>{st.h}</h4>
                  <div class="io" class:says={j === 0} class:out={j === 3}>
                    <span class="iolabel">{st.label}</span>
                    {#each st.box as line (line)}<span class="line">{line}</span>{/each}
                  </div>
                  <p class="muted">{st.p}</p>
                </li>
              {/each}
            </ol>
            <p class="result"><strong>{h.ai.resultLabel}</strong> {h.ai.result}</p>
          </li>
        {/if}
      {/each}
    </ol>
  </div>
</section>

<section class="block">
  <div class="wrap">
    <h2 class="wide">{h.jobsTitle}</h2>
    <ol class="jobs">
      {#each h.jobs as j, i (j.h)}
        <li><span class="num" aria-hidden="true">0{i + 1}</span><h3>{j.h}</h3><p class="muted">{j.p}</p></li>
      {/each}
    </ol>
  </div>
</section>

<section class="block">
  <div class="wrap split">
    <div><h2>{h.featuresTitle}</h2><p><a href={p('features')}>{c.common.learnMore}</a></p></div>
    <dl class="items">
      {#each h.features as f (f.h)}<div><dt>{f.h}</dt><dd>{f.p}</dd></div>{/each}
    </dl>
  </div>
</section>

<section class="block eu">
  <div class="wrap split">
    <div><p class="label">{h.euLabel}</p><h2>{h.euTitle}</h2></div>
    <div>
      <p class="lead">{h.euText}</p>
      <p><a href={p('eu')}>{h.euLink}</a></p>
    </div>
  </div>
</section>

<section class="block">
  <div class="wrap split">
    <div><h2>{h.venuesTitle}</h2><p class="muted">{h.venuesText}</p></div>
    <ul class="plain venues">
      {#each FOR_CORE as k (k)}
        <li><a href={p(k)}>{c.pages[k].h1}</a><br /><span class="muted">{c.pages[k].description}</span></li>
      {/each}
      <li>{h.venuesMore} {#each FOR_PAGES.filter((k) => !FOR_CORE.includes(k)) as k, i (k)}{i ? ' · ' : ''}<a href={p(k)}>{c.pages[k].short}</a>{/each}</li>
    </ul>
  </div>
</section>

<section class="block">
  <div class="wrap two">
    <div>
      <h2>{h.pricingTitle}</h2>
      <p class="muted">{h.pricingText}</p>
      <p><a href={p('pricing')}>{h.pricingLink}</a></p>
    </div>
    <div>
      <h2>{h.compareTitle}</h2>
      <p class="muted">{h.compareText}</p>
      <ul class="plain">
        <li><a href={p('vs-a')}>{c.pages['vs-a'].h1}</a></li>
        <li><a href={p('vs-b')}>{c.pages['vs-b'].h1}</a></li>
        <li><a href={p('vs-c')}>{c.pages['vs-c'].h1}</a></li>
      </ul>
    </div>
  </div>
</section>

<section class="block">
  <div class="wrap split">
    <div><h2>{c.faqTitle}</h2></div>
    <Faq items={h.faq} />
  </div>
</section>

<section class="block signup" id="waitlist">
  <div class="wrap split">
    <div><h2>{c.form.title}</h2></div>
    <div>
      <p class="lead">{c.form.lead}</p>
      <WaitlistForm {lang} {c} />
    </div>
  </div>
</section>

<style>
  .pain { background: var(--paper-2); }
  .pgrid { display: grid; grid-template-columns: 7fr 5fr; gap: 48px; align-items: center; }
  .pain figure { margin: 0; }
  .pain blockquote { margin: 10px 0 18px; position: relative; }
  .pain blockquote p { margin: 0; font-size: clamp(1.4rem, 2.4vw, 2rem); line-height: 1.35; font-weight: 600; color: var(--ink); text-wrap: pretty; }
  .pain blockquote::before { content: '“'; position: absolute; left: -0.55em; top: -0.35em; font-size: 4.2rem; line-height: 1; color: var(--primary); font-weight: 700; }
  .pain figcaption { font: 400 0.9rem/1.4 var(--mono); color: var(--muted); }
  .pain figcaption::before { content: '— '; }
  .ptext .lead { margin-top: 0; }
  .fixline { font-weight: 600; font-size: 1.05rem; line-height: 1.55; }
  @media (max-width: 900px) {
    .pgrid { grid-template-columns: 1fr; gap: 20px; }
    .pain blockquote::before { position: static; display: block; height: 0.5em; }
  }
  .hero { padding: 64px 0 80px; }
  .grid { display: grid; grid-template-columns: 1.05fr 1fr; gap: 0 56px; align-items: start; }
  /* the widget spans both rows on the right; benefits fill the left below the buttons */
  #demo { grid-column: 2; grid-row: 1 / span 2; }
  .benefits { grid-column: 1; grid-row: 2; margin-top: 48px; border-top: 2px solid var(--ink); padding-top: 18px; }
  .benefits h2 { margin: 0 0 18px; }
  .benefits dl { margin: 0; display: grid; grid-template-columns: 1fr 1fr; gap: 22px 32px; }
  .benefits dt { font-weight: 600; margin-bottom: 4px; }
  .benefits dd { margin: 0; color: var(--muted); font-size: 0.95rem; }
  /* who it is for: the first thing to read */
  .audience { display: inline-block; margin: 0; padding: 8px 16px; border-radius: 14px; background: color-mix(in srgb, var(--primary) 10%, transparent);
    border: 2px solid var(--primary); color: var(--primary); font-weight: 700; font-size: clamp(1.05rem, 1.7vw, 1.35rem); line-height: 1.3; }
  .text h1 { margin-top: 20px; max-width: 16ch; }
  .points { list-style: none; padding: 0; margin: 24px 0; display: flex; flex-wrap: wrap; gap: 8px 20px; }
  .points li { font-weight: 500; padding-left: 18px; position: relative; }
  .points li::before { content: ''; position: absolute; left: 0; top: 0.55em; width: 8px; height: 8px; background: var(--accent); }
  .ctas { display: flex; gap: 12px; flex-wrap: wrap; }
  .wide { max-width: 22ch; }
  .jobs { list-style: none; padding: 0; margin: 32px 0 0; display: grid; grid-template-columns: repeat(3, 1fr); gap: 40px; }
  .jobs li { border-top: 2px solid var(--ink); padding-top: 18px; }
  .num { font: 400 0.85rem var(--mono); color: var(--muted); display: block; margin-bottom: 10px; }
  .eu { background: var(--paper-2); }
  .two { display: grid; grid-template-columns: 1fr 1fr; gap: 56px; }
  .plain { padding-left: 1.1em; }
  .venues li { margin-bottom: 14px; }
  .signup { background: #fff; }
  @media (max-width: 560px) { .benefits dl { grid-template-columns: minmax(0, 1fr); } }
  @media (max-width: 960px) {
    /* minmax(0, …): long words, buttons or the widget must not widen the column past the screen */
    .grid, .two { grid-template-columns: minmax(0, 1fr); gap: 40px; }
    #demo, .benefits { grid-column: 1; grid-row: auto; }
    .benefits { margin-top: 0; }
    .jobs { grid-template-columns: minmax(0, 1fr); gap: 28px; }
    .hero { padding: 40px 0 56px; }
  }
  /* how it works: screenshot and text side by side, alternating */
  .shots { list-style: none; padding: 0; margin: 40px 0 0; display: grid; gap: 88px; }
  .shots li { display: grid; grid-template-columns: minmax(0, 4fr) minmax(0, 8fr); gap: 56px; align-items: center; }
  .shots li.flip { grid-template-columns: minmax(0, 8fr) minmax(0, 4fr); }
  .shots li.flip .text { order: 2; }
  .shots .text { border-top: 2px solid var(--ink); padding-top: 18px; }
  .shots h3 { font-size: 1.5rem; margin: 0 0 12px; letter-spacing: -0.01em; }
  .shots .text p { font-size: 1.08rem; line-height: 1.6; margin: 0; max-width: 46ch; }
  .mini { margin: 16px 0 0; padding-left: 1.3em; display: grid; gap: 6px; max-width: 46ch; }
  .shots .mini li { display: list-item; color: var(--ink); line-height: 1.5; }
  /* the AI free-text search, step by step: what goes in, what comes out */
  .shots li.ai { display: block; margin-top: -40px; padding: 32px; border: 2px solid var(--ink); border-radius: 14px; background: #fff; }
  .aihead { max-width: 70ch; }
  .aihead h3 { margin: 10px 0 10px; }
  .aihead p { margin: 0; font-size: 1.05rem; line-height: 1.6; }
  .badge { display: inline-block; padding: 3px 10px; border-radius: 999px; background: var(--primary); color: #fff; font: 600 0.78rem/1.4 var(--mono); letter-spacing: 0.04em; }
  .aisteps { list-style: none; padding: 0; margin: 28px 0 0; display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 24px; counter-reset: none; }
  .shots .aisteps li { display: flex; flex-direction: column; align-items: stretch; gap: 10px; position: relative; }
  .aisteps li:not(:last-child)::after { content: '→'; position: absolute; right: -19px; top: 64px; color: var(--muted); font-size: 1.1rem; }
  .aisteps h4 { margin: 0; font-size: 1.05rem; min-height: 2.6em; }
  .aisteps .num { margin: 0; }
  .aisteps p { margin: 0; font-size: 0.95rem; line-height: 1.5; }
  .io { border: 1px solid var(--line); border-radius: 10px; padding: 12px 14px; background: var(--paper-2); display: flex; flex-direction: column; gap: 4px; min-height: 108px; font-size: 0.95rem; }
  .io.says { background: #fff; border-color: var(--ink); }
  .io.says .line { font-style: italic; }
  .io.out { background: color-mix(in srgb, var(--ok) 8%, #fff); border-color: color-mix(in srgb, var(--ok) 45%, #fff); }
  .iolabel { font: 400 0.72rem/1.3 var(--mono); text-transform: uppercase; letter-spacing: 0.06em; color: var(--muted); margin-bottom: 2px; }
  .line { line-height: 1.45; }
  @media (max-width: 1180px) and (min-width: 901px) {
    .aisteps { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 28px 32px; }
    .aisteps li::after { display: none; }
  }
  .result { margin: 28px 0 0; padding-top: 18px; border-top: 1px solid var(--line); font-size: 1.05rem; line-height: 1.6; max-width: 80ch; }
  .frame { margin: 0; border-radius: 14px; overflow: hidden; border: 1px solid var(--line); background: #fff;
    box-shadow: 0 1px 2px rgb(28 27 34 / 0.06), 0 24px 48px -20px rgb(58 34 196 / 0.28), 10px 10px 0 var(--accent);
    aspect-ratio: 16 / 10; }
  .frame img { display: block; width: 100%; height: 100%; object-fit: cover; object-position: top center; }
  .frame.package img { object-position: bottom center; } /* the parts of the package */
  /* the widget as guests see it: whole, upright, on a soft violet ground */
  .frame.widget { aspect-ratio: 16 / 10; display: flex; align-items: center; justify-content: center; padding: 28px; box-sizing: border-box;
    background: radial-gradient(120% 90% at 30% 20%, #ece9fb, #d9d2fb 60%, #c9bef8); }
  .frame.widget.looks { aspect-ratio: auto; height: 700px; padding: 24px 20px 16px; }
  @media (max-width: 900px) {
    .shots { gap: 56px; }
    .shots li, .shots li.flip { grid-template-columns: minmax(0, 1fr); gap: 22px; }
    .shots li.flip .text { order: 0; }
    .shots li.ai { margin-top: 0; padding: 22px 18px; }
    .aisteps { grid-template-columns: minmax(0, 1fr); gap: 22px; }
    .aisteps h4 { min-height: 0; }
    .aisteps li:not(:last-child)::after { content: '↓'; right: auto; left: 50%; top: auto; bottom: -21px; }
    .frame { box-shadow: 0 16px 32px -16px rgb(58 34 196 / 0.28), 6px 6px 0 var(--accent); }
    .frame.widget { aspect-ratio: auto; padding: 20px; }
    .frame.widget.looks { height: auto; }
  }
</style>
