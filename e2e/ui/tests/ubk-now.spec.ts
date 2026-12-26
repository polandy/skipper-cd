import type { Page } from '@playwright/test';
import { test, expect } from '../fixtures/test';
import { openHostsDrawer } from '../fixtures/hosts-drawer';
import { detailHome } from '../fixtures/stack-detail';
import type { Skipper } from '../fixtures/harness';

// Maske BK: the Now view, the start page. See docs/dev/e2e-tests.md §4.64.

const view = (page: Page) => page.getByTestId('now-view');
const headline = (page: Page) => page.getByTestId('now-headline');
const sub = (page: Page) => page.getByTestId('now-sub');
const group = (page: Page, key: string) =>
  page.locator(`[data-testid="now-group"][data-group="${key}"]`);
const entry = (page: Page, stack: string, host = '') =>
  page.locator(`[data-testid="now-entry"][data-stack="${stack}"]${host ? `[data-host="${host}"]` : ''}`);
const viewBtn = (page: Page, name: string) =>
  page.locator(`[data-testid="view-toggle"] button[data-view="${name}"]`);
const rosterRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="roster-row"][data-stack="${stack}"]:not(.peer-row)`);

const HEALTHY = [{ Service: 'app', State: 'running', Health: 'healthy' }];
const RESTARTING = [{ Service: 'app', State: 'restarting', Health: 'unhealthy' }];
const LONG_NAME = 'a-stack-name-that-is-forty-characters-ok';

test.use({ startView: null });

// Every header control lit, with a deploy held open; the caller releases it.
async function lightHeader(page: Page, skipper: Skipper) {
  await page.goto(`${skipper.baseURL}/`);
  expect(await skipper.postAutosync('api', false)).toBe(200);
  skipper.setStackImage('api', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(page.getByTestId('pending-pill')).toBeVisible();
  skipper.hold();
  skipper.setStackImage('old', '1.0.1');
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(page.getByTestId('deploy-indicator')).toContainText(' Next: ');
  await expect(page.getByTestId('update-badge')).toBeVisible();
  await expect(page.getByTestId('hosts-btn')).toBeVisible();
}

test.describe('one healthy stack', () => {
  test.use({ startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: HEALTHY } } });

  test('UBK1: a fresh browser opens on Now', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(view(page)).toBeVisible();
    await expect(viewBtn(page, 'now')).toHaveClass(/\bactive\b/);
    await expect(page.locator('#view-title')).toHaveText('Now');
    await expect(headline(page)).toHaveText('Your stack is healthy');
    await expect(headline(page)).toHaveAttribute('data-tone', 'ok');
    await expect(sub(page)).toHaveText('It runs what Git asks for · updated just now');
    await expect(page.getByTestId('now-group')).toHaveCount(0);
    await expect(page.locator('#deploy-table')).toBeHidden();
  });

  test('UBK2: a stored view wins over the default, an unknown one does not', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(headline(page)).toBeVisible();

    await page.evaluate(() => localStorage.setItem('activeView', 'stacks'));
    await page.reload();
    await expect(page.getByTestId('stacks-view')).toBeVisible();
    await expect(view(page)).toBeHidden();

    await page.evaluate(() => localStorage.setItem('activeView', 'no-such-view'));
    await page.reload();
    await expect(view(page)).toBeVisible();
    await expect(page.getByTestId('stacks-view')).toBeHidden();
  });

  test('UBK3: a deep link to a stack still opens Stacks', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/#stacks/web`);

    await expect(page.getByTestId('stacks-view')).toBeVisible();
    await expect(page.getByTestId('detail-panel')).toBeVisible();
    await expect(view(page)).toBeHidden();
  });

  test('UBK4: before the first snapshot the page is loading', async ({ page, skipper }) => {
    await page.route('**/api/events*', () => {});
    await page.goto(`${skipper.baseURL}/`);

    await expect(view(page)).toHaveText('Loading the state of your stacks…');
    await expect(headline(page)).toHaveCount(0);
  });

  test('UBK5: a failing first connection shows the load error instead of the loading state', async ({ page, skipper }) => {
    await page.route('**/api/events*', (route) => route.abort());
    await page.goto(`${skipper.baseURL}/`);

    await expect(page.getByTestId('load-error')).toBeVisible();
    await expect(view(page)).toHaveText('');
  });

  test('UBK6: a lost connection keeps the page and says from when it is', async ({ page, skipper }) => {
    await page.clock.install({ time: new Date(2026, 11, 23, 14, 5) });
    await page.goto(`${skipper.baseURL}/`);
    await expect(sub(page)).toHaveText(/updated just now$/);

    await skipper.stop();

    await expect(sub(page)).toHaveText(/ · as of \d\d:\d\d$/);
    await expect(headline(page)).toHaveText('Your stack is healthy');
  });

  test('UBK26: a page that lost its connection on another day adds the date', async ({ page, skipper }) => {
    await page.clock.install({ time: new Date(2026, 11, 23, 14, 5) });
    await page.goto(`${skipper.baseURL}/`);
    await expect(sub(page)).toHaveText(/updated just now$/);
    await skipper.stop();
    await expect(sub(page)).toHaveText(/ · as of 14:\d\d$/);

    await page.clock.fastForward('24:00:00');

    await expect(sub(page)).toHaveText(/ · as of 23 Dec 14:\d\d$/);
  });

  test('UBK7: while another view is up the DOM is left alone, and switching back renders', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(headline(page)).toHaveText('Your stack is healthy');
    await viewBtn(page, 'stacks').click();

    skipper.setStackHealth('web', RESTARTING);
    await expect(rosterRow(page, 'web').getByTestId('stack-state')).toHaveText('not healthy');
    expect(await headline(page).textContent()).toBe('Your stack is healthy');

    await viewBtn(page, 'now').click();
    await expect(headline(page)).toHaveText('1 stack needs you');
  });

  test('UBK8: an orphaned project is Worth a look and a tap shows it in Stacks, unfolded', async ({ page, skipper }) => {
    skipper.setOrphans([
      {
        project: 'blog',
        workingDir: `${skipper.stacksBaseDir}/blog`,
        name: 'blog-app-1',
        service: 'app',
        image: 'nginx:1.25',
        state: 'running',
        status: 'Up 4 minutes',
      },
    ]);
    await page.goto(`${skipper.baseURL}/`);
    const orphan = entry(page, 'blog');
    await expect(group(page, 'look').locator(orphan)).toHaveAttribute('data-kind', 'orphan');
    await expect(orphan.getByTestId('stack-state')).toHaveText('not in Git');
    await viewBtn(page, 'stacks').click();
    await page.getByTestId('orphans-head').click();
    await expect(page.getByTestId('orphans-head')).toHaveAttribute('aria-expanded', 'false');
    await viewBtn(page, 'now').click();

    await orphan.click();

    await expect(page.getByTestId('stacks-view')).toBeVisible();
    await expect(page.getByTestId('orphans-head')).toHaveAttribute('aria-expanded', 'true');
    await expect(page.getByTestId('orphans')).toBeInViewport();
  });
});

