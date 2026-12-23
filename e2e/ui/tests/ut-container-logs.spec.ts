import { test, expect } from '../fixtures/test';
import { openStackDetail } from '../fixtures/stack-detail';
import type { Locator, Page } from '@playwright/test';

// Maske T: Container logs (ADR-0037). See docs/dev/e2e-tests.md §4.21.
// The stub docker answers `compose … logs` with a fixed backlog (harness.ts): one service drops the compose prefix (--no-log-prefix), the whole stack or a subset keeps it (`<stack>-1  | `).
// Health is seeded via `initialHealth`, not setStackHealth in the body: the first health poll would otherwise run first and cache a `stopped` snapshot, leaving no clog-btn (UT2's flake).

const APP_DB = [
  { Service: 'app', State: 'running', Health: 'healthy' },
  { Service: 'db', State: 'running', Health: 'healthy' },
];
const APP_ONLY = [{ Service: 'app', State: 'running', Health: 'healthy' }];

const LONG_NAME = 'photo-library-machine-learning-worker';
// Enough lines to make a phone-sized body scroll; the stub prints it as one backlog entry.
const LONG_BACKLOG = `${'y '.repeat(2000)}END-OF-BACKLOG`;

const deployRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"]`);
// The per-stack log action lives in the head of a deploy row's detail: open the newest row, then click Logs.
const detailLogBtn = (page: Page, stack: string) =>
  page.locator(`[data-testid="detail-panel"][data-kind="deploy"][data-stack="${stack}"] [data-testid="clog-btn"]`);
const openRowLog = async (page: Page, stack: string) => {
  await deployRow(page, stack).first().locator('.stack-name').click();
  await detailLogBtn(page, stack).click();
};

// Page overflow, and every element of the panel that leaves the viewport.
const overflowOf = (panel: Locator) =>
  panel.evaluate((el) => {
    const root = document.documentElement;
    const vw = root.clientWidth;
    const past = [el, ...el.querySelectorAll('*')].filter((n) => {
      const r = n.getBoundingClientRect();
      return r.width > 0 && (r.right > vw + 0.5 || r.left < -0.5);
    });
    return { page: root.scrollWidth - vw, past: past.map((n) => n.className.toString()) };
  });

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

// UT9 — wrapping is on when a panel opens, so a long line widens neither the body nor the detail.
test.describe('UT9: a log opens wrapped', () => {
  test.use({
    startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: APP_ONLY }, logBacklogLine: 'x'.repeat(400) },
  });

  test('the wrap button starts pressed and a 400 character line stays inside', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openRowLog(page, 'web');

    const panel = page.locator('[data-testid="clog-panel"]');
    const body = panel.locator('[data-testid="clog-body"]');
    await expect(body).toContainText('x'.repeat(400));
    const wrap = panel.locator('[data-clog="wrap"]');
    await expect(wrap).toHaveAttribute('aria-pressed', 'true');
    expect(await body.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
    // An unwrapped line widens the inline panel instead of scrolling its body, so the detail panel is measured too.
    const detail = page.locator('[data-testid="detail-panel"][data-stack="web"]');
    expect(await detail.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);

    // Above 700 px the panel stays inline.
    await expect(panel).not.toHaveClass(/clog-fullscreen/);

    const line = body.locator('.clog-ln').filter({ hasText: 'x'.repeat(400) });
    const wrappedHeight = (await line.boundingBox())!.height;
    await wrap.click();
    await expect(wrap).toHaveAttribute('aria-pressed', 'false');
    expect((await line.boundingBox())!.height).toBeLessThan(wrappedHeight);
  });
});

