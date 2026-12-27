import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';
import { visualSnapshot } from '../fixtures/snapshot';
import { openAutosync } from '../fixtures/more';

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
  await openAutosync(page);
  await expect(autosyncDrawer(page)).toHaveAttribute('data-ready', 'true');
}

const confirmDialog = (page: Page) => page.locator('[data-testid="confirm-dialog"]');
const confirmOk = (page: Page) => page.locator('[data-testid="confirm-ok"]');
const banner = (page: Page) => page.locator('[data-testid="pause-banner"]');
const resumeButton = (page: Page) => page.locator('[data-testid="pause-banner-resume"]');
const PAUSED_TEXT = 'Autosync is paused. Pushes are collected, nothing deploys.';

/** pauseAll turns the open drawer's global switch off and confirms; the dialog closes the drawer. */
async function pauseAll(page: Page) {
  await globalSwitch(page).click();
  await confirmOk(page).click();
}

/** autosyncPosts records the bodies of every autosync write the browser sends. */
function autosyncPosts(page: Page): unknown[] {
  const posts: unknown[] = [];
  page.on('request', (r) => {
    if (r.method() === 'POST' && r.url().endsWith('/api/autosync')) posts.push(r.postDataJSON());
  });
  return posts;
}

// UC3 — `autosync-btn` opens the drawer; Esc and an outside click close it; aria-expanded mirrors the state.
test.describe('UC3: drawer open/close', () => {
  test('clicking opens the drawer; Esc and an outside click close it', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(autosyncDrawer(page)).toBeHidden();
    await expect(autosyncBtn(page)).toHaveAttribute('aria-expanded', 'false');

    await openAutosync(page);
    await expect(autosyncDrawer(page)).toBeVisible();
    await expect(autosyncBtn(page)).toHaveAttribute('aria-expanded', 'true');

    await page.keyboard.press('Escape');
    await expect(autosyncDrawer(page)).toBeHidden();
    await expect(autosyncBtn(page)).toHaveAttribute('aria-expanded', 'false');

    await openAutosync(page);
    await expect(autosyncDrawer(page)).toBeVisible();
    await page.mouse.click(10, 400); // far from the top-right drawer/button
    await expect(autosyncDrawer(page)).toBeHidden();
    await expect(autosyncBtn(page)).toHaveAttribute('aria-expanded', 'false');
  });
});

const queueItem = (page: Page, name: string) =>
  page.locator(`[data-testid="queue-item"][data-stack="${name}"]`);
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

    await pauseAll(page);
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
    await pauseAll(page);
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
    await pauseAll(page); // global off
    await expect(global).toHaveAttribute('aria-checked', 'false');
    await openDrawer(page);
    await global.click(); // global back on
    await expect(global).toHaveAttribute('aria-checked', 'true');

    await expect(web).toHaveAttribute('aria-checked', 'true');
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
    await pauseAll(page);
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
    await openAutosync(page);
    await expect(autosyncDrawer(page)).toBeVisible();

    await expect(autosyncDrawer(page)).toHaveAttribute('data-ready', 'false');
    await expect(globalSwitch(page)).toHaveAttribute('aria-disabled', 'true');

    // The click must not be swallowed: it waits for the control to arm.
    const clicked = globalSwitch(page).click();
    release();
    await clicked;
    await confirmOk(page).click();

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

    expect(await node.evaluate((el) => el.isConnected)).toBe(true);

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
    await openAutosync(page);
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

// UC18 — turning the global switch off asks first: nothing is written before the confirm button.
test.describe('UC18: pausing asks first', () => {
  test('cancel writes nothing; confirm writes once and shows the banner', async ({
    page,
    skipper,
  }) => {
    const posts = autosyncPosts(page);
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);
    await expect(banner(page)).toBeHidden();

    await globalSwitch(page).click();
    await expect(confirmDialog(page).locator('h2')).toHaveText('Pause all deploys?');
    await expect(confirmDialog(page).locator('p')).toHaveText('Autosync goes off for every stack.');
    await expect(confirmDialog(page).locator('li')).toHaveText([
      'Pushes are still received and collected, but nothing deploys.',
      'A deploy that is running right now still finishes.',
      'A banner stays on every page until you resume. The pause ends by itself when skipper restarts.',
    ]);
    await expect(confirmOk(page)).toHaveText('Pause all');
    await page.locator('[data-testid="confirm-cancel"]').click();
    await expect(confirmDialog(page)).toBeHidden();
    await expect(page.getByTestId('more-btn')).toBeFocused();
    await expect(globalSwitch(page)).toHaveAttribute('aria-checked', 'true');

    await openDrawer(page);
    await pauseAll(page);
    await expect(banner(page)).toBeVisible();
    await expect(banner(page)).toContainText(PAUSED_TEXT);
    // The cancelled click would be first in this list had it written.
    expect(posts).toEqual([{ scope: 'global', stack: '', enabled: false }]);
  });
});

