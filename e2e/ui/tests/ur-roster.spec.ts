import { test, expect } from '../fixtures/test';
import { openHostsDrawer } from '../fixtures/hosts-drawer';
import type { Page } from '@playwright/test';

test.use({ seedParkedOpen: true });

// Maske R: Stacks roster view (docs/dev/stack-roster-spec.md, docs/dev/ui-design-concept.md). See docs/dev/e2e-tests.md §4.19.
// The third top-level view: the full stack set (stack discovery, ADR-0034) as an aligned table (UR1), detail panel tabs (UR2; Maske BC, §4.56), search (UR3), shared time mode (UR5), the state chips (UR8-UR13, UR24), the always-shown search, sort and fit (UR14-UR23), focus across a rebuild (UR25). "Never deployed" is unit-tested in internal/roster. Behaviour-only (no snapshot).

const stacksBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const moreBtn = (page: Page) => page.locator('[data-testid="more-btn"]');
const rows = (page: Page) => page.locator('[data-testid="roster-row"]');
const visibleRows = (page: Page) => page.locator('[data-testid="roster-row"]:visible');
const row = (page: Page, stack: string) => page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);
const wrap = (page: Page) => page.locator('[data-testid="roster-filter-wrap"]');
const input = (page: Page) => page.locator('[data-testid="roster-filter"]');
const emptyNote = (page: Page) => page.locator('[data-testid="roster-filter-empty"]');
const chips = (page: Page) => page.locator('[data-testid="roster-chips"] [role="radio"]');
const chip = (page: Page, id: string) => page.locator(`[data-testid="roster-chips"] [data-chip="${id}"]`);
const countLine = (page: Page) => page.locator('[data-testid="roster-filter-count"]');

test.use({
  startOptions: {
    stacks: ['api', 'web', 'wip'],
    discovery: { repoConfig: 'stacks:\n  wip:\n    disabled: true\n', disabled: ['wip'] },
    healthPoll: 1,
    initialHealth: {
      api: [{ Service: 'api', State: 'running', Health: 'healthy' }],
      web: [{ Service: 'web', State: 'running', Health: 'healthy' }],
    },
  },
});

// UR1 — the roster lists the whole set as an aligned table and replaces the deploy table.
test('UR1: lists the full set as an aligned table and replaces the deploy table', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();

  await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
  await expect(page.locator('[data-testid="deploys-table"]')).toBeHidden();

  const header = page.locator('.roster-list-header');
  await expect(header).toBeVisible();
  await expect(header.locator('> span').filter({ visible: true })).toHaveText(['Stack', 'State', 'Health', 'Version', 'Update', 'Last deploy']);

  // Order: enabled stacks alphabetically, then the parked one (api, web, wip).
  await expect(rows(page)).toHaveCount(3);
  await expect(rows(page).nth(0)).toHaveAttribute('data-stack', 'api');
  await expect(rows(page).nth(1)).toHaveAttribute('data-stack', 'web');
  await expect(rows(page).nth(2)).toHaveAttribute('data-stack', 'wip');

  await expect(row(page, 'api').locator('[data-testid="status-badge"]')).toHaveText('success');
  await expect(row(page, 'wip')).toHaveClass(/disabled/);
  await expect(row(page, 'wip').getByTestId('stack-state')).toHaveText('parked');
  await expect(row(page, 'wip').locator('.roster-status')).toBeEmpty();
  await expect(row(page, 'wip').locator('[data-testid="status-badge"]')).toHaveCount(0);

  await page.locator('[data-testid="view-toggle"] button[data-view="deploys"]').click();
  await expect(page.locator('[data-testid="stacks-view"]')).toBeHidden();
  await expect(page.locator('[data-testid="deploys-table"]')).toBeVisible();
});

// UR2 — clicking a row opens the stack's detail on its containers tab; the history tab shows its deploys; one stack open at a time.
test('UR2: clicking a row shows the stack containers and deploy history', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  // Wait for the health pill so the containers tab is offered on open.
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="roster-row"] [data-testid="health-pill"]').first()).toBeVisible();

  const apiRow = row(page, 'api');
  await apiRow.click();
  await expect(apiRow).toHaveClass(/audit-open/);

  const panel = page.locator('[data-testid="detail-panel"]');
  await expect(panel).toHaveCount(1);
  await expect(panel).toHaveAttribute('data-stack', 'api');
  await expect(panel).toHaveAttribute('data-tab', 'containers');
  const health = panel.locator('[data-testid="health-panel"]');
  await expect(health.locator('[data-testid="health-service"]')).toHaveCount(1);

  await panel.locator('[data-testid="detail-tab"][data-tab="history"]').click();
  const audit = panel.locator('[data-testid="audit-panel"]');
  await expect(audit).toHaveAttribute('data-audit-for', 'api');
  await expect(audit.locator('[data-testid="history-entry"]').first()).toBeVisible();
  await expect(health).toHaveCount(0);

  await apiRow.click();
  await expect(panel).toHaveCount(0);

  await apiRow.click();
  await row(page, 'web').click();
  await expect(panel).toHaveCount(1);
  await expect(panel).toHaveAttribute('data-stack', 'web');
  await expect(apiRow).not.toHaveClass(/audit-open/);
});

// UR3 — desktop type-to-search focuses the field and filters by stack name; the empty note echoes a no-match query.
test('UR3: typing filters the roster and shows the empty note on no match', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(rows(page)).toHaveCount(3);
  await expect(input(page)).not.toBeFocused();

  await page.keyboard.type('api');
  await expect(wrap(page)).toBeVisible();
  await expect(input(page)).toBeFocused();
  await expect(input(page)).toHaveValue('api');
  await expect(row(page, 'api')).toBeVisible();
  await expect(row(page, 'web')).toBeHidden();
  await expect(row(page, 'wip')).toBeHidden();
  await expect(page.locator('[data-testid="roster-filter-count"]')).toHaveText('Showing 1 of 3 stacks');

  await input(page).fill('zzz');
  await expect(visibleRows(page)).toHaveCount(0);
  await expect(emptyNote(page)).toBeVisible();
  await expect(emptyNote(page).locator('.empty-main')).toHaveText('No stack matches.');
  await expect(emptyNote(page).locator('.empty-sub')).toHaveText(
    'Nothing fits “zzz” in this filter. The search looks at names, images, versions and commits.',
  );
  await emptyNote(page).locator('[data-empty-action]').click();
  await expect(input(page)).toHaveValue('');
  await expect(visibleRows(page)).toHaveCount(3);
  await expect(emptyNote(page)).toBeHidden();
  await page.keyboard.type('zzz');
  await expect(emptyNote(page)).toBeVisible();

  await page.keyboard.press('Escape');
  await expect(input(page)).toHaveValue('');
  await expect(visibleRows(page)).toHaveCount(3);
  await expect(input(page)).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(input(page)).not.toBeFocused();
  await expect(input(page)).toBeVisible();
});

