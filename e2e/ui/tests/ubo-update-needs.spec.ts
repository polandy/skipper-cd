import { test, expect } from '../fixtures/test';
import type { Locator, Page, Route } from '@playwright/test';

// Maske BO: what each update needs, and the steps view. See docs/dev/e2e-tests.md §4.68.
// The `stacks` state's update_notes and the peers state are set from the test (stubNotes), and the record route is
// answered by the test, so no case waits for a model or a forge; UBO10 runs against the real server.

const running = (service: string, image: string) => [
  { Service: service, Name: `${service}-1`, Image: `{{registry}}/${image}`, State: 'running', Health: 'healthy' },
];

test.use({
  startOptions: {
    stacks: ['gitea', 'db'],
    healthPoll: 1,
    initialCompose: {
      gitea: 'services:\n  server:\n    image: {{registry}}/gitea/gitea:1.22.3\n',
      db: 'services:\n  postgres:\n    image: {{registry}}/postgres:16.4\n',
    },
    initialHealth: { gitea: running('server', 'gitea/gitea:1.22.3'), db: running('postgres', 'postgres:16.4') },
    updateCheck: { tags: { 'gitea/gitea': ['1.22.3', '1.22.6'], postgres: ['16.4', '16.6', '17.2'] } },
  },
});

type Line = Record<string, unknown>;

const todo = (extra: Line = {}): Line => ({ target: '1.22.6', state: 'todo', steps: 2, done: 0, by_model: true, ...extra });
const notes = (gitea: Line) => ({ stacks: { gitea: { server: gitea } }, model: 'test-model' });

const STATES: [string, string, Line][] = [
  ['not_read', 'not read', { steps: 0, notes: 3, flagged: 2 }],
  ['reading', 'reading…', { steps: 0 }],
  ['nothing', 'nothing to do', { steps: 0, notes: 1 }],
  ['todo', 'to do', {}],
  ['unclear', 'unclear', { text: 'A long sentence about what is unclear. '.repeat(12) }],
  ['no_notes', 'no notes', { text: 'No notes.' }],
  ['offline', 'reader offline', { text: 'The reader did not answer.' }],
];

const RECORD = {
  stack: 'gitea',
  service: 'server',
  image: 'gitea/gitea',
  running: '1.22.3',
  target: '1.22.6',
  level: 'patch',
  rule: '',
  line: '',
  stop: '',
  state: 'todo',
  why: '',
  steps: [
    { id: 'a', when: 'before', text: 'Back up the data', origin: 'rule', why: 'The format changes.' },
    { id: 'b', when: 'after', text: 'Run the migration', origin: 'notes', quote: 'run migrate', version: '1.22.5', url: 'https://example.test/r' },
  ],
  done: [] as string[],
  releases: [{ tag: '1.22.5', url: 'https://example.test/r', read: true }],
  dropped: [],
  model: 'test-model',
  read_at: '2026-01-01T00:00:00Z',
  seconds: 4,
};

const PEERS = {
  self: 'host-a',
  peers: [
    {
      name: 'host-b',
      url: 'https://host-b.example.test',
      reachable: true,
      stale: false,
      last_seen: '2026-01-01T00:00:00Z',
      state: {
        stacks: {
          roster: [{ name: 'web' }],
          updates: { stacks: { web: { app: { running: '1.0.0', in_major: '1.0.1', level: 'patch' } } }, checked_at: '2026-01-01T00:00:00Z' },
          update_notes: { stacks: { web: { app: { target: '1.0.1', state: 'unclear', text: 'Read the notes first.', steps: 0 } } }, model: 'm' },
        },
      },
    },
  ],
};

// stubNotes replaces update_notes on every `stacks` state and lets the test send one again, or a peers state.
// A page loaded with a peer's address gets `onPeerLink` right after its first `stacks` state, as a server's baseline does.
async function stubNotes(page: Page, initial: unknown, onPeerLink: unknown = null): Promise<void> {
  await page.addInitScript(([first, baseline]) => {
    const peerLink = location.hash.startsWith('#updates/host-b/');
    const w = window as unknown as Record<string, unknown>;
    let current: unknown = first;
    let last: { handle: (e: { data: string }) => void; data: Record<string, unknown> } | null = null;
    let peers: ((e: { data: string }) => void) | null = null;
    const send = () => last!.handle({ data: JSON.stringify({ ...last!.data, update_notes: current }) });
    w.__setNotes = (next: unknown) => {
      current = next;
      send();
    };
    w.__setPeers = (data: unknown) => peers!({ data: JSON.stringify(data) });
    window.EventSource = class extends window.EventSource {
      addEventListener(name: string, handle: (e: never) => void) {
        const fn = handle as unknown as (e: { data: string }) => void;
        if (name === 'peers') peers = fn;
        if (name !== 'stacks') return super.addEventListener(name, handle);
        super.addEventListener(name, (e) => {
          last = { handle: fn, data: JSON.parse((e as MessageEvent<string>).data) };
          send();
          if (peerLink && baseline) peers!({ data: JSON.stringify(baseline) });
        });
      }
    } as typeof EventSource;
  }, [initial, onPeerLink]);
}

