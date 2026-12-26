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

const pushPage = (page: Page) => page.getByTestId('push-page');
const sentence = (page: Page) => page.getByTestId('push-answer');
const item = (page: Page, stack: string) =>
  page.locator(`[data-testid="push-item"][data-stack="${stack}"]`);
const changed = (page: Page, stack: string) => item(page, stack).getByRole('button', { name: /What changed/ });

// Opens the page of a fresh push of web.
async function openPushPage(page: Page, skipper: Skipper) {
  await openActivity(page, skipper);
  await push(skipper, 'web');
  await expect(entries(page)).toHaveCount(2);
  await expect(answer(page)).toHaveText('Live');
  await newest(page).click();
}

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

  test('UBN13: a push that changes no stack opens its page', async ({ page, skipper }) => {
    await openActivity(page, skipper);

    skipper.setRepoFile('README.md', 'a note\n');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    await expect(entries(page)).toHaveCount(2);
    await expect(answer(page)).toHaveText('Nothing to deploy');
    await newest(page).click();
    await expect(sentence(page)).toHaveText('Nothing to deploy.');
    await expect(item(page, 'web')).toContainText('nothing to deploy');
    await page.getByRole('button', { name: /^(Back|Close)/ }).click();
    await chip(page, 'nothing').click();
    await expect(entries(page)).toHaveCount(1);
    // Single deploys has no such row, so the chip goes back to All.
    await mode(page).selectOption('deploys');
    await expect(chip(page, 'all')).toHaveAttribute('aria-checked', 'true');
    await expect(row(page, 'web')).toBeVisible();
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
          audit: [{ id: 42, stack: 'gitea', status: 'success', timestamp: at, commit_sha: 'aaa1111', changed_files: 1 }],
        },
      ],
    },
  });

  test('UBN18: a peer’s push is listed, filtered by host and opens its page', async ({ page, skipper }) => {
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

    // An unreachable peer: its proxy fails.
    await page.route('**/api/peers/host-b/events/42/diffs', (route) => route.abort());
    await peer.click();

    await expect(sentence(page)).toHaveText('Yes. It is live.');
    await expect(item(page, 'gitea').locator('.badge')).toHaveText('live');
    await item(page, 'gitea').getByRole('button', { name: /What changed/ }).click();
    await expect(item(page, 'gitea').getByTestId('push-diff')).toContainText('Could not load what changed.');
    await page.unroute('**/api/peers/host-b/events/42/diffs');
    await item(page, 'gitea').getByRole('button', { name: 'Try again' }).click();
    await expect(item(page, 'gitea').getByTestId('push-diff')).toContainText('no longer kept');
  });
});

test.describe('the push page', () => {
  test.use({ startOptions: { stacks: ['web', 'db'] } });

  test('UBN21: a push page says Yes. It is live.', async ({ page, skipper }) => {
    await openPushPage(page, skipper);

    await expect(pushPage(page)).toContainText('Is it live?');
    await expect(sentence(page)).toHaveText('Yes. It is live.');
    await expect(pushPage(page)).toContainText(skipper.originHead().slice(0, 7));
    await expect(item(page, 'web').locator('.badge')).toHaveText('live');
    await expect(item(page, 'db')).toHaveCount(0);
  });

  test('UBN23: What changed shows the diff of a stack', async ({ page, skipper }) => {
    const asked: string[] = [];
    page.on('request', (r) => {
      if (r.url().endsWith('/diffs')) asked.push(r.url());
    });
    await openPushPage(page, skipper);
    await expect(changed(page, 'web')).toHaveAttribute('aria-expanded', 'false');
    expect(asked).toEqual([]);

    await changed(page, 'web').click();

    await expect(item(page, 'web').getByTestId('diff-panel')).toContainText('1.26');
    await expect(changed(page, 'web')).toBeFocused();
    await expect(pushPage(page).getByText('Commits in this push 1')).toBeVisible();
    expect(asked).toHaveLength(1);
  });

  test('UBN24: the link #activity/push/<id> opens the page after a reload', async ({ page, skipper }) => {
    await openPushPage(page, skipper);
    await expect(sentence(page)).toHaveText('Yes. It is live.');
    const hash = await page.evaluate(() => location.hash);
    expect(hash).toMatch(/^#activity\/push\/[^/]+$/);

    await page.reload();

    await expect(sentence(page)).toHaveText('Yes. It is live.');
    await expect(mode(page)).toHaveValue('pushes');
    expect(await page.evaluate(() => location.hash)).toBe(hash);

    await page.goto(`${skipper.baseURL}/#activity/push/%3Anone`);
    await page.reload();
    await expect(pushPage(page)).toContainText(
      'This push is no longer in the list. Older outcomes are in each stack’s History.',
    );
  });

  test('UBN25: Back returns to the list at 390 px', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await openPushPage(page, skipper);
    await expect(pushPage(page)).toBeVisible();

    await page.getByTestId('detail-back').click();

    await expect(pushPage(page)).toHaveCount(0);
    await expect(entries(page)).toHaveCount(2);
    await expect(newest(page)).toBeFocused();
    expect(await page.evaluate(() => location.hash)).toBe('');
    // Browser Back does the same.
    await newest(page).click();
    await expect(pushPage(page)).toBeVisible();
    await page.goBack();
    await expect(pushPage(page)).toHaveCount(0);
    await expect(entries(page)).toHaveCount(2);
  });

  test('UBN27: the push page fits the phone and tablet widths', async ({ page, skipper }) => {
    await openPushPage(page, skipper);
    await changed(page, 'web').click();
    await expect(item(page, 'web').getByTestId('diff-panel')).toBeVisible();

    for (const [width, height] of [[320, 700], [360, 800], [390, 844], [1194, 834], [1280, 800]]) {
      await page.setViewportSize({ width, height });
      const overflow = await page.evaluate(() => {
        const root = document.documentElement;
        // A diff line scrolls inside its own box.
        const past = Array.from(document.querySelectorAll('[data-testid="push-page"] *'))
          .filter((el) => !el.closest('.diff-content'))
          .filter((el) => el.getClientRects().length && el.getBoundingClientRect().right > root.clientWidth + 0.5)
          .map((el) => el.getAttribute('class'));
        return { scroll: root.scrollWidth - root.clientWidth, past };
      });
      expect(overflow, `${width}px`).toEqual({ scroll: 0, past: [] });
    }
  });
});

