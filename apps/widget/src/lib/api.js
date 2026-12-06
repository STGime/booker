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
  async function req(method, url, body) {
    const res = await fetchImpl(url, {
      method,
      headers: body ? { 'Content-Type': 'application/json' } : {},
      body: body ? JSON.stringify(body) : undefined,
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new ApiError(res.status, data);
    return data;
  }
  const qs = (p) => new URLSearchParams(Object.entries(p).map(([k, x]) => [k, String(x)])).toString();
  return {
    venue: () => req('GET', v),
    availability: (p) => req('GET', `${v}/availability?${qs(p)}`).then((d) => d.slots),
    suggest: (p, start) => req('GET', `${v}/suggest?${qs({ ...p, start })}`).then((d) => d.slots),
    book: (body) => req('POST', `${v}/bookings`, body),
    quote: (body) => req('POST', `${v}/quote`, body),
    pay: (id, token) => req('POST', `${root}/v1/bookings/${encodeURIComponent(id)}/pay?${qs({ token })}`),
  };
}