const setNotes = (page: Page, next: unknown) =>
  page.evaluate((n) => (window as unknown as { __setNotes: (n: unknown) => void }).__setNotes(n), next);

const RECORD_ROUTE = '**/api/v1/update-notes/**';
const answer = (route: Route, record: unknown = RECORD) => route.fulfill({ json: record });

const view = (page: Page) => page.getByTestId('updates-view');
const entry = (page: Page, stack: string, group = 'small') =>
  view(page).locator(`[data-group="${group}"] .up-entry[data-stack="${stack}"]`);
const lineOf = (page: Page, stack: string) => entry(page, stack).getByTestId('update-entry');
const slot = (page: Page) => entry(page, 'gitea').locator('.up-needs');
const part = (page: Page) => entry(page, 'gitea').locator('[data-needs-key]');
const dialog = (page: Page) => page.getByTestId('needs-dialog');
const openButton = (page: Page) => part(page).locator('[data-needs-open]');
const title = (page: Page) => dialog(page).getByRole('heading', { name: 'What this update needs' });
const loading = (page: Page) => dialog(page).getByText('Loading the steps…');
const steps = (page: Page) => dialog(page).locator('input[data-step]');

// Three entries: gitea and db (small), db (major); the count is the signal that the check has run.
async function openUpdates(page: Page, baseURL: string): Promise<void> {
  await page.goto(`${baseURL}/`);
  await expect(page.getByTestId('tab-updates')).toHaveText('3');
  await page.locator('[data-testid="view-toggle"] button[data-view="updates"]').click();
  await expect(view(page)).toBeVisible();
}

async function openEntry(page: Page, baseURL: string): Promise<void> {
  await openUpdates(page, baseURL);
  await lineOf(page, 'gitea').click();
  await expect(part(page)).toBeVisible();
}

const top = (target: Locator) => target.evaluate((el) => el.getBoundingClientRect().top);
const height = (target: Locator) => target.evaluate((el) => el.getBoundingClientRect().height);

const PHONE_AND_TABLET = [
  { width: 360, height: 800 },
  { width: 390, height: 844 },
  { width: 1194, height: 834 },
];

const overflow = (page: Page) =>
  page.evaluate(() => {
    const root = document.documentElement;
    const past = [...document.querySelectorAll('#updates-view *, #needs-dialog[open] *')].filter(
      (el) => el.getBoundingClientRect().right > root.clientWidth + 0.5,
    );
    return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
  });

test('UBO1: every state has its word in a slot of one width', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  await openUpdates(page, skipper.baseURL);
  await expect(slot(page)).toHaveText('to do');
  const width = await slot(page).evaluate((el) => el.getBoundingClientRect().width);
  for (const [state, word, extra] of STATES) {
    await setNotes(page, notes(todo({ state, ...extra })));
    await expect(slot(page)).toHaveText(word);
    await expect(slot(page).locator('.badge')).toHaveAttribute('data-needs', state);
    expect(await slot(page).evaluate((el) => el.getBoundingClientRect().width), state).toBe(width);
  }
});

test('UBO13: of a service with two entries only the one the record describes has a word', async ({ page, skipper }) => {
  await stubNotes(page, { stacks: { db: { postgres: todo({ target: '17.2' }) } }, model: 'test-model' });
  await openUpdates(page, skipper.baseURL);
  await expect(entry(page, 'db', 'major').locator('.up-needs')).toHaveText('to do');
  await expect(entry(page, 'db').locator('.up-needs')).toHaveText('');
  await lineOf(page, 'db').click();
  await expect(entry(page, 'db').locator('.up-body .eyebrow').first()).toHaveText('How to apply');
  await expect(entry(page, 'db').locator('[data-needs-key]')).toHaveCount(0);
});