test.describe('one unhealthy stack of two', () => {
  test.use({
    startOptions: {
      stacks: ['api', 'web'],
      healthPoll: 1,
      initialHealth: { api: RESTARTING, web: HEALTHY },
    },
  });

  test('UBK9: an unhealthy stack is listed under Needs you and the headline counts it', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(headline(page)).toHaveText('1 stack needs you');
    await expect(group(page, 'need').getByTestId('now-entry')).toHaveCount(1);
    await expect(entry(page, 'api').getByTestId('stack-state')).toHaveText('not healthy');
    await expect(entry(page, 'api')).toContainText('“app” keeps restarting.');
    await expect(entry(page, 'web')).toHaveCount(0);
  });

  test('UBK10: a tap on an entry opens that stack', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await entry(page, 'api').click();

    await expect(page.getByTestId('stacks-view')).toBeVisible();
    await expect.poll(() => detailHome(rosterRow(page, 'api'))).not.toBeNull();
    await expect(page).toHaveURL(/#stacks\/api$/);
  });

  test('UBK11: a focused entry keeps the focus across a re-render', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await entry(page, 'api').focus();

    skipper.setStackHealth('web', RESTARTING);
    await expect(headline(page)).toHaveText('2 stacks need you');

    await expect(entry(page, 'api')).toBeFocused();
  });

  test('UBK12: the headline follows live', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(headline(page)).toHaveText('1 stack needs you');

    skipper.setStackHealth('api', HEALTHY);

    await expect(headline(page)).toHaveText('All 2 stacks are healthy');
    await expect(page.getByTestId('now-group')).toHaveCount(0);
  });
});

