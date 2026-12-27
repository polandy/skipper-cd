import { test, expect } from '../fixtures/test';
import type { Locator, Page } from '@playwright/test';
import { openAutosync } from '../fixtures/more';
import { coversViewport } from '../fixtures/stack-detail';

test.use({ seedParkedOpen: true });

// Maske BC: the Stacks detail panel (UBC1-UBC75). See docs/dev/e2e-tests.md §4.56 and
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

  // UBC1 — opens on the tab that answers the stack's state: Containers when healthy, Setup when parked.
  test('UBC1: a healthy stack opens on Containers, a parked one on Setup', async ({ page, skipper }) => {
    await openStacks(page, skipper);

    await rosterRow(page, 'api').click();
    await expect(panel(page, 'api')).toHaveAttribute('data-tab', 'containers');
    await expect(tab(page, 'api', 'containers')).toHaveAttribute('aria-selected', 'true');
    await expect(panel(page, 'api').locator('[data-testid="health-panel"]')).toBeVisible();

    await rosterRow(page, 'wip').click();
    await expect(panel(page, 'wip')).toHaveAttribute('data-tab', 'setup');
    await expect(panel(page, 'wip').locator('[data-testid="watched-panel"]')).toBeVisible();
    await expect(verdict(panel(page, 'wip'))).toHaveAttribute('data-state', 'parked');
  });

  // UBC3 — head actions keep one order; an action that does not apply is absent, never a ghost.
  test('UBC3: the head actions keep their order, absent when they do not apply', async ({ page, skipper }) => {
    await openStacks(page, skipper);

    await rosterRow(page, 'web').click();
    // The app link needs a detection poll; reading earlier compares a half-built head.
    await expect(panel(page, 'web').locator('[data-testid="detail-open-app"]')).toBeVisible();
    expect(await headActions(page, 'web')).toEqual(['detail-open-app', 'detail-pause', 'detail-close']);

    await rosterRow(page, 'api').click();
    await expect(panel(page, 'api')).toBeVisible();
    expect(await headActions(page, 'api')).toEqual(['detail-pause', 'detail-close']);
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

    await tab(page, 'api', 'setup').click();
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
    await expect(tab(page, 'api', 'setup')).toBeFocused();
    await expect(p.locator('[data-testid="watched-panel"]')).toBeVisible();
    await page.keyboard.press('ArrowRight'); // wraps to the first tab
    await expect(tab(page, 'api', 'containers')).toBeFocused();
    await page.keyboard.press('ArrowLeft'); // and back to the last
    await expect(tab(page, 'api', 'setup')).toBeFocused();
    await page.keyboard.press('Home');
    await expect(tab(page, 'api', 'containers')).toBeFocused();
    await expect(p.locator('[data-testid="health-panel"]')).toBeVisible();
  });

  // UBC72 — Enter and Space redraw the tab bar; the focus stays on the pressed tab.
  test('UBC72: Enter and Space on a detail tab keep the focus on it', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await openStacks(page, skipper);
    await rosterRow(page, 'api').click();
    // containers is already selected; the others are activated as a screen reader does it.
    for (const [id, key] of [['containers', 'Enter'], ['containers', ' '], ['history', 'Enter'], ['setup', ' ']]) {
      await tab(page, 'api', id).focus();
      await page.keyboard.press(key);
      await expect(tab(page, 'api', id)).toHaveAttribute('aria-selected', 'true');
      await expect(tab(page, 'api', id)).toBeFocused();
    }
    // On a phone the log covers the page, so the arrow keys leave the focus in it, not behind it.
    await tab(page, 'api', 'history').click();
    await tab(page, 'api', 'history').focus();
    await page.keyboard.press('ArrowRight');
    const closeLog = page.locator('.clog-fullscreen [data-clog="fs"]');
    await expect(closeLog).toBeFocused();
    await closeLog.click();
    await expectNoSidewaysScroll(page);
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
    await expect(panel(page, 'wip')).toHaveAttribute('data-tab', 'setup');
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

// UBC7 — on a phone the panel narrows: Git and running spans the row, the head keeps its words.
test.describe('Maske BC: the detail panel on a phone', () => {
  test.use({
    viewport: { width: 448, height: 900 }, // Pixel 9 Pro, portrait
    startOptions: { stacks: ['api'], healthPoll: 1, initialHealth: { api: HEALTHY }, appLinks: { api: ['api.e2e.test'] } },
  });

  test('UBC7: the facts sit under Git and running and the actions keep their words', async ({ page, skipper }) => {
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

    await expect(p.locator('[data-testid="detail-open-app"] .btn-lbl')).toBeVisible();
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
    // Found and measured in one page task: a refresh replaces the panel head, and a detached node reads 0.
    const top = (sel: string) => page.evaluate((s) => document.querySelector(s)!.getBoundingClientRect().top, sel);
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
    await page.locator('[data-testid="detail-back"]').click();
    await expect(page.locator('[data-testid="detail-panel"]')).toHaveCount(0);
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

// UBC39-UBC44, UBC46-UBC53, UBC55 — two placements (page with Back, column with Close), the head's actions and the history.
test.describe('Maske BC: the page and its head', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api'],
      discovery: { repoConfig: HOOKS_CONFIG.slice(0, HOOKS_CONFIG.indexOf('  wip:')) },
      healthPoll: 1,
      appLinks: { web: ['web.e2e.test', 'admin-console-of-web.internal.e2e.test'] },
      initialHealth: { web: HEALTHY, api: HEALTHY },
    },
  });

  const home = (skipper: { baseURL: string }) => `${skipper.baseURL}/`;

  test('UBC55: at 1000 px a stack opens as a full page with Back', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 1000, height: 700 });
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await expect(p).toBeFocused();
    expect(await coversViewport(page, 'web')).toBe(true);
    // The covered list is not beside anything, so it keeps its table.
    await expect(page.locator('[data-testid="roster-list"]')).not.toHaveClass(/two-line/);
    await expect(p.locator('[data-testid="detail-close"]')).toBeHidden();
    const back = p.locator('[data-testid="detail-back"]');
    await expect(back).toHaveText('Back');
    // A live refresh replaces the head, so the button is found and used in one task.
    const backSelector = '[data-testid="detail-panel"][data-stack="web"] [data-testid="detail-back"]';
    const height = await page.evaluate((s) => document.querySelector(s)!.getBoundingClientRect().height, backSelector);
    expect(height).toBeGreaterThanOrEqual(44);

    await back.click();
    await expect(panel(page, 'web')).toHaveCount(0);
    await expect(rosterRow(page, 'web').locator('.row-toggle')).toBeFocused();
    await expect(page).toHaveURL(home(skipper));

    // Two presses in one task take one history entry, never the app with it.
    await rosterRow(page, 'web').click();
    await expect(back).toBeVisible();
    await page.evaluate((s) => {
      const b = document.querySelector<HTMLButtonElement>(s)!;
      b.click();
      b.click();
    }, backSelector);
    await expect(panel(page, 'web')).toHaveCount(0);
    await expect(page).toHaveURL(home(skipper));
  });

  test('UBC71: a live refresh leaves the focus on the page itself', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 1000, height: 700 });
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await expect(p).toBeFocused();

    expect(await skipper.postAutosync('web', false)).toBe(200);
    await expect(p.locator('[data-testid="detail-pause"]')).toHaveAccessibleName('Resume');
    await expect(p).toBeFocused();
  });

  test('UBC39: at 1440 px it opens beside the list with Close', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    const close = p.locator('[data-testid="detail-close"]');
    await expect(close).toHaveText('Close');
    await expect(page.locator('[data-testid="roster-list"]')).toHaveClass(/two-line/);
    await expect(p.locator('[data-testid="detail-back"]')).toBeHidden();
    expect((await p.boundingBox())!.x).toBeGreaterThan((await rosterRow(page, 'web').boundingBox())!.width);

    // A hash edited in place still swaps the open stack.
    await page.evaluate(() => {
      location.hash = '#stacks/api';
    });
    await expect(panel(page, 'api')).toBeVisible();
    await expect(page).toHaveURL(`${home(skipper)}#stacks/api`);

    await panel(page, 'api').locator('[data-testid="detail-close"]').click();
    await expect(panel(page, 'api')).toHaveCount(0);
  });

  test('UBC40: Pause in the head pauses the stack and offers Undo', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const button = panel(page, 'web').locator('[data-testid="detail-pause"]');
    await expect(button).toHaveAccessibleName('Pause');
    await expect(panel(page, 'web').locator('[data-testid="detail-open-app"]')).toBeVisible(); // its arrival replaces the head's nodes
    const width = (await button.boundingBox())!.width;

    await button.click();
    await expect(page.locator('[data-testid="toast-text"]')).toHaveText('web is paused. Pushes for it wait.');
    await expect(button).toHaveAccessibleName('Resume');
    await expect(button).toBeFocused();
    expect((await button.boundingBox())!.width).toBe(width);

    await page.locator('[data-testid="toast-action"]').click();
    await expect(page.locator('[data-testid="toast-text"]')).toHaveText('web deploys by itself again.');
    await expect(button).toHaveAccessibleName('Pause');
  });

  for (const [id, width, redraw] of [
    ['UBC52', 1440, 'links'],
    ['UBC53', 390, 'roster'],
  ] as const) {
    test(`${id}: a redraw by a late ${redraw} snapshot keeps the focus on Pause`, async ({ page, skipper }) => {
      await page.setViewportSize({ width, height: 844 });
      await openStacks(page, skipper);
      await rosterRow(page, 'web').click();
      const p = panel(page, 'web');
      await expect(p.locator('[data-testid="detail-open-app"]')).toBeVisible();
      const button = p.locator('[data-testid="detail-pause"]');
      await button.focus();

      // The snapshot is replayed by hand, so it lands after the focus for certain.
      await page.evaluate((kind) => {
        const { App } = window as unknown as {
          App: {
            state: { appLinksSnap: Record<string, string[]> };
            roster: { updateAppLinks(): void; renderRoster(): void };
          };
        };
        if (kind === 'roster') return App.roster.renderRoster();
        App.state.appLinksSnap = { web: App.state.appLinksSnap.web.slice(0, 1) };
        App.roster.updateAppLinks();
      }, redraw);
      await expect(button).toBeFocused();
    });
  }

  // UBC73 — a pause republishes the stacks snapshot unchanged; the list and the open panel stay.
  test('UBC73: an unchanged stacks snapshot rebuilds nothing', async ({ page, skipper }) => {
    await page.addInitScript(() => {
      const w = window as unknown as { stacksHandled: number };
      w.stacksHandled = 0;
      window.EventSource = class extends EventSource {
        addEventListener(type: string, fn: (e: Event) => void) {
          const counted = (e: Event) => {
            fn(e);
            w.stacksHandled++;
          };
          super.addEventListener(type, type === 'stacks' ? counted : fn);
        }
      };
    });
    const handled = () => page.evaluate(() => (window as unknown as { stacksHandled: number }).stacksHandled);
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const button = panel(page, 'web').locator('[data-testid="detail-pause"]');
    await expect(button).toHaveAccessibleName('Pause');
    const nodes = [await panel(page, 'web').elementHandle(), await rosterRow(page, 'web').elementHandle()];
    const before = await handled();

    await button.click();
    await expect(button).toHaveAccessibleName('Resume');
    await expect.poll(handled).toBeGreaterThan(before);
    for (const node of nodes) expect(await node.evaluate((el) => el.isConnected)).toBe(true);
  });

  // UBC74 — the head redraw is the whole answer to new app links; the next refresh has nothing to do.
  test('UBC74: a refresh after a links redraw leaves the panel alone', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await expect(p.locator('[data-testid="detail-open-app"]')).toBeVisible();

    const kept = await page.evaluate(() => {
      const { App } = window as unknown as {
        App: {
          state: { appLinksSnap: Record<string, string[]> };
          roster: { updateAppLinks(): void };
          detail: { refresh(stack: string): void };
        };
      };
      // The order on a fresh load: the panel records no link, then the link arrives.
      const links = App.state.appLinksSnap;
      App.state.appLinksSnap = {};
      App.roster.updateAppLinks();
      App.detail.refresh('web');
      App.state.appLinksSnap = links;
      App.roster.updateAppLinks();
      const button = document.querySelector('[data-testid="detail-pause"]')!;
      App.detail.refresh('web');
      return button.isConnected;
    });
    await expect(p.locator('[data-testid="detail-open-app"]')).toBeVisible();
    expect(kept).toBe(true);
  });

  // UBC75 — pause and resume republish the stacks snapshot unchanged; the row still changes its group.
  test('UBC75: Pause and Resume move the row to its group under the open panel', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const button = panel(page, 'web').locator('[data-testid="detail-pause"]');
    await expect(button).toHaveAccessibleName('Pause');
    const groupOfRow = () =>
      rosterRow(page, 'web').evaluate((row) => {
        let el = row.previousElementSibling;
        while (el && !el.matches('[data-testid="roster-group-head"]')) el = el.previousElementSibling;
        return (el as HTMLElement | null)?.dataset.group;
      });
    await expect.poll(groupOfRow).toBe('healthy');
    const open = await panel(page, 'web').elementHandle();

    await button.click();
    await expect.poll(groupOfRow).toBe('wait');
    await expect(button).toHaveAccessibleName('Resume');
    await button.click();
    await expect.poll(groupOfRow).toBe('healthy');
    expect(await open.evaluate((el) => el.isConnected)).toBe(true);
  });

  test('UBC46: Resume in the head asks when a change waits', async ({ page, skipper }) => {
    expect(await skipper.postAutosync('web', false)).toBe(200);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await openStacks(page, skipper);
    await expect(page.locator('[data-testid="pending-pill"]')).toBeVisible();
    await rosterRow(page, 'web').click();
    const button = panel(page, 'web').locator('[data-testid="detail-pause"]');
    await expect(button).toHaveAccessibleName('Resume');
    // Without the queued row the button resumes at once instead of asking.
    // Until the page knows of the waiting change, the button resumes at once.
    await expect(page.locator('[data-testid="queue-item"][data-stack="web"]')).toHaveCount(1);

    await button.click();
    const dialog = page.locator('[data-testid="confirm-dialog"]');
    await expect(dialog).toContainText('Resume web?');
    await dialog.locator('[data-testid="confirm-cancel"]').click();
    await expect(dialog).toBeHidden();
    await expect(button).toBeFocused();
    await expect(button).toHaveAccessibleName('Resume');

    await button.click();
    await dialog.locator('[data-testid="confirm-ok"]').click();
    await expect(page.locator('[data-testid="toast-text"]')).toHaveText('web deploys by itself again.');
    await expect(button).toHaveAccessibleName('Pause');
  });

  // mark tags an element so a re-render that replaces it can be waited for.
  const mark = (target: Locator) => target.evaluate((e) => e.setAttribute('data-before', ''));

  test('UBC47: Show in Stacks leaves no history entry behind', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="deploy-row"][data-stack="web"] .row-toggle').first().click();
    await panel(page, 'web').locator('[data-testid="jump-btn"]').click();
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
    await expect(panel(page, 'web')).toHaveCount(1);
    await page.goBack();
    await expect(page.locator('[data-testid="detail-panel"]')).toHaveCount(0);
    await expect(rosterRow(page, 'web')).toBeVisible();
    await expect(page).toHaveURL(home(skipper));
  });

  test('UBC48: the page is modal and Tab stays in it', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const sheet = page.locator('[data-testid="detail-side"][data-detail-view="stacks"]');
    await expect(sheet).toHaveAttribute('role', 'dialog');
    await expect(sheet).toHaveAttribute('aria-modal', 'true');
    const inside = () => page.evaluate(() => !!document.activeElement?.closest('.detail-side'));
    await page.keyboard.press('Shift+Tab');
    expect(await inside()).toBe(true);
    await page.keyboard.press('Tab');
    expect(await inside()).toBe(true);

    await page.setViewportSize({ width: 1280, height: 800 });
    await expect(sheet).not.toHaveAttribute('aria-modal', 'true');
    await expect(sheet).not.toHaveAttribute('role', 'dialog');
  });

  test('UBC49: an open log stays through Pause, Resume and a queue change', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await tab(page, 'web', 'logs').click();
    const log = p.locator('[data-testid="clog-panel"]');
    await expect(log).toBeVisible();

    // A later health poll re-attaches a lost log, so record what each re-render itself leaves behind.
    // The side column outlives the panel a list rebuild replaces.
    await page.locator('[data-testid="detail-side"][data-detail-view="stacks"]').evaluate((el) => {
      const seen: boolean[] = [];
      Object.assign(window, { logAfterRender: seen });
      new MutationObserver(() => seen.push(!!el.querySelector('[data-testid="clog-panel"]'))).observe(el, {
        childList: true,
        subtree: true,
      });
    });
    const renders = () => page.evaluate(() => (window as unknown as { logAfterRender: boolean[] }).logAfterRender);

    // The write is answered here, so the server publishes nothing and only the POST response renders the panel.
    await page.route('**/api/autosync', async (route) => {
      const { enabled } = route.request().postDataJSON() as { enabled: boolean };
      const snap = await (await page.request.get(`${skipper.baseURL}/api/autosync`)).json();
      for (const s of snap.stacks) if (s.name === 'web') s.effective = enabled;
      await route.fulfill({ json: snap });
    });
    const button = p.locator('[data-testid="detail-pause"]');
    for (const word of ['Resume', 'Pause']) {
      const before = (await renders()).length;
      await button.click();
      await expect(button).toHaveAccessibleName(word);
      expect((await renders()).length).toBeGreaterThan(before);
      expect(await renders()).not.toContain(false);
    }
    await page.unroute('**/api/autosync');

    expect(await skipper.postAutosync('web', false)).toBe(200);
    await expect(button).toHaveAccessibleName('Resume');
    await mark(p.locator('.dp-head'));
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(page.locator('[data-testid="pending-pill"]')).toBeVisible();
    await expect(p.locator('.dp-head[data-before]')).toHaveCount(0);
    expect(await renders()).not.toContain(false);
    await expect(log).toBeVisible();
  });

  test('UBC50: Cancel returns to Resume after the head re-rendered', async ({ page, skipper }) => {
    expect(await skipper.postAutosync('web', false)).toBe(200);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await openStacks(page, skipper);
    await expect(page.locator('[data-testid="pending-pill"]')).toBeVisible();
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    const button = p.locator('[data-testid="detail-pause"]');
    await button.click();
    const dialog = page.locator('[data-testid="confirm-dialog"]');
    await expect(dialog).toBeVisible();

    await mark(p.locator('.dp-head'));
    skipper.setStackHealth('web', [{ Service: 'app', Image: 'nginx:1.27', State: 'running', Health: 'unhealthy' }]);
    await expect(p.locator('.dp-head[data-before]')).toHaveCount(0);
    await dialog.locator('[data-testid="confirm-cancel"]').click();
    await expect(button).toBeFocused();
  });

  test('UBC51: a list rebuild keeps the focus on the head action', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const button = panel(page, 'web').locator('[data-testid="detail-pause"]');
    await button.focus();

    // A deploy publishes a stacks snapshot, which rebuilds the rows and the panel with them.
    await mark(panel(page, 'web'));
    skipper.setStackImage('api', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(page.locator('[data-testid="detail-panel"][data-before]')).toHaveCount(0);
    await expect(button).toBeFocused();
  });

  test('UBC41: Open app lists several addresses', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    const open = p.locator('[data-testid="detail-open-app"]');
    await expect(open).toHaveText('Open app');
    await open.click();
    const list = p.locator('[data-testid="app-link-pop"]');
    await expect(list).toContainText('This stack answers under more than one address.');
    await expect(list.locator('a')).toHaveText(['admin-console-of-web.internal.e2e.test', 'web.e2e.test']);
    await expect(list.locator('a').last()).toHaveAttribute('href', 'https://web.e2e.test');
    await expect(list.locator('a').first()).toHaveAttribute('target', '_blank');
  });

  test('UBC42: browser Back closes the page', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    await expect(page).toHaveURL(`${home(skipper)}#stacks/web`);

    await page.goBack();
    await expect(panel(page, 'web')).toHaveCount(0);
    await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
    await expect(rosterRow(page, 'web')).toBeVisible();
    await expect(page).toHaveURL(home(skipper));

    await page.goForward();
    await expect(panel(page, 'web')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(panel(page, 'web')).toHaveCount(0);
    await expect(page).toHaveURL(home(skipper));
  });

  test('UBC43: Back after a deep link shows the list', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`${home(skipper)}#stacks/web`);
    await expect(panel(page, 'web')).toBeVisible();
    expect(await page.evaluate(() => history.state)).toBeNull();

    await panel(page, 'web').locator('[data-testid="detail-back"]').click();
    await expect(panel(page, 'web')).toHaveCount(0);
    await expect(rosterRow(page, 'web')).toBeVisible();
    await expect(page).toHaveURL(home(skipper));
  });

  test('UBC44: at 320 px the head fits and Back is reachable', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 320, height: 700 });
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await expect(p.locator('[data-testid="detail-open-app"]')).toBeVisible();
    // Pause and Resume share one cell, so neither widens the button for the other.
    const words = await p
      .locator('[data-testid="detail-pause"] [data-swap] > span')
      .evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)));
    expect(words).toHaveLength(2);
    expect(words[1]).toBe(words[0]);
    const boxes = await p
      .locator('[data-testid="detail-pause"] [data-swap] > span')
      .evaluateAll((els) => els.map((e) => e.getBoundingClientRect()).map((b) => b.x + b.width / 2));
    expect(Math.abs(boxes[1] - boxes[0])).toBeLessThan(1);
    await p.locator('[data-testid="detail-open-app"]').click();
    await expect(p.locator('[data-testid="app-link-pop"]')).toBeVisible();
    const fit = await page.evaluate(() => {
      const root = document.documentElement;
      const sheet = document.querySelector('.detail-side[data-detail-view="stacks"]')!;
      const past = [...sheet.querySelectorAll<HTMLElement>('.dp-head, .dp-head *')].filter((el) => {
        const b = el.getBoundingClientRect();
        return el.getClientRects().length > 0 && (b.right > root.clientWidth + 0.5 || b.left < -0.5);
      });
      return {
        page: root.scrollWidth - root.clientWidth,
        sheet: sheet.scrollWidth - sheet.clientWidth,
        past: past.map((el) => el.className),
      };
    });
    expect(fit).toEqual({ page: 0, sheet: 0, past: [] });

    await page.keyboard.press('Escape');
    await expect(p).toHaveCount(0);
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

  test('UBC45: a peer’s stack shows the notice and no Pause', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await page.locator('[data-testid="roster-row"][data-host="host-b"][data-stack="cache"]').click();
    const p = page.locator('[data-testid="detail-panel"].peer-panel[data-host="host-b"][data-stack="cache"]');
    await expect(p.locator('[data-testid="peer-notice"]')).toContainText(
      'Seen through host-a. Reading works from here; to retry or pause, open that host.',
    );
    const link = p.locator('[data-testid="peer-notice"] a');
    await expect(link).toHaveText('Open host-b');
    await expect(link).toHaveAttribute('href', /^http:\/\//);
    await expect(link).toHaveAttribute('target', '_blank');
    await expect(p.locator('[data-testid="detail-pause"]')).toHaveCount(0);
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
      await expect(p).toHaveAttribute('data-tab', 'logs');
      await expect(p.locator('[data-testid="clog-panel"]')).toContainText('web');
      await expectNoSidewaysScroll(page);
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

// UBC56-UBC67 — the four tabs, the Setup rows and the log embedded in the Logs tab.
const SETUP_CONFIG = `stacks:
  web:
    depends_on: [db]
    hooks:
      pre_deploy:
        - "echo starting backup"
`;
const TWO_SERVICES = [
  { Service: 'app', State: 'running', Health: 'healthy' },
  { Service: 'worker', State: 'running', Health: 'healthy' },
];

// Records every container-log stream the page opens, so a test can ask whether it was closed.
async function watchLogStreams(page: Page) {
  await page.addInitScript(() => {
    const opened: EventSource[] = [];
    (window as unknown as { logStreams: EventSource[] }).logStreams = opened;
    window.EventSource = class extends EventSource {
      constructor(url: string | URL, init?: EventSourceInit) {
        super(url, init);
        if (String(url).includes('/container-logs/')) opened.push(this);
      }
    };
  });
}
const logStreamStates = (page: Page) =>
  page.evaluate(() => (window as unknown as { logStreams: EventSource[] }).logStreams.map((s) => s.readyState));

const setupRow = (p: Locator, id: string) => p.locator(`[data-testid="setup-row"][data-row="${id}"]`);

test.describe('Maske BC: the Logs and Setup tabs', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'db'],
      discovery: { repoConfig: SETUP_CONFIG },
      selfHeal: true,
      healthPoll: 1,
      initialHealth: { web: TWO_SERVICES, db: [] },
    },
  });

  test('UBC66: four tabs in order', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    for (const stack of ['web', 'db']) {
      await rosterRow(page, stack).click();
      await expect(panel(page, stack).locator('[data-testid="detail-tab"]')).toHaveText([
        /^Containers/,
        'History',
        'Logs',
        'Setup',
      ]);
    }
  });

  test('UBC56: Setup states hooks, rollback and self-heal in words', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await tab(page, 'web', 'setup').click();
    await expect(setupRow(p, 'pre_deploy').locator('[data-testid="hooks-cmd"]')).toHaveText('$ echo starting backup');
    await expect(setupRow(p, 'post_deploy').locator('dd')).toHaveText('Nothing runs after a deploy.');
    await expect(setupRow(p, 'rollback').locator('dd')).toHaveText(
      'skipper puts the old version back and holds the change.',
    );
    await expect(setupRow(p, 'self_heal').locator('dd')).toHaveText(
      'On: skipper corrects the stack when it stays unhealthy.',
    );
    await expect(setupRow(p, 'rollout').locator('dd')).toHaveText('Off: containers are replaced in place.');
    await expect(setupRow(p, 'depends_on').locator('dd')).toHaveText('db');
    await expect(p).toContainText('All of this except the pause is set in Git, not here.');
  });

  test('UBC57: the Autosync switch in Setup pauses the stack', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await tab(page, 'web', 'setup').click();
    const sw = p.getByRole('switch', { name: 'Autosync for web' });
    await expect(sw).toHaveAttribute('aria-checked', 'true');
    await expect(setupRow(p, 'autosync')).toContainText('On: pushes deploy by themselves');

    await sw.click();
    await expect(sw).toHaveAttribute('aria-checked', 'false');
    await expect(setupRow(p, 'autosync')).toContainText('Paused: pushes wait');
    await expect(verdict(p)).toHaveAttribute('data-state', 'paused');

    await sw.click();
    await expect(sw).toHaveAttribute('aria-checked', 'true');
  });

  test('UBC67: Cancel returns to the Setup switch after a re-render', async ({ page, skipper }) => {
    expect(await skipper.postAutosync('web', false)).toBe(200);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await openStacks(page, skipper);
    await expect(page.locator('[data-testid="pending-pill"]')).toBeVisible();
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await tab(page, 'web', 'setup').click();
    const sw = p.getByRole('switch', { name: 'Autosync for web' });
    await sw.click();
    const dialog = page.locator('[data-testid="confirm-dialog"]');
    await expect(dialog).toBeVisible();

    await sw.evaluate((el) => el.setAttribute('data-before', ''));
    skipper.setStackHealth('web', [{ ...TWO_SERVICES[0], Health: 'unhealthy' }, TWO_SERVICES[1]]);
    await expect(p.locator('.sw[data-before]')).toHaveCount(0);
    await dialog.locator('[data-testid="confirm-cancel"]').click();
    await expect(sw).toBeFocused();
    await expect(sw).toHaveAttribute('aria-checked', 'false');
  });

  test('UBC58: the Logs tab shows the stack’s log and leaving it stops the stream', async ({ page, skipper }) => {
    await watchLogStreams(page);
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await tab(page, 'web', 'logs').click();
    await expect(p.locator('[data-testid="clog-panel"]')).toContainText('web · all services');
    await expect(p.locator('[data-testid="clog-body"]')).toContainText('listening on :8080');
    await expect(page).toHaveURL(`${skipper.baseURL}/#stacks/web?tab=logs`);

    await tab(page, 'web', 'history').click();
    await expect(page.locator('[data-testid="clog-panel"]')).toHaveCount(0);
    expect(await logStreamStates(page)).toEqual([2]); // EventSource.CLOSED

    await tab(page, 'web', 'logs').click();
    await expect(p.locator('[data-testid="clog-panel"]')).toHaveCount(1);
    await p.locator('[data-testid="detail-close"]').click();
    await expect(page.locator('[data-testid="clog-panel"]')).toHaveCount(0);
    expect(await logStreamStates(page)).toEqual([2, 2]);
  });

  test('UBC64: Escape leaves the embedded log open', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    await tab(page, 'web', 'logs').click();
    const log = panel(page, 'web').locator('[data-testid="clog-panel"]');
    await log.locator('[data-clog="wrap"]').focus();

    // The key handlers run before press() returns.
    await page.keyboard.press('Escape');

    await expect(log).toHaveCount(1);
  });

  test('UBC59: a container’s Logs button opens the Logs tab with that service selected', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await p.locator('[data-testid="health-service"]').filter({ hasText: 'worker' }).locator('[data-testid="clog-btn"]').click();
    await expect(p).toHaveAttribute('data-tab', 'logs');
    await expect(p.locator('[data-testid="clog-panel"] .clog-scope')).toHaveText('· web / worker');
    await expect(p.locator('.clog-chip[data-svc="worker"]')).toHaveClass(/\bactive\b/);
  });

  test('UBC60: an old link with ?tab=rollout opens Setup', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/#stacks/web?tab=rollout`);
    await expect(panel(page, 'web')).toHaveAttribute('data-tab', 'setup');
    await expect(setupRow(panel(page, 'web'), 'rollout')).toBeVisible();
  });

  test('UBC61: Setup fits at 320 px', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 320, height: 700 });
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    const tabs = p.locator('[data-testid="detail-tab"]');
    const boxes = () => tabs.evaluateAll((els) => els.map((e) => JSON.stringify(e.getBoundingClientRect())));
    const before = await boxes();
    await tab(page, 'web', 'setup').click();
    await expect(setupRow(p, 'triggers')).toBeVisible();
    expect(await boxes()).toEqual(before);
    const over = await page.evaluate(() => {
      const doc = document.documentElement;
      return {
        page: doc.scrollWidth - doc.clientWidth,
        past: [...document.querySelectorAll('[data-testid="detail-panel"] *')]
          .filter((el) => !el.closest('.visually-hidden') && el.getBoundingClientRect().right > doc.clientWidth + 0.5)
          .map((el) => el.className),
        clipped: [...document.querySelectorAll('.dp-tab')]
          .filter((el) => el.scrollWidth > el.clientWidth)
          .map((el) => el.textContent),
      };
    });
    expect(over).toEqual({ page: 0, past: [], clipped: [] });
    await expectNoSidewaysScroll(page);
  });

  test('UBC62: a stack without containers has no log to read', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'db').click();
    await tab(page, 'db', 'logs').click();
    await expect(panel(page, 'db').locator('[data-testid="logs-tab"]')).toHaveText('No container to read a log from.');
    await expect(page.locator('[data-testid="clog-panel"]')).toHaveCount(0);
  });

  test('UBC63: on a phone closing the log returns to Containers', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await tab(page, 'web', 'logs').click();
    const log = page.locator('[data-testid="clog-panel"]');
    await expect(log).toHaveClass(/clog-fullscreen/);
    await log.locator('[data-clog="fs"]').click();
    await expect(log).toHaveCount(0);
    await expect(p).toHaveAttribute('data-tab', 'containers');
    await expect(tab(page, 'web', 'containers')).toBeFocused();
  });
});

