<script>
  // The name field of a new booking that finds returning guests: typing a
  // name, phone number or email lists known guests; picking one fills in
  // their contact details.
  let { client, t, value = $bindable(''), label, dateText = (iso) => iso, onpick = () => {} } = $props();

  const id = `gs-${Math.random().toString(36).slice(2, 8)}`;
  let results = $state([]);
  let open = $state(false);
  let active = $state(-1);
  let picked = $state(''); // the text a pick filled in: no search for it
  let seq = 0;
  let timer;

  function input() {
    clearTimeout(timer);
    const q = value.trim();
    if (q.length < 2 || q === picked) {
      results = [];
      open = false;
      return;
    }
    timer = setTimeout(async () => {
      const my = ++seq;
      try {
        const gs = await client.findGuests(q);
        if (my !== seq) return;
        results = gs.slice(0, 8);
        open = results.length > 0;
        active = -1;
      } catch {
        if (my === seq) { results = []; open = false; }
      }
    }, 250);
  }

  function pick(g) {
    value = g.name || value;
    picked = value.trim();
    open = false;
    results = [];
    onpick(g);
  }

  function keydown(e) {
    if (!open) return;
    if (e.key === 'ArrowDown') { e.preventDefault(); active = (active + 1) % results.length; }
    else if (e.key === 'ArrowUp') { e.preventDefault(); active = (active - 1 + results.length) % results.length; }
    else if (e.key === 'Enter' && active >= 0) { e.preventDefault(); pick(results[active]); }
    else if (e.key === 'Escape') { e.preventDefault(); open = false; }
  }

  const contact = (g) => [g.phone, g.email].filter(Boolean).join(' · ');
  const history = (g) => {
    const parts = [];
    if (g.visits) parts.push(g.visits === 1 ? t('guestVisitOne') : t('guestVisitsN', { n: g.visits }));
    if (g.lastVisit) parts.push(t('guestLastVisit', { date: dateText(g.lastVisit) }));
    if (g.upcoming) parts.push(t('guestUpcomingN', { n: g.upcoming }));
    return parts.join(' · ');
  };
</script>

<div class="gs">
  <label for={id}>{label}</label>
  <input {id} bind:value oninput={input} onkeydown={keydown} onblur={() => setTimeout(() => (open = false), 150)}
    onfocus={() => results.length && (open = true)} required autocomplete="off" placeholder={t('guestSearchPlaceholder')}
    role="combobox" aria-expanded={open} aria-controls="{id}-list" aria-autocomplete="list"
    aria-activedescendant={open && active >= 0 ? `${id}-${active}` : undefined} />
  {#if open}
    <ul id="{id}-list" role="listbox" aria-label={t('guestMatches')}>
      <li class="head" aria-hidden="true">{t('guestMatches')}</li>
      {#each results as g, i (g.key)}
        <li id="{id}-{i}" role="option" aria-selected={i === active} class:active={i === active}
          onmousedown={(e) => { e.preventDefault(); pick(g); }} onmouseenter={() => (active = i)}>
          <span class="name">{g.name || contact(g)}{#if g.company}<span class="co"> · {g.company}</span>{/if}</span>
          {#if g.name && contact(g)}<span class="sub">{contact(g)}</span>{/if}
          {#if history(g)}<span class="sub">{history(g)}</span>{/if}
          {#if g.noShows}<span class="warn">{t('noShowsCount', { n: g.noShows })}</span>{/if}
          {#if g.tags?.length}<span class="tags">{#each g.tags as tag}<span class="tag">{tag}</span>{/each}</span>{/if}
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .gs { position: relative; display: flex; flex-direction: column; gap: 6px; font-size: 0.85rem; color: var(--muted); }
  ul { position: absolute; top: 100%; left: 0; right: 0; z-index: 20; margin: 4px 0 0; padding: 4px; list-style: none; background: #fff;
    border: 1px solid var(--line); border-radius: 10px; box-shadow: 0 10px 28px rgba(0,0,0,0.14); max-height: 340px; overflow-y: auto; }
  li { display: flex; flex-direction: column; gap: 2px; padding: 8px 10px; border-radius: 8px; cursor: pointer; color: var(--ink); }
  li.head { cursor: default; padding: 4px 10px 6px; font-size: 0.75rem; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); }
  li.active { background: var(--primary-soft); }
  .name { font-weight: 600; font-size: 0.95rem; }
  .co { font-weight: 400; color: var(--muted); }
  .sub { font-size: 0.82rem; color: var(--muted); }
  .warn { font-size: 0.8rem; color: var(--bad); }
  .tags { display: flex; flex-wrap: wrap; gap: 4px; margin-top: 2px; }
  .tag { font-size: 0.72rem; padding: 1px 7px; border-radius: 999px; background: var(--paper-2); color: var(--ink); }
</style>
