import { test, expect } from '../fixtures/test';
import type { Locator, Page } from '@playwright/test';

// Maske X: peer health parity (UX2-UX14; docs/dev/multi-host-spec.md, ADR-0048). See docs/dev/e2e-tests.md §4.25.
// The primary fans in a peer's health/healthwatch/app_links; the stub peer (host-b) serves them and local health runs on healthPoll for parity. The log button's streaming is Maske UY.

const iso = (minsAgo: number) => new Date(Date.now() - minsAgo * 60_000).toISOString();

// A reachable peer with the full parity set: roster, health (gitea healthy, postgres unhealthy), healthwatch for postgres, app link for gitea, audit records.
const hostB = {
  name: 'host-b',
  snapshot: {
    stacks: {
      roster: [
        { name: 'gitea', disabled: false, last_status: 'success', last_at: iso(3), last_commit: 'aaa1111' },
        { name: 'postgres', disabled: false, last_status: 'failed', last_at: iso(9), last_commit: 'bbb2222' },
      ],
      disabled: [],
    },
    health: {
      stacks: {
        gitea: { status: 'healthy', services: [{ name: 'gitea', state: 'running', status: 'healthy' }] },
        postgres: { status: 'unhealthy', services: [{ name: 'db', state: 'restarting', status: 'unhealthy' }] },
      },
    },
    healthwatch: {
      stacks: {
        postgres: {
          db: [
            { status: 'unhealthy', since: iso(4) },
            { status: 'healthy', since: iso(30) },
          ],
        },
      },
    },
    app_links: { stacks: { gitea: ['gitea.host-b.lan'] } },
  },
  audit: [
    { stack: 'gitea', status: 'success', timestamp: iso(3), duration_ms: 1400, changed_files: 1, commit_sha: 'aaa1111', id: 42 },
    { stack: 'postgres', status: 'failed', timestamp: iso(9), duration_ms: 800, changed_files: 2, commit_sha: 'bbb2222', id: 7 },
  ],
};

test.use({
  startOptions: {
    stacks: ['api', 'web'],
    hostName: 'host-a',
    healthPoll: 1, // local health poller, so local rows show pills too (parity)
    peers: [hostB],
  },
});

const deployRow = (page: Page, host: string, stack: string) =>
  page.locator(`[data-testid="deploy-row"][data-host="${host}"][data-stack="${stack}"]`);
const rosterRow = (page: Page, host: string, stack: string) =>
  page.locator(`[data-testid="roster-row"][data-host="${host}"][data-stack="${stack}"]`);
const stacksBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');

// Records every row that ever flashed, so an assertion does not race the highlight's removal.
const recordFlashes = (page: Page) =>
  page.addInitScript(() => {
    const seen: string[] = [];
    (window as unknown as { flashed: string[] }).flashed = seen;
    new MutationObserver((changes) => {
      for (const { target } of changes) {
        const el = target as HTMLElement;
        if (el.classList.contains('jump-target')) seen.push(`${el.dataset.testid}/${el.dataset.host}/${el.dataset.stack}`);
      }
    }).observe(document, { subtree: true, attributes: true, attributeFilter: ['class'] });
  });
const expectFlash = (page: Page, row: string) =>
  expect.poll(() => page.evaluate(() => (window as unknown as { flashed: string[] }).flashed)).toContain(row);

// UX2 — the merged roster shows the peer's live health pill inline; its app-link rides the detail head.
test('UX2: peer roster rows show an inline health pill; the panel carries the app-link', async ({ page, skipper }) => {
  skipper.setStackHealth('api', [{ Service: 'app', State: 'running', Health: 'healthy' }]);
  skipper.setStackHealth('web', [{ Service: 'app', State: 'running', Health: 'healthy' }]);
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();

  const gitea = rosterRow(page, 'host-b', 'gitea');
  await expect(gitea.locator('[data-testid="health-pill"]')).toHaveAttribute('data-health', 'healthy');
  await expect(gitea.locator('[data-testid="app-link-btn"]')).toHaveCount(0);
  await gitea.click();
  const panel = page.locator('[data-testid="detail-panel"].peer-panel[data-host="host-b"][data-stack="gitea"]');
  await expect(panel.locator('[data-testid="app-link-btn"]')).toBeVisible();
  await expect(rosterRow(page, 'host-b', 'postgres').locator('[data-testid="health-pill"]')).toHaveAttribute('data-health', 'unhealthy');

  await expect(rosterRow(page, 'host-a', 'api').locator('[data-testid="health-pill"]')).toHaveAttribute('data-health', 'healthy');
});

