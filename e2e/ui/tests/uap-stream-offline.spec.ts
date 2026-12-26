import { test, expect, type Page } from '../fixtures/test';
import type { Skipper } from '../fixtures/harness';
import { openAutosync } from '../fixtures/more';

// Maske AP: an unreachable deploy stream swaps the skeleton for the load-error line; Retry reconnects in place.
// See docs/dev/e2e-tests.md §4.43. The skeleton otherwise never settles on a failed connection (Maske AH).
const loadingState = (page: Page) => page.locator('[data-testid="loading-state"]');
const loadError = (page: Page) => page.locator('[data-testid="load-error"]');
const loadRetry = (page: Page) => page.locator('[data-testid="load-retry"]');
const deploysTable = (page: Page) => page.locator('[data-testid="deploys-table"]');
const connIndicator = (page: Page) => page.locator('[data-testid="conn-indicator"]');
const offlineBanner = (page: Page) => page.locator('[data-testid="offline-banner"]');
const deployLine = (page: Page) => page.locator('[data-testid="deploy-indicator"]');
const toast = (page: Page) => page.locator('[data-testid="toast"]');
const OFFLINE_TOAST = 'No connection to skipper. Try again when it is back.';
const BANNER_TEXT =
  /^No connection to skipper\. You see the state of \d{2}:\d{2}\. Trying again every few seconds; actions are off until then\.$/;
const stacksTab = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const firstRow = (page: Page) => page.locator('[data-testid="roster-row"]').first();

// Every POST the page sends, so an absence assertion reads a recorded list.
function recordPosts(page: Page): string[] {
  const posts: string[] = [];
  page.on('request', (r) => {
    if (r.method() === 'POST') posts.push(new URL(r.url()).pathname);
  });
  return posts;
}

async function cut(page: Page, skipper: Skipper) {
  await skipper.stop();
  await expect(offlineBanner(page)).toContainText('No connection to skipper.');
}

