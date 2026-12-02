import { test, expect } from '../fixtures/test';
import { openStackDetail } from '../fixtures/stack-detail';
import type { Page } from '@playwright/test';

// Maske T: Container logs (ADR-0037). See docs/dev/e2e-tests.md §4.21.
// The stub docker answers `compose … logs` with a fixed backlog (harness.ts): one service drops the compose prefix (--no-log-prefix), the whole stack or a subset keeps it (`<stack>-1  | `).
// Health is seeded via `initialHealth`, not setStackHealth in the body: the first health poll would otherwise run first and cache a `stopped` snapshot, leaving no clog-btn (UT2's flake).

const APP_DB = [
  { Service: 'app', State: 'running', Health: 'healthy' },
  { Service: 'db', State: 'running', Health: 'healthy' },
];
const APP_ONLY = [{ Service: 'app', State: 'running', Health: 'healthy' }];

const deployRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"]`);
// The per-stack log action lives in the head of a deploy row's detail: open the newest row, then click Logs.
const detailLogBtn = (page: Page, stack: string) =>
  page.locator(`[data-testid="detail-panel"][data-kind="deploy"][data-stack="${stack}"] [data-testid="clog-btn"]`);
const openRowLog = async (page: Page, stack: string) => {
  await deployRow(page, stack).first().locator('.stack-name').click();
  await detailLogBtn(page, stack).click();
};

// UT1 — the detail's Logs action streams the whole stack's logs (services merged, prefixed).
test.describe('UT1: per-stack log panel', () => {
  test.use({ startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: APP_ONLY } } });

  test('opens a live panel from the detail and streams the backlog', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await openRowLog(page, 'web');

    const panel = page.locator('[data-testid="clog-panel"]');
    await expect(panel).toBeVisible();
    await expect(panel.locator('[data-testid="clog-live"]')).toBeVisible();
    const body = panel.locator('[data-testid="clog-body"]');
    await expect(body).toContainText('listening on :8080');
    await expect(body).toContainText('web-1');

    await expect(panel.locator('[data-clog="svcfilter"]')).toHaveCount(0);

    await detailLogBtn(page, 'web').click();
    await expect(panel).toHaveCount(0);
  });
});

// UT2 — each health-panel service line opens that one container's logs.
test.describe('UT2: per-container log panel', () => {
  test.use({ startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: APP_DB } } });

  test('a service line opens its single-service log', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await openStackDetail(page, 'web', 'containers');
    const svc = page.locator('[data-testid="health-panel"] [data-testid="health-service"]').first();
    await svc.locator('[data-testid="clog-btn"]').click();

    const panel = page.locator('[data-testid="clog-panel"]');
    await expect(panel).toBeVisible();
    await expect(panel).toContainText('web / app');
    const body = panel.locator('[data-testid="clog-body"]');
    await expect(body).toContainText('listening on :8080');
    await expect(body).not.toContainText('| 2026-01-01');
  });
});

// UT3 — only one log is open at a time; a new one replaces the old.
test.describe('UT3: single log open', () => {
  test.use({
    startOptions: { stacks: ['web', 'db'], healthPoll: 1, initialHealth: { web: APP_ONLY, db: APP_ONLY } },
  });

  test('opening a second log closes the first', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await openRowLog(page, 'web');
    await expect(page.locator('[data-testid="clog-panel"]')).toHaveCount(1);
    await expect(page.locator('[data-testid="clog-panel"]')).toContainText('web');

    await openRowLog(page, 'db');
    await expect(page.locator('[data-testid="clog-panel"]')).toHaveCount(1);
    await expect(page.locator('[data-testid="clog-panel"]')).toContainText('db');
  });
});

// UT4 — typing while a log is open searches inside it, overriding the stack search: matches highlight, the rest hide, a hit count shows.
test.describe('UT4: in-log type-to-search', () => {
  test.use({ startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: APP_ONLY } } });

  test('typing filters the open log to matching lines', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await openRowLog(page, 'web');
    const body = page.locator('[data-testid="clog-body"]');
    await expect(body.locator('.clog-ln')).not.toHaveCount(0);

    await page.keyboard.type('ERROR', { delay: 25 });

    await expect(page.locator('[data-testid="clog-search"] input')).toHaveValue('ERROR');
    await expect(page.locator('[data-testid="deploy-filter-wrap"]')).not.toHaveClass(/revealed/);

    const hit = body.locator('.clog-ln.clog-hit');
    await expect(hit).toHaveCount(1);
    await expect(hit).toContainText('ERROR upstream timeout');
    await expect(page.locator('[data-testid="clog-panel"] .clog-hits')).toContainText('1 hit');
  });
});

// UT7 — the per-service filter narrows the merged stream to a subset; one service drops the compose prefix, two keep it.
test.describe('UT7: per-service filter', () => {
  test.use({ startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: APP_DB } } });

  test('filter chips narrow the stream to one or several services', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await openRowLog(page, 'web');
    const panel = page.locator('[data-testid="clog-panel"]');
    const body = panel.locator('[data-testid="clog-body"]');
    await expect(body).toContainText('web-1');

    const svcs = panel.locator('[data-testid="clog-svcs"]');
    await expect(svcs).toBeHidden();
    await panel.locator('[data-clog="svcfilter"]').click();
    await expect(svcs).toBeVisible();
    await expect(svcs.locator('.clog-chip')).toHaveText(['all', 'app', 'db']);

    await svcs.locator('.clog-chip', { hasText: 'app' }).click();
    await expect(panel.locator('.clog-scope')).toContainText('web / app');
    await expect(body).toContainText('listening on :8080');
    await expect(body).not.toContainText('web-1');

    await svcs.locator('.clog-chip', { hasText: 'db' }).click();
    await expect(panel.locator('.clog-scope')).toContainText('web / app + db');
    await expect(body).toContainText('web-1');

    await svcs.locator('.clog-chip', { hasText: 'all' }).click();
    await expect(panel.locator('.clog-scope')).toContainText('web · all services');
  });
});

// UT8 — a refused stream (429 from the stream cap, staged by intercepting in the browser) is reported as closed, not reconnecting; the live/pause pill must follow.
test.describe('UT8: a refused stream', () => {
  test.use({ startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: APP_ONLY } } });

  test('reads as closed, and the live pill stops claiming otherwise', async ({ page, skipper }) => {
    await page.route('**/api/container-logs/**', (route) =>
      route.fulfill({ status: 429, headers: { 'Retry-After': '5' }, body: 'too many streams' }),
    );

    await page.goto(`${skipper.baseURL}/`);
    await openRowLog(page, 'web');

    const panel = page.locator('[data-testid="clog-panel"]');
    await expect(panel).toBeVisible();

    const stat = panel.locator('.clog-stat');
    await expect(stat).toHaveText(/stream closed/);
    await expect(stat).not.toHaveText(/reconnecting/);

    // The pill follows: muted, closed and inert, so clicking it cannot restore "live · streaming".
    const live = panel.locator('[data-testid="clog-live"]');
    await expect(live).toHaveClass(/dead/);
    await expect(live.locator('.clog-ltxt')).toHaveText('closed');
    await live.click();
    await expect(stat).toHaveText(/stream closed/);
  });
});
