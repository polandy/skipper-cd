import { test, expect } from '../fixtures/test';
import type { Page, Locator } from '@playwright/test';

// Maske AI: per-service image delta on a deploy row. See docs/dev/e2e-tests.md §4.36.
// A webhook rewriting a stack's compose commits against the startup commit, so the deploy runs for real (stub docker) and renders actual image_changes.

test.use({ startOptions: { stacks: ['web', 'api', 'worker', 'database'] } });

// The newest settled row for a stack (rows are prepended).
const successRow = (page: Page, stack: string): Locator =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"][data-status="success"]`).first();

const delta = (page: Page, stack: string): Locator =>
  successRow(page, stack).locator('[data-testid="svc-delta"]');

// UAI1 — a tag bump shows the service with old→new tags; `app` differs from the stack name, so it is named.
test.describe('UAI1: tag bump', () => {
  test('the row names the service and its old→new tag', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    const row = successRow(page, 'web');
    const d = delta(page, 'web');
    await expect(d).toBeVisible();
    const chip = d.locator('.tag-delta');
    await expect(chip).toHaveCount(1);
    await expect(chip.locator('.td-svc')).toHaveText('app');
    await expect(chip.locator('.td-old')).toHaveText('1.25');
    await expect(chip.locator('.td-new')).toHaveText('1.26');
    // The aria-label announces one phrase; the title carries the full old→new reference.
    await expect(chip).toHaveAttribute('aria-label', 'app updated from 1.25 to 1.26');
    await expect(chip).toHaveAttribute('title', 'app: nginx:1.25 → nginx:1.26');
    // It lives in its own Change column, aligned with the header.
    await expect(row.locator('.col-version')).toContainText('1.26');
    const nameBox = await row.locator('.stack-name').boundingBox();
    const deltaBox = await d.boundingBox();
    const headBox = await page.locator('.event-list-header .col-version').boundingBox();
    expect(nameBox && deltaBox && headBox).toBeTruthy();
    expect(deltaBox!.x).toBeGreaterThan(nameBox!.x + nameBox!.width);
    expect(Math.abs(deltaBox!.x - headBox!.x)).toBeLessThan(4);
  });
});

// UAI2 — the service is always named, even a lone service named after its stack.
test.describe('UAI2: service always labelled', () => {
  test('a lone stack-named service still shows its service label', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    // The first push renames the sole service (app → worker); wait for it to settle so the second push is a clean tag bump, not coalesced.
    skipper.setStackServices('worker', { worker: 'nginx:2.0' });
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(delta(page, 'worker')).toContainText('removed');
    skipper.setStackServices('worker', { worker: 'nginx:2.1' });
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    const chip = delta(page, 'worker').locator('.tag-delta');
    await expect(chip).toHaveCount(1);
    await expect(chip.locator('.td-svc')).toHaveText('worker');
    await expect(chip.locator('.td-old')).toHaveText('2.0');
    await expect(chip.locator('.td-new')).toHaveText('2.1');
  });
});

// UAI6 — the view-options toggle hides the delta; the off state persists in localStorage.
test.describe('UAI6: view-options toggle', () => {
  const openMore = (page: Page) => page.locator('[data-testid="more-btn"]').click();
  const anyDelta = (page: Page) => page.locator('[data-testid="svc-delta"]');

  test('the toggle hides the delta and the off choice persists across reload', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(delta(page, 'web')).toBeVisible();

    const header = page.locator('.event-list-header .col-version');
    await expect(header).toBeVisible();
    // Rows sit flush on one sheet, so the row hairline is structural, with or without the Change column.
    const separated = () =>
      page
        .locator('[data-testid="deploy-row"]')
        .nth(1)
        .evaluate((r) => getComputedStyle(r).borderBottomWidth !== '0px');
    expect(await separated()).toBe(true);

    // Flipping it off collapses the column and its header (an empty column would keep its width); hairlines stay.
    await openMore(page);
    const toggle = page.getByTestId('image-delta-toggle');
    await expect(toggle).toHaveClass(/active/);
    await toggle.click();
    await expect(anyDelta(page)).toHaveCount(0);
    await expect(header).toBeHidden();
    expect(await separated()).toBe(true);

    await page.reload();
    await expect(page.locator('[data-testid="deploy-row"]').first()).toBeVisible();
    await expect(anyDelta(page)).toHaveCount(0);
    await expect(header).toBeHidden();

    // Toggling back on restores the column and clears the stored override.
    await openMore(page);
    await page.getByTestId('image-delta-toggle').click();
    await expect(delta(page, 'web')).toBeVisible();
    await expect(header).toBeVisible();
    expect(await separated()).toBe(true);
  });
});

// UAI3 — a many-service deploy shows one chip plus a muted "+N"; the detail lists every changed service.
test.describe('UAI3: one chip plus a count', () => {
  test('four changed services render one chip and +3; the detail lists all four', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    // app: tag bump; cache/queue/proxy: first image — four image changes.
    skipper.setStackServices('api', {
      app: 'nginx:1.26',
      cache: 'redis:7',
      queue: 'busybox:1.36',
      proxy: 'alpine:3.19',
    });
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    const d = delta(page, 'api');
    await expect(d).toBeVisible();
    await expect(d.locator('.tag-delta')).toHaveCount(1);
    await expect(d.locator('.td-svc')).toHaveText('app');
    await expect(d.locator('[data-testid="change-more"]')).toHaveText('+3');

    await successRow(page, 'api').locator('.stack-name').click();
    const facts = page.locator('[data-testid="detail-panel"][data-kind="deploy"] [data-testid="detail-facts"]');
    await expect(facts.locator('.tag-delta .td-svc')).toHaveText(['app', 'cache', 'proxy', 'queue']);
  });
});

