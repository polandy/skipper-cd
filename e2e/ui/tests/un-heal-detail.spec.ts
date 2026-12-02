import { test, expect } from '../fixtures/test';

// Maske N: Self-heal row detail — the drifted-services panel (ADR-0029 amendment). See docs/dev/e2e-tests.md §4.15.
// Builds on Maske K: a heal is not a git deploy, so the healed row's Change cell is empty and its detail opens on the Drift tab. Behaviour-only (no snapshot).

const healthyBoth = [
  { Service: 'app', State: 'running', Health: 'healthy' },
  { Service: 'db', State: 'running', Health: 'healthy' },
];
// app degraded, db healthy: the roll-up is unhealthy (self-heal fires) but only `app` is listed as drifted.
const appDegraded = [
  { Service: 'app', State: 'running', Health: 'unhealthy' },
  { Service: 'db', State: 'running', Health: 'healthy' },
];

const healedRow = (page: import('@playwright/test').Page) =>
  page
    .locator('[data-testid="deploy-row"][data-stack="web"][data-status="healed"]')
    .first();

test.describe('UN1: a healed row opens the drift detail', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      healthPoll: 1,
      selfHeal: true,
      selfHealMinUnhealthyPolls: 1,
      selfHealCooldownSeconds: 1,
      selfHealMaxAttempts: 5,
      initialHealth: { web: healthyBoth },
    },
  });

  test('the row opens the detail explaining the heal and listing the drifted service', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(
      page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="success"]'),
    ).toHaveCount(1);

    const upsBefore = skipper.dockerUps('web');
    skipper.setStackHealth('web', appDegraded);
    await expect(() => expect(skipper.dockerUps('web')).toBeGreaterThan(upsBefore)).toPass();
    skipper.setStackHealth('web', healthyBoth);
    const row = healedRow(page);
    await expect(row).toBeVisible();

    await expect(row.locator('.col-version')).toHaveText('');

    const opener = row.locator('.stack-name');
    await opener.click();
    const panel = page.locator('[data-testid="detail-panel"][data-kind="deploy"]');
    await expect(panel).toBeVisible();
    await expect(panel).toHaveAttribute('data-status', 'healed');
    await expect(panel.locator('[data-testid="detail-tab"][aria-selected="true"]')).toHaveAttribute('data-tab', 'drift');
    await expect(panel.locator('[data-testid="detail-verdict"]')).toContainText(/no diff/i);

    const drift = panel.locator('[data-testid="heal-drift"]');
    await expect(drift.getByText('app', { exact: true })).toBeVisible();
    await expect(drift.getByText('unhealthy', { exact: true })).toBeVisible();
    await expect(drift.getByText('db', { exact: true })).toHaveCount(0);

    await opener.click();
    await expect(panel).toHaveCount(0);
  });
});
