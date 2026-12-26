import { test, expect } from '../fixtures/test';
import { openHostsDrawer } from '../fixtures/hosts-drawer';
import type { Page } from '@playwright/test';

// Maske AO: registry update check (ADR-0054). See docs/dev/e2e-tests.md §4.41.
// Covers the newer tag on the row (UAO1), panel markers + head summary (UAO2), the rebuilt form (UAO3), the unmarked control stack (UAO4),
// minor beside major (UAO5), a failed check, also at phone and tablet widths (UAO6), and the Updates view (UAO7 onwards).

const UPSTREAM_DIGEST = 'sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
const OLD_LOCAL_DIGEST = 'sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb';

test.use({
  startOptions: {
    stacks: ['gitea', 'proxy', 'plain', 'db', 'dark', 'mq'],
    healthPoll: 1,
    initialCompose: {
      gitea: 'services:\n  server:\n    image: {{registry}}/gitea/gitea:1.22.3\n',
      proxy: 'services:\n  traefik:\n    image: {{registry}}/traefik:v3.1\n',
      plain: 'services:\n  app:\n    image: {{registry}}/plain:1.0.0\n',
      db: 'services:\n  postgres:\n    image: {{registry}}/postgres:16.4\n',
      dark: 'services:\n  app:\n    image: {{registry}}/dark:1.0.0\n',
      mq: 'services:\n  broker:\n    image: {{registry}}/mq:3.0\n',
    },
    initialHealth: {
      gitea: [
        {
          Service: 'server',
          Name: 'gitea-server-1',
          Image: '{{registry}}/gitea/gitea:1.22.3',
          State: 'running',
          Health: 'healthy',
        },
      ],
      proxy: [
        {
          Service: 'traefik',
          Name: 'proxy-traefik-1',
          Image: '{{registry}}/traefik:v3.1',
          State: 'running',
          Health: 'healthy',
        },
      ],
      plain: [
        {
          Service: 'app',
          Name: 'plain-app-1',
          Image: '{{registry}}/plain:1.0.0',
          State: 'running',
          Health: 'healthy',
        },
      ],
      db: [
        {
          Service: 'postgres',
          Name: 'db-postgres-1',
          Image: '{{registry}}/postgres:16.4',
          State: 'running',
          Health: 'healthy',
        },
      ],
      dark: [
        {
          Service: 'app',
          Name: 'dark-app-1',
          Image: '{{registry}}/dark:1.0.0',
          State: 'running',
          Health: 'healthy',
        },
      ],
      mq: [
        {
          Service: 'broker',
          Name: 'mq-broker-1',
          Image: '{{registry}}/mq:3.0',
          State: 'running',
          Health: 'healthy',
        },
      ],
    },
    updateCheck: {
      tags: {
        // gitea: a newer same-shape tag exists → `1.22.3 ⇡ 1.22.6`.
        'gitea/gitea': ['1.21.0', '1.22.3', '1.22.6', 'latest'],
        // proxy: nothing newer, so the digest decides → `v3.1 ⇡ rebuilt`.
        traefik: ['v3.0', 'v3.1'],
        // plain: nothing newer and the digest matches → no marker.
        plain: ['1.0.0'],
        // db: a minor and a major; mq: only a major. dark has no entry, so its check fails.
        postgres: ['16.4', '16.6', '17.2'],
        mq: ['3.0', '4.0'],
      },
      digest: UPSTREAM_DIGEST,
      repoDigests: {
        '{{registry}}/traefik:v3.1': [`{{registry}}/traefik@${OLD_LOCAL_DIGEST}`],
        '{{registry}}/plain:1.0.0': [`{{registry}}/plain@${UPSTREAM_DIGEST}`],
        '{{registry}}/mq:3.0': [`{{registry}}/mq@${UPSTREAM_DIGEST}`],
      },
    },
  },
});

const stacksBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const row = (page: Page, stack: string) => page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);
const versionCell = (page: Page, stack: string) => row(page, stack).locator('[data-testid="roster-version"]');
const updateWord = (page: Page, stack: string) => row(page, stack).getByTestId('stack-update');

