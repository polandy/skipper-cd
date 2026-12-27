import AxeBuilder from '@axe-core/playwright';
import { test, expect } from '../fixtures/test';
import { TempDirs } from '../fixtures/tempdirs';
import { NEW, OLD, buildWithNews, deploy, openWithSeen, seen } from '../fixtures/whatsnew';
import { openStackDetail } from '../fixtures/stack-detail';
import type { Page } from '@playwright/test';
import type { Skipper } from '../fixtures/harness';

// Maske BQ: what is new, shown once after an update. See docs/dev/e2e-tests.md §4.70.
// Two builds of set versions carry fixtures/whatsnew.md, so no case depends on the shipped text or a release.

// One worker for the file: the two builds are made once.
test.describe.configure({ mode: 'default' });
// A new worker would put the update notice first; UBQ9 allows it.
test.use({ startOptions: { stacks: [] }, serviceWorkers: 'block' });

const binDirs = new TempDirs();
let newBin = '';
let oldBin = '';

test.beforeAll(() => {
  oldBin = buildWithNews(binDirs, OLD);
  newBin = buildWithNews(binDirs, NEW);
});
test.afterAll(() => binDirs.removeAll());

const strip = (page: Page) => page.getByTestId('whatsnew-notice');
const dialog = (page: Page) => page.getByTestId('whatsnew-dialog');
const title = (page: Page) => page.locator('#whatsnew-title');
const points = (page: Page) => dialog(page).locator('li strong');
const versions = (page: Page) => dialog(page).locator('h3');
const more = (page: Page) => page.getByTestId('more-btn');
const active = (page: Page) => page.locator('body');

const STRIP_TEXT = `skipper-cd v${NEW} is installed.`;
const SIZES = [
  { width: 320, height: 640 },
  { width: 360, height: 800 },
  { width: 390, height: 844 },
  { width: 1194, height: 834 },
];

/** Loads the page and returns once the server's answer about the seen version was handled or was not needed. */
async function loadSettled(page: Page, act: () => Promise<unknown>): Promise<void> {
  await act();
  await expect(page.locator('html')).toHaveAttribute('data-whatsnew-ready', '1');
}

async function expectNoStrip(page: Page): Promise<void> {
  await expect(active(page)).toHaveAttribute('data-notice-active', 'none');
  await expect(strip(page)).toBeHidden();
  await expect(dialog(page)).toBeHidden();
}

test('UBQ1: the first use shows nothing and stores the running version', async ({ page, skipper }) => {
  await deploy(skipper, newBin);
  await loadSettled(page, () => page.goto(`${skipper.baseURL}/`));
  await expectNoStrip(page);
  expect(await seen(page)).toBe(NEW);
});

test('UBQ2: an update shows one line, × closes it for good', async ({ page, skipper }) => {
  await deploy(skipper, oldBin);
  await loadSettled(page, () => page.goto(`${skipper.baseURL}/`));
  await expectNoStrip(page);
  expect(await seen(page)).toBe(OLD);

  await deploy(skipper, newBin);
  await loadSettled(page, () => page.reload());
  await expect(active(page)).toHaveAttribute('data-notice-active', 'whatsnew');
  await expect(strip(page).locator('.notice-text')).toHaveText(STRIP_TEXT);
  await expect(dialog(page)).toBeHidden();
  // Drawn is not seen: a reload shows it again.
  expect(await seen(page)).toBe(OLD);
  await loadSettled(page, () => page.reload());
  await expect(strip(page)).toBeVisible();

  await page.getByTestId('whatsnew-close').click();
  await expectNoStrip(page);
  expect(await seen(page)).toBe(NEW);
  await expect(more(page)).toBeFocused();
  await loadSettled(page, () => page.reload());
  await expectNoStrip(page);
});