const confirmDialog = (page: Page) => page.locator('[data-testid="confirm-dialog"]');
const confirmOk = (page: Page) => page.locator('[data-testid="confirm-ok"]');
const toastText = (page: Page) => toast(page).locator('[data-testid="toast-text"]');
const deployRowOf = (page: Page, status: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="web"][data-status="${status}"]`);
const PHONE = { width: 375, height: 667 };

async function openAutosyncDrawer(page: Page) {
  await openAutosync(page);
  await expect(page.getByTestId('autosync-drawer')).toHaveAttribute('data-settled', 'true');
}

// Five points of the toast, after every finite animation ended: nothing lies over it.
async function expectToastOnTop(page: Page) {
  await expect(toast(page)).toBeVisible();
  const covered = await toast(page).evaluate(async (el) => {
    const finite = document.getAnimations().filter((a) => a.effect!.getTiming().iterations !== Infinity);
    await Promise.all(finite.map((a) => a.finished));
    const r = el.getBoundingClientRect();
    return [[0.5, 0.5], [0.1, 0.5], [0.9, 0.5], [0.5, 0.15], [0.5, 0.85]].filter(
      ([x, y]) => !el.contains(document.elementFromPoint(r.left + r.width * x, r.top + r.height * y)),
    ).length;
  });
  expect(covered).toBe(0);
}

// Cuts the stream and stops the page's clock, so the toast cannot expire under the assertions.
async function cutAndFreeze(page: Page, skipper: Skipper) {
  await cut(page, skipper);
  await page.clock.pauseAt(new Date(Date.now() + 60_000));
}

// A rolled-back change on web, so it is held and offers a retry.
async function holdAChange(page: Page, skipper: Skipper) {
  await expect(deployRowOf(page, 'success')).toHaveCount(1);
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(deployRowOf(page, 'rolled_back')).toHaveCount(1);
}

// Global autosync off with a change waiting on web.
async function queueAChange(page: Page, skipper: Skipper) {
  await expect(deployRowOf(page, 'success')).toHaveCount(1);
  await skipper.postAutosync('', false);
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(deployRowOf(page, 'queued')).toHaveCount(1);
  // The row comes from the deploy event; Resume asks only once the queue snapshot is in too.
  await expect(page.locator('[data-testid="pending-pill"]')).toBeVisible();
}

// A non-2xx stream is fatal to EventSource, so the page's own retry is under test; flip `unreachable` to let it through.
async function serveStream(page: Page, state: { unreachable: boolean }) {
  await page.route('**/api/events', (route) =>
    state.unreachable ? route.fulfill({ status: 503, body: 'unreachable' }) : route.continue(),
  );
}

test.describe('UAP: an unreachable deploy stream', () => {
  test('UAP1: stops promising a connection and offers a retry', async ({ page, skipper }) => {
    const state = { unreachable: true };
    await serveStream(page, state);
    await page.goto(`${skipper.baseURL}/`);

    // Rendered on the failure that crosses the threshold, so the assertion cannot land early.
    await expect(loadError(page)).toBeVisible();
    await expect(loadError(page)).toContainText('skipper did not answer');

    // The skeleton must be gone, or the page still promises rows.
    await expect(loadingState(page)).toBeHidden();

    // Not inside the aria-hidden skeleton: a focusable Retry there would be tabbable but unannounced.
    expect(
      await loadError(page).evaluate((el) => el.closest('[aria-hidden="true"]') === null),
    ).toBe(true);

    await expect(page.locator('[data-testid="empty-state"]')).toBeHidden();
    await expect(connIndicator(page)).toHaveAttribute('data-state', 'reconnecting');
  });

  test('UAP2: the retry reconnects in place, with no reload', async ({ page, skipper }) => {
    const state = { unreachable: true };
    await serveStream(page, state);
    await page.goto(`${skipper.baseURL}/`);
    await expect(loadError(page)).toBeVisible();

    // Marker on the document: a Retry that reloaded would lose it.
    await page.evaluate(() => {
      (window as unknown as { __uapSameDocument: boolean }).__uapSameDocument = true;
    });

    state.unreachable = false;
    await loadRetry(page).click();

    await expect(deploysTable(page)).toBeVisible();
    await expect(connIndicator(page)).toHaveAttribute('data-state', 'connected');
    await expect(loadError(page)).toBeHidden();
    expect(
      await page.evaluate(
        () => (window as unknown as { __uapSameDocument?: boolean }).__uapSameDocument === true,
      ),
    ).toBe(true);
  });

  test('UAP3: a reachable server never shows the notice', async ({ page, skipper }) => {
    // Counter-check: UAP1 alone would pass if the notice rendered unconditionally.
    await page.goto(`${skipper.baseURL}/`);
    await expect(deploysTable(page)).toBeVisible();
    await expect(connIndicator(page)).toHaveAttribute('data-state', 'connected');
    await expect(loadError(page)).toBeHidden();
  });

  test('UAP4: a lost connection shows the banner with the time and hides it on reconnect', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(deploysTable(page)).toBeVisible();
    await expect(offlineBanner(page)).toBeHidden();

    await cut(page, skipper);
    await expect(offlineBanner(page).locator('.notice-text')).toHaveText(BANNER_TEXT);
    await expect(offlineBanner(page)).toHaveAttribute('role', 'status');

    await skipper.relaunch();
    await expect(connIndicator(page)).toHaveAttribute('data-state', 'connected');
    await expect(offlineBanner(page)).toBeHidden();
  });

  test('UAP20: the banner appears empty and is filled afterwards, on every loss', async ({ page, skipper }) => {
    // A mutation record is delivered before the next task, so it sees what the banner appeared with.
    await page.addInitScript(() => {
      const atAppear: string[] = [];
      (window as unknown as { atAppear: string[] }).atAppear = atAppear;
      new MutationObserver((records) => {
        for (const r of records) {
          const el = r.target as HTMLElement;
          if (el.id === 'offline-banner' && !el.hidden) {
            atAppear.push(document.getElementById('offline-banner-text')!.textContent);
          }
        }
      }).observe(document, { subtree: true, attributeFilter: ['hidden'] });
    });
    const atAppear = () => page.evaluate(() => (window as unknown as { atAppear: string[] }).atAppear);
    await page.goto(`${skipper.baseURL}/`);
    await expect(deploysTable(page)).toBeVisible();

    await cut(page, skipper);
    await expect(offlineBanner(page).locator('.notice-text')).toHaveText(BANNER_TEXT);
    expect(await atAppear()).toEqual(['']);

    await skipper.relaunch();
    await expect(offlineBanner(page)).toBeHidden();
    await cut(page, skipper);
    await expect(offlineBanner(page).locator('.notice-text')).toHaveText(BANNER_TEXT);
    expect(await atAppear()).toEqual(['', '']);
  });

  test('UAP6: a failed first load says skipper did not answer', async ({ page, skipper }) => {
    await serveStream(page, { unreachable: true });
    await page.goto(`${skipper.baseURL}/`);
    await expect(loadError(page)).toContainText('skipper did not answer');
    await expect(loadError(page)).toContainText('Your stacks keep running either way; only this view is blind.');
    await expect(loadRetry(page)).toHaveText('Try again');
    await expect(loadRetry(page)).toHaveAttribute('aria-label', 'Try again');
    // Without data there is nothing to date, so no banner beside the notice.
    await expect(offlineBanner(page)).toBeHidden();
  });

  test('UAP9: the autosync switches and Resume do nothing while offline and say so', async ({ page, skipper }) => {
    const posts = recordPosts(page);
    await page.goto(`${skipper.baseURL}/`);
    await expect(deploysTable(page)).toBeVisible();
    await skipper.postAutosync('', false);
    const resume = page.locator('[data-testid="pause-banner-resume"]');
    await expect(resume).toBeVisible();
    await cut(page, skipper);

    const attempt = async (act: () => Promise<void>) => {
      await act();
      await expect(toast(page).locator('[data-testid="toast-text"]')).toHaveText(OFFLINE_TOAST);
      await expect(page.locator('[data-testid="confirm-dialog"]')).toBeHidden();
      await page.locator('#toast-close').click();
      await expect(toast(page)).toBeHidden();
    };
    await attempt(() => resume.click());
    const openDrawer = async () => {
      await page.locator('[data-testid="more-btn"]').click();
      await page.locator('[data-testid="autosync-btn"]').click();
    };
    await openDrawer();
    await attempt(() => page.locator('[data-testid="global-switch"]').click());
    await attempt(() => page.locator('[data-testid="autosync-drawer"] [data-testid="stack-switch"]').first().click());
    expect(posts).toEqual([]);
  });

  // Both lines at once, over a phone and a tablet: nothing leaves the viewport.
  test('UAP10: offline and deploying show both lines, inside the page', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(deploysTable(page)).toBeVisible();
    skipper.hold();
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(deployLine(page)).toHaveAttribute('data-state', 'deploying');
    await cut(page, skipper);
    await expect(deployLine(page)).toBeVisible();

    for (const viewport of [
      { width: 320, height: 640 },
      { width: 360, height: 800 },
      { width: 390, height: 844 },
      { width: 1194, height: 834 },
    ]) {
      await page.setViewportSize(viewport);
      for (const view of ['now', 'stacks', 'deploys', 'logs']) {
        await page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`).click();
        const layout = await page.evaluate(() => {
          const root = document.documentElement;
          const wide = [...document.querySelectorAll('[data-testid="status-lines"] *')].filter(
            (el) => el.getBoundingClientRect().right > root.clientWidth + 0.5,
          );
          const top = (id: string) => document.querySelector(`[data-testid="${id}"]`)!.getBoundingClientRect();
          const lines = document.querySelector('[data-testid="status-lines"]')!.getBoundingClientRect();
          const padding = parseFloat(getComputedStyle(document.querySelector('main')!).paddingBottom);
          return {
            // The page's bottom padding holds both lines and the bar under them.
            covered: Math.max(0, lines.bottom - top('offline-banner').top - (padding - (window.innerHeight - lines.bottom))),
            sideways: root.scrollWidth > root.clientWidth,
            past: wide.length,
            stacked: top('offline-banner').bottom <= top('deploy-indicator').top,
            below: top('deploy-indicator').bottom <= window.innerHeight,
          };
        });
        expect(layout, `${view} at ${viewport.width}`).toEqual({ covered: 0, sideways: false, past: 0, stacked: true, below: true });
      }
    }
  });
});

