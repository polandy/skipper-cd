import { test, expect } from '../fixtures/test';
import { openStackDetail } from '../fixtures/stack-detail';

// Maske M: per-stack deploy history (audit log, ADR-0033). See docs/dev/e2e-tests.md §4.14.
// The History tab of a Stacks detail lists the stack's durable outcomes from /api/audit; real deploys give two `success` records. Behaviour-only (no snapshot).

const webRows = (page: import('@playwright/test').Page) =>
  page.locator('[data-testid="deploy-row"][data-stack="web"]');

// Drives a second `web` deploy and waits for both outcomes, since the panel is fetched once on open.
async function twoDeploys(page: import('@playwright/test').Page, skipper: import('../fixtures/harness').Skipper) {
  await page.goto(`${skipper.baseURL}/`);
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect
    .poll(async () => (await (await fetch(`${skipper.baseURL}/api/audit?stack=web`)).json()).length)
    .toBe(2);
  await expect(webRows(page)).toHaveCount(2);
}

// UM1 — the history panel lists the stack's terminal outcomes, newest first.
test.describe('UM1: per-stack deploy history', () => {
  test('opens on the Stacks detail and lists past deploys', async ({ page, skipper }) => {
    await twoDeploys(page, skipper);
    await openStackDetail(page, 'web', 'history');

    const panel = page.locator('[data-testid="detail-panel"] [data-testid="audit-panel"]');
    await expect(panel).toHaveCount(1);

    await expect(panel).toContainText('Tap a deploy for its output and what changed.');
    const rows = panel.locator('[data-testid="history-entry"]');
    await expect(rows).toHaveCount(2);
    await expect(rows.first()).toHaveAttribute('data-status', 'success');
    await expect(rows.first()).toHaveAttribute('aria-expanded', 'false');
    await expect(rows.first().locator('.ar-sha')).toHaveText(/^[0-9a-f]{7}$/);
    await expect(rows.first().locator('.ar-status')).toContainText('success');
    await expect(rows.first().locator('.ar-files')).toHaveText('1 file');
    expect((await rows.first().boundingBox())!.height).toBeGreaterThanOrEqual(44);

    await page.locator('[data-testid="detail-close"]').click();
    await expect(panel).toHaveCount(0);
  });
});

// UM5 — the history folds runs of routine outcomes (UI_SPEC "Deploy history"); the toggle shows the verbatim list and commit chips keep each deploy reachable.
test.describe('UM5: routine outcomes fold, verbatim list behind the toggle', () => {
  test('a run of successes becomes one summary line the toggle unfolds', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    // Await each bump via the audit log: concurrent webhooks coalesce (CLAUDE.md invariant 7), so a burst would record fewer than four runs.
    const records = async () =>
      (await (await fetch(`${skipper.baseURL}/api/audit?stack=web`)).json()).length;
    let want = 1;
    for (const tag of ['1.26', '1.27', '1.28', '1.29']) {
      await expect.poll(records).toBe(want);
      skipper.setStackImage('web', tag);
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
      want++;
    }
    await expect.poll(records).toBe(5);

    await openStackDetail(page, 'web', 'history');
    const panel = page.locator('[data-testid="audit-panel"]');

    await expect(panel.locator('[data-testid="history-entry"]')).toHaveCount(1);
    const fold = panel.locator('[data-testid="audit-fold"]');
    await expect(fold).toHaveAttribute('data-status', 'success');
    await expect(fold).toContainText('4 more successful deploys, folded because nothing went wrong');

    const toggle = panel.locator('[data-testid="audit-fold-toggle"]');
    await expect(toggle).toHaveText('all 5 deploys');
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await toggle.click();
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');
    await expect(toggle).toHaveText('fold routine outcomes');
    await expect(panel.locator('.ap-raw .audit-row')).toHaveCount(5);
    await expect(fold).toBeHidden();
    const controls = await toggle.getAttribute('aria-controls');
    await expect(page.locator(`#${controls}`)).toBeVisible();

    await toggle.click();
    await expect(fold).toBeVisible();
    await expect(toggle).toHaveText('all 5 deploys');
  });
});