// UT10 — at 700 px and less the panel opens full screen and leaving full screen closes it.
test.describe('UT10: on a phone the log opens full screen', () => {
  test.use({
    viewport: { width: 390, height: 844 },
    startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: APP_ONLY }, logBacklogLine: LONG_BACKLOG },
  });

  const openOnPhone = async (page: Page, baseURL: string) => {
    await page.goto(`${baseURL}/`);
    await openRowLog(page, 'web');
    const panel = page.locator('[data-testid="clog-panel"]');
    await expect(panel).toHaveClass(/clog-fullscreen/);
    return panel;
  };

  test('closing returns to the stack and the focus to the Logs button', async ({ page, skipper }) => {
    const panel = await openOnPhone(page, skipper.baseURL);
    expect(await panel.boundingBox()).toEqual({ x: 0, y: 0, width: 390, height: 844 });
    const fs = panel.locator('[data-clog="fs"]');
    await expect(fs).toHaveAttribute('title', 'Close full screen');
    await expect(fs).toHaveAttribute('aria-label', 'Close full screen');
    // A visible ×, and no toggle state: the button closes.
    await expect(fs.locator('svg path')).toHaveAttribute('d', 'M6 6l12 12M18 6L6 18');
    await expect(fs).not.toHaveAttribute('aria-pressed', /.*/);

    await fs.click();

    await expect(panel).toHaveCount(0);
    await expect(page.locator('[data-testid="detail-panel"][data-stack="web"]')).toBeVisible();
    await expect(detailLogBtn(page, 'web')).toBeFocused();
  });

  test('one Escape right after opening closes the log and keeps the stack open', async ({ page, skipper }) => {
    const panel = await openOnPhone(page, skipper.baseURL);
    await expect(panel.locator('[data-clog="fs"]')).toBeFocused();

    await page.keyboard.press('Escape');

    await expect(panel).toHaveCount(0);
    await expect(page.locator('[data-testid="detail-panel"][data-stack="web"]')).toBeVisible();
    await expect(detailLogBtn(page, 'web')).toBeFocused();
  });

  test('turning the device does not change what the button does', async ({ page, skipper }) => {
    const panel = await openOnPhone(page, skipper.baseURL);
    await page.setViewportSize({ width: 844, height: 390 });
    await panel.locator('[data-clog="fs"]').click();
    await expect(panel).toHaveCount(0);
  });

  test('Escape leaves an open search first, then closes in one press', async ({ page, skipper }) => {
    const panel = await openOnPhone(page, skipper.baseURL);
    await panel.locator('[data-clog="search"]').click();
    const search = panel.locator('[data-testid="clog-search"]');
    await expect(search).toBeVisible();

    await page.keyboard.press('Escape');
    await expect(search).toBeHidden();
    await expect(panel).toHaveClass(/clog-fullscreen/);

    await page.keyboard.press('Escape');
    await expect(panel).toHaveCount(0);
    await expect(detailLogBtn(page, 'web')).toBeFocused();
  });

  test('the head stays put and the last line clears the foot', async ({ page, skipper }) => {
    const panel = await openOnPhone(page, skipper.baseURL);
    const body = panel.locator('[data-testid="clog-body"]');
    await expect(body).toContainText('END-OF-BACKLOG');
    // Paused, so no tick line can land between the scroll and the measurement.
    await panel.locator('[data-testid="clog-live"]').click();
    await expect(panel.locator('[data-testid="clog-live"] .clog-ltxt')).toHaveText('paused');
    const head = panel.locator('.clog-head');
    const before = await head.boundingBox();
    await body.evaluate((el) => el.scrollTo({ top: el.scrollHeight, behavior: 'instant' }));
    expect(await body.evaluate((el) => el.scrollTop)).toBeGreaterThan(0);
    expect(await head.boundingBox()).toEqual(before);
    const last = (await body.locator('.clog-ln').last().boundingBox())!;
    const foot = (await panel.locator('.clog-foot').boundingBox())!;
    expect(last.y + last.height).toBeLessThanOrEqual(foot.y);
  });
});

