import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske R: Stacks roster view (docs/dev/stack-roster-spec.md, docs/dev/ui-design-concept.md). See docs/dev/e2e-tests.md §4.19.
// The third top-level view: the full stack set (stack discovery, ADR-0034) as an aligned table (UR1), detail panel tabs (UR2; Maske BC, §4.56), search incl. mobile (UR3/UR4), shared time mode (UR5). "Never deployed" is unit-tested in internal/roster. Behaviour-only (no snapshot).

const stacksBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const optionsBtn = (page: Page) => page.locator('[data-testid="view-options-btn"]');
const rows = (page: Page) => page.locator('[data-testid="roster-row"]');
const visibleRows = (page: Page) => page.locator('[data-testid="roster-row"]:visible');
const row = (page: Page, stack: string) => page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);
const wrap = (page: Page) => page.locator('[data-testid="roster-filter-wrap"]');
const input = (page: Page) => page.locator('[data-testid="roster-filter"]');
const emptyNote = (page: Page) => page.locator('[data-testid="roster-filter-empty"]');
const searchRow = (page: Page) => page.locator('[data-testid="roster-search"]');

test.use({
  startOptions: {
    stacks: ['api', 'web', 'wip'],
    discovery: { repoConfig: 'stacks:\n  wip:\n    disabled: true\n', disabled: ['wip'] },
    healthPoll: 1,
    initialHealth: {
      api: [{ Service: 'api', State: 'running', Health: 'healthy' }],
      web: [{ Service: 'web', State: 'running', Health: 'healthy' }],
    },
  },
});

// UR1 — the roster lists the whole set as an aligned table and replaces the deploy table.
test('UR1: lists the full set as an aligned table and replaces the deploy table', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();

  await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
  await expect(page.locator('[data-testid="deploys-table"]')).toBeHidden();

  const header = page.locator('.roster-list-header');
  await expect(header).toBeVisible();
  await expect(header.locator('> span')).toHaveText(['Stack', 'Health', 'Version', 'Last deploy']);

  // Order: enabled stacks alphabetically, then the parked one (api, web, wip).
  await expect(rows(page)).toHaveCount(3);
  await expect(rows(page).nth(0)).toHaveAttribute('data-stack', 'api');
  await expect(rows(page).nth(1)).toHaveAttribute('data-stack', 'web');
  await expect(rows(page).nth(2)).toHaveAttribute('data-stack', 'wip');

  await expect(row(page, 'api').locator('[data-testid="status-badge"]')).toHaveText('success');
  await expect(row(page, 'wip')).toHaveClass(/disabled/);
  await expect(row(page, 'wip').locator('.roster-flag')).toHaveText('disabled');
  await expect(row(page, 'wip').locator('[data-testid="status-badge"]')).toHaveCount(0);

  await page.locator('[data-testid="view-toggle"] button[data-view="deploys"]').click();
  await expect(page.locator('[data-testid="stacks-view"]')).toBeHidden();
  await expect(page.locator('[data-testid="deploys-table"]')).toBeVisible();
});

// UR2 — clicking a row opens the stack's detail on its containers tab; the history tab shows its deploys; one stack open at a time.
test('UR2: clicking a row shows the stack containers and deploy history', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  // Wait for the health pill so the containers tab is offered on open.
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="roster-row"] [data-testid="health-pill"]').first()).toBeVisible();

  const apiRow = row(page, 'api');
  await apiRow.click();
  await expect(apiRow).toHaveClass(/audit-open/);

  const panel = page.locator('[data-testid="detail-panel"]');
  await expect(panel).toHaveCount(1);
  await expect(panel).toHaveAttribute('data-stack', 'api');
  await expect(panel).toHaveAttribute('data-tab', 'containers');
  const health = panel.locator('[data-testid="health-panel"]');
  await expect(health.locator('[data-testid="health-service"]')).toHaveCount(1);

  await panel.locator('[data-testid="detail-tab"][data-tab="history"]').click();
  const audit = panel.locator('[data-testid="audit-panel"]');
  await expect(audit).toHaveAttribute('data-audit-for', 'api');
  await expect(audit.locator('[data-testid="audit-row"]').first()).toBeVisible();
  await expect(health).toHaveCount(0);

  await apiRow.click();
  await expect(panel).toHaveCount(0);

  await apiRow.click();
  await row(page, 'web').click();
  await expect(panel).toHaveCount(1);
  await expect(panel).toHaveAttribute('data-stack', 'web');
  await expect(apiRow).not.toHaveClass(/audit-open/);
});

