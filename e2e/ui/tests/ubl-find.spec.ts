import { test, expect } from '../fixtures/test';
import { openHostsDrawer } from '../fixtures/hosts-drawer';
import type { Page } from '@playwright/test';
import type { PeerSpec, Skipper } from '../fixtures/harness';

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
      await input(page).fill(skipper.originHead());
      await page.getByTestId('find-ask').click();
      await expect(page.getByTestId('commit-answer')).toContainText(LONG_NAME);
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

test('UBL12: a click on the backdrop closes it and returns focus', async ({ page, skipper }) => {
  await open(page, skipper);
  await page.mouse.click(5, 5); // outside the 560 px dialog
  await expect(dialog(page)).toBeHidden();
  await expect(findBtn(page)).toBeFocused();
});

test('UBL13: Enter in the field opens the first result', async ({ page, skipper }) => {
  await open(page, skipper);
  await input(page).fill('b'); // db and web: db is first
  await expect(stackHits(page)).toHaveCount(2);
  await expect(input(page)).toBeFocused();
  await page.keyboard.press('Enter');

  await expect(dialog(page)).toBeHidden();
  await expect(page.locator('[data-testid="detail-panel"][data-stack="db"]')).toBeVisible();
});

test('UBL14: an open dialog lists a deploy when its event arrives', async ({ page, skipper }) => {
  // Once muted only `deploy` events reach the app, so no snapshot can refresh the dialog.
  await page.addInitScript(() => {
    const w = window as unknown as { muteSnapshots?: boolean };
    window.EventSource = class extends EventSource {
      override addEventListener(type: string, listener: (e: Event) => void) {
        super.addEventListener(type, (e: Event) => {
          if (!w.muteSnapshots || type === 'deploy') listener.call(this, e);
        });
      }
    };
  });
  await open(page, skipper);
  skipper.setStackImage('web', '1.26');
  await input(page).fill(skipper.originHead().slice(0, 7));
  await expect(deployHits(page)).toHaveCount(0);

  await page.evaluate(() => {
    (window as unknown as { muteSnapshots?: boolean }).muteSnapshots = true;
  });
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(deployRow(page, 'web')).toHaveCount(2); // the event has been handled
  await expect(deployHits(page)).toHaveCount(1);
});

const PEER_SHA = 'c0ffee1234567890c0ffee1234567890c0ffee12';
// Nine stacks: one more than Find lists, so "All matches" shows.
const PEER_STACKS = ['web', 's1', 's2', 's3', 's4', 's5', 's6', 's7', 's8'];
const peerDeploy = (stack: string, status: string, id: number, sha: string) => ({
  stack,
  status,
  timestamp: new Date().toISOString(),
  duration_ms: 1400,
  changed_files: 1,
  commit_sha: sha,
  id,
});
const hostB: PeerSpec = {
  name: 'host-b',
  snapshot: {
    stacks: {
      roster: PEER_STACKS.map((name) => ({
        name,
        last_status: name === 's1' ? 'failed' : 'success',
      })),
    },
  },
  audit: [
    peerDeploy('s2', 'success', 41, PEER_SHA),
    peerDeploy('s1', 'failed', 42, 'deadbeef1234567890deadbeef1234567890dead'),
  ],
};

