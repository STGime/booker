<!-- Head tags of a page: title, description, canonical, the page in the other
     language, social previews and structured data. -->
<script>
  import { LANGS, pageURL, BRAND, jsonLD } from '#lib/site.js';

  let { key, lang, title, description, noindex = false, ld = [] } = $props();
  const url = $derived(pageURL(key, lang));
</script>

<svelte:head>
  <title>{title}</title>
  <meta name="description" content={description} />
  {#if noindex}<meta name="robots" content="noindex" />{/if}
  <link rel="canonical" href={url} />
  {#each LANGS as l (l)}
    <link rel="alternate" hreflang={l} href={pageURL(key, l)} />
  {/each}
  <link rel="alternate" hreflang="x-default" href={pageURL(key, 'en')} />
  <meta property="og:type" content="website" />
  <meta property="og:site_name" content={BRAND.name} />
  <meta property="og:title" content={title} />
  <meta property="og:description" content={description} />
  <meta property="og:url" content={url} />
  <meta property="og:locale" content={({ de: 'de_DE', fr: 'fr_FR' })[lang] || 'en_GB'} />
  <meta name="twitter:card" content="summary" />
  <meta name="theme-color" content="#faf9f6" />
  {#if ld.length}
    {@html `<script type="application/ld+json">${jsonLD({ '@context': 'https://schema.org', '@graph': ld })}</script>`}
  {/if}
</svelte:head>
