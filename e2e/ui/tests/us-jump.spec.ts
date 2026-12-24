import { test, expect } from '../fixtures/test';
import type { Page, Locator } from '@playwright/test';

test.use({ seedParkedOpen: true });

// Maske S: cross-view stack jump. See docs/dev/e2e-tests.md §4.20.
// The jump-btn in a detail panel's head switches Deploys <-> Stacks: Deploys -> Stacks lands on the one roster row and opens its detail; Stacks -> Deploys lands on the newest deploy row. Behaviour-only (no snapshot).

const deploysBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="deploys"]');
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
async function rosterJump(page: Page, stack: string): Promise<Locator> {
  await rosterRow(page, stack).click();
  return jumpBtnIn(detailPanel(page, stack));
}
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

  // US2 — a roster row's jump switches to Deploys and lands on the newest row for that stack.
  test('US2: Stacks -> Deploys jump lands on the newest row, not an older one', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackImage('api', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(deployRows(page, 'api')).toHaveCount(2);
    await expect(deployRows(page, 'api').first()).toHaveAttribute('data-status', 'success');

    await stacksBtn(page).click();
    await (await rosterJump(page, 'api')).click();

    await expect(page.locator('[data-testid="deploys-table"]')).toBeVisible();
    await expect(deploysBtn(page)).toHaveClass(/active/);
    await expect(deployRows(page, 'api').first()).toHaveClass(/jump-target/);
    await expect(deployRows(page, 'api').nth(1)).not.toHaveClass(/jump-target/);
  });

  // US3 — a jump only switches views: its detail panel stays open with its tab unchanged.
  test('US3: the jump leaves the panel it sits in open', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await (await deployJump(page, 'api')).click();
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
    await expect(deployPanel(page, 'api')).toHaveCount(1);

    await jumpBtnIn(detailPanel(page, 'api')).click();
    await expect(page.locator('[data-testid="deploys-table"]')).toBeVisible();
    await expect(deployPanel(page, 'api')).toBeVisible();
    await expect(detailPanel(page, 'api')).toHaveCount(1);
    await expect(detailPanel(page, 'api')).toHaveAttribute('data-tab', 'triggers');
    await stacksBtn(page).click();
    await expect(detailPanel(page, 'api')).toBeVisible();
  });

  // US5 — a leftover search filter in the target view must not leave the landing row `.filtered-out`; checked both directions.
  test('US5: a leftover filter in the target view does not hide the landing row', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);

    // Wait for the rows: type-to-search ignores keys until a row exists (`!hasRows`), so typing early drops the first key — the US5 flake.
    await expect(deployRows(page, 'api').first()).toBeVisible();
    await page.keyboard.type('web');
    await expect(page.locator('[data-testid="deploy-filter"]')).toHaveValue('web');
    await expect(deployRows(page, 'api').first()).toBeHidden();
    await stacksBtn(page).click();

    await (await rosterJump(page, 'api')).click();
    await expect(deployRows(page, 'api').first()).toBeVisible();
    await expect(deployRows(page, 'api').first()).toHaveClass(/jump-target/);
    await expect(page.locator('[data-testid="deploy-filter"]')).toHaveValue('');

    await stacksBtn(page).click();
    await expect(rosterRow(page, 'api')).toBeVisible();
    await page.keyboard.type('web');
    await expect(page.locator('[data-testid="roster-filter"]')).toHaveValue('web');
    await expect(rosterRow(page, 'api')).toBeHidden();
    await deploysBtn(page).click();

    await (await deployJump(page, 'api')).click();
    await expect(rosterRow(page, 'api')).toBeVisible();
    await expect(rosterRow(page, 'api')).toHaveClass(/jump-target/);
    await expect(page.locator('[data-testid="roster-filter"]')).toHaveValue('');
  });
});

// US4 — a stack with no Deploys row (parked, never deployed) still has a jump button; it degrades to a plain view switch.
test.describe('US4: jump with no landing target', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'wip'],
      discovery: { repoConfig: 'stacks:\n  wip:\n    disabled: true\n', disabled: ['wip'] },
    },
  });

  test('a parked stack has no deploy row, so its jump only switches views', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await expect(rosterRow(page, 'wip')).toBeVisible();

    await (await rosterJump(page, 'wip')).click();

    await expect(page.locator('[data-testid="deploys-table"]')).toBeVisible();
    await expect(deploysBtn(page)).toHaveClass(/active/);
    await expect(deployRows(page, 'wip')).toHaveCount(0);
  });
});