test('UBO14: a changed sentence of the opened entry is announced', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  await openEntry(page, skipper.baseURL);
  const announcer = page.locator('#a11y-announce');
  await expect(announcer).toHaveAttribute('data-announce-ready', '1');
  await setNotes(page, notes(todo({ done: 1 })));
  await expect(announcer).toHaveText('2 steps to do. 1 of 2 ticked.');
});

test('UBO2: the part is first in an opened entry and moves nothing when the state changes', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  await openEntry(page, skipper.baseURL);
  await expect(entry(page, 'gitea').locator('.up-body > :first-child')).toHaveAttribute('data-needs-key', /gitea\/server$/);
  for (const size of [
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    await page.setViewportSize(size);
    await setNotes(page, notes(todo()));
    const how = entry(page, 'gitea').locator('.up-body > .eyebrow').first();
    const below = lineOf(page, 'db');
    await expect(how).toHaveText('How to apply');
    const before = { how: await top(how), below: await top(below), part: await height(part(page)) };
    for (const [state, word, extra] of STATES) {
      await setNotes(page, notes(todo({ state, ...extra })));
      await expect(part(page).locator('.badge')).toHaveText(word);
      const after = { how: await top(how), below: await top(below), part: await height(part(page)) };
      expect(after, `${state} at ${size.width}`).toEqual(before);
      expect(await height(part(page).locator('.up-actions'))).toBe(44);
      expect(await overflow(page), `${state} at ${size.width}`).toEqual({ page: 0, past: [] });
    }
  }
});

test('UBO3: the steps view takes the focus, has an address and gives the focus back', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  await page.route(RECORD_ROUTE, (route) => answer(route));
  await openEntry(page, skipper.baseURL);
  await openButton(page).click();
  await expect(title(page)).toBeFocused();
  await expect(steps(page)).toHaveCount(2);
  await expect(dialog(page).locator('#needs-what')).toHaveText('gitea · server 1.22.3 → 1.22.6');
  expect(new URL(page.url()).hash).toBe('#updates/gitea/server/needs');
  for (const size of PHONE_AND_TABLET) {
    await page.setViewportSize(size);
    expect(await overflow(page), `${size.width}x${size.height}`).toEqual({ page: 0, past: [] });
  }
  await page.keyboard.press('Escape');
  await expect(dialog(page)).toBeHidden();
  await expect(openButton(page)).toBeFocused();
  expect(new URL(page.url()).hash).toBe('');
});

test('UBO4: a link and a reload open the steps view', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  await page.route(RECORD_ROUTE, (route) => answer(route));
  await page.goto(`${skipper.baseURL}/#updates/gitea/server/needs`);
  await expect(dialog(page)).toBeVisible();
  await expect(steps(page)).toHaveCount(2);
  await expect(view(page)).toBeVisible();
  await page.reload();
  await expect(steps(page)).toHaveCount(2);
  await dialog(page).getByRole('button', { name: 'Close' }).click();
  await expect(dialog(page)).toBeHidden();
  expect(new URL(page.url()).hash).toBe('');
  await page.goto(`${skipper.baseURL}/#updates/gitea/server/needs`);
  await expect(dialog(page)).toBeVisible();
  // The top left corner is outside the dialog's box, so it is the backdrop.
  await page.mouse.click(5, 5);
  await expect(dialog(page)).toBeHidden();
  expect(new URL(page.url()).hash).toBe('');
});

test('UBO5: the record arrives without moving what is read, and its boxes can be ticked', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  let release!: (route: Route) => void;
  const held = new Promise<Route>((resolve) => (release = resolve));
  await page.route(RECORD_ROUTE, (route) => release(route));
  await openEntry(page, skipper.baseURL);
  await openButton(page).click();
  await expect(loading(page)).toBeVisible();
  const verdict = dialog(page).locator('#needs-verdict');
  const block = dialog(page).locator('#needs-steps');
  await expect(verdict.locator('.badge')).toHaveText('to do');
  await expect(dialog(page).getByRole('button', { name: 'Copy as text' })).toBeDisabled();
  const before = { head: await top(title(page)), verdict: await top(verdict), block: await top(block) };
  const tall = await height(block);
  await answer(await held);
  await expect(steps(page)).toHaveCount(2);
  expect({ head: await top(title(page)), verdict: await top(verdict), block: await top(block) }).toEqual(before);
  expect(await height(block)).toBeGreaterThanOrEqual(tall);
  for (const box of await steps(page).all()) await expect(box).toBeEnabled();
});

test('UBO15: the path of a required stop stands under the verdict', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  await page.route(RECORD_ROUTE, (route) => answer(route, { ...RECORD, stop: '1.22.5' }));
  await openEntry(page, skipper.baseURL);
  await openButton(page).click();
  await expect(dialog(page).locator('#needs-verdict p')).toHaveText('1.22.3 → 1.22.5 required stop → 1.22.6');
});

