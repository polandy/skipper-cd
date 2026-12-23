import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske AR: the Logs view fits the display (tablet report 2026-08-05). See docs/dev/e2e-tests.md §4.45.
// `main`'s auto margins left the column shrink-to-fit, so a long diff line grew it past the viewport; UAR1/2 tablet/phone, UAR3 chrome, UAR4 fullscreen, UAR5 header row. Behaviour-only.

// Long enough that its diff line cannot fit any of the viewports below, so the
// pane is the only thing that may scroll sideways.
const LONG_IMAGE =
  'registry.example.com/platform/team/service-with-a-very-long-name:1.4.2-alpine-hardened-build';

const logView = (page: Page) => page.locator('#log-view');
const quickBar = (page: Page) => page.locator('[data-testid="log-quick-bar"]');

async function openLogsView(page: Page): Promise<void> {
  const logsBtn = page.locator('[data-testid="view-toggle"] button[data-view="logs"]');
  if (!(await logsBtn.evaluate((b) => b.classList.contains('active')))) {
    await logsBtn.click();
  }
}

// Pushes a change whose diff is one very long line and opens Logs with it rendered.
async function deployWideDiff(
  page: Page,
  skipper: import('../fixtures/harness').Skipper,
): Promise<void> {
  await page.goto(`${skipper.baseURL}/`);
  skipper.setStackServices('web', { app: LONG_IMAGE });
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await openLogsView(page);
  await expect(page.locator('[data-testid="log-diff"]').first()).toBeVisible();
}

// The page column must stay inside the viewport; only the diff block may scroll.
async function expectColumnFitsViewport(page: Page): Promise<void> {
  const fit = await page.evaluate(() => {
    const main = document.querySelector('main')!;
    const view = document.getElementById('log-view')!;
    return {
      inner: window.innerWidth,
      mainScrollWidth: main.scrollWidth,
      mainRight: Math.round(main.getBoundingClientRect().right),
      panelRight: Math.round(view.getBoundingClientRect().right),
      diffScrolls: (() => {
        const d = document.querySelector<HTMLElement>('#log-pane .log-diff')!;
        return d.scrollWidth > d.clientWidth;
      })(),
    };
  });
  expect(fit.mainScrollWidth).toBeLessThanOrEqual(fit.inner);
  expect(fit.mainRight).toBeLessThanOrEqual(fit.inner);
  expect(fit.panelRight).toBeLessThanOrEqual(fit.inner);
  // Positive signal that the wide content is on screen, scrolling inside the diff block.
  expect(fit.diffScrolls).toBe(true);
}

