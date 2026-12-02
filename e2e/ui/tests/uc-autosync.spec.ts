import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';
import { visualSnapshot } from '../fixtures/snapshot';

// Maske C: Autosync-Drawer. See docs/dev/e2e-tests.md §4.4.

// UC1 — `autosync-btn` shows global state (`data-global`) from the live `autosync` SSE event, not localStorage; flipped via the API from a separate client.
test.describe('UC1: header state', () => {
  const autosyncBtn = (page: Page) => page.locator('[data-testid="autosync-btn"]');

  test('the header control mirrors global autosync from the SSE event, across reload', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(autosyncBtn(page)).toHaveAttribute('data-global', 'true');

    expect(await skipper.postAutosync('', false)).toBe(200);
    await expect(autosyncBtn(page)).toHaveAttribute('data-global', 'false');

    // A reload restores it from the server snapshot, not the browser.
    await page.reload();
    await expect(autosyncBtn(page)).toHaveAttribute('data-global', 'false');

    expect(await skipper.postAutosync('', true)).toBe(200);
    await expect(autosyncBtn(page)).toHaveAttribute('data-global', 'true');
  });
});

// UC2 — the `pending-pill` is hidden when nothing is queued, shows the count after a paused push, and hides once resume drains the queue.
test.describe('UC2: pending pill', () => {
  const pendingPill = (page: Page) => page.locator('[data-testid="pending-pill"]');

  test('the pending pill shows the queued count while paused and hides on drain', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(pendingPill(page)).toBeHidden();

    expect(await skipper.postAutosync('', false)).toBe(200);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(pendingPill(page)).toBeVisible();
    await expect(pendingPill(page)).toHaveText('1');

    expect(await skipper.postAutosync('', true)).toBe(200);
    await expect(pendingPill(page)).toBeHidden();
  });
});

// Shared drawer locators for the toggle-interaction cases.
const autosyncBtn = (page: Page) => page.locator('[data-testid="autosync-btn"]');
const globalSwitch = (page: Page) => page.locator('[data-testid="global-switch"]');
const stackSwitch = (page: Page, name: string) =>
  page.locator(`[data-testid="stack-switch"][data-stack="${name}"]`);
const stackItem = (page: Page, name: string) =>
  page.locator(`[data-testid="stack-item"][data-stack="${name}"]`);
const autosyncDrawer = (page: Page) => page.locator('[data-testid="autosync-drawer"]');

/** openDrawer opens the drawer and waits for `data-ready` (first `autosync` snapshot); before that the global switch is inert (UC14). */
async function openDrawer(page: Page) {
  await autosyncBtn(page).click();
  await expect(autosyncDrawer(page)).toHaveAttribute('data-ready', 'true');
  // The open transition animates max-height; a transient scrollbar re-wraps text and moves switches, so wait for data-settled (transitionend).
  await expect(autosyncDrawer(page)).toHaveAttribute('data-settled', 'true');
}

// UC3 — `autosync-btn` opens the drawer; Esc and an outside click close it; aria-expanded mirrors the state.
test.describe('UC3: drawer open/close', () => {
  test('clicking opens the drawer; Esc and an outside click close it', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(autosyncDrawer(page)).toBeHidden();
    await expect(autosyncBtn(page)).toHaveAttribute('aria-expanded', 'false');

    await autosyncBtn(page).click();
    await expect(autosyncDrawer(page)).toBeVisible();
    await expect(autosyncBtn(page)).toHaveAttribute('aria-expanded', 'true');

    await page.keyboard.press('Escape');
    await expect(autosyncDrawer(page)).toBeHidden();
    await expect(autosyncBtn(page)).toHaveAttribute('aria-expanded', 'false');

    await autosyncBtn(page).click();
    await expect(autosyncDrawer(page)).toBeVisible();
    await page.mouse.click(10, 400); // far from the top-right drawer/button
    await expect(autosyncDrawer(page)).toBeHidden();
    await expect(autosyncBtn(page)).toHaveAttribute('aria-expanded', 'false');
  });
});

const queueItem = (page: Page, name: string) =>
  page.locator(`[data-testid="queue-item"][data-stack="${name}"]`);