test('UBO6: a failed request says why and Try again loads the steps', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  let calls = 0;
  await page.route(RECORD_ROUTE, (route) => (++calls === 1 ? route.fulfill({ status: 500 }) : answer(route)));
  await openEntry(page, skipper.baseURL);
  await openButton(page).click();
  await expect(dialog(page).locator('#needs-steps p')).toHaveText('The steps could not be loaded: Internal Server Error.');
  await dialog(page).getByRole('button', { name: 'Try again' }).click();
  await expect(steps(page)).toHaveCount(2);
});

test('UBO7: the record is fetched again only for a new target, state, step count or tick', async ({ page, skipper }) => {
  await page.setViewportSize({ width: 390, height: 500 });
  await stubNotes(page, notes(todo()));
  let calls = 0;
  const later = { ...RECORD, steps: [], done: ['a'] };
  const answers = [RECORD, later, { ...later, target: '1.22.7' }];
  await page.route(RECORD_ROUTE, (route) => answer(route, answers[calls++]));
  await openEntry(page, skipper.baseURL);
  await openButton(page).click();
  await expect(steps(page)).toHaveCount(2);
  const fold = dialog(page).locator('#needs-steps details').first();
  await fold.locator('summary').click();
  const body = dialog(page).locator('#needs-body');
  const block = dialog(page).locator('#needs-steps');
  await body.evaluate((el) => (el.scrollTop = 40));
  const tall = await height(block);
  // The verdict line's source is the signal that this state was applied.
  await setNotes(page, notes(todo({ by_model: false })));
  await expect(dialog(page).locator('#needs-verdict')).toContainText('no model involved');
  expect(calls).toBe(1);
  await setNotes(page, notes(todo({ done: 1 })));
  await expect(steps(page)).toHaveCount(0);
  expect(calls).toBe(2);
  await expect(fold).toHaveAttribute('open', '');
  expect(await body.evaluate((el) => el.scrollTop)).toBe(40);
  expect(await height(block)).toBeGreaterThanOrEqual(tall);
  await setNotes(page, notes(todo({ done: 1, target: '1.22.7' })));
  await expect(dialog(page).locator('#needs-what')).toHaveText('gitea · server 1.22.3 → 1.22.7');
  expect(calls).toBe(3);
});

test('UBO8: Copy as text copies the text and says so', async ({ page, skipper }) => {
  await page.clock.install();
  await stubNotes(page, notes(todo()));
  await page.route(RECORD_ROUTE, (route) => answer(route));
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
  await openEntry(page, skipper.baseURL);
  await openButton(page).click();
  await expect(steps(page)).toHaveCount(2);
  const copy = dialog(page).locator('#needs-copy');
  const width = await copy.evaluate((el) => el.getBoundingClientRect().width);
  await copy.click();
  await expect(copy).toHaveText('Copied');
  expect(await copy.evaluate((el) => el.getBoundingClientRect().width)).toBe(width);
  const text = await page.evaluate(() => navigator.clipboard.readText());
  expect(text).toContain('Update gitea/server: gitea/gitea 1.22.3 → 1.22.6 (patch)');
  expect(text).toContain('2. [ ] (after) Run the migration');
  await page.clock.fastForward(8000);
  await expect(copy).toHaveText('Copy as text');
  await page.evaluate(() => {
    navigator.clipboard.writeText = () => Promise.reject(new Error('refused'));
  });
  await copy.click();
  await expect(page.getByTestId('toast-text')).toHaveText('Could not copy the text.');
  await expect(copy).toHaveText('Copy as text');
});

test('UBO9: without update_notes the rows render and say nothing', async ({ page, skipper }) => {
  await stubNotes(page, null);
  await openUpdates(page, skipper.baseURL);
  await expect(view(page).getByTestId('update-entry')).toHaveCount(3);
  await lineOf(page, 'gitea').click();
  await expect(entry(page, 'gitea').locator('.up-body .eyebrow').first()).toHaveText('How to apply');
  await expect(page.locator('[data-needs]')).toHaveCount(0);
});

