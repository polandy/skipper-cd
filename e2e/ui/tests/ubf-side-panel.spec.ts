import { test, expect } from '../fixtures/test';
import type { Locator, Page } from '@playwright/test';
import { coversViewport } from '../fixtures/stack-detail';

// Maske BF: the detail panel beside the list on a wide screen (UBF1-UBF8, ADR-0073). See
// docs/dev/e2e-tests.md §4.59 and internal/ui/UI_SPEC.md "Detail placement".

const WIDE = { width: 1280, height: 800 };
const NARROW = { width: 1100, height: 800 };
const PHONE = { width: 390, height: 700 };
const MANY = Array.from({ length: 14 }, (_, i) => `s${String(i + 1).padStart(2, '0')}`);

const deployRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"]`).first();
const rosterRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);
const panel = (page: Page, stack: string) =>
  page.locator(`[data-testid="detail-panel"][data-stack="${stack}"]`);
const sidePanels = (page: Page, view: string) =>
  page.locator(`[data-testid="detail-side"][data-detail-view="${view}"] [data-testid="detail-panel"]`);

// besideList reports whether the panel's left edge lies right of the row's right edge.
async function besideList(page: Page, stack: string, row: Locator): Promise<boolean> {
  const p = await panel(page, stack).boundingBox();
  const r = await row.boundingBox();
  return !!p && !!r && p.x >= r.x + r.width;
}

test.describe('Maske BF: the detail panel beside the list', () => {
  test.use({ startOptions: { stacks: ['web', 'api'] } });

  // UBF1 — wide: the detail opens in the side column; rows keep name and status only.
  test('UBF1: at 1280 px the deploy detail opens beside the list', async ({ page, skipper }) => {
    await page.setViewportSize(WIDE);
    await page.goto(`${skipper.baseURL}/`);
    const row = deployRow(page, 'web');
    await expect(row.locator('[data-testid="time-cell"]')).toBeVisible();

    await row.locator('.stack-name').click();
    await expect(sidePanels(page, 'deploys')).toHaveCount(1);
    expect(await besideList(page, 'web', row)).toBe(true);
    await expect(row.locator('.status-cell')).toBeVisible();
    await expect(row.locator('[data-testid="time-cell"]')).toBeHidden();

    await panel(page, 'web').locator('[data-testid="detail-close"]').click();
    await expect(panel(page, 'web')).toHaveCount(0);
    await expect(row.locator('[data-testid="time-cell"]')).toBeVisible();
  });

  // UBF2 — below 1200 px the detail is a page over the list, with Back.
  test('UBF2: at 1100 px the deploy detail opens as a page with Back', async ({ page, skipper }) => {
    await page.setViewportSize(NARROW);
    await page.goto(`${skipper.baseURL}/`);
    const row = deployRow(page, 'web');
    await row.locator('.stack-name').click();
    await expect(sidePanels(page, 'deploys')).toHaveCount(1);
    expect(await coversViewport(page, 'web')).toBe(true);
    await expect(panel(page, 'web').locator('[data-testid="detail-close"]')).toBeHidden();

    await panel(page, 'web').locator('[data-testid="detail-back"]').click();
    await expect(panel(page, 'web')).toHaveCount(0);
    await expect(row.locator('.row-toggle')).toBeFocused();
  });

  // UBF3 — the Stacks view follows the same placement.
  test('UBF3: at 1280 px the Stacks detail opens beside the roster', async ({ page, skipper }) => {
    await page.setViewportSize(WIDE);
    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
    const row = rosterRow(page, 'api');
    await row.click();
    await expect(sidePanels(page, 'stacks').and(panel(page, 'api'))).toHaveCount(1);
    expect(await besideList(page, 'api', row)).toBe(true);
    await expect(page.locator('.roster-list-header')).toBeHidden();
    await expect(row.locator('.roster-when')).toBeVisible();
    await expect(row.locator('[data-testid="status-badge"]')).toBeHidden();
  });

  // UBF4 — a resize across the breakpoint moves the open detail, never closes it.
  test('UBF4: a resize moves the open detail between column and page', async ({ page, skipper }) => {
    await page.setViewportSize(WIDE);
    await page.goto(`${skipper.baseURL}/`);
    const row = deployRow(page, 'web');
    await row.locator('.stack-name').click();
    await expect(sidePanels(page, 'deploys')).toHaveCount(1);
    expect(await coversViewport(page, 'web')).toBe(false);

    await page.setViewportSize(NARROW);
    await expect(panel(page, 'web')).toBeFocused();
    expect(await coversViewport(page, 'web')).toBe(true);
    await expect(row).toHaveClass(/audit-open/);
    for (const size of [{ width: 360, height: 800 }, { width: 390, height: 844 }, { width: 1194, height: 834 }]) {
      await page.setViewportSize(size);
      const sideways = await page.evaluate(() => {
        const root = document.documentElement;
        const past = [...document.querySelectorAll<HTMLElement>('.detail-side .dp-head *')].filter(
          (el) => el.getClientRects().length > 0 && el.getBoundingClientRect().right > root.clientWidth + 0.5,
        );
        return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
      });
      expect(sideways, `deploy page at ${size.width}`).toEqual({ page: 0, past: [] });
    }

    await page.setViewportSize(WIDE);
    expect(await coversViewport(page, 'web')).toBe(false);
    await expect(row).toHaveClass(/audit-open/);
  });

  // UBF5 — the side panel keeps the inline controls: Escape closes and refocuses the toggle, Jump reaches Stacks.
  test('UBF5: Jump and Escape work from the side panel', async ({ page, skipper }) => {
    await page.setViewportSize(WIDE);
    await page.goto(`${skipper.baseURL}/`);
    const row = deployRow(page, 'web');
    const toggle = row.locator('.row-toggle');
    await toggle.click();
    await panel(page, 'web').locator('[data-testid="detail-close"]').focus();
    await page.keyboard.press('Escape');
    await expect(panel(page, 'web')).toHaveCount(0);
    await expect(toggle).toBeFocused();

    await toggle.click();
    await panel(page, 'web').locator('[data-testid="jump-btn"]').click();
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
    await expect(sidePanels(page, 'stacks').and(panel(page, 'web'))).toHaveCount(1);
  });

  // UBF6 — a detail hidden with its filtered-out row stays hidden below 1200 px until the filter clears.
  test('UBF6: a filtered-out detail stays hidden on the page width until the filter clears', async ({
    page,
    skipper,
  }) => {
    await page.setViewportSize(WIDE);
    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
    await rosterRow(page, 'api').click();
    await page.locator('[data-testid="roster-filter"]').fill('web');
    await expect(panel(page, 'api')).toBeHidden();

    await page.setViewportSize(NARROW);
    await expect(rosterRow(page, 'web')).toBeVisible();
    await expect(panel(page, 'api')).toBeHidden();

    await page.locator('[data-testid="roster-filter"]').fill('');
    await expect(panel(page, 'api')).toBeVisible();
    expect(await coversViewport(page, 'api')).toBe(true);
  });
});

