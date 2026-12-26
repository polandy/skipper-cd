import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';
import type { Skipper } from '../fixtures/harness';

// Maske BJ: grouping in the Stacks view (UBJ1-UBJ25). See docs/dev/e2e-tests.md §4.63.

const done = (name: string) => ({ name, last_status: 'success' });

test.use({
  startOptions: {
    stacks: ['api', 'web'],
    hostName: 'host-a',
    healthPoll: 1,
    initialHealth: {
      api: [{ Service: 'api', State: 'running', Health: 'healthy' }],
      web: [{ Service: 'web', State: 'running', Health: 'unhealthy' }],
    },
    peers: [
      { name: 'host-b', snapshot: { stacks: { roster: [done('gitea')] } } },
      { name: 'host-c', snapshot: { stacks: { roster: [{ name: 'old', disabled: true }] } } },
    ],
  },
});

const rows = (page: Page) => page.getByTestId('roster-row');
const heads = (page: Page) => page.getByTestId('roster-group-head');
const groups = (page: Page) =>
  heads(page).evaluateAll((els) => els.filter((e) => e.checkVisibility()).map((e) => (e as HTMLElement).dataset.group));
const groupSelect = (page: Page) => page.getByLabel('Group by');

async function openStacks(page: Page, baseURL: string) {
  await page.goto(`${baseURL}/`);
  await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
  await expect(rows(page)).toHaveCount(3);
  await expect(page.locator('[data-testid="roster-row"][data-stack="web"]')).toHaveAttribute('data-health', 'unhealthy');
}

test('UBJ1: groups by state by default, trouble first', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(groupSelect(page)).toHaveValue('state');
  await expect(heads(page).first()).toHaveText('Needs you 1');
  await expect(heads(page)).toHaveText(['Needs you 1', 'Healthy 2', 'Parked or not deployed yet 1']);
});

test('UBJ2: group by host shows one heading per host and no Host column', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  const hostHeader = page.locator('.roster-list-header .rh-host');
  await expect(hostHeader).toBeVisible();
  await groupSelect(page).selectOption({ label: 'Host' });
  await expect(heads(page)).toHaveText([/host-a\s*2\s*1 needs you$/, /host-b\s*1$/, /host-c\s*1$/]);
  await expect(hostHeader).toBeHidden();
  await expect(rows(page).first().locator('.roster-host')).toBeHidden();
});

test('UBJ3: a chip filter removes empty groups', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await page.locator('[data-testid="roster-chips"] [data-chip="need"]').click();
  await expect(page.getByTestId('roster-filter-count')).toHaveText('Showing 1 of 4 stacks');
  expect(await groups(page)).toEqual(['need']);
  await page.locator('[data-testid="roster-chips"] [data-chip="all"]').click();
  expect(await groups(page)).toEqual(['need', 'healthy', 'idle']);
});

test('UBJ4: Nothing gives one flat list', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(heads(page)).toHaveCount(3);
  await groupSelect(page).selectOption({ label: 'Nothing' });
  await expect(heads(page)).toHaveCount(0);
  await expect(rows(page).filter({ visible: true })).toHaveCount(4);
  await expect(rows(page).first()).toHaveAttribute('data-stack', 'web');
});

test('UBJ5: the choice survives a reload', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await groupSelect(page).selectOption({ label: 'Host' });
  await page.reload();
  await expect(groupSelect(page)).toHaveValue('host');
  await expect(heads(page)).toHaveCount(3);
});

