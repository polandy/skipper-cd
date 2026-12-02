import http from 'node:http';
import type { AddressInfo } from 'node:net';
import type { Socket } from 'node:net';
import { test, expect } from '../fixtures/test';

// Maske BH: a stream reopened without a resume point must not repeat deploy rows. See docs/dev/e2e-tests.md §4.61.

test.use({ startOptions: { stacks: ['web', 'api', 'worker'] } });

// A pass-through to skipper whose /api/events connections can be cut hard; a request after the first loses its resume point (header and query), as after a proxy 502.
async function startProxy(target: string, keepQuery = false) {
  const sockets = new Set<Socket>();
  let streams = 0;
  let failNext = false;
  const streamURLs: string[] = [];
  const upstream = new URL(target);
  const server = http.createServer((req, res) => {
    const isStream = req.url?.startsWith('/api/events') && !req.url.startsWith('/api/events/');
    const headers = { ...req.headers, host: upstream.host };
    let path = req.url ?? '/';
    if (isStream) streamURLs.push(path);
    if (isStream && failNext) {
      failNext = false;
      res.writeHead(502).end('bad gateway');
      return;
    }
    if (isStream && streams++ > 0) {
      delete headers['last-event-id'];
      if (!keepQuery) path = '/api/events';
    }
    const up = http.request(
      { host: upstream.hostname, port: upstream.port, path, method: req.method, headers },
      (ures) => {
        res.writeHead(ures.statusCode ?? 502, ures.headers);
        ures.pipe(res);
      },
    );
    up.on('error', () => res.destroy());
    res.on('close', () => up.destroy());
    req.pipe(up);
  });
  server.on('connection', (s) => {
    sockets.add(s);
    s.on('close', () => sockets.delete(s));
  });
  await new Promise<void>((r) => server.listen(0, '127.0.0.1', r));
  return {
    url: `http://127.0.0.1:${(server.address() as AddressInfo).port}`,
    streams: () => streams,
    streamURLs: () => streamURLs,
    failNextStream: () => {
      failNext = true;
    },
    cut: () => sockets.forEach((s) => s.destroy()),
    close: () => {
      sockets.forEach((s) => s.destroy());
      server.close();
    },
  };
}

test('UBH1: a stream reopened with a full replay keeps one row per deploy', async ({
  page,
  skipper,
}) => {
  const proxy = await startProxy(skipper.baseURL);
  try {
    await page.goto(`${proxy.url}/`);
    const rows = page.locator('[data-testid="deploy-row"]');
    await expect(rows).toHaveCount(3);
    await expect(page.locator('[data-testid="conn-indicator"]')).toHaveAttribute(
      'data-state',
      'connected',
    );

    proxy.cut();
    // The second stream request is the replay; wait for it to be served and settled.
    await expect.poll(() => proxy.streams()).toBeGreaterThan(1);
    await expect(page.locator('[data-testid="conn-indicator"]')).toHaveAttribute(
      'data-state',
      'connected',
    );
    await expect(rows).toHaveCount(3);
  } finally {
    proxy.close();
  }
});

test('UBH2: a stream the page reopens itself resumes after the newest id it saw', async ({
  page,
  skipper,
}) => {
  const proxy = await startProxy(skipper.baseURL, true);
  try {
    await page.goto(`${proxy.url}/`);
    const rows = page.locator('[data-testid="deploy-row"]');
    await expect(rows).toHaveCount(3);

    // A 502 is fatal to EventSource, so the page's own retry opens the next stream.
    proxy.failNextStream();
    proxy.cut();
    await expect
      .poll(() => proxy.streamURLs().at(-1))
      .toMatch(/^\/api\/events\?lastEventId=\d+$/);
    await expect(page.locator('[data-testid="conn-indicator"]')).toHaveAttribute(
      'data-state',
      'connected',
    );
    await expect(rows).toHaveCount(3);
  } finally {
    proxy.close();
  }
});
