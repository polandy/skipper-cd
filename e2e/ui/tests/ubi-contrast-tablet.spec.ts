import AxeBuilder from '@axe-core/playwright';
import { test, expect } from '../fixtures/test';
import { visualSnapshot } from '../fixtures/snapshot';
import type { Page } from '@playwright/test';

// Maske BI: colour contrast per theme, the 820 px version chip and the type scale. See docs/dev/e2e-tests.md §4.62.
// One axe run per theme (UBI1) and a tablet chip with a long tag (UBI2). A pixel baseline backs UBI2 in CI only.

const LONG_TAG = 'v2026.12.2-rc.1-very-long-build-metadata-tag';

test.use({
  startOptions: {
    stacks: ['web', 'immich', 'wip'],
    hostName: 'host-a',
    peers: [{ name: 'host-b', reachable: false }],
    discovery: { repoConfig: 'stacks:\n  wip:\n    disabled: true\n', disabled: ['wip'] },
    healthPoll: 1,
    initialHealth: {
      web: [{ Service: 'app', State: 'running', Health: 'healthy' }],
      immich: [
        { Service: 'immich-server', Image: `ghcr.io/immich-app/immich-server:${LONG_TAG}`, State: 'running' },
        { Service: 'immich-machine-learning', Image: 'ghcr.io/immich-app/immich-machine-learning:v1', State: 'running' },
        { Service: 'database', Image: 'ghcr.io/tensorchord/pgvecto-rs:pg16', State: 'running' },
      ],
    },
  },
});

const stacksBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');

async function openStacks(page: Page, baseURL: string): Promise<void> {
  await page.goto(`${baseURL}/`);
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="roster-row"] [data-testid="health-pill"]').first()).toBeVisible();
  await expect(page.locator('[data-testid="roster-row"][data-stack="wip"]')).toBeVisible();
}

// UBI1 — no colour-contrast violation in the dark or the light palette, on the Deploys and the Stacks view.
for (const scheme of ['dark', 'light'] as const) {
  test(`UBI1: ${scheme} theme has no colour-contrast violation`, async ({ page, skipper }) => {
    await page.addInitScript((s) => localStorage.setItem('colorScheme', s), scheme);
    // Reduced motion zeroes every --dur-* transition, so axe never samples a colour mid-fade.
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="deploy-row"]').first()).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.classList.contains('light'))).toBe(scheme === 'light');

    const contrast = () => new AxeBuilder({ page }).withRules(['color-contrast']).analyze();
    expect((await contrast()).violations.flatMap((v) => v.nodes.map((n) => n.target.join(' ') + ' :: ' + (n.any[0]?.message ?? '') + ' :: ' + n.html.slice(0,90)))).toEqual([]);

    await openStacks(page, skipper.baseURL);
    expect((await contrast()).violations.flatMap((v) => v.nodes.map((n) => n.target.join(' ') + ' :: ' + (n.any[0]?.message ?? '') + ' :: ' + n.html.slice(0,90)))).toEqual([]);
  });
}

// UBI2 — at 820 px a long version tag ellipsizes inside its chip; the "+n" counter keeps its width and stays on the row.
test('UBI2: the version chip shrinks, the +n counter does not, at 820 px', async ({ page, skipper }) => {
  await page.setViewportSize({ width: 820, height: 900 });
  await openStacks(page, skipper.baseURL);

  const cell = page.locator('[data-testid="roster-row"][data-stack="immich"] [data-testid="roster-version"]');
  await expect(cell.locator('.ver-count')).toHaveText('+2');
  await expect(cell.locator('.td-cur')).toHaveText(LONG_TAG);

  // One in-page read, polled: a roster re-render detaches nodes between separate reads (they come back null or 0).
  const layout = () =>
    cell.evaluate((c) => {
      const chip = c.querySelector('.tag-delta')!.getBoundingClientRect();
      const count = c.querySelector<HTMLElement>('.ver-count')!;
      const cur = c.querySelector<HTMLElement>('.td-cur')!;
      const cellBox = c.getBoundingClientRect();
      const countBox = count.getBoundingClientRect();
      return {
        chipClearsCount: chip.right <= countBox.left,
        countInsideCell: countBox.right <= cellBox.right + 0.5,
        countKeepsWidth: count.clientWidth > 0 && count.scrollWidth <= count.clientWidth,
        tagEllipsized: cur.scrollWidth > cur.clientWidth,
      };
    });
  await expect
    .poll(layout)
    .toEqual({ chipClearsCount: true, countInsideCell: true, countKeepsWidth: true, tagEllipsized: true });

  await visualSnapshot(page.locator('[data-testid="roster-row"][data-stack="immich"]'), 'tablet-version-chip.png');
});

// UBI3 — every visible text renders on the type scale: a size from --fs-*, a weight of 400/500/600.
const TYPE_SCALE_PX = ['10px', '11px', '12px', '13px', '15px', '18px'];

async function offScaleText(page: Page): Promise<{ checked: number; off: string[] }> {
  return page.evaluate((scale) => {
    const off: string[] = [];
    let checked = 0;
    for (const el of document.querySelectorAll<HTMLElement>('body *')) {
      const ownText = [...el.childNodes].some((n) => n.nodeType === Node.TEXT_NODE && n.textContent!.trim() !== '');
      if (!ownText || !el.checkVisibility()) continue;
      const box = el.getBoundingClientRect();
      if (box.width <= 1 || box.height <= 1) continue;
      checked++;
      const cs = getComputedStyle(el);
      const label = `${el.tagName.toLowerCase()}.${[...el.classList].join('.')} "${el.textContent.trim().slice(0, 24)}"`;
      if (!scale.includes(cs.fontSize)) off.push(`${label} size ${cs.fontSize}`);
      if (!['400', '500', '600'].includes(cs.fontWeight)) off.push(`${label} weight ${cs.fontWeight}`);
    }
    return { checked, off };
  }, TYPE_SCALE_PX);
}

test('UBI3: every visible text uses a type-scale size and weight', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  const row = page.locator('[data-testid="deploy-row"]').first();
  await expect(row).toBeVisible();
  await row.click();
  await expect(page.locator('[data-testid="detail-side"][data-detail-view="deploys"] .dp-name')).toBeVisible();
  const deploys = await offScaleText(page);
  expect(deploys.checked).toBeGreaterThan(20);
  expect(deploys.off).toEqual([]);

  await openStacks(page, skipper.baseURL);
  const stacks = await offScaleText(page);
  expect(stacks.checked).toBeGreaterThan(20);
  expect(stacks.off).toEqual([]);
});
