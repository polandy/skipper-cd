import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';
import { openStackDetail } from '../fixtures/stack-detail';

// Maske U: deploy hooks in the UI (ADR-0038). See docs/dev/e2e-tests.md §4.22.
// Discovery mode; the repo skipper.yaml declares pre/post-deploy hooks (harmless `echo`s run via real `sh -c`). Running-hook cases block a hook on the harness hook-hold file so the phase stays observable without a wall-clock race.

// web has 2 pre + 1 post; the echoes succeed so the startup deploy settles.
const WEB_HOOKS = `stacks:
  web:
    hooks:
      pre_deploy:
        - "echo starting backup"
        - "echo dumping database"
      post_deploy:
        - "echo verifying deploy"
`;

// A pre_deploy hook blocking on the harness hook-hold file until releaseHook(), so the running phase never depends on timing; readiness:'listening' loads the page while the deploy is parked.
const WEB_HELD = `stacks:
  web:
    hooks:
      pre_deploy:
        - "echo starting backup"
        - 'while [ ! -f "$SKIPPER_E2E_HOOK_HOLD" ]; do sleep 0.05; done'
`;

// UU1 — Setup lists a stack's hook commands; a stack without hooks says nothing runs.
test.describe('UU1: hooks in Setup', () => {
  test.use({ startOptions: { stacks: ['web', 'api'], discovery: { repoConfig: WEB_HOOKS } } });

  test('Setup lists the commands of each phase', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await openStackDetail(page, 'api', 'setup');
    const detail = page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"]');
    await expect(detail).toHaveAttribute('data-stack', 'api');
    await expect(detail.locator('[data-row="pre_deploy"] dd')).toHaveText('Nothing runs before a deploy.');

    await page.locator('[data-testid="roster-row"][data-stack="web"] .roster-name').click();
    await expect(detail).toHaveAttribute('data-stack', 'web');
    await detail.locator('[data-testid="detail-tab"][data-tab="setup"]').click();
    const cmds = detail.locator('[data-testid="hooks-cmd"]');
    await expect(cmds).toHaveCount(3);
    await expect(detail.locator('[data-row="pre_deploy"] [data-testid="hooks-cmd"]')).toHaveCount(2);
    await expect(cmds.nth(0)).toContainText('echo starting backup');
    await expect(cmds.nth(2)).toContainText('echo verifying deploy');
  });
});

// UU2 — the hook's stdout is attributed to its stack in the log view ([web] prefix, matched by the stack filter).
test.describe('UU2: hook output attributed in the log', () => {
  test.use({ startOptions: { stacks: ['web'], discovery: { repoConfig: WEB_HOOKS } } });

  test('the echo hook output shows with a [web] prefix in the log', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="view-toggle"] button[data-view="logs"]').click();

    await page.keyboard.type('web', { delay: 20 });
    await expect(page.locator('[data-testid="log-filter"]')).toHaveValue('web');

    const line = page.locator('[data-testid="log-line"]').filter({ hasText: 'starting backup' });
    await expect(line).toBeVisible();
    await expect(line.locator('[data-testid="stack-prefix"]')).toHaveText('[web]');
  });
});

// UU3 — while a hook runs, the deploying row shows the phase; its console icon opens the hook log inline.
test.describe('UU3: running-hook phase + inline log', () => {
  test.use({
    startOptions: { stacks: ['web'], discovery: { repoConfig: WEB_HELD }, readiness: 'listening' },
  });

  test('the phase shows and the console icon opens an inline log panel', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    const row = page.locator('[data-testid="deploy-row"][data-stack="web"]');
    const phase = row.locator('[data-testid="hook-phase"]');
    await expect(phase).toBeVisible();
    await expect(phase).toContainText('pre_deploy hook');

    await phase.locator('[data-testid="clog-btn"]').click();
    const panel = page.locator('[data-testid="clog-panel"]');
    await expect(panel).toBeVisible();
    await expect(panel.locator('[data-testid="clog-body"]')).toContainText('starting backup');
    await expect(page.locator('[data-testid="deploys-table"]')).toBeVisible();

    skipper.releaseHook();
  });
});

// UU4 — the running-hook phase renders identically in the Stacks roster.
test.describe('UU4: running phase in the Stacks roster', () => {
  test.use({
    startOptions: { stacks: ['web'], discovery: { repoConfig: WEB_HELD }, readiness: 'listening' },
  });

  test('the roster row shows the same phase while a hook runs', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();

    const rrow = page.locator('[data-testid="roster-row"][data-stack="web"]');
    await expect(rrow.locator('[data-testid="hook-phase"]')).toContainText('pre_deploy hook');
    await rrow.click();
    const panel = page.locator('[data-testid="detail-panel"][data-stack="web"]');
    const setup = panel.locator('[data-testid="detail-tab"][data-tab="setup"]');
    await expect(setup).toHaveAttribute('data-hook-active', '1');
    await setup.click();
    const running = panel.locator('[data-row="pre_deploy"]');
    await expect(running).toHaveAttribute('data-hook-active', '1');
    await expect(running.locator('[data-testid="hook-phase"]')).toContainText('pre_deploy hook');
    await running.locator('[data-testid="hook-phase"] [data-testid="clog-btn"]').click();
    await expect(page.locator('[data-testid="clog-body"]')).toContainText('starting backup');

    skipper.releaseHook();
  });
});

