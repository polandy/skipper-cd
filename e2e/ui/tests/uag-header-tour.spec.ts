import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske AG: first-run header tour (T3.15). See docs/dev/e2e-tests.md §4.34.
// Gated on localStorage headerTourSeen with no timers, so shown/dismissed are deterministic.

// Opt out of the global seed: the tour needs a genuinely fresh browser.
test.use({ startOptions: { stacks: ['web', 'api'] }, seedTourSeen: false });

const banner = (page: Page) => page.locator('[data-testid="header-tour"]');
const dismiss = (page: Page) => page.locator('[data-testid="header-tour-dismiss"]');
const caption = (page: Page, text: string) => page.locator('.ht-lbl', { hasText: text });
const seen = (page: Page) => page.evaluate(() => localStorage.getItem('headerTourSeen'));

// UAG1 — A fresh browser shows the banner and captions; <html> is not marked seen.
test('UAG1: a fresh browser shows the banner and control captions', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(page.locator('[data-testid="deploy-row"]')).toHaveCount(2);

  await expect(banner(page)).toBeVisible();
  // The view switch has no caption: its buttons already carry labels at this width.
  await expect(caption(page, 'Autosync')).toBeVisible();
  await expect(caption(page, 'Theme')).toBeVisible();
  await expect(page.locator('.ht-lbl', { hasText: 'Deploys' })).toHaveCount(0);
  await expect(page.locator('html')).not.toHaveClass(/\bheader-tour-seen\b/);
});

// UAG2 — "Got it" ends the tour, persists, and survives a reload.
test('UAG2: Got it dismisses the tour and it stays gone after reload', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(banner(page)).toBeVisible();

  await dismiss(page).click();
  await expect(banner(page)).toBeHidden();
  await expect(caption(page, 'Autosync')).toBeHidden();
  await expect(page.locator('html')).toHaveClass(/\bheader-tour-seen\b/);
  expect(await seen(page)).toBe('1');

  await page.reload();
  await expect(page.locator('[data-testid="deploy-row"]')).toHaveCount(2);
  await expect(banner(page)).toBeHidden();
  await expect(caption(page, 'Autosync')).toBeHidden();
});

// UAG3 — Esc also dismisses, and focus returns to the active view control.
test('UAG3: Esc dismisses the tour and returns focus to the header', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(banner(page)).toBeVisible();

  await page.keyboard.press('Escape');
  await expect(banner(page)).toBeHidden();
  expect(await seen(page)).toBe('1');
  await expect(page.locator('[data-testid="view-toggle"] button.active')).toBeFocused();
});

// UAG4 — A returning browser never shows the tour, not even for a frame (pre-paint class).
test('UAG4: a returning browser never shows the tour', async ({ page, skipper }) => {
  await page.addInitScript(() => localStorage.setItem('headerTourSeen', '1'));
  await page.goto(`${skipper.baseURL}/`);
  await expect(page.locator('[data-testid="deploy-row"]')).toHaveCount(2);

  await expect(page.locator('html')).toHaveClass(/\bheader-tour-seen\b/);
  await expect(banner(page)).toBeHidden();
  await expect(caption(page, 'Autosync')).toBeHidden();
});

// UAG5 — On the compact ≤700px header the tour is suppressed and not marked seen, so a wider viewport later still shows it.
test('UAG5: the tour is suppressed on the compact mobile header', async ({ page, skipper }) => {
  await page.setViewportSize({ width: 375, height: 720 });
  await page.goto(`${skipper.baseURL}/`);
  await expect(page.locator('[data-testid="deploy-row"]')).toHaveCount(2);

  await expect(banner(page)).toBeHidden();
  await expect(caption(page, 'Autosync')).toBeHidden();
  await expect(page.locator('html')).not.toHaveClass(/\bheader-tour-seen\b/);
  expect(await seen(page)).toBeNull();

  await page.setViewportSize({ width: 1280, height: 720 });
  await expect(banner(page)).toBeVisible();
  await expect(caption(page, 'Autosync')).toBeVisible();
});