test('UBJ6: at 320 px headings and selects fit', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  for (const by of ['state', 'host']) {
    await page.getByTestId('roster-group').selectOption(by);
    for (const size of [
      { width: 320, height: 640 },
      { width: 360, height: 800 },
      { width: 390, height: 844 },
      { width: 744, height: 1133 },
      { width: 1194, height: 834 },
    ]) {
      await page.setViewportSize(size);
      // Below 1000 px the selects are in the Filter sheet.
      if (size.width < 1000) await page.locator('[data-testid="filter-open"][data-view="stacks"]').click();
      const fit = await page.evaluate(() => {
        const root = document.documentElement;
        const past = [...document.querySelectorAll<HTMLElement>('#stacks-view *, #filter-dialog *')]
          .filter((e) => e.checkVisibility() && e.getBoundingClientRect().right > root.clientWidth + 0.5)
          .map((e) => e.className || e.tagName);
        const box = (id: string) => document.querySelector(`[data-testid="${id}"]`)!.getBoundingClientRect();
        const sort = box('roster-sort');
        const group = box('roster-group');
        return {
          overflow: root.scrollWidth - root.clientWidth,
          past,
          sameLine: Math.abs(sort.top - group.top) < 1,
          widths: Math.abs(sort.width - group.width),
        };
      });
      expect(fit.overflow, `${by} ${size.width}px`).toBeLessThanOrEqual(0);
      expect(fit.past, `${by} ${size.width}px`).toEqual([]);
      if (size.width <= 700) {
        expect(fit.sameLine, `${size.width}px`).toBe(true);
        expect(fit.widths, `${size.width}px`).toBeLessThan(1);
      }
      if (size.width < 1000) await page.getByTestId('filter-done').click();
    }
  }
});

const row = (page: Page, stack: string) => page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);
/** placed lists headings and rows as shown, a heading as `[key]`. */
const placed = (page: Page) =>
  page.getByTestId('roster-list').evaluate((list) =>
    [...list.querySelectorAll<HTMLElement>('[data-testid="roster-group-head"], [data-testid="roster-row"]')]
      .filter((e) => e.checkVisibility())
      .map((e) => (e.dataset.group ? `[${e.dataset.group}]` : e.dataset.stack)),
  );

test('UBJ8: a peers refresh under an open panel keeps every row in its group', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await row(page, 'gitea').click();
  await expect(page.locator('[data-testid="detail-panel"][data-stack="gitea"]')).toBeVisible();
  skipper.setPeerSnapshot('host-b', { stacks: { roster: [{ name: 'gitea', last_status: 'failed' }] } });
  await expect(row(page, 'gitea').getByTestId('stack-state')).toHaveText('update failed');
  expect(await placed(page)).toEqual(['[need]', 'web', '[healthy]', 'api', 'gitea', '[idle]']);
});

test('UBJ9: an unselected host contributes no rows and no heading', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await groupSelect(page).selectOption('host');
  await page.getByTestId('hosts-btn').click();
  await expect(page.getByTestId('hosts-drawer')).toHaveAttribute('data-settled', 'true');
  await page.locator('[data-testid="host-row"][data-host="host-b"]').click();
  await expect(row(page, 'gitea')).toBeHidden();
  expect(await placed(page)).toEqual(['[host-a]', 'web', 'api', '[host-c]', 'old']);
  await page.getByTestId('hosts-all-btn').click();
  await expect(row(page, 'gitea')).toBeVisible();
  await expect(heads(page)).toHaveCount(3);
});

test('UBJ10: a peers refresh under an open own panel keeps every row in its group', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  const before = ['[need]', 'web', '[healthy]', 'api', 'gitea', '[idle]'];
  await row(page, 'api').click();
  await expect(page.locator('[data-testid="detail-panel"][data-stack="api"]')).toBeVisible();
  skipper.setStackHealth('api', [{ Service: 'api', State: 'running', Health: 'unhealthy' }]);
  await expect(row(page, 'api').getByTestId('stack-state')).toHaveText('not healthy');
  await page.evaluate(() => (window as unknown as { App: { roster: { refreshPeerRosterRows(): void } } }).App.roster.refreshPeerRosterRows());
  expect(await placed(page)).toEqual(before);
});

