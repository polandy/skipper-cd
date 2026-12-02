import { test, expect } from "../fixtures/test";
import type { Page } from "@playwright/test";

// Maske AY: the project_directory checkout is fast-forwarded before the stack phase, a refusal is visible (ADR-0060). See docs/dev/e2e-tests.md §4.52.
// A refusal (dirty tree) must be visible, not block deploys, and not repeat per reconcile. Behaviour-only.

test.use({
  startOptions: {
    stacks: ["web"],
    projectDirSync: true,
  },
});

const PSEUDO_STACK = "_project_dir";

const phaseRow = (p: Page) =>
  p.locator(`[data-testid="deploy-row"][data-stack="${PSEUDO_STACK}"]`);
const stackRow = (p: Page) =>
  p.locator('[data-testid="deploy-row"][data-stack="web"]');

// UAY1 — a working fast-forward leaves no row; the stack's success row is the positive signal the run ran.
test("UAY1: a working fast-forward reports nothing", async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);

  await expect(stackRow(page)).toHaveCount(1);
  await expect(phaseRow(page)).toHaveCount(0);

  skipper.setStackCompose(
    "web",
    "services:\n  web:\n    image: nginx:1.27\n",
  );
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);

  await expect(stackRow(page)).toHaveCount(2);
  await expect(phaseRow(page)).toHaveCount(0);
});

// UAY2 — a dirty checkout stops the fast-forward. The refusal says so as a
// failed row, the stacks deploy anyway, and the checkout is where it was.
test("UAY2: a dirty checkout is reported without blocking the deploys", async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(stackRow(page)).toHaveCount(1);

  const before = skipper.projectDirHead();
  skipper.dirtyProjectDir();
  skipper.setStackCompose(
    "web",
    "services:\n  web:\n    image: nginx:1.27\n",
  );
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);

  const row = phaseRow(page).first();
  await expect(row).toHaveAttribute("data-status", "failed");
  // A stale mount is degraded, not wrong: the stack still converged this run.
  await expect(stackRow(page)).toHaveCount(2);
  expect(skipper.projectDirHead()).toBe(before);

  await row.click();
  await expect(page.locator('[data-testid="detail-verdict"]')).toContainText(
    /uncommitted changes/,
  );
});

// UAY3 — a refusal is a standing condition: one row, not one per reconcile. ADR-0056's repeat collapse hides row counts, so assert no repeat marker; the climbing stack-row count is the positive signal.
test("UAY3: a standing refusal is reported once", async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  skipper.dirtyProjectDir();

  skipper.setStackCompose(
    "web",
    "services:\n  web:\n    image: nginx:1.27\n",
  );
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(phaseRow(page)).toHaveCount(1);
  await expect(stackRow(page)).toHaveCount(2);

  skipper.setStackCompose(
    "web",
    "services:\n  web:\n    image: nginx:1.28\n",
  );
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(stackRow(page)).toHaveCount(3);
  await expect(phaseRow(page)).toHaveCount(1);
  await expect(phaseRow(page).locator('[data-testid="repeat-note"]')).toHaveCount(
    0,
  );
});

// UAY4 — a run-phase row has no Stacks jump and no container logs (isPseudoStack, like _nixos/_config).
test("UAY4: the phase row detail carries no container-logs or jump action", async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  skipper.dirtyProjectDir();
  skipper.setStackCompose(
    "web",
    "services:\n  web:\n    image: nginx:1.27\n",
  );
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);

  const row = phaseRow(page).first();
  await expect(row).toHaveAttribute("data-status", "failed");

  // The detail opens: the absent actions are an omission, not a dead panel.
  const detail = page.locator('[data-testid="detail-panel"][data-kind="deploy"]');
  await row.locator(".stack-name").click();
  await expect(detail.locator('[data-testid="detail-close"]')).toBeVisible();
  await expect(detail.locator('[data-testid="jump-btn"]')).toHaveCount(0);
  await expect(detail.locator('[data-testid="clog-btn"]')).toHaveCount(0);

  // The stack's own row keeps the jump, so the omission is about this row.
  await stackRow(page).first().locator(".stack-name").click();
  await expect(detail.locator('[data-testid="jump-btn"]')).toHaveCount(1);
});
