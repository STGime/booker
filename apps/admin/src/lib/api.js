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
    attachments: (id) => req('GET', `${a}/bookings/${encodeURIComponent(id)}/attachments`).then((d) => d.attachments),
    attach: async (id, file) => {
      const fd = new FormData();
      fd.append('file', file, file.name);
      const res = await fetchImpl(`${a}/bookings/${encodeURIComponent(id)}/attachments`, { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: fd });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new ApiError(res.status, data);
      return data;
    },
    // the file as a Blob (downloads need the admin token, so no plain link)
    attachmentFile: async (id, att) => {
      const res = await fetchImpl(`${a}/bookings/${encodeURIComponent(id)}/attachments/${encodeURIComponent(att)}`, { headers: { Authorization: `Bearer ${token}` } });
      if (!res.ok) throw new ApiError(res.status, await res.json().catch(() => ({})));
      return res.blob();
    },
    removeAttachment: (id, att) => req('DELETE', `${a}/bookings/${encodeURIComponent(id)}/attachments/${encodeURIComponent(att)}`),
    backups: () => req('GET', `${v}/backups`),
    backupNow: () => req('POST', `${v}/backups`),
    backupFile: async (name) => {
      const res = await fetchImpl(`${v}/backups/${encodeURIComponent(name)}`, { headers: { Authorization: `Bearer ${token}` } });
      if (!res.ok) throw new ApiError(res.status, await res.json().catch(() => ({})));
      return res.blob();
    },
    deleteBackup: (name) => req('DELETE', `${v}/backups/${encodeURIComponent(name)}`),
    restoreBackup: (name) => req('POST', `${v}/backups/${encodeURIComponent(name)}/restore`),
    restoreFile: async (file) => {
      const fd = new FormData();
      fd.append('file', file, file.name);
      const res = await fetchImpl(`${v}/restore`, { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: fd });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new ApiError(res.status, data);
      return data;
    },
    restore: (id) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/restore`),
    guests: (q = '') => req('GET', `${v}/guests?q=${encodeURIComponent(q)}`).then((d) => d.guests),
    guest: (key) => req('GET', `${v}/guests/${encodeURIComponent(key)}`),
    guestNote: (key, note) => req('PUT', `${v}/guests/${encodeURIComponent(key)}/note`, { note }),
    guestExport: (key) => req('GET', `${v}/guests/${encodeURIComponent(key)}/export`),
    forgetGuest: (key) => req('DELETE', `${v}/guests/${encodeURIComponent(key)}`),
  };
}
