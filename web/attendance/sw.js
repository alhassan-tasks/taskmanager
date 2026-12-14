/* NILE ATTEND service worker — the app shell only, never the API.
   Every shell file is fetched from the network first and only falls back to
   the cache when the phone is offline. That way a deploy never leaves the page
   running an old script against a new page: both always come from the same
   build. */
const CACHE = 'nile-attend-v3';
const SHELL = [
  '/attendance/',
  '/attendance/index.html',
  '/attendance/style.css',
  '/attendance/app.js',
  '/attendance/manifest.json',
  '/attendance/icon-192.png',
  '/attendance/icon-512.png'
];

self.addEventListener('install', (e) => {
  e.waitUntil(
    caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => self.skipWaiting()).catch(() => self.skipWaiting())
  );
});

self.addEventListener('activate', (e) => {
  e.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener('fetch', (e) => {
  const req = e.request;
  if (req.method !== 'GET') return;
  const u = new URL(req.url);
  if (u.origin !== location.origin) return;
  if (!u.pathname.startsWith('/attendance/')) return;
  if (u.pathname.startsWith('/attendance/api/') || u.pathname.startsWith('/api/')) return;

  const key = req.mode === 'navigate' ? '/attendance/' : req;
  e.respondWith(
    fetch(req).then((res) => {
      if (res && res.ok) {
        const copy = res.clone();
        caches.open(CACHE).then((c) => c.put(key, copy)).catch(() => {});
      }
      return res;
    }).catch(() => caches.match(key).then((hit) => hit || caches.match('/attendance/')))
  );
});
