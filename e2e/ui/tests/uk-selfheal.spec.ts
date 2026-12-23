import { test, expect } from '../fixtures/test';

// Maske K: Self-heal (ADR-0029). See docs/dev/e2e-tests.md §4.12.
// Real heal loop: scripted `ps` output degrades a stack and self-heal restores it. `initialHealth` seeds stacks healthy so the first poll does not heal a freshly deployed stack as `stopped`. Behaviour-only (no snapshot).

const healthyApp = [{ Service: 'app', State: 'running', Health: 'healthy' }];
const unhealthyApp = [{ Service: 'app', State: 'running', Health: 'unhealthy' }];

const webRow = (page: import('@playwright/test').Page, status: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="web"][data-status="${status}"]`);

// UK1 — an unhealthy stack is restored by a corrective redeploy; the `healed` row appears only once a poll sees it healthy again (ADR-0029). Max attempts stays high so the breaker never trips here (UK2 uses 1).
test.describe('UK1: self-heal restores a degraded stack', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      healthPoll: 1,
      selfHeal: true,
      selfHealMinUnhealthyPolls: 1,
      selfHealCooldownSeconds: 1,
      selfHealMaxAttempts: 5,
      initialHealth: { web: healthyApp },
    },
  });

  test('an unhealthy stack gets a corrective redeploy and a healed row', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(webRow(page, 'success')).toHaveCount(1);
    await expect(webRow(page, 'healed')).toHaveCount(0);
    const upsBefore = skipper.dockerUps('web');

    skipper.setStackHealth('web', unhealthyApp);
    await expect(() => expect(skipper.dockerUps('web')).toBeGreaterThan(upsBefore)).toPass();

    skipper.setStackHealth('web', healthyApp);
    const healed = webRow(page, 'healed').first();
    await expect(healed).toBeVisible();
    await expect(healed.locator('[data-testid="status-badge"]')).toHaveText('healed');
    await expect(webRow(page, 'healed')).toHaveCount(1);
  });
});

// UK2 — when the redeploy cannot restore the stack, the breaker trips after max_attempts (1) with a single heal_exhausted row.
test.describe('UK2: self-heal gives up after repeated failures', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      healthPoll: 1,
      selfHeal: true,
      selfHealMinUnhealthyPolls: 1,
      selfHealCooldownSeconds: 1,
      selfHealMaxAttempts: 1,
      initialHealth: { web: healthyApp },
    },
  });

  test('a stack that stays unhealthy exhausts self-heal into heal_exhausted', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackHealth('web', unhealthyApp);

    const exhausted = webRow(page, 'heal_exhausted').first();
    await expect(exhausted).toBeVisible();
    await expect(exhausted.locator('[data-testid="status-badge"]')).toContainText('self-heal');
    await exhausted.click();
    const detail = page.locator('[data-testid="detail-panel"][data-kind="deploy"][data-stack="web"]');
    await expect(detail.locator('[data-testid="detail-verdict"]')).toContainText('Self-heal gave up');
    await detail.locator('[data-testid="detail-tab"][data-tab="output"]').click();
    await expect(detail.locator('[data-testid="deploy-output"]')).toContainText('self-heal exhausted');

    await expect(webRow(page, 'heal_exhausted')).toHaveCount(1);
    // With the exhausted row as the positive signal, no healed row was ever drawn.
    await expect(webRow(page, 'healed')).toHaveCount(0);
  });
});

// UK3 — from the second heal in 7 days on, the Stacks row says so.
test.describe('UK3: a stack that keeps healing says so', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      healthPoll: 1,
      selfHeal: true,
      selfHealMinUnhealthyPolls: 1,
      selfHealCooldownSeconds: 1,
      selfHealMaxAttempts: 5,
      initialHealth: { web: healthyApp },
    },
  });

  test('the second heal adds the heal note to the Stacks row', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(webRow(page, 'success')).toHaveCount(1);

    const healOnce = async (healedRows: number) => {
      const upsBefore = skipper.dockerUps('web');
      skipper.setStackHealth('web', unhealthyApp);
      await expect(() => expect(skipper.dockerUps('web')).toBeGreaterThan(upsBefore)).toPass();
      skipper.setStackHealth('web', healthyApp);
      await expect(webRow(page, 'healed')).toHaveCount(healedRows);
    };
    // A heal republishes no stacks snapshot; a fresh connect carries the current one.
    const openStacks = async () => {
      await page.reload();
      await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
    };
    const row = page.locator('[data-testid="roster-row"][data-stack="web"]');

    await healOnce(1);
    await openStacks();
    await expect(row.locator('[data-testid="status-badge"]')).toHaveText('healed');
    await expect(row.locator('[data-testid="heal-count"]')).toHaveCount(0);

    await page.locator('[data-testid="view-toggle"] button[data-view="deploys"]').click();
    await healOnce(2);
    await openStacks();
    await expect(row.locator('[data-testid="heal-count"]')).toHaveText('healed ×2 in 7 days');
  });
});
