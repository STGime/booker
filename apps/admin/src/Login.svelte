<script>
  // Sign in, create an account, forgotten password, and the pages the
  // emails link back to (/verify?token=…, /reset?token=…).
  let { session, t, lang, apiUrl = $bindable(), onDone = () => {} } = $props();

  const params = new URLSearchParams(location.search);
  const linkToken = params.get('token') || '';
  // /verify?token=… and /reset?token=… (older links: ?a=verify|reset&token=…);
  // ?a=forgot opens "forgot password" (the website's log-in links here)
  const seg = location.pathname.replace(/\/+$/, '').split('/').pop();
  const action = seg === 'verify' || seg === 'reset' ? seg : params.get('a') || '';
  // ?a=signup&email=… (team invitations) opens "create account" with the address
  let mode = $state(action === 'reset' && linkToken ? 'reset' : action === 'forgot' ? 'forgot' : action === 'signup' ? 'signup' : 'signin'); // signin | signup | forgot | reset | sent
  let email = $state(action === 'signup' ? params.get('email') || '' : '');
  let password = $state('');
  let devToken = $state('');
  let msg = $state('');
  let err = $state('');
  let busy = $state(false);
  let enabled = $state(true);

  const clearLink = () => history.replaceState(null, '', import.meta.env.BASE_URL);
  if (linkToken && action === 'reset') clearLink(); // kept in memory, not in the address bar
  const errText = (e) => {
    const k = `auth_${e?.code}`;
    const x = t(k);
    return x !== k ? x : e?.status === 429 ? t('auth_rate_limited') : t('auth_failed');
  };

  async function run(fn) {
    busy = true;
    err = '';
    msg = '';
    try {
      await fn();
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }

  session.config().then((c) => (enabled = !!c.enabled)).catch(() => (enabled = false));

  // the email confirmation link signs in right away
  if (action === 'verify' && linkToken) {
    run(async () => {
      const signedIn = await session.verify(linkToken);
      clearLink();
      if (signedIn) onDone();
      else msg = t('emailConfirmed');
    }).then(() => { if (err) clearLink(); });
  }

  const submit = (e) => {
    e.preventDefault();
    if (mode === 'signin') run(async () => { await session.signIn(email.trim(), password); onDone(); });
    else if (mode === 'signup') run(async () => {
      if (password.length < 8) throw { code: 'weak_password' };
      const confirm = await session.signUp(email.trim(), password, lang);
      if (confirm) { mode = 'sent'; msg = t('checkEmailConfirm', { email: email.trim() }); } else onDone();
    });
    else if (mode === 'forgot') run(async () => { await session.forgot(email.trim(), lang); mode = 'sent'; msg = t('checkEmailReset', { email: email.trim() }); });
    else if (mode === 'reset') run(async () => {
      if (password.length < 8) throw { code: 'weak_password' };
      await session.reset(linkToken, password);
      clearLink();
      mode = 'signin';
      password = '';
      msg = t('passwordChanged');
    });
  };
</script>

<form class="login" onsubmit={submit}>
  <h2>{t(mode === 'signup' ? 'createAccount' : mode === 'forgot' ? 'forgotPassword' : mode === 'reset' ? 'newPassword' : mode === 'sent' ? 'checkEmail' : 'signIn')}</h2>
  {#if mode === 'sent'}
    <p role="status">{msg}</p>
    <button type="button" class="link" onclick={() => { mode = 'signin'; msg = ''; }}>{t('backToSignIn')}</button>
  {:else}
    {#if !enabled}<p class="hint">{t('authNotSetUp')}</p>{/if}
    {#if mode !== 'reset'}
      <label>{t('emailAddress')} <input type="email" autocomplete="username" required bind:value={email} disabled={!enabled} /></label>
    {/if}
    {#if mode !== 'forgot'}
      <label>{mode === 'reset' ? t('newPassword') : t('password')}
        <input type="password" autocomplete={mode === 'signin' ? 'current-password' : 'new-password'} required minlength={mode === 'signin' ? undefined : 8} bind:value={password} disabled={!enabled} />
      </label>
      {#if mode !== 'signin'}<p class="hint">{t('passwordHint')}</p>{/if}
    {/if}
    <button class="primary" disabled={busy || !enabled}>{t(mode === 'signup' ? 'createAccount' : mode === 'forgot' ? 'sendLink' : mode === 'reset' ? 'savePassword' : 'signIn')}</button>
    {#if err}<p class="error" role="alert">{err}</p>{/if}
    {#if msg}<p class="ok" role="status">{msg}</p>{/if}
    <div class="switch">
      {#if mode === 'signin'}
        <button type="button" class="link" onclick={() => (mode = 'signup')}>{t('noAccountYet')}</button>
        <button type="button" class="link" onclick={() => (mode = 'forgot')}>{t('forgotPassword')}</button>
      {:else}
        <button type="button" class="link" onclick={() => { mode = 'signin'; clearLink(); }}>{t('backToSignIn')}</button>
      {/if}
    </div>
  {/if}
  <details>
    <summary>{t('developer')}</summary>
    <label>{t('apiUrl')} <input bind:value={apiUrl} /></label>
    <label>{t('token')} <input type="password" bind:value={devToken} /></label>
    <button type="button" disabled={!devToken} onclick={() => { session.useDevToken(devToken); onDone(); }}>{t('useToken')}</button>
  </details>
</form>

<style>
  .login { max-width: 400px; margin: 64px auto 0; display: flex; flex-direction: column; gap: 10px; background: var(--card); border: 1px solid var(--line); padding: 26px 28px; border-radius: 14px; }
  .login h2 { margin: 0 0 4px; font-size: 1.1rem; }
  label { display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: var(--muted); }
  .switch { display: flex; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
  .link { background: none; border: 0; padding: 0; color: var(--primary-ink); cursor: pointer; font: inherit; font-size: 0.85rem; }
  .hint { color: var(--muted); font-size: 0.8rem; margin: 0; }
  .error { color: var(--bad); margin: 0; }
  .ok { color: #1b7a3a; margin: 0; }
  details { margin-top: 8px; font-size: 0.8rem; color: var(--muted); display: flex; flex-direction: column; gap: 8px; }
  details[open] { display: flex; }
  summary { cursor: pointer; }
</style>