test.describe('a paused stack', () => {
  test.use({ startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: HEALTHY } } });

  test('UBK13: a paused stack with a waiting change is under Waiting', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(headline(page)).toHaveText('Your stack is healthy');

    expect(await skipper.postAutosync('web', false)).toBe(200);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    await expect(headline(page)).toHaveText('Nothing is broken, 1 stack waits');
    await expect(group(page, 'wait').getByTestId('now-entry')).toHaveCount(1);
    await expect(entry(page, 'web').getByTestId('stack-state')).toHaveText('paused');
    await expect(entry(page, 'web')).toContainText('1 change is waiting');
  });

  test('UBK14: a running deploy is in the headline', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(headline(page)).toHaveText('Your stack is healthy');

    skipper.hold();
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(headline(page)).toHaveText('Nothing is broken, a deploy is running');

    skipper.release();
    await expect(headline(page)).toHaveText('Your stack is healthy');
  });
});

test.describe('a healthy stack that differs', () => {
  test.use({ startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: HEALTHY } } });

  test('UBK15: it is listed under Worth a look and the Now tab shows no count', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(headline(page)).toHaveText('Your stack is healthy');

    // The harness cannot make a container drift, so the deviation is set on the roster entry; one evaluate, before a new snapshot.
    await page.evaluate(() => {
      type Shell = {
        state: { rosterSnap: { deviation?: unknown }[] };
        now: { render(): void };
      };
      const shell = (window as unknown as { App: Shell }).App;
      shell.state.rosterSnap[0].deviation = { items: [{ service: 'app' }] };
      shell.now.render();
    });

    await expect(group(page, 'look').getByTestId('now-entry')).toHaveCount(1);
    await expect(entry(page, 'web')).toContainText('“app” differs from what skipper deployed.');
    await expect(viewBtn(page, 'now')).toHaveText('Now');
  });
});

test.describe('a queued stack without a deploy record', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api'],
      healthPoll: 1,
      initialHealth: { web: HEALTHY, api: RESTARTING },
    },
  });

  test('UBK28: with unhealthy containers it is under Needs you', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(headline(page)).toHaveText('1 stack needs you');
    skipper.hold();
    skipper.setStackImage('web', '1.26');
    skipper.setStackImage('api', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(entry(page, 'api').getByTestId('stack-state')).toHaveText('waiting');

    // The harness deploys every stack at start, so the record is dropped from the roster entry in the page.
    await page.evaluate(() => {
      type Shell = {
        state: { rosterSnap: { name: string; last_status?: string }[] };
        now: { render(): void };
      };
      const shell = (window as unknown as { App: Shell }).App;
      delete shell.state.rosterSnap.find((s) => s.name === 'api')?.last_status;
      shell.now.render();
    });

    await expect(group(page, 'need').getByTestId('now-entry')).toHaveAttribute('data-stack', 'api');
    await expect(entry(page, 'api').getByTestId('stack-state')).toHaveText('waiting');
    await expect(group(page, 'wait').locator('[data-stack="api"]')).toHaveCount(0);
    skipper.release();
  });
});

