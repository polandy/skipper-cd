import { test, expect } from '../fixtures/test';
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

// UU1 — a stack with hooks shows the badge (pre+post count) and a panel of its commands; a stack without hooks has none.
test.describe('UU1: hooks badge + panel', () => {
  test.use({ startOptions: { stacks: ['web', 'api'], discovery: { repoConfig: WEB_HOOKS } } });

  test('badge shows pre+post and opens a panel of the commands', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    await openStackDetail(page, 'api');
    const detail = page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"]');
    await expect(detail).toHaveAttribute('data-stack', 'api');
    await expect(detail.locator('[data-testid="detail-close"]')).toBeVisible();
    await expect(detail.locator('[data-testid="hooks-badge"]')).toHaveCount(0);

    await page.locator('[data-testid="roster-row"][data-stack="web"] .roster-name').click();
    await expect(detail).toHaveAttribute('data-stack', 'web');
    const badge = detail.locator('[data-testid="hooks-badge"]');
    await expect(badge).toBeVisible();
    await expect(badge).toContainText('2+1');
    await expect(badge).toHaveAttribute('title', /pre-deploy hooks: 2/);

    await badge.click();
    const panel = page.locator('[data-testid="hooks-panel"]');
    await expect(panel).toBeVisible();
    const cmds = panel.locator('[data-testid="hooks-cmd"]');
    await expect(cmds).toHaveCount(3);
    await expect(cmds.nth(0)).toContainText('echo starting backup');
    await expect(cmds.nth(2)).toContainText('echo verifying deploy');

    await badge.click();
    await expect(panel).toHaveCount(0);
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

// UU3 — while a hook runs, the deploying row shows the phase and a pulsing badge; the console icon opens the hook log inline.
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
    await expect(row.locator('[data-testid="hooks-badge"]')).toHaveCount(0);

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
    await expect(rrow.locator('[data-testid="hooks-badge"]')).toHaveCount(0);
    await rrow.click();
    const panel = page.locator('[data-testid="detail-panel"][data-stack="web"]');
    await expect(panel.locator('[data-testid="hooks-badge"]')).toHaveAttribute('data-hook-active', '1');

    skipper.releaseHook();
  });
});

// web declares hooks and a rollout, so its head carries both pseudo-tab actions.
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

// UU5 — the Hooks and Rollout head actions switch panes; a second click returns to the tab left before, and ?tab=rollout opens the rollout pane.
test.describe('UU5: hooks and rollout pseudo-tabs', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      initialCompose: { web: ROLLOUT_COMPOSE },
      discovery: { repoConfig: WEB_HOOKS_AND_ROLLOUT },
    },
  });

  test('the head actions switch panes and the deep link opens Rollout', async ({ page, skipper }) => {
    const root = `${skipper.baseURL}/`;
    await page.goto(root);
    await openStackDetail(page, 'web', 'triggers');
    const detail = page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"]');
    const hooks = detail.locator('[data-testid="hooks-badge"]');
    const rollout = detail.locator('[data-testid="rollout-badge"]');
    const hooksPanel = detail.locator('[data-testid="hooks-panel"]');
    const rolloutPanel = detail.locator('[data-testid="rollout-panel"]');
    await expect(detail).toHaveAttribute('data-tab', 'triggers');

    await hooks.click();
    await expect(hooksPanel).toBeVisible();
    await expect(hooks).toHaveAttribute('aria-pressed', 'true');
    await expect(rollout).toHaveAttribute('aria-pressed', 'false');

    await rollout.click();
    await expect(rolloutPanel).toBeVisible();
    await expect(hooksPanel).toHaveCount(0);
    await expect(rolloutPanel.locator('[data-testid="rollout-service"]')).toHaveText(['app']);
    await expect(rollout).toHaveAttribute('aria-pressed', 'true');
    await expect(hooks).toHaveAttribute('aria-pressed', 'false');
    await expect(page).toHaveURL(`${root}#stacks/web?tab=rollout`);

    await rollout.click();
    await expect(detail).toHaveAttribute('data-tab', 'triggers');
    await expect(rolloutPanel).toHaveCount(0);
    await expect(detail.locator('[data-testid="detail-tab"][data-tab="triggers"]')).toHaveAttribute(
      'aria-selected',
      'true',
    );

    await page.goto('about:blank');
    await page.goto(`${root}#stacks/web?tab=rollout`);
    await expect(detail).toHaveAttribute('data-tab', 'rollout');
    await expect(rolloutPanel).toBeVisible();
    await expect(rollout).toHaveAttribute('aria-pressed', 'true');
  });
});

// UU6 — activating a head action redraws the head; the focus follows to the new button, and both panes fit each viewport.
test.describe('UU6: hooks and rollout head actions by keyboard', () => {
  test.use({
    startOptions: {
      stacks: ['web'],
      initialCompose: { web: ROLLOUT_COMPOSE },
      discovery: { repoConfig: WEB_HOOKS_AND_ROLLOUT },
    },
  });

  test('the focus stays on the activated action', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, 'web', 'triggers');
    const detail = page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"]');

    for (const action of ['hooks', 'rollout']) {
      const button = detail.locator(`[data-testid="${action}-badge"]`);
      for (const key of ['Enter', 'Space']) {
        await button.focus();
        await page.keyboard.press(key);
        await expect(detail).toHaveAttribute('data-tab', action);
        await expect(button).toBeFocused();

        // The focus is enough to toggle the pane off again.
        await page.keyboard.press(key);
        await expect(detail).toHaveAttribute('data-tab', 'triggers');
        await expect(button).toBeFocused();
      }
    }
  });

  test('both panes fit every viewport without sideways scrolling', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openStackDetail(page, 'web', 'triggers');
    const detail = page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"]');

    for (const action of ['hooks', 'rollout']) {
      await detail.locator(`[data-testid="${action}-badge"]`).click();
      await expect(detail.locator(`[data-testid="${action}-panel"]`)).toBeVisible();
      for (const size of [
        { width: 360, height: 800 },
        { width: 390, height: 844 },
        { width: 1194, height: 834 },
      ]) {
        await page.setViewportSize(size);
        const fit = await page.evaluate(() => {
          const root = document.documentElement;
          const past = [...document.querySelectorAll<HTMLElement>('#stacks-view *')]
            .filter((e) => e.checkVisibility() && e.getBoundingClientRect().right > root.clientWidth + 0.5)
            .map((e) => e.className || e.tagName);
          return { overflow: root.scrollWidth - root.clientWidth, past };
        });
        expect(fit.overflow, `${action} ${size.width}px`).toBeLessThanOrEqual(0);
        expect(fit.past, `${action} ${size.width}px`).toEqual([]);
      }
    }
  });
});
