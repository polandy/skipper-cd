import { test, expect } from '../fixtures/test';
import type { Locator, Page, Route } from '@playwright/test';
import { NEEDS_START, todo, notes, RECORD, stubNotes, setNotes, RECORD_ROUTE, answer, part, dialog, openButton, steps, openUpdates, openEntry, top, PHONE_AND_TABLET, overflow } from '../fixtures/needs';
import { openAutosync } from '../fixtures/more';

// Maske BP: reading the notes with a model. See docs/dev/e2e-tests.md §4.69.
// The `stacks` state's update_notes and the routes are answered from the test, so no case waits for a model.

test.use({ startOptions: NEEDS_START });

const TAGS = ['1.22.4', '1.22.5', '1.22.6'];
const UNREAD = todo({ by_model: false, rule: 'database', steps: 1, notes: 3 });
const reading = (done: number) => ({ ...UNREAD, state: 'reading', progress: [done, 3], asking: TAGS });

const releases = TAGS.map((tag) => ({ tag, url: `https://example.test/${tag}`, read: false }));
const rule = { id: 'r', when: 'before', text: 'Back up the data', origin: 'rule', why: 'The format changes.' };
const BEFORE = { ...RECORD, rule: 'database', steps: [rule], releases, model: '', read_at: '0001-01-01T00:00:00Z', seconds: 0 };
const AFTER = {
  ...BEFORE,
  steps: [rule, { id: 'n', when: 'after', text: 'Run the migration', origin: 'notes', quote: 'run the migrate command', version: '1.22.5', url: 'https://example.test/1.22.5' }],
  releases: releases.map((r) => ({ ...r, read: true })),
  dropped: [{ text: 'Delete the volume.', reason: 'quote not found in the notes' }],
  model: 'test-model',
  read_at: '2026-01-01T00:00:00Z',
  seconds: 12,
};

// The POSTs the page sent, each answered with `status`.
async function reads(page: Page, status: () => number = () => 202): Promise<string[]> {
  const posts: string[] = [];
  await page.route('**/api/update-notes/**', (route: Route) => {
    posts.push(new URL(route.request().url()).pathname);
    return route.fulfill({ status: status() });
  });
  return posts;
}

const run = (page: Page) => part(page).locator('[data-needs-run]');
const viewRun = (page: Page) => dialog(page).locator('[data-needs-run]');
const status = (page: Page) => dialog(page).getByTestId('needs-status');

test('UBP1: Read the notes waits for the next state, then Stop stops the reading', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo({ state: 'not_read', steps: 0, notes: 3, by_model: false })));
  const posts = await reads(page);
  await openEntry(page, skipper.baseURL);
  await run(page).focus();
  await run(page).press('Enter');
  await expect(run(page)).toHaveAttribute('aria-disabled', 'true');
  await expect(run(page)).toBeFocused();
  await run(page).press('Enter');
  await setNotes(page, notes(reading(1)));
  await expect(run(page)).toHaveText('Stop');
  await expect(run(page)).not.toHaveAttribute('aria-disabled');
  await expect(part(page).locator('[data-needs-sentence]')).toHaveText(
    'Reading release notes 2 of 3. You can leave; the result is kept. 1 step by skipper’s rules is known already.',
  );
  for (const size of PHONE_AND_TABLET) {
    await page.setViewportSize(size);
    expect(await overflow(page), `${size.width}`).toEqual({ page: 0, past: [] });
  }
  await run(page).click();
  await expect(run(page)).toHaveAttribute('aria-disabled', 'true');
  expect(posts).toEqual([
    '/api/update-notes/gitea/server/read',
    '/api/update-notes/gitea/server/cancel',
  ]);
});

test('UBP2: a refused read says why and no model takes the button away', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo({ state: 'not_read', steps: 0, notes: 3 })));
  let code = 500;
  await reads(page, () => code);
  await openEntry(page, skipper.baseURL);
  await run(page).click();
  const notice = page.getByTestId('updates-view').locator('.notice', { hasText: 'The read could not be started' });
  await expect(notice).toHaveText('The read could not be started: Internal Server Error.');
  await expect(run(page)).not.toHaveAttribute('aria-disabled');
  code = 409;
  await run(page).click();
  await expect(part(page).locator('.up-actions')).toContainText('No model is set up.');
  await expect(run(page)).toHaveCount(0);
  await expect(notice).toHaveCount(0);
  await expect(openButton(page)).toBeFocused();
  // A state that names a model is what a server with one configured publishes.
  await setNotes(page, notes(todo({ state: 'not_read', steps: 0, notes: 3, done: 0, flagged: 1 })));
  await expect(run(page)).toHaveText('Read the notes');
});

