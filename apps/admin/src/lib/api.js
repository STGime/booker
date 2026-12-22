export class ApiError extends Error {
  constructor(status, body) {
    super(body?.message || `HTTP ${status}`);
    this.status = status;
    this.code = body?.error || 'error';
    this.details = body?.details || {};
  }
}

// token: a string, or an async function returning one (called again with
// true after a 401, to refresh it once).
export function adminClient(base, venue, token, fetchImpl = globalThis.fetch.bind(globalThis)) {
  const root = base.replace(/\/$/, '');
  const a = `${root}/v1/admin`;
  const v = `${a}/venues/${encodeURIComponent(venue)}`;
  const tok = (force) => (typeof token === 'function' ? token(force) : token);
  // fetch with the sign-in; one retry with a refreshed token after a 401
  async function authed(url, init = {}) {
    const go = async (force) => fetchImpl(url, { ...init, headers: { ...(init.headers || {}), Authorization: `Bearer ${await tok(force)}` } });
    let res = await go(false);
    if (res.status === 401 && typeof token === 'function') res = await go(true);
    return res;
  }
  async function req(method, url, body) {
    const res = await authed(url, {
      method,
      headers: body ? { 'Content-Type': 'application/json' } : {},
      body: body ? JSON.stringify(body) : undefined,
    });
    if (res.status === 204) return null;
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new ApiError(res.status, data);
    return data;
  }
  // staff actions email the guest unless notify is false
  const qs = (o) => {
    const q = new URLSearchParams();
    for (const [k, val] of Object.entries(o)) if (val != null && val !== '') q.set(k, val);
    const x = q.toString();
    return x ? `?${x}` : '';
  };
  const mail = (notify) => (notify === false ? '0' : null);
  return {
    base: root,
    me: () => req('GET', `${root}/v1/me`),
    createVenue: (body) => req('POST', `${root}/v1/me/venues`, body),
    members: () => req('GET', `${v}/members`),
    webhooks: () => req('GET', `${v}/webhooks`),
    createWebhook: (w) => req('POST', `${v}/webhooks`, w),
    updateWebhook: (id, w) => req('PATCH', `${v}/webhooks/${encodeURIComponent(id)}`, w),
    deleteWebhook: (id) => req('DELETE', `${v}/webhooks/${encodeURIComponent(id)}`),
    rotateWebhook: (id) => req('POST', `${v}/webhooks/${encodeURIComponent(id)}/secret`),
    testWebhook: (id) => req('POST', `${v}/webhooks/${encodeURIComponent(id)}/test`),
    webhookDeliveries: (id) => req('GET', `${v}/webhooks/${encodeURIComponent(id)}/deliveries`).then((d) => d.deliveries),
    apiKeys: () => req('GET', `${v}/api-keys`).then((d) => d.keys),
    createApiKey: (name, scope) => req('POST', `${v}/api-keys`, { name, scope }),
    revokeApiKey: (id) => req('DELETE', `${v}/api-keys/${encodeURIComponent(id)}`),
    addMember: (email, role) => req('POST', `${v}/members`, { email, role }),
    withdrawInvite: (id) => req('DELETE', `${v}/invites/${encodeURIComponent(id)}`),
    setRole: (user, role) => req('PATCH', `${v}/members/${encodeURIComponent(user)}`, { role }),
    removeMember: (user) => req('DELETE', `${v}/members/${encodeURIComponent(user)}`),
    config: () => req('GET', `${v}/config`),
    validate: (cfg) => req('POST', `${v}/config/validate`, cfg),
    saveConfig: (cfg, force = false) => req('PUT', `${v}/config${force ? '?force=1' : ''}`, cfg),
    day: (date) => req('GET', `${v}/day?date=${encodeURIComponent(date)}`),
    // bookings with a reference from the emails ("E6EAE1E4"), any date and status
    byReference: (ref) => req('GET', `${v}/bookings?ref=${encodeURIComponent(ref)}`).then((p) => p.bookings),
    check: (q) => req('GET', `${v}/check?${new URLSearchParams(q)}`),
    load: (from, to) => req('GET', `${v}/load?from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}`),
    book: (body, notify) => req('POST', `${v}/bookings${qs({ notify: mail(notify) })}`, body),
    block: (body) => req('POST', `${v}/blocks`, body),
    removeBlock: (id) => req('DELETE', `${v}/blocks/${encodeURIComponent(id)}`),
    addSlotDiscount: (d) => req('POST', `${v}/slot-discounts`, d),
    removeSlotDiscount: (id) => req('DELETE', `${v}/slot-discounts/${encodeURIComponent(id)}`),
    cancel: (id, following = false, notify) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/cancel${qs({ scope: following ? 'following' : null, notify: mail(notify) })}`),
    series: (body, notify) => req('POST', `${v}/series${qs({ notify: mail(notify) })}`, body),
    change: (id, body, following = false, notify) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/change${qs({ scope: following ? 'following' : null, notify: mail(notify) })}`, body),
    confirm: (id, notify) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/confirm${qs({ notify: mail(notify) })}`),
    transferReceived: (id, notify) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/transfer-received${qs({ notify: mail(notify) })}`),
    decline: (id, notify) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/decline${qs({ notify: mail(notify) })}`),
    stage: (id, stage) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/stage`, { stage }),
    emails: (id) => req('GET', `${a}/bookings/${encodeURIComponent(id)}/emails`),
    pushKey: () => req('GET', `${root}/v1/push/key`),
    pushSubscribe: (sub) => req('POST', `${v}/push`, sub),
    pushUnsubscribe: (endpoint) => req('DELETE', `${v}/push`, { endpoint }),
    history: (id) => req('GET', `${a}/bookings/${encodeURIComponent(id)}/history`).then((d) => d.history || []),
    resendEmail: (id, kind) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/emails`, { kind }),
    emailDefaults: () => req('GET', `${v}/emails/defaults`),
    platformVenues: () => req('GET', `${root}/v1/platform/venues`).then((d) => d.venues),
    platformOverview: () => req('GET', `${root}/v1/platform/overview`),
    // superusers open a venue they don't belong to with a reason (logged)
    grantAccess: (venue, reason) => req('POST', `${root}/v1/platform/venues/${encodeURIComponent(venue)}/access`, { reason }),
    accessLog: () => req('GET', `${v}/access-log`).then((d) => d.entries || []),
    // the inbox: the venue's side (admins) and the platform's (superusers)
    messages: () => req('GET', `${v}/messages`),
    message: (id) => req('GET', `${v}/messages/${encodeURIComponent(id)}`),
    startMessage: (subject, body) => req('POST', `${v}/messages`, { subject, body }),
    replyMessage: (id, body) => req('POST', `${v}/messages/${encodeURIComponent(id)}`, { body }),
    inbox: (status = '') => req('GET', `${root}/v1/platform/inbox${qs({ status: status || null })}`),
    inboxThread: (id) => req('GET', `${root}/v1/platform/inbox/${encodeURIComponent(id)}`),
    inboxStart: (body) => req('POST', `${root}/v1/platform/inbox`, body),
    inboxReply: (id, body, internal = false) => req('POST', `${root}/v1/platform/inbox/${encodeURIComponent(id)}`, { body, internal }),
    inboxStatus: (id, status) => req('PUT', `${root}/v1/platform/inbox/${encodeURIComponent(id)}`, { status }),
    savedReplies: () => req('GET', `${root}/v1/platform/saved-replies`).then((d) => d.replies),
    putSavedReplies: (replies) => req('PUT', `${root}/v1/platform/saved-replies`, { replies }).then((d) => d.replies),
    platformSnooze: (key, days) => req('POST', `${root}/v1/platform/attention/snooze`, { key, days }),
    setPlan: (venue, plan, trialEndDate) => req('PUT', `${root}/v1/platform/venues/${encodeURIComponent(venue)}/plan`, { plan, trialEndDate }),
    removeWaitlist: (id) => req('DELETE', `${root}/v1/platform/waitlist/${encodeURIComponent(id)}`),
    // "Ask us!" while trying the app, and the questions for superusers
    demoQuestion: (message, page, lang) => req('POST', `${root}/v1/demo/question`, { message, page, lang }),
    platformQuestions: () => req('GET', `${root}/v1/platform/questions`).then((d) => d.questions),
    answerQuestion: (id) => req('POST', `${root}/v1/platform/questions/${encodeURIComponent(id)}/answered`),
    deleteQuestion: (id) => req('DELETE', `${root}/v1/platform/questions/${encodeURIComponent(id)}`),
    platformWaitlist: () => req('GET', `${root}/v1/platform/waitlist`).then((d) => d.entries),
    platformUsers: (q = '', page = 1) => req('GET', `${root}/v1/platform/users${qs({ q, page })}`),
    suspendUser: (id, suspended) => req('POST', `${root}/v1/platform/users/${encodeURIComponent(id)}/suspend`, { suspended }),
    platformMessage: (body) => req('POST', `${root}/v1/platform/messages`, body),
    platformEmails: () => req('GET', `${root}/v1/platform/emails`),
    savePlatformEmails: (templates) => req('PUT', `${root}/v1/platform/emails`, { templates }),
    platformPreview: (draft) => req('POST', `${root}/v1/platform/emails/preview`, draft),
    platformTest: (draft) => req('POST', `${root}/v1/platform/emails/test`, draft),
    emailPreview: (draft) => req('POST', `${v}/emails/preview`, draft),
    // a logo or banner for the venue's emails: the image itself as the body
    uploadEmailImage: async (file, use = '') => {
      const res = await authed(`${v}/email-image${use ? `?for=${encodeURIComponent(use)}` : ''}`, { method: 'PUT', headers: { 'Content-Type': file.type || 'application/octet-stream' }, body: file });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new ApiError(res.status, data);
      return data;
    },
    emailImageURL: (name) => `${root}/v1/venues/${encodeURIComponent(venue)}/email-image/${encodeURIComponent(name)}`,
    emailTest: (draft) => req('POST', `${v}/emails/test`, draft),
    // a logo or offer photo for the widget; answers { id }
    uploadPicture: async (file) => {
      const fd = new FormData();
      fd.append('file', file, file.name);
      const res = await authed(`${v}/pictures`, { method: 'POST', body: fd });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new ApiError(res.status, data);
      return data;
    },
    pictureURL: (id) => `${root}/v1/venues/${encodeURIComponent(venue)}/pictures/${encodeURIComponent(id)}`,
    attachments: (id) => req('GET', `${a}/bookings/${encodeURIComponent(id)}/attachments`).then((d) => d.attachments),
    attach: async (id, file) => {
      const fd = new FormData();
      fd.append('file', file, file.name);
      const res = await authed(`${a}/bookings/${encodeURIComponent(id)}/attachments`, { method: 'POST', body: fd });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new ApiError(res.status, data);
      return data;
    },
    // the file as a Blob (downloads need the admin token, so no plain link)
    attachmentFile: async (id, att) => {
      const res = await authed(`${a}/bookings/${encodeURIComponent(id)}/attachments/${encodeURIComponent(att)}`);
      if (!res.ok) throw new ApiError(res.status, await res.json().catch(() => ({})));
      return res.blob();
    },
    removeAttachment: (id, att) => req('DELETE', `${a}/bookings/${encodeURIComponent(id)}/attachments/${encodeURIComponent(att)}`),
    backups: () => req('GET', `${v}/backups`),
    backupNow: () => req('POST', `${v}/backups`),
    backupFile: async (name) => {
      const res = await authed(`${v}/backups/${encodeURIComponent(name)}`);
      if (!res.ok) throw new ApiError(res.status, await res.json().catch(() => ({})));
      return res.blob();
    },
    deleteBackup: (name) => req('DELETE', `${v}/backups/${encodeURIComponent(name)}`),
    restoreBackup: (name) => req('POST', `${v}/backups/${encodeURIComponent(name)}/restore`),
    restoreFile: async (file) => {
      const fd = new FormData();
      fd.append('file', file, file.name);
      const res = await authed(`${v}/restore`, { method: 'POST', body: fd });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new ApiError(res.status, data);
      return data;
    },
    restore: (id) => req('POST', `${a}/bookings/${encodeURIComponent(id)}/restore`),
    // CentralPlanner's bookings export: without mapping its areas and
    // tables; with mapping the import (dry: only what would happen)
    // the venue's plan and payments (admins; reachable while closed)
    billing: () => req('GET', `${v}/billing`),
    billingCheckout: (tier, lang) => req('POST', `${v}/billing/checkout`, { tier, lang }),
    billingPayNow: (lang) => req('POST', `${v}/billing/pay-now?lang=${encodeURIComponent(lang || '')}`),
    billingMethod: (lang) => req('POST', `${v}/billing/payment-method?lang=${encodeURIComponent(lang || '')}`),
    billingCancel: () => req('POST', `${v}/billing/cancel`),
    billingTier: (tier) => req('POST', `${v}/billing/tier`, { tier }),
    mollie: () => req('GET', `${v}/mollie`),
    mollieConnect: (lang) => req('POST', `${v}/mollie/connect`, { lang }),
    mollieDisconnect: () => req('DELETE', `${v}/mollie`),
    billingResume: () => req('POST', `${v}/billing/resume`),
    billingDetails: (d) => req('PUT', `${v}/billing/details`, d),
    // the data processing agreement (admins)
    dpa: () => req('GET', `${v}/dpa`),
    dpaAccept: (version) => req('POST', `${v}/dpa`, { version }),
    invoicePdf: async (number) => {
      const res = await authed(`${v}/billing/invoices/${number}`);
      if (!res.ok) throw new ApiError(res.status, await res.json().catch(() => ({})));
      return res.blob();
    },
    importBookings: async (file, mapping, dry) => {
      const fd = new FormData();
      fd.append('file', file, file.name);
      if (mapping) fd.append('mapping', JSON.stringify(mapping));
      const res = await authed(`${v}/bookings/import${dry ? '?dry=1' : ''}`, { method: 'POST', body: fd });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new ApiError(res.status, data);
      return data;
    },
    // CentralPlanner's contacts export; dry: only what an import would do
    importGuests: async (file, dry) => {
      const fd = new FormData();
      fd.append('file', file, file.name);
      const res = await authed(`${v}/guests/import${dry ? '?dry=1' : ''}`, { method: 'POST', body: fd });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new ApiError(res.status, data);
      return data;
    },
    guests: (q = '', tag = '') => req('GET', `${v}/guests?q=${encodeURIComponent(q)}${tag ? `&tag=${encodeURIComponent(tag)}` : ''}`).then((d) => d.guests),
    // one page of the guest list: { guests, total }
    guestPage: (q, tag, cursor, limit) => req('GET', `${v}/guests?q=${encodeURIComponent(q)}${tag ? `&tag=${encodeURIComponent(tag)}` : ''}&limit=${limit}&cursor=${cursor}`),
    // a few known guests for a search while booking
    findGuests: (q, limit = 8) => req('GET', `${v}/guests?q=${encodeURIComponent(q)}&limit=${limit}`).then((d) => d.guests),
    guestTags: (key, tags) => req('PUT', `${v}/guests/${encodeURIComponent(key)}/tags`, { tags }),
    venueTags: () => req('GET', `${v}/guest-tags`).then((d) => d.tags),
    guest: (key) => req('GET', `${v}/guests/${encodeURIComponent(key)}`),
    guestNote: (key, note) => req('PUT', `${v}/guests/${encodeURIComponent(key)}/note`, { note }),
    setBookingFields: (id, fields) => req('PUT', `${root}/v1/admin/bookings/${encodeURIComponent(id)}/fields`, { fields }),
    guestProfile: (key, profile) => req('PUT', `${v}/guests/${encodeURIComponent(key)}/profile`, profile),
    createGuest: (profile, note) => req('POST', `${v}/guests`, { profile, note }),
    mergeGuest: (key, from) => req('POST', `${v}/guests/${encodeURIComponent(key)}/merge`, { from }),
    guestExport: (key) => req('GET', `${v}/guests/${encodeURIComponent(key)}/export`),
    // the same as an Excel file to send to the guest: { blob, name }
    guestExportXlsx: async (key, lang) => {
      const res = await authed(`${v}/guests/${encodeURIComponent(key)}/export?format=xlsx&lang=${encodeURIComponent(lang || '')}`);
      if (!res.ok) throw new ApiError(res.status, await res.json().catch(() => ({})));
      const cd = res.headers.get('Content-Disposition') || '';
      const m = /filename\*=UTF-8''([^;]+)/i.exec(cd);
      return { blob: await res.blob(), name: m ? decodeURIComponent(m[1]) : 'export.xlsx' };
    },
    // all bookings (or a period) as an Excel file: { blob, name }
    bookingsExport: async ({ from = '', to = '', cancelled = false, lang = '' } = {}) => {
      const q = new URLSearchParams({ from, to, lang });
      if (cancelled) q.set('cancelled', '1');
      const res = await authed(`${v}/bookings/export?${q}`);
      if (!res.ok) throw new ApiError(res.status, await res.json().catch(() => ({})));
      const cd = res.headers.get('Content-Disposition') || '';
      const m = /filename\*=UTF-8''([^;]+)/i.exec(cd);
      return { blob: await res.blob(), name: m ? decodeURIComponent(m[1]) : 'bookings.xlsx' };
    },
    resendNewsletter: (key) => req('POST', `${v}/guests/${encodeURIComponent(key)}/newsletter/resend`),
    withdrawNewsletter: (key) => req('POST', `${v}/guests/${encodeURIComponent(key)}/newsletter/withdraw`),
    // the confirmed newsletter subscribers as a CSV file (admin)
    newsletterCsv: async () => {
      const res = await authed(`${v}/newsletter/subscribers?format=csv`);
      if (!res.ok) throw new ApiError(res.status, await res.json().catch(() => ({})));
      return res.blob();
    },
    forgetGuest: (key) => req('DELETE', `${v}/guests/${encodeURIComponent(key)}`),
  };
}
