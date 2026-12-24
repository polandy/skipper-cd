import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske AO: registry update check (ADR-0054). See docs/dev/e2e-tests.md §4.41.
// Covers the newer tag on the row (UAO1), panel markers + head summary (UAO2), the rebuilt form (UAO3), the unmarked control stack (UAO4),
// minor beside major (UAO5) and a failed check, also at phone and tablet widths (UAO6).

const UPSTREAM_DIGEST = 'sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
const OLD_LOCAL_DIGEST = 'sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb';

test.use({
  startOptions: {
    stacks: ['gitea', 'proxy', 'plain', 'db', 'dark', 'mq'],
    healthPoll: 1,
    initialCompose: {
      gitea: 'services:\n  server:\n    image: {{registry}}/gitea/gitea:1.22.3\n',
      proxy: 'services:\n  traefik:\n    image: {{registry}}/traefik:v3.1\n',
      plain: 'services:\n  app:\n    image: {{registry}}/plain:1.0.0\n',
      db: 'services:\n  postgres:\n    image: {{registry}}/postgres:16.4\n',
      dark: 'services:\n  app:\n    image: {{registry}}/dark:1.0.0\n',
      mq: 'services:\n  broker:\n    image: {{registry}}/mq:3.0\n',
    },
    initialHealth: {
      gitea: [
        {
          Service: 'server',
          Name: 'gitea-server-1',
          Image: '{{registry}}/gitea/gitea:1.22.3',
          State: 'running',
          Health: 'healthy',
        },
      ],
      proxy: [
        {
          Service: 'traefik',
          Name: 'proxy-traefik-1',
          Image: '{{registry}}/traefik:v3.1',
          State: 'running',
          Health: 'healthy',
        },
      ],
      plain: [
        {
          Service: 'app',
          Name: 'plain-app-1',
          Image: '{{registry}}/plain:1.0.0',
          State: 'running',
          Health: 'healthy',
        },
      ],
      db: [
        {
          Service: 'postgres',
          Name: 'db-postgres-1',
          Image: '{{registry}}/postgres:16.4',
          State: 'running',
          Health: 'healthy',
        },
      ],
      dark: [
        {
          Service: 'app',
          Name: 'dark-app-1',
          Image: '{{registry}}/dark:1.0.0',
          State: 'running',
          Health: 'healthy',
        },
      ],
      mq: [
        {
          Service: 'broker',
          Name: 'mq-broker-1',
          Image: '{{registry}}/mq:3.0',
          State: 'running',
          Health: 'healthy',
        },
      ],
    },
    updateCheck: {
      tags: {
        // gitea: a newer same-shape tag exists → `1.22.3 ⇡ 1.22.6`.
        'gitea/gitea': ['1.21.0', '1.22.3', '1.22.6', 'latest'],
        // proxy: nothing newer, so the digest decides → `v3.1 ⇡ rebuilt`.
        traefik: ['v3.0', 'v3.1'],
        // plain: nothing newer and the digest matches → no marker.
        plain: ['1.0.0'],
        // db: a minor and a major; mq: only a major. dark has no entry, so its check fails.
        postgres: ['16.4', '16.6', '17.2'],
        mq: ['3.0', '4.0'],
      },
      digest: UPSTREAM_DIGEST,
      repoDigests: {
        '{{registry}}/traefik:v3.1': [`{{registry}}/traefik@${OLD_LOCAL_DIGEST}`],
        '{{registry}}/plain:1.0.0': [`{{registry}}/plain@${UPSTREAM_DIGEST}`],
        '{{registry}}/mq:3.0': [`{{registry}}/mq@${UPSTREAM_DIGEST}`],
      },
    },
  },
});

const stacksBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const row = (page: Page, stack: string) => page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);
const versionCell = (page: Page, stack: string) => row(page, stack).locator('[data-testid="roster-version"]');
const updateWord = (page: Page, stack: string) => row(page, stack).getByTestId('stack-update');

// overflow reports the page's sideways scroll and the Stacks view's elements that reach past the viewport.
const overflow = (page: Page) =>
  page.evaluate(() => {
    const root = document.documentElement;
    const past = [...document.querySelectorAll('[data-testid="stacks-view"] *')].filter(
      (el) => el.getBoundingClientRect().right > root.clientWidth + 0.5,
    );
    return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
  });

// The check runs after the startup deploys, so the marker arrives by SSE republish; await it per case.
async function openStacks(page: Page, baseURL: string): Promise<void> {
  await page.goto(`${baseURL}/`);
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
}