test('UBO10: the real server says no notes and serves the record, and Open stack leads on', async ({ page, skipper }) => {
  await openUpdates(page, skipper.baseURL);
  await expect(slot(page)).toHaveText('no notes');
  await lineOf(page, 'gitea').click();
  await openButton(page).click();
  await expect(dialog(page).locator('#needs-steps')).toContainText('No model address is set (update_notes.url).');
  await dialog(page).getByRole('button', { name: 'Open stack' }).click();
  await expect(dialog(page)).toBeHidden();
  await expect(page.locator('[data-testid="detail-panel"][data-stack="gitea"]')).toBeVisible();
  expect(new URL(page.url()).hash).toBe('#stacks/gitea');
});

test("UBO11: a peer's update shows the sentence and leads to that host", async ({ page, skipper }) => {
  await stubNotes(page, null);
  await openUpdates(page, skipper.baseURL);
  await page.evaluate((d) => (window as unknown as { __setPeers: (d: unknown) => void }).__setPeers(d), PEERS);
  await lineOf(page, 'web').click();
  const webPart = entry(page, 'web').locator('[data-needs-key]');
  await expect(webPart.locator('[data-needs-run]')).toHaveCount(0);
  await webPart.locator('[data-needs-open]').click();
  await expect(dialog(page).locator('#needs-steps p')).toHaveText('Read the notes first.');
  await expect(dialog(page).getByRole('link', { name: 'Open host-b' })).toHaveAttribute(
    'href',
    'https://host-b.example.test/#updates/web/app/needs',
  );
  await expect(dialog(page).locator('#needs-copy')).toBeHidden();
  expect(new URL(page.url()).hash).toBe('#updates/host-b/web/app/needs');
});

test("UBO16: a peer's address shows that peer's sentence after a load", async ({ page, skipper }) => {
  // This host's line matches the peer's in state, steps and done, so only the host tells them apart.
  const local = { stacks: { web: { app: { target: '1.0.1', state: 'unclear', text: 'Local sentence.', steps: 0 } } } };
  await stubNotes(page, local, PEERS);
  // The update check has run, so the first `stacks` state of the next load already carries updates.
  await openUpdates(page, skipper.baseURL);
  await page.goto('about:blank');
  await page.goto(`${skipper.baseURL}/#updates/host-b/web/app/needs`);
  await expect(dialog(page).getByRole('link', { name: 'Open host-b' })).toBeVisible();
  await expect(dialog(page).locator('#needs-steps p')).toHaveText('Read the notes first.');
});

test('UBO12: Read the notes and Stop call their routes and say when refused', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo({ state: 'not_read', steps: 0 })));
  const posts: string[] = [];
  await page.route('**/api/update-notes/**', (route) => {
    posts.push(`${route.request().method()} ${new URL(route.request().url()).pathname}`);
    return route.fulfill({ status: posts.length === 1 ? 202 : 409 });
  });
  await openEntry(page, skipper.baseURL);
  const run = part(page).locator('[data-needs-run]');
  await run.focus();
  await run.press('Enter');
  await setNotes(page, notes(todo({ state: 'reading', steps: 0 })));
  await expect(run).toHaveText('Stop');
  await expect(run).toBeFocused();
  await run.click();
  await expect(page.getByTestId('toast-text')).toHaveText('Could not stop the reading: Conflict.');
  expect(posts).toEqual([
    'POST /api/update-notes/gitea/server/read',
    'POST /api/update-notes/gitea/server/cancel',
  ]);
});

const panel = (page: Page) => page.getByTestId('health-panel');
const svcLine = (page: Page) => panel(page).getByTestId('svc-needs');
const lineButton = (page: Page) => svcLine(page).locator('[data-needs-open]');

// The version chip's marker is the signal that the check has run and the panel is painted.
async function openStackPage(page: Page, baseURL: string, stack: string): Promise<void> {
  await page.goto(`${baseURL}/#stacks/${stack}`);
  await page.getByRole('tab', { name: /^Containers/ }).click();
  await expect(panel(page).getByRole('button', { name: 'See updates' })).toBeVisible();
}

const stackOverflow = (page: Page) =>
  page.evaluate(() => {
    const root = document.documentElement;
    const past = [...document.querySelectorAll('.health-panel *')].filter(
      (el) => el.getClientRects().length > 0 && el.getBoundingClientRect().right > root.clientWidth + 0.5,
    );
    return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
  });