test('UBQ3: skipped versions show newest first, at most three, and opening them counts as seen', async ({ page, skipper }) => {
  await deploy(skipper, newBin);
  await openWithSeen(page, skipper, '9.10.0');
  await page.getByTestId('whatsnew-open').click();
  await expect(title(page)).toHaveText('What’s new in skipper-cd');
  await expect(title(page)).toBeFocused();
  await expect(versions(page)).toHaveText(['v10.10.0', 'v10.9.0', 'v9.12.0']);
  await expect(points(page)).toHaveText(['First point.', 'Second point.', 'Third point.', 'Ninth minor.', 'Twelfth minor.']);
  await expect(dialog(page).locator('.wn-where').first()).toHaveText('Where: Stacks > a stack');
  expect(await seen(page)).toBe(NEW);
  await expect(strip(page)).toBeHidden();
  expect((await new AxeBuilder({ page }).include('#whatsnew-dialog').analyze()).violations).toEqual([]);

  await page.keyboard.press('Escape');
  await expect(dialog(page)).toBeHidden();
  await expect(more(page)).toBeFocused();
  await loadSettled(page, () => page.reload());
  await expectNoStrip(page);
});

test('UBQ4: a rollback and the update after it show nothing', async ({ page, skipper }) => {
  await deploy(skipper, newBin);
  await openWithSeen(page, skipper, OLD);
  await page.getByTestId('whatsnew-close').click();
  expect(await seen(page)).toBe(NEW);

  await deploy(skipper, oldBin);
  await loadSettled(page, () => page.reload());
  await expect(page.getByTestId('brand-version')).toContainText(`v${OLD}`);
  await expectNoStrip(page);
  // Reading the full list on the older version does not turn the seen version back either.
  await more(page).click();
  await page.getByTestId('whatsnew-btn').click();
  await expect(versions(page)).toHaveText(['v10.9.0', 'v9.12.0', 'v9.11.0']);
  await dialog(page).getByTestId('whatsnew-done').click();
  expect(await seen(page)).toBe(NEW);

  await deploy(skipper, newBin);
  await loadSettled(page, () => page.reload());
  await expect(page.getByTestId('brand-version')).toContainText(`v${NEW}`);
  await expectNoStrip(page);
});

test('UBQ5: a release with nothing visible shows nothing and moves the seen version', async ({ page, skipper }) => {
  await deploy(skipper, newBin);
  await openWithSeen(page, skipper, '10.10.0');
  await expect(page.locator('html')).toHaveAttribute('data-whatsnew-ready', '1');
  await expectNoStrip(page);
  expect(await seen(page)).toBe(NEW);
});

test('UBQ6: the full list opens from the version in More and from the notice', async ({ page, skipper }) => {
  await deploy(skipper, newBin);
  await openWithSeen(page, skipper, OLD);
  await page.getByTestId('whatsnew-open').click();
  await expect(title(page)).toHaveText('What’s new in v10.10.0');
  await expect(points(page)).toHaveCount(3);
  await dialog(page).getByTestId('whatsnew-all').click();
  await expect(versions(page)).toHaveText(['v10.10.0', 'v10.9.0', 'v9.12.0', 'v9.11.0']);
  await expect(points(page)).toHaveCount(8);
  await expect(title(page)).toBeFocused();
  await dialog(page).getByTestId('whatsnew-x').click();
  await expect(more(page)).toBeFocused();

  await more(page).click();
  const row = page.getByTestId('whatsnew-btn');
  await expect(row.locator('.vo-state')).toContainText(`v${NEW}`);
  await row.click();
  await expect(page.getByTestId('view-options')).toBeHidden();
  await expect(points(page)).toHaveCount(8);
  await expect(title(page)).toBeFocused();
  const notes = dialog(page).getByRole('link', { name: 'Release notes' });
  await expect(notes).toHaveAttribute('href', 'https://github.com/polandy/skipper-cd/releases');
  await expect(notes).toHaveAttribute('rel', 'noopener');
  // The backdrop closes it like every dialog.
  await page.mouse.click(5, 5);
  await expect(dialog(page)).toBeHidden();
  await expect(more(page)).toBeFocused();
});

