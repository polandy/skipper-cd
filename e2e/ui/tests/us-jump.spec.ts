import { test, expect } from '../fixtures/test';
import type { Page, Locator } from '@playwright/test';

// Maske S: cross-view stack jump. See docs/dev/e2e-tests.md §4.20.
// The jump-btn in a deploy detail's head switches to Stacks, lands on the one roster row and opens its detail. Behaviour-only (no snapshot).

const stacksBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const deployRows = (page: Page, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"]`);
const rosterRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);
const jumpBtnIn = (row: Locator) => row.locator('[data-testid="jump-btn"]');
const detailPanel = (page: Page, stack: string) =>
  page.locator(`[data-testid="stacks-view"] [data-testid="detail-panel"][data-stack="${stack}"]`);
const deployPanel = (page: Page, stack: string) =>
  page.locator(`[data-testid="detail-panel"][data-kind="deploy"][data-stack="${stack}"]`);
// Rows carry no controls: open the row's detail first, the jump is in its head.
async function deployJump(page: Page, stack: string): Promise<Locator> {
  await deployRows(page, stack).first().locator('.stack-name').click();
  return jumpBtnIn(deployPanel(page, stack));
}

test.describe('cross-view jump', () => {
  test.use({ startOptions: { stacks: ['api', 'web'] } });

  // US1 — a deploy detail's jump switches to Stacks, lands on the stack's roster row (flashed via .jump-target) with its detail open.
  test('US1: Deploys -> Stacks jump lands on and flashes the roster row', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await (await deployJump(page, 'api')).click();

    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
    await expect(page.locator('[data-testid="deploys-table"]')).toBeHidden();
    await expect(stacksBtn(page)).toHaveClass(/active/);

    const target = rosterRow(page, 'api');
    await expect(target).toBeVisible();
    await expect(target).toHaveClass(/jump-target/);
    await expect(detailPanel(page, 'api')).toBeVisible();
    // The flash is temporary, not persisted state like audit-open.
    await expect(target).not.toHaveClass(/jump-target/, { timeout: 3000 });
  });

  // US5 — a leftover search filter in the target view must not leave the landing row `.filtered-out`.
  test('US5: a leftover filter does not hide the landing row', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();

    // Wait for the rows: type-to-search ignores keys until a row exists (`!hasRows`), so typing early drops the first key — the US5 flake.
    await expect(rosterRow(page, 'api')).toBeVisible();
    await page.keyboard.type('web');
    await expect(page.locator('[data-testid="roster-filter"]')).toHaveValue('web');
    await expect(rosterRow(page, 'api')).toBeHidden();
    await page.locator('[data-testid="view-toggle"] button[data-view="deploys"]').click();

    await (await deployJump(page, 'api')).click();
    await expect(rosterRow(page, 'api')).toBeVisible();
    await expect(rosterRow(page, 'api')).toHaveClass(/jump-target/);
    await expect(page.locator('[data-testid="roster-filter"]')).toHaveValue('');
  });
});
