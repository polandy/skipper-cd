import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske BJ: grouping in the Stacks view (UBJ1-UBJ10). See docs/dev/e2e-tests.md §4.63.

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
  await expect(rows(page)).toHaveCount(4);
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
      const fit = await page.evaluate(() => {
        const root = document.documentElement;
        const past = [...document.querySelectorAll<HTMLElement>('#stacks-view *')]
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

test('UBJ7: a health poll changes the word but not the group, the next choice regroups', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  const before = ['[need]', 'web', '[healthy]', 'api', 'gitea', '[idle]', 'old'];
  expect(await placed(page)).toEqual(before);

  skipper.setStackHealth('api', [{ Service: 'api', State: 'running', Health: 'unhealthy' }]);
  await expect(row(page, 'api').getByTestId('stack-state')).toHaveText('not healthy');
  expect(await placed(page)).toEqual(before);

  await page.getByTestId('roster-sort').selectOption('name');
  expect(await placed(page)).toEqual(['[need]', 'api', 'web', '[healthy]', 'gitea', '[idle]', 'old']);
});

test('UBJ8: a peers refresh under an open panel keeps every row in its group', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await row(page, 'gitea').click();
  await expect(page.locator('[data-testid="detail-panel"][data-stack="gitea"]')).toBeVisible();
  await page.evaluate(() => {
    type Entry = { name: string; last_status?: string };
    const { App } = window as unknown as {
      App: {
        state: { peersSnap: { peers: { name: string; state: { stacks: { roster: Entry[] } } }[] } };
        roster: { refreshPeerRosterRows(): void };
      };
    };
    const peer = App.state.peersSnap.peers.find((p) => p.name === 'host-b')!;
    peer.state.stacks.roster[0].last_status = 'failed';
    App.roster.refreshPeerRosterRows();
  });
  await expect(row(page, 'gitea').getByTestId('stack-state')).toHaveText('update failed');
  expect(await placed(page)).toEqual(['[need]', 'web', '[healthy]', 'api', 'gitea', '[idle]', 'old']);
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
  const before = ['[need]', 'web', '[healthy]', 'api', 'gitea', '[idle]', 'old'];
  await row(page, 'api').click();
  await expect(page.locator('[data-testid="detail-panel"][data-stack="api"]')).toBeVisible();
  skipper.setStackHealth('api', [{ Service: 'api', State: 'running', Health: 'unhealthy' }]);
  await expect(row(page, 'api').getByTestId('stack-state')).toHaveText('not healthy');
  await page.evaluate(() => (window as unknown as { App: { roster: { refreshPeerRosterRows(): void } } }).App.roster.refreshPeerRosterRows());
  expect(await placed(page)).toEqual(before);
});
