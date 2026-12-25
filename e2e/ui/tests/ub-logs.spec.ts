import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';
import type { Skipper } from '../fixtures/harness';

// Maske B: Logs-View. See docs/dev/e2e-tests.md §4.3.

// Distinctive stub-docker stdout line for UB5; no level word and no leading '[' so it can't read as a level line.
const CHILD_LINE = 'container web-app-1 started';

// Switches to the Logs view if needed; its controls live inline in the panel header (UB8/UB9).
async function openLogsView(page: Page): Promise<void> {
  const logsBtn = page.locator('[data-testid="view-toggle"] button[data-view="logs"]');
  if (!(await logsBtn.evaluate((b) => b.classList.contains('active')))) {
    await logsBtn.click();
  }
}

// UB1 — the view toggle swaps the visible pane and persists `localStorage.activeView` across reload.
test.describe('UB1: view toggle', () => {
  const deploysBtn = (page: Page) =>
    page.locator('[data-testid="view-toggle"] button[data-view="deploys"]');
  const logsBtn = (page: Page) =>
    page.locator('[data-testid="view-toggle"] button[data-view="logs"]');
  const deployTable = (page: Page) => page.locator('#deploy-table');
  const logView = (page: Page) => page.locator('#log-view');

  test('switches deploys↔logs and persists across reload', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await expect(deployTable(page)).toBeVisible();
    await expect(logView(page)).toBeHidden();

    await logsBtn(page).click();
    await expect(logView(page)).toBeVisible();
    await expect(deployTable(page)).toBeHidden();
    expect(await page.evaluate(() => localStorage.getItem('activeView'))).toBe('logs');

    await page.reload();
    await expect(logView(page)).toBeVisible();
    await expect(deployTable(page)).toBeHidden();

    await deploysBtn(page).click();
    await expect(deployTable(page)).toBeVisible();
    await expect(logView(page)).toBeHidden();
    expect(await page.evaluate(() => localStorage.getItem('activeView'))).toBe('deploys');

    await page.reload();
    await expect(deployTable(page)).toBeVisible();
    await expect(logView(page)).toBeHidden();
  });
});

// UB2 — log lines carry a slog level as data-level plus a level-badge (INFO/WARN/ERROR from the real backend).
// DEBUG is out of scope: slog filters below INFO and there is no level toggle.
test.describe('UB2: log lines + level badges', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      stubEnv: { STUB_DOCKER_FAIL_ON: 'up' },
      readiness: 'listening',
    },
  });

  const lineAtLevel = (page: Page, level: string) =>
    page.locator(`[data-testid="log-line"][data-level="${level}"]`);

  test('renders replayed lines with the correct level badge per level', async ({ page, skipper }) => {
    // WARN from the rejected webhook; INFO + ERROR from the failed startup deploy.
    expect(await skipper.sendBadWebhook('refs/heads/main')).toBe(401);

    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="view-toggle"] button[data-view="logs"]').click();

    for (const level of ['INFO', 'WARN', 'ERROR']) {
      const line = lineAtLevel(page, level).first();
      await expect(line).toBeVisible();
      await expect(line.locator('[data-testid="level-badge"]')).toHaveText(level);
    }
  });
});

// UB5 — a structured deploy line has a `stack-prefix` plus level badge; a child-process line (`cmd`+`stream`) has a muted `cmd-prefix` and no badge.
// STUB_DOCKER_ECHO makes the stub print on `up`; STUB_DOCKER_FAIL_ON=up makes it fail so the deploy emits its own lines.
test.describe('UB5: log-line prefixes', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      stubEnv: { STUB_DOCKER_FAIL_ON: 'up', STUB_DOCKER_ECHO: CHILD_LINE },
      readiness: 'listening',
    },
  });

  // Selected by echoed text, not position: git's clone/fetch output is a cmd line too and its order is not the point.
  const cmdLine = (page: Page) =>
    page.locator('[data-testid="log-line"][data-level="cmd"]', { hasText: CHILD_LINE }).first();
  // Pinned to the line carrying a stack prefix, for the same reason.
  const stackLine = (page: Page) =>
    page
      .locator('[data-testid="log-line"][data-level="ERROR"]')
      .filter({ has: page.locator('[data-testid="stack-prefix"]') })
      .first();

  test('renders a stack-prefix on deploy lines and a cmd-prefix (no badge) on child output', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="view-toggle"] button[data-view="logs"]').click();

    const cmd = cmdLine(page);
    await expect(cmd).toBeVisible();
    await expect(cmd.locator('[data-testid="cmd-prefix"]')).toHaveText('[docker]');
    await expect(cmd).toContainText(CHILD_LINE);
    await expect(cmd.locator('[data-testid="level-badge"]')).toHaveCount(0);

    // This is the rollback line, whose message is assembled at runtime and so has no narrative: the fallback rendering must keep working.
    const stack = stackLine(page);
    await expect(stack).toBeVisible();
    await expect(stack.locator('[data-testid="stack-prefix"]')).toHaveText('[web]');
    await expect(stack.locator('[data-testid="level-badge"]')).toHaveText('ERROR');
    await expect(stack.locator('[data-testid="cmd-prefix"]')).toHaveCount(0);
  });
});

