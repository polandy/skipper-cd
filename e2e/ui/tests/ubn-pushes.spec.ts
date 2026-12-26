import type { Page } from '@playwright/test';
import { test, expect } from '../fixtures/test';
import { openHostsDrawer } from '../fixtures/hosts-drawer';
import type { Skipper } from '../fixtures/harness';

// Maske BN: Activity lists pushes, each with one answer. See docs/dev/e2e-tests.md §4.67.

const entries = (page: Page) => page.getByTestId('push-entry');
const newest = (page: Page) => entries(page).first();
const answer = (page: Page) => newest(page).locator('.badge');
const chip = (page: Page, key: string) =>
  page.locator(`[data-testid="answer-chips"] [data-chip="${key}"]`);
const mode = (page: Page) => page.getByTestId('activity-mode');
const search = (page: Page) => page.getByTestId('deploy-filter');
const row = (page: Page, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"]`);

const HEALTHY = [{ Service: 'app', State: 'running', Health: 'healthy' }];
const UNHEALTHY = [{ Service: 'app', State: 'running', Health: 'unhealthy' }];

test.use({ activityMode: 'pushes' });

// A flash lasts under two seconds, so the page records each one instead of the test catching it.
type Flashed = { flashed: string[] };
const flashed = (page: Page) => page.evaluate(() => (window as unknown as Flashed).flashed);
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    const w = window as unknown as Flashed;
    w.flashed = [];
    new MutationObserver((changes) => {
      changes.forEach((c) => {
        const row = c.target as HTMLElement;
        if (row.dataset.testid === 'deploy-row' && row.classList.contains('jump-target') && !String(c.oldValue).includes('jump-target'))
          w.flashed.push(`${row.dataset.host}/${row.dataset.stack}/${row.dataset.eventId}`);
      });
    }).observe(document, { subtree: true, attributes: true, attributeFilter: ['class'], attributeOldValue: true });
  });
});

// Opens Activity and waits for the entry of the startup deploys.
async function openActivity(page: Page, skipper: Skipper) {
  await page.goto(`${skipper.baseURL}/`);
  await expect(entries(page)).toHaveCount(1);
  await expect(answer(page)).toHaveText('Live');
}

async function push(skipper: Skipper, ...stacks: string[]) {
  stacks.forEach((s) => skipper.setStackImage(s, '1.26'));
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
}

