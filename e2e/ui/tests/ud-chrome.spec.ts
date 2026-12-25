import { test, expect } from '../fixtures/test';
import { buildCommit, buildVersion } from '../fixtures/harness';
import { visualSnapshot } from '../fixtures/snapshot';
import { openAutosync } from '../fixtures/more';
import { detailHome, openStackDetail } from '../fixtures/stack-detail';

// Mask the run-to-run deploy-row time cells in screenshots (docs/dev/e2e-tests.md §5); globalSetup fixes the header version.
const pageMasks = (page: import('@playwright/test').Page) => [
  page.locator('[data-testid="time-cell"]'),
  page.locator('[data-testid="duration-cell"]'),
  page.locator('[data-testid="deploy-day"]'),
];

// Mirrors THEME_LABELS in the UI; the mismatch notice names themes by label, not raw value.
const THEME_LABELS: Record<string, string> = {
  catppuccin: 'Catppuccin',
  nord: 'Nord',
  solarized: 'Solarized',
  gruvbox: 'Gruvbox',
  'rose-pine': 'Rosé Pine',
  flake: 'Flake',
};

// Maske D: Global chrome. See docs/dev/e2e-tests.md §4.5.

// UD5 — Build-identity label: ldflags → /api/version → header `v<semver> · <commit>`.
test('UD5: header shows the deployed build identity', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  const label = page.locator('[data-testid="brand-version"]');
  await expect(label).toHaveText(`v${buildVersion} · ${buildCommit}`);
});

// UD4 — Responsive ≤700px (UI_SPEC §Responsive): compact header, two-line rows, tap still opens the detail (phone sheet, Maske BF); 1280px is the control.
test.describe('UD4: responsive ≤700px', () => {
  type Page = import('@playwright/test').Page;
  const wordmark = (page: Page) => page.locator('[data-testid="brand-name"]');
  const successRow = (page: Page) =>
    page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="success"]');
  const duration = (page: Page) => successRow(page).locator('.cell-duration');
  const filesPanel = (page: Page) => page.locator('[data-testid="files-panel"]');
  const fitsViewport = (page: Page) =>
    page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);

  test('compact header fits, wordmark drops, and tapping a row opens its detail', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(`${skipper.baseURL}/`);
    await expect(successRow(page)).toHaveCount(1);
    await expect(wordmark(page)).toBeVisible();
    await expect(duration(page)).toBeVisible();
    expect(await fitsViewport(page)).toBe(true);

    await page.setViewportSize({ width: 390, height: 844 });
    await expect(wordmark(page)).toBeHidden();
    expect(await fitsViewport(page)).toBe(true);

    await visualSnapshot(page, 'mobile-layout.png', { mask: pageMasks(page) });

    await expect(duration(page)).toBeHidden();
    await expect(filesPanel(page)).toHaveCount(0);
    await successRow(page).locator('.stack-name').click();
    await expect(filesPanel(page)).toBeVisible();
    expect(await detailHome(successRow(page))).toBe('side');
    await page.locator('[data-testid="detail-close"]').click();
    await expect(filesPanel(page)).toHaveCount(0);
  });

});

// UD16, UD17 — The narrowest phone: nothing scrolls sideways and the sheet can always be closed (UI_SPEC §Responsive).
const LONG_STACK = 'mediaserverwithaveryveryverylongstacknam'; // 40 characters, no break opportunity
const PHONE_REGISTRY_DIGEST = 'sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';

