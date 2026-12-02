import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { test, expect } from '../fixtures/test';
import type { Page, Locator } from '@playwright/test';
import { openStackDetail } from '../fixtures/stack-detail';

// Maske AH: feedback & error states (T4.16 / T4.17). See docs/dev/e2e-tests.md §4.35.
// T4.17: the deploy table is a skeleton until the SSE `synced` marker (held via /api/events) confirms an empty history.
// T4.16: failed audit/diff/peer-diff fetches show a load-error + Retry. Deterministic, no timers.

const loadingState = (page: Page) => page.locator('[data-testid="loading-state"]');
const emptyState = (page: Page) => page.locator('[data-testid="empty-state"]');
const deployTable = (page: Page) => page.locator('#deploy-table');
const loadError = (scope: Page | Locator) => scope.locator('[data-testid="load-error"]');

// Answers the first hit with `status`, then passes through, so one handler drives both failure and Retry recovery.
async function failOnce(page: Page, glob: string, status: number) {
  let hits = 0;
  await page.route(glob, async (route) => {
    hits += 1;
    if (hits === 1) return route.fulfill({ status, body: 'boom' });
    return route.continue();
  });
}


// UAH1 — stack-free instance: the skeleton yields to the genuine-empty state once history replays, never the reverse.
test.describe('UAH1: loading skeleton yields to the empty state', () => {
  test.use({ startOptions: { stacks: [] } });

  test('skeleton shows while connecting, then "No deployments yet"', async ({ page, skipper }) => {
    // Hold the stream: the `synced` marker rides it.
    let release!: () => void;
    const gate = new Promise<void>((r) => (release = r));
    await page.route('**/api/events', async (route) => {
      await gate;
      await route.continue();
    });

    await page.goto(`${skipper.baseURL}/`);

    await expect(loadingState(page)).toBeVisible();
    await expect(emptyState(page)).toBeHidden();
    await expect(deployTable(page)).toBeHidden();

    release();

    await expect(loadingState(page)).toBeHidden();
    await expect(emptyState(page)).toBeVisible();
    await expect(emptyState(page)).toContainText('No deployments yet');
    await expect(deployTable(page)).toBeHidden();
  });
});

// UAH2 — with deploys, the skeleton yields to the table, never flashing the empty state.
test.describe('UAH2: loading skeleton yields to the deploy table', () => {
  test('skeleton shows while connecting, then the rows appear', async ({ page, skipper }) => {
    let release!: () => void;
    const gate = new Promise<void>((r) => (release = r));
    await page.route('**/api/events', async (route) => {
      await gate;
      await route.continue();
    });

    await page.goto(`${skipper.baseURL}/`);
    await expect(loadingState(page)).toBeVisible();
    await expect(deployTable(page)).toBeHidden();

    release();

    await expect(deployTable(page)).toBeVisible();
    await expect(page.locator('[data-testid="deploy-row"][data-stack="web"]')).toHaveCount(1);
    await expect(loadingState(page)).toBeHidden();
    await expect(emptyState(page)).toBeHidden();
  });
});


// UAH3 — the deploy-history fetch fails: amber load-error; Retry fills the panel with real records.
test.describe('UAH3: audit history load-error + retry', () => {
  test('a failed history fetch shows a retryable error, then loads', async ({ page, skipper }) => {
    await failOnce(page, '**/api/audit**', 500);
    await page.goto(`${skipper.baseURL}/`);

    await openStackDetail(page, 'web', 'history');

    const panel = page.locator('[data-testid="audit-panel"]');
    const err = loadError(panel);
    await expect(err).toBeVisible();
    await expect(err).toContainText("Couldn't load deploy history");
    await expect(panel).not.toContainText('No recorded deploys');

    await err.locator('[data-testid="load-retry"]').click();
    await expect(loadError(panel)).toHaveCount(0);
    await expect(panel.locator('[data-testid="audit-row"]')).toHaveCount(1);
  });
});

// UAH4 — the diff fetch fails: a load-error instead of a silent drop to the file list; Retry recovers.
test.describe('UAH4: diff load-error + retry', () => {
  test('a failed diff fetch shows a retryable error, then the diff', async ({ page, skipper }) => {
    await failOnce(page, '**/api/events/*/diffs', 500);
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    const diffRow = page.locator(
      '[data-testid="deploy-row"][data-stack="web"][data-status="success"][data-has-diffs="1"]',
    );
    await expect(diffRow).toHaveCount(1);

    await diffRow.locator('.stack-name').click();
    const err = loadError(page);
    await expect(err).toBeVisible();
    await expect(err).toContainText("Couldn't load the diff");
    await expect(page.locator('[data-testid="diff-panel"]')).toHaveCount(0);
    await expect(page.locator('.dp-pane [data-testid="load-error"]')).toBeVisible();
    await expect(page.locator('[data-testid="detail-facts"]')).toBeVisible();

    await err.locator('[data-testid="load-retry"]').click();
    await expect(loadError(page)).toHaveCount(0);
    await expect(page.locator('[data-testid="diff-panel"]')).toBeVisible();
  });
});

