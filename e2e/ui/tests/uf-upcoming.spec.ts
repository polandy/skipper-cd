import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';
import type { Skipper } from '../fixtures/harness';

// Maske F: Upcoming-deploys look-ahead. See docs/dev/e2e-tests.md §4.7.
// Three stacks pushed together under a held `up` on web: the `upcoming` snapshot is [api, db], driven by the real backend.

test.use({ startOptions: { stacks: ['web', 'api', 'db'] } });

const line = (page: Page) => page.locator('[data-testid="deploy-indicator"]');
const runOpen = (page: Page) => page.locator('[data-testid="run-open"]');
const runDrawer = (page: Page) => page.locator('[data-testid="run-drawer"]');

// heldRun pushes a change to all three stacks under a held `up`; returns once the line shows web deploying and [api, db] upcoming.
async function heldRun(page: Page, skipper: Skipper) {
  skipper.hold();
  skipper.setStackImage('web', '1.26');
  skipper.setStackImage('api', '1.26');
  skipper.setStackImage('db', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(line(page)).toContainText('skipper is deploying web. Next: api, db.');
}

// UF2 — Run panel: opens from the line's button, lists the run in deploy order, closes when the run ends.
test('UF2: See the run opens the panel with the ordered run', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await heldRun(page, skipper);

  await runOpen(page).click();
  await expect(runDrawer(page)).toHaveClass(/open/);

  const webRow = runDrawer(page).locator('.run-row[data-stack="web"]');
  await expect(webRow).toHaveClass(/active/);
  await expect(webRow).toContainText('deploying now');
  await expect(runDrawer(page).locator('.run-row[data-stack="api"]')).toContainText('next');
  await expect(runDrawer(page).locator('.run-row[data-stack="db"]')).toBeVisible();

  skipper.release();
  await expect(line(page)).toHaveAttribute('data-state', 'idle');
  await expect(runDrawer(page)).not.toHaveClass(/open/);
  // The button went with the line, so the focus lands on the active tab.
  await expect(page.locator('[data-testid="view-toggle"] button[aria-current="page"]')).toBeFocused();
});

// UF4 — The line names the run and its button opens and closes the panel.
test('UF4: a running deploy shows the line with the stack and what is next, and See the run opens the panel', async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await heldRun(page, skipper);
  await expect(line(page)).toBeVisible();
  await expect(line(page)).toHaveAttribute('data-state', 'deploying');
  await expect(runOpen(page)).toHaveText('See the run');
  // Its box holds its label; a bare label would be squeezed into an icon button.
  expect(await runOpen(page).evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  await expect(runOpen(page)).toHaveAttribute('aria-expanded', 'false');

  await runOpen(page).click();
  await expect(runDrawer(page)).toHaveClass(/open/);
  await expect(runOpen(page)).toHaveAttribute('aria-expanded', 'true');
  await page.keyboard.press('Escape');
  await expect(runDrawer(page)).not.toHaveClass(/open/);
  await expect(runOpen(page)).toBeFocused();

  skipper.release();
  await expect(line(page)).toBeHidden();
});

// UF5 — Asserted after the first row rendered, so the page has had its say.
test('UF5: no deploy, no line', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
  await expect(page.locator('[data-testid="roster-row"]').first()).toBeVisible();
  await expect(line(page)).toHaveAttribute('data-state', 'idle');
  await expect(line(page)).toBeHidden();
  await expect(page.locator('[data-testid="offline-banner"]')).toBeHidden();
});

// UF6 — The line keeps one height, one line from 701 px and two below, however long its text.
for (const viewport of [
  { width: 1194, height: 834 },
  { width: 390, height: 844 },
]) {
  test(`UF6: a long text does not change the line's height at ${viewport.width} px`, async ({ page, skipper }) => {
    await page.setViewportSize(viewport);
    await page.goto(`${skipper.baseURL}/`);
    await heldRun(page, skipper);

    // The layout height: the slide-in transform does not touch it.
    const height = () => line(page).evaluate((el) => (el as HTMLElement).offsetHeight);
    const short = await height();
    // The text is the only thing under test; a real run cannot produce names this long.
    await line(page).locator('.notice-text').evaluate((el) => {
      el.textContent = 'skipper is deploying a-very-long-stack-name. '.repeat(12);
    });
    expect(await height()).toBe(short);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    skipper.release();
  });
}

// UF7 — A stream that sends `upcoming` alone: the moment between two stacks of a run, which a real run cannot hold.
test('UF7: the line stays up while only upcoming stacks are left', async ({ page, skipper }) => {
  await page.route('**/api/events**', (route) =>
    route.fulfill({
      contentType: 'text/event-stream',
      // The long retry keeps the ended stream from reconnecting during the test.
      body: 'retry: 3600000\n\nevent: upcoming\ndata: {"upcoming":["db"]}\n\n',
    }),
  );
  await page.goto(`${skipper.baseURL}/`);

  await expect(line(page)).toHaveAttribute('data-state', 'deploying');
  await expect(line(page).locator('.notice-text')).toHaveText('skipper is deploying. Next: db.');
});
