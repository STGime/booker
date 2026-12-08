<script>
  import { page } from '$app/state';
  import { copy } from '#lib/copy/index.js';
  import { langOf, path } from '#lib/site.js';

  const lang = $derived(langOf(page.url.pathname));
  const c = $derived(copy[lang]);
</script>

<svelte:head><title>404</title><meta name="robots" content="noindex" /></svelte:head>
<main class="wrap" style="padding: 96px 28px">
  <p class="label">404</p>
  <h1>{c.notFound.h1}</h1>
  <p class="lead">{c.notFound.p}</p>
  <p><a class="btn" href={path('home', lang)}>{c.confirm.back}</a></p>
</main>
