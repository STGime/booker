<script>
  // A short guided tour (first sign-in to the demo): a few bubbles, each
  // pointing at the part of the app it explains.
  let { t, steps, onDone = () => {} } = $props(); // steps: [{ target: selector, text: key, title: key }]
  let i = $state(0);
  let box = $state(null); // the target's rectangle
  const step = $derived(steps[i]);

  function measure() {
    const el = document.querySelector(step?.target);
    if (!el) { box = null; return; }
    el.scrollIntoView({ block: 'nearest' });
    const r = el.getBoundingClientRect();
    box = { top: r.top, left: r.left, width: r.width, height: r.height };
  }
  $effect(() => {
    void i;
    measure();
    const on = () => measure();
    addEventListener('resize', on);
    addEventListener('scroll', on, true);
    return () => { removeEventListener('resize', on); removeEventListener('scroll', on, true); };
  });
  // below the target, or above it near the bottom of the screen
  const W = 320;
  const pos = $derived.by(() => {
    if (!box) return 'top: 30%; left: 50%; transform: translateX(-50%);';
    const vw = innerWidth, vh = innerHeight;
    const left = Math.min(Math.max(12, box.left + box.width / 2 - W / 2), vw - W - 12);
    const below = box.top + box.height + 14;
    return below + 180 < vh ? `top: ${below}px; left: ${left}px;` : `bottom: ${vh - box.top + 14}px; left: ${left}px;`;
  });
  const arrowLeft = $derived(box ? Math.min(Math.max(18, box.left + box.width / 2 - Number(/left: ([\d.]+)px/.exec(pos)?.[1] || 0)), W - 18) : 0);
  const up = $derived(!!box && pos.startsWith('top'));
  const next = () => (i < steps.length - 1 ? i++ : onDone());
  const onkey = (e) => { if (e.key === 'Escape') onDone(); if (e.key === 'ArrowRight') next(); if (e.key === 'ArrowLeft' && i > 0) i--; };
</script>

<svelte:window onkeydown={onkey} />

{#if box}<div class="ring" style="top: {box.top - 6}px; left: {box.left - 6}px; width: {box.width + 12}px; height: {box.height + 12}px;" aria-hidden="true"></div>{/if}
<div class="bubble" class:up class:down={box && !up} style="{pos} --arrow: {arrowLeft}px;" role="dialog" aria-live="polite" aria-label={t(step.title)}>
  <p class="count">{i + 1} / {steps.length}</p>
  <h3>{t(step.title)}</h3>
  <p>{t(step.text)}</p>
  <div class="acts">
    <button class="linkish" onclick={onDone}>{t('tourSkip')}</button>
    <span class="grow"></span>
    {#if i > 0}<button onclick={() => i--}>{t('tourBack')}</button>{/if}
    <button class="primary" onclick={next}>{i < steps.length - 1 ? t('tourNext') : t('tourDone')}</button>
  </div>
</div>

<style>
  .ring { position: fixed; z-index: 50; border-radius: 12px; pointer-events: none; box-shadow: 0 0 0 3px var(--primary), 0 0 0 9999px rgb(28 27 34 / 0.28);
    transition: all 0.25s ease; }
  .bubble { position: fixed; z-index: 51; width: 320px; max-width: calc(100vw - 24px); box-sizing: border-box; background: var(--card); border-radius: 14px;
    padding: 16px 18px 14px; box-shadow: 0 14px 40px rgb(28 27 34 / 0.25); border: 1px solid var(--line); }
  .bubble.up::before, .bubble.down::after { content: ''; position: absolute; left: calc(var(--arrow) - 8px); width: 16px; height: 16px; background: var(--card);
    transform: rotate(45deg); border: 1px solid var(--line); }
  .bubble.up::before { top: -9px; border-right: 0; border-bottom: 0; }
  .bubble.down::after { bottom: -9px; border-left: 0; border-top: 0; }
  .count { margin: 0 0 2px; font-size: 0.8rem; color: var(--muted); }
  h3 { margin: 0 0 6px; font-size: 1.1rem; }
  p { margin: 0 0 12px; line-height: 1.45; }
  .acts { display: flex; gap: 8px; align-items: center; }
  .grow { flex: 1; }
  .linkish { background: none; border: 0; padding: 0; min-height: 0; color: var(--muted); cursor: pointer; text-decoration: underline; }
  @media (prefers-reduced-motion: reduce) { .ring { transition: none; } }
</style>