// UB6 — the `deploy complete` line's diff-pill expands the same diff-panel below the line (log twin of UA8).
// Only the second deploy (image bump) has a real diff, and it is the newest, hence last, line.
test.describe('UB6: diff pill in logs', () => {
  const newestDiffPill = (page: Page) =>
    page.locator('[data-testid="log-line"] [data-testid="diff-pill"]').last();
  const diffPanel = (page: Page) => page.locator('[data-testid="diff-panel"]');

  test('clicking a deploy line pill expands the diff panel below it', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="view-toggle"] button[data-view="logs"]').click();

    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    // Wait for both lines so `.first()` is deterministically the newest.
    await expect(page.locator('[data-testid="diff-pill"]')).toHaveCount(2);
    await expect(diffPanel(page)).toHaveCount(0);

    // The diff-panel is the log line's own next sibling.
    const diffsReq = page.waitForRequest((r) => /\/api\/events\/[^/]+\/diffs$/.test(r.url()));
    await newestDiffPill(page).click();
    await diffsReq;

    await expect(diffPanel(page)).toHaveCount(1);
    await expect(diffPanel(page)).toBeVisible();
    const siblingTestid = await newestDiffPill(page).evaluate(
      (pill) =>
        pill.closest('[data-testid="log-line"]')?.nextElementSibling?.getAttribute('data-testid') ??
        null,
    );
    expect(siblingTestid).toBe('diff-panel');

    // A populated diff (the image bump), not the "No diff recorded" note.
    await expect(diffPanel(page)).toContainText('nginx:1.26');

    await newestDiffPill(page).click();
    await expect(diffPanel(page)).toHaveCount(0);
  });
});

// UB7 — the log stream recovers silently from a fatal error (non-2xx closes EventSource for good); a 503 then lift proves the page's backoff retry.
test('UB7: log stream reconnects after a fatal error and resumes live lines', async ({
  page,
  skipper,
}) => {
  // Only rejected-webhook lines: other WARNs (e.g. unpinned-image at startup) must not shift the count.
  const warnLines = page
    .locator('[data-testid="log-line"][data-level="WARN"]')
    .filter({ hasText: 'invalid signature' });

  await page.goto(`${skipper.baseURL}/`);
  await page.locator('[data-testid="view-toggle"] button[data-view="logs"]').click();

  expect(await skipper.sendBadWebhook('refs/heads/main')).toBe(401);
  await expect(warnLines).toHaveCount(1);

  // Fail every new /api/logs request fatally, then drop the live stream so the browser lands in CLOSED.
  await page.route('**/api/logs', (route) => route.fulfill({ status: 503 }));
  await skipper.stop();

  // The pre-drop line stays in the DOM, so recovery shows only as the count growing: the browser never reconnects from CLOSED.
  await page.unroute('**/api/logs');
  await skipper.relaunch();
  expect(await skipper.sendBadWebhook('refs/heads/main')).toBe(401);
  await expect(async () => {
    expect(await warnLines.count()).toBeGreaterThan(1);
  }).toPass({ timeout: 20000 });
});

// UB8 — the Logs view is one page-sized clog-panel; search/wrap/fullscreen live in its header, not the view-options popover (UD8).
// Search opens by type-to-search or its tool; clicking the tool again closes it and clears the query.
test.describe('UB8: Logs view panel controls (no popover)', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  test('search/wrap/fullscreen work inline without a popover', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openLogsView(page);

    const panel = page.locator('[data-testid="logs-panel"]');
    const searchBtn = page.locator('[data-testid="log-search"]');
    const wrapBtn = page.locator('[data-testid="log-wrap"]');
    const fsBtn = page.locator('[data-testid="log-fs"]');
    const filterWrap = page.locator('[data-testid="log-filter-wrap"]');
    const filterInput = page.locator('[data-testid="log-filter"]');

    await expect(page.locator('[data-testid="view-options"]')).toBeHidden();
    await expect(searchBtn).toBeVisible();
    await expect(wrapBtn).toBeVisible();
    await expect(fsBtn).toBeVisible();

    await page.keyboard.type('deploy', { delay: 25 });
    await expect(filterWrap).toHaveClass(/revealed/);
    await expect(filterInput).toHaveValue('deploy');
    await expect(searchBtn).toHaveAttribute('aria-pressed', 'true');

    await searchBtn.click();
    await expect(filterWrap).not.toHaveClass(/revealed/);
    await expect(filterInput).toHaveValue('');
    await expect(searchBtn).toHaveAttribute('aria-pressed', 'false');

    await searchBtn.click();
    await expect(filterWrap).toHaveClass(/revealed/);
    await expect(filterInput).toBeFocused();
    await page.keyboard.press('Escape'); // close it before the wrap/fullscreen checks below

    await wrapBtn.click();
    await expect(wrapBtn).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('#log-pane')).toHaveClass(/wrap/);

    await fsBtn.click();
    await expect(fsBtn).toHaveAttribute('aria-pressed', 'true');
    await expect(panel).toHaveClass(/clog-fullscreen/);

    // Esc exits fullscreen (the header stays reachable to toggle it back off).
    await page.keyboard.press('Escape');
    await expect(panel).not.toHaveClass(/clog-fullscreen/);
    await expect(fsBtn).toHaveAttribute('aria-pressed', 'false');
  });
});

