import { test, expect } from '../fixtures/test';
import type { Locator, Page } from '@playwright/test';

// Maske AC: view-toggle active bar + options caret (T3.12). See docs/dev/e2e-tests.md §4.30.
// The bar (::before) marks the active view on every view; the caret (.vt-caret) only where an options popover exists. Computed-style only.

const viewBtn = (page: Page, view: string) =>
  page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`);
const options = (page: Page) => page.locator('[data-testid="view-options"]');
const caret = (page: Page, view: string) => viewBtn(page, view).locator('.vt-caret');

const bar = (btn: Locator, prop: 'content' | 'height') =>
  btn.evaluate((el, p) => getComputedStyle(el, '::before')[p as never], prop);
const opacity = (el: Locator) =>
  el.evaluate((n) => parseFloat(getComputedStyle(n).opacity));
const transform = (el: Locator) =>
  el.evaluate((n) => getComputedStyle(n).transform);

// UAC1 — The active view button shows bar and caret; inactive buttons show neither.
test('UAC1: the active view shows the bar and the caret; inactive views show neither', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);

  expect(await bar(viewBtn(page, 'deploys'), 'content')).not.toBe('none');
  expect(await bar(viewBtn(page, 'deploys'), 'height')).toBe('3px');
  expect(await opacity(caret(page, 'deploys'))).toBeGreaterThan(0.5);

  expect(await bar(viewBtn(page, 'stacks'), 'content')).toBe('none');
  expect(await opacity(caret(page, 'stacks'))).toBe(0);
});

// UAC2 — Logs shows the bar but no caret (no popover); the caret gate is Logs-specific, not "non-deploys".
test('UAC2: Logs shows the bar but no caret; Stacks shows both', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  await viewBtn(page, 'logs').click();
  await expect(viewBtn(page, 'logs')).toHaveClass(/\bactive\b/);
  expect(await bar(viewBtn(page, 'logs'), 'content')).not.toBe('none');
  await expect(caret(page, 'logs')).toHaveCount(0);

  await viewBtn(page, 'stacks').click();
  await expect(viewBtn(page, 'stacks')).toHaveClass(/\bactive\b/);
  expect(await bar(viewBtn(page, 'stacks'), 'content')).not.toBe('none');
  expect(await opacity(caret(page, 'stacks'))).toBeGreaterThan(0.5);
});

// UAC3 — The caret flips up while the popover is open; awaits aria-expanded and disables the transition so the read never lands mid-tween.
test('UAC3: the caret flips while the popover is open', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  const deploys = viewBtn(page, 'deploys');

  await page.addStyleTag({ content: '.vt-caret { transition: none !important; }' });

  expect(await transform(caret(page, 'deploys'))).toMatch(/^matrix\(1,/);

  await deploys.click();
  await expect(options(page)).toBeVisible();
  await expect(deploys).toHaveAttribute('aria-expanded', 'true');
  expect(await transform(caret(page, 'deploys'))).toMatch(/^matrix\(-1,/);

  await deploys.click();
  await expect(options(page)).toBeHidden();
  await expect(deploys).toHaveAttribute('aria-expanded', 'false');
  expect(await transform(caret(page, 'deploys'))).toMatch(/^matrix\(1,/);
});

// UAC4 — aria-expanded stays honest across a view switch (no stale "true" on the inactive button).
test('UAC4: switching views leaves no button stuck aria-expanded', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  const deploys = viewBtn(page, 'deploys');
  const stacks = viewBtn(page, 'stacks');

  await deploys.click();
  await expect(deploys).toHaveAttribute('aria-expanded', 'true');

  await stacks.click();
  await expect(options(page)).toBeHidden();
  await expect(deploys).toHaveAttribute('aria-expanded', 'false');
  await expect(stacks).toHaveAttribute('aria-expanded', 'false');
});