test.describe('Maske D: the narrowest phone', () => {
  test.use({
    // A real phone: the layout viewport and a coarse pointer, so an overflow moves the fixed sheet too.
    viewport: { width: 320, height: 640 },
    isMobile: true,
    hasTouch: true,
    startOptions: {
      stacks: ['api', 'web', LONG_STACK, 'old'],
      hostName: 'host-a',
      themeSwitcher: true,
      healthPoll: 1,
      peers: [{ name: 'host-b' }, { name: 'host-c', reachable: false }],
      initialCompose: { old: 'services:\n  app:\n    image: {{registry}}/old:1.0.0\n' },
      initialHealth: {
        web: [{ Service: 'web', Name: 'web-web-1', State: 'restarting', Health: 'unhealthy' }],
        old: [
          { Service: 'app', Name: 'old-app-1', Image: '{{registry}}/old:1.0.0', State: 'running', Health: 'healthy' },
        ],
      },
      updateCheck: { tags: { old: ['1.0.0', '1.1.0'] }, digest: PHONE_REGISTRY_DIGEST },
    },
  });

  type Page = import('@playwright/test').Page;
  const show = (page: Page, view: string) =>
    page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`).click();
  // Nothing is allowed to scroll sideways here, so there is no allowlist.
  const overflow = (page: Page) =>
    page.evaluate(() => {
      const root = document.documentElement;
      const past = [...document.querySelectorAll<HTMLElement>('header *, main *, nav[aria-label="Views"] *')].filter(
        (el) => el.getClientRects().length > 0 && el.getBoundingClientRect().right > root.clientWidth + 0.5,
      );
      return {
        width: root.clientWidth,
        page: root.scrollWidth - root.clientWidth,
        past: past.map((el) => el.outerHTML.slice(0, 80)),
      };
    });

  async function expectNoSidewaysScroll(page: Page, sizes: { width: number; height: number }[]) {
    for (const [view, ready] of [
      ['now', '[data-testid="now-headline"]'],
      ['deploys', '[data-testid="deploy-row"]'],
      ['stacks', '[data-testid="roster-row"]'],
      ['logs', '.log-line'],
    ]) {
      await show(page, view);
      await expect(page.locator(ready).first()).toBeVisible();
      for (const size of sizes) {
        await page.setViewportSize(size);
        await expect
          .poll(() => overflow(page), `${view} at ${size.width}`)
          .toEqual({ width: size.width, page: 0, past: [] });
      }
    }
  }

  // Head actions that share pixels with the close button, or sit beside the title instead of below it.
  const misplacedActions = (panel: import('@playwright/test').Locator) =>
    panel.evaluate((root) => {
      const title = root.querySelector('.dp-title')!.getBoundingClientRect();
      const close = root.querySelector('[data-testid="detail-close"]')!;
      const c = close.getBoundingClientRect();
      const others = [...root.querySelectorAll<HTMLElement>('.dp-actions > *')].filter(
        (el) => el !== close && el.getClientRects().length > 0,
      );
      const bad = others.filter((el) => {
        const r = el.getBoundingClientRect();
        const covered = r.left < c.right && r.right > c.left && r.top < c.bottom && r.bottom > c.top;
        return covered || r.top < title.bottom - 0.5;
      });
      return { actions: others.length > 0, misplaced: bad.map((el) => el.outerHTML.slice(0, 80)) };
    });

  test('UD16: nothing scrolls sideways at 320 px', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    const beacon = page.locator('[data-testid="health-beacon"]');
    await expect(beacon).toBeVisible();
    await expectNoSidewaysScroll(page, [
      { width: 360, height: 800 },
      { width: 390, height: 844 },
      { width: 1194, height: 834 },
      { width: 1000, height: 800 },
      { width: 320, height: 640 },
    ]);

    // Every header control at once: a queued change, then a held run with one more stack to come.
    expect(await skipper.postAutosync(LONG_STACK, false)).toBe(200);
    skipper.setStackImage(LONG_STACK, '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(page.locator('[data-testid="pending-pill"]')).toBeVisible();
    skipper.hold();
    skipper.setStackImage('api', '1.26');
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(page.locator('[data-testid="deploy-count"]')).toHaveText('+1');
    await expect(beacon).toBeVisible();
    await expect(page.locator('[data-testid="update-badge"]')).toBeVisible();
    await expect(page.locator('[data-testid="hosts-btn"]')).toBeVisible();
    await expectNoSidewaysScroll(page, [
      { width: 1000, height: 800 },
      { width: 320, height: 640 },
    ]);
    skipper.release();
  });

  test('UD17: the detail can be closed at 320 px', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, LONG_STACK);
    const panel = page.locator(`[data-testid="detail-panel"][data-stack="${LONG_STACK}"]`);
    await expect(panel).toBeVisible();
    const close = panel.locator('[data-testid="detail-close"]');
    await expect.poll(() => overflow(page)).toEqual({ width: 320, page: 0, past: [] });
    await expect(close).toBeInViewport({ ratio: 1 });
    await expect
      .poll(async () => {
        const box = await close.boundingBox();
        return box !== null && box.x >= 0 && box.x + box.width <= 320;
      })
      .toBe(true);
    await expect.poll(() => misplacedActions(panel)).toEqual({ actions: true, misplaced: [] });
    await close.click();
    await expect(panel).toHaveCount(0);
    await expect(page.locator(`[data-testid="roster-row"][data-stack="${LONG_STACK}"]`)).toBeVisible();

    // The update summary is the widest the Containers head gets.
    await openStackDetail(page, 'old');
    await expect(page.locator('[data-testid="update-check-meta"]')).toBeVisible();
    await expect.poll(() => overflow(page)).toEqual({ width: 320, page: 0, past: [] });
    const old = page.locator('[data-testid="detail-panel"][data-stack="old"]');
    await expect.poll(() => misplacedActions(old)).toEqual({ actions: true, misplaced: [] });
  });
});

// UD18-UD23 — The views are named tabs: in the header from 1000 px, a bottom bar below (UI_SPEC §Layout).
test.describe('Maske D: named tabs', () => {
  type Page = import('@playwright/test').Page;
  const nav = (page: Page) => page.getByTestId('view-toggle');
  const tab = (page: Page, view: string) => nav(page).locator(`button[data-view="${view}"]`);
  const home = (page: Page) =>
    nav(page).evaluate((el) => ({
      parent: el.closest('header') ? 'header' : el.parentElement!.tagName.toLowerCase(),
      beforeScripts: el.nextElementSibling?.tagName === 'SCRIPT',
    }));
  const box = async (locator: import('@playwright/test').Locator) => (await locator.boundingBox())!;
  const WORDS = ['Now', 'Stacks', 'Activity', 'Log'];

  test('UD18: four named tabs in the header at 1440 px', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`${skipper.baseURL}/`);
    await expect(nav(page).locator('button')).toHaveText(WORDS);
    for (const word of await nav(page).locator('.vt-lbl').all()) await expect(word).toBeVisible();
    expect(await home(page)).toEqual({ parent: 'header', beforeScripts: false });
    await expect(page.getByRole('navigation', { name: 'Views' })).toHaveCount(1);

    await tab(page, 'logs').click();
    await expect(nav(page).locator('[aria-current="page"]')).toHaveText(['Log']);
    await expect(page.getByTestId('view-title')).toHaveText('Log');
    await tab(page, 'deploys').click();
    await expect(nav(page).locator('[aria-current="page"]')).toHaveText(['Activity']);
    await expect(page.getByTestId('view-title')).toHaveText('Activity');
  });

  test('UD19: the tabs move to the bottom when the window narrows and back', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 1000, height: 800 });
    await page.goto(`${skipper.baseURL}/`);
    await expect.poll(() => home(page)).toEqual({ parent: 'header', beforeScripts: false });
    await tab(page, 'stacks').focus();

    await page.setViewportSize({ width: 999, height: 800 });
    await expect.poll(() => home(page)).toEqual({ parent: 'body', beforeScripts: true });
    await expect(nav(page)).toHaveCount(1);
    await expect(tab(page, 'stacks')).toBeFocused();

    await page.setViewportSize({ width: 1000, height: 800 });
    await expect.poll(() => home(page)).toEqual({ parent: 'header', beforeScripts: false });
    await expect(nav(page)).toHaveCount(1);
    await expect(tab(page, 'stacks')).toBeFocused();

    // The layout must not depend on when the move runs: put the narrow page's tabs back into the header.
    await page.setViewportSize({ width: 360, height: 800 });
    await expect.poll(() => home(page)).toEqual({ parent: 'body', beforeScripts: true });
    const early = await page.evaluate(() => {
      document.getElementById('tab-slot')!.appendChild(document.getElementById('view-toggle')!);
      const root = document.documentElement;
      return {
        page: root.scrollWidth - root.clientWidth,
        past: [...document.querySelectorAll('header *')].filter((el) => el.getBoundingClientRect().right > root.clientWidth + 0.5).length,
      };
    });
    expect(early).toEqual({ page: 0, past: 0 });
  });

  test('UD20: a bottom bar at 390 px', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`${skipper.baseURL}/`);
    await expect.poll(() => home(page)).toEqual({ parent: 'body', beforeScripts: true });
    await expect.poll(() => box(nav(page))).toMatchObject({ x: 0, width: 390 });
    const bar = await box(nav(page));
    expect(bar.y + bar.height).toBe(844);
    expect(bar.height).toBe(60);
    const items = await nav(page).locator('button').all();
    expect(items).toHaveLength(4);
    for (const item of items) {
      const size = await box(item);
      expect(size.height).toBeGreaterThanOrEqual(60);
      expect(size.width).toBeCloseTo(390 / 4, 0);
      const icon = await box(item.locator('.vt-ico'));
      const word = await box(item.locator('.vt-lbl'));
      expect(word.y).toBeGreaterThanOrEqual(icon.y + icon.height);
    }

    // The phone sheet lies over the bar.
    await openStackDetail(page, 'web');
    await expect(page.getByTestId('detail-panel')).toBeVisible();
    const covered = await nav(page).evaluate((el) => {
      const r = el.getBoundingClientRect();
      return !el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2));
    });
    expect(covered).toBe(true);
  });

  test.describe('twelve stacks', () => {
    const STACKS = Array.from({ length: 12 }, (_, i) => `stack-${String(i + 1).padStart(2, '0')}`);
    test.use({ viewport: { width: 390, height: 844 }, startOptions: { stacks: STACKS } });

    test('UD21: the bar covers no last row, log line or toast', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      await tab(page, 'stacks').click();
      const rows = page.getByTestId('roster-row');
      await expect(rows).toHaveCount(STACKS.length);
      const barTop = (await box(nav(page))).y;
      expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeGreaterThan(844);
      await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
      const last = await box(rows.last());
      expect(last.y + last.height).toBeLessThanOrEqual(barTop);

      await tab(page, 'logs').click();
      await expect(page.locator('.log-line').first()).toBeAttached();
      const log = await box(page.locator('#log-view'));
      expect(log.y + log.height).toBeLessThanOrEqual(barTop);

      await openAutosync(page);
      await page.locator('[data-testid="stack-switch"][data-stack="stack-01"]').click();
      const toast = page.getByTestId('toast');
      await expect(toast).toBeVisible();
      await expect
        .poll(async () => {
          const t = await box(toast);
          return t.y + t.height <= barTop;
        })
        .toBe(true);
    });
  });

  test.describe('an unhealthy stack', () => {
    const HEALTHY = [{ Service: 'web', Name: 'web-web-1', State: 'running', Health: 'healthy' }];
    const SICK = [{ Service: 'web', Name: 'web-web-1', State: 'restarting', Health: 'unhealthy' }];
    test.use({
      viewport: { width: 390, height: 844 },
      startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: SICK } },
    });

    test('UD22: the Now tab counts stacks that need you', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      await tab(page, 'now').click();
      const headline = page.getByTestId('now-headline');
      const pill = page.getByTestId('tab-need');
      const words = () => Promise.all(WORDS.map((_, i) => box(nav(page).locator('.vt-lbl').nth(i))));
      await expect(headline).toHaveText('1 stack needs you');
      await expect(pill).toHaveText('1');
      await expect(tab(page, 'now')).toHaveAccessibleName('Now, 1 need you');
      const withPill = await words();

      skipper.setStackHealth('web', HEALTHY);
      await expect(headline).toHaveText('Your stack is healthy');
      await expect(pill).toHaveCount(0);
      await expect(tab(page, 'now')).toHaveAccessibleName('Now');
      expect(await words()).toEqual(withPill);

      // The count follows while another view is up.
      await tab(page, 'stacks').click();
      skipper.setStackHealth('web', SICK);
      await expect(pill).toHaveText('1');
    });

    test('UD24: loading and a lost connection leave the tabs alone', async ({ page, skipper }) => {
      const stream = { unreachable: true };
      await page.route('**/api/events', (route) =>
        stream.unreachable ? route.fulfill({ status: 503, body: 'unreachable' }) : route.continue(),
      );
      await page.goto(`${skipper.baseURL}/`);
      const pill = page.getByTestId('tab-need');
      await expect(page.getByTestId('load-error')).toBeVisible();
      await expect(nav(page).locator('.vt-lbl')).toHaveText(WORDS);
      await expect(pill).toHaveCount(0);

      stream.unreachable = false;
      await page.getByTestId('load-retry').click();
      await expect(pill).toHaveText('1');

      await skipper.stop();
      await expect(page.getByTestId('conn-indicator')).toHaveAttribute('data-state', 'reconnecting');
      await expect(nav(page).locator('.vt-lbl')).toHaveText(WORDS);
      await expect(pill).toHaveText('1');
      await expect(tab(page, 'now')).toHaveAccessibleName('Now, 1 need you');
    });
  });

  test.describe('at 320 px', () => {
    test.use({ viewport: { width: 320, height: 640 }, isMobile: true, hasTouch: true });

    test('UD23: at 320 px the four items fit', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      await expect.poll(() => home(page)).toEqual({ parent: 'body', beforeScripts: true });
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth),
      ).toBe(0);
      for (const item of await nav(page).locator('button').all()) {
        const word = item.locator('.vt-lbl');
        await expect(word).toBeVisible();
        const outer = await box(item);
        const inner = await box(word);
        expect(inner.x).toBeGreaterThanOrEqual(outer.x);
        expect(inner.x + inner.width).toBeLessThanOrEqual(outer.x + outer.width);
        expect(outer.x + outer.width).toBeLessThanOrEqual(320);
      }
    });
  });
});

// UD8 — More opens from its own button and is the same on every view; the tabs only navigate.
test('UD8: settings live in More, opened from its own button, not the tab', async ({ page, skipper }) => {
  const options = page.locator('[data-testid="view-options"]');
  const timeMode = page.locator('[data-testid="time-mode"]');
  const tab = (view: string) => page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`);
  const moreBtn = page.locator('[data-testid="more-btn"]');

  await page.goto(`${skipper.baseURL}/`);
  await expect(options).toBeHidden();
  await expect(timeMode).toBeHidden();

  // The tab only navigates: clicking the active one opens nothing.
  await tab('deploys').click();
  await expect(options).toBeHidden();

  for (const view of ['deploys', 'logs']) {
    await tab(view).click();
    await moreBtn.click();
    await expect(options).toBeVisible();
    await expect(moreBtn).toHaveAttribute('aria-expanded', 'true');
    await expect(timeMode).toBeVisible();
    await page.locator('header .brand').click();
    await expect(options).toBeHidden();
  }
});

