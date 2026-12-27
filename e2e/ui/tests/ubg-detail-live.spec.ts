import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';
import { openStackDetail } from '../fixtures/stack-detail';

// Maske BG: an open detail follows the live state (UBG1-UBG9). See docs/dev/e2e-tests.md
// §4.60 and internal/ui/UI_SPEC.md "Expandable panels".
// The health poller runs every second over the stub's scripted state (skipper.setStackHealth); a second stack's roster row proves a snapshot landed before the panel opened.

const healthy = [{ Service: 'app', State: 'running', Health: 'healthy' }];
const degraded = [
  { Service: 'app', State: 'running', Health: 'healthy' },
  { Service: 'db', State: 'running', Health: 'unhealthy' },
];

const panel = (page: Page, stack: string) =>
  page.locator(`[data-testid="detail-panel"][data-stack="${stack}"]`);
const rosterRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);

// markPanel tags the open panel so a check can tell an in-place re-render from a reopen.
async function markPanel(page: Page, stack: string) {
  await panel(page, stack).evaluate((p) => p.setAttribute('data-e2e-mark', '1'));
}

test.describe('Maske BG: an open detail follows the live state', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api'],
      healthPoll: 1,
      initialHealth: { web: healthy, api: healthy },
    },
  });

  // UBG1 — the Stacks detail's Containers tab re-renders on a health change.
  test('UBG1: the open Containers tab shows a health change', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, 'web', 'containers');
    const hp = panel(page, 'web').locator('[data-testid="health-panel"]');
    await expect(hp).toHaveAttribute('data-health', 'healthy');
    await expect(hp.locator('[data-testid="health-service"]')).toHaveCount(1);
    await markPanel(page, 'web');

    skipper.setStackHealth('web', degraded);
    await expect(hp).toHaveAttribute('data-health', 'unhealthy');
    await expect(hp.locator('[data-testid="health-service"]')).toHaveCount(2);
    await expect(panel(page, 'web')).toHaveAttribute('data-e2e-mark', '1');
    await expect(panel(page, 'web')).toHaveAttribute('data-tab', 'containers');
  });

  // UBG3 — a re-render keeps the focus on the tab that had it.
  test('UBG3: a live re-render keeps the focused tab focused', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, 'web', 'containers');
    const hp = panel(page, 'web').locator('[data-testid="health-panel"]');
    await expect(hp).toHaveAttribute('data-health', 'healthy');
    const tab = panel(page, 'web').locator('[data-testid="detail-tab"][data-tab="containers"]');
    await tab.focus();

    skipper.setStackHealth('web', degraded);
    await expect(hp).toHaveAttribute('data-health', 'unhealthy');
    await expect(tab).toBeFocused();
  });

  // UBG4 — a re-render keeps an open container log open in the Logs tab.
  test('UBG4: a live re-render keeps the open container log', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, 'web', 'containers');
    const hp = panel(page, 'web').locator('[data-testid="health-panel"]');
    await expect(hp).toHaveAttribute('data-health', 'healthy');
    await hp.locator('[data-testid="health-service"]').first().locator('[data-testid="clog-btn"]').click();
    const log = page.locator('[data-testid="clog-panel"]');
    await expect(log).toBeVisible();

    skipper.setStackHealth('web', degraded);
    await expect(panel(page, 'web').locator('[data-testid="stack-verdict"]')).toHaveAttribute('data-state', 'not healthy');
    await expect(log).toBeVisible();
    await expect(panel(page, 'web').locator('[data-testid="clog-panel"]')).toHaveCount(1);
  });

  // UBG5 — a re-render leaves the focus on the page panel, not on its selected tab.
  test('UBG5: a live re-render keeps the focused page panel focused', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, 'web');
    const hp = panel(page, 'web').locator('[data-testid="health-panel"]');
    await expect(hp).toHaveAttribute('data-health', 'healthy');
    await expect(panel(page, 'web')).toBeFocused();

    skipper.setStackHealth('web', degraded);
    await expect(hp).toHaveAttribute('data-health', 'unhealthy');
    await expect(panel(page, 'web')).toBeFocused();
  });

  const wrap = (page: Page) => page.getByTestId('clog-panel').locator('[data-clog="wrap"]');

  // UBG7 — the diff answer redraws the deploy detail under an open log.
  test('UBG7: a late diff answer keeps the open log and the focus in it', async ({ page, skipper }) => {
    let answer = () => {};
    const held = new Promise<void>((resolve) => { answer = resolve; });
    await page.route('**/api/events/*/diffs', async (route) => {
      await held;
      return route.continue();
    });
    await page.goto(`${skipper.baseURL}/`);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await page.locator('[data-testid="deploy-row"][data-stack="web"][data-has-diffs="1"] .stack-name').click();
    const detail = panel(page, 'web');
    await detail.locator('.dp-head [data-testid="clog-btn"]').click();
    await wrap(page).focus();

    answer();
    await expect(detail.locator('.dp-subject')).toHaveText('bump web to 1.26');
    await expect(detail.getByTestId('clog-panel')).toHaveCount(1);
    await expect(wrap(page)).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('clog-panel')).toHaveCount(0);
    await expect(detail).toBeVisible();
  });

  // UBG8 — the focus stays on a control of the log in the Logs tab.
  test('UBG8: a live re-render keeps the focus in the log', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, 'web', 'logs');
    await wrap(page).focus();

    skipper.setStackHealth('web', degraded);
    await expect(panel(page, 'web').locator('[data-testid="stack-verdict"]')).toHaveAttribute('data-state', 'not healthy');
    await expect(wrap(page)).toBeFocused();
  });

  // UBG9 — the same when a stacks snapshot rebuilds the rows and the detail.
  test('UBG9: a list rebuild keeps the focus in the log', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, 'web', 'logs');
    await wrap(page).focus();
    await markPanel(page, 'web');

    skipper.setStackImage('api', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(page.locator('[data-testid="detail-panel"][data-e2e-mark]')).toHaveCount(0);
    await expect(panel(page, 'web')).toBeVisible();
    await expect(wrap(page)).toBeFocused();
  });
});

