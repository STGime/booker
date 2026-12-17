<!-- Log in from the website: the same sign-in as the admin app (Eurobase
     Auth, session in this browser), then on to the app. -->
<script>
  import { createSession } from '../../../../admin/src/lib/session.js';

  let { open = $bindable(false), lang, c } = $props();
  let dialog = $state();
  let email = $state('');
  let password = $state('');
  let busy = $state(false);
  let error = $state('');
  const l = $derived(c.login);

  $effect(() => {
    if (!dialog) return;
    if (open && !dialog.open) {
      error = '';
      dialog.showModal();
      dialog.querySelector('#login-email')?.focus();
    } else if (!open && dialog.open) dialog.close();
  });

  // Coming back with the browser's back button (page restored from the cache):
  // don't show the sign-in again with the filled-in form.
  function restored(e) {
    if (!e.persisted) return;
    open = false;
    password = '';
    error = '';
    busy = false;
  }

  async function submit(e) {
    e.preventDefault();
    if (busy) return;
    busy = true;
    error = '';
    try {
      const session = createSession({ apiUrl: location.origin });
      await session.signIn(email.trim(), password);
      if (!session.current()) throw new Error('no session'); // e.g. the email is not confirmed yet
      location.href = '/app/';
    } catch (err) {
      error = l.errors[err?.code] || (err instanceof TypeError ? l.errors.network : l.errors.failed);
    } finally {
      busy = false;
    }
  }
</script>

<svelte:window onpageshow={restored} />

<dialog bind:this={dialog} onclose={() => (open = false)} aria-labelledby="login-title">
  <form onsubmit={submit}>
    <div class="head">
      <h2 id="login-title">{l.title}</h2>
      <button type="button" class="x" aria-label={l.close} onclick={() => (open = false)}>×</button>
    </div>
    <p class="muted">{l.lead}</p>
    <label for="login-email">{l.email}</label>
    <input id="login-email" type="email" autocomplete="username" required bind:value={email} />
    <label for="login-password">{l.password}</label>
    <input id="login-password" type="password" autocomplete="current-password" required bind:value={password} />
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <button class="btn primary" type="submit" disabled={busy}>{busy ? l.busy : l.submit}</button>
    <p class="small"><a href="/app/?a=forgot">{l.forgot}</a></p>
    <p class="small muted">{l.noAccount}</p>
  </form>
</dialog>

<style>
  dialog { border: 1px solid var(--ink); border-radius: 8px; padding: 0; width: min(420px, calc(100vw - 32px)); background: var(--paper); color: var(--ink); }
  dialog::backdrop { background: rgba(28, 27, 34, 0.45); }
  form { padding: 24px 28px 20px; display: flex; flex-direction: column; }
  .head { display: flex; align-items: center; justify-content: space-between; }
  .head h2 { margin: 0; font-size: 1.4rem; }
  .x { background: none; border: 0; font-size: 1.6rem; line-height: 1; cursor: pointer; color: var(--ink); padding: 4px 8px; }
  label { margin-top: 12px; }
  .btn { margin-top: 18px; justify-content: center; }
  .error { color: var(--bad); margin: 12px 0 0; }
  .small { margin: 12px 0 0; }
</style>