// UX3 — a peer deploy's Show in Stacks opens that host's detail, whose containers tab lists the fanned-in services.
test('UX3: a peer deploy detail shows its containers in Stacks', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  const gitea = deployRow(page, 'host-b', 'gitea');
  await expect(gitea).toBeVisible();

  await gitea.click();
  const deployDetail = page.locator('[data-testid="detail-panel"][data-kind="deploy"][data-host="host-b"]');
  await expect(deployDetail).toHaveCount(1);
  await deployDetail.locator('[data-testid="jump-btn"]').click();

  const detail = page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"][data-host="host-b"]');
  await expect(detail).toHaveCount(1);
  const health = detail.locator('[data-testid="health-panel"]');
  await expect(health).toBeVisible();
  await expect(health.locator('[data-testid="health-service"]')).toHaveCount(1);
  await expect(health).toContainText('gitea');
  // The peer's per-service log button is proxied; its behaviour is Maske UY.
  await expect(health.locator('[data-testid="clog-btn"]')).toHaveCount(1);
});

// UX4 — the peer's healthwatch timeline fans in, shown via Show in Stacks, host-scoped, never a blank local health panel.
test('UX4: peer containers show the healthwatch timeline', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  const postgres = deployRow(page, 'host-b', 'postgres');
  await expect(postgres).toBeVisible();

  await postgres.click();
  const deployDetail = page.locator('[data-testid="detail-panel"][data-kind="deploy"][data-host="host-b"]');
  await deployDetail.locator('[data-testid="jump-btn"]').click();
  const detail = page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"][data-host="host-b"]');
  await expect(detail).toHaveAttribute('data-stack', 'postgres');
  // A failed stack's detail opens on its history; the containers are one tab away.
  await detail.locator('[data-testid="detail-tab"][data-tab="containers"]').click();
  const health = detail.locator('[data-testid="health-panel"]');
  await expect(health).toBeVisible();

  await expect(health.locator('[data-testid="health-history"]')).toBeVisible();
  await expect(health.locator('[data-testid="health-phase"]').first()).toBeVisible();
});

// UX5 — a peer's unhealthy stack raises the header alarm and the band, named with its host; the popover item jumps to that host's row.
test('UX5: the beacon and the band list a peer stack with its host', async ({ page, skipper }) => {
  skipper.setStackHealth('api', [{ Service: 'app', State: 'running', Health: 'healthy' }]);
  skipper.setStackHealth('web', [{ Service: 'app', State: 'running', Health: 'healthy' }]);
  await recordFlashes(page);
  await page.goto(`${skipper.baseURL}/`);

  const beacon = page.locator('[data-testid="health-beacon"]');
  await expect(beacon).toHaveAttribute('aria-label', 'Attention 1: 1 stack unhealthy');
  const bandRow = page.locator('[data-testid="attention-row"]');
  await expect(bandRow).toHaveCount(1);
  await expect(bandRow).toHaveAttribute('data-host', 'host-b');
  await expect(bandRow.locator('.host-chip')).toHaveText('host-b');

  await beacon.click();
  await page.locator('[data-testid="health-beacon-item"][data-host="host-b"]').click();
  await expectFlash(page, 'deploy-row/host-b/postgres');

  // Neither the band nor the open popover may make the page scroll sideways, so there is no allowlist.
  await page.keyboard.press('Escape');
  for (const viewport of [{ width: 360, height: 800 }, { width: 390, height: 844 }, { width: 1194, height: 834 }]) {
    await page.setViewportSize(viewport);
    await beacon.click();
    await expect(page.locator('[data-testid="health-beacon-pop"]')).toBeVisible();
    const overflow = await page.evaluate(() => {
      const root = document.documentElement;
      const past = Array.from(
        document.querySelectorAll('[data-testid="attention-band"] *, [data-testid="health-beacon-pop"] *'),
      ).filter((el) => {
        const box = el.getBoundingClientRect();
        return box.right > root.clientWidth + 0.5 || box.left < -0.5;
      });
      return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
    });
    expect(overflow, `${viewport.width}x${viewport.height}`).toEqual({ page: 0, past: [] });
    await page.keyboard.press('Escape');
  }
});