// UB9 — unlike the container-log pause, the Logs view buffer keeps growing while paused; going live re-renders the window.
test.describe('UB9: Logs view live/pause pill', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  test('pausing freezes the pane; unpausing catches up everything buffered meanwhile', async ({
    page,
    skipper,
  }) => {
    const lines = page.locator('[data-testid="log-line"]');
    const live = page.locator('[data-testid="logs-live"]');
    const stat = page.locator('[data-testid="logs-stat"]');

    await page.goto(`${skipper.baseURL}/`);
    await openLogsView(page);
    await expect(lines.first()).toBeVisible();

    await expect(live).not.toHaveClass(/paused/);
    await expect(stat).toHaveText('live · streaming');

    const before = await lines.count();

    await live.click();
    await expect(live).toHaveClass(/paused/);
    await expect(live).toContainText('paused');
    await expect(stat).toHaveText('paused');

    // Two awaited round trips stream in while paused, so any immediate-render bug would already show.
    expect(await skipper.sendBadWebhook('refs/heads/main')).toBe(401);
    expect(await skipper.sendBadWebhook('refs/heads/main')).toBe(401);
    await expect(lines).toHaveCount(before);

    await live.click();
    await expect(live).not.toHaveClass(/paused/);
    await expect(stat).toHaveText('live · streaming');
    // The two identical warnings catch up as one folded line.
    await expect(lines).toHaveCount(before + 1);
    await expect(lines.last()).toHaveAttribute('data-count', '2');
  });
});

// UB10 — the live/pause pill is a role=button span: Enter and Space must toggle it like a click.
test.describe('UB10: Logs view live/pause pill — keyboard', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  test('Enter and Space toggle pause just like a click', async ({ page, skipper }) => {
    const live = page.locator('[data-testid="logs-live"]');
    const stat = page.locator('[data-testid="logs-stat"]');

    await page.goto(`${skipper.baseURL}/`);
    await openLogsView(page);
    await expect(live).not.toHaveClass(/paused/);

    await live.focus();
    await expect(live).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(live).toHaveClass(/paused/);
    await expect(stat).toHaveText('paused');

    // Space resumes it — proving both activation keys are wired, not just Enter.
    await page.keyboard.press(' ');
    await expect(live).not.toHaveClass(/paused/);
    await expect(stat).toHaveText('live · streaming');
  });
});

const REJECTED = 'webhook rejected: invalid signature';
const rejected = (page: Page) =>
  page.locator('[data-testid="log-line"]:not(.log-out)').filter({ hasText: REJECTED });
const shownLines = (page: Page) => page.locator('[data-testid="log-line"]:not(.log-out)');

// The server throttles from the sixth bad signature within a minute, so no case sends more than five.
async function rejectWebhooks(skipper: Skipper, n: number): Promise<void> {
  for (let i = 0; i < n; i++) {
    expect(await skipper.sendBadWebhook('refs/heads/main')).toBe(401);
  }
}

// Two rejections, one info line, one more rejection.
async function rejectAroundAnInfoLine(skipper: Skipper): Promise<void> {
  await rejectWebhooks(skipper, 2);
  expect(await skipper.sendWebhook('refs/heads/other')).toBeLessThan(300);
  await rejectWebhooks(skipper, 1);
}

async function openLiveLogs(page: Page, skipper: Skipper): Promise<void> {
  await page.goto(`${skipper.baseURL}/`);
  await openLogsView(page);
  await expect(page.locator('[data-testid="logs-stat"]')).toHaveText('live · streaming');
}

const allLines = (page: Page) => page.locator('[data-testid="log-line"]');
const newPill = (page: Page) => page.locator('[data-testid="log-newpill"]');
const scrollTop = (page: Page) => page.locator('#log-pane').evaluate((p) => p.scrollTop);
const scrollToTop = (page: Page) => page.locator('#log-pane').evaluate((p) => void (p.scrollTop = 0));

// Enough lines to overflow the pane: each push to another branch adds one, and distinct refs keep them from folding.
async function openScrollingLogs(page: Page, skipper: Skipper): Promise<void> {
  for (let i = 0; i < 60; i++) {
    expect(await skipper.sendWebhook(`refs/heads/other-${i}`)).toBe(200);
  }
  await openLiveLogs(page, skipper);
  await expect(allLines(page).filter({ hasText: 'refs/heads/other-59' })).toBeInViewport();
  const overflow = await page.locator('#log-pane').evaluate((p) => p.scrollHeight - p.clientHeight);
  expect(overflow).toBeGreaterThan(100);
}

// The second diff pill is the positive signal that the triggered deploy's lines arrived.
async function deployNewImage(page: Page, skipper: Skipper): Promise<void> {
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(page.locator('[data-testid="log-line"] [data-testid="diff-pill"]')).toHaveCount(2);
}

