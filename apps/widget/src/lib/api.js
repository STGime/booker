export class ApiError extends Error {
  constructor(status, body) {
    super(body?.message || `HTTP ${status}`);
    this.status = status;
    this.code = body?.error || 'error';
    this.details = body?.details || {};
  }
}

export function client(base, venue, fetchImpl = globalThis.fetch.bind(globalThis)) {
  const root = base.replace(/\/$/, '');
  const v = `${root}/v1/venues/${encodeURIComponent(venue)}`;
  async function req(method, url, body, token) {
    const headers = body ? { 'Content-Type': 'application/json' } : {};
    if (token) headers['X-Manage-Token'] = token; // never in the URL
    const res = await fetchImpl(url, {
      method,
      headers,
      body: body ? JSON.stringify(body) : undefined,
      referrerPolicy: 'no-referrer',
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new ApiError(res.status, data);
    return data;
  }
  const qs = (p) => new URLSearchParams(Object.entries(p).map(([k, x]) => [k, String(x)])).toString();
  return {
    venue: () => req('GET', v),
    availability: (p, token) => req('GET', `${v}/availability?${qs(p)}`, undefined, token).then((d) => d.slots),
    suggest: (p, start) => req('GET', `${v}/suggest?${qs({ ...p, start })}`).then((d) => d.slots),
    book: (body) => req('POST', `${v}/bookings`, body),
    quote: (body) => req('POST', `${v}/quote`, body),
    challenge: () => req('GET', `${v}/challenge`),
    findChallenge: () => req('GET', `${v}/challenge?for=find`),
    findBooking: (email, proof) => req('POST', `${v}/find-booking`, { email, proof }),
    ask: (text, lang, offers, proof) => req('POST', `${v}/ask`, { text, lang, offers, proof }),
    booking: (id, token) => req('GET', `${root}/v1/bookings/${encodeURIComponent(id)}`, undefined, token),
    change: (id, token, body) => req('PATCH', `${root}/v1/bookings/${encodeURIComponent(id)}`, body, token),
    cancel: (id, token) => req('POST', `${root}/v1/bookings/${encodeURIComponent(id)}/cancel`, undefined, token),
    pay: (id, token, body) => req('POST', `${root}/v1/bookings/${encodeURIComponent(id)}/pay`, body, token),
    transfer: (id, token) => req('POST', `${root}/v1/bookings/${encodeURIComponent(id)}/transfer`, undefined, token),
  };
}

// The address of a venue picture (logo, offer photo), or '' when the id
// isn't one (ids come from the venue's settings: never a path or a URL).
export function pictureUrl(base, venue, id) {
  if (!/^[0-9a-f]{20}\.(jpg|png)$/.test(id || '')) return '';
  return `${String(base).replace(/\/$/, '')}/v1/venues/${encodeURIComponent(venue)}/pictures/${id}`;
}