// UX6 — each peer's rows are ranked like the local ones, after the local set.
test('UX6: an unhealthy peer stack leads its host group', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await page.getByLabel('Group by').selectOption('host');
  await expect(rosterRow(page, 'host-b', 'postgres')).toBeVisible();
  const order = await page
    .locator('[data-testid="roster-row"]')
    .evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.host + '/' + (e as HTMLElement).dataset.stack));
  expect(order).toEqual(['host-a/api', 'host-a/web', 'host-b/postgres', 'host-b/gitea']);

  // Nothing in the Stacks view may scroll sideways, so there is no allowlist.
  for (const viewport of [{ width: 360, height: 800 }, { width: 390, height: 844 }, { width: 1194, height: 834 }]) {
    await page.setViewportSize(viewport);
    const overflow = await page.evaluate(() => {
      const root = document.documentElement;
      const past = Array.from(document.querySelectorAll('[data-testid="stacks-view"] *')).filter(
        (el) => el.getBoundingClientRect().right > root.clientWidth + 0.5,
      );
      return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
    });
    expect(overflow, `${viewport.width}x${viewport.height}`).toEqual({ page: 0, past: [] });
  }
});

// UX7 — a peers refresh under an open peer panel keeps the order; the store is driven directly, so no poll is awaited.
test('UX7: an open peer panel keeps the peer rows where they are', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await page.getByLabel('Group by').selectOption('host');
  await rosterRow(page, 'host-b', 'gitea').click();
  await expect(page.locator('[data-testid="detail-panel"][data-stack="gitea"]')).toBeVisible();
  const order = await page.evaluate(() => {
    type Peer = {
      name: string;
      state: { stacks: { roster: { name: string; disabled: boolean }[] }; health: { stacks: Record<string, { status: string; services?: { status: string }[] }> } };
    };
    const { App } = window as unknown as {
      App: { state: { peersSnap: { peers: Peer[] } }; roster: { refreshPeerRosterRows(): void } };
    };
    const peer = App.state.peersSnap.peers.find((p) => p.name === 'host-b')!;
    peer.state.health.stacks.postgres.status = 'healthy';
    peer.state.health.stacks.gitea.status = 'unhealthy';
    // New, unhealthy and first in the snapshot: only the kept order can put it last.
    peer.state.stacks.roster.unshift({ name: 'redis', disabled: false });
    peer.state.health.stacks.redis = { status: 'unhealthy', services: [{ status: 'unhealthy' }] };
    App.roster.refreshPeerRosterRows();
    return Array.from(document.querySelectorAll<HTMLElement>('.roster-row.peer-row'), (e) => {
      const pill = e.querySelector<HTMLElement>('[data-testid="health-pill"]');
      return e.dataset.stack + ':' + pill?.dataset.health;
    });
  });
  expect(order).toEqual(['postgres:healthy', 'gitea:unhealthy', 'redis:unhealthy']);
});

