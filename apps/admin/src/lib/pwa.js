// The installable app: service worker, the install prompt, push
// notifications, and the links notifications open.

// A tapped notification opens /app/?venue=…&date=…#day: remember the venue
// and date for this tab and drop them from the address.
export function takeOpenLink(loc = globalThis.location, hist = globalThis.history, store = globalThis.sessionStorage) {
  const q = new URLSearchParams(loc.search);
  const venue = q.get('venue'), date = q.get('date');
  if (!venue && !date) return;
  try {
    if (venue && /^[a-z0-9-]{1,80}$/.test(venue)) store.setItem('admin.venue', venue);
    if (date && /^\d{4}-\d{2}-\d{2}$/.test(date)) store.setItem('admin.openDate', date);
  } catch {}
  try {
    hist.replaceState(hist.state, '', loc.pathname + loc.hash);
  } catch {}
}

// openDate: the date a notification asked for (once).
export function openDate(store = globalThis.sessionStorage) {
  try {
    const d = store.getItem('admin.openDate');
    store.removeItem('admin.openDate');
    return d;
  } catch {
    return null;
  }
}

let installEvent = null;
const listeners = new Set();
export function startPwa() {
  if ('serviceWorker' in navigator) navigator.serviceWorker.register('/app/sw.js', { scope: '/app/' }).catch(() => {});
  addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault(); // we show our own button
    installEvent = e;
    for (const f of listeners) f();
  });
  addEventListener('appinstalled', () => {
    installEvent = null;
    for (const f of listeners) f();
  });
}
export const canInstall = () => !!installEvent;
export function onInstallChange(f) {
  listeners.add(f);
  return () => listeners.delete(f);
}
export async function install() {
  if (!installEvent) return false;
  installEvent.prompt();
  const { outcome } = await installEvent.userChoice;
  installEvent = null;
  for (const f of listeners) f();
  return outcome === 'accepted';
}

export const standalone = () => matchMedia?.('(display-mode: standalone)').matches || navigator.standalone === true;
export const isIOS = () => /iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
// push works in this browser (on iOS only in the installed app)
export const pushSupported = () => 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window;

export function keyBytes(b64url) {
  const s = (b64url + '='.repeat((4 - (b64url.length % 4)) % 4)).replace(/-/g, '+').replace(/_/g, '/');
  return Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
}

const subKey = (venue) => `push.${venue}`;

// pushOn: this device gets the venue's notifications
export async function pushOn(venue) {
  if (!pushSupported() || Notification.permission !== 'granted') return false;
  const reg = await navigator.serviceWorker.getRegistration('/app/');
  const sub = await reg?.pushManager.getSubscription();
  try {
    return !!sub && localStorage.getItem(subKey(venue)) === sub.endpoint;
  } catch {
    return !!sub;
  }
}

export async function enablePush(client, venue, lang) {
  const perm = await Notification.requestPermission();
  if (perm !== 'granted') throw new Error(perm === 'denied' ? 'denied' : 'dismissed');
  const reg = await navigator.serviceWorker.ready;
  const { publicKey } = await client.pushKey();
  let sub = await reg.pushManager.getSubscription();
  if (!sub) sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(publicKey) });
  const j = sub.toJSON();
  await client.pushSubscribe({ endpoint: j.endpoint, p256dh: j.keys.p256dh, auth: j.keys.auth, lang });
  try {
    localStorage.setItem(subKey(venue), j.endpoint);
  } catch {}
}

export async function disablePush(client, venue) {
  const reg = await navigator.serviceWorker.getRegistration('/app/');
  const sub = await reg?.pushManager.getSubscription();
  if (sub) await client.pushUnsubscribe(sub.endpoint);
  try {
    localStorage.removeItem(subKey(venue));
  } catch {}
  // the browser subscription stays: other venues may still use it
}
