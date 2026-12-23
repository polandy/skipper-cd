import { test, expect } from '../fixtures/test';
import { detailHome } from '../fixtures/stack-detail';
import { visualSnapshot } from '../fixtures/snapshot';

// Maske A: Deploys-View. See docs/dev/e2e-tests.md §4.2.

// Dynamic cells masked out of deploy-table screenshots (docs/dev/e2e-tests.md §5).
const deployMasks = (page: import('@playwright/test').Page) => [
  page.locator('[data-testid="time-cell"]'),
  page.locator('[data-testid="duration-cell"]'),
  page.locator('[data-testid="deploy-day"]'),
  page.locator('[data-testid="row-sha"]'),
];

// UA1 — Row lifecycle: a deploying stack appears as one newest-first row that mutates in place; also the UI-harness smoke test.
test('UA1: deploy row transitions deploying → success in place', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  const rows = page.locator('[data-testid="deploy-row"][data-stack="web"]');

  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toHaveAttribute('data-status', 'success');

  // Hold the next `up` so the `deploying` state is observable, then push a change.
  skipper.hold();
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

  await expect(rows.first()).toHaveAttribute('data-status', 'deploying');
  await expect(rows.first().locator('[data-testid="status-badge"]')).toContainText('deploying');
  await expect(rows).toHaveCount(2);

  skipper.release();
  await expect(rows.first()).toHaveAttribute('data-status', 'success');
  await expect(rows).toHaveCount(2);

  // Snapshot anchor (§5), dynamic cells masked.
  await visualSnapshot(page.locator('[data-testid="deploys-table"]'), 'deploys-table.png', {
    mask: deployMasks(page),
  });
});

// UA2 — Status badges: each status is driven through the real backend (recipes in docs/dev/e2e-tests.md §3), one test per status.
test.describe('UA2: status badges', () => {
  const webRow = (page: import('@playwright/test').Page, status: string) =>
    page.locator(`[data-testid="deploy-row"][data-stack="web"][data-status="${status}"]`);

  test('success', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    const row = webRow(page, 'success');
    await expect(row).toHaveCount(1);
    await expect(row.locator('[data-testid="status-badge"]')).toHaveText('success');
  });

  test('deploying', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(webRow(page, 'success')).toHaveCount(1);

    skipper.hold();
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    const badge = webRow(page, 'deploying').locator('[data-testid="status-badge"]');
    await expect(badge).toContainText('deploying');
    await expect(badge.locator('.spinner')).toBeVisible();

    skipper.release();
  });

  test('queued', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(webRow(page, 'success')).toHaveCount(1);

    expect(await skipper.postAutosync('', false)).toBe(200);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    const row = webRow(page, 'queued');
    await expect(row).toHaveCount(1);
    await expect(row.locator('[data-testid="status-badge"]')).toHaveText('queued');
  });

  test.describe('rolled_back', () => {
    // up#1 (startup) succeeds, recording the commit a rollback restores; up#2 fails, rollback up#3 succeeds → rolled_back.
    test.use({ startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '2' } } });

    test('rolled_back', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      await expect(webRow(page, 'success')).toHaveCount(1);

      skipper.setStackImage('web', '1.26');
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

      const row = webRow(page, 'rolled_back');
      await expect(row).toHaveCount(1);
      await expect(row.locator('[data-testid="status-badge"]')).toHaveText('rolled back');
    });
  });

  test.describe('rolled_back_unhealthy', () => {
    // up#2 fails, rollback up#3 reruns the same gate and fails, roll-forward up#4 fails → rolled_back_unhealthy; the badge stacks two spans, hence the regex.
    test.use({
      startOptions: {
        stacks: ['web'],
        healthCheck: ['web'],
        stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '2,3,4' },
      },
    });

    test('rolled_back_unhealthy', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      await expect(webRow(page, 'success')).toHaveCount(1);

      skipper.setStackImage('web', '1.26');
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

      const row = webRow(page, 'rolled_back_unhealthy');
      await expect(row).toHaveCount(1);
      await expect(row.locator('[data-testid="status-badge"]')).toHaveText(
        /rolled back\s*unhealthy/,
      );
    });
  });

  test.describe('failed', () => {
    // The first (startup) deploy fails on `up` with no commit to roll back to; /healthz stays 503, so wait only for listening.
    test.use({
      startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_ON: 'up' }, readiness: 'listening' },
    });

    test('failed', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);

      const row = webRow(page, 'failed');
      await expect(row).toHaveCount(1);
      await expect(row.locator('[data-testid="status-badge"]')).toHaveText('failed');
      await expect(page.locator('[data-testid="detail-panel"][data-kind="deploy"]')).toHaveCount(0);
      await row.click();
      await expect(page.locator('[data-testid="detail-verdict"]')).toBeVisible();
    });
  });
});