test.describe('Maske BC: the Logs tab before the first health poll', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  test('UBC65: the Logs tab does not claim there is no container', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    await tab(page, 'web', 'logs').click();
    await expect(panel(page, 'web').locator('[data-testid="logs-tab"]')).toHaveText('Container state not known.');
  });
});

test.describe('Maske BC: the difference view', () => {
  const DEVIATION = {
    since: '2026-12-24T09:30:00Z',
    items: [{ service: 'app', kind: 'image', deployed: 'nginx:1.27', running: 'nginx:1.25' }],
  };
  const PENDING = {
    kind: 'paused',
    commit: '4f2a9c1aaaa',
    since: '2026-12-24T09:30:00Z',
    image_changes: [{ service: 'app', old: 'nginx:1.27', new: 'nginx:1.28' }],
  };
  const RECORD = {
    ...PENDING,
    base: '9b1e0d3bbbb',
    file_changes: [
      { file: 'web/docker-compose.yml', kind: 'compose', services: ['app'] },
      { file: 'web/.env', kind: 'env', services: ['app'] },
    ],
    diffs: {
      'web/docker-compose.yml': '-    image: nginx:1.27\n+    image: nginx:1.28\n',
      'web/.env': '+API_KEY\n',
    },
  };

  const dialog = (page: Page) => page.locator('[data-testid="diff-dialog"]');
  const mockPending = (page: Page) =>
    page.route('**/api/v1/stacks/*/pending', (route) => route.fulfill({ json: RECORD }));

  async function openStack(page: Page, skipper: { baseURL: string }, stack: string) {
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="deploy-row"]').first()).toBeAttached(); // startup settled
    await stacksBtn(page).click();
    await rosterRow(page, stack).click();
    return panel(page, stack);
  }

  async function expectNothingPast(page: Page) {
    for (const size of [
      { width: 360, height: 800 },
      { width: 390, height: 844 },
      { width: 1194, height: 834 },
    ]) {
      await page.setViewportSize(size);
      const over = await page.evaluate(() => {
        const doc = document.documentElement;
        return {
          page: doc.scrollWidth - doc.clientWidth,
          // Diff lines scroll inside their own box.
          past: [...document.querySelectorAll('#diff-dialog, #diff-dialog *')]
            .filter((el) => !el.closest('.diff-content'))
            .filter((el) => el.getBoundingClientRect().right > doc.clientWidth + 0.5)
            .map((el) => el.className),
        };
      });
      expect(over, `${size.width}x${size.height}`).toEqual({ page: 0, past: [] });
    }
  }

  test.describe('a waiting change', () => {
    test.use({
      startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: HEALTHY } },
      rosterPatch: { web: { pending_change: PENDING } },
    });

    test('UBC54: browser Back takes the difference view with the page', async ({ page, skipper }) => {
      await page.setViewportSize({ width: 390, height: 844 });
      await mockPending(page);
      const p = await openStack(page, skipper, 'web');
      await p.locator('[data-testid="git-running-diff"]').click();
      await expect(dialog(page).locator('[data-testid="diff-git"]')).toBeVisible();

      await page.goBack();
      await expect(p).toHaveCount(0);
      await expect(dialog(page)).toBeHidden();
      await expect(rosterRow(page, 'web').locator('.row-toggle')).toBeFocused();
      await expect(page).toHaveURL(`${skipper.baseURL}/`);
    });

    test('UBC28: See the difference opens the view and its first words are Git is ahead.', async ({ page, skipper }) => {
      await mockPending(page);
      const p = await openStack(page, skipper, 'web');
      await p.locator('[data-testid="git-running-diff"]').click();
      const d = dialog(page);
      await expect(d.locator('h2')).toHaveText('web: Git and running');
      await expect(d.locator('[data-testid="diff-sentence"]')).toHaveText(
        'Git is ahead. This change is in Git but not applied yet. It deploys when you resume.',
      );
      await expect(d.locator('[data-testid="diff-git"] .eyebrow')).toHaveText('In Git, not running yet · 2 files');
      await expect(d.locator('[data-testid="diff-git"]')).toContainText(
        'Compared with 9b1e0d3, the version skipper deployed last.',
      );
      const envFile = d.locator('.diff-file-section', { hasText: '.env' });
      const header = envFile.locator('.diff-file-header');
      await expect(header).toHaveAttribute('aria-expanded', 'false');
      await header.press('Enter');
      await expect(header).toHaveAttribute('aria-expanded', 'true');
      await expect(envFile.locator('.diff-add')).toHaveText('+API_KEY');
      await expectNothingPast(page);
      await page.setViewportSize({ width: 690, height: 900 });
      expect((await d.boundingBox())!.width).toBe(690);
      await d.locator('[data-testid="diff-done"]').click();
      await expect(d).toBeHidden();
    });

    test('UBC34: a failed load offers Try again, and a change that is gone says so', async ({ page, skipper }) => {
      let status = 500;
      await page.route('**/api/v1/stacks/*/pending', (route) =>
        status === 200 ? route.fulfill({ json: RECORD }) : route.fulfill({ status, body: 'x' }),
      );
      const p = await openStack(page, skipper, 'web');
      const open = p.locator('[data-testid="git-running-diff"]');
      await open.click();
      const d = dialog(page);
      await expect(d.locator('[data-testid="load-error"]')).toContainText('Could not load what would change.');
      status = 200;
      await d.getByRole('button', { name: 'Try again' }).click();
      await expect(d.locator('[data-testid="diff-panel"]')).toBeVisible();
      await d.locator('[data-testid="diff-close"]').click();
      await expect(open).toBeFocused();
      status = 404;
      await open.click();
      await expect(d.locator('[data-testid="diff-state"]')).toHaveText('The change is no longer waiting.');
      await expect(d.locator('[data-testid="diff-sentence"]')).toHaveCount(0);
      await page.mouse.click(5, 5); // the backdrop
      await expect(d).toBeHidden();
    });
  });

  test('UBC37: a link with diff=1 opens no view when nothing differs', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/#stacks/web?diff=1`);
    await expect(panel(page, 'web')).toBeVisible();
    await expect(page).toHaveURL(`${skipper.baseURL}/#stacks/web`);
    await expect(dialog(page)).toBeHidden();
  });

  // Without a health poll the default tab is settled when the link opens.
  test.describe('a link to the view', () => {
    test.use({ startOptions: { stacks: ['web'] }, rosterPatch: { web: { pending_change: PENDING } } });

    test('UBC35: the link of an open view opens it again and drops diff=1 on close', async ({ page, skipper }) => {
      await mockPending(page);
      await page.goto(`${skipper.baseURL}/#stacks/web?diff=1`);
      await expect(dialog(page)).toBeVisible();
      await expect(page).toHaveURL(`${skipper.baseURL}/#stacks/web?diff=1`);
      await page.keyboard.press('Escape');
      await expect(dialog(page)).toBeHidden();
      await expect(page).toHaveURL(`${skipper.baseURL}/#stacks/web`);
      await expect(panel(page, 'web')).toBeVisible();
    });

    test('UBC76: every way out closes the view and drops diff=1 in one step', async ({ page, skipper }) => {
      await mockPending(page);
      await page.goto(`${skipper.baseURL}/`);
      await expect(page.locator('[data-testid="deploy-row"]').first()).toBeAttached();
      await stacksBtn(page).click();
      await rosterRow(page, 'web').click();
      const open = panel(page, 'web').locator('[data-testid="git-running-diff"]');
      const ways = [
        { target: '[data-testid="diff-dialog"]', type: 'cancel', go: () => page.keyboard.press('Escape') },
        ...['diff-done', 'diff-close'].map((id) => ({
          target: `[data-testid="${id}"]`,
          type: 'click',
          go: () => page.locator(`[data-testid="${id}"]`).click(),
        })),
        { target: '[data-testid="diff-dialog"]', type: 'click', go: () => page.mouse.click(5, 5) },
      ];
      for (const { target, type, go } of ways) {
        await open.click();
        await expect(page).toHaveURL(`${skipper.baseURL}/#stacks/web?diff=1`);
        await page.locator(target).evaluate((el, type) => {
          delete document.body.dataset.seen;
          el.addEventListener(
            type,
            () => {
              const shown = document.querySelector<HTMLDialogElement>('[data-testid="diff-dialog"]')!.open;
              document.body.dataset.seen = JSON.stringify({ open: shown, hash: location.hash });
            },
            { once: true },
          );
        }, type);
        await go();
        await expect(page.locator('body')).toHaveAttribute('data-seen', '{"open":false,"hash":"#stacks/web"}');
        await expect(open).toBeFocused();
      }
    });

    test('UBC36: a late answer for a closed view is dropped', async ({ page, skipper }) => {
      // Marks a parsed pending answer one frame later, after the UI's own handlers ran.
      await page.addInitScript(() => {
        const json = Reflect.get(Response.prototype, 'json') as () => Promise<unknown>;
        Response.prototype.json = async function (this: Response) {
          const data: unknown = await json.call(this);
          if (this.url.endsWith('/pending')) {
            requestAnimationFrame(() => document.body.setAttribute('data-parsed', '1'));
          }
          return data;
        };
      });
      const held: (() => Promise<void>)[] = [];
      await page.route('**/api/v1/stacks/*/pending', (route) => {
        held.push(() => route.fulfill({ json: RECORD }));
      });
      await page.goto(`${skipper.baseURL}/`);
      await expect(page.locator('[data-testid="deploy-row"]').first()).toBeAttached();
      await stacksBtn(page).click();
      await rosterRow(page, 'web').click();
      const open = panel(page, 'web').locator('[data-testid="git-running-diff"]');
      await open.click();
      await page.keyboard.press('Escape');
      await open.click();
      await expect.poll(() => held.length).toBe(2);
      await held[0]();
      await expect(page.locator('body[data-parsed]')).toBeAttached();
      await expect(dialog(page).locator('[data-testid="diff-state"]')).toHaveAttribute('data-state', 'loading');
      await held[1]();
      await expect(dialog(page).locator('[data-testid="diff-panel"]')).toBeVisible();
    });
  });

  test.describe('containers changed on the host', () => {
    test.use({
      startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: HEALTHY } },
      rosterPatch: { web: { deviation: DEVIATION } },
    });

    test('UBC29: a stack changed on the host says Running is off. and lists both images', async ({ page, skipper }) => {
      const p = await openStack(page, skipper, 'web');
      await p.locator('[data-testid="verdict-diff"]').click();
      const d = dialog(page);
      await expect(d.locator('[data-testid="diff-sentence"] b')).toHaveText('Running is off.');
      await expect(d.locator('[data-testid="diff-running"] .diff-del')).toHaveText('- skipper deployed nginx:1.27');
      await expect(d.locator('[data-testid="diff-running"] .diff-add')).toHaveText('+ runs nginx:1.25');
      await expect(d.locator('[data-testid="diff-git"]')).toHaveCount(0);
    });

    test('UBC31: Escape closes the view and the focus is back on See the difference', async ({ page, skipper }) => {
      const p = await openStack(page, skipper, 'web');
      const open = p.locator('[data-testid="verdict-diff"]');
      await expect(open).toHaveText('See the difference');
      await open.click();
      await expect(dialog(page)).toBeVisible();
      await page.keyboard.press('Escape');
      await expect(dialog(page)).toBeHidden();
      await expect(open).toBeFocused();
      await expect(p).toBeVisible();
    });
  });

  test.describe('changes that partly stay', () => {
    const limits = { service: 'app', kind: 'limits', deployed: 'memory 512 MiB', running: 'unlimited', stays: true };
    test.use({
      startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: HEALTHY } },
      rosterPatch: { web: { deviation: { ...DEVIATION, items: [...DEVIATION.items, limits] } } },
    });

    test('UBC38: the verdict does not promise that a deploy puts every difference back', async ({ page, skipper }) => {
      const p = await openStack(page, skipper, 'web');
      await expect(verdict(p)).toContainText('but some changes stay until their container is recreated.');
      await expect(verdict(p)).toContainText('To drop them, recreate their containers on the host');
      await expectNoSidewaysScroll(page);
    });
  });

  test.describe('both', () => {
    test.use({
      startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: HEALTHY } },
      rosterPatch: { web: { deviation: DEVIATION, pending_change: PENDING } },
    });

    test('UBC30: both cases show both parts', async ({ page, skipper }) => {
      await mockPending(page);
      const p = await openStack(page, skipper, 'web');
      await p.locator('[data-testid="git-running-diff"]').click();
      const d = dialog(page);
      await expect(d.locator('[data-testid="diff-sentence"] b')).toHaveText('Both.');
      await expect(d.locator('[data-testid="diff-git"] [data-testid="diff-panel"]')).toBeVisible();
      await expect(d.locator('[data-testid="diff-running"] .diff-add')).toBeVisible();
      await expectNothingPast(page);
    });
  });

  test.describe('the three words', () => {
    test.use({
      startOptions: {
        stacks: ['api', 'web', 'db'],
        healthPoll: 1,
        initialHealth: { api: HEALTHY, web: HEALTHY, db: HEALTHY },
      },
      rosterPatch: { web: { pending_change: PENDING }, db: { deviation: DEVIATION } },
    });

    test('UBC32: the fact Git and running has the same box in the states same, waiting and different', async ({ page, skipper }) => {
      for (const size of [
        { width: 412, height: 915 },
        { width: 1280, height: 900 },
      ]) {
        await page.setViewportSize(size);
        const boxes = [];
        for (const [stack, compare] of [
          ['api', 'same'],
          ['web', 'waiting'],
          ['db', 'different'],
        ]) {
          const p = await openStack(page, skipper, stack);
          await expect(gitRunning(p)).toHaveAttribute('data-compare', compare);
          await expect(p.locator('[data-testid="detail-facts"]')).toContainText('1 of 1 healthy');
          const b = (await gitRunning(p).boundingBox())!;
          boxes.push({ width: Math.round(b.width), height: Math.round(b.height) });
        }
        expect(boxes, `${size.width}`).toEqual([boxes[0], boxes[0], boxes[0]]);
      }
    });
  });

  test.describe('a peer', () => {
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
                roster: [{ name: 'cache', disabled: false, last_status: 'success', pending_change: PENDING }],
              },
            },
          },
        ],
      },
    });

    test('UBC33: a peer’s stack lists the image change and fetches nothing', async ({ page, skipper }) => {
      const requests: string[] = [];
      page.on('request', (r) => requests.push(new URL(r.url()).pathname));
      await openStacks(page, skipper);
      await page.locator('[data-testid="roster-row"][data-host="host-b"][data-stack="cache"]').click();
      const p = page.locator('[data-testid="detail-panel"].peer-panel[data-stack="cache"]');
      await p.locator('[data-testid="git-running-diff"]').click();
      const d = dialog(page);
      await expect(d.locator('[data-testid="diff-git"]')).toContainText('app 1.27 → 1.28');
      await expect(d.locator('[data-testid="diff-git"]')).toContainText('To read the files, open host-b.');
      expect(requests).toContain('/api/events');
      expect(requests.filter((path) => path.includes('/pending'))).toEqual([]);
    });
  });
});

