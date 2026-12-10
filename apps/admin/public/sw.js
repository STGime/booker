// The admin app's service worker: shows the team's push notifications
// (new online bookings, guests' cancellations) and opens the day plan when
// one is tapped. It caches nothing: the app always loads fresh.

self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()));
// a fetch handler makes the app installable everywhere; the network does the work
self.addEventListener('fetch', () => {});

self.addEventListener('push', (e) => {
  let d = {};
  try {
    d = e.data ? e.data.json() : {};
  } catch {
    d = { title: e.data ? e.data.text() : '' };
  }
  e.waitUntil(
    self.registration.showNotification(d.title || '', {
      body: d.body || '',
      tag: d.tag || undefined, // one notification per booking
      icon: '/app/icons/icon-192.png',
      badge: '/app/icons/badge-96.png',
      data: { url: d.url || '/app/#day', venue: d.venue || '', date: d.date || '' },
    }),
  );
});

self.addEventListener('notificationclick', (e) => {
  e.notification.close();
  const { url, venue, date } = e.notification.data || {};
  const q = new URLSearchParams();
  if (venue) q.set('venue', venue);
  if (date) q.set('date', date);
  const target = new URL((url || '/app/#day').replace('#', `?${q}#`), self.location.origin).href;
  e.waitUntil(
    (async () => {
      const wins = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
      for (const w of wins) {
        if (new URL(w.url).pathname.startsWith('/app/')) {
          await w.focus();
          return w.navigate(target);
        }
      }
      return self.clients.openWindow(target);
    })(),
  );
});