// overflow reports the page's sideways scroll and the Stacks view's elements that reach past the viewport.
const overflow = (page: Page) =>
  page.evaluate(() => {
    const root = document.documentElement;
    const past = [...document.querySelectorAll('[data-testid="stacks-view"] *')].filter(
      (el) => el.getBoundingClientRect().right > root.clientWidth + 0.5,
    );
    return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
  });

// The check runs after the startup deploys, so the marker arrives by SSE republish; await it per case.
async function openStacks(page: Page, baseURL: string): Promise<void> {
  await page.goto(`${baseURL}/`);
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
}

// UAO1 — a newer same-shape tag reads as its size and version in the Update cell.
test('UAO1: a roster row names a newer tag in its Update cell', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(updateWord(page, 'gitea')).toHaveText('patch 1.22.6');
  await expect(updateWord(page, 'gitea')).toHaveAttribute('title', 'server: patch 1.22.6');
  await expect(versionCell(page, 'gitea').locator('.td-cur')).toHaveText('1.22.3');
  await expect(versionCell(page, 'gitea').locator('.td-upd')).toHaveCount(0);
});

// UAO2 — the containers panel marks the service and its head sums up the updates.
test('UAO2: the containers panel carries per-service markers and the head summary', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(updateWord(page, 'gitea')).toBeVisible();
  await row(page, 'gitea').click();
  const panel = page.locator('[data-testid="health-panel"]');
  await expect(panel).toBeVisible();
  const meta = panel.locator('[data-testid="update-check-meta"]');
  await expect(meta).toHaveText(/⇡ 1 update · checked .+ ago/);
  await expect(
    panel.locator('[data-testid="health-service"]').filter({ hasText: 'server' }).locator('.td-upd'),
  ).toHaveText('⇡1.22.6');
});

// UAO3 — a moved upstream digest reads as rebuilt.
test('UAO3: a republished tag reads as rebuilt', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(updateWord(page, 'proxy')).toHaveText('rebuilt');
  await expect(updateWord(page, 'proxy')).toHaveAttribute('title', 'traefik: rebuilt');
});

// UAO4 — a current stack shows no marker and no summary.
test('UAO4: an up-to-date stack shows no marker and no head summary', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
// Positive signal: gitea is marked, so the check has run and plain's absence means something.
  await expect(updateWord(page, 'gitea')).toBeVisible();
  await expect(versionCell(page, 'plain').locator('.tag-delta')).toBeVisible();
  await expect(updateWord(page, 'plain')).toHaveCount(0);
  await row(page, 'plain').click();
  const panel = page.locator('[data-testid="health-panel"]');
  await expect(panel).toBeVisible();
  await expect(panel.locator('[data-testid="update-check-meta"]')).toHaveCount(0);
});

// UAO5 — the applicable update leads; the major is in the title and the panel.
test('UAO5: a minor update leads and the major version is a second, dimmed fact', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(updateWord(page, 'db')).toHaveText('minor 16.6');
  await expect(updateWord(page, 'db')).toHaveAttribute('title', 'postgres: minor 16.6, major 17.2');
  // A major that is the only update stays on the row.
  await expect(updateWord(page, 'mq')).toHaveText('major 4.0');
  await expect(updateWord(page, 'mq')).toHaveAttribute('data-level', 'major');
  await row(page, 'db').click();
  const line = page.locator('[data-testid="health-panel"] [data-testid="health-service"]');
  await expect(line.locator('.td-upd[data-level="minor"]')).toBeVisible();
  await expect(line.locator('.td-upd[data-level="major"]')).toBeVisible();
  await expect(line.locator('.td-upd[data-level="major"]')).toHaveText('⇡major 17.2');
});

