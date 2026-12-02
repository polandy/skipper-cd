import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske W: the _nixos rebuild pseudo-stack row, seeded via a stubbed nixos-rebuild (harness `nixosRebuild`); clicking it never dead-ends (UW1, UW2).

test.use({ startOptions: { stacks: ['web'], nixosRebuild: true } });

const nixRow = (page: Page) => page.locator('[data-testid="deploy-row"][data-stack="_nixos"]');
const anyPanel = (page: Page) =>
  page.locator('.diff-panel, .files-list, [data-testid="files-panel"], [data-testid="audit-panel"]');

// UW1 — the _nixos detail has no jump-to-Stacks (not in the roster) and no container logs (not a compose project).
test('UW1: the _nixos detail has no jump or container-logs action', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(nixRow(page)).toBeVisible();
  await nixRow(page).locator('.stack-name').click();
  const detail = page.locator('[data-testid="detail-panel"][data-kind="deploy"][data-stack="_nixos"]');
  await expect(detail.locator('[data-testid="detail-close"]')).toBeVisible();
  await expect(detail.locator('[data-testid="jump-btn"]')).toHaveCount(0);
  await expect(detail.locator('.dp-head [data-testid="clog-btn"]')).toHaveCount(0);
});

// UW2 — clicking a diff-bearing _nixos row opens a panel (diff / files / history), never nothing.
test('UW2: clicking the _nixos row opens a panel, never nothing', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(nixRow(page).first()).toBeVisible(); // startup rebuild row

  skipper.setNixConfig('{ services.foo.enable = true; }\n');
  await skipper.sendWebhook('refs/heads/main');
  await expect(nixRow(page)).toHaveCount(2);

  const row = nixRow(page).first();
  await expect(row).toHaveAttribute('data-has-diffs', '1');
  await expect(anyPanel(page)).toHaveCount(0);

  await row.click();
  await expect(anyPanel(page)).toHaveCount(1);
});