// UM6 — a history with nothing routine to fold renders verbatim: no fold line, no toggle.
test.describe('UM6: a short history keeps every row and offers no toggle', () => {
  test('two deploys render as two rows', async ({ page, skipper }) => {
    await twoDeploys(page, skipper);
    await openStackDetail(page, 'web', 'history');
    const panel = page.locator('[data-testid="audit-panel"]');
    await expect(panel.locator('[data-testid="history-entry"]')).toHaveCount(2);
    await expect(panel.locator('[data-testid="audit-fold"]')).toHaveCount(0);
    await expect(panel.locator('[data-testid="audit-fold-toggle"]')).toHaveCount(0);
  });
});

// UM7 — a repeated failure is one record with its count (ADR-0056); the collapse respects cause, so the startup failure (no previous commit to restore) stays a separate incident.
test.describe('UM7: a repeated failure is one counted record, split by cause', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      stubEnv: { STUB_DOCKER_FAIL_ON: 'up' },
      readiness: 'listening',
    },
  });

  test('the repeats collapse into one record while a differently-worded failure stays its own', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    const recs = async () =>
      (await (await fetch(`${skipper.baseURL}/api/audit?stack=web`)).json()) as Array<{
        error?: string;
        repeat_count?: number;
      }>;

    // Count occurrences, not records: collapsed repeats stop growing the record count, so the next push could land mid-run and coalesce away (invariant 7).
    const attempts = async () =>
      (await recs()).reduce((sum, r) => sum + Math.max(r.repeat_count ?? 0, 1), 0);

    await expect.poll(attempts).toBe(1);
    let want = 1;
    for (const tag of ['1.26', '1.27', '1.28']) {
      skipper.setStackImage('web', tag);
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
      want++;
      await expect.poll(attempts).toBe(want);
    }

    const settled = await recs();
    expect(settled).toHaveLength(2);
    expect(settled[0].repeat_count).toBe(3);
    expect(settled[1].error).toMatch(/no previous commit available for rollback/);
    expect(settled[1].repeat_count ?? 0).toBe(0);

    await openStackDetail(page, 'web', 'history');
    const panel = page.locator('[data-testid="audit-panel"]');

    const rows = panel.locator('[data-testid="history-entry"]');
    await expect(rows).toHaveCount(2);
    await expect(rows.first()).toHaveAttribute('data-status', 'failed');
    await expect(rows.first().locator('[data-testid="repeat-note"]')).toHaveText('tried 3×');
    await expect(panel.locator('[data-testid="audit-fold"]')).toHaveCount(0);
  });
});

type Page = import('@playwright/test').Page;

const history = (page: Page) => page.locator('[data-testid="detail-panel"] [data-testid="audit-panel"]');
const entries = (page: Page) => history(page).locator('[data-testid="history-entry"]');
const opened = (page: Page) => history(page).locator('[data-testid="history-detail"]');

// Diff requests the page made, by path.
function diffRequests(page: Page) {
  const seen: string[] = [];
  page.on('request', (r) => {
    if (r.url().endsWith('/diffs')) seen.push(new URL(r.url()).pathname);
  });
  return seen;
}