test('UBQ7: Escape closes the line only when nothing lies over it', async ({ page, skipper }) => {
  await deploy(skipper, newBin);
  await openWithSeen(page, skipper, OLD);
  await more(page).click();
  await expect(page.getByTestId('view-options')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('view-options')).toBeHidden();
  await expect(strip(page)).toBeVisible();
  expect(await seen(page)).toBe(OLD);

  await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
  await page.evaluate(() => {
    const field = document.createElement('input');
    field.id = 'typing';
    document.querySelector('main')!.append(field);
    field.focus();
  });
  await page.keyboard.press('Escape');
  await expect(strip(page)).toBeVisible();
  expect(await seen(page)).toBe(OLD);

  await page.getByTestId('whatsnew-open').focus();
  await page.keyboard.press('Escape');
  await expect(strip(page)).toBeHidden();
  await expect(more(page)).toBeFocused();
  expect(await seen(page)).toBe(NEW);

  // With the focus on the page itself it closes just the same.
  await page.evaluate((v) => localStorage.setItem('whatsNewSeen', v), OLD);
  await loadSettled(page, () => page.reload());
  await expect(strip(page)).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(strip(page)).toBeHidden();
  await expect(page.locator('body')).toBeFocused();
  expect(await seen(page)).toBe(NEW);
});

test('UBQ8: the line stands before the app runs, moves nothing and is voiced once', async ({ page, skipper }) => {
  await deploy(skipper, newBin);
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.addInitScript(() => {
    const w = window as { __voiced?: string[] };
    w.__voiced = [];
    document.addEventListener('DOMContentLoaded', () => {
      const region = document.getElementById('a11y-announce')!;
      new MutationObserver(() => {
        if (region.textContent) w.__voiced!.push(region.textContent);
      }).observe(region, { childList: true, characterData: true, subtree: true });
    });
  });
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route('**/app-helpers.js', async (route) => {
    await held;
    await route.continue();
  });
  await page.addInitScript((v) => {
    if (localStorage.getItem('whatsNewSeen') === null) localStorage.setItem('whatsNewSeen', v);
  }, OLD);

  const geometry = () =>
    page.evaluate(() => {
      const box = document.getElementById('whatsnew-notice')!.getBoundingClientRect();
      return { top: box.top, height: box.height, main: document.querySelector('main')!.getBoundingClientRect().top };
    });
  const loaded = page.goto(`${skipper.baseURL}/`);
  await expect(strip(page)).toBeVisible();
  // The served label is not there yet, so this is the page before any app script.
  await expect(page.getByTestId('brand-version')).toHaveText('');
  await page.evaluate(() => document.fonts.ready.then(() => undefined));
  const before = await geometry();
  expect(before.height).toBeGreaterThan(0);
  release();
  await loaded;
  await expect(active(page)).toHaveAttribute('data-notice-active', 'whatsnew');
  expect(await geometry()).toEqual(before);
  expect(await strip(page).evaluate((el) => getComputedStyle(el).animationName)).toBe('none');

  // The notice bar is a live region of its own; the line must not speak there as well.
  await expect(strip(page)).toHaveAttribute('aria-live', 'off');
  const voiced = () => page.evaluate(() => (window as { __voiced?: string[] }).__voiced);
  await expect.poll(voiced).toEqual([STRIP_TEXT]);
  await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
  await expect(strip(page)).toBeVisible();
  await page.getByTestId('whatsnew-close').click();
  await expect(strip(page)).toBeHidden();
  expect(await voiced()).toEqual([STRIP_TEXT]);
});

test.describe('with a service worker', () => {
  test.use({ serviceWorkers: 'allow' });

  test('UBQ9: the update notice comes first, the line follows on the new version', async ({ page, skipper }) => {
    await deploy(skipper, oldBin);
    await page.goto(`${skipper.baseURL}/`);
    await page.waitForFunction(() => navigator.serviceWorker.controller !== null);
    await deploy(skipper, newBin);
    await page.reload();
    await expect(active(page)).toHaveAttribute('data-notice-active', 'update');
    await expect(strip(page)).toBeHidden();
    // Escape does not mark as seen what is not shown.
    await page.keyboard.press('Escape');
    expect(await seen(page)).toBe(OLD);

    await page.getByTestId('update-banner-reload').click();
    await expect(active(page)).toHaveAttribute('data-notice-active', 'whatsnew');
    await expect(strip(page)).toBeVisible();
    expect(await seen(page)).toBe(OLD);
  });
});