// UD9 — Theme glyph: moon in dark, sun in light, flips on toggle.
test('UD9: the theme toggle glyph shows a moon in dark and a sun in light', async ({
  page,
  skipper,
}) => {
  const glyph = page.locator('[data-testid="theme-toggle"] .tg-ico');

  await page.goto(`${skipper.baseURL}/`);
  await page.locator('[data-testid="more-btn"]').click();
  await expect(glyph.locator('.tg-moon')).toBeVisible();
  await expect(glyph.locator('.tg-sun')).toBeHidden();

  await page.locator('[data-testid="theme-toggle"]').click();
  await expect(glyph.locator('.tg-sun')).toBeVisible();
  await expect(glyph.locator('.tg-moon')).toBeHidden();
});

// UD15 — Header control labels are human words in sentence case (design concept Q1); connection state stays machine-lower-case.
test('UD15: the connection state reads in lower case beside the worded controls', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(page.locator('[data-testid="more-btn"] .hdr-word')).toHaveText('More');
  await expect(page.locator('[data-testid="conn-indicator"] #conn-text')).toHaveText(/^[a-z…]+$/);
});

// UD1 — Theme toggle persists in `localStorage colorScheme`; the head script applies `light` before first paint (no flash).
test('UD1: theme toggle switches dark<->light, persists, and applies before paint', async ({
  page,
  skipper,
}) => {
  const themeToggle = page.locator('[data-testid="theme-toggle"]');
  const toggleScheme = async () => {
    await page.locator('[data-testid="more-btn"]').click();
    await themeToggle.click();
    await page.keyboard.press('Escape');
    await expect(page.locator('[data-testid="view-options"]')).toBeHidden();
  };
  const isLight = () => page.evaluate(() => document.documentElement.classList.contains('light'));
  const storedColorScheme = () => page.evaluate(() => localStorage.getItem('colorScheme'));

  await page.goto(`${skipper.baseURL}/`);
  await expect(page.locator('[data-testid="deploy-row"]')).toHaveCount(1);

  expect(await isLight()).toBe(false);
  await visualSnapshot(page, 'theme-dark.png', { mask: pageMasks(page) });

  await toggleScheme();
  expect(await isLight()).toBe(true);
  expect(await storedColorScheme()).toBe('light');
  // Escape leaves More focused; the baseline shows the header at rest.
  await page.locator(':focus').blur();
  await visualSnapshot(page, 'theme-light.png', { mask: pageMasks(page) });

  // Reload: `light` must be present immediately, without interaction.
  await page.reload();
  expect(await isLight()).toBe(true);

  await toggleScheme();
  expect(await isLight()).toBe(false);
  expect(await storedColorScheme()).toBe('dark');
});

