import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske Z: unhealthy-stack visibility on the Now tab, the Now page and the Stacks rows (ADR-0027). See docs/dev/e2e-tests.md §4.27.
// Live health comes from `healthPoll: 1`, with ps output scripted via the stub.

const deployRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"]`);
const viewBtn = (page: Page, view: string) =>
  page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`);
const tabNeed = (page: Page) => page.getByTestId('tab-need');
const needGroup = (page: Page) => page.locator('[data-testid="now-group"][data-group="need"]');

// UZ2 — a tap on the unhealthy stack's Now entry opens that stack.
test.describe('UZ2: a Now entry jumps to the stack', () => {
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

  test('the Now entry opens the unhealthy stack', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await viewBtn(page, 'now').click();
    await needGroup(page).locator('[data-testid="now-entry"][data-stack="api"]').click();

    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
    await expect(page.locator('[data-testid="detail-panel"][data-stack="api"]')).toBeVisible();
  });
});

// UZ3 — the Now tab's count shows on every view and goes once the last unhealthy stack recovers.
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

  test('the tab count survives a view switch and goes on recovery', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(tabNeed(page)).toHaveText('1');

    await viewBtn(page, 'stacks').click();
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
    await expect(tabNeed(page)).toHaveText('1');

    skipper.setStackHealth('api', [{ Service: 'app', State: 'running', Health: 'healthy' }]);
    await expect(tabNeed(page)).toHaveCount(0);
  });
});

// UZ4 — the roster floats the unhealthy stack to the top (stable sort) and marks it; a jump from its Now entry lands on its row.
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

  test('the unhealthy roster row sorts first and its Now entry jumps to it', async ({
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

    await viewBtn(page, 'now').click();
    await needGroup(page).locator('[data-testid="now-entry"][data-stack="omega"]').click();
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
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

// UZ11 and UZ13 — the Now tab's count and the Now page are the one announcement.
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

// UZ12 — the same for a peer's stack.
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

const headline = (page: Page) => page.getByTestId('now-headline');
const needEntry = (page: Page, stack: string) =>
  needGroup(page).locator(`[data-testid="now-entry"][data-stack="${stack}"]`);

// UZ14 — a failed rebuild has no roster row; the Now page lists it until a rebuild succeeds.
test.describe('Maske Z: a failed system phase', () => {
  test.use({ startOptions: { stacks: ['web'], nixosRebuild: true } });

  test('UZ14: a failed NixOS rebuild needs you until a rebuild succeeds', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(deployRow(page, '_nixos')).toBeVisible();
    await viewBtn(page, 'now').click();

    skipper.setNixFailing(true);
    skipper.setNixConfig('{ broken = true; }\n');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(tabNeed(page)).toHaveText('1');
    await expect(headline(page)).toHaveText('1 thing needs you');
    await expect(needEntry(page, '_nixos')).toContainText('The NixOS rebuild failed.');

    for (const size of [
      { width: 360, height: 800 },
      { width: 390, height: 844 },
      { width: 1194, height: 834 },
    ]) {
      await page.setViewportSize(size);
      await expect(needEntry(page, '_nixos')).toBeVisible();
      const overflow = await page.evaluate(() => {
        const root = document.documentElement;
        const past = Array.from(document.querySelectorAll('[data-testid="now-view"] *')).filter(
          (el) => el.getBoundingClientRect().right > root.clientWidth + 0.5,
        );
        return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
      });
      expect(overflow, `${size.width}x${size.height}`).toEqual({ page: 0, past: [] });
    }

    await needEntry(page, '_nixos').click();
    await expect(deployRow(page, '_nixos').first()).toHaveClass(/jump-target/);

    skipper.setNixFailing(false);
    skipper.setNixConfig('{ fixed = true; }\n');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(tabNeed(page)).toHaveCount(0);
  });
});

// UZ15 — the same for a stack its configuration leaves out of the roster: an override without a directory.
test.describe('Maske Z: a stack left out by its configuration', () => {
  test.use({
    startOptions: { stacks: ['web'], discovery: { repoConfig: 'stacks:\n  ghost:\n    disabled: false\n' } },
  });

  test('UZ15: a stack left out by its configuration needs you until it loads', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await viewBtn(page, 'now').click();
    await expect(needEntry(page, 'ghost')).toContainText('Left out by an error in its configuration.');
    await expect(tabNeed(page)).toHaveText('1');
    await expect(headline(page)).toHaveText('1 stack needs you');

    skipper.setRepoFile('ghost/docker-compose.yml', 'services:\n  app:\n    image: nginx:1.25\n');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(tabNeed(page)).toHaveCount(0);
  });
});

// UZ16 — a peer publishes its own standing failures.
test.describe('Maske Z: a peer with a failed system phase', () => {
  test.use({
    startOptions: {
      stacks: ['api'],
      hostName: 'host-a',
      peers: [
        {
          name: 'host-b',
          snapshot: { stacks: { roster: [], disabled: [], failing: ['_config'] } },
        },
      ],
    },
  });

  test("UZ16: a peer's failed system phase is listed under its host", async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await viewBtn(page, 'now').click();

    await expect(tabNeed(page)).toHaveText('1');
    await expect(needEntry(page, '_config')).toHaveAttribute('data-host', 'host-b');
  });
});
