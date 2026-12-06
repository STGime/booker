export class ApiError extends Error {
  constructor(status, body) {
    super(body?.message || `HTTP ${status}`);
    this.status = status;
    this.code = body?.error || 'error';
    this.details = body?.details || {};
  }
}

export function adminClient(base, venue, token, fetchImpl = globalThis.fetch.bind(globalThis)) {
  const root = base.replace(/\/$/, '');
  const a = `${root}/v1/admin`;
  const v = `${a}/venues/${encodeURIComponent(venue)}`;
  async function req(method, url, body) {
    const res = await fetchImpl(url, {
      method,
      headers: { Authorization: `Bearer ${token}`, ...(body ? { 'Content-Type': 'application/json' } : {}) },
      body: body ? JSON.stringify(body) : undefined,
    });
    if (res.status === 204) return null;
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new ApiError(res.status, data);
    return data;
  }
  return {
    config: () => req('GET', `${v}/config`),
    validate: (cfg) => req('POST', `${v}/config/validate`, cfg),
    saveConfig: (cfg, force = false) => req('PUT', `${v}/config${force ? '?force=1' : ''}`, cfg),
    day: (date) => req('GET', `${v}/day?date=${encodeURIComponent(date)}`),
    book: (body) => req('POST', `${v}/bookings`, body),
    block: (body) => req('POST', `${v}/blocks`, body),
    removeBlock: (id) => req('DELETE', `${v}/blocks/${encodeURIComponent(id)}`),
    cancel: (id, following = false) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/cancel${following ? '?scope=following' : ''}`),
    series: (body) => req('POST', `${v}/series`, body),
    change: (id, body, following = false) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/change${following ? '?scope=following' : ''}`, body),
    confirm: (id) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/confirm`),
    restore: (id) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/restore`),
    guests: (q = '') => req('GET', `${v}/guests?q=${encodeURIComponent(q)}`).then((d) => d.guests),
    guest: (key) => req('GET', `${v}/guests/${encodeURIComponent(key)}`),
    guestNote: (key, note) => req('PUT', `${v}/guests/${encodeURIComponent(key)}/note`, { note }),
    guestExport: (key) => req('GET', `${v}/guests/${encodeURIComponent(key)}/export`),
    forgetGuest: (key) => req('DELETE', `${v}/guests/${encodeURIComponent(key)}`),
  };
}
