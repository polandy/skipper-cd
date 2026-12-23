import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske AB: always-visible, view-aware search trigger (T3.11). See docs/dev/e2e-tests.md §4.29.
// The magnifier opens the same bar as type-to-search and reflects its open state; on Stacks, where the field is always there, it only focuses it.

test.use({ startOptions: { stacks: ['web', 'api', 'db'] } });

const searchBtn = (page: Page) => page.locator('[data-testid="stack-search-btn"]');
const deployWrap = (page: Page) => page.locator('[data-testid="deploy-filter-wrap"]');
const deployInput = (page: Page) => page.locator('[data-testid="deploy-filter"]');
const rosterWrap = (page: Page) => page.locator('[data-testid="roster-filter-wrap"]');
const rosterInput = (page: Page) => page.locator('[data-testid="roster-filter"]');
const viewBtn = (page: Page, view: string) =>
  page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`);

// UAB1 — Deploys: the magnifier is always visible; click reveals and focuses the filter, a second click folds it.
test('UAB1: the header magnifier opens and closes the deploys filter', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(page.locator('[data-testid="deploy-row"]')).toHaveCount(3);

  await expect(searchBtn(page)).toBeVisible();
  await expect(searchBtn(page)).toHaveAttribute('aria-expanded', 'false');
  await expect(deployWrap(page)).toBeHidden();

  await searchBtn(page).click();
  await expect(deployWrap(page)).toBeVisible();
  await expect(deployInput(page)).toBeFocused();
  await expect(searchBtn(page)).toHaveClass(/\bactive\b/);
  await expect(searchBtn(page)).toHaveAttribute('aria-expanded', 'true');

  await page.keyboard.type('api');
  await expect(page.locator('[data-testid="deploy-row"][data-stack="api"]')).toBeVisible();
  await expect(page.locator('[data-testid="deploy-row"][data-stack="web"]')).toBeHidden();

  await searchBtn(page).click();
  await expect(deployWrap(page)).toBeHidden();
  await expect(searchBtn(page)).not.toHaveClass(/\bactive\b/);
  await expect(searchBtn(page)).toHaveAttribute('aria-expanded', 'false');
});

// UAB2 — Stacks: the field is always there; the magnifier focuses it and shows no open state.
test('UAB2: the magnifier focuses the stacks search field', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await viewBtn(page, 'stacks').click();
  await expect(page.locator('[data-testid="roster-row"]')).not.toHaveCount(0);

  await expect(searchBtn(page)).toBeVisible();
  await expect(rosterWrap(page)).toBeVisible();
  await expect(rosterInput(page)).not.toBeFocused();

  await searchBtn(page).click();
  await expect(rosterInput(page)).toBeFocused();
  await expect(searchBtn(page)).not.toHaveClass(/\bactive\b/);
  await expect(searchBtn(page)).not.toHaveAttribute('aria-expanded');

  await searchBtn(page).click();
  await expect(rosterWrap(page)).toBeVisible();
  await expect(rosterInput(page)).toBeFocused();
});

// UAB3 — Logs: the same magnifier opens the in-log search.
test('UAB3: the magnifier opens the in-log search on the Logs view', async ({ page, skipper }) => {
  const logWrap = page.locator('[data-testid="log-filter-wrap"]');
  const logInput = page.locator('[data-testid="log-filter"]');

  await page.goto(`${skipper.baseURL}/`);
  await expect(searchBtn(page)).toBeVisible();
  await viewBtn(page, 'logs').click();
  await expect(searchBtn(page)).toBeVisible();
  await expect(logWrap).toBeHidden();
  await expect(searchBtn(page)).toHaveAttribute('aria-label', 'Search in log');

  await searchBtn(page).click();
  await expect(logWrap).toBeVisible();
  await expect(logInput).toBeFocused();
  await expect(searchBtn(page)).toHaveClass(/\bactive\b/);
  await expect(searchBtn(page)).toHaveAttribute('aria-expanded', 'true');

  await page.keyboard.type('deploy');
  await expect(logInput).toHaveValue('deploy');
  await expect(page.locator('[data-testid="log-line"]:not(.clog-out)')).not.toHaveCount(0);

  await searchBtn(page).click();
  await expect(logWrap).toBeHidden();
  await expect(logInput).toHaveValue('');
  await expect(searchBtn(page)).not.toHaveClass(/\bactive\b/);

  await viewBtn(page, 'deploys').click();
  await expect(searchBtn(page)).toBeVisible();
  await expect(searchBtn(page)).toHaveAttribute('aria-label', 'Search stacks');
  await searchBtn(page).click();
  await expect(deployWrap(page)).toBeVisible();
});

// UAB4 — Type-to-search still works and the magnifier reflects a bar opened by typing.
test('UAB4: type-to-search still reveals the bar and the magnifier shows open', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(page.locator('[data-testid="deploy-row"]')).toHaveCount(3);

  await expect(deployWrap(page)).toBeHidden();
  await page.keyboard.type('db');
  await expect(deployWrap(page)).toBeVisible();
  await expect(deployInput(page)).toHaveValue('db');
  await expect(searchBtn(page)).toHaveClass(/\bactive\b/);
  await expect(searchBtn(page)).toHaveAttribute('aria-expanded', 'true');

  await page.keyboard.press('Escape'); // clears "db"
  await page.keyboard.press('Escape'); // folds away
  await expect(deployWrap(page)).toBeHidden();
  await expect(searchBtn(page)).not.toHaveClass(/\bactive\b/);
});
