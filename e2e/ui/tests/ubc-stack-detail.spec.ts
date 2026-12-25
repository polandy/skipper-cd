import { test, expect } from '../fixtures/test';
import type { Locator, Page } from '@playwright/test';
import { openAutosync } from '../fixtures/more';

test.use({ seedParkedOpen: true });

// Maske BC: the Stacks detail panel (UBC1-UBC27). See docs/dev/e2e-tests.md §4.56 and
// internal/ui/UI_SPEC.md "Stack detail panel". Behaviour-only (no snapshot).

// web declares hooks and has an app link; api has neither; wip is parked.
const HOOKS_CONFIG = `stacks:
  web:
    hooks:
      pre_deploy:
        - "echo starting backup"
      post_deploy:
        - "echo verifying deploy"
  wip:
    disabled: true
`;
const HEALTHY = [{ Service: 'app', Image: 'nginx:1.27', State: 'running', Health: 'healthy' }];

const stacksBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const rosterRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);
const panel = (page: Page, stack: string) =>
  page.locator(`[data-testid="detail-panel"][data-stack="${stack}"]`);
const tab = (page: Page, stack: string, id: string) =>
  panel(page, stack).locator(`[data-testid="detail-tab"][data-tab="${id}"]`);

const verdict = (p: Locator) => p.locator('[data-testid="stack-verdict"]');
const gitRunning = (p: Locator) => p.locator('[data-testid="git-running"]');
const headings = (p: Locator) => verdict(p).locator('.eyebrow');