// UA3 — Skipped deploys are never shown. Proven by ordering: SSE is ordered and deploys serialize, so a later success row means the skip was delivered and dropped.
test('UA3: skipped deploys never render a row', async ({ page, skipper }) => {
  const webRow = (status: string) =>
    page.locator(`[data-testid="deploy-row"][data-stack="web"][data-status="${status}"]`);

  await page.goto(`${skipper.baseURL}/`);
  await expect(webRow('success')).toHaveCount(1);

  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

  // A real change then deploys to a second row; its arrival proves the skip was delivered and dropped, not slow.
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(webRow('success')).toHaveCount(2);

  await expect(webRow('skipped')).toHaveCount(0);
  await expect(page.locator('[data-testid="skip-filter"]')).toHaveCount(0);
});

// UA4 — Time mode: relative by default, absolute on toggle, persisted in localStorage('timeMode').
// Asserts use /ago|just now/, which the absolute form never matches in any locale.
test.describe('UA4: time mode', () => {
  const successRow = (page: import('@playwright/test').Page) =>
    page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="success"]');
  const timeCell = (page: import('@playwright/test').Page) =>
    page.locator('[data-testid="time-cell"]').first();
  const timeMode = (page: import('@playwright/test').Page) =>
    page.locator('[data-testid="time-mode"]');
  // time-mode lives in the deploys view-options popover, opened by the options button next to the view tabs.
  const openDeploysOptions = async (page: import('@playwright/test').Page) => {
    const opts = page.locator('[data-testid="view-options"]');
    if (await opts.evaluate((el) => el.classList.contains('open'))) return;
    await page.locator('[data-testid="view-options-btn"]').click();
  };

  test('toggling switches Time cells relative ↔ absolute', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(successRow(page)).toHaveCount(1);
    await openDeploysOptions(page);

    await expect(timeMode(page)).not.toHaveClass(/\bactive\b/);
    await expect(timeCell(page)).toHaveText(/ago|just now/);

    await timeMode(page).click();
    await expect(timeMode(page)).toHaveClass(/\bactive\b/);
    await expect(timeCell(page)).not.toHaveText(/ago|just now/);
    await expect(timeCell(page)).toHaveText(/\d/);

    await timeMode(page).click();
    await expect(timeMode(page)).not.toHaveClass(/\bactive\b/);
    await expect(timeCell(page)).toHaveText(/ago|just now/);
  });

  test('the toggle choice persists across reload, both directions', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(successRow(page)).toHaveCount(1);
    await openDeploysOptions(page);
    await expect(timeMode(page)).not.toHaveClass(/\bactive\b/);

    await timeMode(page).click();
    await expect(timeMode(page)).toHaveClass(/\bactive\b/);
    await page.reload();
    await expect(successRow(page)).toHaveCount(1);
    await openDeploysOptions(page);
    await expect(timeMode(page)).toHaveClass(/\bactive\b/);
    await expect(timeCell(page)).not.toHaveText(/ago|just now/);

    await timeMode(page).click();
    await expect(timeMode(page)).not.toHaveClass(/\bactive\b/);
    await page.reload();
    await expect(successRow(page)).toHaveCount(1);
    await openDeploysOptions(page);
    await expect(timeMode(page)).not.toHaveClass(/\bactive\b/);
    await expect(timeCell(page)).toHaveText(/ago|just now/);
  });
});

