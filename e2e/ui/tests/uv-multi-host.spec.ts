import { test, expect } from '../fixtures/test';
import type { Page } from '@playwright/test';

// Maske V: multi-host federated UI (UV1-UV11; docs/dev/multi-host-spec.md, ADR-0048). See docs/dev/e2e-tests.md §4.23.
// The harness stands up a reachable stub peer (host-b) and an unreachable one (host-c, a stub that drops every connection). Host-colour assignment is unit-tested (app-helpers.test.js).

const iso = (minsAgo: number) => new Date(Date.now() - minsAgo * 60_000).toISOString();

// A reachable peer with two deploys + a matching roster.
const hostB = {
  name: 'host-b',
  snapshot: {
    stacks: {
      roster: [
        { name: 'gitea', disabled: false, last_status: 'success', last_at: iso(3), last_commit: 'aaa1111' },
        { name: 'forgejo', disabled: false, last_status: 'failed', last_at: iso(9), last_commit: 'bbb2222' },
      ],
      disabled: [],
    },
    health: { stacks: {} },
    app_links: { stacks: {} },
  },
  audit: [
    { stack: 'gitea', status: 'success', timestamp: iso(3), duration_ms: 1400, changed_files: 1, commit_sha: 'aaa1111', id: 42 },
    { stack: 'forgejo', status: 'failed', timestamp: iso(9), duration_ms: 800, changed_files: 2, commit_sha: 'bbb2222', id: 7 },
  ],
  // Diff the primary's proxy fetches for gitea's deploy (event id 42).
  diffs: {
    '42': {
      diffs: { 'docker-compose.yml': 'diff --git a/docker-compose.yml b/docker-compose.yml\n-  image: gitea:1.21\n+  image: gitea:1.22\n' },
      commits: [{ sha: 'aaa1111', subject: 'bump gitea', author: 'a', date: iso(3) }],
    },
  },
};

test.use({
  startOptions: {
    stacks: ['api', 'web'],
    hostName: 'host-a',
    peers: [hostB, { name: 'host-c', reachable: false }],
  },
});

const hostsBtn = (page: Page) => page.locator('[data-testid="hosts-btn"]');
const drawer = (page: Page) => page.locator('[data-testid="hosts-drawer"]');
const table = (page: Page) => page.locator('[data-testid="deploys-table"]');
const rowsFor = (page: Page, host: string) => page.locator(`[data-testid="deploy-row"][data-host="${host}"]`);
const stacksBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const rosterFor = (page: Page, host: string) => page.locator(`[data-testid="roster-row"][data-host="${host}"]`);

/** openHostsDrawer opens the Hosts drawer and waits for data-settled: earlier a click can land on the row above (UI_SPEC.md, T8). */
async function openHostsDrawer(page: Page) {
  await hostsBtn(page).click();
  await expect(drawer(page)).toHaveClass(/\bopen\b/);
  await expect(drawer(page)).toHaveAttribute('data-settled', 'true');
}

// UV1 — the merged feed interleaves peer deploys, each row tagged with its host's colour dot.
test('UV1: merged deploy feed shows peer rows with host dots', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);

  await expect(hostsBtn(page)).toBeVisible();
  await expect(hostsBtn(page)).toHaveClass(/enabled/);
  await expect(page.locator('[data-testid="hosts-btn"] #hosts-count')).toHaveText('3/3');

  await expect(rowsFor(page, 'host-a')).toHaveCount(2); // api, web startup deploys
  await expect(rowsFor(page, 'host-b')).toHaveCount(2); // gitea, forgejo
  await expect(page.locator('[data-testid="deploy-row"][data-host="host-b"][data-stack="gitea"]')).toBeVisible();

  const gitea = page.locator('[data-testid="deploy-row"][data-host="host-b"][data-stack="gitea"]');
  await expect(gitea.locator('.host-chip[data-size="inline"]')).toBeVisible();

  await expect(rowsFor(page, 'host-a').first().locator('.host-chip[data-size="inline"]')).toBeVisible();

  // Two hosts must render visibly different colours: distinct palette slots and computed dot colours.
  const dotA = rowsFor(page, 'host-a').first().locator('.host-chip[data-size="inline"]');
  const dotB = rowsFor(page, 'host-b').first().locator('.host-chip[data-size="inline"]');
  const slotA = await dotA.getAttribute('data-host-color');
  const slotB = await dotB.getAttribute('data-host-color');
  expect(slotA).not.toBeNull();
  expect(slotB).not.toBeNull();
  expect(slotA).not.toEqual(slotB);
  const colorA = await dotA.evaluate((el) => getComputedStyle(el).backgroundColor);
  const colorB = await dotB.evaluate((el) => getComputedStyle(el).backgroundColor);
  expect(colorA).not.toEqual(colorB);
});