test.describe('Maske AR: the Logs view fits the display', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  // UAR1 — tablet (iPad mini, portrait).
  test.describe('UAR1: tablet', () => {
    test.use({ viewport: { width: 744, height: 1133 } }); // iPad mini, portrait

    test('a wide diff scrolls inside the pane, not off the screen', async ({ page, skipper }) => {
      await deployWideDiff(page, skipper);
      await expectColumnFitsViewport(page);
    });
  });

  // UAR2 — phone, where the chrome row wraps; search is the in-panel tool (no header magnifier or view-options popover).
  test.describe('UAR2: phone', () => {
    test.use({ viewport: { width: 390, height: 844 } });

    test('a wide diff scrolls inside the pane, not off the screen', async ({ page, skipper }) => {
      await deployWideDiff(page, skipper);
      await expectColumnFitsViewport(page);

      await expect(page.locator('[data-testid="stack-search-btn"]')).toBeHidden();
      await expect(quickBar(page).locator('[data-testid="log-search"]')).toBeVisible();
    });
  });

  // UAR3 — chrome is one row: no title bar, the filter row carries live + tools; above mobile the header magnifier owns search.
  test.describe('UAR3: one chrome row', () => {
    test.use({ viewport: { width: 744, height: 1133 } });

    test('live and the tools live in the filter row and there is no title bar', async ({
      page,
      skipper,
    }) => {
      await page.goto(`${skipper.baseURL}/`);
      await openLogsView(page);

      await expect(logView(page).locator('.clog-head')).toHaveCount(0);
      for (const id of ['logs-live', 'log-wrap', 'follow-logs', 'log-fs']) {
        await expect(quickBar(page).locator(`[data-testid="${id}"]`)).toBeVisible();
      }
      // The header magnifier owns search at this width (Maske AB).
      await expect(page.locator('[data-testid="stack-search-btn"]')).toBeVisible();
      await expect(quickBar(page).locator('[data-testid="log-search"]')).toBeHidden();

      await page.locator('[data-testid="logs-live"]').click();
      await expect(page.locator('[data-testid="logs-live"]')).toHaveClass(/paused/);
      await expect(page.locator('[data-testid="logs-stat"]')).toHaveClass(/paused/);
    });
  });

  // UAR4 — fullscreen covers the header and must not outlive the view.
  test.describe('UAR4: fullscreen covers the header', () => {
    test.use({ viewport: { width: 744, height: 1133 } });

    // What is painted at the top-centre of the viewport, where the header sits.
    const atTop = (page: Page) =>
      page.evaluate(() => {
        const el = document.elementFromPoint(Math.round(window.innerWidth / 2), 8);
        const view = document.getElementById('log-view')!;
        if (el && view.contains(el)) return 'log-view';
        return el ? el.closest('header')
            ? 'header'
            : el.tagName
          : 'none';
      });

    test('fullscreen paints over the header and Esc gives it back', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      await openLogsView(page);
      expect(await atTop(page)).toBe('header');

      await page.locator('[data-testid="log-fs"]').click();
      await expect(logView(page)).toHaveClass(/clog-fullscreen/);
      // `main`'s stacking context must outrank the sticky header.
      expect(await atTop(page)).toBe('log-view');
      const box = await logView(page).boundingBox();
      const vp = page.viewportSize()!;
      expect(box).toMatchObject({ x: 0, y: 0, width: vp.width, height: vp.height });
      // The header magnifier is covered, so the panel's own search tool returns.
      await expect(quickBar(page).locator('[data-testid="log-search"]')).toBeVisible();

      await page.keyboard.press('Escape');
      await expect(logView(page)).not.toHaveClass(/clog-fullscreen/);
      expect(await atTop(page)).toBe('header');
    });

    test('switching views drops fullscreen and reveals the new view', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      await openLogsView(page);

      await page.locator('[data-testid="log-fs"]').click();
      await expect(logView(page)).toHaveClass(/clog-fullscreen/);

      await page.keyboard.press('Escape'); // the header is only reachable again after this
      await page.locator('[data-testid="view-toggle"] button[data-view="deploys"]').click();
      await expect(logView(page)).toBeHidden();
      await expect(logView(page)).not.toHaveClass(/clog-fullscreen/);
      await expect(page.locator('#deploy-table')).toBeVisible();

      await openLogsView(page);
      await expect(logView(page)).toBeVisible();
      await expect(logView(page)).not.toHaveClass(/clog-fullscreen/);
      await expect(page.locator('[data-testid="log-fs"]')).toHaveAttribute('aria-pressed', 'false');
    });
  });

  // UAR5 — the header stays one row and never scrolls sideways; the instance is loaded (peer, unhealthy stack, theme picker) since an empty header fits anywhere.
  test.describe('UAR5: the header never scrolls sideways', () => {
    test.use({
      startOptions: {
        stacks: ['web', 'api'],
        hostName: 'host-a',
        peers: [{ name: 'host-b', reachable: false }],
        themeSwitcher: true,
        healthPoll: 1,
        initialHealth: {
          web: [{ Service: 'app', State: 'running', Health: 'healthy' }],
          api: [{ Service: 'app', State: 'running', Health: 'unhealthy' }],
        },
      },
    });

    const headerFits = (page: Page) =>
      page.evaluate(() => {
        const h = document.querySelector('header')!;
        return { scrollWidth: h.scrollWidth, clientWidth: h.clientWidth };
      });

    test.describe('phone', () => {
      // 375 px: narrowest phone class (SE); the header fits (fully lit exception: UI_SPEC, Responsive).
      test.use({ viewport: { width: 375, height: 667 } });

      test('every control fits without horizontal scroll', async ({ page, skipper }) => {
        await page.goto(`${skipper.baseURL}/`);
        await openLogsView(page);
        const h = await headerFits(page);
        expect(h.scrollWidth).toBeLessThanOrEqual(h.clientWidth);
        await expect(page.locator('[data-testid="view-toggle"]')).toBeVisible();
        // The build identity moves to the logo tooltip instead of a clipped brand.
        await expect(page.locator('[data-testid="brand-version"]')).toBeHidden();
        await expect(page.locator('.brand-icon')).toHaveAttribute('title', /^v?\d|^dev/);
      });
    });

    test.describe('tablet, first-run tour showing', () => {
      // Opt out of the global seed: the tour's captions are what widened the row.
      test.use({ viewport: { width: 744, height: 1133 }, seedTourSeen: false });

      test('the tour captions tighten instead of widening the row', async ({ page, skipper }) => {
        await page.goto(`${skipper.baseURL}/`); // a fresh context: the tour is up
        await expect(page.locator('[data-testid="header-tour"]')).toBeVisible();
        const h = await headerFits(page);
        expect(h.scrollWidth).toBeLessThanOrEqual(h.clientWidth);
      });
    });
  });
});
