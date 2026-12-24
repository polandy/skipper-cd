import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

test.use({ seedParkedOpen: true });

// Maske AJ: the roster's change-detection panel. See docs/dev/e2e-tests.md §4.37.
// The Triggers tab answers "why did nothing happen": which inputs are watched and the commit nothing changed since.
// Behaviour-only; lead-line phrasing is covered by the app-helpers unit layer (`watchedSummary`).

const stacksBtn = (page: Page) =>
  page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const row = (page: Page, stack: string) =>
  page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);
const watched = (page: Page) => page.locator('[data-testid="watched-panel"]');
const lead = (page: Page) => page.locator('[data-testid="watched-lead"]');
const files = (page: Page) => page.locator('[data-testid="watched-file"]');

test.use({
  startOptions: {
    stacks: ['api', 'wip'],
    discovery: {
      repoConfig: 'stacks:\n  wip:\n    disabled: true\n',
      disabled: ['wip'],
    },
  },
});

// UAJ1 — a deployed stack names its watched inputs and the commit unchanged since, on the Triggers tab (a clean stack has no Containers tab).
test('UAJ1: a deployed stack shows what is watched and since which commit', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();

  await row(page, 'api').click();
  const panel = page.locator('[data-testid="detail-panel"][data-stack="api"]');
  await expect(panel).toHaveAttribute('data-tab', 'triggers');
  await expect(panel.locator('[data-testid="watched-panel"]')).toHaveCount(1);
  await expect(watched(page)).toHaveAttribute('data-watched-for', 'api');
  await expect(page.locator('[data-testid="audit-panel"]')).toHaveCount(0);

  // The startup deploy has no prior commit, so the reference is the deploy itself.
  await expect(lead(page)).toContainText(/^Unchanged since the last deploy\./);

  // The compose file is listed repo-relative, not as the clone's absolute path.
  await expect(files(page)).not.toHaveCount(0);
  const first = await files(page).first().textContent();
  expect(first).toContain('docker-compose.yml');
  expect(first!.startsWith('/')).toBe(false);

  // The hashed config sits under a synthetic key: its own prose entry, never a path in the file list.
  await expect(page.locator('[data-testid="watched-config"]')).toHaveCount(1);
  for (const text of await files(page).allTextContents()) {
    expect(text).not.toContain('skipper.yaml');
  }

  await row(page, 'api').click();
  await expect(watched(page)).toHaveCount(0);
});

// UAJ1b — after a pushed change deploys, the lead names the commit its inputs have not changed since.
test('UAJ1b: after a deployed change the lead names the commit', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  // Only a push-driven deploy carries a commit. Let the startup deploy settle first, or the change is swept into the run in flight; row counts are the seam.
  const deployed = page.locator('[data-testid="deploy-row"][data-stack="api"][data-status="success"]');
  await expect(deployed).toHaveCount(1);

  skipper.setStackImage('api', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  // The second success row is the pushed deploy, and signals the `stacks` snapshot was republished.
  await expect(deployed).toHaveCount(2);

  await stacksBtn(page).click();
  await row(page, 'api').click();
  await expect(lead(page)).toContainText(/^Unchanged since [0-9a-f]{7}\./);
});

// UAJ2 — a parked stack is not watched, and the panel says so.
test('UAJ2: a parked stack reports that nothing is watched', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();

  await row(page, 'wip').click();
  await expect(watched(page)).toHaveCount(1);
  await expect(lead(page)).toContainText('Parked');
  await expect(files(page)).toHaveCount(0);
});

// UAJ3 — the panel obeys the roster search filter: a filtered-out row takes its expand card with it.
test('UAJ3: the panel hides with its row under an active filter', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();

  await row(page, 'api').click();
  await expect(watched(page)).toBeVisible();

  await page.locator('[data-testid="stack-search-btn"]').click();
  await page.locator('[data-testid="roster-filter"]').fill('wip');
  await expect(watched(page)).toBeHidden();

  await page.locator('[data-testid="roster-filter"]').fill('');
  await expect(watched(page)).toBeVisible();
});
