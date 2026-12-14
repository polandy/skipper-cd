import { test, expect } from '../fixtures/test';
import { buildCommit, buildVersion, repoRoot, type Skipper } from '../fixtures/harness';
import { execFileSync } from 'node:child_process';
import { join } from 'node:path';
import { TempDirs } from '../fixtures/tempdirs';
import type { Page } from '@playwright/test';

// Maske E: PWA update banner. See docs/dev/e2e-tests.md §4.6 and ADR-0023.
// A worker is "newer" only when its bytes change (build identity is baked into the sw.js cache name), so a second skipper with a different version runs on the same origin and ports.

const UPDATED_VERSION = '20.20.20';
const UPDATED_COMMIT = 'ba5eba11c0de';

const OLD_LABEL = `v${buildVersion} · ${buildCommit}`;
const NEW_LABEL = `v${UPDATED_VERSION} · ${UPDATED_COMMIT}`;

// A stack-free instance: the PWA surface needs no deploys.
test.use({ startOptions: { stacks: [] } });

const binDirs = new TempDirs();
let updatedBin = '';
let goAvailable = true;

test.beforeAll(() => {
  // Built with go like globalSetup; without go (snapshot-regeneration container) the cases skip, they carry no snapshots.
  try {
    execFileSync('go', ['version'], { stdio: 'ignore' });
  } catch {
    goAvailable = false;
    return;
  }
  updatedBin = join(binDirs.create('skipper-ui-e2e-updated-'), 'skipper');
  execFileSync(
    'go',
    [
      'build',
      '-buildvcs=false',
      '-ldflags',
      `-X main.version=${UPDATED_VERSION} -X main.commit=${UPDATED_COMMIT}`,
      '-o',
      updatedBin,
      './cmd/skipper',
    ],
    { cwd: repoRoot(), stdio: 'inherit' },
  );
});

test.afterAll(() => binDirs.removeAll());

/** Resolves once a service worker controls the page; a new worker only prompts then. */
async function waitForController(page: Page): Promise<void> {
  await page.waitForFunction(() => navigator.serviceWorker.controller !== null, null, {
    timeout: 20_000,
  });
}

/** Opens the shipped build, deploys the updated one and asks the page to check for it. */
async function deployUpdate(page: Page, skipper: Skipper) {
  await page.goto(`${skipper.baseURL}/`);
  await waitForController(page);

  const banner = page.locator('[data-testid="update-banner"]');
  const version = page.locator('[data-testid="brand-version"]');
  await expect(version).toHaveText(OLD_LABEL);
  await expect(banner).toBeHidden();

  await skipper.stop();
  await skipper.relaunch(updatedBin);

  await page.evaluate(async () => {
    const reg = await navigator.serviceWorker.getRegistration();
    await reg?.update();
  });

  await expect(banner).toBeVisible();
  await expect(banner).toContainText('A new version of skipper-cd is available.');
  return { banner, version };
}

// UE1 — Accept: Reload activates the waiting worker and the page reloads once onto the new build.
test('UE1: the update banner reloads onto the new version', async ({ page, skipper }) => {
  test.skip(!goAvailable, 'go toolchain unavailable — cannot build the updated binary');

  const { banner, version } = await deployUpdate(page, skipper);

  await page.locator('[data-testid="update-banner-reload"]').click();

  await expect(version).toHaveText(NEW_LABEL);
  await expect(banner).toBeHidden();
});

// UE2 — Dismiss: the × hides the banner without SKIP_WAITING, so the page never reloads.
test('UE2: dismissing the banner keeps the current version', async ({ page, skipper }) => {
  test.skip(!goAvailable, 'go toolchain unavailable — cannot build the updated binary');

  const { banner, version } = await deployUpdate(page, skipper);

  await page.locator('[data-testid="update-banner-close"]').click();

  await expect(banner).toBeHidden();
  await expect(version).toHaveText(OLD_LABEL);
});

test.describe('notice priority', () => {
  test.use({ startOptions: { stacks: [], themeSwitcher: true } });

  // UE3 — update and theme notices both due: the update shows alone (Update > Theme); its dismiss brings the theme notice. data-notice-active is the positive signal for the hidden one.
  test('UE3: the update notice outranks a due theme notice', async ({ page, skipper }) => {
    test.skip(!goAvailable, 'go toolchain unavailable — cannot build the updated binary');
    const { banner } = await deployUpdate(page, skipper);
    // Picking a non-server palette makes the theme notice due while the update notice shows; it stays hidden and its auto-hide never starts.
    const server = await page.evaluate(() => document.documentElement.getAttribute('data-server-theme'));
    await page.locator('[data-testid="view-options-btn"]').click();
    await page.locator(`[data-testid="theme-option-${server === 'nord' ? 'gruvbox' : 'nord'}"]`).click();
    await page.keyboard.press('Escape');
    await expect(page.locator('body')).toHaveAttribute('data-notice-active', 'update');
    await expect(banner).toBeVisible();
    await expect(page.locator('[data-testid="theme-notice"]')).toBeHidden();

    // Dismiss and read in one task: the theme notice's auto-hide cannot run in between.
    const after = await page.evaluate(() => {
      document.querySelector<HTMLElement>('[data-testid="update-banner-close"]')!.click();
      const theme = document.querySelector<HTMLElement>('[data-testid="theme-notice"]')!;
      return { active: document.body.dataset.noticeActive, theme: theme.checkVisibility() };
    });
    expect(after).toEqual({ active: 'theme', theme: true });
    await expect(banner).toBeHidden();
  });
});