// UR5 — the shared time-mode toggle switches roster times from relative to absolute.
test('UR5: the time-mode toggle switches roster times to absolute', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();

  const when = row(page, 'api').locator('.roster-when');
  await expect(when).not.toContainText(':');

  await moreBtn(page).click();
  const toggle = page.locator('[data-testid="time-mode"]');
  await toggle.click();
  await expect(toggle).toHaveClass(/active/);
  await expect(when).toContainText(':');
});

// UR6 — an open panel survives a roster republish: it is re-opened from the new snapshot, which also makes the change-detection lead (Maske AJ) deterministic.
test('UR6: an open panel survives a roster republish and carries the new data', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  // Let the startup deploy settle so the change below gets its own run and commit; row counts are the seam.
  const deployed = page.locator('[data-testid="deploy-row"][data-stack="api"][data-status="success"]');
  await expect(deployed).toHaveCount(1);
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="roster-row"] [data-testid="health-pill"]').first()).toBeVisible();

  const apiRow = row(page, 'api');
  await apiRow.click();
  const panel = page.locator('[data-testid="detail-panel"]');
  await panel.locator('[data-testid="detail-tab"][data-tab="setup"]').click();
  const watched = page.locator('[data-testid="watched-panel"]');
  await expect(watched).toHaveCount(1);
  // The startup deploy has no prior commit to diff, so the lead names the deploy itself.
  await expect(watched.locator('[data-testid="watched-lead"]')).toContainText('Unchanged since the last deploy.');

  skipper.setStackImage('api', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

  await expect(watched.locator('[data-testid="watched-lead"]')).toContainText(/^Unchanged since [0-9a-f]{7}\./);
  await expect(watched).toHaveCount(1);
  await expect(apiRow).toHaveClass(/audit-open/);
  await expect(panel).toHaveAttribute('data-stack', 'api');
  await expect(panel).toHaveAttribute('data-tab', 'setup');
});