test.describe('UB11: identical lines', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  test('identical lines fold into one with a count', async ({ page, skipper }) => {
    await openLiveLogs(page, skipper);
    await rejectWebhooks(skipper, 3);

    await expect(rejected(page)).toHaveCount(1);
    await expect(rejected(page)).toHaveAttribute('data-count', '3');
    const note = rejected(page).locator('[data-testid="log-fold"]');
    await expect(note).toHaveText('×3, same line folded');
    await expect(note).toHaveAttribute('title', /^3 identical lines between .+ and .+$/);

    // A fourth arrival grows the same row while a search is highlighting it.
    await page.keyboard.type('rejected');
    await expect(rejected(page).locator('mark')).toHaveText('rejected');
    await rejectWebhooks(skipper, 1);
    await expect(note).toHaveText('×4, same line folded');
    await expect(rejected(page)).toHaveCount(1);
    await expect(rejected(page).locator('mark')).toHaveText('rejected');
    await expect(page.locator('#log-filter-count')).toHaveText('1 hit');
  });

  test('a different line in between ends the fold', async ({ page, skipper }) => {
    await openLiveLogs(page, skipper);
    await rejectAroundAnInfoLine(skipper);

    await expect(rejected(page)).toHaveCount(2);
    await expect(rejected(page).first()).toHaveAttribute('data-count', '2');
    await expect(rejected(page).last()).not.toHaveAttribute('data-count');
    const lines = shownLines(page);
    const total = await lines.count();
    await expect(lines.nth(total - 3)).toContainText(REJECTED);
    await expect(lines.nth(total - 2)).not.toContainText(REJECTED);
    await expect(lines.nth(total - 2)).not.toHaveAttribute('data-count');
    await expect(lines.nth(total - 1)).toContainText(REJECTED);
  });

  test('a filter that hides the line in between folds across it', async ({ page, skipper }) => {
    await openLiveLogs(page, skipper);
    await rejectAroundAnInfoLine(skipper);
    await expect(rejected(page)).toHaveCount(2);

    await page.locator('[data-testid="log-sev-WARN"]').click();
    await expect(rejected(page)).toHaveCount(1);
    await expect(rejected(page)).toHaveAttribute('data-count', '3');
    // "N of M" counts log lines: the folded row stands for three.
    const shown = (await shownLines(page).count()) + 2;
    await expect(page.locator('#log-quick-count')).toHaveText(new RegExp(`^${shown} of \\d+$`));

    await page.locator('[data-testid="log-sev-ALL"]').click();
    await expect(rejected(page)).toHaveCount(2);
  });
});

test.describe('UB12: filtering while paused', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  test('a filter change keeps the paused pane frozen', async ({ page, skipper }) => {
    await page.addInitScript(() => {
      const w = window as unknown as { logEvents: number };
      w.logEvents = 0;
      window.EventSource = class extends EventSource {
        constructor(url: string | URL, init?: EventSourceInit) {
          super(url, init);
          this.addEventListener('log', () => void w.logEvents++);
        }
      };
    });
    const received = () =>
      page.evaluate(() => (window as unknown as { logEvents: number }).logEvents);

    await openLiveLogs(page, skipper);
    await rejectWebhooks(skipper, 1);
    await expect(rejected(page)).toHaveCount(1);
    await page.locator('[data-testid="logs-live"]').click();

    const before = await received();
    await rejectWebhooks(skipper, 2);
    await expect.poll(received).toBe(before + 2);

    await page.locator('[data-testid="log-sev-WARN"]').click();
    await expect(rejected(page)).toHaveCount(1);
    await expect(rejected(page)).not.toHaveAttribute('data-count');

    await page.locator('[data-testid="logs-live"]').click();
    await expect(rejected(page)).toHaveAttribute('data-count', '3');
  });
});

test.describe('UB13: stack prefix focus', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      stubEnv: { STUB_DOCKER_FAIL_ON: 'up' },
      readiness: 'listening',
    },
  });

  test('filtering by keyboard keeps the focus on the prefix', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openLogsView(page);
    const prefix = page
      .locator('[data-testid="log-line"][data-level="ERROR"]:not(.log-out)')
      .locator('[data-testid="stack-prefix"]')
      .first();
    const chip = page.locator('[data-testid="log-stack-chip"]');

    await prefix.focus();
    await page.keyboard.press('Enter');
    await expect(chip).toHaveCount(1);
    await expect(prefix).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(chip).toHaveCount(0);
    await expect(prefix).toBeFocused();
  });
});

test.describe('UB14: a folded line fits the display', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  for (const viewport of [
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    test(`nothing scrolls sideways at ${viewport.width}x${viewport.height}`, async ({
      page,
      skipper,
    }) => {
      await page.setViewportSize(viewport);
      await openLiveLogs(page, skipper);
      await rejectWebhooks(skipper, 3);
      await expect(rejected(page).locator('[data-testid="log-fold"]')).toBeInViewport({ ratio: 1 });

      const fit = await page.evaluate(() => ({
        scroll: document.documentElement.scrollWidth,
        client: document.documentElement.clientWidth,
        // An inline diff scrolls inside its own block.
        past: [...document.querySelectorAll('#log-view *')]
          .filter((el) => !el.closest('.log-diff'))
          .filter(
            (el) => el.getBoundingClientRect().right > document.documentElement.clientWidth + 0.5,
          )
          .map((el) => el.className),
      }));
      expect(fit.scroll).toBeLessThanOrEqual(fit.client);
      expect(fit.past).toEqual([]);
    });
  }
});

test.describe('UB15: live arrivals into a fold', () => {
  test.use({ startOptions: { stacks: ['web'] } });

  test('a live repeat folds across a line the filter hides', async ({ page, skipper }) => {
    await openLiveLogs(page, skipper);
    await page.locator('[data-testid="log-sev-WARN"]').click();
    await rejectAroundAnInfoLine(skipper);

    await expect(rejected(page)).toHaveCount(1);
    await expect(rejected(page)).toHaveAttribute('data-count', '3');
    // The grown row moves behind the hidden line, where a full render puts it.
    await expect(page.locator('[data-testid="log-line"]').last()).toContainText(REJECTED);
  });

  test('the new-lines pill counts folded arrivals', async ({ page, skipper }) => {
    await openScrollingLogs(page, skipper);
    await rejectWebhooks(skipper, 1);
    await expect(rejected(page)).toHaveCount(1);
    await scrollToTop(page);

    await rejectWebhooks(skipper, 2);
    await expect(rejected(page)).toHaveAttribute('data-count', '3');
    await expect(page.locator('#log-newpill')).toHaveText('↓ 2 new lines');
  });
});

