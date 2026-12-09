import { describe, it, expect } from 'vitest';
import { createSession, authCode } from '../src/lib/session.js';
import { adminClient } from '../src/lib/api.js';

const mem = () => {
  const m = new Map();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v), removeItem: (k) => m.delete(k) };
};
const jwt = (exp) => `h.${btoa(JSON.stringify({ exp })).replace(/=/g, '')}.s`;
const json = (status, body) => ({ status, ok: status < 300, json: async () => body });

function fakeEurobase(log, { refreshOK = true } = {}) {
  let n = 0;
  return async (url, init = {}) => {
    log.push(`${init.method || 'GET'} ${url}`);
    if (url.endsWith('/v1/auth/config')) return json(200, { enabled: true, url: 'https://p.eb', publicKey: 'eb_pk_1' });
    const body = init.body ? JSON.parse(init.body) : {};
    if (init.headers?.apikey !== 'eb_pk_1' && url.startsWith('https://p.eb')) return json(401, {});
    if (url.endsWith('/signin')) return body.password === 'right' ? json(200, { access_token: jwt(Date.now() / 1000 + 3600), refresh_token: 'r1' }) : json(401, { error: 'invalid credentials' });
    if (url.endsWith('/signup')) return json(200, { confirmation_required: true });
    if (url.endsWith('/refresh')) return refreshOK ? json(200, { access_token: jwt(Date.now() / 1000 + 3600) + (++n), refresh_token: 'r2' }) : json(401, {});
    return json(200, {});
  };
}

describe('session', () => {
  it('signs in, keeps the session, refreshes before expiry, signs out', async () => {
    const log = [];
    const storage = mem();
    const s = createSession({ apiUrl: 'http://api', storage, fetchImpl: fakeEurobase(log) });
    await expect(s.signIn('a@x.test', 'wrong')).rejects.toThrow();
    await s.signIn('a@x.test', 'right');
    const t1 = await s.token();
    expect(t1).toMatch(/^h\./);
    expect(log.filter((l) => l.includes('/refresh'))).toHaveLength(0);
    // a token that runs out within 5 minutes is refreshed (once, also when asked twice at once)
    storage.setItem('admin.session', JSON.stringify({ access: jwt(Date.now() / 1000 + 60), refresh: 'r1' }));
    const [a, b] = await Promise.all([s.token(), s.token()]);
    expect(a).toBe(b);
    expect(log.filter((l) => l.includes('/refresh'))).toHaveLength(1);
    expect(s.current().refresh).toBe('r2');
    s.signOut();
    expect(s.current()).toBeNull();
    expect(await s.token()).toBe('');
  });

  it('drops a session whose refresh is refused', async () => {
    const storage = mem();
    const s = createSession({ apiUrl: 'http://api', storage, fetchImpl: fakeEurobase([], { refreshOK: false }) });
    storage.setItem('admin.session', JSON.stringify({ access: jwt(1), refresh: 'old' }));
    expect(await s.token()).toBe('');
    expect(s.current()).toBeNull();
  });

  it('reports when the email must be confirmed first', async () => {
    const s = createSession({ apiUrl: 'http://api', storage: mem(), fetchImpl: fakeEurobase([]) });
    expect(await s.signUp('a@x.test', 'pw123456', 'de')).toBe(true);
    expect(s.current()).toBeNull();
  });

  it('dev token works as a session', async () => {
    const s = createSession({ apiUrl: 'http://api', storage: mem(), fetchImpl: fakeEurobase([]) });
    s.useDevToken('dev');
    expect(await s.token()).toBe('dev');
  });
});

describe('admin client', () => {
  it('retries once with a refreshed token after a 401', async () => {
    const seen = [];
    const fetchImpl = async (url, init) => {
      seen.push(init.headers.Authorization);
      return init.headers.Authorization === 'Bearer fresh' ? json(200, { ok: 1 }) : json(401, { error: 'unauthorized' });
    };
    const c = adminClient('http://api', 'v1', async (force) => (force ? 'fresh' : 'stale'), fetchImpl);
    expect(await c.me()).toEqual({ ok: 1 });
    expect(seen).toEqual(['Bearer stale', 'Bearer fresh']);
  });
});

describe('session across tabs', () => {
  it("a refused refresh doesn't drop a session another tab already renewed", async () => {
    const storage = mem();
    let call = 0;
    const fetchImpl = async (url) => {
      if (url.endsWith('/v1/auth/config')) return json(200, { enabled: true, url: 'https://p.eb', publicKey: 'eb_pk_1' });
      // while this tab refreshes with the old token, the other tab stores a new session
      call++;
      storage.setItem('admin.session', JSON.stringify({ access: jwt(Date.now() / 1000 + 3600), refresh: 'renewed' }));
      return json(401, {});
    };
    const s = createSession({ apiUrl: 'http://api', storage, tab: mem(), fetchImpl });
    storage.setItem('admin.session', JSON.stringify({ access: jwt(1), refresh: 'old' }));
    await s.token();
    expect(call).toBe(1);
    expect(s.current().refresh).toBe('renewed');
  });

  it('keeps the dev token in the tab only', async () => {
    const storage = mem();
    const tab = mem();
    const s = createSession({ apiUrl: 'http://api', storage, tab, fetchImpl: fakeEurobase([]) });
    s.useDevToken('dev');
    expect(storage.getItem('admin.session')).toBeNull();
    expect(await s.token()).toBe('dev');
  });
});