test.describe('with a peer', () => {
  test.use({ startOptions: { stacks: ['web'], hostName: 'host-a', peers: [hostB] } });

  const rosterRows = (page: Page, host: string) =>
    page.locator(`[data-testid="roster-row"][data-host="${host}"]:visible`);
  const hideHostB = async (page: Page) => {
    await openHostsDrawer(page);
    await page.locator('[data-testid="host-row"][data-host="host-b"]').click();
    await expect(page.locator('#hosts-count')).toHaveText('1/2');
    await page.locator('[data-testid="hosts-btn"]').click();
  };
  const load = async (page: Page, skipper: Skipper) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="deploy-row"]')).toHaveCount(3); // both histories
    await viewBtn(page, 'stacks').click();
    await expect(rosterRows(page, 'host-b')).toHaveCount(PEER_STACKS.length);
  };

  test("UBL8: a peer's stack result opens the stack of that host", async ({ page, skipper }) => {
    await load(page, skipper);
    await findBtn(page).click();
    await input(page).fill('web');
    await expect(stackHits(page)).toHaveCount(2);
    await stackHits(page).nth(1).click(); // this host is listed first

    await expect(dialog(page)).toBeHidden();
    await expect(page).toHaveURL(/#.*host-b/);
    const panel = page.getByTestId('detail-panel');
    await expect(panel).toHaveAttribute('data-stack', 'web');
    await expect(panel).toHaveAttribute('data-host', 'host-b');
  });

  test('UBL9: All matches shows every one in Stacks, hidden hosts included', async ({
    page,
    skipper,
  }) => {
    await load(page, skipper);
    await page.locator('#roster-chips [data-chip="need"]').click();
    await hideHostB(page);
    await expect(rosterRows(page, 'host-b')).toHaveCount(0);

    await viewBtn(page, 'deploys').click();
    await findBtn(page).click();
    await input(page).fill('host-b');
    await dialog(page)
      .getByRole('button', { name: `All ${PEER_STACKS.length} matches in Stacks` })
      .click();

    await expect(dialog(page)).toBeHidden();
    await expect(page.getByTestId('roster-filter')).toHaveValue('host-b');
    await expect(page.locator('#roster-chips [data-chip="all"]')).toHaveClass(/\bactive\b/);
    await expect(rosterRows(page, 'host-b')).toHaveCount(PEER_STACKS.length);
    await expect(rosterRows(page, 'host-a')).toHaveCount(0);
  });

  test('UBL10: the Stacks search matches a host name', async ({ page, skipper }) => {
    await load(page, skipper);
    await expect(rosterRows(page, 'host-a')).toHaveCount(1);
    await page.getByTestId('roster-filter').fill('host-b');
    await expect(rosterRows(page, 'host-a')).toHaveCount(0);
    await expect(rosterRows(page, 'host-b')).toHaveCount(PEER_STACKS.length);
  });

  test('UBL11: a deploy result drops the answer chip and the host filter hiding it', async ({
    page,
    skipper,
  }) => {
    await load(page, skipper);
    await viewBtn(page, 'deploys').click();
    const target = page.locator('[data-testid="deploy-row"][data-host="host-b"][data-stack="s2"]');
    await page.locator('[data-testid="answer-chips"] [data-chip="problems"]').click();
    await expect(target).toBeHidden();
    await hideHostB(page);

    await findBtn(page).click();
    await input(page).fill(PEER_SHA.slice(0, 7));
    await deployHits(page).click();

    await expect(target).toBeVisible();
    await expect(
      page.locator('[data-testid="answer-chips"] [data-chip="all"]'),
    ).toHaveAttribute('aria-checked', 'true');
    await expect(page.locator('#hosts-count')).toHaveText('2/2');
  });
});

const askBtn = (page: Page) => page.getByTestId('find-ask');
const commitAnswer = (page: Page) => page.getByTestId('commit-answer');
const sentence = (page: Page) => page.getByTestId('commit-sentence');
// Inside the dialog: everything outside a modal dialog is inert, so nothing there is read.
const announced = (page: Page) => dialog(page).getByTestId('find-announce');
const ZEROS = '0'.repeat(40);

