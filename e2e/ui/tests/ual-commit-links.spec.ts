import { test, expect } from '../fixtures/test';
import { FORGE_URL } from '../fixtures/harness';
import type { Skipper } from '../fixtures/harness';
import type { Page } from '@playwright/test';

/** expectForgeCommitHref asserts href targets the forge's commit URL with the FULL 40-char SHA. */
function expectForgeCommitHref(href: string | null, forge = FORGE_URL): void {
  expect(href).not.toBeNull();
  expect(href!.startsWith(`${forge}/commit/`)).toBe(true);
  expect(href!.slice(`${forge}/commit/`.length)).toMatch(/^[0-9a-f]{40}$/);
}

// Maske AL: commit SHAs link to the forge. See docs/dev/e2e-tests.md §4.39.
// Covers roster link (UAL1), no row toggle (UAL2), panel/detail links (UAL3), a peer's own forge (UAL4), plain text without a forge (UAL5).

test.use({ startOptions: { stacks: ['api', 'web'] } });

const stacksBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const row = (page: Page, stack: string) => page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);
const rosterSha = (page: Page, stack: string) => row(page, stack).locator('.roster-sha');

const apiDeploys = (page: Page) =>
  page.locator('[data-testid="deploy-row"][data-stack="api"][data-status="success"]');

// pushApi deploys a real change to `api` and resolves once that run lands: the startup row records no commit, so wait for the second success row.
async function pushApi(page: Page, skipper: Skipper): Promise<void> {
  await expect(apiDeploys(page)).toHaveCount(1);
  skipper.setStackImage('api', '1.26');
  expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
  await expect(apiDeploys(page)).toHaveCount(2);
}

async function deployAndOpenStacks(page: Page, skipper: Skipper): Promise<void> {
  await page.goto(`${skipper.baseURL}/`);
  await pushApi(page, skipper);
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
}

// UAL1 — the roster Commit cell prints the short SHA but must link the FULL one; some forges will not resolve a prefix.
test('UAL1: the roster Commit cell links to the commit on the forge', async ({ page, skipper }) => {
  await deployAndOpenStacks(page, skipper);

  const sha = rosterSha(page, 'api');
  await expect(sha).toHaveText(/^[0-9a-f]{7}$/);

  const full = await sha.getAttribute('title');
  expect(full).toMatch(/^[0-9a-f]{40}$/);
  const href = await sha.getAttribute('href');
  expectForgeCommitHref(href);
  expect(href).toBe(`${FORGE_URL}/commit/${full}`);
  expect(await sha.textContent()).toBe(full!.slice(0, 7));

  // A dashboard is a live stream: following a commit must not navigate away, and the new tab gets no opener access.
  await expect(sha).toHaveAttribute('target', '_blank');
  await expect(sha).toHaveAttribute('rel', /noopener/);
});

// UAL2 — clicking the SHA link must not also toggle the row's detail panel.
test('UAL2: following the commit link does not also expand the row', async ({ page, skipper }) => {
  await deployAndOpenStacks(page, skipper);

  // Cancel navigation in the capture phase, before the app's delegated row handler, so only that handler's behaviour is asserted.
  await page.evaluate(() => {
    document.addEventListener(
      'click',
      (e) => {
        if ((e.target as Element).closest('a[href]')) e.preventDefault();
      },
      true,
    );
  });

  await rosterSha(page, 'api').click();
  await expect(page.locator('[data-testid="detail-panel"]')).toHaveCount(0);

  await row(page, 'api').locator('.roster-name').click();
  await expect(page.locator('[data-testid="detail-panel"]')).toHaveCount(1);
});

// UAL3 — the SHAs inside panels (deploy-history rows, detail Commit fact) link through the one shared helper.
test('UAL3: deploy-history and deploy-detail SHAs link to the same forge', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  await pushApi(page, skipper);

  // Deploy detail: rows are newest first, so the pushed deploy (the one with commit metadata) is first.
  await apiDeploys(page).first().locator('.stack-name').click();
  const headSha = page.locator('[data-testid="detail-facts"] [data-testid="commit-sha"]');
  await expect(headSha).toBeVisible();
  expectForgeCommitHref(await headSha.getAttribute('href'));

  await stacksBtn(page).click();
  await row(page, 'api').locator('.roster-name').click();
  await page.locator('[data-testid="detail-tab"][data-tab="history"]').click();
  const auditSha = page.locator('[data-testid="audit-row"] .ar-sha').first();
  await expect(auditSha).toBeVisible();
  expectForgeCommitHref(await auditSha.getAttribute('href'));

  // Change detection: the SHA in the lead prose links too, leaving the sentence untouched.
  await page.locator('[data-testid="detail-tab"][data-tab="triggers"]').click();
  const lead = page.locator('[data-testid="watched-lead"]');
  await expect(lead).toContainText(/^Unchanged since [0-9a-f]{7}\./);
  const leadSha = lead.locator('a.sha-link');
  await expect(leadSha).toHaveCount(1);
  expectForgeCommitHref(await leadSha.getAttribute('href'));
});

// UAL4 — a peer links its commits through its own forge, not the primary's.
test.describe('peer commits', () => {
  const PEER_FORGE = 'https://forge.host-b.example/ops/deploy';
  const PEER_SHA = 'b'.repeat(40);

  test.use({
    startOptions: {
      stacks: ['api'],
      hostName: 'host-a',
      peers: [
        {
          name: 'host-b',
          snapshot: {
            stacks: {
              disabled: [],
              repo_web_url: PEER_FORGE,
              roster: [{ name: 'cache', disabled: false, last_status: 'success', last_at: new Date().toISOString(), last_commit: PEER_SHA }],
            },
          },
        },
      ],
    },
  });

  test('UAL4: a peer row links its commit to the peer own forge', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();

    const peerSha = page.locator('[data-testid="roster-row"][data-host="host-b"][data-stack="cache"] .roster-sha');
    await expect(peerSha).toHaveAttribute('href', `${PEER_FORGE}/commit/${PEER_SHA}`);
  });
});

// UAL5 — an instance that knows no forge renders the SHA as inert text, never a dead link.
test.describe('no forge configured', () => {
  test.use({ startOptions: { stacks: ['api'], repoWebURL: null } });

  test('UAL5: without a forge the SHA stays plain text', async ({ page, skipper }) => {
    await deployAndOpenStacks(page, skipper);

    const sha = rosterSha(page, 'api');
    await expect(sha).toHaveText(/^[0-9a-f]{7}$/);
    expect(await sha.evaluate((el) => el.tagName)).toBe('SPAN');
    await expect(page.locator('.roster-sha[href]')).toHaveCount(0);
  });
});