// web declares hooks and a rollout.
const WEB_HOOKS_AND_ROLLOUT = `stacks:
  web:
    hooks:
      pre_deploy:
        - "echo starting backup"
    rollout:
      services: [app]
`;

const ROLLOUT_COMPOSE = `services:
  app:
    image: nginx:1.25
    labels:
      traefik.enable: "true"
      traefik.http.routers.web.rule: Host(\`web.test\`)
      traefik.http.services.web.loadbalancer.server.port: "80"
    healthcheck:
      test: ["CMD", "true"]
`;

// UU5 — Setup names the services a rollout cuts over.
test.describe('UU5: rollout in Setup', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      initialCompose: { web: ROLLOUT_COMPOSE },
      discovery: { repoConfig: WEB_HOOKS_AND_ROLLOUT },
    },
  });

  test('Setup names the rolled services', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, 'web', 'setup');
    const row = page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"] [data-row="rollout"]');
    await expect(row.locator('dd')).toHaveText('On for app');
    await expect(row.locator('[data-testid="rollout-service"]')).toHaveText(['app']);
  });
});

// UU6 — a hook log opened from Setup shares the one log panel with the Logs tab and belongs to its detail panel.
test.describe('UU6: the hook log opened from Setup', () => {
  test.use({
    startOptions: {
      stacks: ['web', 'api'],
      discovery: { repoConfig: WEB_HELD },
      readiness: 'listening',
      healthPoll: 1,
      initialHealth: { web: [{ Service: 'app', Image: 'nginx:1.27', State: 'running', Health: 'healthy' }] },
    },
  });

  const openHookLog = async (page: Page, baseURL: string) => {
    await page.goto(`${baseURL}/#stacks/web?tab=setup`);
    const detail = page.locator('[data-testid="detail-panel"][data-stack="web"]');
    await detail.locator('[data-testid="setup-row"] [data-testid="hook-phase"] [data-testid="clog-btn"]').click();
    await expect(page.locator('[data-testid="clog-panel"] .clog-scope')).toHaveText('· web · deploy hook');
    return detail;
  };

  test('the Logs tab replaces an open hook log with the container log', async ({ page, skipper }) => {
    const detail = await openHookLog(page, skipper.baseURL);
    const scope = page.locator('[data-testid="clog-panel"] .clog-scope');
    const logsTab = detail.locator('[data-testid="detail-tab"][data-tab="logs"]');

    await logsTab.click();
    await expect(scope).toHaveText('· web · all services');

    // The same with the Logs tab already selected, the hook log opened from the roster row.
    await page.locator('[data-testid="roster-row"][data-stack="web"] [data-testid="hook-phase"] [data-testid="clog-btn"]').click();
    await expect(scope).toHaveText('· web · deploy hook');
    await logsTab.click();
    await expect(scope).toHaveText('· web · all services');

    skipper.releaseHook();
  });

  test('closing or switching the detail closes its hook log', async ({ page, skipper }) => {
    const detail = await openHookLog(page, skipper.baseURL);
    await detail.locator('[data-testid="detail-close"]').click();
    await expect(detail).toHaveCount(0);
    await expect(page.locator('[data-testid="clog-panel"]')).toHaveCount(0);

    await openHookLog(page, skipper.baseURL);
    await page.locator('[data-testid="roster-row"][data-stack="api"]').click();
    await expect(page.locator('[data-testid="detail-panel"][data-stack="api"]')).toBeVisible();
    await expect(page.locator('[data-testid="clog-panel"]')).toHaveCount(0);

    skipper.releaseHook();
  });

  test('a hook log stays below its panel when the run rebuilds the list', async ({ page, skipper }) => {
    await openHookLog(page, skipper.baseURL);
    const row = page.locator('[data-testid="roster-row"][data-stack="web"]');
    await row.evaluate((el) => el.setAttribute('data-probe', 'before'));

    skipper.releaseHook();

    // The `stacks` snapshot after the run replaces every row.
    await expect(page.locator('[data-probe="before"]')).toHaveCount(0);
    const trailing = page.locator('[data-testid="detail-panel"][data-stack="web"] + [data-testid="clog-panel"]');
    await expect(trailing).toBeVisible();

    // Below 1200 px the column becomes a page; the log stays with its panel.
    await page.setViewportSize({ width: 1100, height: 800 });
    await expect(page.locator('[data-testid="detail-side"][data-detail-view="stacks"]')).toHaveAttribute('aria-modal', 'true');
    await expect(trailing).toBeVisible();
  });
});
