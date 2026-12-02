import { test, expect } from '../fixtures/test';

// Maske P: blocked rows (ADR-0032) + hostile-name escaping. See docs/dev/e2e-tests.md §4.17.
// `app` depends on a stack named `dep<img>x`; its failing redeploy (up #3; the two startup deploys are #1/#2) blocks `app`. Stack names come from the deploy repo (ADR-0034), so both must render as literal text. Behaviour-only (no snapshot).

const DEP = 'dep<img>x';

test.describe('UP1: blocked row renders the dependency reason as text', () => {
  test.use({
    startOptions: {
      stacks: [DEP, 'app'],
      dependsOn: { app: [DEP] },
      stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '3' },
    },
  });

  test('a failed dependency blocks the stack; name and reason stay literal', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackImage(DEP, '1.26');
    skipper.setStackImage('app', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    const blocked = page.locator('[data-testid="deploy-row"][data-stack="app"][data-status="blocked"]');
    await expect(blocked).toHaveCount(1);

    // An unescaped name would inject a real <img> and swallow the markup from the label.
    const cause = blocked.locator('[data-testid="cause-line"]');
    await expect(cause).toHaveText(`blocked by ${DEP}`);
    await expect(cause).toHaveAttribute('title', `blocked by ${DEP}`);
    await expect(cause.locator('img')).toHaveCount(0);

    const depRow = page.locator(`[data-testid="deploy-row"][data-stack="${DEP}"]`).first();
    await expect(depRow.locator('.stack-name')).toHaveText(DEP);
  });
});

// UP2 — the cause sits on its own line under the stack name, so the name stays whole at every width and the cause ellipsises.
test.describe('UP2: the cause line sits under the stack name', () => {
  test.use({
    startOptions: {
      stacks: [DEP, 'app'],
      dependsOn: { app: [DEP] },
      stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '3' },
    },
  });

  test('the name stays whole above its cause at every width', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    // Same trigger as UP1; locating by data-status waits for that row instead of taking the newest.
    skipper.setStackImage(DEP, '1.26');
    skipper.setStackImage('app', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    const blocked = page.locator('[data-testid="deploy-row"][data-stack="app"][data-status="blocked"]');
    await expect(blocked).toHaveCount(1);
    await expect(blocked).not.toHaveClass(/\bnew-row\b/);

    const name = blocked.locator('.stack-name');
    const cause = blocked.locator('[data-testid="cause-line"]');
    const clipped = () =>
      name.evaluate((el) => el.scrollWidth > Math.ceil(el.getBoundingClientRect().width));

    for (const width of [1400, 900, 390]) {
      await page.setViewportSize({ width, height: 900 });
      await expect(cause).toBeVisible();
      expect(await clipped()).toBe(false);
      const n = (await name.boundingBox())!;
      const c = (await cause.boundingBox())!;
      expect(c.y).toBeGreaterThanOrEqual(n.y + n.height - 1);
    }
    await expect(name).toHaveText('app');
  });
});
