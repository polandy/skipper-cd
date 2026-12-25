import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske Z: unhealthy-stack visibility, the header beacon and Deploys attention band (UZ1-UZ10, ADR-0027 extension). See docs/dev/e2e-tests.md §4.27.
// Both read attentionStacks() over the live health snapshot (`healthPoll: 1`, ps output scripted via the stub); hidden when nothing is unhealthy, so no baseline changes.

const beacon = (page: Page) => page.locator('[data-testid="health-beacon"]');
const beaconCount = (page: Page) => page.locator('[data-testid="health-beacon-count"]');
const beaconPop = (page: Page) => page.locator('[data-testid="health-beacon-pop"]');
const band = (page: Page) => page.locator('[data-testid="attention-band"]');
const bandRows = (page: Page) => page.locator('[data-testid="attention-row"]');
const deployRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"]`);
const viewBtn = (page: Page, view: string) =>
  page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`);

// UZ1 — two unhealthy stacks give a pulsing beacon count of 2 and a popover listing exactly those; a healthy stack adds nothing.
test.describe('UZ1: header beacon counts unhealthy stacks', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api', 'worker'],
      healthPoll: 1,
      initialHealth: {
        web: [{ Service: 'app', State: 'running', Health: 'healthy' }],
        api: [{ Service: 'app', State: 'running', Health: 'unhealthy' }],
        worker: [{ Service: 'app', State: 'restarting', Health: 'unhealthy' }],
      },
    },
  });

  test('the beacon shows the count and lists the unhealthy stacks', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(beacon(page)).toBeVisible();
    await expect(beaconCount(page)).toHaveText('2');
    await expect(beacon(page)).toHaveAttribute('aria-label', 'Attention 2: 2 stacks unhealthy');

    await expect(beaconPop(page)).toBeHidden();
    await beacon(page).click();
    await expect(beaconPop(page)).toBeVisible();
    const items = beaconPop(page).locator('[data-testid="health-beacon-item"]');
    await expect(items).toHaveCount(2);
    await expect(items.filter({ hasText: 'api' })).toHaveCount(1);
    await expect(items.filter({ hasText: 'worker' })).toHaveCount(1);
    await expect(items.filter({ hasText: 'web' })).toHaveCount(0);
  });
});

// UZ2 — the attention band lists the unhealthy stack above the log; a click jumps to its newest deploy row (like the compass button).
test.describe('UZ2: attention band jumps to the stack', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api'],
      healthPoll: 1,
      initialHealth: {
        web: [{ Service: 'app', State: 'running', Health: 'healthy' }],
        api: [{ Service: 'app', State: 'running', Health: 'unhealthy' }],
      },
    },
  });

  test('the band lists the unhealthy stack and lands on its newest deploy row', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(band(page)).toBeVisible();
    await expect(bandRows(page)).toHaveCount(1);
    const apiRow = bandRows(page).filter({ hasText: 'api' });
    await expect(apiRow).toHaveCount(1);
    await expect(apiRow.locator('.health-pill')).toHaveAttribute('data-health', 'unhealthy');

    await apiRow.click();
    const target = deployRow(page, 'api');
    await expect(target).toHaveClass(/jump-target/);
    await expect(target).not.toHaveClass(/jump-target/, { timeout: 3000 });
  });
});

// UZ3 — the beacon lives in the header (every view), the band in Deploys; both vanish once the last unhealthy stack recovers.
test.describe('UZ3: cross-view presence and recovery', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api'],
      healthPoll: 1,
      initialHealth: {
        web: [{ Service: 'app', State: 'running', Health: 'healthy' }],
        api: [{ Service: 'app', State: 'running', Health: 'unhealthy' }],
      },
    },
  });

  test('the beacon survives a view switch; recovery hides beacon and band', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(beacon(page)).toBeVisible();
    await expect(band(page)).toBeVisible();

    await viewBtn(page, 'stacks').click();
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
    await expect(beacon(page)).toBeVisible();
    await expect(band(page)).toBeHidden();

    await viewBtn(page, 'deploys').click();
    skipper.setStackHealth('api', [{ Service: 'app', State: 'running', Health: 'healthy' }]);
    await expect(beacon(page)).toBeHidden();
    await expect(band(page)).toBeHidden();
  });
});

// UZ4 — Stacks has no band: the roster floats the unhealthy stack to the top (stable sort) and a beacon jump lands on its row.
test.describe('UZ4: Stacks roster floats unhealthy first', () => {
  test.use({
    startOptions: {
      stacks: ['alpha', 'omega', 'mid'],
      healthPoll: 1,
      initialHealth: {
        alpha: [{ Service: 'app', State: 'running', Health: 'healthy' }],
        omega: [{ Service: 'app', State: 'running', Health: 'unhealthy' }],
        mid: [{ Service: 'app', State: 'running', Health: 'healthy' }],
      },
    },
  });

  test('the unhealthy roster row sorts first and the beacon jumps within Stacks', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await viewBtn(page, 'stacks').click();
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();

    // Alphabetical would be alpha, mid, omega; unhealthy `omega` floats up and the rest keeps order.
    const rosterRows = page.locator('[data-testid="roster-row"]');
    await expect(rosterRows.nth(0)).toHaveAttribute('data-stack', 'omega');
    await expect(rosterRows.nth(1)).toHaveAttribute('data-stack', 'alpha');
    await expect(rosterRows.nth(2)).toHaveAttribute('data-stack', 'mid');

    // The unhealthy row wears the severity marker; a healthy row carries none.
    await expect(rosterRows.nth(0)).toHaveAttribute('data-health', 'unhealthy');
    await expect(page.locator('[data-testid="roster-row"][data-stack="alpha"]')).not.toHaveAttribute(
      'data-health',
      'unhealthy',
    );

    // The beacon is present in Stacks too; its jump lands on the roster row.
    await expect(beacon(page)).toBeVisible();
    await beacon(page).click();
    await beaconPop(page).locator('[data-testid="health-beacon-item"]').filter({ hasText: 'omega' }).click();
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible(); // stayed in Stacks
    const target = page.locator('[data-testid="roster-row"][data-stack="omega"]');
    await expect(target).toHaveClass(/jump-target/);
    await expect(target).not.toHaveClass(/jump-target/, { timeout: 3000 });
  });
});

// UZ5, UZ6 — on a reload the roster arrives before the first health snapshot; the order must still end up right, except under an open panel.
test.describe('Maske Z: roster order after a reload', () => {
  test.use({
    startOptions: {
      stacks: ['alpha', 'mid', 'omega'],
      healthPoll: 1,
      initialHealth: {
        alpha: [{ Service: 'app', State: 'running', Health: 'healthy' }],
        mid: [{ Service: 'app', State: 'running', Health: 'healthy' }],
        omega: [{ Service: 'app', State: 'running', Health: 'unhealthy' }],
      },
    },
  });

  const rows = (page: Page) => page.locator('[data-testid="roster-row"]');
  const omega = (page: Page) => page.locator('[data-testid="roster-row"][data-stack="omega"]');

  // Nothing in the Stacks view is allowed to scroll sideways, so there is no allowlist.
  const overflow = (page: Page) =>
    page.evaluate(() => {
      const root = document.documentElement;
      const past = Array.from(document.querySelectorAll('[data-testid="stacks-view"] *')).filter(
        (el) => el.getBoundingClientRect().right > root.clientWidth + 0.5,
      );
      return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
    });

  test('UZ5: the first health snapshot sorts the roster once', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await viewBtn(page, 'stacks').click();
    await expect(omega(page)).toHaveAttribute('data-health', 'unhealthy');

    await page.reload();
    await expect(omega(page)).toHaveAttribute('data-health', 'unhealthy');
    await expect(rows(page).nth(0)).toHaveAttribute('data-stack', 'omega');
    await expect(rows(page).nth(1)).toHaveAttribute('data-stack', 'alpha');

    for (const size of [
      { width: 360, height: 800 },
      { width: 390, height: 844 },
      { width: 1194, height: 834 },
    ]) {
      await page.setViewportSize(size);
      expect(await overflow(page), `${size.width}x${size.height}`).toEqual({ page: 0, past: [] });
    }
  });

  test('UZ6: an open panel keeps the rows where they are', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/#stacks/alpha`);
    await expect(page.locator('[data-testid="detail-panel"][data-stack="alpha"]')).toBeVisible();
    // The marker proves the first health snapshot was applied.
    await expect(omega(page)).toHaveAttribute('data-health', 'unhealthy');
    await expect(rows(page).nth(0)).toHaveAttribute('data-stack', 'alpha');
    await expect(rows(page).nth(2)).toHaveAttribute('data-stack', 'omega');
  });
});