test.describe('Maske BF: the detail panel as a phone sheet', () => {
  test.use({ startOptions: { stacks: MANY } });

  // UBF7 — the Stacks detail opens as a sheet; the page keeps its scroll and closing lands on the same spot.
  test('UBF7: on a phone the Stacks detail is a sheet and close keeps the scroll', async ({ page, skipper }) => {
    await page.setViewportSize(PHONE);
    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
    const row = rosterRow(page, 's12');
    await row.scrollIntoViewIfNeeded();
    const scrolled = await page.evaluate(() => scrollY);
    expect(scrolled).toBeGreaterThan(0);

    await row.click();
    await expect(sidePanels(page, 'stacks').and(panel(page, 's12'))).toHaveCount(1);
    expect(await coversViewport(page, 's12')).toBe(true);
    await page.mouse.wheel(0, 2000);
    await page.mouse.wheel(0, -4000);
    expect(await page.evaluate(() => scrollY)).toBe(scrolled);

    await panel(page, 's12').locator('[data-testid="detail-back"]').click();
    await expect(panel(page, 's12')).toHaveCount(0);
    await expect(row).toBeInViewport();
    expect(await page.evaluate(() => scrollY)).toBe(scrolled);
  });

  // UBF8 — the Deploys detail takes the same sheet and the focus; Escape closes and refocuses the toggle.
  test('UBF8: on a phone the deploy sheet takes the focus and closes on Escape', async ({ page, skipper }) => {
    await page.setViewportSize(PHONE);
    await page.goto(`${skipper.baseURL}/`);
    const row = deployRow(page, 's01');
    const toggle = row.locator('.row-toggle');
    await toggle.click();
    await expect(sidePanels(page, 'deploys')).toHaveCount(1);
    expect(await coversViewport(page, 's01')).toBe(true);
    await expect(panel(page, 's01')).toBeFocused();

    await page.keyboard.press('Escape');
    await expect(panel(page, 's01')).toHaveCount(0);
    await expect(toggle).toBeFocused();
  });
});