test.describe('UAP: a held change while offline', () => {
  test.use({ startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '2' } } });

  test('UAP5: Retry once does nothing while offline and says so', async ({ page, skipper }) => {
    const posts = recordPosts(page);
    await page.goto(`${skipper.baseURL}/`);
    const deployRow = (status: string) =>
      page.locator(`[data-testid="deploy-row"][data-stack="web"][data-status="${status}"]`);
    await expect(deployRow('success')).toHaveCount(1);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(deployRow('rolled_back')).toHaveCount(1);
    await stacksTab(page).click();
    await expect(firstRow(page).locator('[data-testid="held-chip"]')).toBeVisible();
    await firstRow(page).click();
    const retry = page.locator('[data-testid="detail-panel"][data-stack="web"] [data-testid="retry-btn"]');
    await expect(retry).toBeVisible();

    await cut(page, skipper);
    await retry.click();

    await expect(toast(page).locator('[data-testid="toast-text"]')).toHaveText(OFFLINE_TOAST);
    await expect(page.locator('[data-testid="confirm-dialog"]')).toBeHidden();
    expect(posts).toEqual([]);
    const box = async (l: ReturnType<Page['locator']>) => (await l.boundingBox())!;
    const t = await box(toast(page));
    expect(t.y + t.height).toBeLessThanOrEqual((await box(offlineBanner(page))).y);
  });
});

