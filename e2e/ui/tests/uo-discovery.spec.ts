import { test, expect } from '../fixtures/test';

// Maske O: stack discovery surface (ADR-0034). See docs/dev/e2e-tests.md §4.16.
// Discovery mode: origin stack dirs are the stack set, the repo-root skipper.yaml holds the overrides. Behaviour-only (no snapshot).

// UO1 — parked stacks render on the Stacks view's disabled line, not in the deploy table.
test.describe('UO1: disabled-stacks line', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'wip'],
      discovery: { repoConfig: 'stacks:\n  wip:\n    disabled: true\n', disabled: ['wip'] },
    },
  });

  test('lists parked stacks in the Stacks view only, not in Deploys', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(page.locator('[data-testid="deploy-row"][data-stack="web"]')).toHaveCount(1);
    await expect(page.locator('[data-testid="deploy-row"][data-stack="wip"]')).toHaveCount(0);
    const line = page.locator('[data-testid="disabled-stacks"]');
    await expect(line).toBeHidden(); // Deploys is history

    await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
    await expect(line).toBeVisible();
    await expect(line.locator('.dis-chip')).toHaveText(['wip']);

    await page.locator('[data-testid="view-toggle"] button[data-view="logs"]').click();
    await expect(line).toBeHidden();
    await page.locator('[data-testid="view-toggle"] button[data-view="deploys"]').click();
    await expect(line).toBeHidden();
  });
});

// UO2 — a leftover in-repo skipper.yaml fails the stack phase as a _config row (ADR-0043), so un-migrated config never silently reverts to defaults.
test.describe('UO2: leftover repo config', () => {
  test.use({
    startOptions: { stacks: ['web'], discovery: {} },
  });

  test('failed _config row explains the repo skipper.yaml is no longer read', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="deploy-row"][data-stack="web"]')).toHaveCount(1);
    await expect(page.locator('[data-testid="disabled-stacks"]')).toBeHidden();

    skipper.setRepoConfig('stacks:\n  web:\n    icon: nginx\n');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    const row = page.locator('[data-testid="deploy-row"][data-stack="_config"]');
    await expect(row).toHaveCount(1);
    await expect(row).toHaveAttribute('data-status', 'failed');
    await row.click();
    await expect(page.locator('[data-testid="detail-verdict"]')).toContainText('no longer read');
  });
});
