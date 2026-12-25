import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';
import { openAutosync } from '../fixtures/more';

// Maske AA: accessibility sweep (T2.5–T2.10), behaviour-only. See docs/dev/e2e-tests.md §4.28.
// Contrast (T2.5) and touch-target CSS (T2.9) have no behavioural surface; only the measurable 44px targets are asserted (UAA7).

const moreBtn = (page: Page) => page.locator('[data-testid="more-btn"]');
const autosyncDrawer = (page: Page) => page.locator('[data-testid="autosync-drawer"]');
const announce = (page: Page) => page.locator('[data-testid="a11y-announce"]');

const activeTestId = (page: Page) =>
  page.evaluate(() => document.activeElement?.getAttribute('data-testid') ?? null);

// UAA1 — Keyboard focus ring: the first Tab lands on a header control with a visible outline (mouse focus suppresses the ring).
test('UAA1: keyboard focus paints a visible ring on the focused control', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);

  await page.keyboard.press('Tab');

  const outline = await page.evaluate(() => {
    const el = document.activeElement as HTMLElement | null;
    if (!el || el === document.body) return null;
    const s = getComputedStyle(el);
    return { style: s.outlineStyle, width: s.outlineWidth };
  });
  expect(outline).not.toBeNull();
  expect(outline!.style).not.toBe('none');
  expect(parseFloat(outline!.width)).toBeGreaterThan(0);
});

// UAA2 — Drawer focus management (T2.7): opening pulls focus in, Escape returns it; the dialog drawers are aria-modal.
test('UAA2: opening a drawer moves focus in and Escape returns it to the opener', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);

  await expect(autosyncDrawer(page)).toHaveAttribute('aria-modal', 'true');

  await moreBtn(page).focus();
  await page.keyboard.press('Enter');
  await expect.poll(() => activeTestId(page)).toBe('autosync-btn');
  await page.keyboard.press('Enter');
  await expect(autosyncDrawer(page)).toBeVisible();

  await expect.poll(() => activeTestId(page)).toBe('global-switch');

  await page.keyboard.press('Escape');
  await expect(autosyncDrawer(page)).toBeHidden();
  await expect.poll(() => activeTestId(page)).toBe('more-btn');
});

// UAA3 — Live region (T2.8): live terminal outcomes are announced, never the history replay (no backlog read on reconnect).
test('UAA3: terminal deploy outcomes are announced live, not from history', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(page.locator('[data-testid="deploy-row"][data-stack="web"]')).toHaveCount(1);

  // Reload so the settled startup deploy arrives as history: the replay must be silent.
  await page.reload();
  await expect(page.locator('[data-testid="deploy-row"][data-stack="web"]')).toHaveCount(1);
  await expect(announce(page)).toHaveText('');

  // Wait for the gate to open via the live region's published state, not a sleep.
  await expect(announce(page)).toHaveAttribute('data-announce-ready', '1');

  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);

  await expect(announce(page)).toHaveText('web deployed successfully');
});

// UAA6 — Drawer close button (UX-7): each drawer has a visible close button; open focus and return still work.
test('UAA6: a drawer closes from its close button and returns focus', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  const close = autosyncDrawer(page).locator('[data-testid="drawer-close"]');
  await expect(close).toHaveAttribute('aria-label', 'Close');

  await moreBtn(page).focus();
  await page.keyboard.press('Enter');
  await expect.poll(() => activeTestId(page)).toBe('autosync-btn');
  await page.keyboard.press('Enter');
  await expect.poll(() => activeTestId(page)).toBe('global-switch');

  await close.focus();
  await page.keyboard.press('Enter');
  await expect(autosyncDrawer(page)).toBeHidden();
  await expect.poll(() => activeTestId(page)).toBe('more-btn');
});

// UAA8 — Head actions: the icon-only side-panel buttons are named through aria-label.
test('UAA8: every detail head action carries an aria-label', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await page.locator('[data-testid="deploy-row"][data-stack="web"] .row-toggle').click();
  const acts = page.locator('[data-testid="detail-panel"][data-kind="deploy"] .dp-head .btn:visible');
  await expect(acts.first()).toBeVisible();
  const labels = await acts.evaluateAll((els) => els.map((e) => e.getAttribute('aria-label')));
  expect(labels.length).toBeGreaterThanOrEqual(2);
  for (const l of labels) expect(l).toBeTruthy();
  await expect(page.locator('[data-testid="detail-panel"] .dp-head [data-testid="jump-btn"]')).toHaveAttribute(
    'aria-label',
    /^Show in /,
  );
});