describe('email links', () => {
  it('sign-up and reset links come back to /verify and /reset', async () => {
    const bodies = [];
    const fetchImpl = async (url, init = {}) => {
      if (url.endsWith('/v1/auth/config')) return json(200, { enabled: true, url: 'https://p.eb', publicKey: 'eb_pk_1' });
      bodies.push(JSON.parse(init.body));
      return json(200, { confirmation_required: true });
    };
    globalThis.location = new URL('https://staging.example/some/page?x=1#h');
    const s = createSession({ apiUrl: 'http://api', storage: mem(), tab: mem(), fetchImpl });
    await s.signUp('a@x.test', 'pw123456', 'de');
    await s.forgot('a@x.test', 'de');
    expect(bodies.map((b) => b.email_redirect_to)).toEqual(['https://staging.example/verify', 'https://staging.example/reset']);
    delete globalThis.location;
  });
});

describe('auth errors', () => {
  it("maps Eurobase's sentences to our codes", () => {
    expect(authCode(400, { error: 'email already registered' })).toBe('email_exists');
    expect(authCode(403, { error: 'email_not_confirmed' })).toBe('email_not_confirmed');
    expect(authCode(400, { error: 'password must be at least 8 characters' })).toBe('weak_password');
    expect(authCode(401, { error: 'invalid credentials' })).toBe('failed');
    expect(authCode(429, {})).toBe('rate_limited');
    expect(authCode(500, {})).toBe('failed');
  });
});

describe('email confirmation', () => {
  it('reports whether confirming also signed in', async () => {
    const fetchImpl = async (url) => url.endsWith('/v1/auth/config')
      ? json(200, { enabled: true, url: 'https://p.eb', publicKey: 'eb_pk_1' })
      : json(200, { message: 'email verified' });
    const s = createSession({ apiUrl: 'http://api', storage: mem(), tab: mem(), fetchImpl });
    expect(await s.verify('tok')).toBe(false);
    expect(s.current()).toBeNull();
  });

  describe('demo access', () => {
    // the API's demo sign-in next to Eurobase
    const withDemo = (log, { demoPw = 'comet-482193', now = () => Date.now() } = {}) => {
      const eb = fakeEurobase(log);
      return async (url, init = {}) => {
        if (url === 'http://api/v1/demo/login') {
          log.push(`POST ${url}`);
          const b = JSON.parse(init.body);
          return b.password === demoPw && b.email === 'demo@x.test'
            ? json(200, { token: 'dm1.abc.sig', venue: 'sbx-1', expiresAt: new Date(now() + 8 * 3600e3).toISOString() })
            : json(401, { error: 'unauthorized' });
        }
        if (url === 'http://api/v1/demo/logout') { log.push(`POST ${url} ${init.headers?.Authorization}`); return json(204, {}); }
        return eb(url, init);
      };
    };

    it('signs in with a demo password in this tab only, and signs out on the server', async () => {
      const log = [];
      const storage = mem(), tab = mem();
      const s = createSession({ apiUrl: 'http://api', storage, tab, fetchImpl: withDemo(log) });
      await s.signIn('demo@x.test', 'comet-482193');
      expect(log.filter((l) => l.includes('/auth/signin'))).toHaveLength(0);
      expect(s.current()).toMatchObject({ demo: 'dm1.abc.sig' });
      expect(storage.getItem('admin.session')).toBeNull(); // not in other tabs
      expect(await s.token()).toBe('dm1.abc.sig');
      s.signOut();
      await Promise.resolve();
      expect(log.at(-1)).toBe('POST http://api/v1/demo/logout Bearer dm1.abc.sig');
      expect(s.current()).toBeNull();
    });

    it('only tries passwords that look like demo passwords, and falls back to accounts', async () => {
      const log = [];
      const s = createSession({ apiUrl: 'http://api', storage: mem(), tab: mem(), fetchImpl: withDemo(log) });
      await s.signIn('a@x.test', 'right');
      expect(log.some((l) => l.includes('/demo/login'))).toBe(false);
      // looks like one but isn't: the account sign-in decides
      await expect(s.signIn('a@x.test', 'comet-000000')).rejects.toThrow();
      expect(log.filter((l) => l.includes('/demo/login'))).toHaveLength(1);
      expect(log.at(-1)).toContain('/auth/signin');
    });

    it('ends when the demo session runs out', async () => {
      let t = Date.now();
      const tab = mem();
      const s = createSession({ apiUrl: 'http://api', storage: mem(), tab, now: () => t, fetchImpl: withDemo([], { now: () => t }) });
      await s.signIn('demo@x.test', ' comet-482193 ');
      t += 8 * 3600e3 + 1000;
      expect(await s.token()).toBe('');
      expect(s.current()).toBeNull();
    });
  });
});