// UAO1 — a newer same-shape tag reads as its size and version in the Update cell.
test('UAO1: a roster row names a newer tag in its Update cell', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(updateWord(page, 'gitea')).toHaveText('patch 1.22.6');
  await expect(updateWord(page, 'gitea')).toHaveAttribute('title', 'server: patch 1.22.6');
  await expect(versionCell(page, 'gitea').locator('.td-cur')).toHaveText('1.22.3');
  await expect(versionCell(page, 'gitea').locator('.td-upd')).toHaveCount(0);
});

// UAO2 — the containers panel marks the service and its head sums up the updates.
test('UAO2: the containers panel carries per-service markers and the head summary', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(updateWord(page, 'gitea')).toBeVisible();
  await row(page, 'gitea').click();
  const panel = page.locator('[data-testid="health-panel"]');
  await expect(panel).toBeVisible();
  const meta = panel.locator('[data-testid="update-check-meta"]');
  await expect(meta).toHaveText(/⇡ 1 update · checked .+ ago/);
  await expect(
    panel.locator('[data-testid="health-service"]').filter({ hasText: 'server' }).locator('.td-upd'),
  ).toHaveText('⇡1.22.6');
});

// UAO3 — a moved upstream digest reads as rebuilt.
test('UAO3: a republished tag reads as rebuilt', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(updateWord(page, 'proxy')).toHaveText('rebuilt');
  await expect(updateWord(page, 'proxy')).toHaveAttribute('title', 'traefik: rebuilt');
});

// UAO4 — a current stack shows no marker and no summary.
test('UAO4: an up-to-date stack shows no marker and no head summary', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
// Positive signal: gitea is marked, so the check has run and plain's absence means something.
  await expect(updateWord(page, 'gitea')).toBeVisible();
  await expect(versionCell(page, 'plain').locator('.tag-delta')).toBeVisible();
  await expect(updateWord(page, 'plain')).toHaveCount(0);
  await row(page, 'plain').click();
  const panel = page.locator('[data-testid="health-panel"]');
  await expect(panel).toBeVisible();
  await expect(panel.locator('[data-testid="update-check-meta"]')).toHaveCount(0);
});

// UAO5 — the applicable update leads; the major is in the title and the panel.
test('UAO5: a minor update leads and the major version is a second, dimmed fact', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(updateWord(page, 'db')).toHaveText('minor 16.6');
  await expect(updateWord(page, 'db')).toHaveAttribute('title', 'postgres: minor 16.6, major 17.2');
  // A major that is the only update stays on the row.
  await expect(updateWord(page, 'mq')).toHaveText('major 4.0');
  await expect(updateWord(page, 'mq')).toHaveAttribute('data-level', 'major');
  await row(page, 'db').click();
  const line = page.locator('[data-testid="health-panel"] [data-testid="health-service"]');
  await expect(line.locator('.td-upd[data-level="minor"]')).toBeVisible();
  await expect(line.locator('.td-upd[data-level="major"]')).toBeVisible();
  await expect(line.locator('.td-upd[data-level="major"]')).toHaveText('⇡major 17.2');
});

// UAO6 — a registry that does not answer is not "up to date".
test('UAO6: a failed check is named in the panel head', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  // Positive signal: gitea is marked, so the check has run.
  await expect(updateWord(page, 'gitea')).toBeVisible();
  await row(page, 'dark').click();
  await expect(page.locator('[data-testid="update-check-meta"]')).toHaveText('check failed, no result yet');
  for (const size of [
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    await page.setViewportSize(size);
    // The layout class follows a resize by one event: wait for it before measuring.
    await expect(page.getByTestId('roster-list')).toHaveClass(size.width < 1000 ? /two-line/ : /^(?!.*two-line)/);
    expect(await overflow(page), `${size.width}x${size.height}`).toEqual({ page: 0, past: [] });
  }
  // The head's longest text needs an earlier good check, which the stub cannot stage: render it in place.
  await page.setViewportSize({ width: 360, height: 800 });
  await page.evaluate(() => {
    const w = window as unknown as { updateCheckMetaHTML: (...args: unknown[]) => string };
    const good = new Date(Date.now() - 95 * 3_600_000).toISOString();
    document.querySelector('[data-testid="update-check-meta"]')!.outerHTML = w.updateCheckMetaHTML(12, '', Date.now(), { app: good });
  });
  await expect(page.locator('[data-testid="update-check-meta"]')).toContainText('last result from');
  expect(await overflow(page), 'longest head text').toEqual({ page: 0, past: [] });
});
