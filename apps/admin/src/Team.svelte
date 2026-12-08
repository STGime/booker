<script>
  // The venue's team: who may open it, with which access level (admins only).
  import { normRole } from './lib/config.js';
  let { client, t, me } = $props();

  let list = $state(null);
  let email = $state('');
  let role = $state('book');
  const roles = ['view', 'book', 'admin'];
  let busy = $state(false);
  let err = $state('');
  let msg = $state('');

  const errText = (e) => {
    const k = `err_${e?.code}`;
    return t(k) !== k ? t(k) : t('error');
  };

  async function load() {
    try {
      list = (await client.members()).members;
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
      await fn();
      msg = done;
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
    run(async () => { await client.addMember(email.trim(), role); email = ''; }, t('memberAdded'));
  };
</script>

<section class="card" aria-labelledby="team-h">
  <h2 id="team-h">{t('team')}</h2>
  <p class="hint">{t('teamHint')}</p>
  {#if list === null}
    <p class="hint">{t('loading')}</p>
  {:else}
    <table>
      <thead><tr><th>{t('emailAddress')}</th><th>{t('role')}</th><th></th></tr></thead>
      <tbody>
        {#each list as m (m.user_id)}
          <tr>
            <td>{m.email}{#if m.user_id === me}<span class="you"> ({t('you')})</span>{/if}</td>
            <td>
              <select aria-label={t('roleOf', { email: m.email })} value={normRole(m.role)} disabled={busy}
                onchange={(e) => run(() => client.setRole(m.user_id, e.currentTarget.value), t('roleChanged'))}>
                {#each roles as r}<option value={r}>{t(`role_${r}`)}</option>{/each}
              </select>
            </td>
            <td class="r">
              <button class="link danger" disabled={busy} aria-label={t('removeMemberNamed', { email: m.email })}
                onclick={() => confirm(t('confirmRemoveMember', { email: m.email })) && run(() => client.removeMember(m.user_id), t('memberRemoved'))}>{t('remove')}</button>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
  <form class="add" onsubmit={add}>
    <label>{t('emailAddress')} <input type="email" required bind:value={email} /></label>
    <label>{t('role')}
      <select bind:value={role}>{#each roles as r}<option value={r}>{t(`role_${r}`)}</option>{/each}</select>
    </label>
    <button class="primary" disabled={busy || !email.trim()}>{t('addMember')}</button>
  </form>
  <p class="hint">{t('roleHelp')}</p>
  {#if err}<p class="error" role="alert">{err}</p>{/if}
  {#if msg}<p class="ok" role="status">{msg}</p>{/if}
</section>

<style>
  .card { max-width: 640px; margin-top: 16px; display: flex; flex-direction: column; gap: 10px; background: #fff; padding: 20px; border-radius: 12px; }
  .card h2 { margin: 0; font-size: 1.1rem; }
  table { width: 100%; border-collapse: collapse; font-size: 0.9rem; }
  th { text-align: left; font-size: 0.75rem; color: #6b6878; padding: 4px 6px; border-bottom: 1px solid #e4e2ea; }
  td { padding: 4px 6px; border-bottom: 1px solid #f0eef4; }
  .r { text-align: right; }
  .you { color: #6b6878; }
  .add { display: flex; gap: 8px; align-items: flex-end; flex-wrap: wrap; }
  label { display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: #6b6878; }
  .link { background: none; border: 0; padding: 0; color: #3a26c9; cursor: pointer; font: inherit; }
  .danger { color: #c62828; }
  .hint { color: #6b6878; font-size: 0.85rem; margin: 0; }
  .error { color: #c62828; margin: 0; }
  .ok { color: #1b7a3a; margin: 0; }
</style>
