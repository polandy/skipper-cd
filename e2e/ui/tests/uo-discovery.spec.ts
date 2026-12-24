import { test, expect } from '../fixtures/test';

// Maske O: stack discovery surface (ADR-0034). See docs/dev/e2e-tests.md §4.16.
// Discovery mode: origin stack dirs are the stack set, the repo-root skipper.yaml holds the overrides. Behaviour-only (no snapshot).

// UO1 — a parked stack is a row of the Stacks list, in the folded group of the not deployed.
test.describe('UO1: parked stacks', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'wip'],
      discovery: { repoConfig: 'stacks:\n  wip:\n    disabled: true\n', disabled: ['wip'] },
    },
  });

  test('are rows of the folded group, not of Deploys', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="deploy-row"][data-stack="web"]')).toHaveCount(1);
    await expect(page.locator('[data-testid="deploy-row"][data-stack="wip"]')).toHaveCount(0);

    await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
    const head = page.locator('[data-testid="roster-group-head"][data-group="idle"]');
    const row = page.locator('[data-testid="roster-row"][data-stack="wip"]');
    await expect(head).toContainText('Parked or not deployed yet');
    await expect(head).toHaveAttribute('aria-expanded', 'false');
    await expect(row).toHaveCount(0);
    await expect(page.locator('[data-testid="disabled-stacks"]')).toHaveCount(0);

    await head.click();
    await expect(row.getByTestId('stack-state')).toHaveText('parked');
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

    skipper.setRepoConfig('stacks:\n  web:\n    icon: nginx\n');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    const row = page.locator('[data-testid="deploy-row"][data-stack="_config"]');
    await expect(row).toHaveCount(1);
    await expect(row).toHaveAttribute('data-status', 'failed');
    await row.click();
    await expect(page.locator('[data-testid="detail-verdict"]')).toContainText('no longer read');
  });
});