// UC19 — the banner follows the server's state on every view, after a reload and when another client paused.
test.describe('UC19: the banner is on every view', () => {
  test('a pause from elsewhere shows on Deploys, Stacks and Logs and survives a reload', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(autosyncBtn(page)).toHaveAttribute('data-global', 'true');
    await expect(banner(page)).toBeHidden();

    expect(await skipper.postAutosync('', false)).toBe(200);
    for (const view of ['deploys', 'stacks', 'logs']) {
      await page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`).click();
      await expect(banner(page)).toBeVisible();
      await expect(banner(page)).toContainText(PAUSED_TEXT);
    }
    await page.reload();
    await expect(banner(page)).toContainText(PAUSED_TEXT);
  });
});

// UC20 — with nothing waiting for the global switch, Resume writes at once.
test.describe('UC20: resume without a waiting change', () => {
  test('the banner button resumes without a dialog and the banner goes', async ({
    page,
    skipper,
  }) => {
    const posts = autosyncPosts(page);
    expect(await skipper.postAutosync('', false)).toBe(200);
    await page.goto(`${skipper.baseURL}/`);
    await expect(resumeButton(page)).toHaveText('Resume…');

    await resumeButton(page).click();
    await expect(banner(page)).toBeHidden();
    await expect(confirmDialog(page)).toBeHidden();
    expect(posts).toEqual([{ scope: 'global', stack: '', enabled: true }]);
  });
});

// UC21 — with a change waiting, Resume asks and names it.
test.describe('UC21: resume with a waiting change', () => {
  test('the dialog names the stack; confirm deploys and the banner goes', async ({
    page,
    skipper,
  }) => {
    const posts = autosyncPosts(page);
    expect(await skipper.postAutosync('', false)).toBe(200);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="pending-pill"]')).toHaveText('1');

    await resumeButton(page).click();
    await page.locator('[data-testid="confirm-cancel"]').click();
    await expect(confirmDialog(page)).toBeHidden();
    await expect(resumeButton(page)).toBeFocused();

    await resumeButton(page).click();
    await expect(confirmDialog(page).locator('h2')).toHaveText('Resume all deploys?');
    await expect(confirmDialog(page).locator('p')).toHaveText(
      'Autosync goes on again for every stack that is not paused by itself.',
    );
    await expect(confirmDialog(page).locator('li')).toHaveText([
      '1 waiting change deploys at once: web.',
      'It cannot be undone from here. To go back, revert the commit in Git.',
    ]);
    await expect(confirmOk(page)).toHaveText('Resume and deploy');
    expect(posts).toEqual([]);

    await confirmOk(page).click();
    await expect(banner(page)).toBeHidden();
    await expect(page.locator('[data-testid="pending-pill"]')).toBeHidden();
    expect(posts).toEqual([{ scope: 'global', stack: '', enabled: true }]);
  });
});

// UC35 — the `stacks` state can name a waiting change before `queue` does; both resume questions still ask.
test.describe('UC35: resume while only the roster names the change', () => {
  test('the banner and the switch ask and send nothing', async ({ page, skipper }) => {
    const posts = autosyncPosts(page);
    expect(await skipper.postAutosync('', false)).toBe(200);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="pending-pill"]')).toHaveText('1');
    await page.waitForFunction(() => {
      type Shell = { state: { rosterSnap: { name: string; pending_change?: object }[] } };
      const app = (window as unknown as { App: Shell }).App;
      return app.state.rosterSnap.some((e) => e.name === 'web' && !!e.pending_change);
    });
    // The page as it is before the queue state arrives.
    await page.evaluate(() => {
      type Shell = { state: { queueSnap: { pending: object[] }; queueByStack: object } };
      const app = (window as unknown as { App: Shell }).App;
      app.state.queueSnap = { pending: [] };
      app.state.queueByStack = {};
    });

    await resumeButton(page).click();
    await expect(confirmDialog(page).locator('li').first()).toHaveText('1 waiting change deploys at once: web.');
    await page.locator('[data-testid="confirm-cancel"]').click();

    await openAutosync(page);
    await page.locator('[data-testid="stack-switch"][data-stack="web"]').click();
    await expect(confirmDialog(page).locator('h2')).toHaveText('Resume web?');
    await page.locator('[data-testid="confirm-cancel"]').click();
    expect(posts).toEqual([]);
  });
});

// Keeps the `queue` and `stacks` states from the page until it calls releaseStates.
async function holdWaitingStates(page: Page) {
  await page.addInitScript(() => {
    const held: (() => void)[] = [];
    let open = false;
    window.EventSource = class extends EventSource {
      addEventListener(type: string, listener: EventListener) {
        if (type !== 'queue' && type !== 'stacks') return super.addEventListener(type, listener);
        super.addEventListener(type, (e: Event) => {
          const run = () => listener.call(this, e);
          if (open) run();
          else held.push(run);
        });
      }
    };
    Object.assign(window, {
      releaseStates: () => {
        open = true;
        held.splice(0).forEach((run) => run());
      },
    });
  });
}

const releaseStates = (page: Page) => page.evaluate(() => (window as unknown as { releaseStates(): void }).releaseStates());

// UC36 — a Resume pressed before `queue` arrived waits for it.
test.describe('UC36: resume before the queue has loaded', () => {
  const presses = [
    {
      name: 'the banner',
      title: 'Resume all deploys?',
      press: (page: Page) => resumeButton(page).click(),
    },
    {
      name: 'the switch',
      title: 'Resume web?',
      press: async (page: Page) => {
        await openAutosync(page);
        await page.locator('[data-testid="stack-switch"][data-stack="web"]').click();
      },
    },
  ];
  for (const { name, title, press } of presses) {
    test(`${name} sends nothing and asks once the queue is there`, async ({ page, skipper }) => {
      const posts = autosyncPosts(page);
      expect(await skipper.postAutosync('', false)).toBe(200);
      skipper.setStackImage('web', '1.26');
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
      // The held state is the one the page connects to, so it has to name the change already.
      await expect.poll(async () => (await (await fetch(`${skipper.baseURL}/api/queue`)).json()).count).toBe(1);
      await holdWaitingStates(page);
      await page.goto(`${skipper.baseURL}/`);
      await expect(banner(page)).toBeVisible();

      await press(page);
      await releaseStates(page);
      await expect(confirmDialog(page).locator('h2')).toHaveText(title);
      expect(posts).toEqual([]);
    });
  }

  test('a resume with nothing waiting is sent once the queue is there', async ({ page, skipper }) => {
    const posts = autosyncPosts(page);
    expect(await skipper.postAutosync('', false)).toBe(200);
    await holdWaitingStates(page);
    await page.goto(`${skipper.baseURL}/`);

    await resumeButton(page).click();
    expect(posts).toEqual([]);
    await releaseStates(page);
    await expect(banner(page)).toBeHidden();
    await expect(confirmDialog(page)).toBeHidden();
    expect(posts).toEqual([{ scope: 'global', stack: '', enabled: true }]);
  });
});

// UC37 — reduced motion runs no transition, so the drawer is settled as soon as it opens.
test.describe('UC37: settled under reduced motion', () => {
  test('the autosync drawer says it has settled', async ({ page, skipper }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);
    await page.keyboard.press('Escape');
    await expect(autosyncDrawer(page)).toHaveAttribute('data-settled', 'false');
  });
});

// UC22 — the banner wraps on narrow screens instead of widening the page, on every view.
test.describe('UC22: the banner fits narrow screens', () => {
  for (const viewport of [
    { width: 320, height: 640 },
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    test.describe(`${viewport.width}x${viewport.height}`, () => {
      test.use({ viewport });

      test('no view scrolls sideways or has an element past the viewport', async ({
        page,
        skipper,
      }) => {
        expect(await skipper.postAutosync('', false)).toBe(200);
        await page.goto(`${skipper.baseURL}/`);
        for (const view of ['deploys', 'stacks', 'logs']) {
          await page.locator(`[data-testid="view-toggle"] button[data-view="${view}"]`).click();
          await expect(banner(page)).toBeVisible();
          const fit = await page.evaluate(() => {
            const root = document.documentElement;
            // Allowed to reach past: log content scrolls inside its own pane (#log-pane).
            const past = Array.from(document.querySelectorAll('header *, #pause-banner, #pause-banner *, main *'))
              .filter((el) => !el.closest('#log-pane, .sr-only'))
              .filter(
                (el) =>
                  el.getClientRects().length > 0 &&
                  el.getBoundingClientRect().right > root.clientWidth + 0.5,
              );
            return {
              page: root.scrollWidth - root.clientWidth,
              past: past.map((el) => el.outerHTML.slice(0, 120)),
            };
          });
          expect(fit, view).toEqual({ page: 0, past: [] });
          if (viewport.width <= 700) {
            // Layout height: boundingBox() is off by a float error at a fractional y.
            const height = await resumeButton(page).evaluate((el: HTMLElement) => el.offsetHeight);
            expect(height).toBeGreaterThanOrEqual(44);
          }
        }
      });
    });
  }
});

// UC23 — a change waiting for the stack's own switch is not named and stays queued.
test.describe('UC23: a stack paused by itself stays out of resume all', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api'],
      discovery: { repoConfig: 'stacks:\n  web:\n    autosync: false\n', disabled: ['web'] },
    },
  });

  test('pause all then resume all asks nothing and web stays queued', async ({ page, skipper }) => {
    const posts = autosyncPosts(page);
    await page.goto(`${skipper.baseURL}/`);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(page.locator('[data-testid="pending-pill"]')).toHaveText('1');

    await openDrawer(page);
    await pauseAll(page);
    await expect(banner(page)).toBeVisible();
    await resumeButton(page).click();
    await expect(banner(page)).toBeHidden();
    await expect(confirmDialog(page)).toBeHidden();
    expect(posts).toHaveLength(2);
    await openDrawer(page);
    await expect(queueItem(page, 'web')).toBeVisible();
  });
});

// UC24 — a pause from the drawer collapses under pause all (ADR-0019), so resume all deploys it and names it.
test.describe('UC24: a collapsed stack pause is named by resume all', () => {
  test('the stale queue reason does not hide the stack', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);
    await stackSwitch(page, 'web').click();
    await expect(stackSwitch(page, 'web')).toHaveAttribute('aria-checked', 'false');
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(queueItem(page, 'web').locator('.reason-stack')).toBeVisible();

    await pauseAll(page);
    await resumeButton(page).click();
    await expect(confirmDialog(page).locator('li').first()).toHaveText(
      '1 waiting change deploys at once: web.',
    );
  });
});

// UC25 — with a peer the texts name this host, also on a load where the peers snapshot follows the autosync one.
test.describe('UC25: the host is named when there are peers', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      hostName: 'host-a',
      peers: [{ name: 'host-b', reachable: false }],
    },
  });

  test('banner after load and dialog title say on host-a', async ({ page, skipper }) => {
    expect(await skipper.postAutosync('', false)).toBe(200);
    await page.goto(`${skipper.baseURL}/`);
    await expect(banner(page)).toContainText(
      'Autosync is paused on host-a. Pushes are collected, nothing deploys.',
    );

    await resumeButton(page).click();
    await expect(banner(page)).toBeHidden();
    await openDrawer(page);
    await globalSwitch(page).click();
    await expect(confirmDialog(page).locator('h2')).toHaveText('Pause all deploys on host-a?');
    await expect(confirmDialog(page).locator('p')).toHaveText(
      'Autosync goes off for every stack on host-a.',
    );
  });
});

// UC26 — the banner is no bar notice: it shows together with the one the bar holds.
test.describe('UC26: the banner stands beside a bar notice', () => {
  test.use({ startOptions: { stacks: ['web'], themeSwitcher: true } });

  test('the theme notice and the pause banner are both visible', async ({ page, skipper }) => {
    // Frozen clock: the theme notice never closes by itself mid-test.
    await freezeClock(page);
    await page.addInitScript(() => localStorage.setItem('themeOverride', 'nord'));
    expect(await skipper.postAutosync('', false)).toBe(200);
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="theme-notice"]')).toBeVisible();
    await expect(banner(page)).toBeVisible();
  });
});

const toast = (page: Page) => page.locator('[data-testid="toast"]');
const toastText = (page: Page) => page.locator('[data-testid="toast-text"]');
const toastAction = (page: Page) => page.locator('[data-testid="toast-action"]');
// Stops the page's time, so the toast closes only when a case moves it; call before goto.
const freezeClock = async (page: Page) => {
  await page.clock.install({ time: new Date('2026-12-14T10:00:00Z') });
  await page.clock.pauseAt(new Date('2026-12-14T10:00:01Z'));
};

// UC27 — pausing one stack is sent at once and offers Undo.
test.describe('UC27: pausing a stack can be undone', () => {
  test('pausing a stack shows Undo, Undo resumes it', async ({ page, skipper }) => {
    const posts = autosyncPosts(page);
    await freezeClock(page);
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);
    await expect(toast(page)).toBeHidden();

    await stackSwitch(page, 'web').click();
    await expect(toastText(page)).toHaveText('web is paused. Pushes for it wait.');
    await expect(toastAction(page)).toHaveText('Undo');
    await expect(stackSwitch(page, 'web')).toHaveAttribute('aria-checked', 'false');

    await toastAction(page).click();
    await expect(toastText(page)).toHaveText('web deploys by itself again.');
    await expect(toastAction(page)).toBeHidden();
    await expect(toast(page)).toBeVisible();
    await expect(stackSwitch(page, 'web')).toHaveAttribute('aria-checked', 'true');
    // The toast is no outside click: the drawer it lies over stays open.
    await expect(autosyncDrawer(page)).toHaveClass(/\bopen\b/);

    await toast(page).getByRole('button', { name: 'Dismiss' }).click();
    await expect(toast(page)).toBeHidden();
    await expect(stackSwitch(page, 'web')).toBeFocused();
    expect(posts).toEqual([
      { scope: 'stack', stack: 'web', enabled: false },
      { scope: 'stack', stack: 'web', enabled: true },
    ]);
  });
});

// UC28 — resuming a stack whose change is waiting deploys it, so it asks first.
test.describe('UC28: resuming a stack with a waiting change', () => {
  test('resuming a stack with a waiting change asks', async ({ page, skipper }) => {
    await freezeClock(page);
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);
    await stackSwitch(page, 'web').click();
    await expect(stackSwitch(page, 'web')).toHaveAttribute('aria-checked', 'false');
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(queueItem(page, 'web')).toBeVisible();
    // The question reads the roster, which may arrive after the queue.
    await page.waitForFunction(() => {
      type Shell = { state: { rosterSnap: { name: string; pending_change?: object }[] } };
      const app = (window as unknown as { App: Shell }).App;
      return app.state.rosterSnap.some((e) => e.name === 'web' && !!e.pending_change);
    });
    const posts = autosyncPosts(page);

    await stackSwitch(page, 'web').click();
    await expect(confirmDialog(page).locator('h2')).toHaveText('Resume web?');
    await expect(confirmDialog(page).locator('p')).toHaveText(
      /^Its waiting change \(commit [0-9a-f]{7}, app \S+ → 1\.26\) deploys at once\.$/,
    );
    await expect(confirmDialog(page).locator('li')).toHaveText([
      'Nothing runs before the deploy: this stack has no pre_deploy hook, so no backup is taken.',
      'If it fails again, skipper puts the old version back and holds the change again.',
      'It cannot be undone from here. To go back, revert the commit in Git.',
    ]);
    await expect(confirmOk(page)).toHaveText('Resume and deploy');
    await page.locator('[data-testid="confirm-cancel"]').click();
    await expect(confirmDialog(page)).toBeHidden();
    await expect(page.getByTestId('more-btn')).toBeFocused();
    await openDrawer(page);
    await expect(stackSwitch(page, 'web')).toHaveAttribute('aria-checked', 'false');
    await expect(queueItem(page, 'web')).toBeVisible();

    await stackSwitch(page, 'web').click();
    await confirmOk(page).click();
    await expect.poll(() => skipper.dockerUps('web')).toBe(2);
    await expect(toastText(page)).toHaveText('web deploys by itself again.');
    // The cancelled question would have written before the confirmed one.
    expect(posts).toEqual([{ scope: 'stack', stack: 'web', enabled: true }]);
  });
});

// UC29 — with nothing waiting, a stack resumes at once.
test.describe('UC29: resuming a stack without a waiting change', () => {
  test('resuming without a waiting change is immediate', async ({ page, skipper }) => {
    expect(await skipper.postAutosync('web', false)).toBe(200);
    await freezeClock(page);
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);
    await expect(stackSwitch(page, 'web')).toHaveAttribute('aria-checked', 'false');

    await stackSwitch(page, 'web').click();
    await expect(toastText(page)).toHaveText('web deploys by itself again.');
    await expect(toastAction(page)).toBeHidden();
    await expect(toast(page)).toBeVisible();
    await expect(stackSwitch(page, 'web')).toHaveAttribute('aria-checked', 'true');
    await expect(confirmDialog(page)).toBeHidden();
  });
});

// UC30 — a write the server refuses or never gets is told, and the switch keeps the server's state.
test.describe('UC30: a failed stack write', () => {
  test('a refused write says so', async ({ page, skipper }) => {
    let refuse = true;
    await page.route('**/api/autosync', (route) =>
      refuse ? route.fulfill({ status: 503 }) : route.abort(),
    );
    await freezeClock(page);
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);
    const failed = 'Autosync for web could not be changed. Try again.';

    await stackSwitch(page, 'web').click();
    await expect(toastText(page)).toHaveText(failed);
    await expect(toastAction(page)).toBeHidden();
    await expect(toast(page)).toBeVisible();
    await expect(stackSwitch(page, 'web')).toHaveAttribute('aria-checked', 'true');

    refuse = false;
    await toast(page).getByRole('button', { name: 'Dismiss' }).click();
    await expect(toast(page)).toBeHidden();
    await stackSwitch(page, 'web').click();
    await expect(toastText(page)).toHaveText(failed);
    await expect(stackSwitch(page, 'web')).toHaveAttribute('aria-checked', 'true');
  });
});

// UC31 — the toast wraps instead of widening the page.
test.describe('UC31: the toast fits narrow screens', () => {
  const name = 'paperless-ngx-document-archive';
  for (const viewport of [
    { width: 320, height: 640 },
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    test.describe(`${viewport.width}x${viewport.height}`, () => {
      test.use({ viewport, startOptions: { stacks: [name] } });

      test(`the toast fits at ${viewport.width} px`, async ({ page, skipper }) => {
        await freezeClock(page);
        await page.goto(`${skipper.baseURL}/`);
        await openDrawer(page);
        await stackSwitch(page, name).click();
        await expect(toastAction(page)).toBeVisible();

        const fit = await toast(page).evaluate((el: HTMLElement) => {
          const root = document.documentElement;
          const box = el.getBoundingClientRect();
          const past = [el, ...el.querySelectorAll<HTMLElement>('*')].filter((n) => {
            const r = n.getBoundingClientRect();
            return r.left < -0.5 || r.right > root.clientWidth + 0.5 || r.bottom > root.clientHeight;
          });
          return {
            page: root.scrollWidth - root.clientWidth,
            past: past.map((n) => n.outerHTML.slice(0, 120)),
            clipped: el.scrollWidth - el.clientWidth,
            tooWide: box.width > 480,
          };
        });
        expect(fit).toEqual({ page: 0, past: [], clipped: 0, tooWide: false });
      });
    });
  }
});

// UC32 — the toast goes after 8 seconds, counted from the toast that is shown.
test.describe('UC32: the toast closes by itself', () => {
  test('a toast goes after 8 s, a replacement starts them again', async ({ page, skipper }) => {
    await freezeClock(page);
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);
    await stackSwitch(page, 'web').click();
    await expect(toastText(page)).toHaveText('web is paused. Pushes for it wait.');
    await page.clock.fastForward(5000);

    await stackSwitch(page, 'web').click();
    await expect(toastText(page)).toHaveText('web deploys by itself again.');
    await page.clock.fastForward(7999);
    await expect(toast(page)).toBeVisible();
    await page.clock.fastForward(1);
    await expect(toast(page)).toBeHidden();
  });
});

// UC33 — Undo restores what was there, so it does not ask.
test.describe('UC33: Undo after a change arrived', () => {
  test('Undo deploys a change that arrived meanwhile without asking', async ({ page, skipper }) => {
    await freezeClock(page);
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);
    await stackSwitch(page, 'web').click();
    await expect(toastAction(page)).toHaveText('Undo');
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(queueItem(page, 'web')).toBeVisible();

    await toastAction(page).click();
    await expect.poll(() => skipper.dockerUps('web')).toBe(2);
    await expect(toastText(page)).toHaveText('web deploys by itself again.');
    await expect(confirmDialog(page)).toBeHidden();
  });
});

// UC34 — the drawer has no filter of its own: every stack is listed.
test.describe('UC34: the whole list', () => {
  const stacks = ['web', 'api', 'db', 'cache', 'queue'];
  test.use({ startOptions: { stacks } });

  test('the autosync list has no filter and lists every stack', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);
    await expect(autosyncDrawer(page).getByTestId('stack-item')).toHaveCount(stacks.length);
    await expect(autosyncDrawer(page).locator('input, select, textarea')).toHaveCount(0);
  });
});

type Shell = {
  state: {
    autosyncSnap: { stacks: { name: string }[] };
    queueSnap: { count: number; pending: object[] };
    queueByStack: Record<string, object>;
  };
  autosync: { applyAutosyncSnapshot(snap: object): void };
};

/** redraw applies, in one task, a snapshot listing the stacks in `order` and a queue holding `queued`. */
const redraw = (page: Page, order: string[], queued: string[] = [], global = true) =>
  page.evaluate(
    ({ names, waiting, global }) => {
      const app = (window as unknown as { App: Shell }).App;
      const snap = app.state.autosyncSnap;
      const since = new Date().toISOString();
      const change = { changed_files: ['docker-compose.yml'], reason: 'stack', since };
      const pending = waiting.map((stack, i) => ({ stack, position: i + 1, ...change }));
      app.state.queueSnap = { count: pending.length, pending };
      app.state.queueByStack = Object.fromEntries(pending.map((it) => [it.stack, it]));
      const stacks = names.map((name) => snap.stacks.find((s) => s.name === name)!);
      app.autosync.applyAutosyncSnapshot({ ...snap, global, stacks });
    },
    { names: order, waiting: queued, global },
  );

const listedStacks = (page: Page) =>
  autosyncDrawer(page)
    .getByTestId('stack-item')
    .evaluateAll((rows) => rows.map((r) => r.getAttribute('data-stack')));

const pauses = (...stacks: string[]) => stacks.map((stack) => ({ scope: 'stack', stack, enabled: false }));

async function centreOf(page: Page, name: string) {
  const box = (await stackSwitch(page, name).boundingBox())!;
  return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
}

type Point = { x: number; y: number };

// Playwright's touchscreen only taps; these hold the finger down.
async function fingers(page: Page) {
  const cdp = await page.context().newCDPSession(page);
  const send = (type: 'touchStart' | 'touchMove' | 'touchEnd' | 'touchCancel', points: Point[]) =>
    cdp.send('Input.dispatchTouchEvent', { type, touchPoints: points.map((p, id) => ({ ...p, id })) });
  return {
    down: (...points: Point[]) => send('touchStart', points),
    move: (point: Point) => send('touchMove', [point]),
    up: () => send('touchEnd', []),
    cancel: () => send('touchCancel', []),
  };
}

// UC38 — a redraw between the start and the end of a press neither loses, doubles nor redirects it.
test.describe('UC38: a redraw during a held press', () => {
  const order = ['web', 'api', 'db'];
  const moved = ['db', 'api', 'web'];
  test.use({ startOptions: { stacks: order } });

  let posts: unknown[];
  test.beforeEach(async ({ page, skipper }) => {
    posts = autosyncPosts(page);
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);
    await expect.poll(() => listedStacks(page)).toEqual(order);
  });

  /** A later press on api is the signal that every earlier write would have been recorded. */
  async function expectWrites(page: Page, ...stacks: string[]) {
    await stackSwitch(page, 'api').click();
    await expect(toastText(page)).toHaveText('api is paused. Pushes for it wait.');
    expect(posts).toEqual(pauses(...stacks, 'api'));
  }

  test.describe('by mouse', () => {
    async function pressAndRedraw(page: Page) {
      const at = await centreOf(page, 'web');
      await page.mouse.move(at.x, at.y);
      await page.mouse.down();
      await redraw(page, moved, ['db']);
      return at;
    }

    test('acts once, on the pressed stack', async ({ page }) => {
      await pressAndRedraw(page);
      expect(await listedStacks(page)).toEqual(order);
      await page.mouse.up();
      await expect(toastText(page)).toHaveText('web is paused. Pushes for it wait.');
      await expectWrites(page, 'web');
    });

    test('does nothing when it ends outside, and the held redraw lands', async ({ page }) => {
      const at = await pressAndRedraw(page);
      await page.mouse.move(at.x - 150, at.y);
      await page.mouse.up();
      await expect.poll(() => listedStacks(page)).toEqual(moved);
      await expect(queueItem(page, 'db')).toBeVisible();
      await expectWrites(page);
    });

    test('does nothing when it ends on another switch', async ({ page }) => {
      await pressAndRedraw(page);
      const other = await centreOf(page, 'db');
      await page.mouse.move(other.x, other.y);
      await page.mouse.up();
      await expect.poll(() => listedStacks(page)).toEqual(moved);
      await expectWrites(page);
    });

    test('a press whose end never came gives way to the next one', async ({ page }) => {
      const at = await centreOf(page, 'web');
      await stackSwitch(page, 'web').dispatchEvent('pointerdown', { isPrimary: true, button: 0 });
      await redraw(page, moved);
      expect(await listedStacks(page)).toEqual(order);
      await page.mouse.move(at.x - 150, at.y);
      await page.mouse.down();
      await expect.poll(() => listedStacks(page)).toEqual(moved);
      await page.mouse.up();
      await expectWrites(page);
    });

    test('the whole drawer stands still, the pause banner does not', async ({ page }) => {
      const summary = page.locator('#autosync-sub');
      const at = await centreOf(page, 'web');
      await page.mouse.move(at.x, at.y);
      await page.mouse.down();
      await redraw(page, order, ['db'], false);
      await expect(banner(page)).toBeVisible();
      await expect(globalSwitch(page)).toHaveAttribute('aria-checked', 'true');
      await expect(summary).toHaveText('All stacks in sync.');
      expect(await centreOf(page, 'web')).toEqual(at);
      await page.mouse.move(at.x - 150, at.y);
      await page.mouse.up();
      await expect(globalSwitch(page)).toHaveAttribute('aria-checked', 'false');
      await expect(summary).toHaveText('1 update waiting · 0 stacks paused.');
    });

    test('a window that loses the focus ends it', async ({ page }) => {
      await stackSwitch(page, 'web').dispatchEvent('pointerdown', { isPrimary: true, button: 0 });
      await redraw(page, moved);
      expect(await listedStacks(page)).toEqual(order);
      await page.evaluate(() => window.dispatchEvent(new Event('blur')));
      await expect.poll(() => listedStacks(page)).toEqual(moved);
      await expectWrites(page);
    });

    test('the context menu ends it', async ({ page }) => {
      await stackSwitch(page, 'web').dispatchEvent('pointerdown', { isPrimary: true, button: 0 });
      await redraw(page, moved);
      expect(await listedStacks(page)).toEqual(order);
      await stackSwitch(page, 'web').dispatchEvent('contextmenu');
      await expect.poll(() => listedStacks(page)).toEqual(moved);
      await expectWrites(page);
    });
  });

  test.describe('by touch', () => {
    test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });

    async function touchAndRedraw(page: Page) {
      const finger = await fingers(page);
      const at = await centreOf(page, 'web');
      await finger.down(at);
      await redraw(page, moved, ['db']);
      expect(await listedStacks(page)).toEqual(order);
      return { finger, at };
    }

    test('acts once, on the pressed stack', async ({ page }) => {
      const { finger } = await touchAndRedraw(page);
      await finger.up();
      await expect(toastText(page)).toHaveText('web is paused. Pushes for it wait.');
      await expectWrites(page, 'web');
    });

    test('a finger that only wobbles off the switch still acts', async ({ page }) => {
      const finger = await fingers(page);
      const at = await centreOf(page, 'web');
      await finger.down(at);
      await redraw(page, moved);
      await finger.move({ x: at.x, y: at.y + 12 });
      await finger.up();
      await expect(toastText(page)).toHaveText('web is paused. Pushes for it wait.');
      await expectWrites(page, 'web');
    });

    test('does nothing when it ends outside', async ({ page }) => {
      const { finger, at } = await touchAndRedraw(page);
      await finger.move({ x: at.x - 150, y: at.y });
      await finger.up();
      await expect.poll(() => listedStacks(page)).toEqual(moved);
      await expectWrites(page);
    });

    test('does nothing when it is cancelled', async ({ page }) => {
      const { finger } = await touchAndRedraw(page);
      await finger.cancel();
      await expect.poll(() => listedStacks(page)).toEqual(moved);
      await expectWrites(page);
    });

    test('a tap that stops a scroll does nothing, the next one acts', async ({ page }) => {
      await page.clock.install();
      await page.reload();
      await openDrawer(page);
      await page.clock.pauseAt(Date.now() + 60_000);
      const finger = await fingers(page);
      const web = await centreOf(page, 'web');
      const api = await centreOf(page, 'api');
      const tap = async (at: Point) => {
        await finger.down(at);
        await finger.up();
      };
      await autosyncDrawer(page).dispatchEvent('scroll');
      await tap(web);
      await page.clock.runFor(150);
      await tap(api);
      await expect(toastText(page)).toHaveText('api is paused. Pushes for it wait.');
      expect(posts).toEqual(pauses('api'));
    });

    test.describe('in a drawer that scrolls', () => {
      test.use({ viewport: { width: 390, height: 420 } });

      test('does nothing when it turns into a scroll', async ({ page }) => {
        const finger = await fingers(page);
        await stackSwitch(page, 'web').scrollIntoViewIfNeeded();
        const at = await centreOf(page, 'web');
        const before = await autosyncDrawer(page).evaluate((el) => el.scrollTop);
        await finger.down(at);
        await redraw(page, moved);
        for (const dy of [20, 40, 60, 80]) await finger.move({ x: at.x, y: at.y + dy });
        // The scroll cancels the press, so the redraw lands with the finger still down.
        await expect.poll(() => listedStacks(page)).toEqual(moved);
        await expect.poll(() => autosyncDrawer(page).evaluate((el) => el.scrollTop)).toBeLessThan(before);
        await finger.up();
        await expectWrites(page);
      });
    });

    test('does nothing when a second finger comes down', async ({ page }) => {
      const { finger, at } = await touchAndRedraw(page);
      await finger.down(at, { x: at.x - 150, y: at.y });
      await expect.poll(() => listedStacks(page)).toEqual(moved);
      await finger.up();
      await expectWrites(page);
    });
  });

  test.describe('by keyboard', () => {
    for (const key of ['Enter', ' ']) {
      test(`${key === ' ' ? 'Space' : key} held through a redraw acts once`, async ({ page }) => {
        await stackSwitch(page, 'web').focus();
        await page.keyboard.down(key);
        await expect(toastText(page)).toHaveText('web is paused. Pushes for it wait.');
        await redraw(page, moved);
        await expect(stackSwitch(page, 'web')).toBeFocused();
        await page.keyboard.down(key); // the held key repeats
        await page.keyboard.up(key);
        await expectWrites(page, 'web');
      });
    }

    test('a held key never reaches the global switch the focus falls back to', async ({ page }) => {
      await stackSwitch(page, 'web').focus();
      await page.keyboard.down('Enter');
      await expect(toastText(page)).toHaveText('web is paused. Pushes for it wait.');
      await redraw(page, ['api', 'db']);
      await expect(globalSwitch(page)).toBeFocused();
      await page.keyboard.down('Enter'); // the held key repeats
      await page.keyboard.up('Enter');
      await expect(confirmDialog(page)).toBeHidden();
      await expectWrites(page, 'web');
    });

    test('the focus stays on the stack whose row was rebuilt', async ({ page }) => {
      await stackSwitch(page, 'web').focus();
      await redraw(page, moved, ['web']);
      expect(await listedStacks(page)).toEqual(moved);
      await expect(stackSwitch(page, 'web')).toBeFocused();

      const queued = queueItem(page, 'web').getByRole('switch');
      await queued.focus();
      await redraw(page, order, ['db', 'web']);
      await expect(queued).toBeFocused();

      // Drained: the focus goes to the stack's row in the whole list, then, without the stack, to the global switch.
      await redraw(page, order);
      await expect(stackSwitch(page, 'web')).toBeFocused();
      await redraw(page, ['api', 'db']);
      await expect(globalSwitch(page)).toBeFocused();
    });
  });
});
