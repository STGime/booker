<!-- A YouTube video that loads nothing from YouTube until the visitor clicks
     play (privacy-enhanced youtube-nocookie.com; the site's CSP allows only that
     frame source). The privacy policy, section 2, describes it. -->
<script>
  import { path } from '#lib/site.js';

  let { video, lang, poster, width = 1280, height = 720 } = $props();
  let playing = $state(false);
  const src = $derived(`https://www.youtube-nocookie.com/embed/${video.id}?autoplay=1&rel=0&hl=${lang}`);
</script>

<figure class="video">
  <div class="frame" style="aspect-ratio: {width} / {height}">
    {#if playing}
      <iframe
        {src}
        title={video.play}
        allow="autoplay; encrypted-media; picture-in-picture; fullscreen"
        referrerpolicy="strict-origin-when-cross-origin"
        allowfullscreen
      ></iframe>
    {:else}
      <button type="button" onclick={() => (playing = true)} aria-label={video.play}>
        <img src={poster} alt="" {width} {height} loading="eager" />
        <span class="play" aria-hidden="true">
          <svg viewBox="0 0 24 24" width="34" height="34"><path d="M8 5v14l11-7z" fill="currentColor" /></svg>
        </span>
      </button>
    {/if}
  </div>
  <figcaption>{video.note} <a href={path('privacy', lang)}>{video.privacy}</a></figcaption>
</figure>

<style>
  .video { margin: 20px 0 8px; }
  .frame { position: relative; width: 100%; border-radius: 14px; overflow: hidden; background: var(--paper-2); box-shadow: 0 10px 30px rgba(28, 27, 34, 0.12); }
  button { all: unset; cursor: pointer; display: block; width: 100%; height: 100%; position: relative; }
  button:focus-visible { outline: 3px solid var(--primary); outline-offset: 3px; }
  img { display: block; width: 100%; height: 100%; object-fit: cover; }
  .play { position: absolute; left: 72%; top: 46%; transform: translate(-50%, -50%); width: 76px; height: 76px; border-radius: 50%; background: var(--primary); color: #fff; display: flex; align-items: center; justify-content: center; box-shadow: 0 6px 20px rgba(91, 61, 245, 0.45); transition: transform 0.15s; }
  .play svg { margin-left: 4px; }
  button:hover .play { transform: translate(-50%, -50%) scale(1.08); }
  iframe { position: absolute; inset: 0; width: 100%; height: 100%; border: 0; }
  figcaption { margin-top: 8px; font-size: 0.82rem; color: var(--muted); }
</style>