// UV2 — clicking a host dot isolates to that host, again clears; the table wears the active-filter state.
test('UV2: clicking a host dot filters to that host and toggles back', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(rowsFor(page, 'host-b')).toHaveCount(2);

  await rowsFor(page, 'host-b').first().locator('.host-chip[data-size="inline"]').click();
  await expect(table(page)).toHaveClass(/host-filter-active/);
  await expect(rowsFor(page, 'host-a').first()).toBeHidden();
  await expect(rowsFor(page, 'host-b').first()).toBeVisible();
  await expect(page.locator('[data-testid="hosts-btn"] #hosts-count')).toHaveText('1/3');

  await rowsFor(page, 'host-b').first().locator('.host-chip[data-size="inline"]').click();
  await expect(table(page)).not.toHaveClass(/host-filter-active/);
  await expect(rowsFor(page, 'host-a').first()).toBeVisible();
  await expect(page.locator('[data-testid="hosts-btn"] #hosts-count')).toHaveText('3/3');
});

// UV3 — the Hosts drawer multi-select filters the feed; "Select all" restores every host.
test('UV3: the Hosts drawer multi-select filters the feed', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(rowsFor(page, 'host-b')).toHaveCount(2);

  await openHostsDrawer(page);
  await expect(page.locator('[data-testid="host-row"]')).toHaveCount(3);

  await page.locator('[data-testid="host-row"][data-host="host-b"]').click();
  await expect(rowsFor(page, 'host-b').first()).toBeHidden();
  await expect(rowsFor(page, 'host-a').first()).toBeVisible();

  await page.locator('[data-testid="hosts-all-btn"]').click();
  await expect(rowsFor(page, 'host-b').first()).toBeVisible();
});

// UV12 — a deploy event re-renders the drawer between press and release; the click still counts.
test('UV12: a host row click spanning a deploy event still toggles the host', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(rowsFor(page, 'host-b')).toHaveCount(2);
  await openHostsDrawer(page);
  const row = page.locator('[data-testid="host-row"][data-host="host-b"]');
  await row.hover();
  await page.mouse.down();
  // The merged peer rows are rebuilt in the same task as the drawer, so a detached one proves the re-render.
  const before = await rowsFor(page, 'host-b').first().elementHandle();
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect.poll(() => before!.evaluate((n) => n.isConnected)).toBe(false);
  await page.mouse.up();

  await expect(page.locator('#hosts-count')).toHaveText('2/3');
});

// UV4 — an unreachable peer is flagged, not blanked: offline control, stale banner, drawer row reads down.
test('UV4: an unreachable peer shows the offline banner and a down dot', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(hostsBtn(page)).toHaveClass(/enabled/);

  await expect(hostsBtn(page)).toHaveClass(/has-offline/);
  const banner = page.locator('[data-testid="host-stale-banner"]');
  await expect(banner).toBeVisible();
  await expect(banner).toContainText('host-c');

  await hostsBtn(page).click();
  await expect(page.locator('[data-testid="host-row"][data-host="host-c"] .host-dot')).toHaveClass(/down/);
  await expect(page.locator('[data-testid="host-row"][data-host="host-b"] .host-dot')).toHaveClass(/up/);
  // The state is visible text, not only the dot's title; a reachable host has none.
  const hostC = page.locator('[data-testid="host-row"][data-host="host-c"]');
  await expect(hostC.locator('[data-testid="host-reach"]')).toHaveText('unreachable');
  await expect(hostC).toHaveAttribute('aria-label', 'host-c, unreachable');
  await expect(page.locator('[data-testid="host-row"][data-host="host-b"] [data-testid="host-reach"]')).toHaveCount(0);
  // A peer offers an "open its own UI" link; self does not.
  await expect(page.locator('[data-testid="host-row"][data-host="host-b"] [data-testid="host-link"]')).toHaveCount(1);
  await expect(page.locator('[data-testid="host-row"][data-host="host-a"] [data-testid="host-link"]')).toHaveCount(0);
});

