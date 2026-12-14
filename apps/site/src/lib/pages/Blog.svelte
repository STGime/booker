<!-- The blog: its articles, newest first. -->
<script>
  import { path, POSTS } from '#lib/site.js';

  let { lang, c } = $props();
  const b = $derived(c.pages.blog);
  const day = (iso) => new Intl.DateTimeFormat(c.locale.replace('_', '-'), { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${iso}T12:00:00Z`));
</script>

<section class="intro">
  <div class="wrap">
    <h1>{b.h1}</h1>
    <p class="lead">{b.lead}</p>
  </div>
</section>
<section class="block">
  <div class="wrap">
    <ul class="posts">
      {#each POSTS as post (post.key)}
        {@const a = c.pages[post.key]}
        <li>
          <article>
            <p class="meta"><time datetime={post.date}>{day(post.date)}</time>{' · '}{b.by} {a.author}</p>
            <h2><a href={path(post.key, lang)}>{a.h1}</a></h2>
            <p class="muted">{a.lead}</p>
            <p><a href={path(post.key, lang)} aria-hidden="true" tabindex="-1">{b.read}</a></p>
          </article>
        </li>
      {/each}
    </ul>
  </div>
</section>

<style>
  .intro { padding: 64px 0 24px; }
  .posts { list-style: none; margin: 0; padding: 0; display: grid; gap: 28px; max-width: 760px; }
  .posts li { border-top: 2px solid var(--ink); padding-top: 18px; }
  .meta { font: 400 0.82rem/1.4 var(--mono); color: var(--muted); margin: 0 0 8px; }
  h2 { margin: 0 0 10px; font-size: 1.6rem; }
  h2 a { color: inherit; text-decoration: none; }
  h2 a:hover { text-decoration: underline; }
</style>
