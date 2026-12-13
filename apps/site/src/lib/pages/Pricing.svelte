<script>
  import { path } from '#lib/site.js';
  import Faq from '../components/Faq.svelte';
  import Cta from '../components/Cta.svelte';

  let { lang, c } = $props();
  const pg = $derived(c.pages.pricing);
  const cell = (v) => (v === true ? '✓' : v === false ? '–' : v);
</script>

<section class="intro">
  <div class="wrap">
    <h1>{pg.h1}</h1>
    <p class="lead">{pg.lead}</p>
  </div>
</section>

<section class="block">
  <div class="wrap">
    <div class="plans">
      {#each pg.plans as plan (plan.name)}
        <div class="plan" class:featured={plan.featured}>
          <h2>{plan.name}</h2>
          <p class="price"><strong>{plan.price}</strong> <span class="muted">{plan.per}</span></p>
          <p class="muted">{plan.lead}</p>
          <a class="btn" class:primary={plan.featured} href={`${path('home', lang)}#waitlist`}>{plan.cta}</a>
        </div>
      {/each}
    </div>
    <div class="scroll">
      <table class="data compare">
        <thead><tr><th></th>{#each pg.plans as plan (plan.name)}<th scope="col">{plan.name}</th>{/each}</tr></thead>
        <tbody>
          {#each pg.rows as r (r.group || r.label)}
            {#if r.group}
              <tr class="group"><th scope="colgroup" colspan={pg.plans.length + 1}>{r.group}</th></tr>
            {:else}
              <tr><th scope="row">{r.label}</th>{#each r.values as v, i (i)}<td class:yes={v === true} class:no={v === false}>{cell(v)}</td>{/each}</tr>
            {/if}
          {/each}
        </tbody>
      </table>
    </div>
    <p class="note">{pg.note}</p>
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
  .plans { display: grid; grid-template-columns: repeat(3, 1fr); gap: 0; border: 1px solid var(--ink); border-radius: 8px; margin-bottom: 40px; background: #fff; }
  .plan { padding: 28px; border-left: 1px solid var(--line); display: flex; flex-direction: column; }
  .plan:first-child { border-left: 0; }
  .plan.featured { background: var(--paper-2); }
  .plan h2 { font-size: 1.3rem; }
  .price strong { font-size: 2.2rem; font-weight: 600; letter-spacing: -0.02em; }
  .plan .btn { margin-top: auto; align-self: flex-start; }
  .compare th[scope='row'] { font-weight: 500; }
  .compare td { white-space: nowrap; text-align: center; }
  .compare th[scope='row'] { white-space: normal; }
  .compare td.yes { color: var(--ok); font-weight: 600; }
  .compare td.no { color: var(--muted); }
  .compare tr.group th { padding-top: 28px; font: 400 0.78rem/1.3 var(--mono); letter-spacing: 0.06em; text-transform: uppercase; color: var(--muted); border-bottom: 1px solid var(--ink); text-align: left; }
  @media (max-width: 760px) {
    .plans { grid-template-columns: minmax(0, 1fr); }
    .plan { border-left: 0; border-top: 1px solid var(--line); }
    .plan:first-child { border-top: 0; }
  }
</style>