// UR7 — arrow keys move focus between the row controls of the list, on Stacks and on Deploys.
test.describe('three deployed stacks', () => {
test.use({ startOptions: { stacks: ['api', 'web', 'db'] } });

test('UR7: arrow keys, Home and End move focus between rows on both views', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  const lists = [
    { view: 'deploys', toggles: page.locator('[data-testid="deploy-row"] .row-toggle:visible') },
    { view: 'stacks', toggles: page.locator('[data-testid="roster-row"] .row-toggle:visible') },
  ];
  for (const { view, toggles } of lists) {
    await page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`).click();
    await expect(toggles).toHaveCount(3);
    const focusedIndex = () =>
      toggles.evaluateAll((els) => els.indexOf(document.activeElement as Element));

    await toggles.nth(0).focus();
    await page.keyboard.press('ArrowDown');
    expect(await focusedIndex(), `${view}: ArrowDown`).toBe(1);
    await page.keyboard.press('End');
    expect(await focusedIndex(), `${view}: End`).toBe(2);
    await page.keyboard.press('ArrowDown');
    expect(await focusedIndex(), `${view}: ArrowDown stops at the last row`).toBe(2);
    await page.keyboard.press('ArrowUp');
    expect(await focusedIndex(), `${view}: ArrowUp`).toBe(1);
    await page.keyboard.press('Home');
    expect(await focusedIndex(), `${view}: Home`).toBe(0);
    await page.keyboard.press('ArrowUp');
    expect(await focusedIndex(), `${view}: ArrowUp stops at the first row`).toBe(0);
  }
});
});

test.describe('state chips with one unhealthy stack', () => {
  test.use({
    startOptions: {
      stacks: ['api', 'web', 'wip'],
      discovery: { repoConfig: 'stacks:\n  wip:\n    disabled: true\n', disabled: ['wip'] },
      healthPoll: 1,
      initialHealth: {
        api: [{ Service: 'api', State: 'running', Health: 'unhealthy' }],
        web: [{ Service: 'web', State: 'running', Health: 'healthy' }],
      },
    },
  });

  // The Needs you chip is the positive signal that the health snapshot landed.
  async function openStacks(page: Page, baseURL: string): Promise<void> {
    await page.goto(`${baseURL}/`);
    await stacksBtn(page).click();
    await expect(chip(page, 'need')).toBeVisible();
    await expect(chip(page, 'ok')).toBeAttached(); // the row hides it below 1000 px
  }

  // A poll that rewrote every row's cells would leave a measurement or a click on a detached pill.
  test('UR46: a health poll leaves the scroll position with a state chip focused', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 390, height: 240 });
    await openStacks(page, skipper.baseURL);
    const before = await chip(page, 'need').innerText();
    await page.evaluate(() => {
      document.documentElement.style.overflowAnchor = 'none';
      document.body.style.overflowAnchor = 'none';
    });
    await chip(page, 'all').click();
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    await expect(chip(page, 'all')).not.toBeInViewport();
    const y = await page.evaluate(() => window.scrollY);
    expect(y).toBeGreaterThan(0);

    skipper.setStackHealth('web', [{ Service: 'web', State: 'running', Health: 'unhealthy' }]);
    await expect(chip(page, 'need')).not.toHaveText(before, { useInnerText: true });

    expect(await page.evaluate(() => window.scrollY)).toBe(y);
    await expect(chip(page, 'all')).toBeFocused();
  });

  test('UR45: a health poll leaves an unchanged row\u2019s health pill in place', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    const pill = row(page, 'api').getByTestId('health-pill');
    await pill.evaluate((el: HTMLElement) => (el.dataset.e2eSame = '1'));
    skipper.setStackHealth('web', [{ Service: 'web', State: 'running', Health: 'unhealthy' }]);
    // The changed row is the proof that a poll was applied to the rows.
    await expect(row(page, 'web')).toHaveAttribute('data-health', 'unhealthy');
    await expect(pill).toHaveAttribute('data-e2e-same', '1');
  });

  // UR49 — a press on a version cell must not lose its click to a poll.
  test('UR49: a health poll leaves an unchanged row\u2019s version chip in place', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    const version = row(page, 'api').getByTestId('roster-version');
    skipper.setStackHealth('api', [{ Service: 'api', State: 'running', Health: 'unhealthy', Image: 'nginx:1.27' }]);
    await expect(version).toContainText('1.27');
    // Held, not marked: a mark would itself make the cell differ from a fresh render.
    const chipNode = await version.locator('.tag-delta').elementHandle();

    skipper.setStackHealth('web', [{ Service: 'web', State: 'running', Health: 'unhealthy' }]);
    await expect(row(page, 'web')).toHaveAttribute('data-health', 'unhealthy');
    expect(await chipNode.evaluate((el) => el.isConnected)).toBe(true);

    skipper.setStackHealth('api', [{ Service: 'api', State: 'running', Health: 'unhealthy', Image: 'nginx:1.28' }]);
    await expect(version).toContainText('1.28');
  });

  // UR8 — every chip carries its count; a chip with nothing to show is absent.
  test('UR8: chips show counts and hide empty ones', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    await expect(chips(page)).toHaveText(['All 3', 'Needs you 1', 'Healthy 1', 'Not deployed 1']);
    await expect(chip(page, 'all')).toHaveAttribute('aria-label', 'All, 3 stacks');
    await expect(chip(page, 'need')).toHaveAttribute('aria-label', 'Needs you, 1 stack');
    await expect(chip(page, 'all')).toHaveAttribute('aria-checked', 'true');
    await expect(countLine(page)).toHaveText('');
  });

  // UR9 — one choice narrows the list; a reload starts at All again.
  test('UR9: Needs you leaves the unhealthy stack', async ({ page, skipper }) => {
    skipper.setOrphans([
      { project: 'portainer', workingDir: '/opt/portainer', name: 'portainer', service: 'portainer', image: 'portainer-ce:2.19', state: 'running', status: 'Up 1 day' },
    ]);
    await openStacks(page, skipper.baseURL);
    const orphans = page.locator('[data-testid="orphans"]');
    await expect(orphans).toBeVisible();
    await chip(page, 'need').click();
    await expect(chip(page, 'need')).toHaveAttribute('aria-checked', 'true');
    await expect(row(page, 'api')).toBeVisible();
    await expect(row(page, 'web')).toBeHidden();
    await expect(row(page, 'wip')).toBeHidden();
    await expect(countLine(page)).toBeVisible();
    await expect(countLine(page)).toHaveText('Showing 1 of 3 stacks');
    await expect(orphans).toBeHidden(); // orphans are no stacks

    await page.reload();
    await expect(chip(page, 'need')).toBeVisible();
    await expect(chip(page, 'all')).toHaveAttribute('aria-checked', 'true');
    await expect(visibleRows(page)).toHaveCount(3);
  });

  // UR10 — chip and text must both match; the way out clears both.
  test('UR10: a chip without match offers Show all stacks', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    await chip(page, 'ok').click();
    await input(page).fill('api');
    await expect(visibleRows(page)).toHaveCount(0);
    await expect(emptyNote(page).locator('.empty-main')).toHaveText('No stack matches.');
    await expect(emptyNote(page).locator('.empty-sub')).toHaveText(
      'Nothing fits “api” in this filter. The search looks at names, images, versions and commits.',
    );
    await emptyNote(page).getByRole('button', { name: 'Show all stacks' }).click();
    await expect(input(page)).toHaveValue('');
    await expect(chip(page, 'all')).toHaveAttribute('aria-checked', 'true');
    await expect(visibleRows(page)).toHaveCount(3);
    await expect(emptyNote(page)).toBeHidden();
  });

  // UR11 — the group is one tab stop; arrows, Home and End move the choice.
  test('UR11: arrow keys, Home and End move the chip choice', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    await chip(page, 'all').focus();
    const chosen = async (id: string) => {
      await expect(chip(page, id)).toBeFocused();
      await expect(chip(page, id)).toHaveAttribute('aria-checked', 'true');
      await expect(chip(page, id)).toHaveAttribute('tabindex', '0');
      await expect(page.locator('[data-testid="roster-chips"] [tabindex="0"]')).toHaveCount(1);
    };
    await page.keyboard.press('ArrowRight');
    await chosen('need');
    await page.keyboard.press('End');
    await chosen('idle');
    await expect(visibleRows(page)).toHaveCount(1);
    await page.keyboard.press('ArrowRight');
    await chosen('all');
    await page.keyboard.press('ArrowLeft');
    await chosen('idle');
    await page.keyboard.press('Home');
    await chosen('all');
    await page.keyboard.press('ArrowDown');
    await chosen('need');
    await page.keyboard.press('ArrowUp');
    await chosen('all');

    // Esc clears a chip also while the search field is not focused.
    await page.keyboard.press('ArrowRight');
    await chosen('need');
    await expect(input(page)).not.toBeFocused();
    await page.keyboard.press('Escape');
    await chosen('all');
    await expect(visibleRows(page)).toHaveCount(3);
  });
});

// UR12 — a row that leaves the chip's state stays while its detail is open, and goes on close.
test('UR12: an open row leaves the chip filter only when its detail closes', async ({ page, skipper }) => {
  const autosync = async (enabled: boolean) => {
    const res = await page.request.post(`${skipper.baseURL}/api/autosync`, {
      data: { scope: 'stack', stack: 'api', enabled },
    });
    expect(res.ok()).toBe(true);
  };
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(chip(page, 'ok')).toHaveAttribute('aria-label', 'Healthy, 2 stacks');

  await autosync(false);
  await chip(page, 'wait').click();
  await expect(visibleRows(page)).toHaveCount(1);
  await row(page, 'api').click();
  await expect(row(page, 'api')).toHaveClass(/audit-open/);

  await autosync(true);
  await expect(chip(page, 'wait')).toHaveAttribute('aria-label', 'Waiting, 0 stacks');
  await expect(row(page, 'api')).toBeVisible();

  await row(page, 'api').locator('.row-toggle').focus();
  await page.keyboard.press('Enter');
  await expect(row(page, 'api')).toBeHidden();
  await expect(chip(page, 'wait')).toBeFocused(); // the hidden row hands focus to the choice
  await expect(emptyNote(page).locator('.empty-sub')).toHaveText('No stack is in this state right now.');
});

// UR13 — the chips wrap instead of scrolling the page, and are 44px high for a finger.
test.describe('state chips on touch screens', () => {
  test.use({ hasTouch: true });

  test('UR13: the chips fit every viewport without sideways scrolling', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await expect(chip(page, 'ok')).toBeVisible();
    for (const size of [
      { width: 360, height: 800 },
      { width: 390, height: 844 },
      { width: 1194, height: 834 },
    ]) {
      await page.setViewportSize(size);
      // Below 1000 px the other chips are in the Filter sheet; wider, the resize closes it.
      if (size.width < 1000) await page.locator('[data-testid="filter-open"][data-view="stacks"]').click();
      const fit = await page.evaluate(() => {
        const root = document.documentElement;
        const past = [...document.querySelectorAll<HTMLElement>('#stacks-view *, #filter-dialog *')]
          .filter((e) => e.checkVisibility() && e.getBoundingClientRect().right > root.clientWidth + 0.5)
          .map((e) => e.className || e.tagName);
        const heights = [...document.querySelectorAll<HTMLElement>('#roster-chips [role="radio"], #filter-sheet-chips [role="radio"]')]
          .filter((e) => e.checkVisibility())
          .map((e) => e.offsetHeight);
        return { overflow: root.scrollWidth - root.clientWidth, past, heights };
      });
      expect(fit.overflow, `${size.width}px`).toBeLessThanOrEqual(0);
      expect(fit.past, `${size.width}px`).toEqual([]);
      expect(fit.heights.length, `${size.width}px`).toBeGreaterThanOrEqual(3);
      for (const h of fit.heights) expect(h, `${size.width}px`).toBeGreaterThanOrEqual(44);
      if (size.width < 1000) await page.getByTestId('filter-done').click();
    }
  });
});

// UR14 — the search needs no key press or header icon.
test('UR14: the search field is visible without any action', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(rows(page)).toHaveCount(3);
  await expect(input(page)).toBeVisible();
  await expect(input(page)).toHaveAttribute('placeholder', 'Search name, image, version, commit');
});

test.describe('search by image', () => {
  test.use({
    startOptions: {
      stacks: ['api', 'web'],
      healthPoll: 1,
      initialCompose: { web: 'services:\n  web:\n    image: nginx:9.8.7-distinct\n' },
      initialHealth: {
        api: [{ Service: 'api', State: 'running', Health: 'healthy' }],
        web: [{ Service: 'web', Image: 'nginx:9.8.7-distinct', State: 'running', Health: 'healthy' }],
      },
    },
  });

  // UR15 — the tag of a running image finds its stack.
  test('UR15: the search finds a stack by its image tag', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await expect(row(page, 'web').locator('[data-testid="roster-version"]')).toContainText('9.8.7-distinct');
    await input(page).fill('9.8.7-DIST');
    await expect(visibleRows(page)).toHaveCount(1);
    await expect(row(page, 'web')).toBeVisible();
    await expect(countLine(page)).toHaveText('Showing 1 of 2 stacks');
  });
});

test.describe('sort choice', () => {
  test.use({
    startOptions: {
      stacks: ['a', 'b', 'c'],
      healthPoll: 1,
      initialHealth: {
        a: [{ Service: 'a', State: 'running', Health: 'healthy' }],
        b: [{ Service: 'b', State: 'running', Health: 'healthy' }],
        c: [{ Service: 'c', State: 'running', Health: 'unhealthy' }],
      },
    },
  });
  const names = (page: Page) => rows(page).evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.stack));

  // UR16 — the order is chosen and remembered in the browser.
  test('UR16: Sort by Name orders the rows and survives a reload', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await expect.poll(() => names(page)).toEqual(['c', 'a', 'b']);
    const sort = page.getByLabel('Sort by');
    await expect(sort).toHaveValue('trouble');

    // One flat list, so the sort alone orders the rows.
    await page.getByLabel('Group by').selectOption('none');
    await row(page, 'b').click();
    await sort.selectOption({ label: 'Name' });
    expect(await names(page)).toEqual(['a', 'b', 'c']);
    await expect(row(page, 'b')).toHaveClass(/audit-open/);

    await page.reload();
    await expect(row(page, 'c')).toHaveAttribute('data-health', 'unhealthy');
    await expect(page.getByTestId('roster-sort')).toHaveValue('name');
    expect(await names(page)).toEqual(['a', 'b', 'c']);
  });
});

// UR17 — the bar stays inside a 320 px page and is big enough for a finger.
test('UR17: at 320 px the bar does not widen the page', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(rows(page)).toHaveCount(3);
  for (const size of [
    { width: 320, height: 640 },
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 744, height: 1133 },
    { width: 1194, height: 834 },
  ]) {
    await page.setViewportSize(size);
    await input(page).fill('a');
    // Below 1000 px the selects are in the Filter sheet, under the field.
    if (size.width < 1000) await page.locator('[data-testid="filter-open"][data-view="stacks"]').click();
    const fit = await page.evaluate(() => {
      const root = document.documentElement;
      const past = [...document.querySelectorAll<HTMLElement>('#stacks-view *, #filter-dialog *')]
        .filter((e) => e.checkVisibility() && e.getBoundingClientRect().right > root.clientWidth + 0.5)
        .map((e) => e.className || e.tagName);
      const heights = ['roster-filter', 'roster-sort', 'roster-group'].map(
        (id) => document.querySelector<HTMLElement>(`[data-testid="${id}"]`)!.offsetHeight,
      );
      const box = (id: string) => document.querySelector(`[data-testid="${id}"]`)!.getBoundingClientRect();
      const fieldAbove = ['roster-sort', 'roster-group'].every((id) => box('roster-filter').bottom <= box(id).top);
      return { overflow: root.scrollWidth - root.clientWidth, past, heights, fieldAbove };
    });
    if (size.width === 744) expect(fit.fieldAbove, `${size.width}px`).toBe(true);
    expect(fit.overflow, `${size.width}px`).toBeLessThanOrEqual(0);
    expect(fit.past, `${size.width}px`).toEqual([]);
    if (size.width <= 700) for (const h of fit.heights) expect(h, `${size.width}px`).toBeGreaterThanOrEqual(40);
    if (size.width < 1000) await page.getByTestId('filter-done').click();
  }
});

test.describe('sort with a peer', () => {
  test.use({
    startOptions: {
      stacks: ['c', 'a'],
      hostName: 'host-a',
      peers: [{ name: 'host-b', snapshot: { stacks: { roster: [{ name: 'z' }, { name: 'b' }] } } }],
    },
  });

  // UR18 — sorting applies inside each host's block; the hosts keep their order.
  test('UR18: sorting stays inside each host block', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await expect(rows(page)).toHaveCount(4);
    await page.getByLabel('Group by').selectOption('host');
    await page.getByTestId('roster-sort').selectOption('name');
    await expect
      .poll(() => rows(page).evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.stack)))
      .toEqual(['a', 'c', 'b', 'z']);
  });
});

test.describe('search on a peer row', () => {
  test.use({
    startOptions: {
      stacks: ['a'],
      hostName: 'host-a',
      peers: [
        {
          name: 'host-b',
          snapshot: {
            stacks: { roster: [{ name: 'z' }, { name: 'b' }] },
            health: { stacks: { z: { status: 'healthy', services: [{ name: 'proxy', image: 'nginx:7.7-peer', state: 'running' }] } } },
          },
        },
      ],
    },
  });

  // UR21 — a peer row is searched with its own host's health.
  test('UR21: the search finds a peer stack by its image tag', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await expect(rows(page)).toHaveCount(3);
    await input(page).fill('7.7-peer');
    await expect(visibleRows(page)).toHaveCount(1);
    await expect(visibleRows(page)).toHaveAttribute('data-host', 'host-b');
    await expect(visibleRows(page)).toHaveAttribute('data-stack', 'z');
  });
});

// UR22 — a stored value no option carries leaves the default chosen.
test('UR22: an unknown stored sort value falls back to Trouble first', async ({ page, skipper }) => {
  await page.addInitScript(() => localStorage.setItem('rosterSort', 'bogus'));
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(rows(page)).toHaveCount(3);
  await expect(page.getByTestId('roster-sort')).toHaveValue('trouble');
});

test.describe('a running deploy without health polls', () => {
  test.use({ startOptions: { stacks: ['api', 'web'] } });

  // UR24 — the chips follow a deploy event; no snapshot lands while `up` is held.
  test('UR24: a running deploy moves its stack to Waiting and back', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await expect(chip(page, 'ok')).toHaveAttribute('aria-label', 'Healthy, 2 stacks');
    await expect(chip(page, 'wait')).toHaveCount(0);

    skipper.hold();
    skipper.setStackImage('api', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(chip(page, 'wait')).toHaveAttribute('aria-label', 'Waiting, 1 stack');
    await expect(chip(page, 'ok')).toHaveAttribute('aria-label', 'Healthy, 1 stack');

    skipper.release();
    await expect(chip(page, 'ok')).toHaveAttribute('aria-label', 'Healthy, 2 stacks');
    await expect(chip(page, 'wait')).toHaveCount(0);
  });

  // UR35 — the words follow a run: the running stack, the one queued behind it, then both at rest.
  test('UR35: the state words follow a running deploy', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    const state = (stack: string) => row(page, stack).getByTestId('stack-state');
    await expect(state('web')).toHaveText('deployed');

    skipper.hold();
    skipper.setStackImage('api', '1.26');
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(state('api')).toHaveText('deploying');
    await expect(state('web')).toHaveText('waiting');
    await expect(row(page, 'web').getByTestId('stack-sentence')).toHaveText('Next in the deploy that is running now.');

    skipper.release();
    await expect(state('api')).toHaveText('deployed');
    await expect(state('web')).toHaveText('deployed');
    await expect(row(page, 'web').getByTestId('stack-sentence')).toHaveCount(0);
  });
});

// UR25 — a run republishes the roster and rebuilds the rows under the keyboard user.
test('UR25: keyboard focus stays on its row when the roster is rebuilt', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  const toggle = row(page, 'web').locator('.row-toggle');
  await toggle.focus();
  const before = await toggle.elementHandle();

  skipper.setStackImage('api', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await page.waitForFunction((el) => !el?.isConnected, before);
  await expect(toggle).toBeFocused();
});

// UR23 — the clear button and the count have their room before they show.
test('UR23: typing changes neither the field width nor the select position', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(rows(page)).toHaveCount(3);
  const clear = page.getByTestId('roster-filter-clear');
  const layout = () =>
    page.evaluate(() => {
      const el = (id: string) => document.querySelector<HTMLElement>(`[data-testid="${id}"]`)!;
      // Below 1000 px the selects are in the sheet; the Filter button is what stands beside the field's chips.
      const beside =
        window.innerWidth < 1000
          ? document.querySelector<HTMLElement>('[data-testid="filter-open"][data-view="stacks"]')!
          : el('roster-sort');
      return { width: el('roster-filter').offsetWidth, shown: beside.checkVisibility(), left: beside.offsetLeft };
    });
  for (const size of [
    { width: 390, height: 844 },
    { width: 701, height: 900 },
    { width: 1194, height: 834 },
  ]) {
    await page.setViewportSize(size);
    await input(page).fill('');
    await expect(clear).toBeHidden();
    const empty = await layout();
    expect(empty.shown, `${size.width}px`).toBe(true);
    await input(page).fill('a');
    await expect(clear).toBeVisible();
    await expect(countLine(page)).not.toHaveText('');
    expect(await layout(), `${size.width}px`).toEqual(empty);
  }
});

test.describe('search bar on touch screens', () => {
  test.use({ hasTouch: true });

  // UR20 — free-standing controls are 44px for a finger at every width.
  test('UR20: the search field, clear button and selects are 44px high', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await expect(rows(page)).toHaveCount(3);
    await input(page).fill('a');
    for (const size of [
      { width: 360, height: 800 },
      { width: 390, height: 844 },
      { width: 744, height: 1133 },
      { width: 1194, height: 834 },
    ]) {
      await page.setViewportSize(size);
      // The selects move after the resize returns: measure only once they are in place.
      const home = size.width < 1000 ? '#filter-sheet-selects' : '#roster-bar > #roster-selects';
      await expect(page.locator(home).getByTestId('roster-sort')).toBeAttached();
      if (size.width < 1000) await page.locator('[data-testid="filter-open"][data-view="stacks"]').click();
      const fit = await page.evaluate(() => {
        const root = document.documentElement;
        const el = (id: string) => document.querySelector<HTMLElement>(`[data-testid="${id}"]`)!;
        const heights = ['roster-filter', 'roster-filter-clear', 'roster-sort', 'roster-group'].map((id) => el(id).offsetHeight);
        return { heights, clearWidth: el('roster-filter-clear').offsetWidth, overflow: root.scrollWidth - root.clientWidth };
      });
      for (const h of fit.heights) expect(h, `${size.width}px`).toBeGreaterThanOrEqual(44);
      expect(fit.clearWidth, `${size.width}px`).toBeGreaterThanOrEqual(44);
      expect(fit.overflow, `${size.width}px`).toBeLessThanOrEqual(0);
      if (size.width < 1000) await page.getByTestId('filter-done').click();
    }
  });
});

test.describe('empty roster', () => {
  test.use({ startOptions: { stacks: [], discovery: {} } });

  // UR19 — nothing to search: the empty state stands without a bar.
  test('UR19: an empty roster shows the empty state and no search bar', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    // The empty state is also the page's first paint; the snapshot flag proves the roster arrived.
    await page.waitForFunction('App.state.rosterKnown === true');
    await expect(page.getByTestId('roster-empty')).toBeVisible();
    await expect(page.getByTestId('roster-empty').locator('.empty-main')).toHaveText('The list is empty');
    await expect(input(page)).toBeHidden();
    await expect(page.getByTestId('roster-sort')).toBeHidden();
  });
});

const word = (page: Page, stack: string) => row(page, stack).getByTestId('stack-state');
const openStacks = async (page: Page, base: string) => {
  await page.goto(`${base}/`);
  await stacksBtn(page).click();
};
const unhealthyWeb = [{ Service: 'web', State: 'running', Health: 'unhealthy' }];

// UR26 — a healthy row is one word and a count, without a second line.
test('UR26: a healthy row shows one word and a count', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(word(page, 'api')).toHaveText('healthy');
  await expect(row(page, 'api').getByTestId('health-pill')).toHaveText('1 of 1');
  await expect(row(page, 'api').getByTestId('health-pill')).toHaveAttribute('title', 'api: healthy');
  await expect(row(page, 'api').getByTestId('stack-sentence')).toHaveCount(0);
  await expect(word(page, 'wip')).toHaveText('parked');
  await expect(row(page, 'wip').getByTestId('health-pill')).toHaveCount(0);
});

// UR27 — trouble adds one sentence.
test('UR27: an unhealthy row shows a sentence', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(word(page, 'web')).toHaveText('healthy');
  skipper.setStackHealth('web', unhealthyWeb);
  await expect(word(page, 'web')).toHaveText('not healthy');
  await expect(row(page, 'web').getByTestId('stack-sentence')).toHaveText('1 of 1 containers are not healthy: web.');
  await expect(row(page, 'web').getByTestId('health-pill')).toHaveText('0 of 1');
  await expect(row(page, 'web')).toHaveAttribute('data-health', 'unhealthy');
});

// UR28 — the word follows health snapshots in place.
test('UR28: the word follows the health live', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(word(page, 'web')).toHaveAttribute('data-state', 'healthy');
  skipper.setStackHealth('web', unhealthyWeb);
  await expect(word(page, 'web')).toHaveAttribute('data-state', 'not healthy');
  skipper.setStackHealth('web', [{ Service: 'web', State: 'running', Health: 'healthy' }]);
  await expect(word(page, 'web')).toHaveAttribute('data-state', 'healthy');
  await expect(row(page, 'web').getByTestId('stack-sentence')).toHaveCount(0);
});

// UR29 — nothing inside a row is a control: a tap on the commit id is a tap on the row.
test('UR29: a tap on the commit id opens the detail and leaves the page', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  // The startup run records no commit; a pushed change gives the row one.
  const deploys = page.locator('[data-testid="deploy-row"][data-stack="api"][data-status="success"]');
  await expect(deploys).toHaveCount(1);
  skipper.setStackImage('api', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(deploys).toHaveCount(2);
  await expect(row(page, 'api').locator('.roster-sha')).toHaveText(/^[0-9a-f]{7}$/);
  await expect(row(page, 'api').locator('a, button')).toHaveCount(0);
  await row(page, 'api').locator('.roster-sha').click();
  await expect(page.getByTestId('detail-panel')).toHaveAttribute('data-stack', 'api');
  expect(page.url().startsWith(skipper.baseURL)).toBe(true);
});

// UR30 — the word follows the autosync override.
test('UR30: pausing a stack turns its word to paused', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(word(page, 'api')).toHaveText('healthy');
  expect(await skipper.postAutosync('api', false)).toBe(200);
  await expect(word(page, 'api')).toHaveText('paused');
  await expect(row(page, 'api').getByTestId('stack-sentence')).toHaveText('Paused. No change is waiting.');
});

const peerHealthy = { status: 'healthy', services: [{ name: 'app', state: 'running', status: 'healthy' }] };

test.describe('rows of a peer', () => {
  test.use({
    startOptions: {
      stacks: ['a'],
      hostName: 'host-a',
      peers: [
        {
          name: 'host-b',
          snapshot: {
            stacks: {
              roster: [
                { name: 'aa', last_status: 'success', deviation: { items: [{ service: 'app' }] } },
                { name: 'bb', last_status: 'success' },
                {
                  name: 'a-stack-with-a-rather-long-name',
                  last_status: 'failed',
                  held: { status: 'failed', commit: 'abeb8e2b11', attempts: 3 },
                },
              ],
            },
            health: {
              stacks: { aa: peerHealthy, bb: peerHealthy, 'a-stack-with-a-rather-long-name': peerHealthy },
            },
          },
        },
      ],
    },
  });

  // UR31 — a peer that cannot be asked any more reads last known.
  test('UR31: a peer that is not reachable reads last known', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    await expect(word(page, 'aa')).toHaveText('healthy');
    // One evaluate: the next peers snapshot replaces the state.
    const seen = await page.evaluate(() => {
      type Peer = { reachable: boolean; stale: boolean };
      type Shell = { state: { peersSnap: { peers: Peer[] } }; roster: { refreshPeerRosterRows(): void } };
      const app = (window as unknown as { App: Shell }).App;
      app.state.peersSnap.peers[0].reachable = false;
      app.state.peersSnap.peers[0].stale = true;
      app.roster.refreshPeerRosterRows();
      const rowEl = document.querySelector('[data-testid="roster-row"][data-stack="aa"]')!;
      return {
        state: rowEl.querySelector('[data-testid="stack-state"]')!.getAttribute('data-state'),
        marks: rowEl.querySelectorAll('[data-testid="stack-mark"]').length,
      };
    });
    expect(seen).toEqual({ state: 'last known', marks: 0 });
  });

  // UR32 — a difference from Git costs a mark, never height.
  test('UR32: a row that differs from Git carries a mark and keeps its height', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    await expect(row(page, 'aa').getByTestId('stack-mark')).toHaveText('≠ Git');
    await expect(row(page, 'bb').getByTestId('stack-mark')).toHaveCount(0);
    await expect(row(page, 'aa').getByTestId('stack-sentence')).toHaveCount(0);
    const height = (stack: string) => row(page, stack).evaluate((el: HTMLElement) => el.clientHeight);
    for (const size of [{ width: 1280, height: 900 }, { width: 744, height: 1133 }, { width: 360, height: 800 }]) {
      await page.setViewportSize(size);
      await expectLayout(page, size.width);
      expect(await height('aa'), `${size.width}px`).toBe(await height('bb'));
    }
  });

  // UR33 — a long sentence wraps; nothing scrolls sideways or leaves the viewport.
  test('UR33: a long sentence wraps and nothing scrolls sideways', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    const long = row(page, 'a-stack-with-a-rather-long-name');
    await expect(long.getByTestId('stack-sentence')).toHaveText(
      'The update could not start after 3 tries. Nothing was changed; the old version keeps running.',
    );
    await expect(long.getByTestId('held-chip')).toHaveText('held');
    const sizes = [
      { width: 320, height: 640 },
      { width: 360, height: 800 },
      { width: 390, height: 844 },
      { width: 1194, height: 834 },
    ];
    for (const size of sizes) {
      await page.setViewportSize(size);
      await expectLayout(page, size.width);
      const fit = await page.evaluate(() => {
        const root = document.documentElement;
        const sentence = document.querySelector<HTMLElement>(
          '[data-stack="a-stack-with-a-rather-long-name"] [data-testid="stack-sentence"]',
        )!;
        return {
          overflow: root.scrollWidth - root.clientWidth,
          outside: [...document.querySelectorAll('#stacks-view *')]
            .filter((el) => el.getBoundingClientRect().right > root.clientWidth + 0.5)
            .map((el) => el.className),
          clipped: sentence.scrollWidth - sentence.clientWidth,
        };
      });
      expect(fit, `${size.width}px`).toEqual({ overflow: 0, outside: [], clipped: 0 });
    }
  });
});

test.describe('rows on touch screens', () => {
  test.use({ hasTouch: true, viewport: { width: 1194, height: 834 } });

  // UR34 — the whole row is the tap target.
  test('UR34: a row is at least 56px high on a touch screen', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    await expect(word(page, 'api')).toHaveText('healthy');
    for (const stack of ['api', 'web', 'wip']) {
      expect(await row(page, stack).evaluate((el: HTMLElement) => el.offsetHeight), stack).toBeGreaterThanOrEqual(56);
    }
  });
});

const box = async (target: import('@playwright/test').Locator) => (await target.boundingBox())!;
const headerCells = (page: Page) => page.locator('.roster-list-header > span').filter({ visible: true });
const CELLS = ['.roster-stack', '.roster-host', '.roster-state', '.roster-health', '.col-version', '.roster-update', '.roster-last'];
const HEADERS = ['Stack', 'Host', 'State', 'Health', 'Version', 'Update', 'Last deploy'];
// The layout class follows a resize by one event: wait for it before measuring.
const expectLayout = (page: Page, width: number) =>
  expect(page.getByTestId('roster-list')).toHaveClass(width < 1000 ? /two-line/ : /^(?!.*two-line)/);

test.describe('seven columns', () => {
  const peer = (name: string) => ({
    name,
    snapshot: {
      stacks: { roster: [{ name: `${name}-app`, last_status: 'success' }] },
      health: { stacks: { [`${name}-app`]: peerHealthy } },
    },
  });
  test.use({
    viewport: { width: 1440, height: 900 },
    startOptions: {
      stacks: ['a'],
      hostName: 'host-a',
      healthPoll: 1,
      initialHealth: { a: [{ Service: 'a', State: 'running', Health: 'healthy' }] },
      peers: [peer('host-b'), peer('host-c')],
    },
  });

  // UR36 — the header and every row share one grid.
  test('UR36: seven named columns at 1440 px', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    await expect(rows(page)).toHaveCount(3);
    await expect(headerCells(page)).toHaveText(HEADERS);
    // One in-page read: a peers refresh replaces the peer rows between separate reads.
    const off = await page.evaluate((cells) => {
      const x = (el: Element) => el.getBoundingClientRect().x;
      const heads = [...document.querySelectorAll('.roster-list-header > span')];
      return ['a', 'host-c-app'].flatMap((stack) =>
        cells.map((cell, i) => Math.abs(x(document.querySelector(`[data-testid="roster-row"][data-stack="${stack}"] ${cell}`)!) - x(heads[i]))),
      );
    }, CELLS);
    expect(off).toHaveLength(14);
    expect(Math.max(...off)).toBeLessThanOrEqual(1);
  });

  // UR37 — one selected host needs no Host column.
  test('UR37: the Host column goes when one host is selected', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    await expect(row(page, 'a').locator('.roster-host')).toBeVisible();
    await openHostsDrawer(page);
    for (const host of ['host-b', 'host-c']) {
      await page.locator(`[data-testid="host-row"][data-host="${host}"]`).click();
    }
    await expect(rows(page).filter({ visible: true })).toHaveCount(1);
    await expect(headerCells(page)).toHaveText(HEADERS.filter((h) => h !== 'Host'));
    await expect(row(page, 'a').locator('.roster-host')).toBeHidden();
  });

  // UR42 — beside an open detail the list is the narrow layout.
  test('UR42: the list beside an open detail has two lines and no header', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    await expect(headerCells(page)).toHaveCount(7);
    await row(page, 'a').click();
    await expect(page.getByTestId('detail-panel')).toBeVisible();
    await expect(page.locator('.roster-list-header')).toBeHidden();
    await expect(row(page, 'a').getByTestId('status-badge')).toBeHidden();
    await expect(row(page, 'a').getByTestId('health-pill')).toBeVisible(); // health arrives after the roster
    const name = await box(row(page, 'a').locator('.roster-name'));
    const health = await box(row(page, 'a').locator('.roster-health')); // the pill is replaced on every poll
    expect(health.y).toBeGreaterThanOrEqual(name.y + name.height);
    await page.getByTestId('detail-close').click();
    await expect(headerCells(page)).toHaveCount(7);
  });
});

test.describe('the desktop row', () => {
  test.use({ viewport: { width: 1440, height: 900 } });

  // UR38 — one host, one line.
  test('UR38: a healthy row is one line of 40 px at 1440 px, without a Host column', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    await expect(word(page, 'api')).toHaveText('healthy');
    await expect(row(page, 'api').getByTestId('health-pill')).toHaveText('1 of 1');
    await expect(headerCells(page)).toHaveText(HEADERS.filter((h) => h !== 'Host'));
    await expect(row(page, 'api').locator('.roster-host')).toBeHidden();
    const { height } = await box(row(page, 'api'));
    expect(height).toBeGreaterThanOrEqual(38);
    expect(height).toBeLessThanOrEqual(44);
  });
});

test.describe('the phone list', () => {
  test.use({ viewport: { width: 390, height: 844 } });

  // UR39 — name and state share line one.
  test('UR39: two lines and no header at 390 px', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    await expect(word(page, 'api')).toHaveText('healthy');
    await expect(page.locator('.roster-list-header')).toBeHidden();
    const name = await box(row(page, 'api').locator('.roster-name'));
    const state = await box(word(page, 'api'));
    expect(state.x).toBeGreaterThanOrEqual(name.x + name.width);
    expect(state.y).toBeLessThan(name.y + name.height);
    expect(state.y + state.height).toBeGreaterThan(name.y);
    const health = await box(row(page, 'api').getByTestId('health-pill'));
    expect(health.y).toBeGreaterThanOrEqual(name.y + name.height);
    const when = await box(row(page, 'api').locator('.roster-when'));
    expect(when.x).toBeGreaterThan(health.x + health.width);
    await expect(row(page, 'api').getByTestId('status-badge')).toBeHidden();
    await expect(row(page, 'api').locator('.roster-sha')).toBeHidden();
  });
});

const LONG_STACK = 'a-stack-name-that-is-forty-characters-ab';
const LONG_TAG = '2026.12.24-rc1-with-a-very-long-build-suffix-0123456789abcdef';

test.describe('the narrowest phone', () => {
  test.use({
    viewport: { width: 320, height: 640 },
    startOptions: {
      stacks: [LONG_STACK],
      healthPoll: 1,
      initialHealth: {
        [LONG_STACK]: [
          { Service: 'app', Image: `registry.example.test/org/app:${LONG_TAG}`, State: 'running', Health: 'healthy' },
        ],
      },
    },
  });

  // UR40 — long machine text gives way inside its cell.
  test('UR40: nothing scrolls sideways at 320 px with a long stack name and image tag', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    await expect(row(page, LONG_STACK).getByTestId('roster-version')).toContainText('2026.12.24');
    for (const width of [320, 412]) {
      await page.setViewportSize({ width, height: 915 });
      await expectLayout(page, width);
      const fit = await page.evaluate(() => {
        const root = document.documentElement;
        return {
          overflow: root.scrollWidth - root.clientWidth,
          outside: [...document.querySelectorAll('#stacks-view *')]
            .filter((el) => el.getBoundingClientRect().right > root.clientWidth + 0.5)
            .map((el) => el.className),
        };
      });
      expect(fit, `${width}px`).toEqual({ overflow: 0, outside: [] });
    }
  });
});

test.describe('an update on a row', () => {
  test.use({
    viewport: { width: 1440, height: 900 },
    startOptions: {
      stacks: ['db'],
      healthPoll: 1,
      initialCompose: { db: 'services:\n  postgres:\n    image: {{registry}}/postgres:1.4.0\n' },
      initialHealth: {
        db: [{ Service: 'postgres', Image: '{{registry}}/postgres:1.4.0', State: 'running', Health: 'healthy' }],
      },
      updateCheck: { tags: { postgres: ['1.4.0', '1.5.0'] } },
    },
  });

  // UR41 — the size of an update is a word in its own cell.
  test('UR41: an update shows its size in a word', async ({ page, skipper }) => {
    await openStacks(page, skipper.baseURL);
    const update = row(page, 'db').getByTestId('stack-update');
    await expect(update).toHaveText('minor 1.5.0');
    await expect(update).toHaveAttribute('data-level', 'minor');
    await expect(update).toHaveAttribute('title', 'postgres: minor 1.5.0');
    await expect(row(page, 'db').getByTestId('roster-version').locator('.td-cur')).toHaveText('1.4.0');
    await expect(row(page, 'db').getByTestId('roster-version').locator('.td-upd')).toHaveCount(0);
  });
});

// How far each part of the Last deploy cell is cut off, by its own box or by the cell's.
const cutOff = (cell: import('@playwright/test').Locator, parts: string[]) =>
  cell.evaluate((last, selectors) => {
    const edge = last.getBoundingClientRect().right;
    return selectors.map((selector) => {
      const el = last.querySelector(selector)!;
      return Math.max(el.scrollWidth - el.clientWidth, Math.floor(el.getBoundingClientRect().right - edge));
    });
  }, parts);

test.describe('a rolled back row in the narrowest table', () => {
  test.use({
    viewport: { width: 1000, height: 800 },
    startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '2' } },
  });

  // UR43 — the Last deploy cell wraps rather than cuts.
  test('UR43: badge, absolute time and commit are fully readable at 1000 px', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    const badge = row(page, 'web').getByTestId('status-badge');
    await expect(badge).toHaveText('success');
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(badge).toHaveText('rolled back');
    await moreBtn(page).click();
    await page.getByTestId('time-mode').click();
    await page.keyboard.press('Escape');
    await expect(row(page, 'web').locator('.roster-when')).toContainText(':');
    await expect(page.locator('.roster-list-header')).toBeVisible();
    const parts = ['[data-testid="status-badge"]', '.roster-when', '.roster-sha'];
    expect(await cutOff(row(page, 'web').locator('.roster-last'), parts)).toEqual([0, 0, 0]);

    await page.setViewportSize({ width: 999, height: 800 });
    await expectLayout(page, 999);
    await expect(page.locator('.roster-list-header')).toBeHidden();
  });
});

test.describe('a running hook in the narrowest table', () => {
  test.use({
    viewport: { width: 1000, height: 800 },
    startOptions: {
      stacks: ['web'],
      discovery: {
        repoConfig: `stacks:
  web:
    hooks:
      pre_deploy:
        - 'while [ ! -f "$SKIPPER_E2E_HOOK_HOLD" ]; do sleep 0.05; done'
`,
      },
      readiness: 'listening',
    },
  });

  // UR44 — the phase of a running hook stays in its cell.
  test('UR44: the running hook phase stays inside its cell at 1000 px', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    const last = row(page, 'web').locator('.roster-last');
    await expect(last.getByTestId('hook-phase')).toContainText('pre_deploy hook');
    expect(await cutOff(last, ['[data-testid="status-badge"]'])).toEqual([0]);
    // By its box alone: the log button's tap target widens scrollWidth without cutting anything.
    const [cell, phase] = [await box(last), await box(last.getByTestId('hook-phase'))];
    expect(phase.x + phase.width).toBeLessThanOrEqual(cell.x + cell.width);
    skipper.releaseHook();
  });
});

const differs = {
  deviation: { items: [{ service: 'app', kind: 'image', deployed: 'nginx:1.27', running: 'nginx:1.25' }] },
};

test.describe('Changed on host', () => {
  test.use({ rosterPatch: { web: differs } });

  test('UR47: the chip Changed on host shows the stacks that differ and its count', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await expect(chip(page, 'changed')).toHaveAccessibleName('Changed on host, 1 stack');
    await chip(page, 'changed').click();
    await expect(visibleRows(page)).toHaveCount(1);
    await expect(row(page, 'web')).toBeVisible();
    await chip(page, 'all').click();
    await input(page).fill('changed');
    await expect(visibleRows(page)).toHaveCount(1);
    await expect(row(page, 'web')).toBeVisible();
    for (const size of [
      { width: 360, height: 800 },
      { width: 390, height: 844 },
      { width: 1194, height: 834 },
    ]) {
      await page.setViewportSize(size);
      // Below 1000 px the chip is in the Filter sheet.
      if (size.width < 1000) {
        await expect(chip(page, 'changed')).toBeHidden();
        await page.locator('[data-testid="filter-open"][data-view="stacks"]').click();
        await expect(page.locator('[data-testid="filter-sheet-chips"] [data-chip="changed"]')).toBeVisible();
        await page.getByTestId('filter-done').click();
      } else {
        await expect(chip(page, 'changed')).toBeVisible();
      }
      const over = await page.evaluate(() => {
        const doc = document.documentElement;
        return {
          page: doc.scrollWidth - doc.clientWidth,
          past: [...document.querySelectorAll('[data-testid="stacks-view"] *')]
            // Visually hidden text is clipped to a pixel.
            .filter((el) => !el.closest('.visually-hidden') && el.getBoundingClientRect().right > doc.clientWidth + 0.5)
            .map((el) => el.className),
        };
      });
      expect(over, `${size.width}x${size.height}`).toEqual({ page: 0, past: [] });
    }
  });
});

test('UR48: the chip Changed on host is hidden when no stack differs', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(chip(page, 'all')).toBeVisible();
  await expect(chip(page, 'changed')).toHaveCount(0);
});