test.describe('two stacks', () => {
  test.use({ startOptions: { stacks: ['web', 'db'] } });

  test('UBN1: one push to two stacks is one entry reading Live', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    await expect(page.getByText('One entry per push, newest first.')).toBeVisible();
    await expect(page.getByTestId('push-list').getByTestId('deploy-day')).toHaveText('Today');

    await push(skipper, 'web', 'db');

    await expect(entries(page)).toHaveCount(2);
    await expect(answer(page)).toHaveText('Live');
    await expect(newest(page)).toContainText('db, web');
    await expect(newest(page)).toContainText(skipper.originHead().slice(0, 7));
    await expect(page.getByTestId('deploy-row').first()).toBeHidden();
    await expect(
      page.getByText(
        'skipper keeps a limited number of recent deploys here. Older outcomes are in each stack’s History.',
      ),
    ).toBeVisible();
  });

  test('UBN6: a filter without match offers Show all', async ({ page, skipper }) => {
    await openActivity(page, skipper);

    await search(page).fill('no-such-stack');

    await expect(entries(page)).toHaveCount(0);
    await expect(page.getByText('Nothing in this filter')).toBeVisible();
    await expect(page.getByText('skipper keeps a limited number')).toBeHidden();
    await page.getByRole('button', { name: 'Show all' }).click();
    await expect(search(page)).toHaveValue('');
    await expect(entries(page)).toHaveCount(1);
    await expect(chip(page, 'all')).toHaveAttribute('aria-checked', 'true');
  });

  test('UBN7: a tap on a push shows its deploys', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    await push(skipper, 'web', 'db');
    await expect(entries(page)).toHaveCount(2);
    await expect(newest(page)).toContainText('db, web');
    await expect(answer(page)).toHaveText('Live');
    await chip(page, 'live').click();
    await search(page).fill('web');

    await newest(page).click();

    await expect(mode(page)).toHaveValue('deploys');
    await expect(chip(page, 'all')).toHaveAttribute('aria-checked', 'true');
    await expect(search(page)).toHaveValue('');
    const id = await row(page, 'db').first().getAttribute('data-event-id');
    await expect.poll(() => flashed(page)).toContain(`/db/${id}`);
  });

  test('UBN9: the mode survives a reload', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    await expect(mode(page)).toHaveValue('pushes');

    await mode(page).selectOption('deploys');
    await page.reload();

    await expect(mode(page)).toHaveValue('deploys');
    await expect(row(page, 'web')).toBeVisible();
    await expect(entries(page)).toHaveCount(0);
  });

  test('UBN12: the search finds a push by its head', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    await push(skipper, 'web');
    await expect(entries(page)).toHaveCount(2);

    await search(page).fill(skipper.originHead().slice(0, 7));

    await expect(entries(page)).toHaveCount(1);
    await expect(newest(page)).toContainText('web');
    await expect(page.locator('#deploy-filter-count')).toHaveText('1/2');
  });

  test('UBN20: a Find deploy result shows its row in Single deploys', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    await push(skipper, 'web');
    await expect(entries(page)).toHaveCount(2);
    await expect(answer(page)).toHaveText('Live');
    const sha = skipper.originHead().slice(0, 7);

    await page.getByTestId('stack-search-btn').click();
    await page.getByTestId('find-input').fill(sha);
    await page.getByTestId('find-dialog').locator('button[data-find="deploy"]').click();

    await expect(mode(page)).toHaveValue('deploys');
    await expect(search(page)).toHaveValue(sha);
    await expect(page.locator(`[data-testid="deploy-row"][data-commit^="${sha}"]`)).toBeVisible();
  });

  test('UBN13: a push that changes no stack is not a button', async ({ page, skipper }) => {
    await openActivity(page, skipper);

    skipper.setRepoFile('README.md', 'a note\n');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    await expect(entries(page)).toHaveCount(2);
    await expect(answer(page)).toHaveText('Nothing to deploy');
    await expect(page.locator('button[data-testid="push-entry"]')).toHaveCount(1);
    await chip(page, 'nothing').click();
    await expect(entries(page)).toHaveCount(1);
    // Single deploys has no such row, so the chip goes back to All.
    await mode(page).selectOption('deploys');
    await expect(chip(page, 'all')).toHaveAttribute('aria-checked', 'true');
    await expect(row(page, 'web')).toBeVisible();
  });

  test('UBN14: a tap unfolds the fold that hides the row', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    for (const [i, tag] of ['1.26', '1.27', '1.28'].entries()) {
      skipper.setStackImage('web', tag);
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
      await expect(entries(page)).toHaveCount(i + 2);
      await expect(answer(page)).toHaveText('Live');
    }

    // The oldest bump: its row lies under the fold of web's deploys.
    await entries(page).nth(2).click();

    // Rows run newest first, so web's third one is the first bump's.
    const bump = row(page, 'web').nth(2);
    await expect(bump).toBeVisible();
    const id = await bump.getAttribute('data-event-id');
    await expect.poll(() => flashed(page)).toContain(`/web/${id}`);
    await expect(page.getByTestId('deploy-fold')).toHaveAttribute('aria-expanded', 'true');
  });
});

test.describe('a failing up', () => {
  // up#1 and #2 are the startup deploys, #3 is the push, #4 its rollback.
  test.use({ startOptions: { stacks: ['web', 'db'], stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '3' } } });

  test('UBN2: a failed stack makes the push Not live', async ({ page, skipper }) => {
    await openActivity(page, skipper);

    await push(skipper, 'web');

    await expect(entries(page)).toHaveCount(2);
    await expect(answer(page)).toHaveText('Not live');
  });

  test('UBN4: Problems leaves the failed push and counts it', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    await push(skipper, 'web');
    await expect(answer(page)).toHaveText('Not live');

    await expect(chip(page, 'problems').locator('.sc-count')).toHaveText('1');
    await chip(page, 'problems').click();

    await expect(entries(page)).toHaveCount(1);
    await expect(answer(page)).toHaveText('Not live');
  });
});