const head = (page: Page, key: string) => page.locator(`[data-testid="roster-group-head"][data-group="${key}"]`);
const chip = (page: Page, id: string) => page.locator(`[data-testid="roster-chips"] [data-chip="${id}"]`);

test('UBJ11: a folded group stays folded after a reload', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await head(page, 'healthy').click();
  await expect(head(page, 'healthy')).toHaveAttribute('aria-expanded', 'false');
  await expect(head(page, 'healthy')).toBeFocused();
  await expect(row(page, 'api')).toHaveCount(0);
  await page.reload();
  await expect(head(page, 'healthy')).toHaveAttribute('aria-expanded', 'false');
  await expect(row(page, 'web')).toBeVisible();
  await expect(row(page, 'api')).toHaveCount(0);
  await head(page, 'healthy').click();
  await expect(row(page, 'api')).toBeVisible();
});

test('UBJ12: Parked or not deployed yet starts folded, and stays open once opened', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(head(page, 'idle')).toHaveAttribute('aria-expanded', 'false');
  await expect(row(page, 'old')).toHaveCount(0);
  await head(page, 'idle').click();
  await expect(row(page, 'old')).toBeVisible();
  await page.reload();
  await expect(head(page, 'idle')).toHaveAttribute('aria-expanded', 'true');
  await expect(row(page, 'old')).toBeVisible();
});

test('UBJ13: a deep link unfolds the group of its stack for the visit only', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await head(page, 'healthy').click();
  await expect(row(page, 'api')).toHaveCount(0);
  await page.goto('about:blank');
  await page.goto(`${skipper.baseURL}/#stacks/api`);
  await expect(page.locator('[data-testid="detail-panel"][data-stack="api"]')).toBeVisible();
  await expect(row(page, 'api')).toBeVisible();
  await page.goto('about:blank');
  await page.goto(`${skipper.baseURL}/`);
  await expect(head(page, 'healthy')).toHaveAttribute('aria-expanded', 'false');
  await expect(row(page, 'api')).toHaveCount(0);
});

test('UBJ14: a chip or a search shows every group unfolded', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await head(page, 'healthy').click();
  await chip(page, 'ok').click();
  await expect(row(page, 'api')).toBeVisible();
  await expect(head(page, 'healthy')).toHaveAttribute('aria-expanded', 'true');
  await chip(page, 'need').click();
  await expect(head(page, 'need')).toHaveAttribute('aria-disabled', 'true');
  // In-page click: Playwright would wait for the aria-disabled heading to become enabled.
  await page.evaluate(() => document.querySelector<HTMLElement>('[data-testid="roster-group-head"][data-group="need"]')!.click());
  await chip(page, 'all').click();
  await expect(row(page, 'web')).toBeVisible(); // the narrowed click stored no fold
  await expect(row(page, 'api')).toHaveCount(0);
  await page.getByTestId('roster-filter-wrap').locator('input').fill('old');
  await expect(row(page, 'old')).toBeVisible();
  await page.getByTestId('roster-filter-wrap').locator('input').fill('');
  await expect(row(page, 'old')).toHaveCount(0);
});

test('UBJ15: a folded group still counts its rows', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await head(page, 'healthy').click();
  await expect(head(page, 'healthy')).toHaveText('Healthy 2');
  await expect(head(page, 'idle')).toHaveText('Parked or not deployed yet 1');
  await expect(chip(page, 'all')).toHaveAttribute('aria-label', 'All, 4 stacks');
});

test('UBJ16: Last known is hidden at count 0 and counts the rows of a lost host', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(chip(page, 'all')).toBeVisible();
  await expect(chip(page, 'stale')).toHaveCount(0);
  skipper.dropPeer('host-b');
  await expect(chip(page, 'stale')).toHaveAttribute('aria-label', 'Last known, 1 stack');
  await chip(page, 'stale').click();
  await expect(rows(page).filter({ visible: true })).toHaveCount(1);
  await expect(row(page, 'gitea')).toBeVisible();
});

