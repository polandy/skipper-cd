import { test, expect } from '../fixtures/test';
import type { Locator, Page } from '@playwright/test';

// Maske AK: per-service versions in the Stacks view. See docs/dev/e2e-tests.md §4.37.
// Row cell (UAK1), no-lead fallback (UAK2), panel column (UAK3), no-images degrade (UAK4), live refresh (UAK5), narrow layout (UAK6).

test.use({
  startOptions: {
    stacks: ['immich', 'monitoring', 'legacy'],
    healthPoll: 1,
    initialHealth: {
      // Two services mention the stack; the shorter name leads.
      immich: [
        { Service: 'database', Image: 'ghcr.io/tensorchord/pgvecto-rs:pg16-v0.3.0', State: 'running' },
        {
          Service: 'immich-machine-learning',
          Image: 'ghcr.io/immich-app/immich-machine-learning:v1.119.0',
          State: 'running',
        },
        { Service: 'immich-server', Image: 'ghcr.io/immich-app/immich-server:v1.119.0', State: 'running' },
      ],
      // A role-named stack: no service is "the" one, so the row only counts them.
      monitoring: [
        { Service: 'prometheus', Image: 'prom/prometheus:v3.0.0', State: 'running', Health: 'healthy' },
        { Service: 'grafana', Image: 'grafana/grafana:11.3.0', State: 'running', Health: 'healthy' },
      ],
      // A snapshot carrying no image at all (an older skipper, or a peer of one).
      legacy: [{ Service: 'app', State: 'running', Health: 'healthy' }],
    },
  },
});

const stacksBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const row = (page: Page, stack: string) => page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);
const versionCell = (page: Page, stack: string) => row(page, stack).locator('[data-testid="roster-version"]');

// Opens Stacks with the health snapshot landed so version cells are populated (versions arrive with health).
async function openStacks(page: Page, baseURL: string): Promise<void> {
  await page.goto(`${baseURL}/`);
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
  await expect(page.locator('[data-testid="roster-row"] [data-testid="health-pill"]').first()).toBeVisible();
}

// UAK1 — the row leads with the service the stack is named after, its running version, and the service count.
test('UAK1: a roster row shows its lead service version and a count for the rest', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);

  await expect(page.locator('.roster-list-header')).toContainText('Version');

  const cell = versionCell(page, 'immich');
  const chip = cell.locator('.tag-delta');
  await expect(chip).toHaveCount(1);
  // immich-server beats immich-machine-learning (shorter name), never `database`: `compose ps` order must not decide.
  await expect(chip.locator('.td-svc')).toHaveText('immich-server');
  await expect(chip.locator('.td-cur')).toHaveText('v1.119.0');
  await expect(chip.locator('.td-arr')).toHaveCount(0);
  // aria-label gives the whole phrase; the title the full reference (registry + repository).
  await expect(chip).toHaveAttribute('aria-label', 'immich-server running v1.119.0');
  await expect(chip).toHaveAttribute('title', 'immich-server: ghcr.io/immich-app/immich-server:v1.119.0');
  await expect(cell.locator('.ver-count')).toHaveText('+2');

  const stackCell: Locator = row(page, 'immich').locator('.roster-stack');
  const [stackBox, verBox, statusBox] = await Promise.all([
    stackCell.boundingBox(),
    cell.boundingBox(),
    row(page, 'immich').locator('.roster-status').boundingBox(),
  ]);
  expect(verBox!.x).toBeGreaterThan(stackBox!.x);
  expect(statusBox!.x).toBeGreaterThan(verBox!.x);
});

// UAK2 — a stack whose name identifies no service gets no arbitrary pick: the count, deferring to the panel.
test('UAK2: a stack with no lead service shows only its service count', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);

  const cell = versionCell(page, 'monitoring');
  await expect(cell.locator('.tag-delta')).toHaveCount(0);
  await expect(cell.locator('.ver-count')).toHaveText('2 services');
});

// UAK3 — expanding a stack lists every service's running version in the containers panel.
test('UAK3: the containers panel shows every service version', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await row(page, 'immich').click();

  const panel = page.locator('[data-testid="health-panel"]');
  await expect(panel).toHaveCount(1);
  await expect(panel).toHaveClass(/has-versions/);
  const versions = panel.locator('[data-testid="health-version"]');
  await expect(versions).toHaveCount(3);
  // Same order as the service lines; the line carries the service name, so the chip does not repeat it.
  await expect(versions.nth(0)).toHaveText('pg16-v0.3.0');
  await expect(versions.nth(2)).toHaveText('v1.119.0');
  await expect(versions.nth(2).locator('.td-svc')).toHaveCount(0);
  await expect(versions.nth(2).locator('.tag-delta')).toHaveAttribute(
    'title',
    'immich-server: ghcr.io/immich-app/immich-server:v1.119.0',
  );

  await expect(panel.locator('[data-testid="health-service"]')).toHaveCount(3);
});

// UAK4 — a snapshot without images shows no version anywhere, not empty chips or an empty column.
test('UAK4: a snapshot carrying no images shows no version at all', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);

  await expect(versionCell(page, 'legacy')).toBeEmpty();

  await row(page, 'legacy').click();
  const panel = page.locator('[data-testid="health-panel"]');
  await expect(panel.locator('[data-testid="health-service"]')).toHaveCount(1);
  await expect(panel).not.toHaveClass(/has-versions/);
  await expect(panel.locator('[data-testid="health-version"]')).toHaveCount(0);
});

// UAK5 — a later poll refreshes the cell in place: an open panel survives, with no re-render.
test('UAK5: a new image on the next poll updates the cell without dropping a panel', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await row(page, 'immich').click();
  await expect(page.locator('[data-testid="health-panel"]')).toHaveCount(1);

  skipper.setStackHealth('immich', [
    { Service: 'immich-server', Image: 'ghcr.io/immich-app/immich-server:v1.120.0', State: 'running' },
  ]);

  const cell = versionCell(page, 'immich');
  await expect(cell.locator('.td-cur')).toHaveText('v1.120.0');
  await expect(cell.locator('.ver-count')).toHaveCount(0);
  await expect(page.locator('[data-testid="health-panel"]')).toHaveCount(1);
  await expect(row(page, 'immich')).toHaveClass(/audit-open/);
});

// UAK6 — below 1000 px Last deploy drops its SHA so Version keeps its place beside the name.
test('UAK6: the SHA gives up its place so Version keeps the first line', async ({ page, skipper }) => {
  await page.setViewportSize({ width: 820, height: 900 });
  await openStacks(page, skipper.baseURL);

  await expect(page.locator('.roster-list-header .rh-ver')).toBeVisible();
  await expect(row(page, 'immich').locator('.roster-sha')).toBeHidden();

  const { stackBox, verBox, nameWidth } = await row(page, 'immich').evaluate((r) => {
    const rect = (sel: string) => {
      const b = (r.querySelector(sel) as HTMLElement).getBoundingClientRect();
      return { x: b.x, y: b.y, width: b.width, height: b.height };
    };
    return {
      stackBox: rect('.roster-stack'),
      verBox: rect('[data-testid="roster-version"]'),
      nameWidth: rect('.roster-name').width,
    };
  });
  expect(Math.abs(verBox.y - stackBox.y)).toBeLessThan(6);
  expect(verBox.x).toBeGreaterThan(stackBox.x + stackBox.width - 2);
  await expect(row(page, 'immich').locator('.roster-name')).toHaveText('immich');
  expect(nameWidth).toBeGreaterThan(0);
});