test('UBO17: the stack page says what a service update needs and opens the steps', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  await page.route(RECORD_ROUTE, (route) => answer(route));
  await openStackPage(page, skipper.baseURL, 'gitea');
  await expect(svcLine(page)).toHaveAttribute('data-service', 'server');
  await expect(svcLine(page).locator('[data-needs]')).toHaveText('to do');
  await expect(svcLine(page)).toContainText('→ 1.22.6');
  await expect(svcLine(page)).toContainText('read by a model · may be wrong');
  for (const size of PHONE_AND_TABLET) {
    await page.setViewportSize(size);
    await expect(svcLine(page)).toBeVisible();
    expect(await stackOverflow(page), `${size.width}x${size.height}`).toEqual({ page: 0, past: [] });
  }
  await lineButton(page).focus();
  await lineButton(page).press('Enter');
  await expect(title(page)).toBeFocused();
  await expect(steps(page)).toHaveCount(2);
  await page.keyboard.press('Escape');
  await expect(dialog(page)).toBeHidden();
  await expect(lineButton(page)).toBeFocused();
  expect(new URL(page.url()).hash).toBe('#stacks/gitea');
});

// One test per viewport: seven states each are a test's worth of renders.
for (const size of PHONE_AND_TABLET) {
  test(`UBO18: a new state changes the word and its icon and moves nothing at ${size.width}`, async ({ page, skipper }) => {
    await page.setViewportSize(size);
    await stubNotes(page, notes(todo()));
    await openStackPage(page, skipper.baseURL, 'gitea');
    const word = svcLine(page).locator('[data-needs]');
    const icon = () => word.locator('svg').innerHTML();
    await expect(word).toHaveText('to do');
    const [before, was] = [await height(svcLine(page)), await icon()];
    await lineButton(page).focus();
    for (const [state, label, extra] of STATES) {
      await setNotes(page, notes(todo({ state, ...extra })));
      await expect(word).toHaveText(label);
      expect(await height(svcLine(page)), state).toBe(before);
      await expect(lineButton(page)).toBeFocused();
    }
    await setNotes(page, notes(todo({ state: 'reading', steps: 0 })));
    await expect(word).toHaveText('reading…');
    await expect(lineButton(page)).toHaveText('Details');
    expect(await icon()).not.toBe(was);
  });
}

test('UBO19: the line is only there for the update its record describes', async ({ page, skipper }) => {
  await stubNotes(page, null);
  await openStackPage(page, skipper.baseURL, 'db');
  await expect(svcLine(page)).toHaveCount(0);
  const db = (target: string) => ({ stacks: { db: { postgres: todo({ target }) } } });
  await setNotes(page, db('17.2'));
  await expect(svcLine(page)).toContainText('→ 17.2');
  await setNotes(page, db('16.5'));
  await expect(svcLine(page)).toHaveCount(0);
  await setNotes(page, db('16.6'));
  await expect(svcLine(page)).toContainText('→ 16.6');
});

async function openPeerStackPage(page: Page, baseURL: string, peers: unknown): Promise<void> {
  await stubNotes(page, null);
  await openUpdates(page, baseURL);
  await page.evaluate((d) => (window as unknown as { __setPeers: (d: unknown) => void }).__setPeers(d), peers);
  await lineOf(page, 'web').click();
  await entry(page, 'web').getByRole('button', { name: 'Open stack' }).click();
  await page.getByRole('tab', { name: /^Containers/ }).click();
}

const bottom = (target: Locator) => target.evaluate((el) => el.getBoundingClientRect().bottom);

test("UBO20: a peer's stack page shows its line and leads to its steps", async ({ page, skipper }) => {
  await openPeerStackPage(page, skipper.baseURL, PEERS);
  // The peer reports no containers, so the line names its service itself.
  await expect(svcLine(page).locator('.hp-name')).toHaveText('app');
  await expect(svcLine(page).locator('[data-needs]')).toHaveText('unclear');
  for (const size of PHONE_AND_TABLET) {
    await page.setViewportSize(size);
    const nameEnd = await bottom(svcLine(page).locator('.hp-name'));
    for (const below of [svcLine(page).locator('[data-needs]'), lineButton(page)]) {
      expect(await top(below), `${size.width}x${size.height}`).toBeGreaterThanOrEqual(nameEnd);
    }
    expect(await stackOverflow(page), `${size.width}x${size.height}`).toEqual({ page: 0, past: [] });
  }
  await lineButton(page).click();
  await expect(dialog(page).getByRole('link', { name: 'Open host-b' })).toBeVisible();
});

test('UBO21: a differing service without a container is named once', async ({ page, skipper }) => {
  const peers = structuredClone(PEERS);
  Object.assign(peers.peers[0].state.stacks.roster[0], {
    deviation: { items: [{ service: 'app', kind: 'missing', deployed: 'app:1.0.0' }] },
  });
  await openPeerStackPage(page, skipper.baseURL, peers);
  await expect(panel(page).getByTestId('svc-missing')).toContainText('app');
  await expect(svcLine(page).locator('[data-needs]')).toHaveText('unclear');
  await expect(panel(page).locator('.hp-name')).toHaveText(['app']);
});

