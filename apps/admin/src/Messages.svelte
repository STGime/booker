<script>
  // Messages (venue admins): conversations with the platform team and its
  // announcements; start one (Contact support), read, answer. onUnread
  // gets the number of threads with something unread.
  import brand from '../../../packages/brand/brand.json';
  import { fmtWhen } from './lib/inbox.js';

  let { client, t, lang, tz = 'Europe/Berlin', errText = (e) => e.message, onUnread = () => {}, compact = false } = $props();

  let list = $state(null);
  let open = $state(null); // { thread, messages }
  let err = $state('');
  let busy = $state(false);
  let writing = $state(false);
  let subject = $state('');
  let body = $state('');
  let reply = $state('');

  async function load() {
    try {
      const r = await client.messages();
      list = r.threads;
      onUnread(r.unread);
    } catch (e) {
      err = errText(e);
    }
  }
  load();

  async function show(id) {
    err = '';
    try {
      open = await client.message(id);
      reply = '';
      load();
    } catch (e) {
      err = errText(e);
    }
  }
  async function start(e) {
    e.preventDefault();
    busy = true;
    err = '';
    try {
      open = await client.startMessage(subject, body);
      subject = body = '';
      writing = false;
      load();
    } catch (x) {
      err = errText(x);
    } finally {
      busy = false;
    }
  }
  async function send(e) {
    e.preventDefault();
    busy = true;
    err = '';
    try {
      open = await client.replyMessage(open.thread.id, reply);
      reply = '';
      load();
    } catch (x) {
      err = errText(x);
    } finally {
      busy = false;
    }
  }
  const when = (iso) => fmtWhen(iso, lang, tz);
  const threadState = (th) => (th.announcement ? t('msgAnnouncement') : th.status === 'closed' ? t('msgClosed') : th.last_from === 'platform' ? t('msgAnswered') : t('msgSent'));
</script>

<section class="msgs" class:compact aria-labelledby="msgs-h">
  <div class="head">
    <h3 id="msgs-h">{compact ? t('msgContactUs') : t('msgTitle')}</h3>
    {#if !writing}<button class="primary" onclick={() => { writing = true; open = null; }}>{t('msgNew')}</button>{/if}
  </div>
  <p class="muted">{t('msgLead', { brand: brand.name })}</p>
  {#if err}<p class="error" role="alert">{err}</p>{/if}

  {#if writing}
    <form class="compose" onsubmit={start}>
      <label>{t('msgSubject')} <input bind:value={subject} maxlength="200" required /></label>
      <label>{t('msgBody')} <textarea bind:value={body} rows="6" maxlength="5000" required></textarea></label>
      <div class="row">
        <button class="primary" disabled={busy || !subject.trim() || !body.trim()}>{t('msgSend')}</button>
        <button type="button" onclick={() => (writing = false)}>{t('cancel')}</button>
      </div>
    </form>
  {:else if open}
    <div class="thread">
      <button class="link" onclick={() => (open = null)}>← {t('msgBack')}</button>
      <h4>{open.thread.subject}{#if open.thread.announcement} <span class="badge">{t('msgAnnouncement')}</span>{/if}</h4>
      <ol class="bubbles">
        {#each open.messages as m (m.id)}
          <li class:ours={m.from_side === 'venue'}>
            <p class="meta">{m.from_side === 'platform' ? t('msgFromTeam', { brand: brand.name }) : m.author} · {when(m.created_at)}</p>
            <p class="text">{m.body}</p>
          </li>
        {/each}
      </ol>
      {#if !open.thread.announcement}
        <form onsubmit={send}>
          <label>{t('msgReply')} <textarea bind:value={reply} rows="4" maxlength="5000"></textarea></label>
          <button class="primary" disabled={busy || !reply.trim()}>{t('msgSend')}</button>
        </form>
      {/if}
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
            <span class="subj">{#if th.unread}<span class="dot" aria-label={t('msgUnread')}></span>{/if}{th.subject}</span>
            <span class="muted">{threadState(th)} · {when(th.updated_at)}</span>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .msgs { max-width: 760px; }
  .head { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
  .list { list-style: none; margin: 8px 0 0; padding: 0; }
  .list li { border-top: 1px solid var(--line-soft, #eee); }
  .item { display: flex; justify-content: space-between; gap: 12px; width: 100%; text-align: left; background: none; border: 0; padding: 10px 2px; cursor: pointer; font: inherit; flex-wrap: wrap; }
  .unread .subj { font-weight: 600; }
  .dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: var(--primary); margin-right: 8px; vertical-align: middle; }
  .compose, .thread form { display: flex; flex-direction: column; gap: 10px; margin-top: 10px; }
  .compose label, .thread label { display: flex; flex-direction: column; gap: 4px; }
  .row { display: flex; gap: 8px; }
  .bubbles { list-style: none; padding: 0; margin: 10px 0; display: flex; flex-direction: column; gap: 10px; }
  .bubbles li { background: var(--paper-2, #f4f2ee); border-radius: 12px; padding: 10px 14px; max-width: 90%; }
  .bubbles li.ours { align-self: flex-end; background: var(--primary-soft, #ece8ff); }
  .meta { margin: 0 0 4px; font-size: 0.8rem; color: var(--muted); }
  .text { margin: 0; white-space: pre-wrap; }
  .badge { font-size: 0.72rem; background: var(--primary-soft); color: var(--primary-ink); border-radius: 999px; padding: 1px 8px; }
  .link { background: none; border: 0; color: var(--primary-ink); cursor: pointer; padding: 0; font: inherit; }
</style>
