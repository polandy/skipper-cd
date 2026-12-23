import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';
import { FORGE_URL } from '../fixtures/harness';
import type { PeerSpec, Skipper } from '../fixtures/harness';

// Maske G: Deploys stack search. See docs/dev/e2e-tests.md §4.8.
// Three startup deploys give three rows to filter; the filter is purely client-side.

test.use({ startOptions: { stacks: ['web', 'api', 'db'] } });

const rows = (page: Page) => page.locator('[data-testid="deploy-row"]');
const visibleRows = (page: Page) => page.locator('[data-testid="deploy-row"]:visible');
const row = (page: Page, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"]`);
const wrap = (page: Page) => page.locator('[data-testid="deploy-filter-wrap"]');
const input = (page: Page) => page.locator('[data-testid="deploy-filter"]');
const emptyNote = (page: Page) => page.locator('[data-testid="deploy-filter-empty"]');
const searchRow = (page: Page) => page.locator('[data-testid="deploy-search"]');

// UG1 — Desktop type-to-search: a printable key reveals the bar and seeds it, filtering rows by stack name; Esc clears, then folds the bar.
test('UG1: typing reveals the filter, narrows the rows, and Esc folds it away', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(rows(page)).toHaveCount(3);

  await expect(wrap(page)).toBeHidden();

  await page.keyboard.type('api');
  await expect(wrap(page)).toBeVisible();
  await expect(input(page)).toBeFocused();
  await expect(input(page)).toHaveValue('api');
  await expect(row(page, 'api')).toBeVisible();
  await expect(row(page, 'web')).toBeHidden();
  await expect(row(page, 'db')).toBeHidden();

  await page.keyboard.press('Escape');
  await expect(input(page)).toHaveValue('');
  await expect(visibleRows(page)).toHaveCount(3);
  await expect(wrap(page)).toBeVisible();

  await page.keyboard.press('Escape');
  await expect(wrap(page)).toBeHidden();
});

// UG2 — A query matching no stack hides every row and shows the "Nothing matches" note with a way out.
test('UG2: a non-matching query shows the empty note', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(rows(page)).toHaveCount(3);

  await page.keyboard.type('zzz');
  await expect(visibleRows(page)).toHaveCount(0);
  await expect(emptyNote(page)).toBeVisible();
  await expect(emptyNote(page).locator('.empty-main')).toHaveText('Nothing matches “zzz”.');
  await expect(emptyNote(page).locator('.empty-q')).toHaveText('zzz');

  // "Clear filters" is the way out: rows return and the note goes.
  await emptyNote(page).locator('[data-empty-action]').click();
  await expect(input(page)).toHaveValue('');
  await expect(visibleRows(page)).toHaveCount(3);
  await expect(emptyNote(page)).toBeHidden();
});

// UG3 — Mobile: the view-options popover carries a desktop-hidden "Search stacks" row that reveals and focuses the filter.
test('UG3: the mobile popover "Search stacks" row reveals and focuses the filter', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(rows(page)).toHaveCount(3);

  await page.locator('[data-testid="view-options-btn"]').click();
  await expect(page.locator('[data-testid="view-options"]')).toHaveClass(/\bopen\b/);
  await expect(searchRow(page)).toBeHidden();
  await page.keyboard.press('Escape');
  await expect(page.locator('[data-testid="view-options"]')).not.toHaveClass(/\bopen\b/);

  await page.setViewportSize({ width: 390, height: 800 });
  await expect(wrap(page)).toBeHidden();
  await page.locator('[data-testid="view-options-btn"]').click();
  await expect(searchRow(page)).toBeVisible();

  await searchRow(page).click();
  await expect(page.locator('[data-testid="view-options"]')).not.toHaveClass(/\bopen\b/);
  await expect(wrap(page)).toBeVisible();
  await expect(input(page)).toBeFocused();

  await page.keyboard.type('db');
  await expect(row(page, 'db')).toBeVisible();
  await expect(row(page, 'web')).toBeHidden();
  await expect(row(page, 'api')).toBeHidden();
});

const commitId = (page: Page, stack: string) =>
  row(page, stack).first().locator('[data-testid="row-sha"]');