// UR3 — desktop type-to-search reveals the bar and filters by stack name; the empty note echoes a no-match query.
test('UR3: typing filters the roster and shows the empty note on no match', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(rows(page)).toHaveCount(3);
  await expect(wrap(page)).toBeHidden();

  await page.keyboard.type('api');
  await expect(wrap(page)).toBeVisible();
  await expect(input(page)).toBeFocused();
  await expect(input(page)).toHaveValue('api');
  await expect(row(page, 'api')).toBeVisible();
  await expect(row(page, 'web')).toBeHidden();
  await expect(row(page, 'wip')).toBeHidden();
  await expect(page.locator('[data-testid="roster-filter-count"]')).toHaveText('1/3');

  await input(page).fill('zzz');
  await expect(visibleRows(page)).toHaveCount(0);
  await expect(emptyNote(page)).toBeVisible();
  await expect(emptyNote(page).locator('.empty-main')).toHaveText('Nothing matches “zzz”.');
  await emptyNote(page).locator('[data-empty-action]').click();
  await expect(input(page)).toHaveValue('');
  await expect(visibleRows(page)).toHaveCount(3);
  await expect(emptyNote(page)).toBeHidden();
  await page.keyboard.type('zzz');
  await expect(emptyNote(page)).toBeVisible();

  await page.keyboard.press('Escape');
  await expect(input(page)).toHaveValue('');
  await expect(visibleRows(page)).toHaveCount(3);
  await expect(wrap(page)).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(wrap(page)).toBeHidden();
});

// UR4 — mobile: the stacks view-options popover carries a desktop-hidden "Search stacks" row.
test('UR4: the mobile popover "Search stacks" row reveals and focuses the filter', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(rows(page)).toHaveCount(3);

  await expect(searchRow(page)).toBeHidden();

  await page.setViewportSize({ width: 390, height: 800 });
  await optionsBtn(page).click();
  await expect(page.locator('[data-testid="view-options"]')).toHaveClass(/\bopen\b/);
  await expect(searchRow(page)).toBeVisible();
  await searchRow(page).click();
  await expect(page.locator('[data-testid="view-options"]')).not.toHaveClass(/\bopen\b/);
  await expect(wrap(page)).toBeVisible();
  await expect(input(page)).toBeFocused();

  await page.keyboard.type('wip');
  await expect(row(page, 'wip')).toBeVisible();
  await expect(row(page, 'api')).toBeHidden();
  await expect(row(page, 'web')).toBeHidden();
});

// UR5 — the shared time-mode toggle switches roster times from relative to absolute.
test('UR5: the time-mode toggle switches roster times to absolute', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();

  const when = row(page, 'api').locator('.roster-when');
  await expect(when).not.toContainText(':');

  await optionsBtn(page).click();
  const toggle = page.locator('[data-testid="roster-time-mode"]');
  await toggle.click();
  await expect(toggle).toHaveClass(/active/);
  await expect(when).toContainText(':');
});

// UR6 — an open panel survives a roster republish: it is re-opened from the new snapshot, which also makes the change-detection lead (Maske AJ) deterministic.
test('UR6: an open panel survives a roster republish and carries the new data', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  // Let the startup deploy settle so the change below gets its own run and commit; row counts are the seam.
  const deployed = page.locator('[data-testid="deploy-row"][data-stack="api"][data-status="success"]');
  await expect(deployed).toHaveCount(1);
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="roster-row"] [data-testid="health-pill"]').first()).toBeVisible();

  const apiRow = row(page, 'api');
  await apiRow.click();
  const panel = page.locator('[data-testid="detail-panel"]');
  await panel.locator('[data-testid="detail-tab"][data-tab="triggers"]').click();
  const watched = page.locator('[data-testid="watched-panel"]');
  await expect(watched).toHaveCount(1);
  // The startup deploy has no prior commit to diff, so the lead names the deploy itself.
  await expect(watched.locator('[data-testid="watched-lead"]')).toContainText('Unchanged since the last deploy.');

  skipper.setStackImage('api', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

  await expect(watched.locator('[data-testid="watched-lead"]')).toContainText(/^Unchanged since [0-9a-f]{7}\./);
  await expect(watched).toHaveCount(1);
  await expect(apiRow).toHaveClass(/audit-open/);
  await expect(panel).toHaveAttribute('data-stack', 'api');
  await expect(panel).toHaveAttribute('data-tab', 'triggers');
});

// UR7 — arrow keys move focus between the row controls of the list, on Stacks and on Deploys.
test.describe('three deployed stacks', () => {
test.use({ startOptions: { stacks: ['api', 'web', 'db'] } });

test('UR7: arrow keys, Home and End move focus between rows on both views', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  const lists = [
    { view: 'deploys', toggles: page.locator('[data-testid="deploy-row"] .row-toggle:visible') },
    { view: 'stacks', toggles: page.locator('[data-testid="roster-row"] .row-toggle:visible') },
  ];
  for (const { view, toggles } of lists) {
    await page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`).click();
    await expect(toggles).toHaveCount(3);
    const focusedIndex = () =>
      toggles.evaluateAll((els) => els.indexOf(document.activeElement as Element));

    await toggles.nth(0).focus();
    await page.keyboard.press('ArrowDown');
    expect(await focusedIndex(), `${view}: ArrowDown`).toBe(1);
    await page.keyboard.press('End');
    expect(await focusedIndex(), `${view}: End`).toBe(2);
    await page.keyboard.press('ArrowDown');
    expect(await focusedIndex(), `${view}: ArrowDown stops at the last row`).toBe(2);
    await page.keyboard.press('ArrowUp');
    expect(await focusedIndex(), `${view}: ArrowUp`).toBe(1);
    await page.keyboard.press('Home');
    expect(await focusedIndex(), `${view}: Home`).toBe(0);
    await page.keyboard.press('ArrowUp');
    expect(await focusedIndex(), `${view}: ArrowUp stops at the first row`).toBe(0);
  }
});
});