test.describe('closing and leaving the push page', () => {
  test.use({ startOptions: { stacks: ['web'] }, viewport: { width: 1280, height: 800 } });

  test('UBN28: Escape closes the page from its entry and after a deep link', async ({ page, skipper }) => {
    await openPushPage(page, skipper);
    await expect(pushPage(page)).toBeVisible();
    await expect(newest(page)).toBeFocused();

    await page.keyboard.press('Escape');

    await expect(pushPage(page)).toHaveCount(0);
    await expect(newest(page)).toBeFocused();
    await newest(page).click();
    await page.reload();
    await expect(sentence(page)).toHaveText('Yes. It is live.');

    await page.keyboard.press('Escape');

    await expect(pushPage(page)).toHaveCount(0);
    expect(await page.evaluate(() => location.hash)).toBe('');
  });

  test('UBN29: a second tap on the open entry closes the page', async ({ page, skipper }) => {
    await openPushPage(page, skipper);
    await expect(pushPage(page)).toBeVisible();

    await newest(page).click();

    await expect(pushPage(page)).toHaveCount(0);
  });

  test('UBN30: a stack name on the page opens that stack', async ({ page, skipper }) => {
    await openPushPage(page, skipper);

    await item(page, 'web').getByRole('button', { name: 'web', exact: true }).click();

    await expect(page.getByTestId('stacks-view')).toBeVisible();
    await expect(page.locator('[data-testid="detail-panel"][data-stack="web"]')).toBeVisible();
  });

  test('UBN32: closing the page of a filtered-out entry hands the focus to the chip', async ({ page, skipper }) => {
    await openPushPage(page, skipper);
    await search(page).fill('no-such-stack');
    await expect(entries(page)).toHaveCount(0);

    await page.getByTestId('detail-close').click();

    await expect(pushPage(page)).toHaveCount(0);
    await expect(chip(page, 'all')).toBeFocused();
  });
});

test.describe('a deselected host', () => {
  const at = new Date(Date.now() - 3600_000).toISOString();
  test.use({
    startOptions: {
      stacks: ['web'],
      hostName: 'host-a',
      peers: [
        {
          name: 'host-b',
          snapshot: { stacks: { roster: [], disabled: [] }, health: { stacks: {} }, app_links: { stacks: {} } },
          audit: [{ id: 42, stack: 'gitea', status: 'success', timestamp: at, commit_sha: 'aaa1111', changed_files: 1 }],
        },
      ],
    },
  });

  test('UBN31: the Now card and the page still show its push', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(entries(page)).toHaveCount(2);
    await openHostsDrawer(page);
    await page.locator('[data-testid="host-row"][data-host="host-a"]').click();
    await expect(entries(page)).toHaveCount(1);
    await page.keyboard.press('Escape');

    await page.locator('[data-testid="view-toggle"] button[data-view="now"]').click();
    const card = page.getByTestId('now-latest-push');
    await expect(card).toContainText('web');
    await card.click();

    await expect(sentence(page)).toHaveText('Yes. It is live.');
    await expect(item(page, 'web')).toHaveCount(1);
  });
});

test.describe('the page of a failed push', () => {
  test.use({ startOptions: { stacks: ['web', 'db'], stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '3' } } });

  test('UBN22: a failed push says No. and shows the failing stack’s output', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    await push(skipper, 'web');
    await expect(answer(page)).toHaveText('Not live');

    await newest(page).click();

    await expect(sentence(page)).toHaveText('No.');
    await expect(item(page, 'web')).toContainText('not live');
    await expect(item(page, 'web').getByTestId('deploy-output')).toContainText('exit status 1');
    await expect(changed(page, 'web')).toHaveAttribute('aria-expanded', 'true');
    await expect(item(page, 'web').getByTestId('diff-panel')).toBeVisible();
  });
});

test.describe('the page of a running push', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  test('UBN26: the page follows a running push to its end', async ({ page, skipper }) => {
    await openActivity(page, skipper);
    skipper.hold();
    await push(skipper, 'web');
    await expect(answer(page)).toHaveText('Deploying');
    await newest(page).click();
    await expect(sentence(page)).toHaveText('Not yet. The deploy is running.');
    await expect(item(page, 'web')).toContainText('waiting');
    const root = await pushPage(page).elementHandle();

    skipper.release();

    await expect(sentence(page)).toHaveText('Yes. It is live.');
    expect(await root.evaluate((node) => node.isConnected)).toBe(true);
  });
});