// UV5 — the Stacks view merges peer stacks too, host-tagged and read-only.
test('UV5: the merged roster shows peer stacks, read-only', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();

  await expect(rosterFor(page, 'host-a')).toHaveCount(2); // api, web
  await expect(rosterFor(page, 'host-b')).toHaveCount(2); // gitea, forgejo

  const gitea = page.locator('[data-testid="roster-row"][data-host="host-b"][data-stack="gitea"]');
  await expect(gitea).toBeVisible();
  await expect(gitea.locator('.host-chip[data-size="tag"]')).toHaveText('host-b');
  await expect(gitea.locator('[data-testid="status-badge"]')).toHaveText('success');
  // Read-only mirror: no jump / logs affordances on a peer's stack.
  await expect(gitea.locator('[data-testid="jump-btn"]')).toHaveCount(0);
  await expect(gitea.locator('[data-testid="clog-btn"]')).toHaveCount(0);

  // The host filter reaches the roster: deselect host-a in the Hosts drawer.
  await hostsBtn(page).click();
  await page.locator('[data-testid="host-row"][data-host="host-a"]').click();
  await expect(rosterFor(page, 'host-a').first()).toBeHidden();
  await expect(gitea).toBeVisible();
});

// UV6 — a peer row is read-only but never dead-ends: it opens the deploy detail and loads the peer's diff via the primary's proxy.
test('UV6: clicking a peer row opens a read-only detail with the peer diff inline', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  const peerRow = page.locator('[data-testid="deploy-row"][data-host="host-b"][data-stack="gitea"]');
  await expect(peerRow).toBeVisible();
  const detail = page.locator('[data-testid="detail-panel"][data-kind="deploy"][data-host="host-b"]');
  await expect(detail).toHaveCount(0);

  await peerRow.click();
  await expect(detail).toHaveCount(1);
  const facts = detail.locator('[data-testid="detail-facts"]');
  await expect(facts).toContainText('aaa1111'); // the peer record's commit
  await expect(facts).toContainText('1 file');

  // The peer's diff is fetched through the primary's proxy into the Changes tab.
  await expect(detail.locator('[data-testid="diff-panel"]')).toBeVisible();
  await expect(detail.locator('[data-testid="diff-panel"]')).toContainText('gitea:1.22');

  await peerRow.click();
  await expect(detail).toHaveCount(0);
});

// UV7 — the Hosts filter persists per browser and restores after the peers snapshot re-arrives, reconciled against the current host set.
test('UV7: the host filter persists across a reload', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(rowsFor(page, 'host-b')).toHaveCount(2);

  // Isolate via the chip (UV2 shortcut): a drawer row click toggles that host out instead of isolating.
  await rowsFor(page, 'host-b').first().locator('.host-chip[data-size="inline"]').click();
  await expect(rowsFor(page, 'host-a').first()).toBeHidden();
  expect(await page.evaluate(() => localStorage.getItem('hostFilter'))).toBe('host-b');

  await page.reload();
  await expect(rowsFor(page, 'host-b')).toHaveCount(2);
  await expect(rowsFor(page, 'host-a').first()).toBeHidden();
  await expect(page.locator('[data-testid="hosts-btn"] #hosts-count')).toHaveText('1/3');

  await openHostsDrawer(page);
  await page.locator('[data-testid="hosts-all-btn"]').click();
  await expect(rowsFor(page, 'host-a').first()).toBeVisible();
  expect(await page.evaluate(() => localStorage.getItem('hostFilter'))).toBeNull();

  await page.reload();
  await expect(rowsFor(page, 'host-b')).toHaveCount(2);
  await expect(rowsFor(page, 'host-a').first()).toBeVisible();
  await expect(page.locator('[data-testid="hosts-btn"] #hosts-count')).toHaveText('3/3');
});