// The own host carries the peer's stack names, so only the host tells the two rows apart.
test.describe('own stacks sharing the peer names', () => {
  test.use({
    startOptions: { stacks: ['gitea', 'postgres'], hostName: 'host-a', healthPoll: 1, peers: [hostB] },
  });

  const onlyHost = (page: Page, host: string, stack: string) =>
    deployRow(page, host, stack).locator('.host-chip[data-size="inline"]').click();

  // UX8 — the host filter does not silence the alarm; a band jump lands on its host's row and lifts a filter that hides it.
  test('UX8: a band jump lands on the row of its host, lifting a filter that hides it', async ({ page, skipper }) => {
    skipper.setStackHealth('gitea', [{ Service: 'app', State: 'running', Health: 'healthy' }]);
    skipper.setStackHealth('postgres', [{ Service: 'app', State: 'running', Health: 'unhealthy' }]);
    await recordFlashes(page);
    await page.goto(`${skipper.baseURL}/`);
    const bandRow = (host: string) => page.locator(`[data-testid="attention-row"][data-host="${host}"]`);
    await expect(page.locator('[data-testid="attention-row"]')).toHaveCount(2);

    await onlyHost(page, 'host-a', 'postgres');
    await expect(deployRow(page, 'host-b', 'postgres')).toBeHidden();
    await expect(page.locator('[data-testid="attention-row"]')).toHaveCount(2);
    await bandRow('host-b').click();
    await expectFlash(page, 'deploy-row/host-b/postgres');
    await expect(deployRow(page, 'host-b', 'postgres')).toBeVisible();
    await expect(deployRow(page, 'host-a', 'postgres')).toBeVisible();

    await onlyHost(page, 'host-b', 'postgres');
    await expect(deployRow(page, 'host-a', 'postgres')).toBeHidden();
    await bandRow('').click();
    await expectFlash(page, 'deploy-row/host-a/postgres');
    await expect(deployRow(page, 'host-a', 'postgres')).toBeVisible();
  });

  // UX9 — Show in Stacks on a peer's deploy detail stays on that host and leave a filter showing it alone.
  test('UX9: a peer detail jumps to Stacks without touching the host filter', async ({ page, skipper }) => {
    await recordFlashes(page);
    await page.goto(`${skipper.baseURL}/`);
    await expect(deployRow(page, 'host-a', 'gitea')).toBeVisible();
    await onlyHost(page, 'host-b', 'gitea');
    await expect(deployRow(page, 'host-a', 'gitea')).toBeHidden();

    await deployRow(page, 'host-b', 'gitea').click();
    await page.locator('[data-testid="detail-panel"][data-kind="deploy"] [data-testid="jump-btn"]').click();
    await expectFlash(page, 'roster-row/host-b/gitea');
    await expect(rosterRow(page, 'host-a', 'gitea')).toBeHidden();
  });
});

// UX10 — a peers refresh replaces the peer rows; jump and refresh run in one task, so no timing is involved.
test('UX10: a peers refresh keeps the flash on the rebuilt peer row', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(deployRow(page, 'host-b', 'gitea')).toBeVisible();
  const kept = await page.evaluate(() => {
    const { App } = window as unknown as {
      App: {
        chrome: { jumpToStack(view: string, stack: string, host: string): void };
        hosts: { applyPeers(): void };
      };
    };
    return ['deploys', 'stacks'].map((view) => {
      const row = () => document.querySelector(`.peer-row[data-stack="gitea"]${view === 'stacks' ? '.roster-row' : '.event-row'}`)!;
      App.chrome.jumpToStack(view, 'gitea', 'host-b');
      const before = row();
      App.hosts.applyPeers();
      return { rebuilt: row() !== before, flashing: row().classList.contains('jump-target') };
    });
  });
  expect(kept).toEqual([
    { rebuilt: true, flashing: true },
    { rebuilt: true, flashing: true },
  ]);
});