// UAA7 — Touch targets (UX-6): detail actions, tabs and the drawer close button are 44px on touch.
test.describe('UAA7: touch targets', () => {
  test.use({ hasTouch: true });

  const heights = (page: Page, sel: string) =>
    page.locator(sel).evaluateAll((els) =>
      els.map((e) => Math.round(e.getBoundingClientRect().height)),
    );

  test('detail actions, tabs and the drawer close are 44px tall', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    expect(await page.evaluate(() => matchMedia('(pointer: coarse)').matches)).toBe(true);

    await page.locator('[data-testid="deploy-row"][data-stack="web"] .row-toggle').click();
    const panel = page.locator('[data-testid="detail-panel"][data-kind="deploy"]');
    await expect(panel.locator('.dp-actions .btn').first()).toBeVisible();
    for (const h of await heights(page, '[data-testid="detail-panel"] .dp-actions .btn'))
      expect(h).toBeGreaterThanOrEqual(44);
    for (const h of await heights(page, '[data-testid="detail-panel"] .dp-tab'))
      expect(h).toBeGreaterThanOrEqual(44);

    await openAutosync(page);
    const close = autosyncDrawer(page).locator('[data-testid="drawer-close"]');
    await expect(close).toBeVisible();
    const box = await close.boundingBox();
    expect(box!.width).toBeGreaterThanOrEqual(44);
    expect(box!.height).toBeGreaterThanOrEqual(44);
  });
});

const hostB = {
  name: 'host-b',
  snapshot: {
    stacks: {
      roster: [
        { name: 'gitea', disabled: false, last_status: 'success', last_at: new Date().toISOString(), last_commit: 'aaa1111' },
      ],
      disabled: [],
    },
    health: { stacks: {} },
    app_links: { stacks: {} },
  },
  audit: [
    { stack: 'gitea', status: 'success', timestamp: new Date().toISOString(), duration_ms: 1400, changed_files: 1, commit_sha: 'aaa1111', id: 42 },
  ],
};

test.describe('host operability (multi-host)', () => {
  test.use({
    startOptions: { stacks: ['api', 'web'], hostName: 'host-a', peers: [hostB] },
  });

  const hostsBtn = (page: Page) => page.locator('[data-testid="hosts-btn"]');
  const hostsDrawer = (page: Page) => page.locator('[data-testid="hosts-drawer"]');
  const hostRow = (page: Page, name: string) =>
    page.locator(`[data-testid="host-row"][data-host="${name}"]`);
  const table = (page: Page) => page.locator('[data-testid="deploys-table"]');

  // UAA4 — Host rows are keyboard-operable checkboxes: aria-checked tracks in-view, Space toggles, focus survives the rebuild.
  test('UAA4: host rows are keyboard-operable checkboxes with aria-checked', async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await hostsBtn(page).click();
    await expect(hostsDrawer(page)).toHaveClass(/\bopen\b/);
    // Focus is placed deterministically on open (T2.7), so no settle poll.
    await expect(hostsDrawer(page).locator('[data-testid="host-row"]').first()).toBeFocused();

    const b = hostRow(page, 'host-b');
    await expect(b).toHaveAttribute('role', 'checkbox');
    await expect(b).toHaveAttribute('aria-checked', 'true');

    await b.focus();
    await page.keyboard.press(' ');
    await expect(hostRow(page, 'host-b')).toHaveAttribute('aria-checked', 'false');
    await expect(table(page)).toHaveClass(/host-filter-active/);
    await expect(hostRow(page, 'host-b')).toBeFocused();
  });

  // UAA5 — The host chip is out of the tab order but still a button: Enter on it isolates the view to that host.
  test('UAA5: the host chip filters from the keyboard', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    const chip = page
      .locator('[data-testid="deploy-row"][data-host="host-b"]')
      .first()
      .locator('.host-chip[data-size="inline"]');
    await expect(chip).toBeVisible();
    await expect(chip).toHaveAttribute('role', 'button');

    await chip.focus();
    await page.keyboard.press('Enter');
    await expect(table(page)).toHaveClass(/host-filter-active/);
  });
});