// UAO6 — a registry that does not answer is not "up to date".
test('UAO6: a failed check is named in the panel head', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  // Positive signal: gitea is marked, so the check has run.
  await expect(updateWord(page, 'gitea')).toBeVisible();
  await row(page, 'dark').click();
  await expect(page.locator('[data-testid="update-check-meta"]')).toHaveText('check failed, no result yet');
  for (const size of [
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    await page.setViewportSize(size);
    // The layout class follows a resize by one event: wait for it before measuring.
    await expect(page.getByTestId('roster-list')).toHaveClass(size.width < 1000 ? /two-line/ : /^(?!.*two-line)/);
    expect(await overflow(page), `${size.width}x${size.height}`).toEqual({ page: 0, past: [] });
  }
  // The head's longest text needs an earlier good check, which the stub cannot stage: render it in place.
  await page.setViewportSize({ width: 360, height: 800 });
  await page.evaluate(() => {
    const w = window as unknown as { updateCheckMetaHTML: (...args: unknown[]) => string };
    const good = new Date(Date.now() - 95 * 3_600_000).toISOString();
    document.querySelector('[data-testid="update-check-meta"]')!.outerHTML = w.updateCheckMetaHTML(12, '', Date.now(), { app: good });
  });
  await expect(page.locator('[data-testid="update-check-meta"]')).toContainText('last result from');
  expect(await overflow(page), 'longest head text').toEqual({ page: 0, past: [] });
});

const running = (service: string, image: string) => [
  { Service: service, Name: `${service}-1`, Image: `{{registry}}/${image}`, State: 'running', Health: 'healthy' },
];

const updatesTab = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="updates"]');
const view = (page: Page) => page.getByTestId('updates-view');
const group = (page: Page, key: string) => view(page).locator(`[data-group="${key}"]`);
const entry = (page: Page, key: string, stack: string) => group(page, key).locator(`.up-entry[data-stack="${stack}"]`);
const line = (page: Page, key: string, stack: string) => entry(page, key, stack).getByTestId('update-entry');
const headings = (page: Page, key: string, stack: string) => entry(page, key, stack).locator('.up-body .eyebrow');

// Five entries: gitea, proxy and db (small), db and mq (major); the count is the signal that the check has run.
async function openUpdates(page: Page, baseURL: string, count = '5'): Promise<void> {
  await page.goto(`${baseURL}/`);
  await expect(page.getByTestId('tab-updates')).toHaveText(count);
  await updatesTab(page).click();
  await expect(view(page)).toBeVisible();
}

const expectNoOverflow = async (page: Page) => {
  const found = await page.evaluate(() => {
    const root = document.documentElement;
    const past = [...document.querySelectorAll('#updates-view *, [data-testid="view-toggle"] *')].filter(
      (el) => el.getBoundingClientRect().right > root.clientWidth + 0.5,
    );
    return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
  });
  expect(found).toEqual({ page: 0, past: [] });
};

// UAO8 — a patch update says how to apply it.
test('UAO8: a patch update is under Small updates and says how to apply it', async ({ page, skipper }) => {
  await openUpdates(page, skipper.baseURL);
  await expect(group(page, 'small').locator('h2')).toHaveText('Small updates');
  await line(page, 'small', 'gitea').click();
  await expect(line(page, 'small', 'gitea')).toHaveAttribute('aria-expanded', 'true');
  await expect(headings(page, 'small', 'gitea')).toHaveText([
    'What it needs',
    'How to apply',
    'Before it deploys',
    'If the new version fails',
  ]);
  await expect(entry(page, 'small', 'gitea').locator('.up-body > p').first()).toHaveText(
    'Change the tag of server to 1.22.6 in the stack’s compose file in Git and push. skipper deploys it like any push.',
  );
  await line(page, 'major', 'mq').click();
  await expect(line(page, 'small', 'gitea')).toHaveAttribute('aria-expanded', 'false');
  await expect(line(page, 'major', 'mq')).toBeFocused();
});

// UAO9 — a major update warns.
test('UAO9: a major update is under Major: read first with Good to know', async ({ page, skipper }) => {
  await openUpdates(page, skipper.baseURL);
  await expect(group(page, 'major').locator('h2')).toHaveText('Major: read first');
  await line(page, 'major', 'mq').click();
  await expect(headings(page, 'major', 'mq')).toContainText(['Good to know']);
});