// UD13 — OS colour scheme: followed live with no saved choice; a saved choice wins.
test.describe('UD13: light/dark follows the OS until a choice is saved', () => {
  test.use({ colorScheme: 'light' });

  test('an unsaved choice follows the OS, a saved one wins', async ({ page, skipper }) => {
    const isLight = () => page.evaluate(() => document.documentElement.classList.contains('light'));
    const themeToggle = page.locator('[data-testid="theme-toggle"]');
    // Resolves once a listener registered after the app's has seen the flip, so the app has too.
    const flipOS = async (scheme: 'light' | 'dark') => {
      const seen = page.evaluate(
        (s) =>
          new Promise<void>((resolve) => {
            window.matchMedia('(prefers-color-scheme: light)').addEventListener('change', () => resolve(), { once: true });
            document.documentElement.dataset.osProbe = s;
          }),
        scheme,
      );
      await expect(page.locator('html')).toHaveAttribute('data-os-probe', scheme);
      await page.emulateMedia({ colorScheme: scheme });
      await seen;
    };

    await page.goto(`${skipper.baseURL}/`);
    expect(await isLight()).toBe(true);
    await expect(themeToggle).toHaveClass(/\bactive\b/);

    await page.emulateMedia({ colorScheme: 'dark' });
    await expect(page.locator('html')).not.toHaveClass(/\blight\b/);
    await expect(themeToggle).not.toHaveClass(/\bactive\b/);

    await page.locator('[data-testid="more-btn"]').click();
    await themeToggle.click();
    expect(await page.evaluate(() => localStorage.getItem('colorScheme'))).toBe('light');
    await flipOS('light');
    await flipOS('dark');
    expect(await isLight()).toBe(true);
    await page.reload();
    expect(await isLight()).toBe(true);
  });
});