// The tops of everything above the model block.
async function above(page: Page): Promise<number[]> {
  const targets: Locator[] = [
    dialog(page).locator('#needs-verdict'),
    status(page),
    dialog(page).locator('#needs-steps > ol > li'),
    dialog(page).locator('#needs-steps > details'),
  ];
  const tops: number[] = [];
  for (const target of targets) {
    await expect(target).toHaveCount(1);
    tops.push(await top(target));
  }
  return tops;
}

for (const size of PHONE_AND_TABLET) {
  test(`UBP3: a reading and its result move nothing above the model block at ${size.width}`, async ({ page, skipper }) => {
    await page.setViewportSize(size);
    await stubNotes(page, notes(UNREAD));
    let record = BEFORE;
    await page.route(RECORD_ROUTE, (route) => answer(route, record));
    await openEntry(page, skipper.baseURL);
    await openButton(page).click();
    await expect(viewRun(page)).toHaveText('Read the notes');
    await expect(status(page)).toHaveText('Not read yet.');
    await expect(status(page)).toHaveAttribute('aria-live', 'polite');
    const before = await above(page);
    const block = dialog(page).locator('.needs-model');
    const tall = await block.evaluate((el) => el.getBoundingClientRect().height);

    await setNotes(page, notes(reading(1)));
    await expect(status(page)).toHaveText('Reading 2 of 3: 1.22.5…');
    await expect(block.locator('.needs-lines li')).toHaveText(['1.22.4 read', '1.22.5 reading…', '1.22.6 next']);
    await expect(viewRun(page)).toHaveText('Stop');
    expect(await above(page)).toEqual(before);
    expect(await block.evaluate((el) => el.getBoundingClientRect().height)).toBeGreaterThanOrEqual(tall);
    expect(await overflow(page)).toEqual({ page: 0, past: [] });

    record = AFTER;
    await setNotes(page, notes({ ...UNREAD, steps: 2, by_model: true }));
    await expect(status(page)).toHaveText(/^Read 3 of 3 · .+ · 12 s · test-model$/);
    await expect(steps(page)).toHaveCount(2);
    await expect(block).toContainText('Written by a language model on your own network.');
    await expect(block.locator('summary')).toHaveText(['Left out (1)', 'What is remembered']);
    await expect(viewRun(page)).toHaveText('Read again');
    expect(await above(page)).toEqual(before);
    expect(await overflow(page)).toEqual({ page: 0, past: [] });
  });
}

test('UBP4: nothing to do by a model is no promise, and Read again reads', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo({ state: 'nothing', steps: 0, notes: 3 })));
  const nothing = { ...AFTER, state: 'nothing', steps: [], dropped: [] };
  await page.route(RECORD_ROUTE, (route) => answer(route, nothing));
  const posts = await reads(page);
  await openEntry(page, skipper.baseURL);
  await openButton(page).click();
  await expect(dialog(page).locator('#needs-verdict .badge')).toHaveText('nothing to do');
  await expect(dialog(page).locator('.needs-model > p').first()).toHaveText(
    '3 release notes were read and name no step. That is what the notes say; it is not a promise.',
  );
  await viewRun(page).click();
  await expect(viewRun(page)).toHaveAttribute('aria-disabled', 'true');
  expect(posts).toEqual(['/api/update-notes/gitea/server/read']);
});