// UAO10 — the tag reaches the clipboard, and a browser without one says the tag.
test('UAO10: Copy new tag copies and says so', async ({ page, skipper }) => {
  await openUpdates(page, skipper.baseURL);
  await line(page, 'small', 'gitea').click();
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
  const copy = entry(page, 'small', 'gitea').getByRole('button', { name: 'Copy new tag' });
  await copy.click();
  await expect(page.getByTestId('toast-text')).toHaveText('Copied: 1.22.6');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('1.22.6');

  await page.evaluate(() => {
    navigator.clipboard.writeText = () => Promise.reject(new Error('refused'));
  });
  await copy.click();
  await expect(page.getByTestId('toast-text')).toHaveText('Could not copy. The tag is 1.22.6.');

  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }));
  await page.locator('#toast-close').click();
  await copy.click();
  await expect(page.getByTestId('toast-text')).toHaveText('Could not copy. The tag is 1.22.6.');
});

// UAO11 — Open stack leads to the stack page.
test("UAO11: Open stack opens that stack's page", async ({ page, skipper }) => {
  await openUpdates(page, skipper.baseURL);
  await line(page, 'small', 'gitea').click();
  await entry(page, 'small', 'gitea').getByRole('button', { name: 'Open stack' }).click();
  await expect(page.getByTestId('stacks-view')).toBeVisible();
  await expect(page.locator('[data-testid="detail-panel"][data-stack="gitea"]')).toBeVisible();
});

// UAO13 — a failed check is not "up to date".
test('UAO13: a failed check is under Not known and raises the notice', async ({ page, skipper }) => {
  await openUpdates(page, skipper.baseURL);
  await expect(group(page, 'unknown').locator('h2')).toHaveText('Not known');
  await expect(entry(page, 'unknown', 'dark')).toContainText('No good check yet');
  await expect(view(page).locator('.notice[data-tone="warn"]')).toHaveText(
    '1 image could not be checked. It is listed as “not known” below, not as up to date.',
  );
});

// UAO14 — the badge is gone; the tab carries the count.
test('UAO14: the header has no update badge', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(page.getByTestId('tab-updates')).toBeVisible();
  await expect(page.getByTestId('update-badge')).toHaveCount(0);
});