// The page does not scroll sideways and nothing but the stated scrollers reaches past it.
async function expectNoSidewaysScroll(page: Page) {
  for (const size of [
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    await page.setViewportSize(size);
    await expect(page.locator('[data-testid="detail-panel"]')).toBeVisible();
    const over = await page.evaluate(() => {
      const doc = document.documentElement;
      // Tab strips and log or code boxes scroll on their own.
      const scrolls = (el: Element) => !!el.closest('.dp-tabs, .dp-pane, .chip-row, .visually-hidden');
      return {
        page: doc.scrollWidth - doc.clientWidth,
        past: [...document.querySelectorAll('[data-testid="detail-panel"] *')]
          .filter((el) => !scrolls(el) && el.getBoundingClientRect().right > doc.clientWidth + 0.5)
          .map((el) => el.className),
      };
    });
    expect(over, `${size.width}x${size.height}`).toEqual({ page: 0, past: [] });
  }
}

async function openStacks(page: Page, skipper: { baseURL: string }) {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
}

// The head's action testids in DOM order — the order the reader scans them.
async function headActions(page: Page, stack: string): Promise<string[]> {
  return panel(page, stack)
    .locator('.dp-actions')
    .evaluate((el) =>
      [...el.querySelectorAll('[data-testid]')]
        .map((e) => e.getAttribute('data-testid')!)
        .filter((id) => id !== 'app-link-pop'),
    );
}

test.describe('Maske BC: the Stacks detail panel', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api', 'wip'],
      discovery: { repoConfig: HOOKS_CONFIG, disabled: ['wip'] },
      healthPoll: 1, // health seeds the Containers tab; app-link detection rides it
      appLinks: { web: ['web.e2e.test'] },
      initialHealth: { web: HEALTHY, api: HEALTHY },
    },
  });

  // UBC1 — opens on the tab that answers the stack's state: Containers when healthy, Triggers when parked.
  test('UBC1: a healthy stack opens on Containers, a parked one on Triggers', async ({ page, skipper }) => {
    await openStacks(page, skipper);

    await rosterRow(page, 'api').click();
    await expect(panel(page, 'api')).toHaveAttribute('data-tab', 'containers');
    await expect(tab(page, 'api', 'containers')).toHaveAttribute('aria-selected', 'true');
    await expect(panel(page, 'api').locator('[data-testid="health-panel"]')).toBeVisible();

    await rosterRow(page, 'wip').click();
    await expect(panel(page, 'wip')).toHaveAttribute('data-tab', 'triggers');
    await expect(panel(page, 'wip').locator('[data-testid="watched-panel"]')).toBeVisible();
    await expect(verdict(panel(page, 'wip'))).toHaveAttribute('data-state', 'parked');
  });

  // UBC3 — head actions keep one order; an action that does not apply is absent, never a ghost.
  test('UBC3: the head actions keep their order, absent when they do not apply', async ({ page, skipper }) => {
    await openStacks(page, skipper);

    await rosterRow(page, 'web').click();
    // The app link needs a detection poll; reading earlier compares a half-built head.
    await expect(panel(page, 'web').locator('[data-testid="app-link-btn"]')).toBeVisible();
    expect(await headActions(page, 'web')).toEqual([
      'app-link-btn',
      'clog-btn',
      'hooks-badge',
      'jump-btn',
      'detail-close',
    ]);
    await expect(panel(page, 'web').locator('[data-testid="hooks-badge"]')).toContainText('1+1');

    await rosterRow(page, 'api').click();
    await expect(panel(page, 'api')).toBeVisible();
    expect(await headActions(page, 'api')).toEqual(['clog-btn', 'jump-btn', 'detail-close']);
  });

  // UBC4 — Logs opens the live log panel; Hooks replaces the tab and hands it back; choosing a tab leaves the pane.
  test('UBC4: Logs opens the log panel; Hooks toggles the hooks pane', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await expect(p).toHaveAttribute('data-tab', 'containers');

    await p.locator('.dp-actions [data-testid="clog-btn"]').click();
    await expect(page.locator('[data-testid="clog-panel"]')).toBeVisible();
    await expect(page.locator('[data-testid="clog-panel"]')).toContainText('web');

    const hooks = p.locator('[data-testid="hooks-badge"]');
    await hooks.click();
    await expect(p).toHaveAttribute('data-tab', 'hooks');
    await expect(p.locator('[data-testid="hooks-badge"]')).toHaveAttribute('aria-pressed', 'true');
    await expect(p.locator('[data-testid="hooks-panel"]')).toContainText('starting backup');
    await expect(p.locator('[data-testid="detail-tab"][aria-selected="true"]')).toHaveCount(0);

    await p.locator('[data-testid="hooks-badge"]').click();
    await expect(p).toHaveAttribute('data-tab', 'containers');
    await expect(p.locator('[data-testid="hooks-badge"]')).toHaveAttribute('aria-pressed', 'false');

    await p.locator('[data-testid="hooks-badge"]').click();
    await expect(p).toHaveAttribute('data-tab', 'hooks');
    await tab(page, 'web', 'triggers').click();
    await expect(p).toHaveAttribute('data-tab', 'triggers');
    await expect(p.locator('[data-testid="hooks-panel"]')).toHaveCount(0);
  });

  // UBC5 — the tabs switch the one pane; the verdict says fine and the facts carry four labels.
  test('UBC5: the tabs switch the pane; verdict and facts read the stack', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'api').click();
    const p = panel(page, 'api');

    await expect(verdict(p)).toHaveAttribute('data-tone', 'ok');
    await expect(verdict(p)).toContainText('Healthy. It runs what Git asks for.');
    await expect(p.locator('[data-testid="detail-facts"] .eyebrow')).toHaveText([
      'Git and running',
      'Health',
      'Last deploy',
    ]);
    await expect(p.locator('[data-testid="detail-facts"]')).toContainText('1 of 1 healthy');

    await tab(page, 'api', 'history').click();
    await expect(p).toHaveAttribute('data-tab', 'history');
    await expect(tab(page, 'api', 'history')).toHaveAttribute('aria-selected', 'true');
    await expect(p.locator('[data-testid="audit-panel"]')).toBeVisible();
    await expect(p.locator('[data-testid="health-panel"]')).toHaveCount(0);

    await tab(page, 'api', 'triggers').click();
    await expect(p.locator('[data-testid="watched-panel"]')).toBeVisible();
    await expect(p.locator('[data-testid="audit-panel"]')).toHaveCount(0);
  });

  // UBC6 — close releases the row; another row's click replaces the open panel.
  test('UBC6: the close button closes; one panel at a time', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'api').click();
    await expect(rosterRow(page, 'api')).toHaveClass(/audit-open/);

    await rosterRow(page, 'web').click();
    await expect(page.locator('[data-testid="detail-panel"]')).toHaveCount(1);
    await expect(panel(page, 'web')).toBeVisible();

    await panel(page, 'web').locator('[data-testid="detail-close"]').click();
    await expect(page.locator('[data-testid="detail-panel"]')).toHaveCount(0);
    await expect(rosterRow(page, 'web')).not.toHaveClass(/audit-open/);
  });

  // UBC9 — tab strip follows ARIA tabs: arrows/Home/End move selection and focus, only the selected tab is a Tab stop.
  test('UBC9: the arrow keys switch tabs and the pane names its tab', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'api').click();
    const p = panel(page, 'api');
    const pane = p.locator('[role="tabpanel"]');
    await expect(tab(page, 'api', 'containers')).toHaveAttribute('aria-selected', 'true');
    await expect(tab(page, 'api', 'containers')).toHaveAttribute('aria-controls', 'stack-detail-pane');
    await expect(pane).toHaveAttribute('id', 'stack-detail-pane');
    await expect(pane).toHaveAttribute('aria-labelledby', 'stack-detail-tab-containers');
    await expect(tab(page, 'api', 'history')).toHaveAttribute('tabindex', '-1');

    await tab(page, 'api', 'containers').focus();
    await page.keyboard.press('ArrowRight');
    await expect(tab(page, 'api', 'history')).toBeFocused();
    await expect(tab(page, 'api', 'history')).toHaveAttribute('aria-selected', 'true');
    await expect(tab(page, 'api', 'history')).toHaveAttribute('tabindex', '0');
    await expect(pane).toHaveAttribute('aria-labelledby', 'stack-detail-tab-history');
    await expect(p.locator('[data-testid="audit-panel"]')).toBeVisible();

    await page.keyboard.press('End');
    await expect(tab(page, 'api', 'triggers')).toBeFocused();
    await expect(p.locator('[data-testid="watched-panel"]')).toBeVisible();
    await page.keyboard.press('ArrowRight'); // wraps to the first tab
    await expect(tab(page, 'api', 'containers')).toBeFocused();
    await page.keyboard.press('ArrowLeft'); // and back to the last
    await expect(tab(page, 'api', 'triggers')).toBeFocused();
    await page.keyboard.press('Home');
    await expect(tab(page, 'api', 'containers')).toBeFocused();
    await expect(p.locator('[data-testid="health-panel"]')).toBeVisible();
  });

  // UBC10 — the Hooks pane selects no tab: it takes its own name and the first tab stays the Tab stop.
  test('UBC10: the Hooks pane is named and the strip stays reachable', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await p.locator('[data-testid="hooks-badge"]').click();
    await expect(p).toHaveAttribute('data-tab', 'hooks');
    await expect(p.locator('[role="tabpanel"]')).toHaveAttribute('aria-label', 'Hooks');
    await expect(p.locator('[data-testid="detail-tab"][tabindex="0"]')).toHaveCount(1);
    await expect(p.locator('[data-testid="detail-tab"]').first()).toHaveAttribute('tabindex', '0');
  });

  // UBC11 — Space on the stack name opens, Escape closes; the close button returns focus to the toggle.
  test('UBC11: a row opens by keyboard and Escape closes it', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    const toggle = rosterRow(page, 'api').locator('.row-toggle');
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');

    await toggle.focus();
    await page.keyboard.press(' ');
    await expect(panel(page, 'api')).toBeVisible();
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');

    await tab(page, 'api', 'containers').focus();
    await page.keyboard.press('Escape');
    await expect(panel(page, 'api')).toHaveCount(0);
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await expect(toggle).toBeFocused();

    await page.keyboard.press('Enter');
    await panel(page, 'api').locator('[data-testid="detail-close"]').focus();
    await page.keyboard.press('Enter');
    await expect(panel(page, 'api')).toHaveCount(0);
    await expect(toggle).toBeFocused();
  });
});