// UZ7 — after an idle period the server replays a stale health snapshot first; the one re-sort must wait for the fresh one.
test.describe('Maske Z: roster order after an idle period', () => {
  test.use({ startOptions: { stacks: ['alpha', 'mid', 'omega'] } });

  test('UZ7: a stale replayed health snapshot does not use up the sort', async ({ page, skipper }) => {
    const event = (name: string, data: unknown) => `event: ${name}\ndata: ${JSON.stringify(data)}\n\n`;
    const health = (unhealthy: string) => ({
      stacks: Object.fromEntries(
        ['alpha', 'mid', 'omega'].map((s) => [s, { status: s === unhealthy ? 'unhealthy' : 'healthy' }]),
      ),
    });
    // The whole stream is scripted, so the order of the two snapshots is fixed; the long retry stops a replay.
    await page.route('**/api/events', (route) =>
      route.fulfill({
        contentType: 'text/event-stream',
        body:
          'retry: 3600000\n\n' +
          event('stacks', { roster: [{ name: 'alpha' }, { name: 'mid' }, { name: 'omega' }] }) +
          event('health', { ...health('mid'), stale: true }) +
          event('health', health('omega')),
      }),
    );
    // A view switch would re-render, so the page starts on Stacks.
    await page.addInitScript(() => localStorage.setItem('activeView', 'stacks'));
    await page.goto(`${skipper.baseURL}/`);

    const rows = page.locator('[data-testid="roster-row"]');
    await expect(page.locator('[data-testid="roster-row"][data-stack="omega"]')).toHaveAttribute(
      'data-health',
      'unhealthy',
    );
    await expect(rows.nth(0)).toHaveAttribute('data-stack', 'omega');
    await expect(rows.nth(1)).toHaveAttribute('data-stack', 'alpha');
  });
});