test('UBP7: a focused release link keeps the focus across a repaint', async ({ page, skipper }) => {
  await stubNotes(page, notes(UNREAD));
  let record = BEFORE;
  await page.route(RECORD_ROUTE, (route) => answer(route, record));
  await openEntry(page, skipper.baseURL);
  await openButton(page).click();
  await dialog(page).getByText('Release notes in between').click();
  const listed = dialog(page).locator('#needs-steps > details').getByRole('link', { name: '1.22.5' });
  await listed.focus();
  for (const done of [1, 2]) {
    await setNotes(page, notes(reading(done)));
    await expect(status(page)).toHaveText(`Reading ${done + 1} of 3: ${TAGS[done]}…`);
    await expect(listed).toBeFocused();
  }
  record = AFTER;
  await setNotes(page, notes({ ...UNREAD, steps: 2, by_model: true }));
  await expect(steps(page)).toHaveCount(2);
  await expect(listed).toBeFocused();
  // The step's link has the same address as the listed one.
  const inStep = dialog(page).locator('.needs-model').getByRole('link', { name: '1.22.5 release notes' });
  await inStep.focus();
  record = { ...AFTER, done: ['r'] };
  await setNotes(page, notes({ ...UNREAD, steps: 2, done: 1, by_model: true }));
  await expect(steps(page).first()).toBeChecked();
  await expect(inStep).toBeFocused();
});

const confirm = (page: Page) => page.getByTestId('confirm-dialog');
const LINE = 'Release notes of server 1.22.3 → 1.22.6: to do, 0 of 2 steps ticked. Read by a model; may be wrong.';
const noteLine = (page: Page) => confirm(page).locator('li', { hasText: 'Release notes of' });

test.describe('before a retry', () => {
  // Up 1 and 2 are the startup deploys; the third is the push.
  test.use({ startOptions: { ...NEEDS_START, stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '3' } } });

  test('UBP5: Retry once says what the notes ask and leads to the steps', async ({ page, skipper }) => {
    await stubNotes(page, notes(todo()));
    await page.route(RECORD_ROUTE, (route) => answer(route));
    await openUpdates(page, skipper.baseURL);
    const retries: string[] = [];
    page.on('request', (r) => r.url().endsWith('/retry') && retries.push(r.url()));
    skipper.setStackImage('gitea', '1.22.6');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await page.goto(`${skipper.baseURL}/#stacks/gitea`);
    const retry = page.locator('[data-testid="detail-panel"][data-stack="gitea"] [data-testid="retry-btn"]');
    await retry.click();
    await expect(noteLine(page)).toContainText(LINE);
    await expect(confirm(page).locator('li').nth(1)).toContainText(LINE);
    for (const size of PHONE_AND_TABLET) {
      await page.setViewportSize(size);
      const past = await confirm(page).evaluate((el) => el.scrollWidth - el.clientWidth);
      expect(past, `${size.width}`).toBe(0);
    }
    await noteLine(page).getByRole('button', { name: 'See the steps' }).click();
    await expect(confirm(page)).toBeHidden();
    await expect(steps(page)).toHaveCount(2);
    await page.keyboard.press('Escape');
    await expect(retry).toBeFocused();
    expect(retries).toEqual([]);
  });
});

test('UBP6: Resume adds the line only for the target the waiting change moves to', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  await openUpdates(page, skipper.baseURL);
  expect(await skipper.postAutosync('gitea', false)).toBe(200);
  skipper.setStackImage('gitea', '1.22.6');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(page.getByTestId('tab-updates')).toHaveText('3');
  // The question reads the roster, which may arrive after the queue.
  await page.waitForFunction(() => {
    type Shell = { state: { rosterSnap: { name: string; pending_change?: object }[] } };
    const app = (window as unknown as { App: Shell }).App;
    return app.state.rosterSnap.some((e) => e.name === 'gitea' && !!e.pending_change);
  });
  const ask = async () => {
    await openAutosync(page);
    // Without the queued row the switch resumes at once instead of asking.
    // Until the page knows of the waiting change, the switch resumes at once.
    await expect(page.locator('[data-testid="queue-item"][data-stack="gitea"]')).toBeVisible();
    await page.locator('[data-testid="stack-switch"][data-stack="gitea"]').click();
    await expect(confirm(page).locator('h2')).toHaveText('Resume gitea?');
  };
  await ask();
  await expect(noteLine(page)).toContainText(LINE);
  await page.getByTestId('confirm-cancel').click();
  await setNotes(page, notes(todo({ target: '1.22.7' })));
  await ask();
  await expect(confirm(page).locator('li')).not.toHaveCount(0);
  await expect(noteLine(page)).toHaveCount(0);
});
