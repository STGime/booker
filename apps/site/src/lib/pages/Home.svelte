<script>
  import { path } from '#lib/site.js';
  import WidgetDemo from '../components/WidgetDemo.svelte';
  import WaitlistForm from '../components/WaitlistForm.svelte';
  import Faq from '../components/Faq.svelte';

  let { lang, c } = $props();
  const h = $derived(c.pages.home);
  const p = (k) => path(k, lang);
</script>

<section class="hero">
  <div class="wrap grid">
    <div class="text">
      <p class="audience">{h.eyebrow}</p>
      <h1>{h.h1}</h1>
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
        <li><a href={p('vs-centralplanner')}>{c.pages['vs-centralplanner'].h1}</a></li>
        <li><a href={p('vs-bookingkit')}>{c.pages['vs-bookingkit'].h1}</a></li>
        <li><a href={p('vs-resmio')}>{c.pages['vs-resmio'].h1}</a></li>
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
  .signup { background: #fff; }
  @media (max-width: 560px) { .benefits dl { grid-template-columns: 1fr; } }
  @media (max-width: 960px) {
    .grid, .two { grid-template-columns: 1fr; gap: 40px; }
    #demo, .benefits { grid-column: 1; grid-row: auto; }
    .benefits { margin-top: 0; }
    .jobs { grid-template-columns: 1fr; gap: 28px; }
    .hero { padding: 40px 0 56px; }
  }
</style>