const tickRow = (page: Page) => dialog(page).locator('#needs-tick-error');
const tickError = (page: Page) => tickRow(page).locator('.notice');

test('UBO22: a tick is kept on the server and survives a reload', async ({ page, skipper }) => {
  await openUpdates(page, skipper.baseURL);
  await page.goto(`${skipper.baseURL}/#updates/db/postgres/needs`);
  const box = steps(page).first();
  await expect(box).toBeEnabled();
  await expect(box).not.toBeChecked();
  const label = dialog(page).locator('#needs-steps label').first();
  const before = await height(label);
  await box.focus();
  await box.press('Space');
  await expect(box).toBeChecked();
  await expect(label).toHaveCSS('text-decoration-line', 'line-through');
  expect(await height(label)).toBe(before);
  // The sentence changes only when the published state made the view read the record again.
  const sentence = dialog(page).locator('#needs-steps > p').first();
  await expect(sentence).toContainText('1 of');
  await expect(box).toBeFocused();
  await page.reload();
  await expect(steps(page).first()).toBeChecked();
  await steps(page).first().uncheck();
  await expect(dialog(page).locator('#needs-steps > p').first()).toContainText('0 of');
  await page.reload();
  await expect(steps(page).first()).not.toBeChecked();
});

test('UBO23: a tick that cannot be saved goes back and says why without moving anything', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  await page.route(RECORD_ROUTE, (route) => answer(route));
  const bodies: unknown[] = [];
  let release!: (route: Route) => void;
  let held = new Promise<Route>((resolve) => (release = resolve));
  await page.route('**/api/update-notes/*/*/steps/*', (route) => {
    bodies.push([new URL(route.request().url()).pathname, route.request().postDataJSON()]);
    release(route);
  });
  await openEntry(page, skipper.baseURL);
  await openButton(page).click();
  const box = steps(page).first();
  for (const size of PHONE_AND_TABLET) {
    await page.setViewportSize(size);
    await expect(tickError(page)).toHaveCount(0);
    const before = { box: await top(box), foot: await top(dialog(page).locator('.confirm-actions')) };
    await box.check();
    const route = await held;
    held = new Promise<Route>((resolve) => (release = resolve));
    await expect(box).toBeChecked();
    await route.fulfill({ status: 500, json: { error: 'disk is full' } });
    await expect(tickError(page)).toHaveText('The tick could not be saved: disk is full.');
    // Outside a modal dialog everything is inert, so the live region has to be inside it.
    await expect(dialog(page).getByRole('status')).toHaveText('The tick could not be saved: disk is full.');
    await expect(box).not.toBeChecked();
    await expect(box).toBeFocused();
    const after = { box: await top(box), foot: await top(dialog(page).locator('.confirm-actions')) };
    expect(after, `${size.width}x${size.height}`).toEqual(before);
    expect(await overflow(page), `${size.width}x${size.height}`).toEqual({ page: 0, past: [] });
    // The next tick clears the message.
    await box.check();
    await (await held).fulfill({ status: 204 });
    held = new Promise<Route>((resolve) => (release = resolve));
    await expect(tickError(page)).toHaveCount(0);
    await box.uncheck();
    await (await held).fulfill({ status: 204 });
    held = new Promise<Route>((resolve) => (release = resolve));
  }
  expect(bodies.slice(0, 3)).toEqual([
    ['/api/update-notes/gitea/server/steps/a', { done: true }],
    ['/api/update-notes/gitea/server/steps/a', { done: true }],
    ['/api/update-notes/gitea/server/steps/a', { done: false }],
  ]);
});

