import { test, expect } from '../fixtures/test';
import type { Locator, Page } from '@playwright/test';

// Maske AC: view-toggle active bar + More beside them (T3.12). See docs/dev/e2e-tests.md §4.30.
// The bar (::before) marks the active view on every view; the tabs only navigate, More has its own button. Computed-style only.

const viewBtn = (page: Page, view: string) =>
  page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`);
const options = (page: Page) => page.locator('[data-testid="view-options"]');
const moreBtn = (page: Page) => page.locator('[data-testid="more-btn"]');

const bar = (btn: Locator, prop: 'content' | 'height') =>
  btn.evaluate((el, p) => getComputedStyle(el, '::before')[p as never], prop);

// UAC1 — The active view button shows the bar; inactive buttons show none, and no tab carries a popover cue.
test('UAC1: the active view shows the bar; inactive views show none; tabs carry no popover cue', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);

  expect(await bar(viewBtn(page, 'deploys'), 'content')).not.toBe('none');
  expect(await bar(viewBtn(page, 'deploys'), 'height')).toBe('3px');
  expect(await bar(viewBtn(page, 'stacks'), 'content')).toBe('none');
  await expect(page.locator('[data-testid="view-toggle"] [aria-haspopup]')).toHaveCount(0);
  await expect(page.locator('[data-testid="view-toggle"] [aria-expanded]')).toHaveCount(0);
});

// UAC2 — Logs and Stacks both show the bar and More.
test('UAC2: Logs and Stacks both show the bar and More', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  await viewBtn(page, 'logs').click();
  await expect(viewBtn(page, 'logs')).toHaveClass(/\bactive\b/);
  expect(await bar(viewBtn(page, 'logs'), 'content')).not.toBe('none');
  await expect(moreBtn(page)).toBeVisible();

  await viewBtn(page, 'stacks').click();
  await expect(viewBtn(page, 'stacks')).toHaveClass(/\bactive\b/);
  expect(await bar(viewBtn(page, 'stacks'), 'content')).not.toBe('none');
  await expect(moreBtn(page)).toBeVisible();
});

// UAC3 — More's aria-expanded follows the popover; clicking the active tab does not open it.
test('UAC3: aria-expanded on More follows the popover', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  await expect(moreBtn(page)).toHaveAttribute('aria-expanded', 'false');
  await viewBtn(page, 'deploys').click();
  await expect(options(page)).toBeHidden();

  await moreBtn(page).click();
  await expect(options(page)).toBeVisible();
  await expect(moreBtn(page)).toHaveAttribute('aria-expanded', 'true');

  await moreBtn(page).click();
  await expect(options(page)).toBeHidden();
  await expect(moreBtn(page)).toHaveAttribute('aria-expanded', 'false');
});

// UAC4 — A view switch closes the popover and leaves aria-expanded honest.
test('UAC4: switching views closes the popover and resets aria-expanded', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  await moreBtn(page).click();
  await expect(moreBtn(page)).toHaveAttribute('aria-expanded', 'true');

  await viewBtn(page, 'stacks').click();
  await expect(options(page)).toBeHidden();
  await expect(moreBtn(page)).toHaveAttribute('aria-expanded', 'false');
});

// UAC5 — every view carries one visually hidden h1 naming it, kept in step on a view switch.
test('UAC5: the hidden view title follows the active view', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  const title = page.locator('h1[data-testid="view-title"]');

  await expect(title).toHaveCount(1);
  await expect(title).toHaveText('Activity');
  for (const [view, text] of [
    ['stacks', 'Stacks'],
    ['logs', 'Log'],
    ['deploys', 'Activity'],
  ]) {
    await page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`).click();
    await expect(title).toHaveText(text);
  }
});
