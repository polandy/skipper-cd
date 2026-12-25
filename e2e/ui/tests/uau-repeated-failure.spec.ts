import { test, expect } from "../fixtures/test";
import type { Page } from "@playwright/test";
import { openStackDetail } from "../fixtures/stack-detail";

// Maske AU: a standing failure collapses into one counted row (ADR-0056). See docs/dev/e2e-tests.md §4.48.
// Every `up` fails (2026-08-18: 199 identical records). The startup failure has its own message, so the run opens with webhook 1 and ×2 arrives with webhook 2.
// Each webhook carries a new image tag: an unchanged failed commit would be `held` (ADR-0062). Behaviour-only.

test.use({
  startOptions: {
    stacks: ["web"],
    stubEnv: { STUB_DOCKER_FAIL_ON: "up" },
    readiness: "listening",
  },
});

const failedRow = (p: Page) =>
  p.locator(
    '[data-testid="deploy-row"][data-stack="web"][data-status="failed"]',
  );
const repeatNote = (p: Page) =>
  failedRow(p).locator('[data-testid="repeat-note"]');

// UAU1 — repeats land on one row as a count; the count is the positive signal for the no-more-rows check.
test("UAU1: a repeated failure collapses into one row that counts it", async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);

  await expect(failedRow(page)).toHaveCount(1);
  await expect(repeatNote(page)).toHaveCount(0);

  // A different cause is a different incident: the startup failure keeps its own row.
  skipper.setStackImage("web", "1.26");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(failedRow(page)).toHaveCount(2);
  await expect(repeatNote(page)).toHaveCount(0);

  // Settle each webhook through the count first: deploys serialize on one mutex, so a burst is not one run each (Invariant 7).
  skipper.setStackImage("web", "1.27");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(repeatNote(page)).toHaveText(/×2/);
  await expect(failedRow(page)).toHaveCount(2);

  skipper.setStackImage("web", "1.28");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(repeatNote(page)).toHaveText(/×3/);
  await expect(failedRow(page)).toHaveCount(2);

  await expect(repeatNote(page)).toHaveAttribute(
    "title",
    /3 identical failures, .+→.+/,
  );
});

// UAU2 — the collapse is in the stores: a reload shows the same counted row.
test("UAU2: the collapsed count survives a reload", async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(failedRow(page)).toHaveCount(1);

  skipper.setStackImage("web", "1.29");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(failedRow(page)).toHaveCount(2);
  skipper.setStackImage("web", "1.30");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(repeatNote(page)).toHaveText(/×2/);

  await page.reload();

  await expect(failedRow(page)).toHaveCount(2);
  await expect(repeatNote(page)).toHaveText(/×2/);
});

// UAU3 — the stack's durable deploy history reads the same way.
test("UAU3: the deploy-history panel marks the repeat too", async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(failedRow(page)).toHaveCount(1);
  skipper.setStackImage("web", "1.31");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(failedRow(page)).toHaveCount(2);
  skipper.setStackImage("web", "1.32");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(repeatNote(page)).toHaveText(/×2/);

  await openStackDetail(page, "web", "history");

  const panel = page.locator('[data-testid="audit-panel"]');
  await expect(panel).toBeVisible();
  // Two records (startup failure, run), the run's carrying the count.
  await expect(panel.locator('[data-testid="history-entry"]')).toHaveCount(2);
  await expect(panel.locator('[data-testid="repeat-note"]')).toHaveText('tried 2×');
});