test.describe('a phase without a roster row', () => {
  test.use({ startOptions: { stacks: ['web'], projectDirSync: true } });

  test('UBN15: a Now failure lands on its row in Single deploys', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    skipper.dirtyProjectDir();
    await push(skipper, 'web');
    await expect(answer(page)).toHaveText('Not live');
    await page.locator('[data-testid="view-toggle"] button[data-view="now"]').click();

    await page.locator('[data-testid="now-entry"][data-stack="_project_dir"]').click();

    await expect(mode(page)).toHaveValue('deploys');
    await expect.poll(() => flashed(page)).toContainEqual(expect.stringContaining('/_project_dir/'));
  });
});

test.describe('one stack', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  test('UBN3: a running push reads Deploying and settles', async ({ page, skipper }) => {
    // A fixed clock keeps the relative time, and with it the entry's markup, from moving on.
    await page.clock.setFixedTime(new Date(Date.now() + 600_000));
    await openActivity(page, skipper);
    const startup = await newest(page).elementHandle();
    skipper.hold();

    await push(skipper, 'web');

    await expect(answer(page)).toHaveText('Deploying');
    skipper.release();
    await expect(answer(page)).toHaveText('Live');
    await expect(entries(page)).toHaveCount(2);
    // The entry nothing changed about was never replaced.
    expect(await startup.evaluate((node) => node.isConnected)).toBe(true);
  });

  test('UBN19: a focused entry that leaves the chip hands the focus to it', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    expect(await skipper.postAutosync('web', false)).toBe(200);
    await push(skipper, 'web');
    await expect(answer(page)).toHaveText('Not live yet');
    await chip(page, 'waiting').click();
    await newest(page).focus();

    expect(await skipper.postAutosync('web', true)).toBe(200);

    await expect(entries(page)).toHaveCount(0);
    await expect(chip(page, 'waiting')).toBeFocused();
  });

  test('UBN8: a waiting stack turns its push to Live when it is resumed', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    expect(await skipper.postAutosync('web', false)).toBe(200);
    await push(skipper, 'web');
    await expect(answer(page)).toHaveText('Not live yet');
    await newest(page).focus();
    const id = await newest(page).getAttribute('data-push');

    expect(await skipper.postAutosync('web', true)).toBe(200);

    await expect(answer(page)).toHaveText('Live');
    await expect(newest(page)).toHaveAttribute('data-push', id!);
    await expect(newest(page)).toBeFocused();
    await expect(entries(page)).toHaveCount(2);
  });
});

test.describe('a removal', () => {
  test.use({ startOptions: { stacks: ['web', 'db'], discovery: {}, healthPoll: 1 } });

  test('UBN16: a removal leads to the unfolded group of what still runs', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    skipper.setOrphans([{ project: 'db', workingDir: `${skipper.stacksBaseDir}/db`, name: 'db-app-1' }]);
    skipper.removeStack('db');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    const gone = entries(page).filter({ hasText: 'db left Git' });
    await expect(gone.locator('.badge')).toHaveText('Removed from Git');

    // The orphan poll has seen it once the header of the group counts it.
    await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
    await expect(page.getByTestId('orphans-count')).toHaveText('1');
    await page.getByTestId('orphans-head').click();
    await expect(page.getByTestId('orphans-head')).toHaveAttribute('aria-expanded', 'false');
    await page.locator('[data-testid="view-toggle"] button[data-view="deploys"]').click();

    await gone.click();

    await expect(page.getByTestId('stacks-view')).toBeVisible();
    await expect(page.getByTestId('orphans-head')).toHaveAttribute('aria-expanded', 'true');
    await expect(page.getByTestId('orphans-head')).toBeInViewport();
  });
});

test.describe('health', () => {
  test.use({ startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: HEALTHY } } });

  test('UBN10: an unhealthy stack turns its push to Deployed, not healthy', async ({ page, skipper }) => {
    await openActivity(page, skipper);

    skipper.setStackHealth('web', UNHEALTHY);
    await expect(answer(page)).toHaveText('Deployed, not healthy');

    skipper.setStackHealth('web', HEALTHY);
    await expect(answer(page)).toHaveText('Live');
  });
});

