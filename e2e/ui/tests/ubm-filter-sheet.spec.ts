import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';
import type { Skipper } from '../fixtures/harness';

// Maske BM: one chip row and a Filter sheet below 1000 px. See docs/dev/e2e-tests.md §4.66.

const UPSTREAM_DIGEST = `sha256:${'a'.repeat(64)}`;
const compose = (name: string) => `services:\n  app:\n    image: {{registry}}/${name}:1.0.0\n`;
const healthy = (name: string) => [
  { Service: 'app', Name: `${name}-app-1`, Image: `{{registry}}/${name}:1.0.0`, State: 'running', Health: 'healthy' },
];

test.use({
  viewport: { width: 412, height: 915 },
  startView: 'stacks',
  startOptions: {
    stacks: ['api', 'db', 'web'],
    healthPoll: 1,
    stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '4' },
    initialCompose: { api: compose('api'), db: compose('db'), web: compose('web') },
    initialHealth: { api: healthy('api'), db: healthy('db'), web: healthy('web') },
    updateCheck: { tags: { api: ['1.0.0'], db: ['1.0.0'], web: ['1.0.0', '1.0.1'] }, digest: UPSTREAM_DIGEST },
  },
});

const bar = (page: Page) => page.locator('#roster-bar');
const row = (page: Page) => page.getByTestId('roster-chip-row');
const rowChip = (page: Page, id: string) => page.locator(`#roster-chips [data-chip="${id}"]`);
const answerChip = (page: Page, id: string) => page.locator(`#answer-chips [data-chip="${id}"]`);
const filterBtn = (page: Page, view = 'stacks') =>
  page.locator(`[data-testid="filter-open"][data-view="${view}"]`);
const sheet = (page: Page) => page.getByTestId('filter-dialog');
const sheetChip = (page: Page, id: string) =>
  page.locator(`[data-testid="filter-sheet-chips"] [data-chip="${id}"]`);
const sort = (page: Page) => page.getByTestId('roster-sort');
const group = (page: Page) => page.getByTestId('roster-group');
const shownRows = (page: Page) => page.locator('[data-testid="roster-row"]:not(.filtered-out)');
const chipIds = (page: Page, container: string) =>
  page
    .locator(`${container} [data-chip]`)
    .evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.chip));
const shownIn = (page: Page, container: string) =>
  page
    .locator(`${container} [data-chip]:visible`)
    .evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.chip));
const height = async (page: Page, target: ReturnType<typeof bar>) => (await target.boundingBox())!.height;

// seed leaves api rolled back (Needs you, Problems), db queued (Waiting) and web with an update.
async function seed(page: Page, skipper: Skipper): Promise<void> {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto(`${skipper.baseURL}/`);
  await expect(rowChip(page, 'update')).toHaveCount(1);
  skipper.setStackImage('api', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(rowChip(page, 'need')).toHaveAttribute('aria-label', 'Needs you, 1 stack');
  expect(await skipper.postAutosync('db', false)).toBe(200);
  skipper.setStackImage('db', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(rowChip(page, 'wait')).toHaveAttribute('aria-label', 'Waiting, 1 stack');
}

async function showActivity(page: Page): Promise<void> {
  await page.locator('[data-testid="view-toggle"] button[data-view="deploys"]').click();
  await expect(answerChip(page, 'problems')).toBeAttached();
  await expect(answerChip(page, 'waiting')).toBeAttached();
}

test('UBM1: Stacks shows All, Needs you, Waiting and Filter in one row 40 px high', async ({ page, skipper }) => {
  await seed(page, skipper);

  expect(await shownIn(page, '#roster-chips')).toEqual(['all', 'need', 'wait']);
  await expect(filterBtn(page)).toHaveText('Filter');
  await expect(filterBtn(page)).toHaveAttribute('aria-haspopup', 'dialog');
  await expect(filterBtn(page)).toHaveAttribute('aria-pressed', 'false');
  expect(await height(page, row(page))).toBe(40);
  const tops = await row(page)
    .locator('button:visible')
    .evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)));
  expect(tops).toHaveLength(4);
  expect(new Set(tops).size).toBe(1);
  await expect(sort(page)).toBeHidden();
  await expect(group(page)).toBeHidden();
});