// Deploys a change to web and returns its commit, once skipper answers that it is applied.
async function deployedCommit(page: Page, skipper: Skipper): Promise<string> {
  await page.goto(`${skipper.baseURL}/`);
  await expect(deployRow(page, 'web')).toHaveCount(1);
  skipper.setStackImage('web', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(deployRow(page, 'web')).toHaveCount(2);
  const newest = deployRow(page, 'web').first();
  await expect(newest).toHaveAttribute('data-commit', /^[0-9a-f]{40}$/); // set once deployed
  const sha = (await newest.getAttribute('data-commit'))!;
  await expect
    .poll(async () => (await page.request.get(`${skipper.baseURL}/api/v1/commits/${sha}`)).json())
    .toMatchObject({ state: 'applied' });
  return sha;
}

function recordAsks(page: Page): string[] {
  const asks: string[] = [];
  page.on('request', (r) => {
    const path = new URL(r.url()).pathname;
    if (path.startsWith('/api/v1/commits/')) asks.push(path);
  });
  return asks;
}

test('UBL15: a deployed commit that is not in the list gets Yes. It is live.', async ({
  page,
  skipper,
}) => {
  const sha = await deployedCommit(page, skipper);
  const asks = recordAsks(page);
  await findBtn(page).click();
  await input(page).fill(sha);
  await expect(deployHits(page)).toHaveCount(1);
  await expect(askBtn(page)).toHaveText(`Ask skipper about commit ${sha.slice(0, 7)}`);
  expect(asks).toEqual([]);

  await askBtn(page).click();
  await expect(sentence(page)).toHaveText('Yes. It is live.');
  await expect(announced(page)).toHaveText('Yes. It is live.');
  await expect(announced(page)).toHaveAttribute('aria-live', 'polite');
  await expect(commitAnswer(page)).toContainText(
    `Answer of this host about commit ${sha.slice(0, 7)}, as of the synced commit ${sha.slice(0, 7)}.`,
  );
  expect(asks).toEqual([`/api/v1/commits/${sha}`]);

  await dialog(page).getByRole('button', { name: 'Back to results' }).click();
  await expect(input(page)).toHaveValue(sha);
  await expect(input(page)).toBeFocused();
  await expect(deployHits(page)).toHaveCount(1);
});

test('UBL16: an unknown commit id says skipper does not know this commit', async ({
  page,
  skipper,
}) => {
  await open(page, skipper);
  await input(page).fill(ZEROS);
  await expect(askBtn(page)).toContainText('Not among the recent pushes');
  await page.keyboard.press('Enter'); // the offer is the only result
  await expect(sentence(page)).toHaveText('skipper does not know this commit.');
  await expect(commitAnswer(page)).toContainText(
    'Check that the commit is on the branch skipper follows, then ask again.',
  );
});

test('UBL17: a failing answer offers Try again', async ({ page, skipper }) => {
  let asked = 0;
  await page.route('**/api/v1/commits/*', (route) =>
    ++asked === 1 ? route.fulfill({ status: 503 }) : route.continue(),
  );
  await open(page, skipper);
  await input(page).fill(ZEROS);
  await askBtn(page).click();
  await expect(page.getByTestId('commit-error')).toContainText(
    'skipper did not answer. Try again.',
  );
  await expect(announced(page)).toHaveText('skipper did not answer. Try again.');

  // The field must not take focus on the way: it would raise a phone's keyboard.
  await input(page).evaluate((el) =>
    el.addEventListener('focus', () => el.setAttribute('data-refocused', 'true')),
  );
  await dialog(page).getByRole('button', { name: 'Try again' }).click();
  await expect(sentence(page)).toHaveText('skipper does not know this commit.');
  await expect(announced(page)).toHaveText('skipper does not know this commit.');
  await expect(input(page)).not.toHaveAttribute('data-refocused');

  const back = dialog(page).getByRole('button', { name: 'Back to results' });
  await input(page).focus();
  await page.keyboard.press('ArrowDown');
  await expect(back).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(askBtn(page)).toBeVisible();
});

test('UBL18: a stack in the answer opens that stack', async ({ page, skipper }) => {
  const sha = await deployedCommit(page, skipper);
  await findBtn(page).click();
  await input(page).fill(sha);
  await askBtn(page).click();
  await commitAnswer(page).getByRole('button', { name: 'web' }).click();

  await expect(dialog(page)).toBeHidden();
  await expect(page.getByTestId('stacks-view')).toBeVisible();
  await expect(page.locator('[data-testid="detail-panel"][data-stack="web"]')).toBeVisible();
});

test('UBL19: typing again or closing drops a running request', async ({ page, skipper }) => {
  await page.route('**/api/v1/commits/*', () => {}); // never answered
  await open(page, skipper);
  for (const drop of [
    () => input(page).fill(`${ZEROS}0`),
    () => page.keyboard.press('Escape'),
  ]) {
    await input(page).fill(ZEROS);
    await askBtn(page).click();
    await expect(dialog(page)).toContainText('Asking skipper…');
    const dropped = page.waitForEvent('requestfailed');
    await drop();
    await dropped;
    await expect(dialog(page)).not.toContainText('Asking skipper…');
    await expect(page.getByTestId('commit-error')).toHaveCount(0);
  }
  await findBtn(page).click();
  await input(page).fill(ZEROS);
  await expect(askBtn(page)).toBeVisible();
});

test('UBL20: without a connection the offer gives way to a line', async ({ page, skipper }) => {
  await open(page, skipper);
  await input(page).fill(ZEROS);
  await expect(askBtn(page)).toBeVisible();
  await skipper.stop();
  await expect(dialog(page)).toContainText('No connection to skipper.');
  await expect(askBtn(page)).toHaveCount(0);
});
