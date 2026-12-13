import { test, expect } from "../fixtures/test";
import type { Page } from "@playwright/test";

// The incident row lives in the Attention badge's popover: open it, activate the row.
async function openIncidents(page: Page) {
  await page.locator('[data-testid="health-beacon"]').click();
  await page.locator('[data-testid="incident-item"]').click();
}

// Maske AQ: a rollback stays visible after a successful retry (2026-08-05). See docs/dev/e2e-tests.md §4.44.
// STUB_DOCKER_FAIL_NTH_UP=2: up#1 startup ok, up#2 fails, up#3 rollback ok, up#4 retry. Behaviour-only.

const deployRow = (page: Page, status: string) =>
  page.locator(
    `[data-testid="deploy-row"][data-stack="web"][data-status="${status}"]`,
  );
const statusChip = (page: Page, status: string) =>
  page.locator(
    `[data-testid="deploy-status-filter"] .status-chip[data-status="${status}"]`,
  );

// Drives the incident and waits for the retry's success row (history: success, rolled_back, success).
async function rollBackThenRetry(
  page: Page,
  skipper: import("../fixtures/harness").Skipper,
) {
  await page.goto(`${skipper.baseURL}/`);
  await expect(deployRow(page, "success")).toHaveCount(1); // startup settled
  skipper.setStackImage("web", "1.26");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(deployRow(page, "rolled_back")).toHaveCount(1);
  skipper.setStackImage("web", "1.27");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(deployRow(page, "success")).toHaveCount(2);
}