test('UBO24: the fold says where ticks are kept, and a peer says where to tick', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  await page.route(RECORD_ROUTE, (route) => answer(route));
  await openEntry(page, skipper.baseURL);
  await openButton(page).click();
  const fold = dialog(page).locator('#needs-steps details').last();
  await expect(fold.locator('summary')).toHaveText('What is remembered');
  await expect(fold.locator('li')).toHaveText([
    'Ticks are stored on this skipper, not in your browser. They change nothing else: no deploy waits for them.',
    'When a newer version appears, ticked steps stay ticked and new ones are added.',
    'When the update is live, the list goes away with it.',
  ]);
  await dialog(page).getByRole('button', { name: 'Close' }).click();
  const peers = structuredClone(PEERS);
  peers.peers[0].state.stacks.update_notes.stacks.web.app.steps = 2;
  await page.evaluate((d) => (window as unknown as { __setPeers: (d: unknown) => void }).__setPeers(d), peers);
  await lineOf(page, 'web').click();
  await entry(page, 'web').locator('[data-needs-open]').click();
  await expect(dialog(page).locator('#needs-steps')).toContainText('Tick this on host-b.');
  await dialog(page).getByRole('button', { name: 'Close' }).click();
  await page.evaluate((d) => (window as unknown as { __setPeers: (d: unknown) => void }).__setPeers(d), PEERS);
  await entry(page, 'web').locator('[data-needs-open]').click();
  await expect(dialog(page).locator('#needs-steps p')).toHaveText('Read the notes first.');
});

// heldTicks holds every tick request; next() resolves with them in the order they were made.
async function heldTicks(page: Page): Promise<() => Promise<Route>> {
  const routes: Route[] = [];
  const waiting: ((route: Route) => void)[] = [];
  await page.route('**/api/update-notes/*/*/steps/*', (route) => {
    const take = waiting.shift();
    if (take) take(route);
    else routes.push(route);
  });
  return () => {
    const route = routes.shift();
    return route ? Promise.resolve(route) : new Promise((resolve) => waiting.push(resolve));
  };
}

// Records each tick request as the page makes it, before any network round trip.
const spyTicks = (page: Page) =>
  page.evaluate(() => {
    const w = window as unknown as { __ticks: string[]; fetch: typeof fetch };
    const real = w.fetch.bind(window);
    w.__ticks = [];
    w.fetch = ((url: string, init?: RequestInit) => {
      if (url.includes('/steps/')) w.__ticks.push(init?.body as string);
      return real(url, init);
    }) as typeof fetch;
  });
const sentTicks = (page: Page) => page.evaluate(() => (window as unknown as { __ticks: string[] }).__ticks);

const FAILED = { status: 500, json: { error: 'disk is full' } };
const FAILED_TEXT = 'The tick could not be saved: disk is full.';

async function openSteps(page: Page, baseURL: string): Promise<void> {
  await openEntry(page, baseURL);
  await openButton(page).click();
  await expect(steps(page)).toHaveCount(2);
}

test('UBO25: quick ticks of one box are sent one after another and only the last failure counts', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  await page.route(RECORD_ROUTE, (route) => answer(route));
  const next = await heldTicks(page);
  await openSteps(page, skipper.baseURL);
  await spyTicks(page);
  const box = steps(page).first();
  await box.check();
  await box.uncheck();
  await box.check();
  expect(await sentTicks(page)).toEqual(['{"done":true}']);
  await (await next()).fulfill(FAILED);
  // The second request is only made after the first answer was handled.
  const second = await next();
  expect(second.request().postDataJSON()).toEqual({ done: false });
  await expect(box).toBeChecked();
  await expect(tickError(page)).toHaveCount(0);
  await second.fulfill({ status: 204 });
  await (await next()).fulfill(FAILED);
  await expect(tickError(page)).toHaveText(FAILED_TEXT);
  // Back to what was last saved, not to what the box showed before the last click.
  await expect(box).not.toBeChecked();
});

test('UBO26: a tick that fails after the view was closed is said in a toast', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  await page.route(RECORD_ROUTE, (route) => answer(route));
  const next = await heldTicks(page);
  await openSteps(page, skipper.baseURL);
  await steps(page).first().check();
  const route = await next();
  await dialog(page).getByRole('button', { name: 'Close' }).click();
  await expect(dialog(page)).toBeHidden();
  await route.fulfill(FAILED);
  await expect(page.getByTestId('toast-text')).toHaveText(FAILED_TEXT);
});

test('UBO27: a record read while a tick is on its way keeps the box as set', async ({ page, skipper }) => {
  await stubNotes(page, notes(todo()));
  const later = { ...RECORD, steps: [{ ...RECORD.steps[0], text: 'Back up the data twice' }, RECORD.steps[1]] };
  let calls = 0;
  await page.route(RECORD_ROUTE, (route) => answer(route, ++calls === 1 ? RECORD : later));
  const next = await heldTicks(page);
  await openSteps(page, skipper.baseURL);
  await steps(page).first().check();
  const route = await next();
  await setNotes(page, notes(todo({ done: 1 })));
  await expect(dialog(page).locator('#needs-steps label').first()).toContainText('Back up the data twice');
  await expect(steps(page).first()).toBeChecked();
  await route.fulfill({ status: 204 });
});