// UBC12, UBC13 — the URL hash follows the open Stacks detail, and loading it opens what it names.
test.describe('Maske BC: the deep link', () => {
  test.use({
    startOptions: {
      stacks: ['api', 'wip'],
      discovery: { repoConfig: 'stacks:\n  wip:\n    disabled: true\n', disabled: ['wip'] },
      healthPoll: 1,
      initialHealth: { api: HEALTHY },
    },
  });

  test('UBC12: the hash follows the open detail and its tab', async ({ page, skipper }) => {
    const root = `${skipper.baseURL}/`;
    await openStacks(page, skipper);
    await rosterRow(page, 'api').click();
    await expect(panel(page, 'api')).toHaveAttribute('data-tab', 'containers');
    await expect(page).toHaveURL(`${root}#stacks/api`);

    await tab(page, 'api', 'history').click();
    await expect(page).toHaveURL(`${root}#stacks/api?tab=history`);

    // Another view clears it; coming back restores the kept selection.
    await page.locator('[data-testid="view-toggle"] button[data-view="deploys"]').click();
    await expect(page).toHaveURL(root);
    await stacksBtn(page).click();
    await expect(panel(page, 'api')).toHaveAttribute('data-tab', 'history');
    await expect(page).toHaveURL(`${root}#stacks/api?tab=history`);

    await panel(page, 'api').locator('[data-testid="detail-close"]').click();
    await expect(page.locator('[data-testid="detail-panel"]')).toHaveCount(0);
    await expect(page).toHaveURL(root);
  });

  test('UBC13: loading a link opens the stack it names', async ({ page, skipper }) => {
    const root = `${skipper.baseURL}/`;
    await page.goto(`${root}#stacks/api?tab=history`);
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
    await expect(panel(page, 'api')).toHaveAttribute('data-tab', 'history');
    await expect(tab(page, 'api', 'history')).toHaveAttribute('aria-selected', 'true');

    // An edited hash opens the new stack; an unknown tab falls back to the default and leaves the hash.
    await page.evaluate(() => (location.hash = '#stacks/wip?tab=nope'));
    await expect(panel(page, 'wip')).toHaveAttribute('data-tab', 'triggers');
    await expect(page).toHaveURL(`${root}#stacks/wip`);
  });
});