// UAO15 — five tabs, and an open entry, fit a narrow phone and the other supported widths.
test('UAO15: five tabs fit at 320 px', async ({ page, skipper }) => {
  await page.setViewportSize({ width: 320, height: 700 });
  await openUpdates(page, skipper.baseURL);
  await line(page, 'small', 'gitea').click();
  const tabs = page.locator('[data-testid="view-toggle"] button');
  await expect(tabs).toHaveCount(5);
  for (const word of await tabs.locator('.vt-lbl').all()) {
    expect(await word.evaluate((el) => el.getBoundingClientRect().width <= el.parentElement!.clientWidth)).toBe(true);
  }
  for (const size of [
    { width: 320, height: 700 },
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    await page.setViewportSize(size);
    await expect(page.locator(size.width < 1000 ? 'body > #view-toggle' : '#tab-slot > #view-toggle')).toHaveCount(1);
    await expectNoOverflow(page);
  }
});

// UAO16 — the stack page leads to the stack's first entry.
test('UAO16: See updates on the stack page opens the first entry of that stack', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  await expect(updateWord(page, 'db')).toBeVisible();
  await row(page, 'db').click();
  const see = page.locator('[data-testid="health-panel"]').getByRole('button', { name: 'See updates' });
  await expect(see).toBeVisible();
  for (const size of [
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    await page.setViewportSize(size);
    await expect(page.getByTestId('roster-list')).toHaveClass(size.width < 1000 ? /two-line/ : /^(?!.*two-line)/);
    expect(await overflow(page), `${size.width}x${size.height}`).toEqual({ page: 0, past: [] });
  }
  await see.click();
  await expect(view(page)).toBeVisible();
  await expect(line(page, 'small', 'db')).toHaveAttribute('aria-expanded', 'true');
  await expect(line(page, 'major', 'db')).toHaveAttribute('aria-expanded', 'false');
});

test.describe('one patch update', () => {
  test.use({
    startOptions: {
      stacks: ['gitea'],
      healthPoll: 1,
      initialCompose: { gitea: 'services:\n  server:\n    image: {{registry}}/gitea/gitea:1.22.3\n' },
      initialHealth: { gitea: running('server', 'gitea/gitea:1.22.3') },
      updateCheck: { tags: { 'gitea/gitea': ['1.22.3', '1.22.6'] }, digest: UPSTREAM_DIGEST },
    },
  });

  // UAO7 — the fifth tab carries the count.
  test('UAO7: Updates is the fifth tab and counts the updates', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.getByTestId('tab-updates')).toHaveText('1');
    await expect(page.locator('[data-testid="view-toggle"] .vt-lbl')).toHaveText([
      'Now',
      'Stacks',
      'Activity',
      'Updates',
      'Log',
    ]);
    await expect(updatesTab(page)).toHaveAccessibleName('Updates, 1 available');
    await updatesTab(page).click();
    await expect(page.getByTestId('view-title')).toHaveText('Updates');
    await expect(updatesTab(page)).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('activity-mode')).toBeHidden();
    await page.reload();
    await expect(view(page)).toBeVisible();
    await expect(page.getByTestId('activity-mode')).toBeHidden();
  });

  // UAO18 — the relative times of an open view advance on their own.
  test('UAO18: the time of the last check advances on an open view', async ({ page, skipper }) => {
    await page.clock.install();
    await openUpdates(page, skipper.baseURL, '1');
    const head = page.getByTestId('updates-head');
    await expect(head).toContainText(/checked (just now|\d+s ago)/);
    await page.clock.fastForward('10:00');
    await expect(head).toContainText('checked 10m ago');
  });

  // UAO24 — a new version under an open entry does not drop the keyboard focus.
  test('UAO24: a focused entry keeps the focus when its version changes', async ({ page, skipper }) => {
    await openUpdates(page, skipper.baseURL, '1');
    await line(page, 'small', 'gitea').focus();
    await page.evaluate(() => {
      const w = window as unknown as {
        App: { state: { updatesSnap: { stacks: Record<string, Record<string, { latest: string; in_major: string }>> } }; updates: { render: () => void } };
      };
      Object.assign(w.App.state.updatesSnap.stacks.gitea.server, { latest: '1.22.7', in_major: '1.22.7' });
      w.App.updates.render();
    });
    await expect(line(page, 'small', 'gitea')).toContainText('1.22.7');
    await expect(line(page, 'small', 'gitea')).toBeFocused();
  });
});

test.describe('nothing to update', () => {
  test.use({
    startOptions: {
      stacks: ['plain'],
      healthPoll: 1,
      initialCompose: { plain: 'services:\n  app:\n    image: {{registry}}/plain:1.0.0\n' },
      initialHealth: { plain: running('app', 'plain:1.0.0') },
      updateCheck: {
        tags: { plain: ['1.0.0'] },
        digest: UPSTREAM_DIGEST,
        repoDigests: { '{{registry}}/plain:1.0.0': [`{{registry}}/plain@${UPSTREAM_DIGEST}`] },
      },
    },
  });

  // UAO12 — a check that ran and found nothing says so.
  test('UAO12: everything up to date shows the empty state', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await updatesTab(page).click();
    await expect(page.getByTestId('updates-head')).toContainText('checked');
    await expect(view(page).locator('.empty-main')).toHaveText('Everything is up to date');
    await expect(page.getByTestId('tab-updates')).toHaveCount(0);
    await expect(updatesTab(page)).toHaveAccessibleName('Updates');
  });
});

// UAO19 — before the first snapshot nothing is known, so nothing reads as up to date.
test('UAO19: before the first snapshot the view is loading', async ({ page, skipper }) => {
  await page.route('**/api/events*', () => {});
  await page.goto(`${skipper.baseURL}/`);
  await updatesTab(page).click();
  await expect(view(page)).toHaveText('Loading the state of your stacks…');
});

// UAO20 — a failing first connection shows the load error alone.
test('UAO20: the load error replaces the loading state', async ({ page, skipper }) => {
  await page.route('**/api/events*', (route) => route.abort());
  await page.goto(`${skipper.baseURL}/`);
  await updatesTab(page).click();
  await expect(page.getByTestId('load-error')).toBeVisible();
  await expect(view(page)).toHaveText('');
});

