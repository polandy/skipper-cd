import { test, expect } from '../fixtures/test';
import type { Page, Locator } from '@playwright/test';

// Maske AX: which containers a deploy's change reached. See docs/dev/e2e-tests.md §4.51.
// `file_changes` (ADR-0059) drives a chip per kind in the Changes column; each case is a real webhook push, so attribution comes from the backend's own comparison.

const WEB_COMPOSE = `services:
  app:
    image: nginx:1.25
  web-restic:
    image: restic:1.18
    environment:
      - BACKUP_CRON=0 4 * * *
`;

// Two variables added to the sidecar only: no image moves and one of two containers is touched.
const WEB_COMPOSE_SIDECAR_ENV = `services:
  app:
    image: nginx:1.25
  web-restic:
    image: restic:1.18
    environment:
      - BACKUP_CRON=0 4 * * *
      - CHECK_CRON=0 12 9 * *
      - RESTIC_DATA_SUBSET=2G
`;

test.use({
  startOptions: {
    stacks: ['web', 'api'],
    initialCompose: { web: WEB_COMPOSE },
    // A shared env file both stacks read: compose passes it project-wide, so it reads stack-wide.
    repoFiles: { 'shared.env': 'TZ=Europe/Berlin\n' },
    envFiles: { web: ['shared.env'], api: ['shared.env'] },
  },
});

const successRow = (page: Page, stack: string): Locator =>
  page.locator(`[data-testid="deploy-row"][data-stack="${stack}"][data-status="success"]`).first();

const changes = (page: Page, stack: string): Locator =>
  successRow(page, stack).locator('[data-testid="svc-delta"]');

// The pushed row is the stack's second after startup; waiting for that count makes `.first()` it without racing the feed.
async function pushedRowSettled(page: Page, stack: string): Promise<void> {
  await expect(
    page.locator(`[data-testid="deploy-row"][data-stack="${stack}"][data-status="success"]`),
  ).toHaveCount(2);
}

// UAX1 — a sidecar gains two env vars: the row names only the container the change reached.
test.describe('UAX1: a change with no new image', () => {
  test('the row names the container the compose change reached', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackCompose('web', WEB_COMPOSE_SIDECAR_ENV);
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await pushedRowSettled(page, 'web');

    const row = successRow(page, 'web');
    const chip = changes(page, 'web').locator('.tag-delta');
    await expect(chip).toHaveCount(1);
    await expect(chip.locator('.td-kind')).toHaveText('compose');
    await expect(chip.locator('.td-svc')).toHaveText('web-restic');
    await expect(chip).toHaveAttribute('aria-label', 'compose changed for web-restic');
    await expect(chip).not.toContainText('app');
    const chipBox = await chip.boundingBox();
    const headBox = await page.locator('.event-list-header .col-version').boundingBox();
    expect(chipBox && headBox).toBeTruthy();
    expect(Math.abs(chipBox!.x - headBox!.x)).toBeLessThan(4);
    await expect(row.locator('[data-testid="change-more"]')).toHaveCount(0);
  });
});

// UAX2 — a project-wide input names no container: claiming services would be a guess.
test.describe('UAX2: a project-wide input', () => {
  test('a changed env file reads stack-wide, not as a service', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    skipper.setRepoFile('shared.env', 'TZ=Europe/Berlin\nLANG=de_DE.UTF-8\n');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await pushedRowSettled(page, 'api');

    const chip = changes(page, 'api').locator('.tag-delta');
    await expect(chip).toHaveCount(1);
    await expect(chip.locator('.td-kind')).toHaveText('env');
    await expect(chip.locator('.td-wide')).toHaveText('stack-wide');
    await expect(chip.locator('.td-svc')).toHaveCount(0);
    await expect(chip).toHaveAttribute('aria-label', 'env changed for every service');
  });
});

// UAX3 — an image bump looks as before: the version chip already names the service, so no second chip.
test.describe('UAX3: an image bump grows no second chip', () => {
  test('the version chip stands alone on a bump row', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await pushedRowSettled(page, 'web');

    const cell = changes(page, 'web');
    // Positive signal that the cell rendered, else "no kind chip" passes on an empty column.
    const version = cell.locator('.tag-delta', { has: page.locator('.td-new') });
    await expect(version.locator('.td-svc')).toHaveText('app');
    await expect(version.locator('.td-new')).toHaveText('1.26');
    await expect(cell.locator('.tag-delta')).toHaveCount(1);
    await expect(cell.locator('.td-kind')).toHaveCount(0);
  });
});

// UAX4 — the same attribution beside its file in the diff.
test.describe('UAX4: the panel attributes each file', () => {
  test('the diff file header names the services that file reached', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);

    skipper.setStackCompose('web', WEB_COMPOSE_SIDECAR_ENV);
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await pushedRowSettled(page, 'web');

    const row = successRow(page, 'web');
    await expect(changes(page, 'web').locator('.td-svc')).toHaveText('web-restic');
    await row.locator('.stack-name').click();

    const panel = page.locator('[data-testid="diff-panel"]');
    await expect(panel).toBeVisible();
    const note = panel.locator('[data-testid="file-services"]');
    await expect(note).toHaveText('web-restic');
    await expect(note).toHaveAttribute('title', 'compose change, reaching web-restic');
  });
});
