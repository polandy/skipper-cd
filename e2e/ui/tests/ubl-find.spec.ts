import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';
import type { Skipper } from '../fixtures/harness';

// Maske BL: the header's Find dialog. See docs/dev/e2e-tests.md §4.65.

test.use({ startOptions: { stacks: ['web', 'api', 'db'] } });

const LONG_NAME = 'a-stack-name-that-is-forty-characters-ok';
const findBtn = (page: Page) => page.getByTestId('stack-search-btn');
const dialog = (page: Page) => page.getByTestId('find-dialog');
const input = (page: Page) => page.getByTestId('find-input');
const stackHits = (page: Page) => dialog(page).locator('button[data-find="stack"]');
const deployHits = (page: Page) => dialog(page).locator('button[data-find="deploy"]');
const viewBtn = (page: Page, name: string) =>
  page.locator(`[data-testid="view-toggle"] button[data-view="${name}"]`);
const deployRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"]`);

async function open(page: Page, skipper: Skipper): Promise<void> {
  await page.goto(`${skipper.baseURL}/`);
  await expect(deployRow(page, 'web')).toHaveCount(1); // the history has arrived
  await findBtn(page).click();
  await expect(input(page)).toBeFocused();
}

// overflow reports the page's sideways scroll and the header's and dialog's elements past the viewport. Nothing is allowed to.
const overflow = (page: Page) =>
  page.evaluate(() => {
    const root = document.documentElement;
    const past = [...document.querySelectorAll('header *, #find-dialog, #find-dialog *')]
      .filter((el) => !el.closest('.sr-only') && el.getClientRects().length > 0)
      .filter((el) => el.getBoundingClientRect().right > root.clientWidth + 0.5);
    return {
      page: root.scrollWidth - root.clientWidth,
      past: past.map((el) => el.outerHTML.slice(0, 120)),
    };
  });

test('UBL1: Find is in the header on every view', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  for (const view of ['now', 'stacks', 'deploys', 'logs']) {
    await viewBtn(page, view).click();
    await expect(findBtn(page), view).toBeVisible();
    await expect(findBtn(page), view).toHaveAccessibleName('Find');
    await expect(findBtn(page), view).toHaveText('Find');
    await findBtn(page).click();
    await expect(dialog(page), view).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(dialog(page), view).toBeHidden();
  }
});

test('UBL2: typing a name lists the stack and a tap opens it', async ({ page, skipper }) => {
  await open(page, skipper);
  await expect(dialog(page)).toContainText('Find a stack or a commit');
  await expect(input(page)).toHaveAttribute('placeholder', 'Stack name or commit id');
  await expect(dialog(page)).toContainText('Type a stack name or at least 4 characters of a commit id.');

  await input(page).fill('ap');
  await expect(stackHits(page)).toHaveCount(1);
  await expect(stackHits(page)).toContainText('api');
  await stackHits(page).click();

  await expect(dialog(page)).toBeHidden();
  await expect(page.getByTestId('stacks-view')).toBeVisible();
  await expect(page.getByTestId('detail-panel')).toContainText('api');
});

test('UBL3: typing a commit id lists the deploy and a tap shows Activity filtered to it', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(deployRow(page, 'web')).toHaveCount(1);
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(deployRow(page, 'web')).toHaveCount(2);
  const sha = (await deployRow(page, 'web').first().getByTestId('row-sha').innerText()).trim();

  await viewBtn(page, 'stacks').click();
  await findBtn(page).click();
  await input(page).fill(sha.toUpperCase());
  await expect(deployHits(page)).toHaveCount(1);
  await expect(deployHits(page)).toContainText(sha);
  await deployHits(page).click();

  await expect(dialog(page)).toBeHidden();
  await expect(viewBtn(page, 'deploys')).toHaveClass(/\bactive\b/);
  await expect(page.getByTestId('deploy-filter')).toHaveValue(sha);
  await expect(page.locator('[data-testid="deploy-row"]:visible')).toHaveCount(1);
});

test('UBL4: no match shows the hint with the typed text', async ({ page, skipper }) => {
  await open(page, skipper);
  await input(page).fill('zzz');
  await expect(dialog(page)).toContainText(
    'Nothing found for “zzz”. Type a stack name or at least 4 characters of a commit id.',
  );
  await expect(dialog(page).locator('button[data-find]')).toHaveCount(0);
});

test('UBL5: Escape and the close button close it and return focus', async ({ page, skipper }) => {
  await open(page, skipper);
  await page.keyboard.press('Escape');
  await expect(dialog(page)).toBeHidden();
  await expect(findBtn(page)).toBeFocused();

  await findBtn(page).click();
  await dialog(page).getByRole('button', { name: 'Close' }).click();
  await expect(dialog(page)).toBeHidden();
  await expect(findBtn(page)).toBeFocused();
});

test('UBL6: arrow down and Enter open the first result', async ({ page, skipper }) => {
  await open(page, skipper);
  await input(page).fill('b'); // db and web: ordered by name
  await expect(stackHits(page)).toHaveCount(2);
  await page.keyboard.press('ArrowDown');
  await expect(stackHits(page).first()).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowDown'); // no wrap at the end
  await expect(stackHits(page).nth(1)).toBeFocused();
  await page.keyboard.press('ArrowUp');
  await page.keyboard.press('ArrowUp');
  await expect(input(page)).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');

  await expect(dialog(page)).toBeHidden();
  await expect(page.getByTestId('detail-panel')).toContainText('db');
});

test.describe('UBL7: narrow and touch widths', () => {
  test.use({ startOptions: { stacks: ['web', LONG_NAME] } });

  for (const viewport of [
    { width: 320, height: 700 },
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    test(`at ${viewport.width} px nothing scrolls sideways`, async ({ page, skipper }) => {
      await page.setViewportSize(viewport);
      await open(page, skipper);
      await input(page).fill('a');
      await expect(stackHits(page)).toHaveCount(1);
      expect(await overflow(page)).toEqual({ page: 0, past: [] });

      const box = await dialog(page).boundingBox();
      if (viewport.width <= 700) {
        expect(box).toEqual({ x: 0, y: 0, width: viewport.width, height: viewport.height });
      } else {
        expect(box?.width).toBeLessThanOrEqual(560);
      }
      await page.keyboard.press('Escape');
      await expect(dialog(page)).toBeHidden();
      expect(await overflow(page)).toEqual({ page: 0, past: [] });
    });
  }
});
