<script>
  import { ask } from './lib/dialog.svelte.js';
  import ProNote from './ProNote.svelte';
  import { teamFull } from './lib/plan.js';
  import { locale } from './lib/lang.js';
  // The venue's team: who may open it, with which access level (admins
  // only). Someone without an account is invited by email and joins when
  // they first sign in.
  import { normRole } from './lib/config.js';
  let { client, t, me, lang = 'en', tz = 'Europe/Berlin', features = null } = $props();
  const full = $derived(list !== null && teamFull(features, list.length + invites.length));

  let list = $state(null);
  let invites = $state([]);
  let email = $state('');
  let role = $state('book');
  const roles = ['view', 'book', 'admin'];
  // A venue always keeps at least one admin: the only admin can be neither
  // removed nor demoted (the API refuses with last_owner as well).
  const admins = $derived((list || []).filter((m) => normRole(m.role) === 'admin').length);
  const soleAdmin = (m) => normRole(m.role) === 'admin' && admins <= 1;
  let busy = $state(false);
  let err = $state('');
  let msg = $state('');

  const errText = (e) => {
    const k = `err_${e?.code}`;
    return t(k) !== k ? t(k) : e?.message || t('error');
  };
  const day = (iso) => (iso ? new Intl.DateTimeFormat(locale(lang), { day: '2-digit', month: '2-digit', year: 'numeric', timeZone: tz }).format(new Date(iso)) : '–');

  async function load() {
    try {
      const r = await client.members();
      list = r.members;
      invites = r.invites || [];
    } catch (e) {
      err = errText(e);
    }
  }
  load();

  async function run(fn, done) {
    busy = true;
    err = '';
    msg = '';
    try {
      const m = await fn();
      msg = typeof done === 'function' ? done(m) : done;
      await load();
    } catch (e) {
      err = errText(e);
      await load();
    } finally {
      busy = false;
    }
  }

  const add = (e) => {
    e.preventDefault();
    const who = email.trim();
    run(async () => {
      const r = await client.addMember(who, role);
      email = '';
      return r;
    }, (r) => (r?.invite ? t(r.emailed ? 'inviteSent' : 'inviteSaved', { email: r.invite.email }) : t('memberAdded')));
  };
</script>

