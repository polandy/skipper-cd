import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske Y: peer container logs (UY1-UY3; docs/dev/multi-host-spec.md, ADR-0048). See docs/dev/e2e-tests.md §4.26.
// The primary proxies the peer's container-logs SSE at GET /api/peers/{name}/container-logs/{stack} (services via ?services=); the stub peer (host-b) streams canned frames.

const iso = (minsAgo: number) => new Date(Date.now() - minsAgo * 60_000).toISOString();

// A reachable peer with one healthy stack and canned container-log frames for it.
const hostB = {
  name: 'host-b',
  snapshot: {
    stacks: {
      roster: [{ name: 'gitea', disabled: false, last_status: 'success', last_at: iso(3), last_commit: 'aaa1111' }],
      disabled: [],
    },
    health: {
      stacks: { gitea: { status: 'healthy', services: [{ name: 'web', state: 'running', status: 'healthy' }] } },
    },
  },
  audit: [
    { stack: 'gitea', status: 'success', timestamp: iso(3), duration_ms: 1400, changed_files: 1, commit_sha: 'aaa1111', id: 42 },
  ],
  logsByStack: {
    gitea: ['2026-07-23T10:00:00Z web accepting connections', '2026-07-23T10:00:01Z web ready'],
  },
};

test.use({
  startOptions: {
    stacks: ['api'],
    hostName: 'host-a',
    healthPoll: 1,
    peers: [hostB],
  },
});

const deployRow = (page: Page, host: string, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-host="${host}"][data-stack="${stack}"]`);

// openPeerContainers opens the peer deploy's detail and follows Show in Stacks to the host-scoped containers.
async function openPeerContainers(page: Page, stack: string) {
  await deployRow(page, 'host-b', stack).click();
  await page.locator('[data-testid="detail-panel"][data-kind="deploy"][data-host="host-b"] [data-testid="jump-btn"]').click();
}

// UY1 — a peer container's log button streams that peer's logs through the proxy into the usual live panel.
test('UY1: a peer container log button streams the peer log through the proxy', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  await openPeerContainers(page, 'gitea');
  const svc = page
    .locator('[data-testid="stacks-view"] [data-testid="detail-panel"][data-host="host-b"] [data-testid="health-service"]')
    .first();
  await expect(svc).toBeVisible();

  await svc.locator('[data-testid="clog-btn"]').click();
  const panel = page.locator('[data-testid="clog-panel"]');
  await expect(panel).toBeVisible();
  const body = panel.locator('[data-testid="clog-body"]');
  await expect(body).toContainText('web accepting connections');
  await expect(body).toContainText('web ready');
});

// UY2 — the peer log button toggles closed on a second click, like a local one.
test('UY2: clicking the peer container log button again closes the panel', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  await openPeerContainers(page, 'gitea');
  const btn = page
    .locator('[data-testid="stacks-view"] [data-testid="detail-panel"][data-host="host-b"] [data-testid="health-service"]')
    .first()
    .locator('[data-testid="clog-btn"]');

  await btn.click();
  await expect(page.locator('[data-testid="clog-panel"]')).toBeVisible();
  await btn.click();
  await expect(page.locator('[data-testid="clog-panel"]')).toHaveCount(0);
});

// UY3 — a peers poll with a change rebuilds the open peer panel; the log panel moves into it instead of vanishing.
test('UY3: the peer log panel survives the peers poll rebuilding its row', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  await openPeerContainers(page, 'gitea');
  const peerPanel = page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"][data-host="host-b"]');
  await peerPanel.locator('[data-testid="health-service"]').first().locator('[data-testid="clog-btn"]').click();
  await expect(page.locator('[data-testid="clog-body"]')).toContainText('web ready');

  // Mark the panel the log opened in; a changed peer snapshot replaces it with an unmarked one.
  await peerPanel.evaluate((el) => {
    el.dataset.e2eBeforePoll = '1';
  });
  const changed = structuredClone(hostB.snapshot);
  changed.health.stacks.gitea.status = 'unhealthy';
  skipper.setPeerSnapshot('host-b', changed);
  const rebuilt = page.locator(
    '[data-testid="stacks-view"] [data-testid="detail-panel"][data-host="host-b"]:not([data-e2e-before-poll])',
  );
  await expect(rebuilt).toHaveCount(1);

  await expect(rebuilt.locator('[data-testid="clog-panel"]')).toBeVisible();
  await expect(rebuilt.locator('[data-testid="clog-body"]')).toContainText('web ready');
  await expect(rebuilt.locator('[data-testid="clog-btn"].on')).toHaveCount(1);
});