test('UBM2: the sheet holds every chip of the view, Group by and Sort by', async ({ page, skipper }) => {
  await seed(page, skipper);
  await page.setViewportSize({ width: 1280, height: 900 });
  const wide = await chipIds(page, '#roster-chips');
  expect(wide).toEqual(['all', 'need', 'wait', 'ok', 'update']);
  await page.setViewportSize({ width: 412, height: 915 });

  await filterBtn(page).click();
  await expect(sheet(page)).toBeVisible();
  await expect(sheet(page).locator('h2')).toHaveText('Filter, group and sort');
  await expect(sheet(page).getByRole('heading', { name: 'Show' })).toBeVisible();
  expect(await shownIn(page, '[data-testid="filter-sheet-chips"]')).toEqual(wide);
  await expect(sheet(page).getByLabel('Group by')).toBeVisible();
  await expect(sheet(page).getByLabel('Sort by')).toBeVisible();
  await expect(sheetChip(page, 'all')).toBeFocused();
  const box = (await sheet(page).boundingBox())!;
  expect([box.x, box.width, box.y + box.height]).toEqual([0, 412, 915]);

  await page.getByTestId('filter-done').click();
  await expect(sheet(page)).toBeHidden();
  await expect(filterBtn(page)).toBeFocused();
  await filterBtn(page).click();
  await page.keyboard.press('Escape');
  await expect(sheet(page)).toBeHidden();
  await filterBtn(page).click();
  await page.mouse.click(5, 5);
  await expect(sheet(page)).toBeHidden();
});

test('UBM3: choosing Has update filters the list and the button reads Filter: Has update', async ({ page, skipper }) => {
  await seed(page, skipper);
  await filterBtn(page).click();
  await sheetChip(page, 'update').click();

  await expect(sheet(page)).toBeVisible();
  await expect(sheetChip(page, 'update')).toHaveAttribute('aria-checked', 'true');
  await expect(sheetChip(page, 'update')).toBeFocused();
  await expect(shownRows(page)).toHaveCount(1);
  await expect(filterBtn(page)).toHaveText('Filter: Has update');
  await expect(filterBtn(page)).toHaveAttribute('aria-pressed', 'true');
});

test('UBM4: a changed grouping adds +1', async ({ page, skipper }) => {
  await seed(page, skipper);
  await filterBtn(page).click();
  await group(page).selectOption('none');
  await expect(filterBtn(page)).toHaveText('Filter +1');
  await expect(filterBtn(page)).toHaveAttribute('aria-pressed', 'true');
  await sort(page).selectOption('name');
  await expect(filterBtn(page)).toHaveText('Filter +2');
  await sheetChip(page, 'update').click();
  await expect(filterBtn(page)).toHaveText('Filter: Has update +2');

  await page.reload();
  await expect(filterBtn(page)).toHaveText('Filter +2'); // the chip is not stored
});

test('UBM5: the bar has the same height before and after', async ({ page, skipper }) => {
  await seed(page, skipper);
  const before = await height(page, bar(page));
  await filterBtn(page).click();
  await group(page).selectOption('host');
  await sort(page).selectOption('deployed');
  await expect(filterBtn(page)).toHaveText('Filter +2');
  expect(await height(page, bar(page))).toBe(before);
  await sheetChip(page, 'update').click();
  await expect(filterBtn(page)).toHaveText('Filter: Has update +2');
  expect(await height(page, row(page))).toBe(40);
});

test('UBM6: Show everything resets chip, grouping and sorting and keeps the search text', async ({ page, skipper }) => {
  await seed(page, skipper);
  await page.getByTestId('roster-filter').fill('web');
  await filterBtn(page).click();
  await sheetChip(page, 'update').click();
  await group(page).selectOption('none');
  await sort(page).selectOption('name');
  await expect(filterBtn(page)).toHaveText('Filter: Has update +2');

  await page.getByTestId('filter-reset').click();

  await expect(sheet(page)).toBeVisible();
  await expect(sheetChip(page, 'all')).toHaveAttribute('aria-checked', 'true');
  await expect(group(page)).toHaveValue('state');
  await expect(sort(page)).toHaveValue('trouble');
  await expect(filterBtn(page)).toHaveText('Filter');
  await expect(page.getByTestId('roster-filter')).toHaveValue('web');
  await expect(shownRows(page)).toHaveCount(1);
  expect(await page.evaluate(() => [localStorage.getItem('rosterGroup'), localStorage.getItem('rosterSort')])).toEqual([
    'state',
    'trouble',
  ]);
});

