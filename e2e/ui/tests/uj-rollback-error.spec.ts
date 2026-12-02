import { test, expect } from '../fixtures/test';
import { detailHome } from '../fixtures/stack-detail';

// Maske J: rolled-back deploy detail — verdict before diff. See docs/dev/e2e-tests.md §4.11.
// Startup up#1 succeeds, the deploy's up#2 fails, rollback up#3 succeeds; the rolled_back event carries changed files + diffs. Behaviour-only (no snapshot).
test.describe('Maske J: rolled-back deploy detail', () => {
  test.use({ startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '2' } } });

  const webRow = (page: import('@playwright/test').Page, status: string) =>
    page.locator(`[data-testid="deploy-row"][data-stack="web"][data-status="${status}"]`);
  const panel = (page: import('@playwright/test').Page) =>
    page.locator('[data-testid="detail-panel"][data-kind="deploy"]');

  const rollBack = async (
    page: import('@playwright/test').Page,
    skipper: import('../fixtures/harness').Skipper,
  ) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(webRow(page, 'success')).toHaveCount(1);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    const row = webRow(page, 'rolled_back');
    await expect(row).toHaveCount(1);
    return row;
  };

  test('UJ1: the detail opens on click for its row', async ({ page, skipper }) => {
    const row = await rollBack(page, skipper);

    await expect(panel(page)).toHaveCount(0);
    await row.click();
    await expect(panel(page)).toBeVisible();
    await expect(panel(page)).toHaveAttribute('data-status', 'rolled_back');
    await expect(row).toHaveClass(/audit-open/);
    expect(await detailHome(row)).toBe('side');
  });

  test('UJ2: the rollback verdict comes before the diff, in one panel', async ({
    page,
    skipper,
  }) => {
    const row = await rollBack(page, skipper);

    await expect(row).toHaveAttribute('data-has-diffs', '1');

    await row.locator('.stack-name').click();
    await expect(panel(page)).toHaveCount(1);
    const verdict = panel(page).locator('[data-testid="detail-verdict"]');
    await expect(verdict).toContainText('Rolled back to app 1.25');
    await expect(verdict).toContainText('docker compose up');
    const diffPanel = panel(page).locator('[data-testid="diff-panel"]');
    await expect(diffPanel).toBeVisible();

    const verdictFirst = await verdict.evaluate((v) => {
      const diff = document.querySelector('[data-testid="detail-panel"] [data-testid="diff-panel"]');
      return !!diff && !!(v.compareDocumentPosition(diff) & Node.DOCUMENT_POSITION_FOLLOWING);
    });
    expect(verdictFirst).toBe(true);
  });
});