// UAH5 — the peer-diff proxy fails: the detail keeps its facts and shows a load-error in Changes; Retry loads the diff.
const hostB = {
  name: 'host-b',
  snapshot: {
    stacks: {
      roster: [{ name: 'gitea', disabled: false, last_status: 'success', last_at: new Date().toISOString(), last_commit: 'aaa1111' }],
      disabled: [],
    },
    health: { stacks: {} },
    app_links: { stacks: {} },
  },
  audit: [{ stack: 'gitea', status: 'success', timestamp: new Date().toISOString(), duration_ms: 1400, changed_files: 1, commit_sha: 'aaa1111', id: 42 }],
  diffs: {
    '42': {
      diffs: { 'docker-compose.yml': 'diff --git a/docker-compose.yml b/docker-compose.yml\n-  image: gitea:1.21\n+  image: gitea:1.22\n' },
      commits: [{ sha: 'aaa1111', subject: 'bump gitea', author: 'a', date: new Date().toISOString() }],
    },
  },
};

test.describe('UAH5: peer-diff load-error + retry', () => {
  test.use({ startOptions: { stacks: ['web'], hostName: 'host-a', peers: [hostB] } });

  test('an unreachable peer shows a retryable error, then the peer diff', async ({ page, skipper }) => {
    await failOnce(page, '**/api/peers/*/events/*/diffs', 502);
    await page.goto(`${skipper.baseURL}/`);

    const peerRow = page.locator('[data-testid="deploy-row"][data-host="host-b"][data-stack="gitea"]');
    await expect(peerRow).toBeVisible();
    await peerRow.click();

    const detail = page.locator('[data-testid="detail-panel"][data-kind="deploy"][data-host="host-b"]');
    await expect(detail.locator('[data-testid="detail-facts"]')).toContainText('aaa1111');
    const err = loadError(detail);
    await expect(err).toBeVisible();
    await expect(err).toContainText('reach host-b');

    await err.locator('[data-testid="load-retry"]').click();
    await expect(loadError(detail)).toHaveCount(0);
    await expect(detail.locator('[data-testid="diff-panel"]')).toBeVisible();
    await expect(detail.locator('[data-testid="diff-panel"]')).toContainText('gitea:1.22');
  });
});

// UAH6 — only a 404 is "no history": a 403 (proxy, host check) is a load-error, not an empty list.
test.describe('UAH6: non-404 audit failure is a load-error', () => {
  test('a 403 on the history fetch shows the retryable error', async ({ page, skipper }) => {
    await failOnce(page, '**/api/audit**', 403);
    await page.goto(`${skipper.baseURL}/`);

    await openStackDetail(page, 'web', 'history');

    const panel = page.locator('[data-testid="audit-panel"]');
    await expect(loadError(panel)).toBeVisible();
    await expect(panel).not.toContainText('No recorded deploys');
  });
});

// UAH7 — blocked storage (every access throws) must not give an empty page.
test.describe('UAH7: blocked localStorage still renders the app', () => {
  test('the deploy table paints with a throwing localStorage', async ({ page, skipper }) => {
    await page.addInitScript(() => {
      Object.defineProperty(window, 'localStorage', {
        get() {
          throw new DOMException('blocked', 'SecurityError');
        },
      });
    });
    await page.goto(`${skipper.baseURL}/`);

    await expect(page.locator('[data-testid="deploy-row"][data-stack="web"]')).toHaveCount(1);
  });
});

// UAH8 — a stack the snapshot flags no_icon gets the monogram without an icon request.
test.describe('UAH8: no_icon stack skips the icon request', () => {
  test.use({ startOptions: { stacks: ['web', 'db'] } });

  test('the flagged stack is never requested, the unflagged one is', async ({ page, skipper }) => {
    // A cached icon-set miss is what flags a stack no_icon.
    const iconsDir = join(dirname(skipper.stateDir), 'icons');
    mkdirSync(iconsDir, { recursive: true });
    writeFileSync(join(iconsDir, 'web.missing'), '');

    const requested: string[] = [];
    page.on('request', (req) => {
      const m = new URL(req.url()).pathname.match(/^\/api\/icons\/([^/]+)$/);
      if (m) requested.push(m[1]);
    });
    await page.goto(`${skipper.baseURL}/`);

    const chip = (stack: string) =>
      page.locator(`[data-testid="deploy-row"][data-stack="${stack}"] [data-testid="stack-icon"]`);
    await expect(chip('web')).toHaveClass(/mono/);
    await expect(chip('db')).toBeVisible();
    await expect.poll(() => requested).toContain('db');
    expect(requested).not.toContain('web');
  });
});
