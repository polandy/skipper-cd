import { test, expect, type Page } from '../fixtures/test';

// Maske AN: the web-font swap causes no layout shift. See docs/dev/e2e-tests.md §4.41.
// app.css's metric-compatible fallbacks must occupy the loaded faces' space: the queue empty-note wrapped and shifted content ~19px on swap (UC11 flake).
// Renders the autosync drawer twice, webfonts blocked then loaded, and asserts identical geometry.
const autosyncBtn = (page: Page) => page.locator('[data-testid="autosync-btn"]');
const autosyncDrawer = (page: Page) => page.locator('[data-testid="autosync-drawer"]');

async function openDrawer(page: Page) {
  await autosyncBtn(page).click();
  await expect(autosyncDrawer(page)).toHaveAttribute('data-ready', 'true');
  // See uc-autosync.spec.ts: wait out the open transition's moving geometry.
  await expect(autosyncDrawer(page)).toHaveAttribute('data-settled', 'true');
}

/** drawerGeometry measures what the font swap used to move: the queue empty-note's box and the first stack switch's vertical position. */
async function drawerGeometry(page: Page) {
  const note = autosyncDrawer(page).locator('.qempty').first();
  await expect(note).toBeVisible();
  const noteBox = await note.boundingBox();
  const switchBox = await page
    .locator('[data-testid="stack-switch"]')
    .first()
    .boundingBox();
  expect(noteBox).not.toBeNull();
  expect(switchBox).not.toBeNull();
  return { noteBox: noteBox!, switchY: switchBox!.y };
}

test.describe('UAN1: font-swap layout stability', () => {
  test('the autosync drawer lays out identically with webfonts blocked and loaded', async ({
    page,
    skipper,
  }) => {
    // Pass 1 — webfonts blocked: the page settles on the local fallbacks.
    await page.route('**/fonts/**', (route) => route.abort());
    await page.goto(`${skipper.baseURL}/`);
    // Positive signal that this pass is the fallback render: guards against a cache serving the font despite the abort (loaded-vs-loaded would pass green).
    expect(await page.evaluate(() => document.fonts.check('12.5px "JetBrains Mono"'))).toBe(false);
    await openDrawer(page);
    const fallback = await drawerGeometry(page);

    // Pass 2 — loaded render (the fixture already awaits document.fonts.ready).
    await page.unroute('**/fonts/**');
    await page.reload();
    expect(await page.evaluate(() => document.fonts.check('12.5px "JetBrains Mono"'))).toBe(true);
    await openDrawer(page);
    const loaded = await drawerGeometry(page);

    // Same box, same switch height; 1px absorbs subpixel rasterisation (the regression was ~19px).
    expect(Math.abs(fallback.noteBox.height - loaded.noteBox.height)).toBeLessThanOrEqual(1);
    expect(Math.abs(fallback.noteBox.width - loaded.noteBox.width)).toBeLessThanOrEqual(1);
    expect(Math.abs(fallback.noteBox.y - loaded.noteBox.y)).toBeLessThanOrEqual(1);
    expect(Math.abs(fallback.switchY - loaded.switchY)).toBeLessThanOrEqual(1);
  });
});