test('UBM7: Activity shows All, Problems, Waiting and Filter, and the sheet holds the other answers', async ({ page, skipper }) => {
  await seed(page, skipper);
  await showActivity(page);
  await page.setViewportSize({ width: 1280, height: 900 });
  const wide = await chipIds(page, '#answer-chips');
  expect(wide).toEqual(['all', 'problems', 'waiting', 'live']);
  await page.setViewportSize({ width: 412, height: 915 });

  expect(await shownIn(page, '#answer-chips')).toEqual(['all', 'problems', 'waiting']);
  expect(await height(page, page.getByTestId('answer-chip-row'))).toBe(40);
  await filterBtn(page, 'activity').click();
  await expect(sheet(page).locator('h2')).toHaveText('Filter');
  await expect(sheet(page).getByRole('heading', { name: 'Show' })).toBeHidden();
  await expect(sort(page)).toBeHidden();
  await expect(group(page)).toBeHidden();
  expect(await shownIn(page, '[data-testid="filter-sheet-chips"]')).toEqual(wide);

  await sheetChip(page, 'live').click();
  await expect(filterBtn(page, 'activity')).toHaveText('Filter: Live');
  await page.getByTestId('filter-reset').click();
  await expect(sheetChip(page, 'all')).toHaveAttribute('aria-checked', 'true');
  await expect(filterBtn(page, 'activity')).toHaveText('Filter');
});

test('UBM8: at 1280x900 there is no Filter button and every chip is in the bar', async ({ page, skipper }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await seed(page, skipper);

  await expect(filterBtn(page)).toBeHidden();
  expect(await shownIn(page, '#roster-chips')).toEqual(['all', 'need', 'wait', 'ok', 'update']);
  await expect(bar(page).getByLabel('Sort by')).toBeVisible();
  await expect(bar(page).getByLabel('Group by')).toBeVisible();
  await showActivity(page);
  await expect(filterBtn(page, 'activity')).toBeHidden();
  expect(await shownIn(page, '#answer-chips')).toEqual(['all', 'problems', 'waiting', 'live']);
});

// fit reports the sideways scroll, what passes the viewport and the chips whose text does not fit.
const fit = (page: Page) =>
  page.evaluate(() => {
    const root = document.documentElement;
    const shown = [...document.querySelectorAll<HTMLElement>('body *')].filter(
      (el) => el.checkVisibility({ visibilityProperty: true }) && !el.closest('.sr-only'),
    );
    return {
      page: root.scrollWidth - root.clientWidth,
      past: [...document.querySelectorAll<HTMLElement>('#stacks-view *, #deploy-table *, #filter-dialog *')]
        .filter((el) => shown.includes(el) && el.getBoundingClientRect().right > root.clientWidth + 0.5)
        .map((el) => el.outerHTML.slice(0, 120)),
      cut: shown.filter((el) => el.matches('.clog-chip[data-chip]') && el.scrollWidth > el.clientWidth).map((el) => el.textContent),
    };
  });
const FITS = { page: 0, past: [], cut: [] };

test('UBM9: at 360x800 no chip is cut and the page does not scroll sideways', async ({ page, skipper }) => {
  await seed(page, skipper);
  for (const size of [
    { width: 360, height: 800 },
    { width: 320, height: 640 },
    { width: 390, height: 844 },
    { width: 744, height: 1133 },
    { width: 1194, height: 834 },
  ]) {
    const at = `${size.width}x${size.height}`;
    await page.setViewportSize(size);
    await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
    expect(await fit(page), `stacks ${at}`).toEqual(FITS);
    if (size.width < 1000) {
      await filterBtn(page).click();
      await sheetChip(page, 'update').click();
      expect(await fit(page), `stacks sheet ${at}`).toEqual(FITS);
      await page.getByTestId('filter-done').click();
      expect(await fit(page), `stacks long label ${at}`).toEqual(FITS);
    }
    await showActivity(page);
    expect(await fit(page), `activity ${at}`).toEqual(FITS);
  }
});

test('UBM10: resizing from 412 to 1280 with the sheet open closes it and the selects are back in the bar', async ({ page, skipper }) => {
  await seed(page, skipper);
  await filterBtn(page).click();
  await expect(sheet(page).getByLabel('Sort by')).toBeVisible();

  await page.setViewportSize({ width: 1280, height: 900 });

  await expect(sheet(page)).toBeHidden();
  await expect(bar(page).getByLabel('Sort by')).toBeVisible();
  await expect(bar(page).getByLabel('Group by')).toBeVisible();
  await expect(page.locator('[data-testid="filter-sheet-chips"] [data-chip]')).toHaveCount(0);
  await page.setViewportSize({ width: 412, height: 915 });
  await expect(bar(page).getByTestId('roster-sort')).toHaveCount(0);
  await filterBtn(page).click();
  await expect(sheet(page).getByLabel('Sort by')).toBeVisible();
});