const PEER_WITH_UPDATE = {
  name: 'host-b',
  snapshot: {
    stacks: {
      roster: [{ name: 'forgejo', disabled: false, last_status: 'success' }],
      disabled: [],
      updates: { stacks: { forgejo: { server: { running: '1.21.0', latest: '1.21.1', in_major: '1.21.1', level: 'patch' } } } },
    },
    health: {
      stacks: {
        forgejo: { status: 'healthy', services: [{ service: 'server', state: 'running', health: 'healthy' }] },
      },
    },
    app_links: { stacks: {} },
  },
};

test.describe('an update on a peer', () => {
  test.use({
    startOptions: { stacks: ['api'], hostName: 'host-a', healthPoll: 1, peers: [PEER_WITH_UPDATE] },
  });
  const peerPanel = (page: Page) => page.locator('.detail-panel[data-host="host-b"][data-stack="forgejo"]');

  // UAO21 — the Hosts filter narrows rows, not what waits for the reader.
  test('UAO21: deselecting a host leaves its updates and the count', async ({ page, skipper }) => {
    await openUpdates(page, skipper.baseURL, '1');
    await openHostsDrawer(page);
    await page.locator('[data-testid="host-row"][data-host="host-b"]').click();
    await expect(page.locator('[data-testid="hosts-btn"] #hosts-count')).toHaveText('1/2');
    await page.keyboard.press('Escape');
    // Away and back re-renders the view under the filter.
    await stacksBtn(page).click();
    await updatesTab(page).click();
    await expect(line(page, 'small', 'forgejo')).toBeVisible();
    await expect(page.getByTestId('tab-updates')).toHaveText('1');
  });

  // UAO22 — Open stack leads to the peer's stack page.
  test("UAO22: Open stack opens a peer stack's page", async ({ page, skipper }) => {
    await openUpdates(page, skipper.baseURL, '1');
    await line(page, 'small', 'forgejo').click();
    await entry(page, 'small', 'forgejo').getByRole('button', { name: 'Open stack' }).click();
    await expect(peerPanel(page)).toBeVisible();
  });

  // UAO23 — See updates on a peer's stack page opens that host's entry.
  test('UAO23: See updates on a peer stack opens its entry', async ({ page, skipper }) => {
    await openUpdates(page, skipper.baseURL, '1');
    await stacksBtn(page).click();
    await page.locator('[data-testid="roster-row"][data-host="host-b"][data-stack="forgejo"]').click();
    await peerPanel(page).getByRole('button', { name: 'See updates' }).click();
    await expect(line(page, 'small', 'forgejo')).toHaveAttribute('aria-expanded', 'true');
  });
});

const LONG_TAG = '1.0.0-alpine3.20-with-a-very-long-variant-suffix-that-never-breaks';

test.describe('a lost host and a long tag', () => {
  test.use({
    startOptions: {
      stacks: ['long'],
      hostName: 'host-a',
      healthPoll: 1,
      initialCompose: { long: `services:\n  app:\n    image: {{registry}}/long:${LONG_TAG}\n` },
      initialHealth: { long: running('app', `long:${LONG_TAG}`) },
      updateCheck: {
        tags: { long: [LONG_TAG, LONG_TAG.replace('1.0.0', '1.0.1')] },
        digest: UPSTREAM_DIGEST,
      },
      peers: [{ name: 'host-b', snapshot: { stacks: { roster: [] } } }],
    },
  });

  // UAO17 — a lost host is named, the open entry stays open, a long tag wraps.
  test('UAO17: an unreachable host is named and the open entry stays open', async ({ page, skipper }) => {
    await page.setViewportSize({ width: 320, height: 700 });
    await openUpdates(page, skipper.baseURL, '1');
    await line(page, 'small', 'long').click();
    await expectNoOverflow(page);
    skipper.dropPeer('host-b');
    await expect(view(page)).toContainText('host-b is not reachable; its updates are not shown.');
    await expect(line(page, 'small', 'long')).toHaveAttribute('aria-expanded', 'true');
  });
});