// A startup deploy records no commit, so each stack gets its own push.
async function pushEach(page: Page, skipper: Skipper): Promise<void> {
  await page.goto(`${skipper.baseURL}/`);
  await expect(rows(page)).toHaveCount(3);
  for (const [i, stack] of ['web', 'api'].entries()) {
    skipper.setStackImage(stack, '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(rows(page)).toHaveCount(4 + i);
    await expect(row(page, stack).first()).toHaveAttribute('data-status', 'success');
  }
}

test('UG4: a deploy row shows its commit id without being opened', async ({ page, skipper }) => {
  await pushEach(page, skipper);
  await expect(commitId(page, 'web')).toHaveText(/^[0-9a-f]{7}$/);
  await expect(commitId(page, 'api')).toHaveText(/^[0-9a-f]{7}$/);
  await expect(page.locator('[data-testid="detail-panel"]')).toHaveCount(0);

  // The replayed history carries the commit too.
  const live = await commitId(page, 'web').textContent();
  await page.reload();
  await expect(rows(page)).toHaveCount(5);
  await expect(commitId(page, 'web')).toHaveText(live!);
  // The forge URL arrives after the replay; the replayed row must still link.
  await expect(commitId(page, 'web')).toHaveAttribute(
    'href',
    new RegExp(`^${FORGE_URL}/commit/${live}[0-9a-f]{33}$`),
  );

  for (const size of [{ width: 360, height: 800 }, { width: 390, height: 844 }, { width: 1194, height: 834 }]) {
    await page.setViewportSize(size);
    await expect
      .poll(() =>
        page.evaluate(() => {
          const root = document.documentElement;
          const past = [...document.querySelectorAll('[data-testid="deploys-table"] *')].filter(
            (el) => el.getBoundingClientRect().right > root.clientWidth + 0.5,
          );
          return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
        }),
      )
      .toEqual({ page: 0, past: [] });
  }
});

test('UG5: typing the first 7 characters of a commit leaves exactly that deploy', async ({
  page,
  skipper,
}) => {
  await pushEach(page, skipper);
  const sha = await commitId(page, 'web').textContent();
  expect(sha).toMatch(/^[0-9a-f]{7}$/);

  await page.locator('[data-testid="stack-search-btn"]').click();
  await expect(input(page)).toHaveAttribute('placeholder', 'Search stack or commit id');
  await input(page).fill(sha!);
  await expect(visibleRows(page)).toHaveCount(1);
  await expect(visibleRows(page)).toHaveAttribute('data-stack', 'web');
});

test('UG6: an unknown commit id shows the no-match state', async ({ page, skipper }) => {
  await pushEach(page, skipper);
  // A commit id is 40 hex digits of a SHA-1, so 41 of them name none.
  const unknown = '0'.repeat(41);

  await page.locator('[data-testid="stack-search-btn"]').click();
  await input(page).fill(unknown);
  await expect(visibleRows(page)).toHaveCount(0);
  await expect(emptyNote(page).locator('.empty-main')).toHaveText(`Nothing matches “${unknown}”.`);
});

test('UG7: the search placeholder is not clipped on a narrow phone', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(rows(page)).toHaveCount(3);
  await page.keyboard.type('a');
  await input(page).fill('');

  for (const width of [320, 360, 390]) {
    await page.setViewportSize({ width, height: 800 });
    await expect
      .poll(() =>
        input(page).evaluate((el: HTMLInputElement) => {
          const box = getComputedStyle(el);
          const hint = getComputedStyle(el, '::placeholder');
          const ctx = document.createElement('canvas').getContext('2d')!;
          ctx.font = `${hint.fontSize} ${hint.fontFamily}`;
          const room = el.clientWidth - parseFloat(box.paddingLeft) - parseFloat(box.paddingRight);
          return Math.max(0, Math.ceil(ctx.measureText(el.placeholder).width - room));
        }),
      )
      .toBe(0);
  }
});

test('UG9: beside a chip-only count the narrow placeholder is not drawn', async ({
  page,
  skipper,
}) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto(`${skipper.baseURL}/`);
  await expect(rows(page)).toHaveCount(3);
  await page.keyboard.type('a');
  await input(page).fill('');
  await page.locator('[data-testid="deploy-status-filter"] button').first().click();
  await expect(page.locator('#deploy-filter-count')).toHaveText('3/3');

  const drawn = await input(page).screenshot({ animations: 'disabled' });
  await input(page).evaluate((el: HTMLInputElement) => (el.placeholder = ''));
  const blank = await input(page).screenshot({ animations: 'disabled' });
  expect(drawn.equals(blank)).toBe(true);
});

const PEER_SHA = 'c0ffee1234567890c0ffee1234567890c0ffee12';

const hostB: PeerSpec = {
  name: 'host-b',
  state: {
    queue: { queued: [] },
    stacks: { roster: [] },
    health: { stacks: {} },
    app_links: { stacks: {} },
  },
  audit: [
    { stack: 'gitea', status: 'success', timestamp: new Date().toISOString(), duration_ms: 1400, changed_files: 1, commit_sha: PEER_SHA, id: 42 },
  ],
};

test.describe('with a peer', () => {
  test.use({ startOptions: { stacks: ['web'], hostName: 'host-a', peers: [hostB] } });

  test('UG8: a commit id finds the deploy of a peer', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(rows(page)).toHaveCount(2);

    await page.locator('[data-testid="stack-search-btn"]').click();
    await input(page).fill(PEER_SHA.slice(0, 7));
    await expect(visibleRows(page)).toHaveCount(1);
    await expect(visibleRows(page)).toHaveAttribute('data-host', 'host-b');
  });
});
