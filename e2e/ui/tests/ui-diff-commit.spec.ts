import { test, expect } from '../fixtures/test';
import { detailHome } from '../fixtures/stack-detail';

// Maske I: deploy detail commit facts + row binding. See docs/dev/e2e-tests.md §4.10.
// A webhook image bump commits as author `e2e` with message `bump <stack> to <tag>`, so the diff and commit facts are deterministic. Behaviour-only (no snapshot).

const diffRow = (page: import('@playwright/test').Page) =>
  page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="success"][data-has-diffs="1"]');
const rowOpener = (page: import('@playwright/test').Page) => diffRow(page).locator('.stack-name');
const panel = (page: import('@playwright/test').Page) =>
  page.locator('[data-testid="detail-panel"][data-kind="deploy"]');
const facts = (page: import('@playwright/test').Page) => panel(page).locator('[data-testid="detail-facts"]');

// UI1 — the Commit fact fills in from the lazy diff fetch: short SHA and subject.
test.describe('UI1: commit facts', () => {
  test('the Commit fact shows the short SHA and subject', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(diffRow(page)).toHaveCount(1);

    await rowOpener(page).click();
    await expect(panel(page).locator('[data-testid="diff-panel"]')).toHaveCount(1);

    await expect(panel(page).locator('.dp-name')).toHaveText('web');
    await expect(panel(page).locator('.dp-head [data-testid="status-badge"]')).toContainText('success');
    await expect(facts(page).locator('.dp-subject')).toHaveText('bump web to 1.26');
    const sha = await facts(page).locator('.dp-sha').first().innerText();
    expect(sha).toMatch(/^[0-9a-f]{7}$/);
  });
});

// UI2 — opening the detail marks its row open; both clear on close.
test.describe('UI2: row binding', () => {
  test('the row is marked open while its detail shows and it clears on close', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(diffRow(page)).toHaveCount(1);

    await rowOpener(page).click();
    await expect(panel(page)).toHaveCount(1);
    await expect(panel(page)).toHaveAttribute('data-status', 'success');
    await expect(diffRow(page)).toHaveClass(/audit-open/);
    expect(await detailHome(diffRow(page))).toBe('side');

    await panel(page).locator('[data-testid="detail-close"]').click();
    await expect(panel(page)).toHaveCount(0);
    await expect(diffRow(page)).not.toHaveClass(/audit-open/);
  });
});

// UI3 — a multi-commit deploy shows the newest commit in the Commit fact and lists all in a Commits tab.
test.describe('UI3: multi-commit range', () => {
  test('a Commits tab lists the range; the newest commit heads the facts', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackImage('web', '1.26');
    skipper.setStackImage('web', '1.27');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(diffRow(page)).toHaveCount(1);

    await rowOpener(page).click();
    await expect(facts(page).locator('.dp-subject')).toHaveText('bump web to 1.27');

    const tab = panel(page).locator('[data-testid="detail-tab"][data-tab="commits"]');
    await expect(tab).toContainText('2');
    await tab.focus();
    await page.keyboard.press('Enter');
    await expect(tab).toHaveAttribute('aria-selected', 'true');
    await expect(tab).toBeFocused();
    const changes = panel(page).locator('[data-testid="detail-tab"][data-tab="changes"]');
    await changes.focus();
    await page.keyboard.press(' ');
    await expect(changes).toHaveAttribute('aria-selected', 'true');
    await expect(changes).toBeFocused();
    await tab.click();
    const list = panel(page).locator('[data-testid="diff-commit-list"]');
    await expect(list).toBeVisible();
    await expect(list.locator('li')).toHaveCount(2);
    await expect(list).toContainText('bump web to 1.27');
    await expect(list).toContainText('bump web to 1.26');
  });
});

// UI4 — the panel redraws when the diff arrives or a failed load is retried; the focus stays in it.
test.describe('UI4: focus while the diff loads', () => {
  test('a focused tab and the Retry button keep the focus in the detail', async ({ page, skipper }) => {
    let answer = () => {};
    const held = new Promise<void>((resolve) => { answer = resolve; });
    let hits = 0;
    await page.route('**/api/events/*/diffs', async (route) => {
      hits += 1;
      if (hits > 1) return route.continue();
      await held;
      return route.fulfill({ status: 500, body: 'boom' });
    });
    await page.goto(`${skipper.baseURL}/`);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(diffRow(page)).toHaveCount(1);
    await rowOpener(page).click();

    const changes = panel(page).locator('[data-testid="detail-tab"][data-tab="changes"]');
    await changes.focus();
    answer();
    const retry = panel(page).locator('[data-testid="load-error"] button');
    await expect(retry).toBeVisible();
    await expect(changes).toBeFocused();

    await retry.focus();
    await page.keyboard.press('Enter');
    await expect(facts(page).locator('.dp-subject')).toHaveText('bump web to 1.26');
    await expect(panel(page)).toBeFocused();
  });
});
