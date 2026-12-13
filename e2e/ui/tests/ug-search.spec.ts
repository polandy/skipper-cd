import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske G: Deploys stack search. See docs/dev/e2e-tests.md §4.8.
// Three startup deploys give three rows to filter; the filter is purely client-side.

test.use({ startOptions: { stacks: ['web', 'api', 'db'] } });

const rows = (page: Page) => page.locator('[data-testid="deploy-row"]');
const visibleRows = (page: Page) => page.locator('[data-testid="deploy-row"]:visible');
const row = (page: Page, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"]`);
const wrap = (page: Page) => page.locator('[data-testid="deploy-filter-wrap"]');
const input = (page: Page) => page.locator('[data-testid="deploy-filter"]');
const emptyNote = (page: Page) => page.locator('[data-testid="deploy-filter-empty"]');
const searchRow = (page: Page) => page.locator('[data-testid="deploy-search"]');

// UG1 — Desktop type-to-search: a printable key reveals the bar and seeds it, filtering rows by stack name; Esc clears, then folds the bar.
test('UG1: typing reveals the filter, narrows the rows, and Esc folds it away', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(rows(page)).toHaveCount(3);

  await expect(wrap(page)).toBeHidden();

  await page.keyboard.type('api');
  await expect(wrap(page)).toBeVisible();
  await expect(input(page)).toBeFocused();
  await expect(input(page)).toHaveValue('api');
  await expect(row(page, 'api')).toBeVisible();
  await expect(row(page, 'web')).toBeHidden();
  await expect(row(page, 'db')).toBeHidden();

  await page.keyboard.press('Escape');
  await expect(input(page)).toHaveValue('');
  await expect(visibleRows(page)).toHaveCount(3);
  await expect(wrap(page)).toBeVisible();

  await page.keyboard.press('Escape');
  await expect(wrap(page)).toBeHidden();
});

// UG2 — A query matching no stack hides every row and shows the "Nothing matches" note with a way out.
test('UG2: a non-matching query shows the empty note', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(rows(page)).toHaveCount(3);

  await page.keyboard.type('zzz');
  await expect(visibleRows(page)).toHaveCount(0);
  await expect(emptyNote(page)).toBeVisible();
  await expect(emptyNote(page).locator('.empty-main')).toHaveText('Nothing matches “zzz”.');
  await expect(emptyNote(page).locator('.empty-q')).toHaveText('zzz');

  // "Clear filters" is the way out: rows return and the note goes.
  await emptyNote(page).locator('[data-empty-action]').click();
  await expect(input(page)).toHaveValue('');
  await expect(visibleRows(page)).toHaveCount(3);
  await expect(emptyNote(page)).toBeHidden();
});

// UG3 — Mobile: the view-options popover carries a desktop-hidden "Search stacks" row that reveals and focuses the filter.
test('UG3: the mobile popover "Search stacks" row reveals and focuses the filter', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(rows(page)).toHaveCount(3);

  await page.locator('[data-testid="view-options-btn"]').click();
  await expect(page.locator('[data-testid="view-options"]')).toHaveClass(/\bopen\b/);
  await expect(searchRow(page)).toBeHidden();
  await page.keyboard.press('Escape');
  await expect(page.locator('[data-testid="view-options"]')).not.toHaveClass(/\bopen\b/);

  await page.setViewportSize({ width: 390, height: 800 });
  await expect(wrap(page)).toBeHidden();
  await page.locator('[data-testid="view-options-btn"]').click();
  await expect(searchRow(page)).toBeVisible();

  await searchRow(page).click();
  await expect(page.locator('[data-testid="view-options"]')).not.toHaveClass(/\bopen\b/);
  await expect(wrap(page)).toBeVisible();
  await expect(input(page)).toBeFocused();

  await page.keyboard.type('db');
  await expect(row(page, 'db')).toBeVisible();
  await expect(row(page, 'web')).toBeHidden();
  await expect(row(page, 'api')).toBeHidden();
});