test('UBQ10: a list that does not load is not seen', async ({ page, skipper }) => {
  await deploy(skipper, newBin);
  await page.route('**/api/whatsnew*', (route) => route.fulfill({ status: 503, body: 'no' }));
  await openWithSeen(page, skipper, OLD);
  await page.getByTestId('whatsnew-open').click();
  await expect(dialog(page).getByTestId('load-error')).toContainText('Couldn’t load what’s new.');
  expect(await seen(page)).toBe(OLD);
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('whatsnew-open')).toBeFocused();
  await expect(strip(page)).toBeVisible();

  await page.getByTestId('whatsnew-open').click();
  await expect(dialog(page).getByTestId('load-error')).toBeVisible();
  await page.unroute('**/api/whatsnew*');
  await dialog(page).getByTestId('load-retry').click();
  await expect(points(page)).toHaveCount(3);
  await expect(title(page)).toBeFocused();
  expect(await seen(page)).toBe(NEW);
});

test('UBQ11: blocked storage stays quiet', async ({ page, skipper }) => {
  await deploy(skipper, newBin);
  await page.goto(`${skipper.baseURL}/`);
  await page.addInitScript(() => {
    Object.defineProperty(window, 'localStorage', {
      get() {
        throw new DOMException('blocked', 'SecurityError');
      },
    });
  });
  // The fixture's own init scripts write to localStorage first and throw now; the page must not.
  await loadSettled(page, () => page.reload());
  await expectNoStrip(page);
});

test.describe('beside a standing state', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  test('UBQ12: the line hides neither the pause banner nor the page and never scrolls sideways', async ({ page, skipper }) => {
    await deploy(skipper, newBin);
    expect(await skipper.postAutosync('', false)).toBe(200);
    await openWithSeen(page, skipper, '9.10.0');
    const pause = page.getByTestId('pause-banner');
    await expect(pause).toBeVisible();
    // The banner slides in from above its place, so its box counts only once the slide is over.
    await pause.evaluate((el) => Promise.all(el.getAnimations().map((a) => a.finished)).then(() => undefined));
    // Nothing here may scroll sideways, so there is no allowlist.
    const overflow = () =>
      page.evaluate(() => {
        const root = document.documentElement;
        const past = [...document.querySelectorAll('header *, main *, .notice-bar *, #pause-banner *, dialog[open], dialog[open] *')].filter(
          (el) => el.getClientRects().length > 0 && el.getBoundingClientRect().right > root.clientWidth + 0.5,
        );
        return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.outerHTML.slice(0, 80)) };
      });
    for (const size of SIZES) {
      await page.setViewportSize(size);
      await expect.poll(overflow, `line at ${size.width}`).toEqual({ page: 0, past: [] });
      const line = (await strip(page).boundingBox())!;
      const banner = (await pause.boundingBox())!;
      expect(line.y + line.height).toBeLessThanOrEqual(banner.y + 0.5);
      expect(line.height).toBeLessThan(size.height / 4);
    }
    await page.getByTestId('whatsnew-open').click();
    await expect(versions(page)).toHaveCount(3);
    for (const size of SIZES) {
      await page.setViewportSize(size);
      await expect.poll(overflow, `list at ${size.width}`).toEqual({ page: 0, past: [] });
      await expect(dialog(page).getByTestId('whatsnew-done')).toBeInViewport({ ratio: 1 });
    }
  });

  test('UBQ13: on a phone Escape never closes the line under a stack page', async ({ page, skipper }) => {
    await deploy(skipper, newBin);
    await page.setViewportSize({ width: 390, height: 844 });
    await openWithSeen(page, skipper, OLD);
    await expect(strip(page)).toBeVisible();
    await openStackDetail(page, 'web');
    // The focus on the page itself: no handler of the stack page takes the key.
    await page.evaluate(() => (document.activeElement as HTMLElement).blur());
    await page.keyboard.press('Escape');
    expect(await seen(page)).toBe(OLD);
    await page.getByTestId('detail-back').click();
    await expect(page.getByTestId('detail-panel')).toHaveCount(0);
    await expect(strip(page)).toBeInViewport({ ratio: 1 });
  });
});