const stackFilter = (page: Page) => page.locator('[data-testid="stack-filter"]');
const stackFilterClear = (page: Page) => page.locator('[data-testid="stack-filter-clear"]');
const webDeployRow = (page: Page, status: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="web"][data-status="${status}"]`);

// UC4 — the drawer's `global-switch` posts the global toggle; click→POST→SSE→DOM flips switch and header, and a reload proves the POST landed.
test.describe('UC4: global switch', () => {
  test('toggling posts global scope and the header mirrors it, across reload', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);

    await expect(globalSwitch(page)).toHaveAttribute('aria-checked', 'true');
    await expect(autosyncBtn(page)).toHaveAttribute('data-global', 'true');

    await globalSwitch(page).click();
    await expect(globalSwitch(page)).toHaveAttribute('aria-checked', 'false');
    await expect(autosyncBtn(page)).toHaveAttribute('data-global', 'false');

    // The POST reached the server: a reload restores `off` from its snapshot.
    await page.reload();
    await expect(autosyncBtn(page)).toHaveAttribute('data-global', 'false');

    await openDrawer(page);
    await globalSwitch(page).click();
    await expect(autosyncBtn(page)).toHaveAttribute('data-global', 'true');
  });
});

// UC5 — a `stack-switch` posts the stack scope; the paused state survives closing and reopening the drawer (re-read from the server).
test.describe('UC5: per-stack switch', () => {
  test('toggling posts stack scope and the state survives a drawer reopen', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);

    const web = stackSwitch(page, 'web');
    await expect(web).toHaveAttribute('aria-checked', 'true');

    await web.click();
    await expect(web).toHaveAttribute('aria-checked', 'false');

    await page.keyboard.press('Escape');
    await expect(autosyncDrawer(page)).toBeHidden();
    await openDrawer(page);
    await expect(stackSwitch(page, 'web')).toHaveAttribute('aria-checked', 'false');
  });
});

// UC6 — pausing and pushing to two stacks gives one `queue-item` per pending stack in deploy order, with `qpos`, reason chip, file count and wait.
test.describe('UC6: queued list', () => {
  test.use({ startOptions: { stacks: ['web', 'api'] } });

  test('queued stacks render in order with position, reason, file count, and wait', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);

    expect(await skipper.postAutosync('', false)).toBe(200);
    skipper.setStackImage('web', '1.26');
    skipper.setStackImage('api', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    await openDrawer(page);
    await expect(queueItem(page, 'web')).toBeVisible();
    await expect(queueItem(page, 'api')).toBeVisible();

    // Positions are 1 and 2 in DOM order, without coupling to which stack sorts first.
    const positions = await page
      .locator('[data-testid="queue-item"] .qpos')
      .evaluateAll((els) => els.map((e) => e.textContent?.trim()));
    expect(positions).toEqual(['1', '2']);

    // The wait cell's value is time-dependent, so only its presence is asserted.
    await expect(queueItem(page, 'web').locator('.reason-global')).toHaveText('global');
    await expect(queueItem(page, 'web')).toContainText('1 file');
    await expect(queueItem(page, 'web').locator('[data-testid="wait-cell"]')).toBeVisible();

    // Snapshot: drawer with its ordered queue (§5 anchor), wait cells masked (variable time).
    await visualSnapshot(autosyncDrawer(page), 'autosync-drawer.png', {
      mask: [page.locator('[data-testid="wait-cell"]')],
    });
  });
});

// UC7 — typing narrows the list by case-insensitive substring; the clear button restores it; Esc clears a non-empty field first, then closes the drawer.
test.describe('UC7: stack filter', () => {
  test.use({ startOptions: { stacks: ['web', 'api', 'db'] } });

  test('filters by substring, clears, and Esc clears before closing', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);

    await expect(stackItem(page, 'web')).toBeVisible();
    await expect(stackItem(page, 'api')).toBeVisible();
    await expect(stackItem(page, 'db')).toBeVisible();
    await expect(stackFilterClear(page)).toBeHidden();

    await stackFilter(page).fill('AP');
    await expect(stackItem(page, 'api')).toBeVisible();
    await expect(stackItem(page, 'web')).toHaveCount(0);
    await expect(stackItem(page, 'db')).toHaveCount(0);
    await expect(stackFilterClear(page)).toBeVisible();

    await stackFilter(page).fill('zzz');
    await expect(stackItem(page, 'web')).toHaveCount(0);
    await expect(stackItem(page, 'api')).toHaveCount(0);
    await expect(stackItem(page, 'db')).toHaveCount(0);

    await stackFilterClear(page).click();
    await expect(stackItem(page, 'web')).toBeVisible();
    await expect(stackItem(page, 'db')).toBeVisible();
    await expect(stackFilterClear(page)).toBeHidden();

    await stackFilter(page).fill('web');
    await stackFilter(page).press('Escape');
    await expect(stackFilter(page)).toHaveValue('');
    await expect(autosyncDrawer(page)).toBeVisible();
    await stackFilter(page).press('Escape');
    await expect(autosyncDrawer(page)).toBeHidden();
  });
});

// UC8 — disabling autosync runs no deploy; enabling drains the queue (second `up`, pill empties), proven by the stub-docker `up` count.
test.describe('UC8: enable drains, disable does not', () => {
  const pendingPill = (page: Page) => page.locator('[data-testid="pending-pill"]');

  test('enabling runs the queued deploy; disabling runs none', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    expect(skipper.dockerUps('web')).toBe(1);
    expect(await skipper.postAutosync('', false)).toBe(200);
    expect(skipper.dockerUps('web')).toBe(1);

    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(pendingPill(page)).toBeVisible();
    expect(skipper.dockerUps('web')).toBe(1);

    expect(await skipper.postAutosync('', true)).toBe(200);
    await expect.poll(() => skipper.dockerUps('web')).toBe(2);
    await expect(pendingPill(page)).toBeHidden();
  });
});

// UC9 — a `queued` event renders a deploy-row with the `queued` badge and an `autosync paused …` cause; resume supersedes it with a success row (Mask C twin of UA11).
test.describe('UC9: queued row + cause', () => {
  test('a paused change renders a queued badge + cause line, superseded on resume', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(webDeployRow(page, 'success')).toHaveCount(1); // startup settled

    expect(await skipper.postAutosync('', false)).toBe(200);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    await expect(webDeployRow(page, 'queued')).toHaveCount(1);
    await expect(webDeployRow(page, 'queued').locator('[data-testid="status-badge"]')).toHaveText(
      'queued',
    );
    // The reason arrives with the `queue` snapshot, unordered against the `queued` event; the UI refreshes the line when it lands, and the web-first assertion polls through it.
    await expect(webDeployRow(page, 'queued').locator('[data-testid="cause-line"]')).toHaveText(
      'autosync paused for every stack',
    );

    expect(await skipper.postAutosync('', true)).toBe(200);
    await expect(webDeployRow(page, 'success')).toHaveCount(2);
    await expect(webDeployRow(page, 'queued')).toHaveCount(0);
  });
});

// UC10 — a per-stack UI override is an exception, not a pin (ADR-0019): pause then resume leaves no override, so a later global-off pauses the stack too.
test.describe('UC10: re-enable does not pin', () => {
  test('pausing then resuming a stack leaves no sticky override', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);

    const web = stackSwitch(page, 'web');
    await expect(web).toHaveAttribute('aria-checked', 'true');

    await web.click();
    await expect(web).toHaveAttribute('aria-checked', 'false');
    await web.click();
    await expect(web).toHaveAttribute('aria-checked', 'true');

    // If the resume had pinned an explicit override, web would stay syncing.
    await globalSwitch(page).click();
    await expect(globalSwitch(page)).toHaveAttribute('aria-checked', 'false');
    await expect(web).toHaveAttribute('aria-checked', 'false');
  });
});

// UC11 — a UI pause does not survive a global off→on cycle: it collapses against the current baseline (ADR-0019); durable pauses belong in `skipper.yml`.
test.describe('UC11: UI pause does not survive a global cycle', () => {
  test('a stack paused via the UI resumes after global off then on', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);

    const web = stackSwitch(page, 'web');
    await web.click(); // pause web
    await expect(web).toHaveAttribute('aria-checked', 'false');

    const global = globalSwitch(page);
    await global.click(); // global off
    await expect(global).toHaveAttribute('aria-checked', 'false');
    await global.click(); // global back on
    await expect(global).toHaveAttribute('aria-checked', 'true');

    await expect(web).toHaveAttribute('aria-checked', 'true');
  });
});

// UC12 — toggling a filtered stack targets the right stack and keeps the query; a global flip re-renders the filtered list live; the collapse holds through the filter.
test.describe('UC12: collapse through the stack filter', () => {
  test.use({ startOptions: { stacks: ['web', 'api', 'db'] } });

  test('toggling a filtered stack preserves the filter and collapses correctly', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);

    await expect(stackItem(page, 'web')).toBeVisible();
    await expect(stackItem(page, 'api')).toBeVisible();
    await expect(stackItem(page, 'db')).toBeVisible();

    await page.locator('[data-testid="stack-filter"]').fill('api');
    await expect(stackItem(page, 'api')).toBeVisible();
    await expect(stackItem(page, 'web')).toHaveCount(0);
    await expect(stackItem(page, 'db')).toHaveCount(0);

    await stackSwitch(page, 'api').click();
    await expect(stackSwitch(page, 'api')).toHaveAttribute('aria-checked', 'false');
    await expect(stackItem(page, 'web')).toHaveCount(0);
    await expect(stackItem(page, 'db')).toHaveCount(0);

    expect(await skipper.postAutosync('', false)).toBe(200);
    await expect(autosyncBtn(page)).toHaveAttribute('data-global', 'false');
    await expect(stackItem(page, 'api')).toBeVisible();
    await expect(stackItem(page, 'web')).toHaveCount(0);

    await page.locator('[data-testid="stack-filter-clear"]').click();
    await expect(stackSwitch(page, 'web')).toHaveAttribute('aria-checked', 'false');
    await expect(stackSwitch(page, 'api')).toHaveAttribute('aria-checked', 'false');
    await expect(stackSwitch(page, 'db')).toHaveAttribute('aria-checked', 'false');

    // Its UI pause collapsed while global was off, so it is not a pinned exception.
    expect(await skipper.postAutosync('', true)).toBe(200);
    await expect(stackSwitch(page, 'web')).toHaveAttribute('aria-checked', 'true');
    await expect(stackSwitch(page, 'api')).toHaveAttribute('aria-checked', 'true');
    await expect(stackSwitch(page, 'db')).toHaveAttribute('aria-checked', 'true');
  });
});

// UC13 — a late snapshot never overwrites a newer one: ordering comes from the snapshot's monotonic `version`, not arrival (docs/dev/autosync-spec.md).
// The reversal is forced: the POST reaches the server but its response is held until a newer state is applied in the DOM; releasing it must be dropped.
test.describe('UC13: a late snapshot never overwrites a newer one', () => {
  test('a delayed POST response is dropped when newer state already landed', async ({
    page,
    skipper,
  }) => {
    let release = () => {};
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });

    let holdNext = true;
    await page.route('**/api/autosync', async (route) => {
      if (route.request().method() !== 'POST' || !holdNext) return route.continue();
      holdNext = false;
      const response = await route.fetch(); // the server mutates and broadcasts now
      await held;
      await route.fulfill({ response });
    });

    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);
    await expect(globalSwitch(page)).toHaveAttribute('aria-checked', 'true');

    // Click global off: its response is held, the SSE broadcast paints the switch off (version 1).
    await globalSwitch(page).click();
    await expect(globalSwitch(page)).toHaveAttribute('aria-checked', 'false');

    // A separate client turns global back on — version 2, applied over SSE.
    expect(await skipper.postAutosync('', true)).toBe(200);
    await expect(globalSwitch(page)).toHaveAttribute('aria-checked', 'true');

    // "Switch did not move" is an absence: asserting it right after delivery passes before the page handled the payload, so wait for the drop announcement, emitted in the step that would repaint.
    const dropped = page.waitForEvent('console', (m) =>
      m.text().includes('autosync: dropped a stale snapshot'),
    );
    release();
    await dropped;

    await expect(autosyncBtn(page)).toHaveAttribute('data-global', 'true');
    await expect(globalSwitch(page)).toHaveAttribute('aria-checked', 'true');
  });
});

// UC14 — the drawer never acts on state it lacks: until the first snapshot it is `data-ready="false"`/aria-disabled and the click waits instead of vanishing; the stream is stalled to hold that window.
test.describe('UC14: the drawer waits for server state', () => {
  test('the global switch is inert until the first snapshot, then takes the click', async ({
    page,
    skipper,
  }) => {
    let release = () => {};
    const stalled = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route('**/api/events', async (route) => {
      await stalled;
      await route.continue();
    });

    await page.goto(`${skipper.baseURL}/`);
    await autosyncBtn(page).click();
    await expect(autosyncDrawer(page)).toBeVisible();

    await expect(autosyncDrawer(page)).toHaveAttribute('data-ready', 'false');
    await expect(globalSwitch(page)).toHaveAttribute('aria-disabled', 'true');

    // The click must not be swallowed: it waits for the control to arm.
    const clicked = globalSwitch(page).click();
    release();
    await clicked;

    await expect(autosyncDrawer(page)).toHaveAttribute('data-ready', 'true');
    await expect(globalSwitch(page)).not.toHaveAttribute('aria-disabled', 'true');
    await expect(globalSwitch(page)).toHaveAttribute('aria-checked', 'false');
    await expect(autosyncBtn(page)).toHaveAttribute('data-global', 'false');
  });
});

// UC15 — a snapshot must not swap a switch under the pointer: a node replaced between mousedown and mouseup loses the click, so lists are patched in place; asserted via node identity.
test.describe('UC15: a re-render keeps the switch nodes', () => {
  test.use({ startOptions: { stacks: ['web', 'api'] } });

  test('an unrelated snapshot patches the list without replacing the switch', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);

    const web = stackSwitch(page, 'web');
    await expect(web).toHaveAttribute('aria-checked', 'true');
    const node = await web.elementHandle();

    // Asserting `api` flipped proves the repaint ran, so the node check below cannot pass by being early.
    expect(await skipper.postAutosync('api', false)).toBe(200);
    await expect(stackSwitch(page, 'api')).toHaveAttribute('aria-checked', 'false');

    expect(await node!.evaluate((el) => el.isConnected)).toBe(true);

    await web.click();
    await expect(web).toHaveAttribute('aria-checked', 'false');
  });
});

// UC16 — the drawer opens at its top: a plain focus() on the global switch scrolls it past its first rows while the max-height transition clips the drawer.
// The open transition is slowed to hold that window and the assertion is taken when focus lands; `focus({ preventScroll: true })` keeps it at zero.
test.describe('UC16: the drawer opens at its top', () => {
  // Enough stacks that the drawer content is taller than the drawer, else there is no offset to get wrong.
  test.use({
    startOptions: {
      stacks: ['web', 'api', 'db', 'cache', 'queue', 'mail', 'wiki', 'vault', 'photos', 'notes'],
    },
    viewport: { width: 744, height: 620 },
  });

  test('focus lands on the global switch without scrolling the drawer', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="view-toggle"] button[data-view="logs"]').click();
    // Hold the drawer mid-open: the bug needs the scroll box shorter than the focus target's offset.
    await page.addStyleTag({ content: '.drawer { transition-duration: 3s !important; }' });

    const drawer = page.locator('[data-testid="autosync-drawer"]');
    await page.locator('[data-testid="autosync-btn"]').click();
    // Focus landing is the settled state this asserts against — not a wait.
    await expect(page.locator('[data-testid="global-switch"]')).toBeFocused();
    expect(await drawer.evaluate((el) => Math.round(el.scrollTop))).toBe(0);

    await expect(drawer).toHaveAttribute('data-settled', 'true');
    const geom = await drawer.evaluate((el) => {
      const row = el.querySelector('.global-row')!;
      return {
        scrollTop: Math.round(el.scrollTop),
        drawerTop: Math.round(el.getBoundingClientRect().top),
        rowTop: Math.round(row.getBoundingClientRect().top),
      };
    });
    expect(geom.scrollTop).toBe(0);
    expect(geom.rowTop).toBeGreaterThanOrEqual(geom.drawerTop);
  });
});

// UC17 — the drawer says its changes are temporary; a pause reads as where it was set (config vs this session).
test.describe('UC17: restart note and pause origin', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api'],
      discovery: { repoConfig: 'stacks:\n  web:\n    autosync: false\n', disabled: ['web'] },
    },
  });

  test('the note names the restart limit; chips say paused in config vs paused here', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);

    await expect(page.locator('[data-testid="autosync-drawer-note"]')).toHaveText(
      'Changes here last until skipper restarts. Set autosync in the config to keep them.',
    );
    const chip = (name: string) => stackItem(page, name).locator('.reason');
    await expect(chip('web')).toHaveText('paused in config');

    await stackSwitch(page, 'api').click();
    await expect(chip('api')).toHaveText('paused here');
    await expect(chip('web')).toHaveText('paused in config');
  });
});