// UZ8 — the popover lies inside the screen on a phone; the page does not scroll sideways with it open.
test.describe('Maske Z: the popover on a phone', () => {
  test.use({
    hasTouch: true,
    startOptions: {
      stacks: ['web', 'api'],
      healthPoll: 1,
      initialHealth: {
        web: [{ Service: 'app', State: 'running', Health: 'healthy' }],
        api: [{ Service: 'app', State: 'running', Health: 'unhealthy' }],
      },
    },
  });

  test('UZ8: the attention popover stays inside the screen', async ({ page, skipper }) => {
    // `scrolls` marks the sizes whose header is known to fit; 320 px is the header's own concern.
    for (const size of [
      { width: 412, height: 800, scrolls: false },
      { width: 320, height: 640, scrolls: false },
      { width: 744, height: 1133, scrolls: false },
      { width: 360, height: 800, scrolls: true },
      { width: 390, height: 844, scrolls: true },
      { width: 1194, height: 834, scrolls: true },
    ]) {
      const at = `${size.width}x${size.height}`;
      await page.setViewportSize(size);
      await page.goto(`${skipper.baseURL}/`);
      await beacon(page).tap();
      const first = beaconPop(page).locator('[data-testid="health-beacon-item"]').first();
      await expect(first, at).toBeVisible();
      await expect(first, at).toContainText('api');

      const box = (await beaconPop(page).boundingBox())!;
      const width = await page.evaluate(() => window.innerWidth);
      expect(box.x, at).toBeGreaterThanOrEqual(0);
      expect(box.x + box.width, at).toBeLessThanOrEqual(width);
      if (!size.scrolls) continue;
      const overflow = await page.evaluate(() => {
        const root = document.documentElement;
        const past = Array.from(document.body.querySelectorAll('*')).filter(
          (el) => el.getBoundingClientRect().right > root.clientWidth + 0.5,
        );
        return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
      });
      expect(overflow, at).toEqual({ page: 0, past: [] });
    }
  });
});