// UT11 — on a coarse pointer every head control has a 44 px hit area.
test.describe('UT11: controls are at least 44 px on touch', () => {
  test.use({
    hasTouch: true,
    viewport: { width: 390, height: 844 },
    startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: APP_DB } },
  });

  test('each head control measures at least 44 by 44', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openRowLog(page, 'web');

    const controls = page.locator('[data-testid="clog-panel"] .clog-head :is(button, [role="button"])');
    // live, search, service filter, wrap, auto-scroll, 50/200/1000, full screen
    await expect(controls).toHaveCount(9);
    for (const control of await controls.all()) {
      const box = (await control.boundingBox())!;
      const name = await control.evaluate((el) => el.textContent?.trim() || el.getAttribute('aria-label'));
      expect.soft(box.width, `${name} width`).toBeGreaterThanOrEqual(44);
      expect.soft(box.height, `${name} height`).toBeGreaterThanOrEqual(44);
    }
  });
});

// UT12 — neither the page nor the panel scrolls sideways at the narrow and tablet sizes.
test.describe('UT12: the open log does not widen the page', () => {
  test.use({
    hasTouch: true,
    viewport: { width: 320, height: 640 },
    startOptions: { stacks: [LONG_NAME], healthPoll: 1, initialHealth: { [LONG_NAME]: APP_DB }, logBacklogLine: 'x'.repeat(400) },
  });

  test('at 320 px and up no element leaves the viewport', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openRowLog(page, LONG_NAME);
    const panel = page.locator('[data-testid="clog-panel"]');
    await expect(panel.locator('[data-testid="clog-body"]')).toContainText('x'.repeat(400));

    for (const viewport of [
      { width: 320, height: 640 },
      { width: 360, height: 800 },
      { width: 390, height: 844 },
      { width: 1194, height: 834 },
    ]) {
      await page.setViewportSize(viewport);
      const overflow = await overflowOf(panel);
      expect(overflow, `${viewport.width}x${viewport.height}`).toEqual({ page: 0, past: [] });
    }
  });
});

// UT14 — the inline panel on a touch tablet, with its 44 px controls.
test.describe('UT14: the inline log on a touch tablet', () => {
  test.use({
    hasTouch: true,
    viewport: { width: 1194, height: 834 },
    startOptions: { stacks: [LONG_NAME], healthPoll: 1, initialHealth: { [LONG_NAME]: APP_DB }, logBacklogLine: 'x'.repeat(400) },
  });

  test('at 1194x834 it stays inline and no element leaves the viewport', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openRowLog(page, LONG_NAME);
    const panel = page.locator('[data-testid="clog-panel"]');
    await expect(panel.locator('[data-testid="clog-body"]')).toContainText('x'.repeat(400));
    await expect(panel).not.toHaveClass(/clog-fullscreen/);

    expect(await overflowOf(panel)).toEqual({ page: 0, past: [] });
  });
});

// UT13 — the running hook's log opens and closes by the same phone rules.
test.describe('UT13: the hook log on a phone', () => {
  // The hook blocks on the harness's hold file until releaseHook().
  const HELD = `stacks:
  web:
    hooks:
      pre_deploy:
        - "echo starting backup"
        - 'while [ ! -f "$SKIPPER_E2E_HOOK_HOLD" ]; do sleep 0.05; done'
`;
  test.use({
    viewport: { width: 390, height: 844 },
    startOptions: { stacks: ['web'], discovery: { repoConfig: HELD }, readiness: 'listening' },
  });

  test('opens full screen and one press closes it', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    const logs = deployRow(page, 'web').locator('[data-testid="hook-phase"] [data-testid="clog-btn"]');
    await logs.click();

    const panel = page.locator('[data-testid="clog-panel"]');
    await expect(panel).toHaveClass(/clog-fullscreen/);
    await expect(panel.locator('[data-testid="clog-body"]')).toContainText('starting backup');
    await expect(panel.locator('[data-clog="wrap"]')).toHaveAttribute('aria-pressed', 'true');

    await panel.locator('[data-clog="fs"]').click();
    await expect(panel).toHaveCount(0);
    await expect(logs).toBeFocused();

    skipper.releaseHook();
  });
});