test.describe('beside another taker of Escape', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      healthPoll: 1,
      initialHealth: { web: [{ Service: 'app', State: 'running', Health: 'healthy' }] },
      appLinks: { web: ['web.e2e.test', 'admin.web.e2e.test'] },
    },
  });

  /** Desktop with the line due: a detail opens beside the list, so nothing covers the line. */
  async function openDue(page: Page, skipper: Skipper): Promise<void> {
    await deploy(skipper, newBin);
    await page.setViewportSize({ width: 1280, height: 900 });
    await openWithSeen(page, skipper, OLD);
    await expect(strip(page)).toBeVisible();
  }

  async function expectLineKept(page: Page): Promise<void> {
    await expect(strip(page)).toBeInViewport({ ratio: 1 });
    expect(await seen(page)).toBe(OLD);
  }

  // The next press has no other taker, which proves the line was within reach of the first.
  async function expectNextEscapeCloses(page: Page): Promise<void> {
    await page.keyboard.press('Escape');
    await expect(strip(page)).toBeHidden();
    expect(await seen(page)).toBe(NEW);
  }

  test('UBQ14: the Escape that closes a detail leaves the line', async ({ page, skipper }) => {
    await openDue(page, skipper);
    await openStackDetail(page, 'web');
    const panel = page.getByTestId('detail-panel');
    await panel.locator('[data-testid="detail-tab"][data-tab="containers"]').focus();
    await expectLineKept(page);
    await page.keyboard.press('Escape');
    await expect(panel).toHaveCount(0);
    await expectLineKept(page);
    await expectNextEscapeCloses(page);
  });

  test.describe('on the push list', () => {
    test.use({ activityMode: 'pushes' });

    test('UBQ15: the Escape that closes a push page leaves the line', async ({ page, skipper }) => {
      await openDue(page, skipper);
      await page.getByTestId('push-entry').first().click();
      const pushPage = page.getByTestId('push-page');
      await expect(pushPage).toBeVisible();
      // With the focus on the page itself the list's own key handler takes it.
      await page.evaluate(() => (document.activeElement as HTMLElement).blur());
      await expectLineKept(page);
      await page.keyboard.press('Escape');
      await expect(pushPage).toHaveCount(0);
      await expectLineKept(page);
      await expectNextEscapeCloses(page);
    });
  });

  test('UBQ16: the Escape that closes an embedded log leaves the line', async ({ page, skipper }) => {
    await openDue(page, skipper);
    await page.locator('[data-testid="deploy-row"][data-stack="web"] .stack-name').first().click();
    const detail = page.locator('[data-testid="detail-panel"][data-kind="deploy"]');
    await detail.getByTestId('clog-btn').click();
    const log = page.getByTestId('clog-panel');
    await log.locator('[data-clog="wrap"]').focus();
    await expect(log).not.toHaveClass(/clog-fullscreen/);
    await expectLineKept(page);
    await page.keyboard.press('Escape');
    await expect(log).toHaveCount(0);
    await expect(detail).toBeVisible();
    await expectLineKept(page);
    await expectNextEscapeCloses(page);
  });

  test('UBQ17: the Escape that closes the app addresses leaves the line', async ({ page, skipper }) => {
    await openDue(page, skipper);
    await openStackDetail(page, 'web');
    await page.getByTestId('detail-open-app').click();
    const addresses = page.getByTestId('app-link-pop');
    await expect(addresses).toBeVisible();
    // With the focus on the page itself the detail does not take the key.
    await page.evaluate(() => (document.activeElement as HTMLElement).blur());
    await expectLineKept(page);
    await page.keyboard.press('Escape');
    await expect(addresses).toBeHidden();
    await expect(page.getByTestId('detail-panel')).toBeVisible();
    await expectLineKept(page);
    await expectNextEscapeCloses(page);
  });

  test('UBQ18: app addresses gone with their detail do not hold Escape back', async ({ page, skipper }) => {
    await openDue(page, skipper);
    await openStackDetail(page, 'web');
    await page.getByTestId('detail-open-app').click();
    await expect(page.getByTestId('app-link-pop')).toBeVisible();
    // A re-render drops the open list without a click or a key.
    await page.evaluate(() => {
      document.querySelector('[data-testid="app-link-pop"]')!.closest('.link-wrap')!.remove();
      (document.activeElement as HTMLElement).blur();
    });
    await expectLineKept(page);
    await expectNextEscapeCloses(page);
  });
});