// A status line lies over the page and takes no room in it.
for (const [id, viewport] of [
  ['UAP7', { width: 744, height: 1133 }],
  ['UAP8', { width: 390, height: 844 }],
] as const) {
  test(`${id}: a status line moves nothing at ${viewport.width} px`, async ({ page, skipper }) => {
    await page.setViewportSize(viewport);
    await page.goto(`${skipper.baseURL}/`);
    const banner = page.locator('[data-testid="pause-banner"]');
    // The override does not survive a relaunch, so it is set again after one.
    const pause = async () => {
      // Global first: a stack switch equal to the global one is no override.
      await skipper.postAutosync('', false);
      await skipper.postAutosync('web', true);
      await expect(banner).toBeVisible();
    };
    await stacksTab(page).click();
    await expect(firstRow(page)).toBeVisible();
    await pause();
    // A notice slides in; measure it at rest.
    const settled = () =>
      banner.evaluate((el) => Promise.all(el.getAnimations().map((a) => a.finished)).then(() => undefined));
    const positions = async () => ({
      settled: await settled(),
      tops: await page.evaluate(() =>
        ['header', '[data-testid="roster-row"]', '[data-testid="pause-banner"]'].map(
          (s) => document.querySelector(s)!.getBoundingClientRect().top,
        ),
      ),
      height: await page.evaluate(() => document.documentElement.scrollHeight),
    });
    const before = await positions();

    await cut(page, skipper);
    expect(await positions()).toEqual(before);

    await skipper.relaunch();
    await expect(offlineBanner(page)).toBeHidden();
    await pause();
    skipper.hold();
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(deployLine(page)).toHaveAttribute('data-state', 'deploying');
    expect(await positions()).toEqual(before);
    skipper.release();
  });
}

// The toast answers a tap made inside a surface, so it lies over every one of them.
test.describe('UAP: the toast over a phone surface', () => {
  const stacks = ['web', 'api', 'db', 'auth', 'cache', 'mail', 'media', 'metrics', 'proxy', 'search', 'sync', 'wiki'];
  test.use({ viewport: PHONE, startOptions: { stacks } });

  test('UAP11: the offline toast lies over the open autosync drawer', async ({ page, skipper }) => {
    await page.clock.install();
    await page.goto(`${skipper.baseURL}/`);
    await expect(deploysTable(page)).toBeVisible();
    await openAutosyncDrawer(page);
    await cutAndFreeze(page, skipper);

    await page.locator('[data-testid="stack-switch"]').first().click();
    await expect(toastText(page)).toHaveText(OFFLINE_TOAST);
    await expectToastOnTop(page);
    await expect(page.getByTestId('autosync-drawer')).toHaveClass(/\bopen\b/);
    // The lines stay underneath: out of sight while the toast is up over the drawer, back after it.
    await expect(offlineBanner(page)).toHaveCSS('opacity', '0');
    await page.locator('#toast-close').click();
    await expect(offlineBanner(page)).toHaveCSS('opacity', '1');
  });

  test('UAP12: a toast lies over the More sheet', async ({ page, skipper }) => {
    await page.clock.install();
    await page.goto(`${skipper.baseURL}/`);
    await expect(deploysTable(page)).toBeVisible();
    await skipper.postAutosync('', false);
    const resume = page.locator('[data-testid="pause-banner-resume"]');
    await expect(resume).toBeVisible();
    await cutAndFreeze(page, skipper);
    await resume.click();

    await page.locator('[data-testid="more-btn"]').click();
    await expect(page.locator('[data-testid="view-options"]')).toBeVisible();
    await expectToastOnTop(page);
  });

  test('UAP21: a toast over a fullscreen log leaves the lines underneath', async ({ page, skipper }) => {
    await page.clock.install();
    await page.goto(`${skipper.baseURL}/`);
    await expect(deploysTable(page)).toBeVisible();
    await skipper.postAutosync('', false);
    const resume = page.locator('[data-testid="pause-banner-resume"]');
    await expect(resume).toBeVisible();
    await cutAndFreeze(page, skipper);
    await resume.click();

    await page.locator('[data-testid="view-toggle"] button[data-view="logs"]').click();
    await page.locator('[data-testid="log-fs"]').click();
    await expect(page.locator('#log-view')).toHaveClass(/clog-fullscreen/);
    await expectToastOnTop(page);
    await expect(offlineBanner(page)).toHaveCSS('opacity', '0');
  });
});

