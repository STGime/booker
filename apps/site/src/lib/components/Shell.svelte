<!-- Header, footer and the log-in dialog around every page. -->
<script>
  import { path, BRAND, LANGS, LANG_SWITCH, OTHER_SYSTEMS } from '#lib/site.js';
  import LoginModal from './LoginModal.svelte';
  import AskUs from './AskUs.svelte';

  let { key, lang, c, children } = $props();
  const others = $derived(LANGS.filter((l) => l !== lang));
  let loginOpen = $state(false);
  let menuOpen = $state(false);
  const p = (k) => path(k, lang);
</script>

<a class="skip" href="#main">{c.nav.skip}</a>
<header class="top">
  <div class="wrap bar">
    <a class="logo" href={p('home')} aria-label={c.nav.home}><span class="mark" aria-hidden="true"></span>{BRAND.name}</a>
    <button class="menu" aria-expanded={menuOpen} aria-controls="nav" onclick={() => (menuOpen = !menuOpen)}>{c.nav.menu}</button>
    <nav id="nav" class:open={menuOpen} aria-label={c.nav.menu}>
      <a href={p('features')} aria-current={key === 'features' ? 'page' : undefined}>{c.nav.features}</a>
      <a href={p('why')} aria-current={key === 'why' ? 'page' : undefined}>{c.nav.why}</a>
      <a href={p('pricing')} aria-current={key === 'pricing' ? 'page' : undefined}>{c.nav.pricing}</a>
      <a href={p('eu')} aria-current={key === 'eu' ? 'page' : undefined}>{c.nav.eu}</a>
      <a href={p('compare')} aria-current={key.startsWith('vs-') || key === 'compare' ? 'page' : undefined}>{c.nav.compare}</a>
      <a href={p('help')} aria-current={key === 'help' || key.startsWith('help-') ? 'page' : undefined}>{c.pages.help.h1}</a>
      {#each others as o (o)}
        <a class="lang" href={path(key, o)} hreflang={o} lang={o} aria-label={LANG_SWITCH[o].label} title={LANG_SWITCH[o].label}
          onclick={() => { document.cookie = `site_lang=${o}; path=/; max-age=31536000; SameSite=Lax`; }}>{LANG_SWITCH[o].short}</a>
      {/each}
      <button class="link login" onclick={() => (loginOpen = true)}>{c.nav.login}</button>
      <a class="btn primary" href={`${p('home')}#waitlist`}>{c.nav.waitlist}</a>
    </nav>
  </div>
</header>

<main id="main">
  {@render children()}
</main>

<footer class="foot">
  <div class="wrap cols">
    <div>
      <p class="logo"><span class="mark" aria-hidden="true"></span>{BRAND.name}</p>
      <p class="muted small">{c.footer.tagline}</p>
      <p class="muted small">{c.footer.operator}</p>
    </div>
    <div>
      <p class="label">{c.footer.product}</p>
      <ul>
        <li><a href={p('features')}>{c.nav.features}</a></li>
        <li><a href={p('why')}>{c.nav.why}</a></li>
        <li><a href={p('pricing')}>{c.nav.pricing}</a></li>
        <li><a href={p('eu')}>{c.nav.eu}</a></li>
        <li><a href={p('help')}>{c.pages.help.h1}</a></li>
        <li><a href="/v1/docs">{c.footer.docs}</a></li>
      </ul>
    </div>
    <div>
      <p class="label">{c.footer.forVenues}</p>
      <ul>
        <li><a href={p('for-bowling')}>{c.pages['for-bowling'].h1}</a></li>
        <li><a href={p('for-minigolf')}>{c.pages['for-minigolf'].h1}</a></li>
        <li><a href={p('for-activities')}>{c.pages['for-activities'].h1}</a></li>
        <li><a href={p('for-party')}>{c.pages['for-party'].h1}</a></li>
      </ul>
    </div>
    <div>
      <p class="label">{c.footer.compare}</p>
      <ul>
        <li><a href={p('vs-a')}>{c.pages['vs-a'].h1}</a></li>
        <li><a href={p('vs-b')}>{c.pages['vs-b'].h1}</a></li>
        <li><a href={p('vs-c')}>{c.pages['vs-c'].h1}</a></li>
      </ul>
      <p class="label">{c.footer.company}</p>
      <ul>
        <li><a href={p('blog')}>{c.footer.blog}</a></li>
        <li><a href={p('contact')}>{c.pages.contact.h1}</a></li>
        <li><a href={p('legal-notice')}>{c.pages['legal-notice'].title.split(' | ')[0]}</a></li>
        <li><a href={p('privacy')}>{c.pages.privacy.title.split(' | ')[0]}</a></li>
        <li><a href={p('terms')}>{c.pages.terms.title.split(' | ')[0]}</a></li>
        <li><a href={p('dpa')}>{c.pages.dpa.title.split(' | ')[0]}</a></li>
      </ul>
    </div>
  </div>
  <div class="wrap powered">
    <a href="https://eurobase.app" rel="noopener" target="_blank"><img src="/eurobase-mark.svg" alt="" width="22" height="22" />{c.footer.poweredBy}</a>
  </div>
  <p class="wrap others">
    <span>{c.footer.others}</span>
    {#each OTHER_SYSTEMS as o (o.url)}<a href={o.url} rel="nofollow noopener" target="_blank">{o.name}</a>{/each}
  </p>
  <!-- a quiet landscape to end the page on (generated artwork, art/prompts.json) -->
  <div class="art" aria-hidden="true"><p class="big"><span class="mark"></span>{BRAND.name}</p></div>
</footer>

<LoginModal bind:open={loginOpen} {lang} {c} />
<AskUs {lang} {c} />

<style>
  .skip { position: absolute; left: -999px; top: 8px; background: #fff; padding: 8px 12px; z-index: 10; }
  .skip:focus { left: 8px; }
  .others { margin-top: 10px; font-size: 0.75rem; color: var(--muted); display: flex; flex-wrap: wrap; gap: 4px 12px; }
  .others a { color: var(--muted); }
  .powered { margin-top: 24px; font-size: 0.85rem; }
  .powered a { display: inline-flex; align-items: center; gap: 8px; color: var(--muted); text-decoration: none; }
  .powered a:hover { text-decoration: underline; }
  .powered img { display: block; }
  .top { border-bottom: 1px solid var(--line); background: var(--paper); }
  .bar { display: flex; align-items: center; gap: 24px; min-height: 80px; }
  .logo { display: inline-flex; align-items: center; gap: 14px; font-weight: 700; font-size: 1.6rem; letter-spacing: -0.02em; color: var(--ink); text-decoration: none; margin: 0; }
  .mark { width: 20px; height: 20px; background: var(--primary); border-radius: 4px; box-shadow: 6px 6px 0 var(--accent); margin-bottom: 6px; }
  nav { margin-left: auto; display: flex; align-items: center; gap: 22px; }
  nav a:not(.btn) { color: var(--ink); text-decoration: none; font-size: 0.97rem; }
  nav a:not(.btn):hover, nav a[aria-current='page'] { text-decoration: underline; }
  nav .lang { font-family: var(--mono); font-size: 0.85rem; }
  .link { background: none; border: 0; font: inherit; font-size: 0.97rem; color: var(--ink); cursor: pointer; padding: 0; }
  .link:hover { text-decoration: underline; }
  .menu { display: none; margin-left: auto; background: none; border: 1px solid var(--ink); border-radius: 6px; font: inherit; padding: 6px 12px; cursor: pointer; }
  @media (max-width: 1040px) {
    .menu { display: block; }
    nav { display: none; position: absolute; left: 0; right: 0; top: 80px; background: var(--paper); border-bottom: 1px solid var(--line); flex-direction: column; align-items: flex-start; padding: 16px 28px 24px; gap: 14px; z-index: 5; }
    nav.open { display: flex; }
    .top { position: relative; }
  }
  .foot { border-top: 1px solid var(--line); background: var(--paper-2); padding: 56px 0 0; margin-top: 0; }
  .art { position: relative; height: clamp(260px, 30vw, 460px); display: flex; align-items: flex-end; justify-content: center;
    background: linear-gradient(var(--paper-2), rgb(241 239 233 / 0) 45%),
      image-set(url('/footer-art.webp') type('image/webp'), url('/footer-art.jpg') type('image/jpeg')) center bottom / cover no-repeat; }
  @media (max-width: 900px) {
    .art { background: linear-gradient(var(--paper-2), rgb(241 239 233 / 0) 45%),
      image-set(url('/footer-art-1200.webp') type('image/webp'), url('/footer-art-1200.jpg') type('image/jpeg')) center bottom / cover no-repeat; }
  }
  .big { display: inline-flex; align-items: center; gap: 0.35em; margin: 0 0 0.35em; color: var(--ink); font-weight: 700;
    font-size: clamp(2.6rem, 9vw, 7.5rem); letter-spacing: -0.03em; line-height: 1; text-shadow: 0 0 28px rgb(250 249 246 / 0.9), 0 0 8px rgb(250 249 246 / 0.7); }
  .big .mark { width: 0.42em; height: 0.42em; border-radius: 0.09em; background: var(--primary); box-shadow: 0.12em 0.12em 0 var(--accent); margin: 0; }
  .cols { display: grid; grid-template-columns: 2fr 1fr 1.3fr 1.3fr; gap: 32px; }
  .foot ul { list-style: none; padding: 0; margin: 8px 0 24px; }
  .foot li { margin: 6px 0; font-size: 0.95rem; }
  .foot a { color: var(--ink); }
  @media (max-width: 860px) { .cols { grid-template-columns: 1fr 1fr; } }
  @media (max-width: 520px) { .cols { grid-template-columns: minmax(0, 1fr); } }
</style>