test('UBJ17: folding the group of the open detail closes it', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await row(page, 'api').click();
  await expect(page.locator('[data-testid="detail-panel"][data-stack="api"]')).toBeVisible();
  await head(page, 'healthy').click();
  await expect(page.getByTestId('detail-panel')).toHaveCount(0);
  await expect(row(page, 'api')).toHaveCount(0);
});

test('UBJ18: Show in Stacks unfolds the group of its target', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await head(page, 'healthy').click();
  await page.locator('[data-testid="view-toggle"] button[data-view="deploys"]').click();
  await page.locator('[data-testid="deploy-row"][data-stack="api"]').click();
  await page.locator('[data-testid="detail-panel"] [data-action="jump"]').click();
  await expect(row(page, 'api')).toBeVisible();
  await expect(row(page, 'api')).toHaveClass(/\bjump-target\b/);
});

/** rebuilt marks a row and waits for a 'stacks' snapshot to replace it. */
async function rebuilt(page: Page, skipper: Skipper) {
  await row(page, 'web').evaluate((e) => ((e as HTMLElement).dataset.before = '1'));
  skipper.setStackImage('api', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(page.locator('[data-testid="roster-row"][data-before]')).toHaveCount(0);
}

test('UBJ19: a focused heading keeps the focus across peers and stacks snapshots', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await head(page, 'need').focus();
  skipper.dropPeer('host-b');
  await expect(row(page, 'gitea')).toHaveClass(/\bpeer-stale\b/);
  await expect(head(page, 'need')).toBeFocused();
  await rebuilt(page, skipper);
  await expect(head(page, 'need')).toBeFocused();
});

test('UBJ21: Escape that folds the focused row away leaves the focus on its heading', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await head(page, 'healthy').click();
  await chip(page, 'ok').click();
  await row(page, 'api').locator('.row-toggle').focus();
  await page.keyboard.press('Escape');
  await expect(row(page, 'api')).toHaveCount(0);
  await expect(head(page, 'healthy')).toBeFocused();
});

test.describe('with a peer update', () => {
  test.use({
    startOptions: {
      stacks: ['api'],
      hostName: 'host-a',
      peers: [
        {
          name: 'host-b',
          snapshot: {
            stacks: {
              roster: [done('gitea')],
              updates: { stacks: { gitea: { gitea: { running: '1.21', latest: '1.22', level: 'minor' } } } },
            },
          },
        },
      ],
    },
  });

  test('UBJ22: the Has update chip counts a folded row', async ({ page, skipper }) => {
    const chip = (p: typeof page) => p.locator('[data-testid="roster-chips"] [data-chip="update"]');
    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
    await expect(chip(page)).toHaveAttribute('aria-label', 'Has update, 1 stack');
    await head(page, 'healthy').click();
    await expect(row(page, 'gitea')).toHaveCount(0);
    await expect(chip(page)).toHaveAttribute('aria-label', 'Has update, 1 stack');
  });
});

test('UBJ23: a jump that lifts the host filter unfolds the group of its target', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await head(page, 'need').click();
  await page.getByTestId('hosts-btn').click();
  await expect(page.getByTestId('hosts-drawer')).toHaveAttribute('data-settled', 'true');
  await page.locator('[data-testid="host-row"][data-host="host-a"]').click();
  await page.keyboard.press('Escape');
  await page.locator('[data-testid="view-toggle"] button[data-view="now"]').click();
  await page.locator('[data-testid="now-entry"][data-stack="web"]').click();
  await expect(row(page, 'web')).toBeVisible();
  await expect(row(page, 'web')).toHaveClass(/\bjump-target\b/);
});