// UA5 — Stack icon + monogram fallback, both in one instance: `web` has a committed icon.svg override; `db` has none and a dead icon source_url (404 → monogram).
test.describe('UA5: stack icon + monogram fallback', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'db'],
      stackIcons: {
        web: '<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="#4c9"/></svg>',
      },
    },
  });

  const stackIcon = (page: import('@playwright/test').Page, stack: string) =>
    page.locator(`[data-testid="deploy-row"][data-stack="${stack}"] [data-testid="stack-icon"]`);

  test('a resolvable icon renders an image; a 404 falls back to the monogram', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    // web: a real image chip that actually loaded (not broken).
    const web = stackIcon(page, 'web');
    await expect(web).toHaveCount(1);
    await expect(web).not.toHaveClass(/\bmono\b/);
    const img = web.locator('img');
    await expect(img).toHaveCount(1);
    await expect
      .poll(() => img.evaluate((el) => (el as HTMLImageElement).naturalWidth))
      .toBeGreaterThan(0);

    const db = stackIcon(page, 'db');
    await expect(db).toHaveClass(/\bmono\b/);
    await expect(db).toHaveText('d');
    await expect(db.locator('img')).toHaveCount(0);
  });
});

// UA7 — Row opens its detail on the Changes tab (files-panel); a second click closes it.
// The startup deploy has no previous commit (no `has_diffs`), so no diff-panel (UA8).
test.describe('UA7: row detail', () => {
  const successRow = (page: import('@playwright/test').Page) =>
    page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="success"]');
  const rowOpener = (page: import('@playwright/test').Page) =>
    successRow(page).locator('.stack-name');
  const filesPanel = (page: import('@playwright/test').Page) =>
    page.locator('[data-testid="files-panel"]');

  test('clicking the row toggles the deploy detail on its Changes tab', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(successRow(page)).toHaveCount(1);

    await expect(filesPanel(page)).toHaveCount(0);

    await rowOpener(page).click();
    await expect(filesPanel(page)).toHaveCount(1);
    await expect(filesPanel(page)).toBeVisible();
    await expect(filesPanel(page).locator('.file-path').first()).toBeVisible();
    expect(await detailHome(successRow(page))).toBe('side');
    await expect(page.locator('[data-testid="detail-tab"][aria-selected="true"]')).toHaveAttribute('data-tab', 'changes');

    await rowOpener(page).click();
    await expect(filesPanel(page)).toHaveCount(0);
  });
});

// UA8 — Diff panel: a deploy with a previous commit carries `has_diffs`; clicking fetches /api/events/{id}/diffs and renders a coloured diff-panel in Changes.
// The startup deploy has no diffs; a webhook bumping the compose image is the first with a real one.
test.describe('UA8: diff panel', () => {
  const diffRow = (page: import('@playwright/test').Page) =>
    page.locator(
      '[data-testid="deploy-row"][data-stack="web"][data-status="success"][data-has-diffs="1"]',
    );
  const rowOpener = (page: import('@playwright/test').Page) =>
    diffRow(page).locator('.stack-name');
  const diffPanel = (page: import('@playwright/test').Page) =>
    page.locator('[data-testid="diff-panel"]');

  test('clicking the row fetches diffs and renders a coloured diff panel', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(diffRow(page)).toHaveCount(0);

    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    await expect(diffRow(page)).toHaveCount(1);
    await expect(rowOpener(page)).toHaveCount(1);
    await expect(diffPanel(page)).toHaveCount(0);

    const diffsReq = page.waitForRequest((r) => /\/api\/events\/[^/]+\/diffs$/.test(r.url()));
    await rowOpener(page).click();
    await diffsReq;

    await expect(diffPanel(page)).toHaveCount(1);
    await expect(diffPanel(page)).toBeVisible();
    await expect(page.locator('[data-testid="files-panel"]')).toHaveCount(0);
    expect(await detailHome(diffRow(page))).toBe('side');
    await expect(page.locator('[data-testid="detail-panel"] [data-testid="diff-panel"]')).toHaveCount(1);

    await expect(diffPanel(page).locator('.diff-line.diff-del')).toContainText('nginx:1.25');
    await expect(diffPanel(page).locator('.diff-line.diff-add')).toContainText('nginx:1.26');
    await expect(diffPanel(page).locator('.diff-line.diff-hunk').first()).toBeVisible();
    await expect(diffPanel(page).locator('.diff-line.diff-meta')).toHaveCount(0);
    const lineHeights = await diffPanel(page)
      .locator('.diff-line')
      .evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height));
    for (const h of lineHeights) expect(h).toBeLessThan(24);

    await rowOpener(page).click();
    await expect(diffPanel(page)).toHaveCount(0);
  });
});