test('UBM11: the sheet and the row follow a count update', async ({ page, skipper }) => {
  await seed(page, skipper);
  await filterBtn(page).click();
  await expect(sheetChip(page, 'need')).toHaveAttribute('aria-label', 'Needs you, 1 stack');

  skipper.setStackHealth('web', [{ Service: 'app', State: 'running', Health: 'unhealthy' }]);

  await expect(sheetChip(page, 'need')).toHaveAttribute('aria-label', 'Needs you, 2 stacks');
  await expect(rowChip(page, 'need')).toHaveAttribute('aria-label', 'Needs you, 2 stacks');
});

test('UBM12: with a chosen chip the row hides, the arrow keys stay on the shown ones', async ({ page, skipper }) => {
  await seed(page, skipper);
  await filterBtn(page).click();
  await sheetChip(page, 'update').click();
  await page.keyboard.press('ArrowRight');
  await expect(sheetChip(page, 'all')).toBeFocused();
  await sheetChip(page, 'update').click();
  await page.getByTestId('filter-done').click();

  await expect(page.locator('#roster-chips [tabindex="0"]')).toHaveCount(1);
  await expect(rowChip(page, 'all')).toHaveAttribute('tabindex', '0');
  await rowChip(page, 'all').focus();
  await page.keyboard.press('ArrowLeft');
  await expect(rowChip(page, 'wait')).toHaveAttribute('aria-checked', 'true');
  await expect(rowChip(page, 'wait')).toBeFocused();
});

test('UBM13: at 320 px two-digit counts leave the Filter button inside the row', async ({ page, skipper }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  await seed(page, skipper);
  // One in-page step, so no re-render can fall between the widest counts and the measurement.
  const over = await row(page).evaluate((el) => {
    el.querySelectorAll('.sc-count').forEach((count) => (count.textContent = '88'));
    const button = el.querySelector('button.btn')!.getBoundingClientRect();
    return { row: el.scrollWidth - el.clientWidth, past: button.right - el.getBoundingClientRect().right > 0.5, narrow: button.width < 64 };
  });
  expect(over).toEqual({ row: 0, past: false, narrow: false });
});

test.describe('a coarse pointer', () => {
  test.use({ hasTouch: true });

  test('UBM14: on a touch screen the row and the Filter button are 44 px high', async ({ page, skipper }) => {
    await seed(page, skipper);
    expect(await height(page, row(page))).toBe(44);
    expect(await height(page, filterBtn(page))).toBe(44);
  });
});

test('UBM15: keys typed in the sheet change neither the chip nor the search text', async ({ page, skipper }) => {
  await seed(page, skipper);
  const search = page.getByTestId('roster-filter');
  await search.fill('w');
  await filterBtn(page).click();
  await sheetChip(page, 'update').click();

  await page.keyboard.press('e');
  await expect(search).toHaveValue('w');
  await page.keyboard.press('Escape');

  await expect(sheet(page)).toBeHidden();
  await expect(search).toHaveValue('w');
  await expect(rowChip(page, 'update')).toHaveAttribute('aria-checked', 'true');
});

test('UBM16: at 744x1133 the sheet spans the width at the bottom edge', async ({ page, skipper }) => {
  await page.setViewportSize({ width: 744, height: 1133 });
  await seed(page, skipper);
  await filterBtn(page).click();
  await expect(sheet(page)).toBeVisible();
  const box = (await sheet(page).boundingBox())!;
  expect([box.x, box.width, box.y + box.height]).toEqual([0, 744, 1133]);
});

test('UBM17: crossing 1000 px keeps the focus and moves the tab stop', async ({ page, skipper }) => {
  await seed(page, skipper);
  const narrow = { width: 412, height: 915 };
  const wide = { width: 1280, height: 900 };
  await filterBtn(page).click();
  await sheetChip(page, 'update').click();

  // The open sheet closes: the focus goes to the chosen chip, not to the hidden button.
  await page.setViewportSize(wide);
  await expect(rowChip(page, 'update')).toBeFocused();
  await expect(rowChip(page, 'update')).toHaveAttribute('tabindex', '0');

  // A focused chip the row hides hands the focus to All.
  await page.setViewportSize(narrow);
  await expect(rowChip(page, 'all')).toBeFocused();
  await expect(rowChip(page, 'all')).toHaveAttribute('tabindex', '0');
  await expect(page.locator('#roster-chips [tabindex="0"]')).toHaveCount(1);

  // A focused select that moves into the sheet hands it to the row.
  await page.setViewportSize(wide);
  await expect(rowChip(page, 'update')).toHaveAttribute('tabindex', '0');
  await sort(page).focus();
  await page.setViewportSize(narrow);
  await expect(rowChip(page, 'all')).toBeFocused();
});