test.describe('with a held hook', () => {
  const HELD = `stacks:
  web:
    hooks:
      pre_deploy:
        - 'while [ ! -f "$SKIPPER_E2E_HOOK_HOLD" ]; do sleep 0.05; done'
`;
  test.use({ startOptions: { stacks: ['web'], discovery: { repoConfig: HELD }, readiness: 'listening' } });

  test('UBJ24: folding a group closes the hook log opened from its row', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
    const log = row(page, 'web').locator('.hook-log-btn');
    await log.click();
    await expect(page.locator('#roster-list .clog-panel')).toBeVisible();
    await heads(page).first().click();
    await expect(row(page, 'web')).toHaveCount(0);
    await heads(page).first().click();
    // A log left open would be closed, not opened, by this click.
    await log.click();
    await expect(page.locator('#roster-list .clog-panel')).toBeVisible();
    skipper.releaseHook();
  });
});

// No peers: their poll regroups on its own, so here only a 'stacks' snapshot or a choice moves a row.
test.describe('one host', () => {
  test.use({
    startOptions: {
      stacks: ['api', 'web'],
      healthPoll: 1,
      initialHealth: {
        api: [{ Service: 'api', State: 'running', Health: 'healthy' }],
        web: [{ Service: 'web', State: 'running', Health: 'unhealthy' }],
      },
    },
  });

  async function openOwnStacks(page: Page, baseURL: string) {
    await page.goto(`${baseURL}/`);
    await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
    await expect(row(page, 'web')).toHaveAttribute('data-health', 'unhealthy');
    await expect(row(page, 'api')).toHaveAttribute('data-health', 'healthy');
  }

  test('UBJ7: a health poll changes the word but not the group, the next choice regroups', async ({ page, skipper }) => {
    await openOwnStacks(page, skipper.baseURL);
    const before = ['[need]', 'web', '[healthy]', 'api'];
    expect(await placed(page)).toEqual(before);

    skipper.setStackHealth('api', [{ Service: 'api', State: 'running', Health: 'unhealthy' }]);
    await expect(row(page, 'api').getByTestId('stack-state')).toHaveText('not healthy');
    expect(await placed(page)).toEqual(before);

    await page.getByTestId('roster-sort').selectOption('name');
    expect(await placed(page)).toEqual(['[need]', 'api', 'web']);
  });

  test('UBJ20: a focused row that a snapshot moves into a folded group leaves the focus on its heading', async ({ page, skipper }) => {
    await openOwnStacks(page, skipper.baseURL);
    await head(page, 'healthy').click();
    await row(page, 'web').locator('.row-toggle').focus();
    skipper.setStackHealth('web', [{ Service: 'web', State: 'running', Health: 'healthy' }]);
    await expect(row(page, 'web').getByTestId('stack-state')).toHaveText('healthy');
    await rebuilt(page, skipper);
    await expect(row(page, 'web')).toHaveCount(0);
    await expect(head(page, 'healthy')).toBeFocused();
  });

  test('UBJ25: a focused heading whose group empties hands the focus to the chosen chip without scrolling', async ({ page, skipper }) => {
    await openOwnStacks(page, skipper.baseURL);
    await page.setViewportSize({ width: 390, height: 240 });
    await head(page, 'need').focus();
    skipper.setStackHealth('web', [{ Service: 'web', State: 'running', Health: 'healthy' }]);
    await expect(row(page, 'web').getByTestId('stack-state')).toHaveText('healthy');
    const y = await chip(page, 'all').evaluate((el) => {
      document.documentElement.style.overflowAnchor = 'none';
      document.body.style.overflowAnchor = 'none';
      window.scrollTo(0, window.scrollY + el.getBoundingClientRect().bottom + 1);
      return window.scrollY;
    });
    await expect(chip(page, 'all')).not.toBeInViewport();
    await rebuilt(page, skipper);
    await expect(head(page, 'need')).toHaveCount(0);
    await expect(chip(page, 'all')).toBeFocused();
    expect(await page.evaluate(() => window.scrollY)).toBe(y);
  });
});