test.describe('an opened history entry', () => {
  test('UM8: an entry opens and shows what changed', async ({ page, skipper }) => {
    await twoDeploys(page, skipper);
    const requests = diffRequests(page);
    await openStackDetail(page, 'web', 'history');
    const entry = entries(page).first();
    await entry.click();

    await expect(entry).toHaveAttribute('aria-expanded', 'true');
    await expect(opened(page)).toContainText('What changed · 1 file');
    await expect(opened(page).locator('[data-testid="diff-panel"] .diff-add')).toContainText('nginx:1.26');
    await expect(opened(page)).not.toContainText('Output');

    await entry.click();
    await expect(opened(page)).toHaveCount(0);
    await expect(entry).toHaveAttribute('aria-expanded', 'false');
    await entry.click();
    await expect(opened(page).locator('[data-testid="diff-panel"]')).toBeVisible();
    expect(requests).toHaveLength(1);
  });

  test('UM10: only one entry is open at a time', async ({ page, skipper }) => {
    await twoDeploys(page, skipper);
    await openStackDetail(page, 'web', 'history');
    await entries(page).first().click();
    await expect(opened(page)).toHaveCount(1);
    await entries(page).nth(1).click();
    await expect(entries(page).nth(1)).toHaveAttribute('aria-expanded', 'true');
    await expect(entries(page).first()).toHaveAttribute('aria-expanded', 'false');
    await expect(opened(page)).toHaveCount(1);
  });

  test('UM12: the stack head has no jump to the deploy list', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, 'web');
    const head = page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"] .dp-head');
    await expect(head.locator('[data-testid="detail-close"]')).toBeVisible();
    await expect(head.locator('[data-testid="jump-btn"]')).toHaveCount(0);
  });

  test('UM13: an opened entry stays open when a deploy refreshes the tab', async ({ page, skipper }) => {
    await twoDeploys(page, skipper);
    await openStackDetail(page, 'web', 'history');
    await entries(page).first().click();
    await expect(opened(page).locator('[data-testid="diff-panel"]')).toContainText('nginx:1.26');
    const id = await entries(page).first().getAttribute('data-entry');

    skipper.setStackImage('web', '1.27');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    await expect(entries(page)).toHaveCount(3);
    await expect(history(page).locator(`[data-entry="${id}"]`)).toHaveAttribute('aria-expanded', 'true');
    await expect(opened(page).locator('[data-testid="diff-panel"]')).toContainText('nginx:1.26');
  });

  test('UM14: the diff says when it failed to load or is gone', async ({ page, skipper }) => {
    await twoDeploys(page, skipper);
    let status = 500;
    await page.route('**/api/events/*/diffs', (route) => route.fulfill({ status, body: 'no' }));
    await openStackDetail(page, 'web', 'history');
    await entries(page).first().click();
    await expect(opened(page)).toContainText('Could not load what changed.');
    const again = opened(page).getByRole('button', { name: 'Try again' });
    status = 404;
    await again.click();
    await expect(entries(page).first()).toBeFocused();
    await expect(opened(page)).toContainText(
      'The diff of this deploy is no longer kept. The commit is on the forge.',
    );
    await expect(again).toHaveCount(0);
  });

  test('UM17: a diff of two files expands per file and stays expanded', async ({ page, skipper }) => {
    await page.route('**/api/events/*/diffs', (route) =>
      route.fulfill({ json: { diffs: { 'web/docker-compose.yml': '+first-line\n', 'web/app.env': '+second-line\n' } } }),
    );
    await twoDeploys(page, skipper);
    await openStackDetail(page, 'web', 'history');
    const entry = entries(page).first();
    await entry.click();
    const headers = opened(page).locator('.diff-file-header');
    await expect(headers).toHaveCount(2);
    await expect(opened(page).getByText('first-line')).toBeHidden();

    await headers.first().click();
    await expect(opened(page).getByText('first-line')).toBeVisible();
    await expect(opened(page).getByText('second-line')).toBeHidden();

    // Closing and reopening rebuilds the body, as a refresh does.
    await entry.click();
    await entry.click();
    await expect(opened(page).getByText('first-line')).toBeVisible();
    await expect(opened(page).getByText('second-line')).toBeHidden();

    await headers.first().click();
    await expect(opened(page).getByText('first-line')).toBeHidden();
  });

  test('UM18: an event kept without a diff says so', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(webRows(page)).toHaveCount(1);
    await openStackDetail(page, 'web', 'history');
    await entries(page).first().click();
    await expect(opened(page).locator('[data-testid="history-diff"]')).toHaveText('No diff recorded.');
  });

  for (const size of [
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    test(`UM15: an opened entry fits ${size.width}x${size.height}`, async ({ page, skipper }) => {
      await page.setViewportSize(size);
      await twoDeploys(page, skipper);
      await openStackDetail(page, 'web', 'history');
      await entries(page).first().click();
      await expect(opened(page).locator('[data-testid="diff-panel"]')).toBeVisible();
      const fit = await page.evaluate(() => {
        const root = document.documentElement;
        // Diff lines scroll inside .diff-content: code is not wrapped.
        const past = [...document.querySelectorAll<HTMLElement>('.audit-panel *')]
          .filter((e) => !e.closest('.diff-content') && e.getBoundingClientRect().right > root.clientWidth + 1)
          .map((e) => e.className);
        return { overflow: root.scrollWidth - root.clientWidth, past };
      });
      expect(fit.overflow).toBeLessThanOrEqual(0);
      expect(fit.past).toEqual([]);
    });
  }
});

// UM9 — with every `up` failing, the failed entry holds its output.
test.describe('a failed deploy in the history', () => {
  test.use({ startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_ON: 'up' }, readiness: 'listening' } });

  test('UM9: a failed deploy shows its output', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect
      .poll(async () => (await (await fetch(`${skipper.baseURL}/api/audit?stack=web`)).json()).length)
      .toBe(1);
    await openStackDetail(page, 'web', 'history');
    await entries(page).first().click();
    await expect(opened(page).locator('[data-testid="history-output"]')).toContainText('docker compose up');
  });
});