// UBC2 — a held change opens on History with the retry beside the verdict (STUB_DOCKER_FAIL_NTH_UP=2: up#2 fails, up#3 rollback ok).
test.describe('Maske BC: a held stack', () => {
  test.use({ startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '2' } } });

  test('UBC2: a held stack opens on History with its retry', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    const rolledBack = page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="rolled_back"]');
    await expect(page.locator('[data-testid="deploy-row"][data-stack="web"]')).toHaveCount(1); // startup settled
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(rolledBack).toHaveCount(1);
    await stacksBtn(page).click();
    // The hold is published with the run's roster snapshot, after the event.
    await expect(rosterRow(page, 'web').locator('[data-testid="held-chip"]')).toBeVisible();

    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await expect(p).toHaveAttribute('data-tab', 'history');
    await expect(p.locator('[data-testid="audit-panel"]')).toBeVisible();
    await expect(verdict(p)).toHaveAttribute('data-state', 'rolled back');
    await expect(verdict(p)).toHaveAttribute('data-tone', 'warn');
    await expect(verdict(p).locator('[data-testid="retry-btn"]')).toHaveText('Retry once…');
  });
});

// UBC7 — on a phone the panel narrows: glyph-only head, facts in two columns.
test.describe('Maske BC: the detail panel on a phone', () => {
  test.use({
    viewport: { width: 448, height: 900 }, // Pixel 9 Pro, portrait
    startOptions: { stacks: ['api'], healthPoll: 1, initialHealth: { api: HEALTHY } },
  });

  test('UBC7: the facts sit under Git and running and the actions drop their labels', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'api').click();
    const p = panel(page, 'api');
    await expect(p.locator('[data-testid="detail-facts"]')).toBeVisible();

    const facts = await p.locator('.dp-fact').evaluateAll((els) =>
      els.map((e) => {
        const b = e.getBoundingClientRect();
        return { x: Math.round(b.x), y: Math.round(b.y), right: Math.round(b.right) };
      }),
    );
    expect(facts).toHaveLength(3);
    // Git and running spans the row; Health and Last deploy share the next one.
    expect(facts[2].y).toBe(facts[1].y);
    expect(facts[1].y).toBeGreaterThan(facts[0].y);
    expect(facts[1].x).toBe(facts[0].x);
    expect(facts[2].right).toBe(facts[0].right);

    await expect(p.locator('.dp-actions .btn-lbl').first()).toBeHidden();
    const vw = page.viewportSize()!.width;
    const rights = await p
      .locator('.dp-actions [data-testid]')
      .evaluateAll((els) => els.map((e) => e.getBoundingClientRect().right));
    expect(rights.length).toBeGreaterThan(1);
    for (const r of rights) expect(r).toBeLessThanOrEqual(vw);
    expect(Math.max(...facts.map((f) => f.right))).toBeLessThanOrEqual(vw);
  });
  // UBC15 — Chromium reports no insets, so the test sets the tokens an installed app gets from env().
  test('UBC15: header and sheet keep clear of the safe areas', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await expect(page.locator('meta[name="viewport"]')).toHaveAttribute('content', /viewport-fit=cover/);
    await page.evaluate(() => {
      document.documentElement.style.setProperty('--safe-top', '59px');
      document.documentElement.style.setProperty('--safe-bottom', '34px');
    });
    const top = (sel: string) => page.locator(sel).evaluate((e) => e.getBoundingClientRect().top);
    expect(await top('[data-testid="view-toggle"]')).toBeGreaterThanOrEqual(59);

    await rosterRow(page, 'api').click();
    await expect(panel(page, 'api')).toBeVisible();
    expect(await top('[data-testid="detail-panel"] .dp-title')).toBeGreaterThanOrEqual(59);
    const sheet = page.locator('[data-testid="detail-side"][data-detail-view="stacks"]');
    expect(await sheet.evaluate((e) => getComputedStyle(e).paddingBottom)).toBe('34px');

    // No sideways scrolling on a phone or tablet, with the detail open and on each view.
    const sideways = () =>
      page.evaluate(() => {
        const root = document.documentElement;
        const past = [...document.querySelectorAll<HTMLElement>('header *, main *')].filter(
          (el) => el.getClientRects().length > 0 && el.getBoundingClientRect().right > root.clientWidth + 0.5,
        );
        return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
      });
    for (const size of [{ width: 360, height: 800 }, { width: 390, height: 844 }, { width: 1194, height: 834 }]) {
      await page.setViewportSize(size);
      expect(await sideways(), `detail at ${size.width}`).toEqual({ page: 0, past: [] });
    }
    await page.locator('[data-testid="detail-close"]').click();
    for (const view of ['stacks', 'deploys', 'logs']) {
      await page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`).click();
      for (const size of [{ width: 360, height: 800 }, { width: 390, height: 844 }, { width: 1194, height: 834 }]) {
        await page.setViewportSize(size);
        expect(await sideways(), `${view} at ${size.width}`).toEqual({ page: 0, past: [] });
      }
    }
  });
});

// UBC16 — a notched phone in landscape, then a desktop width for the side column.
test.describe('Maske BC: the safe areas in landscape', () => {
  test.use({
    viewport: { width: 844, height: 390 },
    startOptions: { stacks: ['api'], healthPoll: 1, initialHealth: { api: HEALTHY } },
  });

  test('UBC16: every surface keeps clear of the left, right, top and bottom insets', async ({ page, skipper }) => {
    expect(await skipper.postAutosync('', false)).toBe(200); // the pause banner fills the notice place
    await openStacks(page, skipper);
    await page.evaluate(() => {
      const root = document.documentElement.style;
      root.setProperty('--safe-top', '59px');
      root.setProperty('--safe-right', '47px');
      root.setProperty('--safe-bottom', '34px');
      root.setProperty('--safe-left', '47px');
    });
    const box = (sel: string) =>
      page.locator(sel).evaluate((e) => {
        const b = e.getBoundingClientRect();
        return { left: b.left, right: b.right };
      });
    const style = (sel: string, props: string[]) =>
      page.locator(sel).evaluate((e, names) => names.map((n) => getComputedStyle(e).getPropertyValue(n)), props);
    const sides = ['padding-right', 'padding-bottom', 'padding-left'];

    expect((await box('header > :first-child')).left).toBeGreaterThanOrEqual(47);
    expect((await box('header .status-area')).right).toBeLessThanOrEqual(844 - 47);
    expect((await box('[data-testid="pause-banner"] .notice-ico')).left).toBeGreaterThanOrEqual(47);
    expect((await box('[data-testid="pause-banner-resume"]')).right).toBeLessThanOrEqual(844 - 47);
    expect(await style('main', sides)).toEqual(['47px', '194px', '47px']); // 34px inset + the 60px tab bar + 100px status lines

    await openAutosync(page);
    const drawer = '[data-testid="autosync-drawer"]';
    await expect(page.locator(drawer)).toHaveAttribute('data-settled', 'true');
    expect((await box(drawer)).right).toBeLessThanOrEqual(844 - 47);
    expect(await style(drawer, ['top'])).toEqual(['115px']);
    await page.keyboard.press('Escape');

    await page.locator('[data-testid="view-toggle"] button[data-view="logs"]').click();
    expect(await style('main', sides)).toEqual(['47px', '194px', '47px']); // 34px inset + the 60px tab bar + 100px status lines
    await page.locator('[data-testid="log-fs"]').click();
    await expect(page.locator('#log-view')).toHaveClass(/clog-fullscreen/);
    expect(await style('#log-view', ['padding-top', ...sides])).toEqual(['59px', '47px', '34px', '47px']);
    await page.keyboard.press('Escape');

    await page.setViewportSize({ width: 1280, height: 900 });
    await stacksBtn(page).click();
    await rosterRow(page, 'api').click();
    await expect(panel(page, 'api')).toBeVisible();
    const column = '[data-testid="detail-side"][data-detail-view="stacks"]';
    expect(await style(column, ['position', 'top', 'max-height'])).toEqual(['sticky', '127px', '727px']);
    expect((await box(column)).right).toBeLessThanOrEqual(1280 - 47);
  });
});

// UBC8 — a peer's panel is read-only: held verdict shown, no retry (acts on another host), no jump (targets local rows).
test.describe('Maske BC: a peer stack', () => {
  const PEER_SHA = 'c'.repeat(40);
  test.use({
    startOptions: {
      stacks: ['api'],
      hostName: 'host-a',
      peers: [
        {
          name: 'host-b',
          snapshot: {
            stacks: {
              disabled: [],
              roster: [
                {
                  name: 'cache',
                  disabled: false,
                  last_status: 'rolled_back',
                  last_at: new Date().toISOString(),
                  last_commit: PEER_SHA,
                  held: { status: 'rolled_back', since: new Date().toISOString(), commit: PEER_SHA },
                },
              ],
            },
          },
        },
      ],
    },
  });

  test('UBC8: a peer panel shows the hold without retry or jump', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await page.locator('[data-testid="roster-row"][data-host="host-b"][data-stack="cache"]').click();

    const p = page.locator('[data-testid="detail-panel"].peer-panel[data-host="host-b"][data-stack="cache"]');
    await expect(verdict(p)).toHaveAttribute('data-state', 'rolled back');
    await expect(p.locator('[data-testid="retry-btn"]')).toHaveCount(0);
    await expect(p.locator('[data-testid="jump-btn"]')).toHaveCount(0);
    await expect(p.locator('[data-testid="detail-close"]')).toBeVisible();
    await expect(page).toHaveURL(`${skipper.baseURL}/#stacks/host-b/cache`);
  });

  // UBC14 — a peer's link waits for the peer poll that brings its row.
  test('UBC14: a peer link opens once the peer row arrives', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/#stacks/host-b/cache`);
    const p = page.locator('[data-testid="detail-panel"].peer-panel[data-host="host-b"][data-stack="cache"]');
    await expect(verdict(p)).toHaveAttribute('data-state', 'rolled back');
    await expect(page).toHaveURL(`${skipper.baseURL}/#stacks/host-b/cache`);
  });
});