// UD14 — At ≤700px More carries the same appearance row as on a desktop.
test('UD14: on mobile More carries the light/dark row', async ({ page, skipper }) => {
  const isLight = () => page.evaluate(() => document.documentElement.classList.contains('light'));
  const row = page.locator('[data-testid="theme-toggle"]');

  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${skipper.baseURL}/`);
  await expect(row).toBeHidden();
  await page.locator('[data-testid="more-btn"]').click();
  await expect(row).toBeVisible();
  await row.click();
  expect(await isLight()).toBe(true);
  await expect(row).toHaveClass(/\bactive\b/);
  expect(await page.evaluate(() => localStorage.getItem('colorScheme'))).toBe('light');
});

// UD6 / UD6b need `ui_theme_switcher`; the default (off) is UD7.
test.describe('theme switcher enabled', () => {
  test.use({ startOptions: { stacks: ['web'], themeSwitcher: true } });

  // UD6 — the `theme-option-*` rows in More are a local-only override: persists across reload, never touches `data-server-theme`, shows a dismissible mismatch notice.
  test('UD6: theme picker switches live, persists a local override, and surfaces a mismatch notice', async ({
    page,
    skipper,
  }) => {
    const moreBtn = page.locator('[data-testid="more-btn"]');
    const themeOption = (id: string) => page.locator(`[data-testid="theme-option-${id}"]`);
    const pick = async (id: string) => {
      await moreBtn.click();
      await themeOption(id).click();
      await page.keyboard.press('Escape');
    };
    const notice = page.locator('[data-testid="theme-notice"]');
    const noticeClose = page.locator('[data-testid="theme-notice-close"]');
    const effectiveTheme = () => page.evaluate(() => document.documentElement.getAttribute('data-theme'));
    const serverTheme = () => page.evaluate(() => document.documentElement.getAttribute('data-server-theme'));
    const storedOverride = () => page.evaluate(() => localStorage.getItem('themeOverride'));

    await page.goto(`${skipper.baseURL}/`);
    const configured = await serverTheme();

    expect(await effectiveTheme()).toBe(configured);
    await moreBtn.click();
    await expect(themeOption(configured as string)).toHaveAttribute('aria-checked', 'true');
    await page.keyboard.press('Escape');
    await expect(notice).toBeHidden();

    const other = configured === 'nord' ? 'gruvbox' : 'nord';
    await pick(other);
    expect(await effectiveTheme()).toBe(other);
    expect(await storedOverride()).toBe(other);
    await expect(notice).toBeVisible();
    await expect(notice).toContainText(THEME_LABELS[configured as string]);

    await page.reload();
    expect(await effectiveTheme()).toBe(other);
    await moreBtn.click();
    await expect(themeOption(other)).toHaveAttribute('aria-checked', 'true');
    await page.keyboard.press('Escape');
    await expect(notice).toBeVisible();

    await noticeClose.click();
    await expect(notice).toBeHidden();
    expect(await storedOverride()).toBe(other);

    await pick(configured as string);
    expect(await effectiveTheme()).toBe(configured);
    expect(await storedOverride()).toBe(null);
    await expect(notice).toBeHidden();
  });

  // UD6b — the notice auto-hides; the clock is faked before navigation so the 6000ms setTimeout is virtual.
  test('UD6b: theme mismatch notice auto-hides a few seconds after it appears', async ({
    page,
    skipper,
  }) => {
    await page.clock.install();

    const notice = page.locator('[data-testid="theme-notice"]');

    await page.goto(`${skipper.baseURL}/`);
    const configured = await page.evaluate(() => document.documentElement.getAttribute('data-server-theme'));
    const other = configured === 'nord' ? 'gruvbox' : 'nord';

    await page.locator('[data-testid="more-btn"]').click();
    await page.locator(`[data-testid="theme-option-${other}"]`).click();
    await expect(notice).toBeVisible();

    await page.clock.fastForward('00:07');
    await expect(notice).toBeHidden();
  });
});

// UD7 — Switcher off (default): palette menu absent and a saved override stays dormant.
test('UD7: with the switcher off, the picker is hidden and a saved override is ignored', async ({
  page,
  skipper,
}) => {
  const themeMenu = page.locator('[data-testid="theme-menu"]');
  const notice = page.locator('[data-testid="theme-notice"]');
  const effectiveTheme = () => page.evaluate(() => document.documentElement.getAttribute('data-theme'));

  await page.goto(`${skipper.baseURL}/`);
  await page.locator('[data-testid="more-btn"]').click();
  const configured = await page.evaluate(() => document.documentElement.getAttribute('data-server-theme'));

  await expect(themeMenu).toBeHidden();
  expect(await effectiveTheme()).toBe(configured);
  await expect(notice).toBeHidden();

  // Seed an override as if saved while the switcher was on; it must be ignored.
  const other = configured === 'nord' ? 'gruvbox' : 'nord';
  await page.evaluate((t) => localStorage.setItem('themeOverride', t), other);
  await page.reload();

  expect(await effectiveTheme()).toBe(configured);
  await page.locator('[data-testid="more-btn"]').click();
  await expect(themeMenu).toBeHidden();
  await expect(notice).toBeHidden();
});

// UD2 — `conn-indicator` data-state: connected → reconnecting on backend kill → connected on auto-reconnect.
test('UD2: connection indicator tracks connected→reconnecting→connected', async ({
  page,
  skipper,
}) => {
  const conn = page.locator('[data-testid="conn-indicator"]');

  await page.goto(`${skipper.baseURL}/`);
  await expect(conn).toHaveAttribute('data-state', 'connected');

  await skipper.stop();
  await expect(conn).toHaveAttribute('data-state', 'reconnecting');

  await skipper.relaunch();
  await expect(conn).toHaveAttribute('data-state', 'connected', { timeout: 15000 });
});

// UD10 — Fatal-stream recovery: a non-2xx reconnect closes EventSource for good, so the page must retry itself (UD2 is the transient case).
test('UD10: indicator recovers after a fatal (non-200) stream error the browser will not retry', async ({
  page,
  skipper,
}) => {
  const conn = page.locator('[data-testid="conn-indicator"]');

  await page.goto(`${skipper.baseURL}/`);
  await expect(conn).toHaveAttribute('data-state', 'connected');

  // A 503 closes EventSource for good on retry; the already-open stream is untouched.
  await page.route('**/api/events', (route) => route.fulfill({ status: 503 }));

  await skipper.stop();
  await expect(conn).toHaveAttribute('data-state', 'reconnecting');

  // The browser gave up, so the page's own backoff must reopen the stream.
  await page.unroute('**/api/events');
  await skipper.relaunch();
  await expect(conn).toHaveAttribute('data-state', 'connected', { timeout: 15000 });
});

// UD12 — State published while the stream connects is not lost: hold /api/events, queue a deploy, release; the baseline must carry it.
test('UD12: a state change published while the stream connects still reaches the UI', async ({
  page,
  skipper,
}) => {
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  let markAttempted = () => {};
  const attempted = new Promise<void>((resolve) => {
    markAttempted = resolve;
  });

  // Hold only the first stream request; the page's own retries pass through.
  let holdNext = true;
  await page.route('**/api/events', async (route) => {
    if (!holdNext) return route.continue();
    holdNext = false;
    markAttempted(); // the page is connecting; the server has no subscriber yet
    await held;
    await route.continue();
  });

  page.goto(`${skipper.baseURL}/`).catch(() => {});
  await attempted;

  expect(await skipper.postAutosync('', false)).toBe(200);
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  // Read out-of-band (page.route does not see this) that the server really queued it.
  await expect
    .poll(async () => (await (await fetch(`${skipper.baseURL}/api/queue`)).json()).count)
    .toBe(1);

  release();

  await expect(page.locator('[data-testid="pending-pill"]')).toBeVisible();
});

// UD3 — `deploy-indicator` names the deploying stack(s), else `idle`; mirrored into `aria-label` so it survives mobile hiding.
test('UD3: deploy indicator names the active stack while held, idle otherwise', async ({
  page,
  skipper,
}) => {
  const indicator = page.locator('[data-testid="deploy-indicator"]');

  await page.goto(`${skipper.baseURL}/`);
  // The idle text is hidden; the state lives in aria-label.
  await expect(indicator).toHaveAttribute('aria-label', 'idle');

  skipper.hold();
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(indicator).toHaveAttribute('aria-label', 'deploying web');

  skipper.release();
  await expect(indicator).toHaveAttribute('aria-label', 'idle');
});

// UD11 — Tap-tip opt-in via `data-taptip` on non-header controls: mouse/pen get no bubble, `.view-options` controls stay silent.
test.describe('UD11: tap-tip opt-in on non-header controls', () => {
  // Seeded health: the Containers tab lists a service only once health landed.
  test.use({
    startOptions: {
      stacks: ['web'],
      healthPoll: 1,
      initialHealth: { web: [{ Service: 'app', State: 'running', Health: 'healthy' }] },
    },
  });

  test('a non-header glyph flashes on touch, stays silent on mouse, and auto-hides', async ({
    page,
    skipper,
  }) => {
    await page.clock.install(); // before navigation, so the bubble's own setTimeout is captured
    await page.goto(`${skipper.baseURL}/`);

    await openStackDetail(page, 'web', 'containers');
    const logBtn = page.locator('[data-testid="health-service"] [data-testid="clog-btn"]').first();
    const tip = page.locator('.tap-tip');
    const title = await logBtn.getAttribute('title');

    await logBtn.dispatchEvent('pointerdown', { pointerType: 'touch' });
    await expect(tip).toHaveClass(/\bshow\b/);
    await expect(tip).toHaveText(title!);

    await page.clock.fastForward('00:02'); // past the 1600ms auto-hide timer
    await expect(tip).not.toHaveClass(/\bshow\b/);

    await logBtn.dispatchEvent('pointerdown', { pointerType: 'mouse' });
    await expect(tip).not.toHaveClass(/\bshow\b/);
  });
});

// UD25–UD30 — the header keeps three named controls: Hosts, Find and More (UI_SPEC "More").
test.describe('header: Hosts, Find and More', () => {
  const words = (page: import('@playwright/test').Page) => page.locator('header .status-area .hdr-word:visible');
  const controls = (page: import('@playwright/test').Page) =>
    page.evaluate(() =>
      Array.from(document.querySelectorAll('header .status-area button, header .status-area [role="button"]'))
        .filter((el) => !el.closest('.view-options, .beacon-pop') && el.getClientRects().length > 0)
        .map((el) => el.getAttribute('data-testid'))
        .filter((id) => id !== 'deploy-indicator'),
    );
  const more = (page: import('@playwright/test').Page) => page.getByTestId('more-btn');
  const popover = (page: import('@playwright/test').Page) => page.getByTestId('view-options');

  test.describe('with a peer', () => {
    test.use({
      viewport: { width: 1440, height: 900 },
      startOptions: { stacks: ['web'], hostName: 'host-a', peers: [{ name: 'host-b', reachable: false }] },
    });

    test("UD25: the header's right side holds Hosts, Find and More with words at 1440 px", async ({
      page,
      skipper,
    }) => {
      await page.goto(`${skipper.baseURL}/`);
      await expect(words(page)).toHaveText(['Hosts', 'Find', 'More']);
      expect(await controls(page)).toEqual(['hosts-btn', 'stack-search-btn', 'more-btn']);
      for (const [id, word] of [['hosts-btn', 'Hosts'], ['stack-search-btn', 'Find'], ['more-btn', 'More']]) {
        await expect(page.getByTestId(id)).toHaveAttribute('aria-label', word);
      }
    });

    test.describe('during a run over long stack names', () => {
      const STACKS = ['immich', 'monitoring', 'nextcloud', 'paperless', 'syncthing', 'vaultwarden'];
      const SICK = [{ Service: 'app', State: 'restarting', Health: 'unhealthy' }];
      test.use({
        startOptions: {
          stacks: STACKS,
          peers: [{ name: 'host-b' }],
          healthPoll: 1,
          initialHealth: { wiki: SICK, syncthing: SICK },
        },
      });

      test('UD35: the deploy trail gives way, no header control leaves the screen', async ({
        page,
        skipper,
      }) => {
        await page.goto(`${skipper.baseURL}/`);
        await expect(page.getByTestId('hosts-btn')).toBeVisible();
        await expect(page.getByTestId('health-beacon')).toBeVisible();
        skipper.hold();
        for (const name of STACKS) skipper.setStackImage(name, '1.26');
        expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
        await expect(page.getByTestId('deploy-count')).toHaveText('+5');

        for (const width of [701, 744, 1001, 1280]) {
          await page.setViewportSize({ width, height: 800 });
          const sideways = () =>
            page.evaluate(() => {
              const root = document.documentElement;
              return root.scrollWidth - root.clientWidth;
            });
          await expect.poll(sideways, `at ${width}`).toBe(0);
          await expect(more(page), `at ${width}`).toBeInViewport({ ratio: 1 });
          const clipped = () =>
            page.evaluate(() =>
              [...document.querySelectorAll('header .brand-name, header .brand-version')].filter(
                (el) => el.scrollWidth > el.clientWidth && el.clientWidth > 0,
              ).length,
            );
          await expect.poll(clipped, `wordmark and version at ${width}`).toBe(0);
        }
        skipper.release();
      });
    });

    test('UD31: More and the other pop-outs replace each other', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      const hosts = page.getByTestId('hosts-drawer');

      await page.getByTestId('hosts-btn').click();
      await expect(hosts).toHaveClass(/\bopen\b/);
      await more(page).click();
      await expect(popover(page)).toBeVisible();
      await expect(hosts).not.toHaveClass(/\bopen\b/);

      await page.getByTestId('hosts-btn').click();
      await expect(hosts).toHaveClass(/\bopen\b/);
      await expect(popover(page)).toBeHidden();
      await expect(more(page)).toHaveAttribute('aria-expanded', 'false');
    });
  });

  test("UD34: without a peer the header's right side holds Find and More", async ({ page, skipper }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`${skipper.baseURL}/`);
    await expect(words(page)).toHaveText(['Find', 'More']);
    expect(await controls(page)).toEqual(['stack-search-btn', 'more-btn']);
  });

  test.describe('a fresh browser', () => {
    test.use({ seedTourSeen: false });

    test('UD36: a fresh browser sees no tour', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      await expect(page.getByTestId('deploy-row')).toHaveCount(1);
      await expect(more(page)).toBeVisible();
      await expect(page.getByTestId('header-tour')).toHaveCount(0);
    });
  });

  test('UD26: More lists autosync, appearance, exact times and the manual', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.getByTestId('deploy-row')).toHaveCount(1);
    for (const view of ['deploys', 'stacks', 'logs', 'now']) {
      await page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`).click();
      await more(page).click();
      await expect(popover(page).locator('.vo-name:visible')).toHaveText([
        'Autosync',
        'Light appearance',
        'Exact times',
        'Changes column',
        'Manual',
      ]);
      for (const row of await popover(page).locator('.vo-row:visible').all()) {
        // Layout units can report 44px as 43.999996.
        expect(Math.round((await row.boundingBox())!.height * 100) / 100).toBeGreaterThanOrEqual(44);
      }
      await page.keyboard.press('Escape');
      await expect(popover(page)).toBeHidden();
    }

    await more(page).click();
    await expect(page.getByTestId('autosync-btn').locator('.vo-state')).toHaveText('On');
    await expect(page.getByTestId('theme-toggle').locator('.vo-state')).toHaveText('Now: dark');
    await expect(page.getByTestId('time-mode').locator('.vo-state')).toHaveText(/^Off: (just now|\d+[smh] ago)$/);
    const manual = page.getByTestId('manual-link');
    await expect(manual).toHaveAttribute('href', 'https://polandy.github.io/skipper-cd/');
    await expect(manual).toHaveAttribute('target', '_blank');
    await expect(manual).toHaveAttribute('rel', 'noopener');
    await expect(manual.locator('.vo-state')).toHaveText(`v${buildVersion} · ${buildCommit}`);
  });

  test('UD27: Autosync in More opens the drawer and shows the waiting count', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.getByTestId('deploy-row')).toHaveCount(1);
    const before = await more(page).boundingBox();

    expect(await skipper.postAutosync('web', false)).toBe(200);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(more(page).getByTestId('pending-pill')).toHaveText('1');
    expect(await more(page).boundingBox()).toEqual(before);

    await more(page).click();
    await expect(page.getByTestId('autosync-btn').locator('.vo-state')).toHaveText('On · 1 waiting');
    await page.keyboard.press('Escape');

    await openAutosync(page);
    await expect(popover(page)).toBeHidden();
    await expect(page.getByTestId('autosync-drawer')).toHaveAttribute('data-settled', 'true');
    await page.keyboard.press('Escape');
    await expect(more(page)).toBeFocused();

    // Paused is the global switch, which the pause banner also reports.
    expect(await skipper.postAutosync('', false)).toBe(200);
    await expect(page.getByTestId('pause-banner')).toBeVisible();
    await more(page).click();
    await expect(page.getByTestId('autosync-btn').locator('.vo-state')).toHaveText('Paused · 1 waiting');
  });

  test('UD28: the appearance row switches the scheme and its text', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await more(page).click();
    const row = page.getByTestId('theme-toggle');
    await expect(row.locator('.vo-name')).toHaveText('Light appearance');
    await row.click();
    await expect(page.locator('html')).toHaveClass(/\blight\b/);
    await expect(row.locator('.vo-name')).toHaveText('Dark appearance');
    await expect(row.locator('.vo-state')).toHaveText('Now: light');
    await expect(popover(page)).toBeVisible();
  });

  test('UD29: Exact times switches every time on the page', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    const activity = page.locator('[data-testid="deploy-row"][data-stack="web"] [data-testid="time-cell"]');
    const stacksWhen = page.locator('[data-testid="roster-row"][data-stack="web"] .roster-when');
    const tabOf = (view: string) => page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`);
    const relative = /^(just now|\d+[smh] ago)$/;
    await expect(activity).toHaveText(relative);
    await tabOf('stacks').click();
    await expect(stacksWhen).toHaveText(relative);

    await more(page).click();
    const toggle = page.getByTestId('time-mode');
    await expect(toggle).toHaveRole('switch');
    await toggle.click();
    await expect(toggle).toHaveAttribute('aria-checked', 'true');
    await expect(stacksWhen).toHaveText(/\d:\d\d/);
    const exact = await stacksWhen.textContent();
    await expect(toggle.locator('.vo-state')).toHaveText(`On: ${exact}`);
    await page.keyboard.press('Escape');

    await tabOf('deploys').click();
    await expect(activity).toHaveText(exact!);
  });

  test('UD32: before the first snapshot the rows carry no state they do not know', async ({ page, skipper }) => {
    // The stream never answers, so no snapshot can have arrived.
    await page.route('**/api/events', () => {});
    await page.goto(`${skipper.baseURL}/`);
    await more(page).click();
    await expect(page.getByTestId('autosync-btn').locator('.vo-name')).toHaveText('Autosync');
    await expect(page.getByTestId('autosync-btn').locator('.vo-state')).toHaveText('');
    await expect(page.getByTestId('time-mode').locator('.vo-state')).toHaveText('Off');
    await page.getByTestId('time-mode').click();
    await expect(page.getByTestId('time-mode').locator('.vo-state')).toHaveText('On');
  });

  test('UD33: at 1194x834 More stays on screen', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 1194, height: 834 });
    await page.goto(`${skipper.baseURL}/`);
    await more(page).click();
    const box = (await popover(page).boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(1194);
    expect(box.y + box.height).toBeLessThanOrEqual(834);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth),
    ).toBe(0);
  });

  test.describe('on a phone', () => {
    test.use({
      viewport: { width: 390, height: 844 },
      startOptions: { stacks: ['web'], themeSwitcher: true },
    });

    test('UD30: More is a bottom sheet at 390 px and fits at 320 px', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      for (const [width, height] of [[390, 844], [360, 800], [320, 640]]) {
        await page.setViewportSize({ width, height });
        await expect(words(page)).toHaveCount(0);
        await more(page).click();
        await expect(popover(page)).toBeVisible();
        const box = (await popover(page).boundingBox())!;
        expect([box.x, box.width, box.y + box.height]).toEqual([0, width, height]);
        expect(box.y).toBeGreaterThanOrEqual(0);
        await expect(popover(page).locator('[data-theme-choice]:visible')).toHaveCount(6);
        const heights = await popover(page)
          .locator('.vo-row, [data-theme-choice]')
          .evaluateAll((rows) => rows.map((el) => el.getBoundingClientRect().height));
        expect(heights).toHaveLength(11);
        expect(heights.filter((h) => h < 44)).toEqual([]);
        const outside = await page.evaluate(() =>
          Array.from(document.querySelectorAll('.view-options *'))
            .filter((el) => el.getClientRects().length > 0)
            .filter((el) => {
              const r = el.getBoundingClientRect();
              return r.left < 0 || r.right > window.innerWidth || el.scrollWidth > el.clientWidth + 1 && el.matches('.vo-name, .vo-state');
            })
            .map((el) => el.className.toString()),
        );
        expect(outside).toEqual([]);
        expect(
          await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth),
        ).toBe(0);
        // Above the sheet is outside it: a tap there closes it.
        await page.mouse.click(1, box.y / 2);
        await expect(popover(page)).toBeHidden();
      }
    });
  });
});
