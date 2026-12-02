import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske Z: unhealthy-stack visibility, the header beacon and Deploys attention band (UZ1-UZ4, ADR-0027 extension). See docs/dev/e2e-tests.md §4.26.
// Both read attentionStacks() over the live health snapshot (`healthPoll: 1`, ps output scripted via the stub); hidden when nothing is unhealthy, so no baseline changes.

const beacon = (page: Page) => page.locator('[data-testid="health-beacon"]');
const beaconCount = (page: Page) => page.locator('[data-testid="health-beacon-count"]');
const beaconPop = (page: Page) => page.locator('[data-testid="health-beacon-pop"]');
const band = (page: Page) => page.locator('[data-testid="attention-band"]');
const bandRows = (page: Page) => page.locator('[data-testid="attention-row"]');
const deployRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"]`);
const viewBtn = (page: Page, view: string) =>
  page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`);

// UZ1 — two unhealthy stacks give a pulsing beacon count of 2 and a popover listing exactly those; a healthy stack adds nothing.
test.describe('UZ1: header beacon counts unhealthy stacks', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api', 'worker'],
      healthPoll: 1,
      initialHealth: {
        web: [{ Service: 'app', State: 'running', Health: 'healthy' }],
        api: [{ Service: 'app', State: 'running', Health: 'unhealthy' }],
        worker: [{ Service: 'app', State: 'restarting', Health: 'unhealthy' }],
      },
    },
  });

  test('the beacon shows the count and lists the unhealthy stacks', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(beacon(page)).toBeVisible();
    await expect(beaconCount(page)).toHaveText('2');
    await expect(beacon(page)).toHaveAttribute('aria-label', 'Attention 2: 2 stacks unhealthy');

    await expect(beaconPop(page)).toBeHidden();
    await beacon(page).click();
    await expect(beaconPop(page)).toBeVisible();
    const items = beaconPop(page).locator('[data-testid="health-beacon-item"]');
    await expect(items).toHaveCount(2);
    await expect(items.filter({ hasText: 'api' })).toHaveCount(1);
    await expect(items.filter({ hasText: 'worker' })).toHaveCount(1);
    await expect(items.filter({ hasText: 'web' })).toHaveCount(0);
  });
});

// UZ2 — the attention band lists the unhealthy stack above the log; a click jumps to its newest deploy row (like the compass button).
test.describe('UZ2: attention band jumps to the stack', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api'],
      healthPoll: 1,
      initialHealth: {
        web: [{ Service: 'app', State: 'running', Health: 'healthy' }],
        api: [{ Service: 'app', State: 'running', Health: 'unhealthy' }],
      },
    },
  });

  test('the band lists the unhealthy stack and lands on its newest deploy row', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(band(page)).toBeVisible();
    await expect(bandRows(page)).toHaveCount(1);
    const apiRow = bandRows(page).filter({ hasText: 'api' });
    await expect(apiRow).toHaveCount(1);
    await expect(apiRow.locator('.health-pill')).toHaveAttribute('data-health', 'unhealthy');

    await apiRow.click();
    const target = deployRow(page, 'api');
    await expect(target).toHaveClass(/jump-target/);
    await expect(target).not.toHaveClass(/jump-target/, { timeout: 3000 });
  });
});

// UZ3 — the beacon lives in the header (every view), the band in Deploys; both vanish once the last unhealthy stack recovers.
test.describe('UZ3: cross-view presence and recovery', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api'],
      healthPoll: 1,
      initialHealth: {
        web: [{ Service: 'app', State: 'running', Health: 'healthy' }],
        api: [{ Service: 'app', State: 'running', Health: 'unhealthy' }],
      },
    },
  });

  test('the beacon survives a view switch; recovery hides beacon and band', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(beacon(page)).toBeVisible();
    await expect(band(page)).toBeVisible();

    await viewBtn(page, 'stacks').click();
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
    await expect(beacon(page)).toBeVisible();
    await expect(band(page)).toBeHidden();

    await viewBtn(page, 'deploys').click();
    skipper.setStackHealth('api', [{ Service: 'app', State: 'running', Health: 'healthy' }]);
    await expect(beacon(page)).toBeHidden();
    await expect(band(page)).toBeHidden();
  });
});

// UZ4 — Stacks has no band: the roster floats the unhealthy stack to the top (stable sort) and a beacon jump lands on its row.
test.describe('UZ4: Stacks roster floats unhealthy first', () => {
  test.use({
    startOptions: {
      stacks: ['alpha', 'omega', 'mid'],
      healthPoll: 1,
      initialHealth: {
        alpha: [{ Service: 'app', State: 'running', Health: 'healthy' }],
        omega: [{ Service: 'app', State: 'running', Health: 'unhealthy' }],
        mid: [{ Service: 'app', State: 'running', Health: 'healthy' }],
      },
    },
  });

  test('the unhealthy roster row sorts first and the beacon jumps within Stacks', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await viewBtn(page, 'stacks').click();
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();

    // Alphabetical would be alpha, mid, omega; unhealthy `omega` floats up and the rest keeps order.
    const rosterRows = page.locator('[data-testid="roster-row"]');
    await expect(rosterRows.nth(0)).toHaveAttribute('data-stack', 'omega');
    await expect(rosterRows.nth(1)).toHaveAttribute('data-stack', 'alpha');
    await expect(rosterRows.nth(2)).toHaveAttribute('data-stack', 'mid');

    // The unhealthy row wears the severity marker; a healthy row carries none.
    await expect(rosterRows.nth(0)).toHaveAttribute('data-health', 'unhealthy');
    await expect(page.locator('[data-testid="roster-row"][data-stack="alpha"]')).not.toHaveAttribute(
      'data-health',
      'unhealthy',
    );

    // The beacon is present in Stacks too; its jump lands on the roster row.
    await expect(beacon(page)).toBeVisible();
    await beacon(page).click();
    await beaconPop(page).locator('[data-testid="health-beacon-item"]').filter({ hasText: 'omega' }).click();
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible(); // stayed in Stacks
    const target = page.locator('[data-testid="roster-row"][data-stack="omega"]');
    await expect(target).toHaveClass(/jump-target/);
    await expect(target).not.toHaveClass(/jump-target/, { timeout: 3000 });
  });
});
