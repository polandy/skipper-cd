import { test, expect, type Page } from '../fixtures/test';

// Maske AP: an unreachable deploy stream swaps the skeleton for the load-error line; Retry reconnects in place.
// See docs/dev/e2e-tests.md §4.43. The skeleton otherwise never settles on a failed connection (Maske AH).
const loadingState = (page: Page) => page.locator('[data-testid="loading-state"]');
const loadError = (page: Page) => page.locator('[data-testid="load-error"]');
const loadRetry = (page: Page) => page.locator('[data-testid="load-retry"]');
const deploysTable = (page: Page) => page.locator('[data-testid="deploys-table"]');
const connIndicator = (page: Page) => page.locator('[data-testid="conn-indicator"]');

// A non-2xx stream is fatal to EventSource, so the page's own retry is under test; flip `unreachable` to let it through.
async function serveStream(page: Page, state: { unreachable: boolean }) {
  await page.route('**/api/events', (route) =>
    state.unreachable ? route.fulfill({ status: 503, body: 'unreachable' }) : route.continue(),
  );
}

test.describe('UAP: an unreachable deploy stream', () => {
  test('UAP1: stops promising a connection and offers a retry', async ({ page, skipper }) => {
    const state = { unreachable: true };
    await serveStream(page, state);
    await page.goto(`${skipper.baseURL}/`);

    // Rendered on the failure that crosses the threshold, so the assertion cannot land early.
    await expect(loadError(page)).toBeVisible();
    await expect(loadError(page)).toContainText(
      "Can't reach skipper — the deploy stream is offline.",
    );

    // The skeleton must be gone, or the page still promises rows.
    await expect(loadingState(page)).toBeHidden();

    // Not inside the aria-hidden skeleton: a focusable Retry there would be tabbable but unannounced.
    expect(
      await loadError(page).evaluate((el) => el.closest('[aria-hidden="true"]') === null),
    ).toBe(true);

    await expect(page.locator('[data-testid="empty-state"]')).toBeHidden();
    await expect(connIndicator(page)).toHaveAttribute('data-state', 'reconnecting');
  });

  test('UAP2: the retry reconnects in place, with no reload', async ({ page, skipper }) => {
    const state = { unreachable: true };
    await serveStream(page, state);
    await page.goto(`${skipper.baseURL}/`);
    await expect(loadError(page)).toBeVisible();

    // Marker on the document: a Retry that reloaded would lose it.
    await page.evaluate(() => {
      (window as unknown as { __uapSameDocument: boolean }).__uapSameDocument = true;
    });

    state.unreachable = false;
    await loadRetry(page).click();

    await expect(deploysTable(page)).toBeVisible();
    await expect(connIndicator(page)).toHaveAttribute('data-state', 'connected');
    await expect(loadError(page)).toBeHidden();
    expect(
      await page.evaluate(
        () => (window as unknown as { __uapSameDocument?: boolean }).__uapSameDocument === true,
      ),
    ).toBe(true);
  });

  test('UAP3: a reachable server never shows the notice', async ({ page, skipper }) => {
    // Counter-check: UAP1 alone would pass if the notice rendered unconditionally.
    await page.goto(`${skipper.baseURL}/`);
    await expect(deploysTable(page)).toBeVisible();
    await expect(connIndicator(page)).toHaveAttribute('data-state', 'connected');
    await expect(loadError(page)).toBeHidden();
  });
});
