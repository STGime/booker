<script>
  // The platform inbox (superusers): conversations with venues by status,
  // answers and internal notes, saved replies, new conversations and
  // announcements.
  import { fmtWhen } from './lib/inbox.js';

  let { client, t, lang, errText = (e) => e.message, venues = [], openId = '' } = $props();

  const FILTERS = ['open', 'waiting', 'closed', 'announcements', 'all'];
  let filter = $state('open');
  let list = $state(null);
  let counts = $state({});
  let open = $state(null);
  let err = $state('');
  let busy = $state(false);
  let reply = $state('');
  let internal = $state(false);
  let saved = $state([]);
  let composing = $state(false);
  let draft = $state({ venueId: '', subject: '', body: '', email: false });
  let editSaved = $state(false);

  async function load() {
    try {
      const r = await client.inbox(filter);
      list = r.threads;
      counts = r.counts || {};
    } catch (e) {
      err = errText(e);
    }
  }
  async function loadSaved() {
    try { saved = await client.savedReplies(); } catch (e) { err = errText(e); }
  }
  $effect(() => { filter; load(); });
  loadSaved();
  if (openId) show(openId);

  async function show(id) {
    err = '';
    composing = false;
    try {
      open = await client.inboxThread(id);
      reply = '';
      internal = false;
      load();
    } catch (e) {
      err = errText(e);
    }
  }
  async function run(fn) {
    busy = true;
    err = '';
    try {
      const r = await fn();
      if (r?.thread) open = r;
      load();
      return true;
    } catch (e) {
      err = errText(e);
      return false;
    } finally {
      busy = false;
    }
  }
  async function send(e) {
    e.preventDefault();
    if (await run(() => client.inboxReply(open.thread.id, reply, internal))) { reply = ''; internal = false; }
  }
  async function start(e) {
    e.preventDefault();
    if (await run(() => client.inboxStart({ ...draft }))) { composing = false; draft = { venueId: '', subject: '', body: '', email: false }; }
  }
  function useSaved(ev) {
    const x = saved.find((s) => s.id === ev.target.value);
    if (x) reply = reply ? reply + '\n\n' + x.body : x.body;
    ev.target.value = '';
  }
  async function storeSaved() {
    try {
      saved = await client.putSavedReplies(saved.filter((s) => s.title.trim() && s.body.trim()));
      editSaved = false;
    } catch (e) {
      err = errText(e);
    }
  }
  const when = (iso) => fmtWhen(iso, lang);
  const filterLabel = (f) => t(`inbox_${f}`) + (counts[f] != null ? ` (${counts[f]})` : '');
</script>