<div class="team">
  <section class="card" aria-labelledby="team-h">
    <header>
      <h2 id="team-h">{t('teamMembers')}</h2>
      <p class="hint">{t('teamHint')}</p>
    </header>
    {#if list === null}
      <p class="hint">{t('loading')}</p>
    {:else}
      <table>
        <thead><tr><th>{t('emailAddress')}</th><th>{t('role')}</th><th>{t('memberSince')}</th><th></th></tr></thead>
        <tbody>
          {#each list as m (m.user_id)}
            <tr>
              <td class="who">{m.email}{#if m.user_id === me}<span class="you">{t('you')}</span>{/if}</td>
              <td>
                <select aria-label={t('roleOf', { email: m.email })} value={normRole(m.role)} disabled={busy || soleAdmin(m)}
                  title={soleAdmin(m) ? t('err_last_owner') : undefined}
                  onchange={(e) => run(() => client.setRole(m.user_id, e.currentTarget.value), t('roleChanged'))}>
                  {#each roles as r}<option value={r}>{t(`role_${r}`)}</option>{/each}
                </select>
              </td>
              <td class="muted">{day(m.created_at)}</td>
              <td class="r">
                <button class="ghost danger" disabled={busy || soleAdmin(m)} title={soleAdmin(m) ? t('err_last_owner') : undefined} aria-label={t('removeMemberNamed', { email: m.email })}
                  onclick={async () => (await ask(t('confirmRemoveMember', { email: m.email }))) && run(() => client.removeMember(m.user_id), t('memberRemoved'))}>{t('remove')}</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
      {#if admins === 1}<p class="muted hint">{t('soleAdminHint')}</p>{/if}
    {/if}
    {#if err}<p class="error" role="alert">{err}</p>{/if}
    {#if msg}<p class="ok" role="status">{msg}</p>{/if}
  </section>

  <section class="card" aria-labelledby="invite-h">
    <header>
      <h2 id="invite-h">{t('inviteTitle')}</h2>
      <p class="hint">{t('inviteHint')}</p>
    </header>
    {#if full}<ProNote {t} text={features.tier === 'trial' ? t('teamLimitTrial') : t('teamLimit', { n: features.members })} />{/if}
    <form class="add" onsubmit={add}>
      <label class="grow">{t('emailAddress')} <input type="email" required autocomplete="off" placeholder="name@…" bind:value={email} /></label>
      <label>{t('role')}
        <select bind:value={role}>{#each roles as r}<option value={r}>{t(`role_${r}`)}</option>{/each}</select>
      </label>
      <button class="primary" disabled={full || busy || !email.trim()}>{t('addMember')}</button>
    </form>

    {#if invites.length}
      <h3>{t('invitesOpen')}</h3>
      <table>
        <thead><tr><th>{t('emailAddress')}</th><th>{t('role')}</th><th>{t('invitedBy')}</th><th>{t('validUntil')}</th><th></th></tr></thead>
        <tbody>
          {#each invites as i (i.id)}
            <tr>
              <td class="who">{i.email}</td>
              <td>{t(`role_${normRole(i.role)}`)}</td>
              <td class="muted">{i.invited_by || '–'}</td>
              <td class="muted">{day(i.expires_at)}</td>
              <td class="r">
                <button class="ghost" disabled={busy} title={t('inviteAgainHint')}
                  onclick={() => run(() => client.addMember(i.email, normRole(i.role)), (r) => t(r?.emailed ? 'inviteSent' : 'inviteSaved', { email: i.email }))}>{t('inviteAgain')}</button>
                <button class="ghost danger" disabled={busy}
                  onclick={() => run(() => client.withdrawInvite(i.id), t('inviteWithdrawn'))}>{t('withdrawInvite')}</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}

    <div class="roles">
      {#each roles as r}
        <div class="role" class:rec={r === 'book'}>
          <strong>{t(`role_${r}`)}{#if r === 'book'} <span class="tag">{t('roleMost')}</span>{/if}</strong>
          <p>{t(`roleDesc_${r}`)}</p>
        </div>
      {/each}
    </div>
  </section>
</div>

<style>
  .team { display: grid; gap: 20px; margin-top: 16px; }
  .card { background: var(--card); border: 1px solid var(--line); padding: 26px 30px; border-radius: 14px; display: flex; flex-direction: column; gap: 16px; }
  header { display: flex; flex-direction: column; gap: 4px; }
  h2 { margin: 0; font-size: 1.15rem; }
  h3 { margin: 8px 0 0; font-size: 0.95rem; }
  table { width: 100%; border-collapse: collapse; font-size: 0.95rem; }
  th { text-align: left; font-size: 0.75rem; font-weight: 600; color: var(--muted); padding: 8px 10px; border-bottom: 1px solid var(--line); text-transform: uppercase; letter-spacing: 0.03em; }
  td { padding: 12px 10px; border-bottom: 1px solid var(--line-soft); vertical-align: middle; }
  tbody tr:last-child td { border-bottom: 0; }
  td select { min-width: 160px; }
  .who { font-weight: 500; word-break: break-all; }
  .you { margin-left: 8px; font-size: 0.75rem; font-weight: 600; padding: 2px 8px; border-radius: 999px; background: var(--primary-soft); color: var(--primary-ink); }
  .r { text-align: right; white-space: nowrap; }
  .r button + button { margin-left: 6px; }
  .muted { color: var(--muted); font-size: 0.9rem; }
  .add { display: flex; gap: 12px; align-items: flex-end; flex-wrap: wrap; }
  .add .grow { flex: 1 1 320px; }
  .add select { min-width: 160px; }
  .add input, .add select, .add button { height: 44px; box-sizing: border-box; margin: 0; }
  label { display: flex; flex-direction: column; gap: 6px; font-size: 0.85rem; color: var(--muted); }
  .ghost { background: none; border: 1px solid var(--line); border-radius: 8px; padding: 6px 12px; cursor: pointer; font: inherit; font-size: 0.85rem; color: var(--ink); }
  .ghost:hover:not(:disabled) { border-color: var(--muted); }
  .danger { color: var(--bad); }
  .roles { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 12px; margin-top: 4px; }
  .role { border: 1px solid var(--line-soft); background: var(--paper); border-radius: 10px; padding: 12px 14px; }
  .role.rec { border-color: var(--primary-soft); background: color-mix(in srgb, var(--primary-soft) 45%, var(--paper)); }
  .role p { margin: 6px 0 0; font-size: 0.85rem; color: var(--muted); line-height: 1.45; }
  .tag { font-size: 0.7rem; font-weight: 600; padding: 1px 7px; border-radius: 999px; background: var(--primary-soft); color: var(--primary-ink); margin-left: 4px; }
  .hint { color: var(--muted); font-size: 0.9rem; margin: 0; }
  .error { color: var(--bad); margin: 0; }
  .ok { color: var(--ok); margin: 0; }
</style>