test.describe('UB16: diff panel across a re-render', () => {
  async function deployAndOpenLogs(page: Page, skipper: Skipper): Promise<void> {
    await page.goto(`${skipper.baseURL}/`);
    await openLogsView(page);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(page.locator('[data-testid="diff-pill"]')).toHaveCount(2);
  }
  const newestPill = (page: Page) =>
    page.locator('[data-testid="log-line"] [data-testid="diff-pill"]').last();
  const panelAfterNewestPill = (page: Page) =>
    newestPill(page).evaluate(
      (pill) =>
        pill.closest('[data-testid="log-line"]')?.nextElementSibling?.getAttribute('data-testid') ??
        null,
    );

  test('an open panel survives a filter change', async ({ page, skipper }) => {
    await deployAndOpenLogs(page, skipper);
    await newestPill(page).click();
    await expect(page.locator('[data-testid="diff-panel"]')).toBeVisible();

    await page.locator('[data-testid="log-kind-deploy"]').click();
    await expect(page.locator('[data-testid="diff-panel"]')).toBeVisible();
    expect(await panelAfterNewestPill(page)).toBe('diff-panel');
  });

  test('Retry after a filter change opens the panel', async ({ page, skipper }) => {
    let fail = true;
    await page.route(/\/api\/events\/[^/]+\/diffs$/, (route) =>
      fail ? route.fulfill({ status: 503 }) : route.continue(),
    );
    await deployAndOpenLogs(page, skipper);
    await newestPill(page).click();
    await expect(page.locator('[data-testid="load-error"]')).toBeVisible();

    await page.locator('[data-testid="log-kind-deploy"]').click();
    fail = false;
    await page.locator('[data-testid="load-retry"]').click();
    await expect(page.locator('[data-testid="diff-panel"]')).toBeVisible();
    expect(await panelAfterNewestPill(page)).toBe('diff-panel');
  });
});

test.describe('UB17: loading older lines', () => {
  test('keeps the rendered lines', async ({ page, skipper }) => {
    const body = Array.from({ length: 600 }, (_, i) => {
      const entry = { id: i + 1, time: new Date(i * 1000).toISOString(), level: 'INFO' };
      return `id: ${i + 1}\nevent: log\ndata: ${JSON.stringify({ ...entry, msg: `line ${i + 1}` })}\n\n`;
    }).join('');
    // The long retry keeps the ended stream from replaying within the test.
    await page.route('**/api/logs', (route) =>
      route.fulfill({ contentType: 'text/event-stream', body: `retry: 3600000\n\n${body}` }),
    );
    await page.goto(`${skipper.baseURL}/`);
    await openLogsView(page);

    const lines = page.locator('[data-testid="log-line"]');
    // The window holds 500 from the 500th event on; only the newest line shows the stream is in.
    await expect(lines.last()).toContainText('line 600');
    await expect(lines).toHaveCount(500);
    const oldest = await lines.first().elementHandle();

    await page.locator('#log-pane').evaluate((pane) => {
      pane.scrollTop = 0;
    });
    await expect(lines).toHaveCount(600);
    await expect(lines.first()).toContainText('line 1');
    expect(await oldest?.evaluate((el) => el.isConnected)).toBe(true);
    await expect(lines.nth(100)).toContainText('line 101');
  });
});

const chip = (page: Page, sev: string) => page.locator(`[data-testid="log-sev-${sev}"]`);
const noMatch = (page: Page) => page.locator('[data-testid="log-show-all"]');
const quickCount = (page: Page) => page.locator('#log-quick-count');
const infoShown = (page: Page) =>
  page.locator('[data-testid="log-line"][data-level="INFO"]:not(.log-out)');

test.describe('UB18: a fresh browser', () => {
  test.use({ startOptions: { stacks: ['web'] }, seedLogFilters: false });

  test('a fresh browser opens on Problems', async ({ page, skipper }) => {
    await openLiveLogs(page, skipper);
    await expect(chip(page, 'WARN')).toHaveAttribute('aria-pressed', 'true');
    await expect(chip(page, 'ALL')).toHaveAttribute('aria-pressed', 'false');
    await expect(page.locator('#log-quick-bar [data-sev]')).toHaveText([
      'Problems',
      'Errors',
      'Everything',
    ]);
    await expect(page.locator('#log-quick-bar [data-kind]')).toHaveText([
      'Deploys',
      'Command output',
    ]);

    await rejectWebhooks(skipper, 1);
    await expect(rejected(page)).toBeVisible();
    await expect(noMatch(page)).toBeHidden();
    // More lines arrived than are shown, so the info lines are there to be hidden.
    await expect(quickCount(page)).toHaveText(/^\d+ of \d+$/);
    const [shown, all] = (await quickCount(page).innerText()).split(' of ').map(Number);
    expect(all).toBeGreaterThan(shown);
    await expect(infoShown(page)).toHaveCount(0);
    expect(await page.evaluate(() => localStorage.getItem('logQuickFilters'))).toBeNull();
  });
});