test.describe("Maske AQ: rollback visibility after the fact", () => {
  test.use({
    startOptions: {
      stacks: ["web"],
      stubEnv: { STUB_DOCKER_FAIL_NTH_UP: "2" },
    },
  });

  // UAQ1 — the retry's success names the rollback it supersedes; Open rollback flashes that row.
  test("UAQ1: the retry's detail pairs the success with its rollback", async ({
    page,
    skipper,
  }) => {
    await rollBackThenRetry(page, skipper);

    await deployRow(page, "success").first().click();
    const panel = page.locator('[data-testid="detail-panel"][data-kind="deploy"]');
    await expect(
      panel.locator('[data-testid="detail-verdict"] .dp-v[data-kind="after_rollback"]'),
    ).toBeVisible();
    const link = panel.locator('[data-testid="rollback-link"]');
    const rollbackId = await deployRow(page, "rolled_back").getAttribute(
      "data-event-id",
    );
    await expect(link).toHaveAttribute("data-rollback-id", rollbackId!);

    await link.click();
    await expect(deployRow(page, "rolled_back")).toHaveClass(/jump-target/);
  });

  // UAQ2 — status chips narrow the log; Esc clears them with the query.
  test("UAQ2: status chips narrow the deploy log and Esc clears them", async ({
    page,
    skipper,
  }) => {
    await rollBackThenRetry(page, skipper);

    await page.locator('[data-testid="stack-search-btn"]').click();
    await expect(
      page.locator('[data-testid="deploy-status-filter"]'),
    ).toBeVisible();
    await expect(
      statusChip(page, "rolled_back").locator(".sc-count"),
    ).toHaveText("1");
    await expect(statusChip(page, "success").locator(".sc-count")).toHaveText(
      "2",
    );

    // A chip click from the focused input must not fold the bar (blur-before-click trap).
    await statusChip(page, "rolled_back").click();
    await expect(statusChip(page, "rolled_back")).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await expect(deployRow(page, "rolled_back")).toBeVisible();
    await expect(deployRow(page, "success").first()).toBeHidden();
    await expect(page.locator("#deploy-filter-count")).toHaveText("1/3");

    await page.keyboard.press("Escape");
    await expect(deployRow(page, "success").first()).toBeVisible();
    await expect(deployRow(page, "rolled_back")).toBeVisible();
  });

  // UAQ3 — the Attention badge's incident row lands on Deploys with the bad-outcome chips preselected; a second click clears.
  test("UAQ3: the incident row of the Attention badge toggles the pre-filtered Deploys view", async ({
    page,
    skipper,
  }) => {
    await rollBackThenRetry(page, skipper);

    const badge = page.locator('[data-testid="health-beacon"]');
    await expect(badge).toBeVisible();
    await expect(
      page.locator('[data-testid="health-beacon-count"]'),
    ).toHaveText("1");

    await page
      .locator('[data-testid="view-toggle"] button[data-view="stacks"]')
      .click();
    await expect(badge).toBeVisible();
    await openIncidents(page);

    await expect(page.locator('[data-testid="deploys-table"]')).toBeVisible();
    await expect(
      page.locator('[data-testid="deploy-filter-wrap"]'),
    ).toHaveClass(/revealed/);
    await expect(statusChip(page, "rolled_back")).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await expect(statusChip(page, "failed")).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await expect(deployRow(page, "rolled_back")).toBeVisible();
    await expect(deployRow(page, "success").first()).toBeHidden();

    // From another view the badge re-applies the preset instead of toggling.
    await page
      .locator('[data-testid="view-toggle"] button[data-view="stacks"]')
      .click();
    await openIncidents(page);
    await expect(
      page.locator('[data-testid="deploy-filter-wrap"]'),
    ).toHaveClass(/revealed/);
    await expect(deployRow(page, "success").first()).toBeHidden();

    await openIncidents(page);
    await expect(
      page.locator('[data-testid="deploy-filter-wrap"]'),
    ).not.toHaveClass(/revealed/);
    await expect(deployRow(page, "success").first()).toBeVisible();
    await expect(deployRow(page, "rolled_back")).toBeVisible();
  });

  // UAQ4 — the Last deploy fact shows the outcome strip and the last-incident line.
  test("UAQ4: outcome strip and last-incident line in the detail panel", async ({
    page,
    skipper,
  }) => {
    await rollBackThenRetry(page, skipper);

    await page
      .locator('[data-testid="view-toggle"] button[data-view="stacks"]')
      .click();
    await page.locator('[data-testid="roster-row"][data-stack="web"]').click();
    const facts = page.locator(
      '[data-testid="detail-panel"][data-stack="web"] [data-testid="detail-facts"]',
    );
    await expect(facts).toBeVisible();

    const dots = facts.locator('[data-testid="outcome-dot"]');
    await expect(dots).toHaveCount(3);
    await expect(dots.nth(0)).toHaveAttribute("data-status", "success");
    await expect(dots.nth(1)).toHaveAttribute("data-status", "rolled_back");
    await expect(dots.nth(2)).toHaveAttribute("data-status", "success");

    const incident = facts.locator('[data-testid="last-incident"]');
    await expect(incident).toBeVisible();
    await expect(incident).toContainText("rolled back");
  });

  // UAQ7 — a live event repaints only the row's status cell; the held `up` means no snapshot, so the badge is the live refresh's.
  test("UAQ7: a deploying stack keeps its open panel and outcome strip", async ({
    page,
    skipper,
  }) => {
    await rollBackThenRetry(page, skipper);

    await page
      .locator('[data-testid="view-toggle"] button[data-view="stacks"]')
      .click();
    const row = page.locator('[data-testid="roster-row"][data-stack="web"]');
    await row.click();
    const panel = page.locator('[data-testid="detail-panel"][data-stack="web"]');
    await expect(panel.locator('[data-testid="outcome-dot"]')).toHaveCount(3);

    skipper.hold();
    skipper.setStackImage("web", "1.28");
    expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
    await expect(row.locator('[data-testid="status-badge"]')).toHaveAttribute(
      "data-status",
      "deploying",
    );
    await expect(panel.locator('[data-testid="outcome-dot"]')).toHaveCount(3);
    await expect(panel.locator('[data-testid="last-incident"]')).toBeVisible();
    skipper.release();
  });

  // UAQ5 — Logs severity chips are thresholds: the WARN-level rollback outcome stays under errors.
  test("UAQ5: the errors chip keeps the rollback outcome line", async ({
    page,
    skipper,
  }) => {
    await rollBackThenRetry(page, skipper);

    await page
      .locator('[data-testid="view-toggle"] button[data-view="logs"]')
      .click();
    const outcome = page.locator(
      '.log-line[data-level="WARN"][data-sev="ERROR"]',
    );
    await expect(outcome.first()).toBeVisible();
    await expect(outcome.first()).toContainText("rolled back");

    await page.locator('[data-testid="log-sev-ERROR"]').click();
    await expect(outcome.first()).not.toHaveClass(/log-out/);
    await expect(outcome.first()).toBeVisible();
    const info = page.locator('.log-line[data-sev="INFO"]');
    await expect(info.first()).toHaveClass(/log-out/);
  });
});

// UAQ6 — at zero the badge is gone, not empty: its `display` beats UA `[hidden]`, so CSS must hide it. Needs a clean instance.
test.describe("Maske AQ: a clean window", () => {
  test.use({ startOptions: { stacks: ["web"] } });

  test("UAQ6: the Attention badge occupies no space with nothing to report", async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    // Positive signal: the deploy settled and the header is painted.
    await expect(deployRow(page, "success")).toHaveCount(1);
    await expect(page.locator('[data-testid="view-toggle"]')).toBeVisible();
    const badge = page.locator('[data-testid="health-beacon"]');
    await expect(badge).toBeHidden();
    await expect(badge).toHaveJSProperty("offsetWidth", 0);
  });
});