// UZ9 — more entries than the screen is high: the popover ends above the fold and scrolls inside itself.
test.describe('Maske Z: a long popover on a phone', () => {
  const stacks = Array.from({ length: 24 }, (_, i) => `stack-${String(i + 1).padStart(2, '0')}`);
  test.use({
    viewport: { width: 320, height: 640 },
    startOptions: {
      stacks,
      healthPoll: 1,
      initialHealth: Object.fromEntries(
        stacks.map((s) => [s, [{ Service: 'app', State: 'running', Health: 'unhealthy' }]]),
      ),
    },
  });

  test('UZ9: a long popover scrolls inside itself', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(beaconCount(page)).toHaveText('24');
    await beacon(page).click();
    const items = beaconPop(page).locator('[data-testid="health-beacon-item"]');
    await expect(items).toHaveCount(24);

    const box = (await beaconPop(page).boundingBox())!;
    expect(box.y + box.height).toBeLessThanOrEqual(640);

    await expect(items.last()).not.toBeInViewport();
    // The popover, not an item: every health snapshot replaces the items.
    await beaconPop(page).evaluate((el) => (el.scrollTop = el.scrollHeight));
    await expect(items.last()).toBeInViewport();
    skipper.setStackHealth('stack-01', [{ Service: 'app', State: 'running', Health: 'healthy' }]);
    await expect(items).toHaveCount(23);
    await expect(items.last()).toBeInViewport();
    expect(await page.evaluate(() => window.scrollY)).toBe(0);
  });

  test('UZ10: a long popover ends above the bottom safe area', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await page.evaluate(() => document.documentElement.style.setProperty('--safe-bottom', '34px'));
    await expect(beaconCount(page)).toHaveText('24');
    await beacon(page).click();
    await expect(beaconPop(page).locator('[data-testid="health-beacon-item"]')).toHaveCount(24);

    const box = (await beaconPop(page).boundingBox())!;
    expect(box.y + box.height).toBeLessThanOrEqual(640 - 34);
  });
});

const tabNeed = (page: Page) => page.getByTestId('tab-need');
const needGroup = (page: Page) => page.locator('[data-testid="now-group"][data-group="need"]');

// UZ11 — the Now tab's count and the Now page are the one announcement.
test.describe('Maske Z: the Now page announces', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api'],
      healthPoll: 1,
      initialHealth: {
        web: [{ Service: 'app', State: 'running', Health: 'healthy' }],
        api: [{ Service: 'app', State: 'running', Health: 'unhealthy' }],
      },
    },
  });

  test('UZ11: an unhealthy stack is announced by the Now tab and the Now page only', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(tabNeed(page)).toHaveText('1');
    await expect(page.locator('header [data-testid*="beacon"]')).toHaveCount(0);
    await viewBtn(page, 'now').click();
    await expect(needGroup(page).getByTestId('now-entry')).toHaveCount(1);
    await expect(needGroup(page).getByTestId('now-entry')).toHaveAttribute('data-stack', 'api');
  });

  test('UZ13: the Deploys view has no band above the list', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(deployRow(page, 'api')).toBeVisible();
    await expect(tabNeed(page)).toHaveText('1');
    await expect(page.locator('#deploy-table [data-testid*="attention"]')).toHaveCount(0);
  });
});

test.describe('Maske Z: a peer is announced the same way', () => {
  test.use({
    startOptions: {
      stacks: ['api'],
      hostName: 'host-a',
      healthPoll: 1,
      initialHealth: { api: [{ Service: 'app', State: 'running', Health: 'healthy' }] },
      peers: [
        {
          name: 'host-b',
          snapshot: {
            stacks: { roster: [{ name: 'postgres', disabled: false, last_status: 'success' }], disabled: [] },
            health: {
              stacks: {
                postgres: {
                  status: 'unhealthy',
                  services: [{ name: 'db', state: 'restarting', status: 'unhealthy' }],
                },
              },
            },
          },
        },
      ],
    },
  });

  test('UZ12: an unhealthy stack of a peer is announced the same way', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(tabNeed(page)).toHaveText('1');
    await expect(page.locator('header [data-testid*="beacon"]')).toHaveCount(0);
    await viewBtn(page, 'now').click();
    const entry = needGroup(page).getByTestId('now-entry');
    await expect(entry).toHaveCount(1);
    await expect(entry).toHaveAttribute('data-stack', 'postgres');
    await expect(entry).toHaveAttribute('data-host', 'host-b');
  });
});