// UA9 — Error detail: a failed deploy's detail leads with the cause (verdict above facts and tabs); Output carries the backend error.
// The startup `up` fails with no commit to roll back to, so the first row is `failed`.
test.describe('UA9: error detail', () => {
  test.use({
    startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_ON: 'up' }, readiness: 'listening' },
  });

  const failedRow = (page: import('@playwright/test').Page) =>
    page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="failed"]');
  const panel = (page: import('@playwright/test').Page) =>
    page.locator('[data-testid="detail-panel"][data-kind="deploy"]');

  test('a failed deploy’s detail shows the cause before the diff and the output', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(failedRow(page)).toHaveCount(1);
    await expect(panel(page)).toHaveCount(0);
    await failedRow(page).click();

    expect(await detailHome(failedRow(page))).toBe('side');
    await expect(panel(page)).toHaveAttribute('data-stack', 'web');

    const order = await panel(page).evaluate((p) =>
      Array.from(p.children).map((c) => c.getAttribute('data-testid') ?? c.className),
    );
    expect(order.indexOf('detail-verdict')).toBeLessThan(order.indexOf('detail-facts'));
    await expect(panel(page).locator('[data-testid="detail-verdict"]')).toContainText('Failed at docker compose up');

    await panel(page).locator('[data-testid="detail-tab"][data-tab="output"]').click();
    await expect(panel(page).locator('[data-testid="deploy-output"]')).toContainText('docker compose up');
  });
});

// UA10 — Empty state: a stack-free instance emits no event; once history replays and `synced` lands, the skeleton yields to `empty-state` (skeleton→empty is UAH1).
test.describe('UA10: empty state', () => {
  test.use({ startOptions: { stacks: [] } });

  test('a UI with no deploy events shows the empty-state placeholder and no table', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    const emptyState = page.locator('[data-testid="empty-state"]');
    await expect(emptyState).toBeVisible();

    // Wait until the SSE stream is open and history replayed; an event would have called showTable() by now, so the standing placeholder is proof.
    await expect(page.locator('[data-state="connected"]')).toHaveCount(1);

    await expect(emptyState).toBeVisible();
    await expect(page.locator('[data-testid="deploy-row"]')).toHaveCount(0);
    await expect(page.locator('#deploy-table')).toBeHidden();
  });
});

// UA11 — Queued row replaced on resume: pausing then pushing defers to a `queued` row; resuming must replace it, not leave it beside the new deploy row.
test('UA11: the queued row is replaced when autosync resumes', async ({ page, skipper }) => {
  const webRow = (status: string) =>
    page.locator(`[data-testid="deploy-row"][data-stack="web"][data-status="${status}"]`);
  const anyWebRow = () => page.locator('[data-testid="deploy-row"][data-stack="web"]');

  await page.goto(`${skipper.baseURL}/`);
  await expect(webRow('success')).toHaveCount(1);

  expect(await skipper.postAutosync('', false)).toBe(200);
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(webRow('queued')).toHaveCount(1);
  await expect(anyWebRow()).toHaveCount(2);

  expect(await skipper.postAutosync('', true)).toBe(200);
  await expect(webRow('success')).toHaveCount(2);
  await expect(webRow('queued')).toHaveCount(0);
  await expect(anyWebRow()).toHaveCount(2);
});