test.describe('Maske BC: what differs', () => {
  const item = (service: string, kind: string) => ({ service, kind, deployed: 'nginx:1.27', running: 'nginx:1.25' });

  test.use({
    startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: [...HEALTHY, ...HEALTHY] } },
    rosterPatch: {
      web: {
        deviation_check: true,
        deviation: { items: [item('app', 'image'), item('app', 'limits'), item('db', 'missing')] },
      },
    },
  });

  test('UBC68: Containers marks the service that differs', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    const line = p.locator('[data-testid="svc-changed"][data-service="app"]');
    await expect(line.locator('.badge')).toHaveText(['other image', 'limits changed']);
    await expect(line).toContainText('differs from what skipper deployed');
    await expect(line).toHaveCount(1);
    // Two replicas of app: the one line follows the second.
    await expect(p.locator('[data-testid="health-service"] + [data-testid="health-service"] + [data-testid="svc-changed"]')).toHaveCount(1);
    const gone = p.locator('[data-testid="svc-missing"][data-service="db"]');
    await expect(gone.locator('.badge')).toHaveText('missing');
    await expect(gone).toContainText('skipper deployed nginx:1.27. No container exists.');
    await expect(gone.locator('button')).toHaveCount(0);
    await expectNoSidewaysScroll(page);
  });

  test('UBC69: Setup says the comparison is on', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    await tab(page, 'web', 'setup').click();
    const setup = panel(page, 'web').locator('[data-testid="setup-row"][data-row="compare"]');
    await expect(setup.locator('dt')).toHaveText('Compared with the last deploy');
    await expect(setup.locator('dd')).toHaveText(
      'On: image, settings, limits, networks, the services and their number. skipper reports a difference and corrects nothing.',
    );
    await expectNoSidewaysScroll(page);
  });
});

test.describe('Maske BC: what differs without a container', () => {
  test.use({
    startOptions: { stacks: ['web'], healthPoll: 1, initialHealth: { web: [] } },
    rosterPatch: {
      web: { deviation: { items: [{ service: 'db', kind: 'missing', deployed: 'nginx:1.27' }] } },
    },
  });

  test('UBC70: a stack without any container still names the missing service', async ({ page, skipper }) => {
    await openStacks(page, skipper);
    await rosterRow(page, 'web').click();
    const p = panel(page, 'web');
    await tab(page, 'web', 'containers').click();
    await expect(p.locator('[data-testid="svc-missing"][data-service="db"]')).toContainText('No container exists.');
    await expect(p.locator('[data-testid="health-service"]')).toHaveCount(0);
  });
});
