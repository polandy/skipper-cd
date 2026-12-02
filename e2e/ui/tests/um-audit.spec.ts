import { test, expect } from '../fixtures/test';
import { openStackDetail } from '../fixtures/stack-detail';

// Maske M: per-stack deploy history (audit log, ADR-0033). See docs/dev/e2e-tests.md §4.14.
// The History tab of a Stacks detail lists the stack's durable outcomes from /api/audit; real deploys give two `success` records. Behaviour-only (no snapshot).

const webRows = (page: import('@playwright/test').Page) =>
  page.locator('[data-testid="deploy-row"][data-stack="web"]');

// Drives a second `web` deploy and waits for both outcomes, since the panel is fetched once on open.
async function twoDeploys(page: import('@playwright/test').Page, skipper: import('../fixtures/harness').Skipper) {
  await page.goto(`${skipper.baseURL}/`);
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect
    .poll(async () => (await (await fetch(`${skipper.baseURL}/api/audit?stack=web`)).json()).length)
    .toBe(2);
  await expect(webRows(page)).toHaveCount(2);
}

// UM1 — the history panel lists the stack's terminal outcomes, newest first.
test.describe('UM1: per-stack deploy history', () => {
  test('opens on the Stacks detail and lists past deploys', async ({ page, skipper }) => {
    await twoDeploys(page, skipper);
    await openStackDetail(page, 'web', 'history');

    const panel = page.locator('[data-testid="detail-panel"] [data-testid="audit-panel"]');
    await expect(panel).toHaveCount(1);

    const rows = panel.locator('[data-testid="audit-row"]');
    await expect(rows).toHaveCount(2);
    await expect(rows.first()).toHaveAttribute('data-status', 'success');
    await expect(rows.first().locator('.ar-sha')).not.toHaveText('—');
    await expect(rows.first().locator('.ar-status')).toContainText('success');

    await page.locator('[data-testid="detail-close"]').click();
    await expect(panel).toHaveCount(0);
  });
});

// UM5 — the history folds runs of routine outcomes (UI_SPEC "Deploy history"); the toggle shows the verbatim list and commit chips keep each deploy reachable.
test.describe('UM5: routine outcomes fold, verbatim list behind the toggle', () => {
  test('a run of successes becomes one summary line the toggle unfolds', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    // Await each bump via the audit log: concurrent webhooks coalesce (CLAUDE.md invariant 7), so a burst would record fewer than four runs.
    const records = async () =>
      (await (await fetch(`${skipper.baseURL}/api/audit?stack=web`)).json()).length;
    let want = 1;
    for (const tag of ['1.26', '1.27', '1.28', '1.29']) {
      await expect.poll(records).toBe(want);
      skipper.setStackImage('web', tag);
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
      want++;
    }
    await expect.poll(records).toBe(5);

    await openStackDetail(page, 'web', 'history');
    const panel = page.locator('[data-testid="audit-panel"]');

    await expect(panel.locator('[data-testid="audit-row"]')).toHaveCount(1);
    const fold = panel.locator('[data-testid="audit-fold"]');
    await expect(fold).toHaveAttribute('data-status', 'success');
    await expect(fold).toContainText('4 more successful deploys since');
    await expect(fold.locator('[data-testid="audit-fold-commit"]')).toHaveCount(3);

    const toggle = panel.locator('[data-testid="audit-fold-toggle"]');
    await expect(toggle).toHaveText('all 5 deploys');
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await toggle.click();
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');
    await expect(toggle).toHaveText('fold routine outcomes');
    await expect(panel.locator('.ap-raw .audit-row')).toHaveCount(5);
    await expect(fold).toBeHidden();
    const controls = await toggle.getAttribute('aria-controls');
    await expect(page.locator(`#${controls}`)).toBeVisible();

    await toggle.click();
    await expect(fold).toBeVisible();
    await expect(toggle).toHaveText('all 5 deploys');
  });
});

// UM6 — a history with nothing routine to fold renders verbatim: no fold line, no toggle.
test.describe('UM6: a short history keeps every row and offers no toggle', () => {
  test('two deploys render as two rows', async ({ page, skipper }) => {
    await twoDeploys(page, skipper);
    await openStackDetail(page, 'web', 'history');
    const panel = page.locator('[data-testid="audit-panel"]');
    await expect(panel.locator('[data-testid="audit-row"]')).toHaveCount(2);
    await expect(panel.locator('[data-testid="audit-fold"]')).toHaveCount(0);
    await expect(panel.locator('[data-testid="audit-fold-toggle"]')).toHaveCount(0);
  });
});

// UM7 — a repeated failure is one record with its count (ADR-0056); the collapse respects cause, so the startup failure (no previous commit to restore) stays a separate incident.
test.describe('UM7: a repeated failure is one counted record, split by cause', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      stubEnv: { STUB_DOCKER_FAIL_ON: 'up' },
      readiness: 'listening',
    },
  });

  test('the repeats collapse into one record while a differently-worded failure stays its own', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    const recs = async () =>
      (await (await fetch(`${skipper.baseURL}/api/audit?stack=web`)).json()) as Array<{
        error?: string;
        repeat_count?: number;
      }>;

    // Count occurrences, not records: collapsed repeats stop growing the record count, so the next push could land mid-run and coalesce away (invariant 7).
    const attempts = async () =>
      (await recs()).reduce((sum, r) => sum + Math.max(r.repeat_count ?? 0, 1), 0);

    await expect.poll(attempts).toBe(1);
    let want = 1;
    for (const tag of ['1.26', '1.27', '1.28']) {
      skipper.setStackImage('web', tag);
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
      want++;
      await expect.poll(attempts).toBe(want);
    }

    const settled = await recs();
    expect(settled).toHaveLength(2);
    expect(settled[0].repeat_count).toBe(3);
    expect(settled[1].error).toMatch(/no previous commit available for rollback/);
    expect(settled[1].repeat_count ?? 0).toBe(0);

    await openStackDetail(page, 'web', 'history');
    const panel = page.locator('[data-testid="audit-panel"]');

    const rows = panel.locator('[data-testid="audit-row"]');
    await expect(rows).toHaveCount(2);
    await expect(rows.first()).toHaveAttribute('data-status', 'failed');
    await expect(rows.first().locator('.ar-err')).toBeVisible();
    await expect(rows.first().locator('[data-testid="repeat-note"]')).toHaveText(/×3/);
    await expect(panel.locator('[data-testid="audit-fold"]')).toHaveCount(0);
  });
});