// UX11 — a poll that changes nothing leaves the peer rows in place, so a click spanning it lands; the poll is delivered by hand between press and release.
test('UX11: a peers poll between mouse down and up does not lose the click', async ({ page, skipper }) => {
  await page.addInitScript(() => {
    const w = window as unknown as { stream: EventSource; lastPeers: string };
    window.EventSource = class extends EventSource {
      constructor(url: string | URL, init?: EventSourceInit) {
        super(url, init);
        w.stream = this;
        this.addEventListener('peers', (e) => (w.lastPeers = (e as MessageEvent<string>).data));
      }
    };
  });
  // The next poll: a newer last_seen, and optionally a changed health status of gitea.
  const deliverPoll = (health?: string) =>
    page.evaluate((health) => {
      const w = window as unknown as { stream: EventSource; lastPeers: string };
      const snap = JSON.parse(w.lastPeers);
      snap.peers[0].last_seen = new Date(Date.now() + 1000).toISOString();
      if (health) snap.peers[0].state.health.stacks.gitea.status = health;
      w.stream.dispatchEvent(new MessageEvent('peers', { data: JSON.stringify(snap) }));
    }, health);
  const clickAcrossPoll = async (target: Locator) => {
    await target.hover();
    await page.mouse.down();
    await deliverPoll();
    await page.mouse.up();
  };
  await page.goto(`${skipper.baseURL}/`);
  await expect(deployRow(page, 'host-b', 'gitea')).toBeVisible();
  // Closed, the stream sends no poll of its own; dispatching on it still reaches the page's listeners.
  await page.evaluate(() => (window as unknown as { stream: EventSource }).stream.close());

  await clickAcrossPoll(deployRow(page, 'host-b', 'gitea'));
  const deployDetail = page.locator('[data-testid="detail-panel"][data-kind="deploy"][data-host="host-b"]');
  await expect(deployDetail).toHaveCount(1);
  await clickAcrossPoll(deployDetail.locator('[data-testid="jump-btn"]'));
  await expect(page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"][data-host="host-b"]')).toHaveCount(1);

  await clickAcrossPoll(rosterRow(page, 'host-b', 'postgres'));
  await expect(page.locator('[data-testid="detail-panel"][data-host="host-b"][data-stack="postgres"].peer-panel')).toHaveCount(1);

  // A poll that does change something still reaches the rows.
  await deliverPoll('unhealthy');
  await expect(rosterRow(page, 'host-b', 'gitea').locator('[data-testid="health-pill"]')).toHaveAttribute('data-health', 'unhealthy');
});

// UX12 — unchanged polls rebuild nothing, so the clock tick advances a peer's ages; the clock is paused and jumped by hand.
test.describe('peer ages', () => {
  const HOUR = 3_600_000;
  const base = Date.now();
  const at = (msAgo: number) => new Date(base - msAgo).toISOString();
  // Seven days old between the two clock readings, so the incident ages out on the second one.
  const incident = { status: 'rolled_back', at: at(7 * 24 * HOUR - 1.5 * HOUR) };
  test.use({
    startOptions: {
      stacks: ['api'],
      hostName: 'host-a',
      healthPoll: 1,
      peers: [
        {
          name: 'host-b',
          snapshot: {
            stacks: {
              roster: [{ name: 'gitea', disabled: false, last_status: 'success', last_at: at(0), last_commit: 'aaa1111', last_incident: incident }],
              disabled: [],
            },
            health: { stacks: { gitea: { status: 'healthy', services: [{ name: 'web', state: 'running', status: 'healthy' }] } } },
            healthwatch: { stacks: { gitea: { web: [{ status: 'healthy', since: at(0) }] } } },
          },
          audit: [{ stack: 'gitea', status: 'success', timestamp: at(0), duration_ms: 1400, changed_files: 1, commit_sha: 'aaa1111', id: 42 }],
        },
      ],
    },
  });

  test('UX12: peer ages advance without a peer change, in place', async ({ page, skipper }) => {
    await page.clock.install();
    await page.goto(`${skipper.baseURL}/`);
    await deployRow(page, 'host-b', 'gitea').click();
    const deployDetail = page.locator('[data-testid="detail-panel"][data-kind="deploy"][data-host="host-b"]');
    await deployDetail.locator('[data-testid="jump-btn"]').click();
    const row = rosterRow(page, 'host-b', 'gitea');
    const panel = page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"][data-host="host-b"]');
    await expect(panel.locator('[data-testid="health-panel"]')).toBeVisible();

    await page.clock.pauseAt(base + HOUR);
    await page.clock.fastForward('00:30');
    const when = row.locator('.roster-when');
    const facts = panel.locator('[data-testid="detail-facts"]');
    const phase = panel.locator('.hp-for').first();
    await expect(when).toHaveText('1h ago');
    await expect(row.getByTestId('stack-sentence')).toHaveCount(1);
    await expect(facts).toContainText('1h ago');
    await expect(facts.getByTestId('last-incident')).toBeVisible();
    await expect(phase).toContainText('1h');
    for (const el of [row, panel, deployDetail]) {
      await el.evaluate((node: HTMLElement) => (node.dataset.e2eSame = '1'));
    }

    await page.clock.fastForward('01:00:00');
    await expect(when).toHaveText('2h ago');
    await expect(row.getByTestId('stack-sentence')).toHaveCount(0);
    await expect(facts).toContainText('2h ago');
    await expect(phase).toContainText('2h');
    await expect(deployDetail.locator('.dp-meta')).toContainText('2h ago');
    await panel.locator('[data-testid="detail-tab"][data-tab="history"]').click();
    await expect(panel.locator('.ar-time').first()).toHaveText('2h ago');
    await page.clock.fastForward('01:00:00');
    await expect(panel.locator('.ar-time').first()).toHaveText('3h ago');
    for (const el of [row, panel, deployDetail]) {
      await expect(el).toHaveAttribute('data-e2e-same', '1');
    }
  });
});

// UX13 — the tick leaves an expanded history as the reader left it.
test.describe('expanded peer histories', () => {
  const base = Date.now();
  const at = (minsAgo: number) => new Date(base - minsAgo * 60_000).toISOString();
  const deploy = (id: number) => ({ stack: 'gitea', status: 'success', timestamp: at(id), duration_ms: 1400, changed_files: 1, commit_sha: 'aaa1111', id });
  // Two starts fold into one item, so the timeline offers its raw list.
  const phases = [10, 10.1, 20, 20.1].map((mins, i) => ({ status: i % 2 ? 'starting' : 'healthy', since: at(mins) }));
  test.use({
    startOptions: {
      stacks: ['api'],
      hostName: 'host-a',
      healthPoll: 1,
      peers: [
        {
          name: 'host-b',
          snapshot: {
            stacks: { roster: [{ name: 'gitea', disabled: false, last_status: 'success', last_at: at(1), last_commit: 'aaa1111' }], disabled: [] },
            health: { stacks: { gitea: { status: 'healthy', services: [{ name: 'web', state: 'running', status: 'healthy' }] } } },
            healthwatch: { stacks: { gitea: { web: phases } } },
          },
          audit: [deploy(1), deploy(2), deploy(3), deploy(4)],
        },
      ],
    },
  });

  test('UX13: an expanded history keeps its label and list across a clock tick', async ({ page, skipper }) => {
    await page.clock.install();
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await rosterRow(page, 'host-b', 'gitea').click();
    const panel = page.locator('[data-testid="stacks-view"] [data-testid="detail-panel"][data-host="host-b"]');
    await page.clock.pauseAt(base + 3_600_000);

    const expandedSurvivesTick = async (toggleId: string, label: string, age: string, raw: string) => {
      const toggle = panel.getByTestId(toggleId);
      await toggle.click();
      await expect(toggle).toHaveText(label);
      const before = await panel.locator(age).first().textContent();
      await page.clock.fastForward('01:00:00');
      // The aged text proves the tick patched the panel.
      await expect(panel.locator(age).first()).not.toHaveText(before!);
      await expect(toggle).toHaveText(label);
      await expect(toggle).toHaveAttribute('aria-expanded', 'true');
      await expect(panel.locator(raw)).toBeVisible();
    };

    const current = panel.getByTestId('health-strip').locator('span').last();
    const width = await current.getAttribute('style');
    await expandedSurvivesTick('health-fold-toggle', 'fold routine cycles', '.hp-for', '.hp-raw');
    await expect(current).not.toHaveAttribute('style', width!);
    await panel.locator('[data-testid="detail-tab"][data-tab="history"]').click();
    await expandedSurvivesTick('audit-fold-toggle', 'fold routine outcomes', '.ar-time', '.ap-raw');
  });
});

// UX14 — a lost peer's group heading ages on the tick; the lost snapshot is delivered by hand.
test('UX14: a lost peer group heading keeps ageing', async ({ page, skipper }) => {
  await page.addInitScript(() => {
    const w = window as unknown as { stream: EventSource; lastPeers: string };
    window.EventSource = class extends EventSource {
      constructor(url: string | URL, init?: EventSourceInit) {
        super(url, init);
        w.stream = this;
        this.addEventListener('peers', (e) => (w.lastPeers = (e as MessageEvent<string>).data));
      }
    };
  });
  await page.clock.install();
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await page.getByTestId('roster-group').selectOption('host');
  await expect(rosterRow(page, 'host-b', 'gitea')).toBeVisible();
  await page.evaluate(() => {
    const w = window as unknown as { stream: EventSource; lastPeers: string };
    w.stream.close();
    const snap = JSON.parse(w.lastPeers);
    snap.peers[0].reachable = false;
    snap.peers[0].last_seen = new Date().toISOString();
    w.stream.dispatchEvent(new MessageEvent('peers', { data: JSON.stringify(snap) }));
  });
  const head = page.locator('[data-testid="roster-group-head"][data-group="host-b"]');
  const note = head.locator('.roster-group-note');
  await expect(note).toContainText('last known');
  await head.evaluate((node: HTMLElement) => (node.dataset.e2eSame = '1'));
  await page.clock.fastForward('01:00:00');
  await expect(note).toHaveText('not reachable, last known 1h ago');
  await expect(head).toHaveAttribute('data-e2e-same', '1');
});