test.describe('UAP: offline with a held change', () => {
  test.use({ viewport: PHONE, startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '2' } } });

  for (const [id, view] of [['UAP13', 'stacks'], ['UAP14', 'deploys']] as const) {
    test(`${id}: the offline toast lies over the phone detail sheet in ${view}`, async ({ page, skipper }) => {
      await page.clock.install();
      await page.goto(`${skipper.baseURL}/`);
      await holdAChange(page, skipper);
      if (view === 'stacks') {
        await stacksTab(page).click();
        await firstRow(page).click();
      } else {
        await deployRowOf(page, 'rolled_back').click();
      }
      const retry = page.locator('[data-testid="detail-panel"][data-stack="web"] [data-testid="retry-btn"]');
      await expect(retry).toBeVisible();
      await cutAndFreeze(page, skipper);

      await retry.click();
      await expect(toastText(page)).toHaveText(OFFLINE_TOAST);
      await expectToastOnTop(page);
      await expect(offlineBanner(page)).toHaveCSS('opacity', '0');
    });
  }

  test('UAP15: a retry confirmed after the connection dropped sends nothing', async ({ page, skipper }) => {
    const posts = recordPosts(page);
    await page.goto(`${skipper.baseURL}/`);
    await holdAChange(page, skipper);
    await deployRowOf(page, 'rolled_back').click();
    await page.locator('[data-testid="detail-panel"][data-stack="web"] [data-testid="retry-btn"]').click();
    await expect(confirmDialog(page)).toBeVisible();
    await cut(page, skipper);

    await confirmOk(page).click();
    await expect(toastText(page)).toHaveText(OFFLINE_TOAST);
    expect(posts).toEqual([]);
  });
});

test.describe('UAP: offline around a confirm dialog', () => {
  test('UAP16: Pause all confirmed after the connection dropped sends nothing', async ({ page, skipper }) => {
    const posts = recordPosts(page);
    await page.goto(`${skipper.baseURL}/`);
    await expect(deploysTable(page)).toBeVisible();
    await openAutosyncDrawer(page);
    await page.locator('[data-testid="global-switch"]').click();
    await expect(confirmDialog(page)).toBeVisible();
    await cut(page, skipper);

    await confirmOk(page).click();
    await expect(toastText(page)).toHaveText(OFFLINE_TOAST);
    expect(posts).toEqual([]);
  });

  test('UAP17: Resume all confirmed after the connection dropped sends nothing', async ({ page, skipper }) => {
    const posts = recordPosts(page);
    await page.goto(`${skipper.baseURL}/`);
    await queueAChange(page, skipper);
    await page.locator('[data-testid="pause-banner-resume"]').click();
    await expect(confirmDialog(page)).toBeVisible();
    await cut(page, skipper);

    await confirmOk(page).click();
    await expect(toastText(page)).toHaveText(OFFLINE_TOAST);
    expect(posts).toEqual([]);
  });

  test('UAP18: resuming a stack with a waiting change asks nothing while offline', async ({ page, skipper }) => {
    const posts = recordPosts(page);
    await page.goto(`${skipper.baseURL}/`);
    await queueAChange(page, skipper);
    await openAutosyncDrawer(page);
    await cut(page, skipper);

    await page.locator('[data-testid="stack-switch"][data-stack="web"]').click();
    await expect(toastText(page)).toHaveText(OFFLINE_TOAST);
    await expect(confirmDialog(page)).toBeHidden();
    expect(posts).toEqual([]);
  });

  test('UAP19: a stack resume confirmed after the connection dropped sends nothing', async ({ page, skipper }) => {
    const posts = recordPosts(page);
    await page.goto(`${skipper.baseURL}/`);
    await queueAChange(page, skipper);
    await openAutosyncDrawer(page);
    await page.locator('[data-testid="stack-switch"][data-stack="web"]').click();
    await expect(confirmDialog(page)).toBeVisible();
    await cut(page, skipper);

    await confirmOk(page).click();
    await expect(toastText(page)).toHaveText(OFFLINE_TOAST);
    expect(posts).toEqual([]);
  });
});