test.describe('UB19: an empty result', () => {
  test.use({ startOptions: { stacks: ['web'] }, seedLogFilters: false });

  test('Show everything reveals the lines and is remembered after a reload', async ({
    page,
    skipper,
  }) => {
    await openLiveLogs(page, skipper);
    await chip(page, 'ALL').click();
    await page.locator('[data-testid="stack-prefix"]').first().click();
    await expect(page.locator('[data-testid="log-stack-chip"]')).toHaveCount(1);
    await chip(page, 'ERROR').click();
    await expect(noMatch(page)).toBeVisible();
    await expect(noMatch(page).locator('.empty-main')).toHaveText('No line matches.');
    // A warning arriving live is still not an error.
    await rejectWebhooks(skipper, 1);
    await expect(page.locator('[data-testid="log-line"]').filter({ hasText: REJECTED })).toHaveCount(1);
    await expect(noMatch(page)).toBeVisible();

    await page.locator('[data-testid="log-kind-output"]').click();
    await page.keyboard.type('zzz');
    await noMatch(page).getByRole('button', { name: 'Show everything' }).click();

    await expect(noMatch(page)).toBeHidden();
    await expect(rejected(page)).toBeVisible();
    await expect(infoShown(page).first()).toBeVisible();
    await expect(chip(page, 'ALL')).toHaveAttribute('aria-pressed', 'true');
    await expect(chip(page, 'ALL')).toBeFocused();
    await expect(page.locator('[data-testid="log-stack-chip"]')).toHaveCount(0);
    await expect(page.locator('[data-testid="log-kind-output"]')).toHaveAttribute('aria-pressed', 'false');
    await expect(page.locator('[data-testid="log-filter"]')).toHaveValue('');
    await expect(quickCount(page)).toHaveText('');

    await page.reload();
    await openLogsView(page);
    await expect(chip(page, 'ALL')).toHaveAttribute('aria-pressed', 'true');
    await expect(infoShown(page).first()).toBeVisible();
  });

  test('a search without a hit shows it until the search is cleared', async ({ page, skipper }) => {
    await openLiveLogs(page, skipper);
    await rejectWebhooks(skipper, 1);
    await expect(rejected(page)).toBeVisible();

    await page.keyboard.type('zzz');
    await expect(noMatch(page)).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(noMatch(page)).toBeHidden();
  });
});

test.describe('UB20: a stored choice', () => {
  test.use({ startOptions: { stacks: ['web'] }, seedLogFilters: false });

  test('a stored choice wins', async ({ page, skipper }) => {
    await openLiveLogs(page, skipper);
    await chip(page, 'ERROR').click();

    await page.reload();
    await openLogsView(page);
    await expect(chip(page, 'ERROR')).toHaveAttribute('aria-pressed', 'true');
    await expect(chip(page, 'WARN')).toHaveAttribute('aria-pressed', 'false');
  });
});

test.describe('UB21: the hook log on a fresh browser', () => {
  const repoConfig = `stacks:
  web:
    hooks:
      pre_deploy:
        - 'echo starting backup'
        - 'while [ ! -f "$SKIPPER_E2E_HOOK_HOLD" ]; do sleep 0.05; done'
`;
  test.use({
    startOptions: { stacks: ['web'], discovery: { repoConfig }, readiness: 'listening' },
    seedLogFilters: false,
  });

  test('the view filter does not hide its lines', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    const row = page.locator('[data-testid="deploy-row"][data-stack="web"]');
    await row.locator('[data-testid="hook-phase"] [data-testid="clog-btn"]').click();

    const body = page.locator('[data-testid="clog-body"]');
    await expect(body.locator('.log-line').filter({ hasText: 'starting backup' }).first()).toBeVisible();
    skipper.releaseHook();
  });
});

// Serves the log stream from a list of levels; line n reads "line n".
async function stubLogStream(page: Page, levels: string[]): Promise<void> {
  const body = levels
    .map((level, i) => {
      const entry = { id: i + 1, time: new Date(i * 1000).toISOString(), level, msg: `line ${i + 1}` };
      return `id: ${i + 1}\nevent: log\ndata: ${JSON.stringify(entry)}\n\n`;
    })
    .join('');
  // The long retry keeps the ended stream from replaying within the test.
  await page.route('**/api/logs', (route) =>
    route.fulfill({ contentType: 'text/event-stream', body: `retry: 3600000\n\n${body}` }),
  );
}

const lineNo = (page: Page, n: number) =>
  shownLines(page).filter({ hasText: new RegExp(`line ${n}(?!\\d)`) });

test.describe('UB22: an old problem', () => {
  test.use({ seedLogFilters: false });

  test('stays on screen behind a burst of routine lines, also after a repaint', async ({
    page,
    skipper,
  }) => {
    await stubLogStream(page, ['WARN', ...Array<string>(599).fill('INFO')]);
    await page.goto(`${skipper.baseURL}/`);
    await openLogsView(page);

    await expect(quickCount(page)).toHaveText('1 of 600');
    await expect(lineNo(page, 1)).toHaveCount(1);
    await expect(noMatch(page)).toBeHidden();

    // A filter change paints the window again from the buffer.
    await chip(page, 'ERROR').click();
    await expect(noMatch(page)).toBeVisible();
    await chip(page, 'WARN').click();
    await expect(lineNo(page, 1)).toHaveCount(1);
    await expect(noMatch(page)).toBeHidden();
  });

  test('is loaded at the top behind routine lines', async ({ page, skipper }) => {
    const levels = ['WARN', ...Array<string>(600).fill('INFO'), ...Array<string>(500).fill('WARN')];
    await stubLogStream(page, levels);
    await page.goto(`${skipper.baseURL}/`);
    await openLogsView(page);

    // The window holds the newest 500 warnings; the last line shows the stream is in.
    await expect(lineNo(page, 1101)).toHaveCount(1);
    await expect(shownLines(page)).toHaveCount(500);

    await page.locator('#log-pane').evaluate((pane) => {
      pane.scrollTop = 0;
    });
    await expect(lineNo(page, 1)).toHaveCount(1);
    await expect(shownLines(page)).toHaveCount(501);
  });
});

