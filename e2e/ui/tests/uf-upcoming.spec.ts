import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';
import type { Skipper } from '../fixtures/harness';

// Maske F: Upcoming-deploys look-ahead. See docs/dev/e2e-tests.md §4.7.
// Three stacks pushed together under a held `up` on web: the `upcoming` snapshot is [api, db], driven by the real backend.

test.use({ startOptions: { stacks: ['web', 'api', 'db'] } });

const indicator = (page: Page) => page.locator('[data-testid="deploy-indicator"]');
const runDrawer = (page: Page) => page.locator('[data-testid="run-drawer"]');

// heldRun pushes a change to all three stacks under a held `up`; returns once the indicator shows web deploying and [api, db] upcoming.
async function heldRun(page: Page, skipper: Skipper) {
  skipper.hold();
  skipper.setStackImage('web', '1.26');
  skipper.setStackImage('api', '1.26');
  skipper.setStackImage('db', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(indicator(page)).toHaveAttribute('aria-label', 'deploying web · next api, db');
}

// UF1 — Look-ahead trail: the indicator names the active stack and `deploy-next` the upcoming ones; `aria-label` mirrors both for mobile.
test('UF1: the indicator shows the active stack and the upcoming trail', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(indicator(page)).toHaveAttribute('aria-label', 'idle');

  await heldRun(page, skipper);

  const trail = page.locator('[data-testid="deploy-next"]');
  await expect(trail).toBeVisible();
  await expect(trail).toContainText('api');
  await expect(trail).toContainText('db');

  skipper.release();
  await expect(indicator(page)).toHaveAttribute('aria-label', 'idle');
  await expect(trail).toBeHidden();
});

// UF2 — Run panel: opens from the indicator while a run is active, lists the run in deploy order, closes when it ends.
test('UF2: clicking the indicator opens the run panel with the ordered run', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);

  await indicator(page).click();
  await expect(runDrawer(page)).not.toHaveClass(/open/);

  await heldRun(page, skipper);

  await indicator(page).click();
  await expect(runDrawer(page)).toHaveClass(/open/);

  const webRow = runDrawer(page).locator('.run-row[data-stack="web"]');
  await expect(webRow).toHaveClass(/active/);
  await expect(webRow).toContainText('deploying now');
  await expect(runDrawer(page).locator('.run-row[data-stack="api"]')).toContainText('next');
  await expect(runDrawer(page).locator('.run-row[data-stack="db"]')).toBeVisible();

  skipper.release();
  await expect(indicator(page)).toHaveAttribute('aria-label', 'idle');
  await expect(runDrawer(page)).not.toHaveClass(/open/);
});

// UF3 — Mobile: the header is glyph-only and upcoming stacks collapse to a `+N` chip; names stay in the panel and aria.
test('UF3: the trail collapses to a +N count chip on mobile', async ({ page, skipper }) => {
  await page.setViewportSize({ width: 390, height: 800 });
  await page.goto(`${skipper.baseURL}/`);

  await heldRun(page, skipper);

  const count = page.locator('[data-testid="deploy-count"]');
  await expect(count).toBeVisible();
  await expect(count).toHaveText('+2');
  await expect(page.locator('[data-testid="deploy-next"]')).toBeHidden();

  skipper.release();
  await expect(indicator(page)).toHaveAttribute('aria-label', 'idle');
  await expect(count).toBeHidden();
});