test.describe('self-heal', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      healthPoll: 1,
      selfHeal: true,
      selfHealMinUnhealthyPolls: 1,
      selfHealCooldownSeconds: 1,
      selfHealMaxAttempts: 5,
      initialHealth: { web: HEALTHY },
    },
  });

  test('UBN17: a tap on a heal opens that stack', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    const ups = skipper.dockerUps('web');
    skipper.setStackHealth('web', UNHEALTHY);
    await expect(() => expect(skipper.dockerUps('web')).toBeGreaterThan(ups)).toPass();
    skipper.setStackHealth('web', HEALTHY);
    const heal = entries(page).filter({ hasText: 'skipper healed web' }).first();
    await expect(heal).toBeVisible();

    await heal.click();

    await expect(page.getByTestId('stacks-view')).toBeVisible();
    await expect(page.locator('[data-testid="detail-panel"][data-stack="web"]')).toBeVisible();
  });
});

test.describe('no stack', () => {
  test.use({ startOptions: { stacks: [] } });

  test('UBN11: no push: the empty state', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(page.getByText('No push yet')).toBeVisible();
    await expect(
      page.getByText('Every push to the deploy repo appears here with one answer: is it live?'),
    ).toBeVisible();
    await mode(page).selectOption('deploys');
    await expect(page.getByText('No deploys yet.')).toBeVisible();
  });
});

test.describe('five stacks', () => {
  const names = ['alpha-service', 'bravo-service', 'charlie-service', 'delta-service', 'echo-service'];
  test.use({ startOptions: { stacks: names } });

  test('UBN5: at 320 px an entry with five stacks fits', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    await expect(newest(page)).toContainText('+2');

    for (const [width, height] of [[320, 700], [360, 800], [390, 844], [1194, 834]]) {
      await page.setViewportSize({ width, height });
      const overflow = await page.evaluate(() => {
        const root = document.documentElement;
        const past = Array.from(document.querySelectorAll('main *'))
          .filter((el) => el.getClientRects().length && el.getBoundingClientRect().right > root.clientWidth + 0.5)
          .map((el) => el.id || el.getAttribute('class'));
        return { scroll: root.scrollWidth - root.clientWidth, past };
      });
      expect(overflow, `${width}px`).toEqual({ scroll: 0, past: [] });
      // The names wrap: a cut line would hide the "+2".
      const cut = await newest(page)
        .locator('.pe-names')
        .evaluate((el) => el.scrollWidth - el.clientWidth);
      expect(cut, `${width}px names`).toBe(0);
    }
  });
});

test.describe('two hosts', () => {
  const at = new Date(Date.now() - 3600_000).toISOString();
  test.use({
    startOptions: {
      stacks: ['web'],
      hostName: 'host-a',
      peers: [
        {
          name: 'host-b',
          snapshot: { stacks: { roster: [], disabled: [] }, health: { stacks: {} }, app_links: { stacks: {} } },
          audit: [{ id: 42, stack: 'gitea', status: 'success', timestamp: at, commit_sha: 'aaa1111' }],
        },
      ],
    },
  });

  test('UBN18: a peer’s push is listed, filtered by host and leads to its row', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    const peer = entries(page).filter({ hasText: 'gitea' });
    await expect(peer).toContainText('host-b');
    await expect(entries(page)).toHaveCount(2);

    await openHostsDrawer(page);
    await page.locator('[data-testid="host-row"][data-host="host-b"]').click();
    await expect(entries(page)).toHaveCount(1);
    await expect(newest(page)).toContainText('web');
    await page.locator('[data-testid="host-row"][data-host="host-b"]').click();
    await expect(entries(page)).toHaveCount(2);
    // The selection covers this host's pushes too.
    await page.locator('[data-testid="host-row"][data-host="host-a"]').click();
    await expect(entries(page)).toHaveCount(1);
    await expect(newest(page)).toContainText('gitea');
    await page.locator('[data-testid="host-row"][data-host="host-a"]').click();
    await page.keyboard.press('Escape');

    await peer.click();

    await expect.poll(() => flashed(page)).toContain('host-b/gitea/42');
  });
});
