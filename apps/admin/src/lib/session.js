// Sign-in for the admin app: Eurobase Auth (email + password, email
// confirmation, password reset), with the session kept in this browser.
// The developer admin token is a session too ({ dev: '…' }), and so is a
// demo session from the waiting list ({ demo: 'dm1.…', exp }), which signs
// in with the password from the demo email.

const KEY = 'admin.session';
const DEV = 'admin.dev'; // the developer token stays in this tab only
const DEMO = 'admin.demo'; // so does a demo session: it ends with the tab

// demo passwords are a word and six digits ("comet-482193")
export const looksLikeDemoPassword = (pw) => /^[a-z]+-\d{6}$/.test(pw.trim());

function read(storage, tab) {
  try {
    const dev = tab?.getItem(DEV);
    if (dev) return { dev };
    const demo = JSON.parse(tab?.getItem(DEMO) || 'null');
    if (demo?.demo) return demo;
    return JSON.parse(storage.getItem(KEY) || 'null');
  } catch { return null; }
}
function write(storage, tab, s) {
  try {
    tab?.removeItem(DEV);
    tab?.removeItem(DEMO);
    if (s?.dev) { tab?.setItem(DEV, s.dev); return; } // the account session (other tabs) stays
    if (s?.demo) { tab?.setItem(DEMO, JSON.stringify(s)); return; }
    s ? storage.setItem(KEY, JSON.stringify(s)) : storage.removeItem(KEY);
  } catch {}
}

// Eurobase answers some errors with a code, others only with a sentence:
// both become one of our codes (auth_<code> in the translations).
const messages = [
  [/already (registered|exists)|email_exists|user_already_exists/i, 'email_exists'],
  [/not.?confirmed/i, 'email_not_confirmed'],
  [/password must be|weak_password|password.*(short|characters)/i, 'weak_password'],
  [/invalid.?(credentials|login|password)/i, 'failed'],
  [/(invalid|expired).?(token|link)|token.*(invalid|expired)/i, 'invalid_token'],
  [/rate|too many/i, 'rate_limited'],
];

export function authCode(status, body) {
  const raw = `${body?.code || ''} ${body?.error || ''} ${body?.message || ''}`;
  for (const [re, code] of messages) if (re.test(raw)) return code;
  if (status === 429) return 'rate_limited';
  return body?.code || 'failed';
}

export class AuthError extends Error {
  constructor(status, body) {
    super(body?.error || body?.message || `HTTP ${status}`);
    this.status = status;
    this.code = authCode(status, body);
  }
}

// seconds until the token's exp (0 if unreadable)
function expiresIn(jwt, now) {
  try {
    const p = JSON.parse(atob(jwt.split('.')[1].replace(/-/g, '+').replace(/_/g, '/')));
    return p.exp - now() / 1000;
  } catch { return 0; }
}

export function createSession({ apiUrl, storage = globalThis.localStorage, tab = globalThis.sessionStorage, fetchImpl = globalThis.fetch.bind(globalThis), now = Date.now } = {}) {
  let cfg = null;
  let refreshing = null;
  const api = apiUrl.replace(/\/$/, '');
  const listeners = new Set();
  const changed = () => listeners.forEach((f) => f(current()));
  const current = () => read(storage, tab);
  // older versions kept the developer token in localStorage: move it
  try {
    const old = JSON.parse(storage.getItem(KEY) || 'null');
    if (old?.dev) { storage.removeItem(KEY); tab?.setItem(DEV, old.dev); }
  } catch {}

  async function config() {
    if (cfg) return cfg;
    const res = await fetchImpl(`${apiUrl.replace(/\/$/, '')}/v1/auth/config`);
    cfg = res.ok ? await res.json() : { enabled: false };
    return cfg;
  }

  async function eb(path, body) {
    const c = await config();
    if (!c.enabled) throw new AuthError(503, { error: 'sign-in is not set up', code: 'auth_disabled' });
    const res = await fetchImpl(`${c.url.replace(/\/$/, '')}${path}`, {
      method: 'POST',
      headers: { apikey: c.publicKey, 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new AuthError(res.status, data);
    return data;
  }

  function keep(data) {
    if (!data?.access_token) return false;
    write(storage, tab, { access: data.access_token, refresh: data.refresh_token });
    changed();
    return true;
  }

  // the pages the emails link back to: /verify?token=… and /reset?token=…
  // (allowed redirect URLs in the Eurobase project's auth settings)
  const back = (a) => {
    const u = new URL(globalThis.location?.href || 'http://localhost/');
    u.pathname = `/${a}`;
    u.search = '';
    u.hash = '';
    return u.toString();
  };

  return {
    config,
    current,
    onChange(f) { listeners.add(f); return () => listeners.delete(f); },
    async signIn(email, password) {
      // a demo password: try the demo sign-in first (an account may still
      // have a password like it, so a refusal falls through)
      if (looksLikeDemoPassword(password)) {
        const res = await fetchImpl(`${api}/v1/demo/login`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ email, password: password.trim() }),
        }).catch(() => null);
        if (res?.ok) {
          const d = await res.json();
          write(storage, tab, { demo: d.token, venue: d.venue, exp: Date.parse(d.expiresAt) });
          changed();
          return;
        }
        if (res?.status === 429 || res?.status === 503) {
          const data = await res.json().catch(() => ({}));
          throw new AuthError(res.status, { ...data, code: res.status === 429 ? 'rate_limited' : 'demo_busy' });
        }
      }
      keep(await eb('/v1/auth/signin', { email, password }));
    },
    // true when the user must confirm the email first
    async signUp(email, password, locale) {
      const d = await eb('/v1/auth/signup', { email, password, email_redirect_to: back('verify'), locale });
      return !keep(d);
    },
    // true when the confirmation also signed in (Eurobase only confirms)
    async verify(token) { return keep(await eb('/v1/auth/verify-email', { token })); },
    async forgot(email, locale) { await eb('/v1/auth/forgot-password', { email, email_redirect_to: back('reset'), locale }); },
    async reset(token, password) { await eb('/v1/auth/reset-password', { token, password }); },
    useDevToken(token) { write(storage, tab, { dev: token }); changed(); },
    signOut() {
      const s = current();
      write(storage, tab, null);
      changed();
      // the demo copy goes with the session
      if (s?.demo) fetchImpl(`${api}/v1/demo/logout`, { method: 'POST', keepalive: true, headers: { Authorization: `Bearer ${s.demo}` } }).catch(() => {});
      if (s?.refresh) eb('/v1/auth/signout', { refresh_token: s.refresh }).catch(() => {});
    },
    // a valid access token, refreshed shortly before it expires
    async token(force = false) {
      const s = current();
      if (!s) return '';
      if (s.dev) return s.dev;
      if (s.demo) {
        if (s.exp > now()) return s.demo;
        write(storage, tab, null); // the demo session has run out
        changed();
        return '';
      }
      if (!force && expiresIn(s.access, now) > 300) return s.access;
      refreshing ||= eb('/v1/auth/refresh', { refresh_token: s.refresh })
        .then((d) => keep(d))
        .catch((e) => {
          // another tab may have refreshed (and rotated the token) meanwhile:
          // only a session that is still the refused one is dropped
          if ((e.status === 401 || e.status === 403 || e.status === 400) && current()?.refresh === s.refresh) {
            write(storage, tab, null);
            changed();
          }
        })
        .finally(() => { refreshing = null; });
      await refreshing;
      return current()?.access || current()?.dev || '';
    },
  };
}