// UAI4 — a same-tag rebuild shows the shared tag plus a ↻ rebuilt marker; full digests are in title/aria.
test.describe('UAI4: digest-only rebuild', () => {
  test('a same-tag digest change shows a rebuilt marker, not raw digests', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    const digest = (hex: string) => `nginx:1.25@sha256:${hex.repeat(64).slice(0, 64)}`;
    skipper.setStackServices('database', { app: digest('1') });
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(delta(page, 'database')).toBeVisible();
    skipper.setStackServices('database', { app: digest('2') });
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    const chip = delta(page, 'database').locator('.tag-delta');
    await expect(chip).toHaveAttribute('title', /sha256:2222/);
    await expect(chip).toHaveCount(1);
    await expect(chip.locator('.td-ctx')).toHaveText('1.25');
    await expect(chip.locator('.td-rebuilt')).toBeVisible();
    await expect(chip.locator('.td-old')).toHaveCount(0);
  });
});

// UAI5 — a phone gets a two-line row; the When cell drops duration and SHA without squeezing the name.
test.describe('UAI5: responsive', () => {
  test('the Change cell opens the phone row\'s second line, beside the result', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 390, height: 800 });
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    const row = successRow(page, 'web');
    const d = delta(page, 'web');
    await expect(d).toBeVisible();
    // One measurement pass: per-locator reads re-resolve `.first()`, and a prepended row would make reads describe different rows.
    const { nameBox, timeBox, deltaBox, statusBox } = await row.evaluate((r) => {
      const box = (sel: string) => {
        const el = r.querySelector(sel) as HTMLElement;
        const b = el.getBoundingClientRect();
        return { x: b.x, y: b.y, width: b.width, height: b.height };
      };
      return {
        nameBox: box('.stack-name'),
        timeBox: box('[data-testid="time-cell"]'),
        deltaBox: box('[data-testid="svc-delta"]'),
        statusBox: box('.status-cell'),
      };
    });
    expect(Math.abs(timeBox.y - nameBox.y)).toBeLessThan(6);
    expect(timeBox.x).toBeGreaterThan(nameBox.x + nameBox.width - 2);
    expect(deltaBox.y).toBeGreaterThan(nameBox.y + nameBox.height - 2);
    expect(statusBox.y).toBeGreaterThan(timeBox.y + timeBox.height - 2);
    expect(statusBox.x).toBeGreaterThan(deltaBox.x + deltaBox.width - 2);
    await expect(row.locator('.cell-duration')).toBeHidden();
    const clipped = await row.locator('.stack-name').evaluate((el) => el.scrollWidth > el.clientWidth + 1);
    expect(clipped).toBe(false);
  });
});

// UAI7 — a tablet keeps four columns on one line: When drops its duration so Stack and Change keep their width.
test.describe('UAI7: tablet', () => {
  test('Change keeps the first line while When drops its duration', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 744, height: 1000 }); // iPad-mini portrait
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackServices('api', { app: 'nginx:1.26', cache: 'redis:7' });
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

    const row = successRow(page, 'api');
    const d = delta(page, 'api');
    await expect(d).toBeVisible();
    await expect(d.locator('[data-testid="change-more"]')).toHaveText('+1');

    await expect(page.locator('.event-list-header .col-version')).toBeVisible();
    await expect(row.locator('.cell-duration')).toBeHidden();

    // One measurement pass over the settled row (see UAI5).
    const { nameBox, statusBox, deltaBox, timeBox } = await row.evaluate((r) => {
      const box = (sel: string) => {
        const b = (r.querySelector(sel) as HTMLElement).getBoundingClientRect();
        return { x: b.x, y: b.y, width: b.width, height: b.height };
      };
      return {
        nameBox: box('.stack-name'),
        statusBox: box('.status-cell'),
        deltaBox: box('[data-testid="svc-delta"]'),
        timeBox: box('[data-testid="time-cell"]'),
      };
    });
    for (const b of [statusBox, deltaBox, timeBox]) expect(Math.abs(b.y - nameBox.y)).toBeLessThan(8);
    expect(deltaBox.x).toBeGreaterThan(statusBox.x + statusBox.width - 2);
    expect(deltaBox.x + deltaBox.width).toBeLessThanOrEqual(timeBox.x + 1);

    await expect(row.locator('.stack-name')).toHaveText('api');
    expect(nameBox.width).toBeGreaterThan(0);
  });
});

// UAI8 — the Changes column is not a setting.
test.describe('UAI8: no column setting', () => {
  test('the Changes column shows without any setting', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await expect(delta(page, 'web')).toBeVisible();

    await page.getByTestId('more-btn').click();
    await expect(page.getByTestId('time-mode')).toBeVisible();
    await expect(page.getByTestId('image-delta-toggle')).toHaveCount(0);
  });
});
