/* NILE ATTEND service worker — the app shell only, never the API */
const CACHE = 'nile-attend-v1';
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

  if (req.mode === 'navigate') {
    e.respondWith(
      fetch(req).then((res) => {
        const copy = res.clone();
        caches.open(CACHE).then((c) => c.put('/attendance/', copy)).catch(() => {});
        return res;
      }).catch(() => caches.match('/attendance/'))
    );
    return;
  }
  e.respondWith(
    caches.match(req).then((hit) => hit || fetch(req).then((res) => {
      const copy = res.clone();
      caches.open(CACHE).then((c) => c.put(req, copy)).catch(() => {});
      return res;
    }))
  );
});