test.describe('Maske BC: the verdict and the facts', () => {
  const UNHEALTHY = [{ Service: 'app', Image: 'nginx:1.27', State: 'running', Health: 'unhealthy' }];

  test.describe('healthy', () => {
    test.use({ startOptions: { stacks: ['api'], healthPoll: 1, initialHealth: { api: HEALTHY } } });

    test('UBC17: a healthy stack says Healthy. It runs what Git asks for.', async ({ page, skipper }) => {
      await openStacks(page, skipper);
      await rosterRow(page, 'api').click();
      const p = panel(page, 'api');
      await expect(verdict(p)).toContainText('Healthy. It runs what Git asks for.');
      await expect(headings(p)).toHaveCount(0);
      await expect(verdict(p).locator('.btn')).toHaveCount(0);
    });
  });

  test.describe('unhealthy', () => {
    test.use({ startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: UNHEALTHY } } });

    test('UBC18: an unhealthy stack shows the three headings and Open the logs opens its log', async ({ page, skipper }) => {
      await openStacks(page, skipper);
      await rosterRow(page, 'web').click();
      const p = panel(page, 'web');
      await expect(verdict(p)).toHaveAttribute('data-state', 'not healthy');
      await expect(headings(p)).toHaveText(['What happened', 'What it costs', 'What to do']);
      await expect(verdict(p).locator('.btn')).toHaveCount(1);
      await verdict(p).getByRole('button', { name: 'Open the logs' }).click();
      await expect(page.locator('[data-testid="clog-panel"]')).toContainText('web');
      await expectNoSidewaysScroll(page);
    });

    test('UBC26: Open the logs keeps a log open that the head already opened', async ({ page, skipper }) => {
      await openStacks(page, skipper);
      await rosterRow(page, 'web').click();
      const p = panel(page, 'web');
      const head = p.locator('.dp-actions [data-testid="clog-btn"]');
      await head.click();
      await expect(head).toHaveClass(/\bon\b/);
      await verdict(p).getByRole('button', { name: 'Open the logs' }).click();
      await expect(head).toHaveClass(/\bon\b/);
      await expect(page.locator('[data-testid="clog-panel"]')).toHaveCount(1);
    });

    test('UBC27: the focus stays on the verdict’s button when the panel is rebuilt', async ({ page, skipper }) => {
      await openStacks(page, skipper);
      await rosterRow(page, 'web').click();
      const p = panel(page, 'web');
      const button = verdict(p).locator('[data-testid="verdict-logs"]');
      await button.focus();
      skipper.setStackHealth('web', [{ ...UNHEALTHY[0], State: 'restarting' }]);
      await expect(verdict(p)).toContainText('keeps restarting');
      await expect(button).toBeFocused();
    });
  });

  test.describe('held', () => {
    test.use({ startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '2' } } });

    test('UBC19: a held stack offers Retry once… and Git and running says waiting', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      const rows = page.locator('[data-testid="deploy-row"][data-stack="web"]');
      await expect(rows).toHaveCount(1); // startup settled
      skipper.setStackImage('web', '1.26');
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
      await expect(page.locator('[data-testid="deploy-row"][data-status="rolled_back"]')).toHaveCount(1);
      await stacksBtn(page).click();
      await expect(rosterRow(page, 'web').locator('[data-testid="held-chip"]')).toBeVisible();
      await rosterRow(page, 'web').click();
      const p = panel(page, 'web');
      await expect(verdict(p).locator('.btn')).toHaveText('Retry once…');
      await expect(p.locator('[data-testid="git-running-word"]')).toHaveText('waiting');
      await expectNoSidewaysScroll(page);
    });
  });

  test.describe('the facts', () => {
    test.use({
      viewport: { width: 390, height: 844 },
      startOptions: { stacks: ['api'], healthPoll: 1, initialHealth: { api: HEALTHY } },
    });

    test('UBC20: the facts are three and Git and running spans the row at 390 px', async ({ page, skipper }) => {
      await openStacks(page, skipper);
      await rosterRow(page, 'api').click();
      const p = panel(page, 'api');
      await expect(p.locator('.dp-fact')).toHaveCount(3);
      const git = (await gitRunning(p).boundingBox())!;
      const grid = (await p.locator('[data-testid="detail-facts"]').boundingBox())!;
      expect(git.width).toBeGreaterThan(grid.width - 4);
    });
  });

  test.describe('the box', () => {
    test.use({
      startOptions: {
        stacks: ['api', 'web'],
        stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '3' },
        healthPoll: 1,
        initialHealth: { api: HEALTHY, web: HEALTHY },
      },
    });

    test('UBC21: Git and running has the same box for a healthy, a held and a paused stack', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      await expect(page.locator('[data-testid="deploy-row"]')).toHaveCount(2); // startup settled
      await openStacks(page, skipper);
      await rosterRow(page, 'api').click();
      const api = panel(page, 'api');
      await expect(verdict(api)).toHaveAttribute('data-state', 'healthy');
      const size = async (p: Locator) => {
        const b = (await gitRunning(p).boundingBox())!;
        return { width: Math.round(b.width), height: Math.round(b.height) };
      };
      const healthy = await size(api);

      expect(await skipper.postAutosync('api', false)).toBe(200);
      await expect(verdict(api)).toHaveAttribute('data-state', 'paused');
      await expect(verdict(api).locator('.btn')).toHaveText('Resume');
      expect(await size(api)).toEqual(healthy);

      skipper.setStackImage('web', '1.26');
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
      await expect(rosterRow(page, 'web').locator('[data-testid="held-chip"]')).toBeVisible();
      await rosterRow(page, 'web').click();
      const web = panel(page, 'web');
      await expect(verdict(web)).toHaveAttribute('data-state', 'rolled back');
      expect(await size(web)).toEqual(healthy);
    });
  });

  // Health polling is off, so only the autosync and queue events can redraw the open panel.
  test.describe('a paused stack without a health poll', () => {
    test.use({ startOptions: { stacks: ['web'] } });

    const open = async (page: Page, skipper: { baseURL: string }) => {
      await page.goto(`${skipper.baseURL}/`);
      await expect(page.locator('[data-testid="deploy-row"]')).toHaveCount(1); // startup settled
      await stacksBtn(page).click();
      await rosterRow(page, 'web').click();
      await expect(verdict(panel(page, 'web'))).toHaveAttribute('data-state', 'deployed');
      return panel(page, 'web');
    };

    test('UBC22: Resume in the verdict resumes a paused stack with nothing waiting', async ({ page, skipper }) => {
      const p = await open(page, skipper);
      expect(await skipper.postAutosync('web', false)).toBe(200);
      await expect(verdict(p)).toHaveAttribute('data-state', 'paused');
      const resume = verdict(p).locator('[data-testid="verdict-resume"]');
      await expect(resume).toHaveText('Resume');
      await resume.click();
      await expect(verdict(p)).toHaveAttribute('data-state', 'deployed');
      await expect(page.locator('[data-testid="confirm-dialog"]')).toBeHidden();
    });

    test('UBC23: Resume… asks first when a change waits, then deploys it', async ({ page, skipper }) => {
      const p = await open(page, skipper);
      expect(await skipper.postAutosync('web', false)).toBe(200);
      skipper.setStackImage('web', '1.26');
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
      const resume = verdict(p).locator('[data-testid="verdict-resume"]');
      await expect(resume).toHaveText('Resume…');
      await resume.click();
      await expect(page.locator('[data-testid="confirm-dialog"]')).toBeVisible();
      await page.locator('[data-testid="confirm-ok"]').click();
      await expect(verdict(p)).toHaveAttribute('data-state', 'deployed');
    });
  });

  test.describe('a lost host', () => {
    test.use({
      startOptions: {
        stacks: ['api'],
        hostName: 'host-a',
        healthPoll: 1,
        initialHealth: { api: HEALTHY },
        peers: [
          {
            name: 'host-b',
            snapshot: { stacks: { disabled: [], roster: [{ name: 'cache', disabled: false }] } },
          },
        ],
      },
    });

    test('UBC24: a peer panel says since when its host has not been reachable', async ({ page, skipper }) => {
      await openStacks(page, skipper);
      await page.locator('[data-testid="roster-row"][data-host="host-b"][data-stack="cache"]').click();
      const p = page.locator('[data-testid="detail-panel"].peer-panel[data-stack="cache"]');
      await expect(verdict(p)).toBeVisible();
      await expect(p.locator('[data-testid="stack-lost"]')).toHaveCount(0);

      skipper.dropPeer('host-b');
      await expect(p.locator('[data-testid="stack-lost"]')).toHaveText(
        /host-b is not reachable\. This is what it reported last, at \d{2}:\d{2}\. It may have changed since\./,
      );
    });
  });

  // Of everything a held run sends, only the upcoming snapshot concerns the open api panel.
  test.describe('a run in front of the open stack', () => {
    test.use({ startOptions: { stacks: ['web', 'api'] } });

    test('UBC25: the open panel follows the upcoming list of a running deploy', async ({ page, skipper }) => {
      await page.goto(`${skipper.baseURL}/`);
      await expect(page.locator('[data-testid="deploy-row"]')).toHaveCount(2); // startup settled
      await stacksBtn(page).click();
      await rosterRow(page, 'api').click();
      const p = panel(page, 'api');
      await expect(verdict(p)).toHaveAttribute('data-state', 'deployed');

      skipper.hold();
      skipper.setStackImage('web', '1.26');
      skipper.setStackImage('api', '1.26');
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
      await expect(verdict(p)).toHaveAttribute('data-state', 'waiting');
      await expect(verdict(p)).toContainText('Next in the deploy that is running now.');
      skipper.release();
    });
  });
});