test.describe('with peers', () => {
  const peerHealthy = { status: 'healthy', services: [{ name: 'app', state: 'running', status: 'healthy' }] };
  test.use({
    startOptions: {
      stacks: ['web'],
      hostName: 'host-a',
      healthPoll: 1,
      initialHealth: { web: HEALTHY },
      peers: [
        {
          name: 'host-b',
          snapshot: {
            stacks: {
              roster: [
                {
                  name: 'web',
                  last_status: 'failed',
                  held: { status: 'failed', commit: 'abeb8e2b11', attempts: 3 },
                },
              ],
            },
            health: { stacks: { web: peerHealthy } },
          },
        },
        { name: 'host-c', reachable: false },
      ],
    },
  });

  test('UBK16: the card names every host and leads to the list', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    const card = view(page).locator('.now-hosts');

    await expect(card.locator('.eyebrow')).toHaveText('2 stacks on 3 hosts');
    await expect(card.locator('.now-host-name')).toHaveText(['host-a', 'host-b', 'host-c']);
    await expect(card.locator('.now-host-text')).toHaveText(['1 healthy', '1 needs you', 'not reachable']);

    await page.getByTestId('now-open-stacks').click();
    await expect(page.getByTestId('stacks-view')).toBeVisible();
  });

  test("UBK17: a tap on a peer's entry opens that host's stack", async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await entry(page, 'web', 'host-b').click();

    await expect(page).toHaveURL(/#stacks\/host-b\/web$/);
    await expect(page.getByTestId('detail-panel')).toBeVisible();
  });

  test('UBK18: the Hosts drawer selection does not filter the page', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(entry(page, 'web', 'host-b')).toBeVisible();

    await openHostsDrawer(page);
    await page.locator('[data-testid="host-row"][data-host="host-b"]').click();
    await expect(page.locator('[data-testid="hosts-btn"] #hosts-count')).toHaveText('2/3');

    await expect(entry(page, 'web', 'host-b')).toBeVisible();
    await expect(view(page).locator('.now-host')).toHaveCount(3);
  });

  test("UBK21: a tap opens a stack the Hosts drawer hides", async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(entry(page, 'web', 'host-b')).toBeVisible();
    await openHostsDrawer(page);
    await page.locator('[data-testid="host-row"][data-host="host-b"]').click();
    await expect(page.locator('[data-testid="hosts-btn"] #hosts-count')).toHaveText('2/3');
    await page.keyboard.press('Escape');

    await entry(page, 'web', 'host-b').click();

    await expect(page.getByTestId('detail-panel')).toBeVisible();
    await expect(page).toHaveURL(/#stacks\/host-b\/web$/);
  });

});

test.describe('no stack', () => {
  test.use({ startOptions: { stacks: [] } });

  test('UBK19: no stack: the empty state', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(view(page)).toContainText('skipper runs, but it has no stack yet');
    await expect(headline(page)).toHaveCount(0);
    await expect(view(page).locator('.now-hosts')).toHaveCount(0);
  });
});

test.describe('a long stack name', () => {
  test.use({
    startOptions: {
      stacks: [LONG_NAME],
      healthPoll: 1,
      initialHealth: { [LONG_NAME]: RESTARTING },
    },
  });

  // Nothing on this page is allowed to scroll sideways.
  const overflow = (page: Page) =>
    page.evaluate(() => {
      const root = document.documentElement;
      const past = [...document.querySelectorAll('[data-testid="now-view"] *, header *')].filter((el) => {
        const box = el.getBoundingClientRect();
        return box.width > 0 && getComputedStyle(el).visibility !== 'hidden' && box.right > root.clientWidth + 0.5;
      });
      return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.outerHTML.slice(0, 80)) };
    });

  for (const [width, height] of [
    [320, 700],
    [360, 800],
    [390, 844],
    [1194, 834],
  ]) {
    test(`UBK20: nothing scrolls sideways at ${width}x${height} with a 40 character stack name`, async ({ page, skipper }) => {
      await page.setViewportSize({ width, height });
      await page.clock.install({ time: new Date(2026, 11, 23, 14, 5) });
      await page.goto(`${skipper.baseURL}/`);
      await expect(entry(page, LONG_NAME)).toBeVisible();

      expect(await overflow(page)).toEqual({ page: 0, past: [] });

      await skipper.stop();
      await expect(sub(page)).toHaveText(/ · as of 14:\d\d$/);
      await page.clock.fastForward('24:00:00');
      await expect(sub(page)).toHaveText(/ · as of 23 Dec 14:\d\d$/);

      expect(await overflow(page)).toEqual({ page: 0, past: [] });
    });
  }
});

test.describe('on a phone', () => {
  test.use({ viewport: { width: 390, height: 844 }, startOptions: { stacks: ['web'] } });

  test('UBK22: Now keeps the light theme toggle in reach', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(view(page)).toBeVisible();

    await page.getByTestId('more-btn').click();
    await page.getByTestId('theme-toggle').click();

    await expect(page.locator('html')).toHaveClass(/\blight\b/);
  });
});