// UM11 — the fold line is itself the way into the folded deploys.
test.describe('folded successes', () => {
  test('UM11: unfold on a tap, and each opens', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    const records = async () =>
      (await (await fetch(`${skipper.baseURL}/api/audit?stack=web`)).json()).length;
    let want = 1;
    for (const tag of ['1.26', '1.27', '1.28']) {
      await expect.poll(records).toBe(want);
      skipper.setStackImage('web', tag);
      expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
      want++;
    }
    await expect.poll(records).toBe(4);
    await openStackDetail(page, 'web', 'history');
    await history(page).locator('[data-testid="audit-fold"]').click();

    const rows = history(page).locator('.ap-raw .audit-row');
    await expect(rows).toHaveCount(4);
    await expect(rows.nth(1)).toBeFocused();
    await rows.nth(1).click();
    await expect(history(page).locator('.ap-raw [data-testid="history-detail"]')).toContainText('nginx:1.27');
    await expect(opened(page)).toHaveCount(1);
  });
});

// UM16 — a peer's entry fetches its diff through the primary's proxy.
test.describe('a peer history entry', () => {
  test.use({
    startOptions: {
      stacks: ['api'],
      hostName: 'host-a',
      peers: [
        {
          name: 'host-b',
          snapshot: { stacks: { roster: [{ name: 'gitea', disabled: false, last_status: 'success' }], disabled: [] } },
          audit: [
            { stack: 'gitea', status: 'success', timestamp: '2026-01-02T00:00:00Z', changed_files: 1, id: 7 },
            { stack: 'gitea', status: 'failed', timestamp: '2026-01-01T00:00:00Z', changed_files: 1, id: 8 },
          ],
          diffs: {
            '8': {},
            '7': {
              diffs: { 'docker-compose.yml': '+  image: gitea:1.22\n' },
              commits: [{ sha: 'abc1234', subject: 'bump gitea' }],
            },
          },
        },
      ],
    },
  });

  test('UM16: it opens with the diff and commits of its host', async ({ page, skipper }) => {
    const requests = diffRequests(page);
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, 'gitea', 'history');
    await entries(page).first().click();
    await expect(opened(page)).toContainText('gitea:1.22');
    await expect(opened(page)).toContainText('bump gitea');
    expect(requests).toEqual(['/api/peers/host-b/events/7/diffs']);
  });

  test('UM19: a peer event kept without a diff says so', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, 'gitea', 'history');
    await entries(page).nth(1).click();
    await expect(opened(page).locator('[data-testid="history-diff"]')).toHaveText('No diff recorded.');
  });
});

// UM20 — the drift of a heal reaches the History tab from the deploy event of the same id.
test.describe('a healed history entry', () => {
  const health = (app: string) => [
    { Service: 'app', State: 'running', Health: app },
    { Service: 'db', State: 'running', Health: 'healthy' },
  ];
  test.use({
    startOptions: {
      stacks: ['web'],
      healthPoll: 1,
      selfHeal: true,
      selfHealMinUnhealthyPolls: 1,
      selfHealCooldownSeconds: 1,
      selfHealMaxAttempts: 5,
      initialHealth: { web: health('healthy') },
    },
  });

  test('UM20: it says why skipper stepped in', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(webRows(page)).toHaveCount(1);
    const ups = skipper.dockerUps('web');
    skipper.setStackHealth('web', health('unhealthy'));
    await expect(() => expect(skipper.dockerUps('web')).toBeGreaterThan(ups)).toPass();
    skipper.setStackHealth('web', health('healthy'));
    await expect(page.locator('[data-testid="deploy-row"][data-status="healed"]').first()).toBeVisible();

    await openStackDetail(page, 'web', 'history');
    await history(page).locator('[data-testid="history-entry"][data-status="healed"]').first().click();
    await expect(opened(page)).toContainText('Why skipper stepped in');
    const drift = opened(page).locator('[data-testid="heal-drift"]');
    await expect(drift.getByText('app', { exact: true })).toBeVisible();
    await expect(drift.getByText('unhealthy', { exact: true })).toBeVisible();
  });
});