// UV8 — the Stacks chips count only the hosts the drawer selects.
test('UV8: a Hosts drawer choice updates the Stacks chips and count line', async ({ page, skipper }) => {
  const chip = (id: string) => page.locator(`[data-testid="roster-chips"] [data-chip="${id}"]`);
  const line = page.locator('[data-testid="roster-filter-count"]');
  const hostRow = page.locator('[data-testid="host-row"][data-host="host-b"]');
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(chip('all')).toHaveAttribute('aria-label', 'All, 4 stacks');
  await chip('need').click();
  await expect(line).toHaveText('Showing 1 of 4 stacks');

  await openHostsDrawer(page);
  await hostRow.click();
  await expect(rosterFor(page, 'host-b').first()).toBeHidden();
  await expect(chip('all')).toHaveAttribute('aria-label', 'All, 2 stacks');
  await expect(chip('need')).toHaveAttribute('aria-label', 'Needs you, 0 stacks');
  await expect(line).toHaveText('Showing 0 of 2 stacks');
  await expect(page.locator('[data-testid="roster-filter-empty"] .empty-main')).toHaveText('No stack matches.');

  await page.locator('[data-testid="hosts-all-btn"]').click();
  await expect(chip('need')).toHaveAttribute('aria-label', 'Needs you, 1 stack');
  await expect(line).toHaveText('Showing 1 of 4 stacks');
});

test.describe('a peer that drops after its first answer', () => {
  const withUpdate = {
    ...hostB,
    snapshot: {
      ...hostB.snapshot,
      stacks: { ...hostB.snapshot.stacks, updates: { stacks: { gitea: { gitea: { running: '1.21', latest: '1.22', level: 'minor' } } } } },
    },
  };
  const up = (name: string) => [{ Service: name, State: 'running', Health: 'healthy' }];
  test.use({
    startOptions: {
      stacks: ['api', 'web'],
      hostName: 'host-a',
      healthPoll: 1,
      initialHealth: { api: up('api'), web: up('web') },
      peers: [withUpdate],
    },
  });
  const chip = (page: Page, id: string) => page.locator(`[data-testid="roster-chips"] [data-chip="${id}"]`);
  const gitea = (page: Page) => page.locator('[data-testid="roster-row"][data-host="host-b"][data-stack="gitea"]');

  // UV9 — a lost host's last-known rows raise no alarm: they count under All only.
  test('UV9: a lost host leaves the state chips and the update badge', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await expect(chip(page, 'need')).toHaveAttribute('aria-label', 'Needs you, 1 stack');
    await expect(chip(page, 'ok')).toHaveAttribute('aria-label', 'Healthy, 3 stacks');
    await expect(chip(page, 'update')).toHaveAttribute('aria-label', 'Has update, 1 stack');
    await expect(page.locator('[data-testid="update-badge-count"]')).toHaveText('1');

    skipper.dropPeer('host-b');
    await expect(gitea(page)).toHaveClass(/\bpeer-stale\b/);
    await expect(chip(page, 'all')).toHaveAttribute('aria-label', 'All, 4 stacks');
    await expect(chip(page, 'need')).toHaveCount(0);
    await expect(chip(page, 'ok')).toHaveAttribute('aria-label', 'Healthy, 2 stacks');
    await expect(chip(page, 'update')).toHaveCount(0);
    await expect(page.locator('[data-testid="update-badge"]')).toBeHidden();
  });

  // UV11 — every peers snapshot re-tags the own rows: a host tag, never the clickable monogram.
  test('UV11: an own Stacks row keeps one host tag and no host button across peers snapshots', async ({ page, skipper }) => {
    const own = page.locator('[data-testid="roster-row"][data-host="host-a"][data-stack="api"]');
    const expectOneTag = async () => {
      await expect(own.locator('.host-chip')).toHaveCount(1);
      await expect(own.locator('.host-chip[data-size="tag"]')).toHaveText('host-a');
      await expect(own.locator('.host-chip[role="button"]')).toHaveCount(0);
    };
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await expect(gitea(page)).toBeVisible(); // the first peers snapshot is applied
    await expectOneTag();

    skipper.dropPeer('host-b');
    await expect(gitea(page)).toHaveClass(/\bpeer-stale\b/); // a later one is applied
    await expectOneTag();
  });

  // UV10 — a peers snapshot rebuilds the peer rows under the keyboard user.
  test('UV10: keyboard focus stays on a peer row when the peers snapshot rebuilds it', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    const toggle = gitea(page).locator('.row-toggle');
    await toggle.focus();
    await expect(toggle).toBeFocused();

    skipper.dropPeer('host-b');
    await expect(gitea(page)).toHaveClass(/\bpeer-stale\b/);
    await expect(toggle).toBeFocused();
  });
});
