<!-- A few looks of the booking widget, one after the other: swipe or use the
     arrows (scroll snap, so it also works without JavaScript). It moves on
     by itself every few seconds while it is on screen, stops for good once
     someone steers it, pauses while hovered or focused, has a pause button,
     and doesn't move at all for people who asked for reduced motion. -->
<script>
  import { onMount } from 'svelte';
  let { looks, lang, sizes, every = 5000 } = $props();

  let track = $state();
  let current = $state(0);
  const total = $derived(looks.items.length);
  const label = (n) => looks.slide.replace('{n}', n).replace('{total}', total);

  const reduced = () => typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
  // only the track scrolls, never the page
  function go(i) {
    const n = (i + total) % total;
    track?.scrollTo({ left: n * track.clientWidth, behavior: reduced() ? 'auto' : 'smooth' });
  }

  let playing = $state(false); // the slideshow runs (until someone steers it)
  let held = $state(false); // hovered or focused: wait
  let seen = $state(false); // on screen
  onMount(() => {
    playing = !reduced();
    const io = new IntersectionObserver(([e]) => (seen = e.isIntersecting), { threshold: 0.4 });
    io.observe(track);
    return () => io.disconnect();
  });
  $effect(() => {
    if (!playing || held || !seen) return;
    const id = setInterval(() => { if (!document.hidden) go(current + 1); }, every);
    return () => clearInterval(id);
  });
  const steer = (f) => () => { playing = false; f(); };

  function onScroll() {
    if (!track) return;
    current = Math.round(track.scrollLeft / Math.max(1, track.clientWidth));
  }
  function onKey(e) {
    if (e.key === 'ArrowRight') { e.preventDefault(); playing = false; go(current + 1); }
    if (e.key === 'ArrowLeft') { e.preventDefault(); playing = false; go(current - 1); }
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class="looks" role="region" aria-roledescription="carousel" aria-label={looks.label}
  onmouseenter={() => (held = true)} onmouseleave={() => (held = false)} onfocusin={() => (held = true)} onfocusout={() => (held = false)}>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <ul class="track" bind:this={track} onscroll={onScroll} onkeydown={onKey} tabindex="0"
    ontouchstart={() => (playing = false)} onwheel={(e) => { if (Math.abs(e.deltaX) > Math.abs(e.deltaY)) playing = false; }}>
    {#each looks.items as it, i (it.id)}
      {@const sz = sizes(it.id)}
      <li class="slide {it.id}" role="group" aria-roledescription="slide" aria-label="{label(i + 1)}: {it.name}">
        <div class="pic"><img src="/shots/widget-{it.id}-{lang}.webp" alt={it.alt} width={sz[0]} height={sz[1]} loading={i ? 'lazy' : 'eager'} decoding="async" /></div>
        <p class="name">{it.name}</p>
      </li>
    {/each}
  </ul>
  <div class="nav">
    <button type="button" class="arrow" aria-label={looks.prev} onclick={steer(() => go(current - 1))}>‹</button>
    <div class="dots">
      {#each looks.items as it, i (it.id)}
        <button type="button" class="dot" class:on={i === current} aria-label="{label(i + 1)}: {it.name}" aria-current={i === current ? 'true' : undefined} onclick={steer(() => go(i))}></button>
      {/each}
    </div>
    <button type="button" class="arrow" aria-label={looks.next} onclick={steer(() => go(current + 1))}>›</button>
    <button type="button" class="arrow play" aria-label={playing ? looks.pause : looks.play} title={playing ? looks.pause : looks.play} onclick={() => { playing = !playing; if (playing) go(current + 1); }}>
      {#if playing}<svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true"><rect x="2" y="1.5" width="3" height="9" rx="0.8" /><rect x="7" y="1.5" width="3" height="9" rx="0.8" /></svg>
      {:else}<svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true"><path d="M3 1.5v9l7.5-4.5z" /></svg>{/if}
    </button>
  </div>
</div>

<style>
  .looks { display: flex; flex-direction: column; height: 100%; width: 100%; min-width: 0; }
  .track { list-style: none; margin: 0; padding: 0; display: flex; overflow-x: auto; scroll-snap-type: x mandatory; scrollbar-width: none; flex: 1; min-height: 0; outline-offset: 4px; }
  .track::-webkit-scrollbar { display: none; }
  .slide { flex: 0 0 100%; scroll-snap-align: start; display: flex; flex-direction: column; align-items: center; justify-content: center; min-height: 0; gap: 10px; }
  .pic { flex: 1; min-height: 0; display: flex; align-items: center; justify-content: center; width: 100%; }
  .pic img { width: auto; height: 100%; max-height: 540px; max-width: 100%; object-fit: contain; border-radius: 12px; box-shadow: 0 18px 40px -12px rgb(28 27 34 / 0.35); background: #fff; }
  .slide.button .pic img { height: auto; width: 100%; max-height: none; }
  .name { margin: 0; font-weight: 600; font-size: 0.95rem; color: var(--ink); }
  .nav { display: flex; align-items: center; justify-content: center; gap: 14px; padding-top: 10px; }
  .arrow { width: 36px; height: 36px; border-radius: 50%; border: 1px solid var(--line); background: #fff; font-size: 1.4rem; line-height: 1; cursor: pointer; color: var(--ink); display: grid; place-items: center; padding: 0 0 3px; }
  .arrow:hover { border-color: var(--ink); }
  .play { padding: 0; fill: var(--ink); }
  .dots { display: flex; gap: 8px; }
  .dot { width: 9px; height: 9px; border-radius: 50%; border: 0; padding: 0; background: rgb(28 27 34 / 0.25); cursor: pointer; }
  .dot.on { background: var(--ink); transform: scale(1.25); }
  .arrow:focus-visible, .dot:focus-visible { outline: 2px solid var(--ink); outline-offset: 3px; }
  @media (max-width: 900px) {
    .pic img { height: auto; width: 100%; max-width: 420px; max-height: none; }
  }
</style>
