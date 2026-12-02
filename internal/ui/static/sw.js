// See docs/user/pwa.md and ADR-0018. Live traffic (/api/*, SSE streams, /metrics, /webhook)
// is never intercepted or cached; the shell is network-first with a cache fallback.
// __VERSION__ is replaced at serve time, so a release changes this file's bytes and installs a new worker.

const CACHE = 'skipper-shell-__VERSION__';

const SHELL = [
  '/',
  '/app.css',
  '__APP_SHELL_SCRIPTS__',
  '/manifest.webmanifest',
  '/icons/icon-192.png',
  '/icons/icon-512.png',
  '/icons/icon-maskable-512.png',
  '/fonts/dm-sans-400.woff2',
  '/fonts/dm-sans-500.woff2',
  '/fonts/dm-sans-600.woff2',
  '/fonts/jetbrains-mono-400.woff2',
  '/fonts/jetbrains-mono-500.woff2',
  '/fonts/jetbrains-mono-600.woff2',
];

self.addEventListener('install', (event) => {
  event.waitUntil(caches.open(CACHE).then((cache) => cache.addAll(SHELL)));
  // No skipWaiting() here: on an update the worker waits until the page posts SKIP_WAITING.
});

// Posted when the user accepts the "new version" prompt; controllerchange then reloads the page.
self.addEventListener('message', (event) => {
  if (event.data && event.data.type === 'SKIP_WAITING') {
    self.skipWaiting();
  }
});

// Activation drops caches under an old version name.
self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((names) => Promise.all(names.filter((n) => n !== CACHE).map((n) => caches.delete(n))))
      .then(() => self.clients.claim()),
  );
});

function bypassed(pathname) {
  return pathname.startsWith('/api/') || pathname === '/metrics' || pathname === '/webhook';
}

self.addEventListener('fetch', (event) => {
  const req = event.request;
  const url = new URL(req.url);

  // Everything else takes the native path (no respondWith) so SSE streams are untouched.
  if (req.method !== 'GET' || url.origin !== self.location.origin || bypassed(url.pathname)) {
    return;
  }

  event.respondWith(
    fetch(req)
      .then((resp) => {
        if (resp && resp.ok && resp.type === 'basic') {
          const copy = resp.clone();
          caches.open(CACHE).then((cache) => cache.put(req, copy));
        }
        return resp;
      })
      .catch(() =>
        caches.match(req).then((hit) => {
          if (hit) return hit;
          if (req.mode === 'navigate') return caches.match('/');
          return Response.error();
        }),
      ),
  );
});
