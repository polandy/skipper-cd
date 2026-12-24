import { test, expect } from '../fixtures/test';
import type { Locator, Page } from '@playwright/test';

// Maske AC: view-toggle active bar + the options button beside the tabs (T3.12). See docs/dev/e2e-tests.md §4.30.
// The bar (::before) marks the active view on every view; the tabs only navigate, the options popover has its own button. Computed-style only.

const viewBtn = (page: Page, view: string) =>
  page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`);
const options = (page: Page) => page.locator('[data-testid="view-options"]');
const optionsBtn = (page: Page) => page.locator('[data-testid="view-options-btn"]');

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

// UAC2 — Logs shows the bar but no options button (no popover, switcher off); Stacks shows both.
test('UAC2: Logs shows the bar but no options button; Stacks shows both', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  await viewBtn(page, 'logs').click();
  await expect(viewBtn(page, 'logs')).toHaveClass(/\bactive\b/);
  expect(await bar(viewBtn(page, 'logs'), 'content')).not.toBe('none');
  await expect(optionsBtn(page)).toBeHidden();

  await viewBtn(page, 'stacks').click();
  await expect(viewBtn(page, 'stacks')).toHaveClass(/\bactive\b/);
  expect(await bar(viewBtn(page, 'stacks'), 'content')).not.toBe('none');
  await expect(optionsBtn(page)).toBeVisible();
});

// UAC3 — The options button's aria-expanded follows the popover; clicking the active tab does not open it.
test('UAC3: aria-expanded on the options button follows the popover', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  await expect(optionsBtn(page)).toHaveAttribute('aria-expanded', 'false');
  await viewBtn(page, 'deploys').click();
  await expect(options(page)).toBeHidden();

  await optionsBtn(page).click();
  await expect(options(page)).toBeVisible();
  await expect(optionsBtn(page)).toHaveAttribute('aria-expanded', 'true');

  await optionsBtn(page).click();
  await expect(options(page)).toBeHidden();
  await expect(optionsBtn(page)).toHaveAttribute('aria-expanded', 'false');
});

// UAC4 — A view switch closes the popover and leaves aria-expanded honest.
test('UAC4: switching views closes the popover and resets aria-expanded', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  await optionsBtn(page).click();
  await expect(optionsBtn(page)).toHaveAttribute('aria-expanded', 'true');

  await viewBtn(page, 'stacks').click();
  await expect(options(page)).toBeHidden();
  await expect(optionsBtn(page)).toHaveAttribute('aria-expanded', 'false');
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