<section aria-labelledby="inbox-h">
  <div class="head">
    <h3 id="inbox-h">{t('inboxTitle')}</h3>
    <span class="acts">
      <button onclick={() => (editSaved = !editSaved)}>{t('savedReplies')}</button>
      <button class="primary" onclick={() => { composing = true; open = null; }}>{t('inboxNew')}</button>
    </span>
  </div>
  {#if err}<p class="error" role="alert">{err}</p>{/if}

  {#if editSaved}
    <div class="saved">
      {#each saved as s, i (s.id)}
        <div class="srow">
          <input bind:value={s.title} placeholder={t('savedTitle')} maxlength="100" aria-label={t('savedTitle')} />
          <textarea bind:value={s.body} rows="2" maxlength="5000" aria-label={t('msgBody')}></textarea>
          <button class="danger" onclick={() => (saved = saved.filter((_, j) => j !== i))}>{t('remove')}</button>
        </div>
      {/each}
      <div class="row">
        <button onclick={() => (saved = [...saved, { id: Math.random().toString(36).slice(2, 10), title: '', body: '' }])}>{t('savedAdd')}</button>
        <button class="primary" onclick={storeSaved}>{t('save')}</button>
      </div>
    </div>
  {/if}

  <div class="filters" role="tablist" aria-label={t('inboxTitle')}>
    {#each FILTERS as f}
      <button role="tab" aria-selected={filter === f} class:active={filter === f} onclick={() => { filter = f; open = null; }}>{filterLabel(f)}</button>
    {/each}
  </div>

  {#if composing}
    <form class="compose" onsubmit={start}>
      <label>{t('inboxTo')}
        <select bind:value={draft.venueId}>
          <option value="">{t('inboxAnnouncement')}</option>
          {#each venues.filter((v) => !v.demo) as v (v.id)}<option value={v.id}>{v.name}</option>{/each}
        </select>
      </label>
      {#if !draft.venueId}<label class="check"><input type="checkbox" bind:checked={draft.email} /> {t('inboxAlsoEmail')}</label>{/if}
      <label>{t('msgSubject')} <input bind:value={draft.subject} maxlength="200" required /></label>
      <label>{t('msgBody')} <textarea bind:value={draft.body} rows="6" maxlength="5000" required></textarea></label>
      <div class="row">
        <button class="primary" disabled={busy || !draft.subject.trim() || !draft.body.trim()}>{t('msgSend')}</button>
        <button type="button" onclick={() => (composing = false)}>{t('cancel')}</button>
      </div>
    </form>
  {:else if open}
    <div class="thread">
      <button class="link" onclick={() => (open = null)}>← {t('msgBack')}</button>
      <h4>{open.thread.subject}
        {#if open.thread.announcement}<span class="badge">{t('msgAnnouncement')}</span>{:else}<span class="badge s-{open.thread.status}">{t(`inbox_${open.thread.status}`)}</span>{/if}
      </h4>
      {#if !open.thread.announcement}
        <div class="row">
          {#each ['open', 'waiting', 'closed'] as s}
            {#if s !== open.thread.status}<button disabled={busy} onclick={() => run(() => client.inboxStatus(open.thread.id, s))}>{t(`inboxSet_${s}`)}</button>{/if}
          {/each}
        </div>
      {/if}
      <ol class="bubbles">
        {#each open.messages as m (m.id)}
          <li class:ours={m.from_side === 'platform'} class:note={m.internal}>
            <p class="meta">{m.internal ? t('inboxNote') + ' · ' : ''}{m.author || '–'} · {when(m.created_at)}</p>
            <p class="text">{m.body}</p>
          </li>
        {/each}
      </ol>
      <form onsubmit={send}>
        {#if saved.length}
          <select onchange={useSaved} aria-label={t('savedReplies')}>
            <option value="">{t('savedInsert')}</option>
            {#each saved as s (s.id)}<option value={s.id}>{s.title}</option>{/each}
          </select>
        {/if}
        <textarea bind:value={reply} rows="5" maxlength="5000" aria-label={t('msgReply')}></textarea>
        <label class="check"><input type="checkbox" bind:checked={internal} disabled={open.thread.announcement} /> {t('inboxInternal')}</label>
        <button class="primary" disabled={busy || !reply.trim() || open.thread.announcement && !internal}>{internal ? t('inboxAddNote') : t('msgSend')}</button>
      </form>
    </div>
  {:else if list === null}
    <p class="muted">{t('loading')}</p>
  {:else if !list.length}
    <p class="muted">{t('msgNone')}</p>
  {:else}
    <ul class="list">
      {#each list as th (th.id)}
        <li class:unread={th.unread}>
          <button class="item" onclick={() => show(th.id)}>
            <span class="subj">{#if th.unread}<span class="dot" aria-label={t('msgUnread')}></span>{/if}<strong>{th.announcement ? t('msgAnnouncement') : th.venueName}</strong> · {th.subject}</span>
            <span class="muted">{th.announcement ? '' : t(`inbox_${th.status}`) + ' · '}{when(th.updated_at)}</span>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .head { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
  .acts, .row { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
  .filters { display: flex; gap: 6px; flex-wrap: wrap; margin: 12px 0; }
  .filters button.active { background: var(--primary-soft); border-color: var(--primary); }
  .list { list-style: none; margin: 0; padding: 0; }
  .list li { border-top: 1px solid var(--line-soft); }
  .item { display: flex; justify-content: space-between; gap: 12px; width: 100%; text-align: left; background: none; border: 0; padding: 10px 2px; cursor: pointer; font: inherit; flex-wrap: wrap; }
  .unread .subj { font-weight: 600; }
  .dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: var(--primary); margin-right: 8px; vertical-align: middle; }
  .compose, .thread form { display: flex; flex-direction: column; gap: 10px; margin-top: 10px; max-width: 760px; }
  .compose label { display: flex; flex-direction: column; gap: 4px; }
  .check { display: flex; gap: 8px; align-items: center; }
  .bubbles { list-style: none; padding: 0; margin: 10px 0; display: flex; flex-direction: column; gap: 10px; max-width: 760px; }
  .bubbles li { background: var(--paper-2, #f4f2ee); border-radius: 12px; padding: 10px 14px; max-width: 90%; }
  .bubbles li.ours { align-self: flex-end; background: var(--primary-soft, #ece8ff); }
  .bubbles li.note { background: #fff6d6; border: 1px dashed #e0c25a; }
  .meta { margin: 0 0 4px; font-size: 0.8rem; color: var(--muted); }
  .text { margin: 0; white-space: pre-wrap; }
  .badge { font-size: 0.72rem; background: var(--primary-soft); color: var(--primary-ink); border-radius: 999px; padding: 1px 8px; margin-left: 6px; }
  .badge.s-open { background: #fde2e0; color: #b3261e; }
  .saved { display: flex; flex-direction: column; gap: 8px; margin: 10px 0 16px; max-width: 760px; }
  .srow { display: grid; grid-template-columns: 1fr 2fr auto; gap: 8px; align-items: start; }
  .link { background: none; border: 0; color: var(--primary-ink); cursor: pointer; padding: 0; font: inherit; }
</style>