test.describe('with the theme switcher', () => {
  test.use({ startOptions: { stacks: ['web'], themeSwitcher: true } });

  test('UBK24: More on Now is the same as on every view, palette included', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(view(page)).toBeVisible();

    await page.getByTestId('more-btn').click();

    const options = page.getByTestId('view-options');
    await expect(options.locator('.vo-palette')).toBeVisible();
    await expect(options.locator('.vo-theme-opt').first()).toBeVisible();
    await expect(options.locator('.vo-row:visible')).toHaveCount(4);
  });
});

test.describe('the entry height', () => {
  test.use({ startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: RESTARTING } } });

  test('UBK25: an entry on one line is still at least 56px high', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`${skipper.baseURL}/`);
    await expect(entry(page, 'web')).toContainText('keeps restarting');

    const box = await entry(page, 'web').boundingBox();

    expect(box!.height).toBeGreaterThanOrEqual(56);
  });
});

test.describe('every header control lit', () => {
  const digest = `sha256:${'a'.repeat(64)}`;
  test.use({
    startOptions: {
      stacks: ['api', 'web', 'old'],
      hostName: 'host-a',
      healthPoll: 1,
      peers: [{ name: 'host-b' }, { name: 'host-c', reachable: false }],
      initialCompose: { old: 'services:\n  app:\n    image: {{registry}}/old:1.0.0\n' },
      initialHealth: {
        web: RESTARTING,
        old: [{ Service: 'app', Name: 'old-app-1', Image: '{{registry}}/old:1.0.0', State: 'running', Health: 'healthy' }],
      },
      updateCheck: { tags: { old: ['1.0.0', '1.1.0'] }, digest },
    },
  });

  // The logo counts as overlapped when a control starts left of its right edge.
  const headerFit = (page: Page) =>
    page.evaluate(() => {
      const logo = document.querySelector('header .brand-icon')!.getBoundingClientRect();
      const controls = [...document.querySelectorAll('header .status-area > *')]
        .map((el) => el.getBoundingClientRect())
        .filter((box) => box.width > 0);
      const root = document.documentElement;
      return {
        page: root.scrollWidth - root.clientWidth,
        covered: logo.width > 0 && controls.some((box) => box.left < logo.right - 0.5),
      };
    });

  test('UBK23: the lit header fits at every width', async ({ page, skipper }) => {
    await lightHeader(page, skipper);

    for (const width of [320, 359, 360, 375, 389, 390, 412, 440, 499, 500, 700, 701, 744, 767, 768, 834, 1001, 1100, 1101, 1194]) {
      await page.setViewportSize({ width, height: 800 });
      await expect.poll(() => headerFit(page), `at ${width}`).toEqual({ page: 0, covered: false });
    }
    skipper.release();
  });

  test('UBK27: the lit header clips no wordmark', async ({ page, skipper }) => {
    await lightHeader(page, skipper);
    const name = page.getByTestId('brand-name');
    for (const width of [1001, 1079, 1080, 1101, 1200]) {
      await page.setViewportSize({ width, height: 800 });
      await expect(name, `wordmark at ${width}`).toBeVisible();
      const clipped = () => name.evaluate((e) => e.scrollWidth - e.clientWidth);
      await expect.poll(clipped, `wordmark at ${width}`).toBe(0);
    }
    skipper.release();
  });
});

test.describe('the latest push', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  test('UBK29: the latest push is on Now and opens its page', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    const card = page.getByTestId('now-latest-push');
    await expect(card).toContainText('Latest push');
    await expect(card.locator('.badge')).toHaveText('Live');
    await expect(card).toContainText('web');

    await card.click();

    await expect(page.getByTestId('push-answer')).toHaveText('Yes. It is live.');
    await expect(viewBtn(page, 'deploys')).toHaveClass(/\bactive\b/);
  });
});

test.describe('no push of this host', () => {
  test.use({
    startOptions: {
      stacks: [],
      hostName: 'host-a',
      peers: [
        {
          name: 'host-b',
          snapshot: {
            stacks: { roster: [{ name: 'gitea', last_status: 'success' }], disabled: [] },
            health: { stacks: {} },
            app_links: { stacks: {} },
          },
          audit: [],
        },
      ],
    },
  });

  test('UBK30: no push, no card', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(headline(page)).toBeVisible();

    await expect(page.getByTestId('now-latest-push')).toHaveCount(0);
  });
});