// UBG2 seeds web with no containers, so polls report none until the test scripts one.
test.describe('Maske BG: the deploy detail follows the live state', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api'],
      healthPoll: 1,
      initialHealth: { web: [], api: healthy },
    },
  });

  // UBG2 — the deploy detail gains its Logs action once the stack reports containers.
  test('UBG2: the open deploy detail picks up a health change', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(rosterRow(page, 'api')).toHaveAttribute('data-health', 'healthy');
    await page.locator('[data-testid="deploy-row"][data-stack="web"] .stack-name').first().click();
    const logs = panel(page, 'web').locator('.dp-head [data-testid="clog-btn"]');
    await expect(panel(page, 'web')).toBeVisible();
    await expect(logs).toHaveCount(0);
    await markPanel(page, 'web');

    skipper.setStackHealth('web', healthy);
    await expect(logs).toBeVisible();
    await expect(panel(page, 'web')).toHaveAttribute('data-e2e-mark', '1');
  });

  // UBG6 — the same for the deploy detail's page.
  test('UBG6: a live re-render keeps the focused deploy page focused', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`${skipper.baseURL}/`);
    await expect(rosterRow(page, 'api')).toHaveAttribute('data-health', 'healthy');
    await page.locator('[data-testid="deploy-row"][data-stack="web"] .stack-name').first().click();
    const logs = panel(page, 'web').locator('.dp-head [data-testid="clog-btn"]');
    await expect(panel(page, 'web')).toBeFocused();
    await expect(logs).toHaveCount(0);

    skipper.setStackHealth('web', healthy);
    await expect(logs).toBeVisible();
    await expect(panel(page, 'web')).toBeFocused();
  });
});