// UA12 — Queued row shows the pending diff: a deferred change emits `queued` carrying `has_diffs`, so its row expands the coloured diff-panel.
test.describe('UA12: queued row diff', () => {
  const queuedRow = (page: import('@playwright/test').Page) =>
    page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="queued"]');
  const rowOpener = (page: import('@playwright/test').Page) =>
    queuedRow(page).locator('.stack-name');
  const diffPanel = (page: import('@playwright/test').Page) =>
    page.locator('[data-testid="diff-panel"]');

  test('a paused stack’s queued row expands the pending diff', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    // The startup deploy sets LastDeployedCommit, so a later change has a real diff.
    await expect(
      page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="success"]'),
    ).toHaveCount(1);

    expect(await skipper.postAutosync('', false)).toBe(200);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    await expect(queuedRow(page)).toHaveCount(1);
    await expect(queuedRow(page)).toHaveAttribute('data-has-diffs', '1');
    await expect(rowOpener(page)).toHaveCount(1);
    await expect(diffPanel(page)).toHaveCount(0);

    const diffsReq = page.waitForRequest((r) => /\/api\/events\/[^/]+\/diffs$/.test(r.url()));
    await rowOpener(page).click();
    await diffsReq;

    await expect(diffPanel(page)).toHaveCount(1);
    await expect(diffPanel(page)).toBeVisible();
    await expect(page.locator('[data-testid="files-panel"]')).toHaveCount(0);
    await expect(diffPanel(page).locator('.diff-line.diff-del')).toContainText('nginx:1.25');
    await expect(diffPanel(page).locator('.diff-line.diff-add')).toContainText('nginx:1.26');
  });
});

// UA13 — The deploy detail's tab strip follows the ARIA tabs pattern like Stacks detail (UBC9): arrows move selection and focus.
test.describe('UA13: deploy detail tabs by keyboard', () => {
  test.use({
    startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_ON: 'up' }, readiness: 'listening' },
  });

  test('the arrow keys switch the deploy detail tabs', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="failed"]').click();
    const p = page.locator('[data-testid="detail-panel"][data-kind="deploy"]');
    const tabs = p.locator('[data-testid="detail-tab"]');
    await expect(tabs.first()).toHaveAttribute('aria-selected', 'true');
    const count = await tabs.count();
    expect(count).toBeGreaterThan(1);
    const last = tabs.nth(count - 1);
    const lastId = (await last.getAttribute('data-tab'))!;

    await tabs.first().focus();
    await page.keyboard.press('End');
    await expect(last).toBeFocused();
    await expect(last).toHaveAttribute('aria-selected', 'true');
    await expect(p).toHaveAttribute('data-tab', lastId);
    await expect(p.locator('[role="tabpanel"]')).toHaveAttribute('aria-labelledby', `deploy-detail-tab-${lastId}`);
    await page.keyboard.press('ArrowRight'); // wraps to the first tab
    await expect(tabs.first()).toBeFocused();
    await expect(tabs.first()).toHaveAttribute('aria-selected', 'true');
  });
});

// UA14 — a deploy row opens by keyboard: Enter on the stack-name toggle opens, Escape closes and returns focus.
test.describe('UA14: deploy row detail by keyboard', () => {
  test.use({
    startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_ON: 'up' }, readiness: 'listening' },
  });

  test('Enter opens the deploy detail and Escape closes it', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    const row = page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="failed"]');
    const toggle = row.locator('.row-toggle');
    const p = page.locator('[data-testid="detail-panel"][data-kind="deploy"]');
    await expect(toggle).toHaveAttribute('role', 'button');
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');

    await toggle.focus();
    await page.keyboard.press('Enter');
    await expect(p).toBeVisible();
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');

    await p.locator('[data-testid="detail-tab"]').first().focus();
    await page.keyboard.press('Escape');
    await expect(p).toHaveCount(0);
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await expect(toggle).toBeFocused();

    await page.keyboard.press('Enter');
    await expect(p).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(p).toHaveCount(0);
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  });
});