test.describe('UB24: an empty buffer', () => {
  test.use({ seedLogFilters: false });

  test('keeps the loading state whatever the filters say', async ({ page, skipper }) => {
    await stubLogStream(page, []);
    await page.goto(`${skipper.baseURL}/`);
    await openLogsView(page);
    const loading = page.locator('#log-empty');
    await expect(loading).toHaveText('Awaiting log output…');

    await chip(page, 'ERROR').click();
    await expect(chip(page, 'ERROR')).toHaveAttribute('aria-pressed', 'true');
    await expect(loading).toBeVisible();
    await expect(noMatch(page)).toBeHidden();

    await page.keyboard.type('zzz');
    await expect(page.locator('#log-filter-count')).toHaveText('0 hits');
    await expect(loading).toBeVisible();
    await expect(noMatch(page)).toBeHidden();
  });
});

test.describe('UB23: the empty result fits the display', () => {
  test.use({ startOptions: { stacks: ['web'] }, seedLogFilters: false });

  for (const viewport of [
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    test(`nothing scrolls sideways at ${viewport.width}x${viewport.height}`, async ({
      page,
      skipper,
    }) => {
      await page.setViewportSize(viewport);
      await openLiveLogs(page, skipper);
      await chip(page, 'ERROR').click();
      await expect(noMatch(page).getByRole('button')).toBeInViewport({ ratio: 1 });

      const fit = await page.evaluate(() => ({
        scroll: document.documentElement.scrollWidth,
        client: document.documentElement.clientWidth,
        past: [...document.querySelectorAll('#log-view *')]
          .filter((el) => !el.closest('.log-line'))
          .filter(
            (el) => el.getBoundingClientRect().right > document.documentElement.clientWidth + 0.5,
          )
          .map((el) => el.className),
      }));
      expect(fit.scroll).toBeLessThanOrEqual(fit.client);
      expect(fit.past).toEqual([]);
    });
  }
});

test.describe('UB25: one control for the live log', () => {
  test('there is no follow switch', async ({ page, skipper }) => {
    await openLiveLogs(page, skipper);
    await expect(allLines(page).first()).toBeVisible();

    const tools = page.locator('[data-testid="log-quick-bar"] button.btn');
    await expect(tools).toHaveCount(3);
    expect(await tools.evaluateAll((all) => all.map((b) => b.getAttribute('data-testid')))).toEqual([
      'log-search',
      'log-wrap',
      'log-fs',
    ]);
  });
});

test.describe('UB26: a live log at the end', () => {
  test('a live log at the end follows new lines', async ({ page, skipper }) => {
    await openScrollingLogs(page, skipper);
    await deployNewImage(page, skipper);

    await expect(allLines(page).last()).toBeInViewport();
    await expect(newPill(page)).toBeHidden();
  });
});

test.describe('UB27: a reader further up', () => {
  test('scrolled up, new lines do not move the view and the pill counts them', async ({
    page,
    skipper,
  }) => {
    await openScrollingLogs(page, skipper);
    await scrollToTop(page);
    const parked = await scrollTop(page);

    await deployNewImage(page, skipper);
    await expect(newPill(page)).toHaveText(/^↓ \d+ new lines$/);
    expect(await scrollTop(page)).toBe(parked);
  });
});

test.describe('UB28: back to the end', () => {
  test('the pill jumps to the end and following resumes', async ({ page, skipper }) => {
    const line = (ref: string) => allLines(page).filter({ hasText: `refs/heads/${ref}` });
    await openScrollingLogs(page, skipper);
    await scrollToTop(page);
    expect(await skipper.sendWebhook('refs/heads/parked')).toBe(200);
    await expect(newPill(page)).toHaveText('↓ 1 new line');

    await newPill(page).click();
    await expect(line('parked')).toBeInViewport();
    await expect(newPill(page)).toBeHidden();

    expect(await skipper.sendWebhook('refs/heads/again')).toBe(200);
    await expect(line('again')).toBeInViewport();
    await expect(newPill(page)).toBeHidden();
  });

  test('scrolling to the end by hand clears the pill', async ({ page, skipper }) => {
    await openScrollingLogs(page, skipper);
    await scrollToTop(page);
    expect(await skipper.sendWebhook('refs/heads/parked')).toBe(200);
    await expect(newPill(page)).toBeVisible();

    await page.locator('#log-pane').evaluate((p) => void (p.scrollTop = p.scrollHeight));
    await expect(newPill(page)).toBeHidden();
  });
});

test.describe('UB29: the end survives a layout change', () => {
  test('a search keeps a reader at the end there', async ({ page, skipper }) => {
    await openScrollingLogs(page, skipper);

    await page.locator('[data-testid="log-search"]').click();
    await page.locator('[data-testid="log-filter"]').fill('no such line');
    await expect(page.locator('#log-filter-count')).toHaveText('0 hits');
    await page.locator('[data-testid="log-search"]').click();
    await expect(allLines(page).last()).toBeInViewport();
  });

  test('leaving full screen starts at the end', async ({ page, skipper }) => {
    await openScrollingLogs(page, skipper);
    await page.locator('[data-testid="log-fs"]').click();
    await scrollToTop(page);
    await expect(allLines(page).last()).not.toBeInViewport();

    await page.keyboard.press('Escape');
    await expect(allLines(page).last()).toBeInViewport();
  });

  test('a filter change leaves a reader further up in place', async ({ page, skipper }) => {
    await openScrollingLogs(page, skipper);
    await scrollToTop(page);

    await page.locator('[data-testid="log-sev-ALL"]').click();
    expect(await scrollTop(page)).toBe(0);
  });

  test('a filter that empties the pane hides the pill', async ({ page, skipper }) => {
    await openScrollingLogs(page, skipper);
    await scrollToTop(page);
    expect(await skipper.sendWebhook('refs/heads/parked')).toBe(200);
    await expect(newPill(page)).toBeVisible();

    await page.locator('[data-testid="log-sev-ERROR"]').click();
    await expect(page.locator('[data-testid="log-show-all"]')).toBeVisible();
    await expect(newPill(page)).toBeHidden();
  });
});

test.describe('UB30: a resized window', () => {
  const line = (page: Page, ref: string) =>
    allLines(page).filter({ hasText: `refs/heads/${ref}` });

  test('a reader at the end stays there', async ({ page, skipper }) => {
    await openScrollingLogs(page, skipper);

    // Shorter only, then a phone and its rotation, which re-wraps the lines.
    for (const size of [
      { width: 1280, height: 400 },
      { width: 390, height: 844 },
      { width: 844, height: 390 },
    ]) {
      await page.setViewportSize(size);
      await expect(allLines(page).last()).toBeInViewport();
    }
    expect(await skipper.sendWebhook('refs/heads/resized')).toBe(200);
    await expect(line(page, 'resized')).toBeInViewport();
    await expect(newPill(page)).toBeHidden();
  });

  test('a reader further up stays put', async ({ page, skipper }) => {
    await openScrollingLogs(page, skipper);
    await scrollToTop(page);

    await page.setViewportSize({ width: 1280, height: 400 });
    expect(await skipper.sendWebhook('refs/heads/parked')).toBe(200);
    await expect(newPill(page)).toHaveText('↓ 1 new line');
    expect(await scrollTop(page)).toBe(0);
  });

  test('a line arriving in the same frame as a resize is followed', async ({ page, skipper }) => {
    await page.addInitScript(() => {
      window.EventSource = class extends EventSource {
        constructor(url: string | URL, init?: EventSourceInit) {
          super(url, init);
          if (String(url).includes('/api/logs')) Object.assign(window, { logSource: this });
        }
      };
    });
    await openScrollingLogs(page, skipper);

    // Both orders inside one task, so no resize or scroll handling runs in between.
    for (const [height, resizeFirst] of [
      ['300px', true],
      ['200px', false],
    ] as const) {
      await page.evaluate(
        ([height, resizeFirst]) => {
          const pane = document.getElementById('log-pane')!;
          const resize = () => Object.assign(pane.style, { flex: 'none', height });
          const arrive = () => {
            const entry = { id: resizeFirst ? 9001 : 9002, time: new Date().toISOString() };
            const data = JSON.stringify({ ...entry, level: 'INFO', msg: `frame ${height}` });
            const source = (window as unknown as { logSource: EventSource }).logSource;
            source.dispatchEvent(new MessageEvent('log', { data }));
          };
          if (resizeFirst) resize();
          arrive();
          if (!resizeFirst) resize();
        },
        [height, resizeFirst] as const,
      );
      await expect(allLines(page).filter({ hasText: `frame ${height}` })).toBeInViewport();
      await expect(newPill(page)).toBeHidden();
    }
  });
});

test.describe('UB31: wrap at the end', () => {
  test('turning wrap on keeps a reader at the end there', async ({ page, skipper }) => {
    // Line breaks in an attribute show only with wrap on.
    const body = Array.from({ length: 60 }, (_, i) => {
      const entry = { id: i + 1, time: new Date(i * 1000).toISOString(), level: 'INFO' };
      const attrs = { output: 'one\ntwo\nthree' };
      return `id: ${i + 1}\nevent: log\ndata: ${JSON.stringify({ ...entry, msg: `line ${i + 1}`, attrs })}\n\n`;
    }).join('');
    // The long retry keeps the ended stream from replaying within the test.
    await page.route('**/api/logs', (route) =>
      route.fulfill({ contentType: 'text/event-stream', body: `retry: 3600000\n\n${body}` }),
    );
    await page.goto(`${skipper.baseURL}/`);
    await openLogsView(page);
    await expect(allLines(page).last()).toContainText('line 60');
    await expect(allLines(page).last()).toBeInViewport();
    const height = () => page.locator('#log-pane').evaluate((p) => p.scrollHeight);
    const unwrapped = await height();

    await page.locator('[data-testid="log-wrap"]').click();
    expect(await height()).toBeGreaterThan(unwrapped + 100);
    await expect(allLines(page).last()).toBeInViewport();
  });
});
