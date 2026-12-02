import { test, expect, type Page } from '../fixtures/test';

// Maske AM: a refused autosync write says so. See docs/dev/e2e-tests.md §4.40.
// A failed toggle looks like a click that never landed (the UC11 flake), so it is announced on the console; pins a refusing server and a request that never arrives.
const autosyncBtn = (page: Page) => page.locator('[data-testid="autosync-btn"]');
const autosyncDrawer = (page: Page) => page.locator('[data-testid="autosync-drawer"]');
const stackSwitch = (page: Page, name: string) =>
  page.locator(`[data-testid="stack-switch"][data-stack="${name}"]`);

async function openDrawer(page: Page) {
  await autosyncBtn(page).click();
  await expect(autosyncDrawer(page)).toHaveAttribute('data-ready', 'true');
  // See uc-autosync.spec.ts: wait out the open transition's moving geometry.
  await expect(autosyncDrawer(page)).toHaveAttribute('data-settled', 'true');
}

test.describe('UAM: a refused autosync write is announced', () => {
  test('UAM1: a 5xx leaves the switch on server state and says why', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);

    const web = stackSwitch(page, 'web');
    await expect(web).toHaveAttribute('aria-checked', 'true');

    await page.route('**/api/autosync', (route) =>
      route.request().method() === 'POST'
        ? route.fulfill({ status: 503, body: 'nope' })
        : route.continue(),
    );

    // The announcement is the signal: emitted in the step the switch would be repainted in, so the DOM assertion after it cannot be early.
    const refused = page.waitForEvent('console', (m) =>
      m.text().includes('autosync: toggle refused for stack web'),
    );
    await web.click();
    const msg = await refused;
    expect(msg.text()).toContain('503');

    await expect(web).toHaveAttribute('aria-checked', 'true');

    // The note is also kept on the page: the console alone reaches no CI report. The harness attaches it on failure.
    const notes = (
      await page.evaluate(() => (window as { __uiNotes?: string[] }).__uiNotes ?? [])
    ).join('\n');
    expect(notes).toContain('autosync: toggle refused for stack web');
    // Intent is recorded before the request, so a buffer holding only it proves the click reached the handler and the request went missing (T8).
    expect(notes).toContain('autosync: toggling stack web -> false');
  });

  test('UAM2: a request that never arrives is announced too', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await openDrawer(page);

    const web = stackSwitch(page, 'web');
    await expect(web).toHaveAttribute('aria-checked', 'true');

    await page.route('**/api/autosync', (route) =>
      route.request().method() === 'POST' ? route.abort('connectionfailed') : route.continue(),
    );

    const failed = page.waitForEvent('console', (m) =>
      m.text().includes('autosync: toggle for stack web did not reach the server'),
    );
    await web.click();
    await failed;
    await expect(web).toHaveAttribute('aria-checked', 'true');

    const notes = (
      await page.evaluate(() => (window as { __uiNotes?: string[] }).__uiNotes ?? [])
    ).join('\n');
    expect(notes).toContain('autosync: toggling stack web -> false');
    expect(notes).toContain('did not reach the server');
  });
});
