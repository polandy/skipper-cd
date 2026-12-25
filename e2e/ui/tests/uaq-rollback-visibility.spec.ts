import { test, expect } from "../fixtures/test";
import type { Page } from "@playwright/test";

// Maske AQ: a rollback stays visible after a successful retry (2026-08-05). See docs/dev/e2e-tests.md §4.44.
// STUB_DOCKER_FAIL_NTH_UP=2: up#1 startup ok, up#2 fails, up#3 rollback ok, up#4 retry. Behaviour-only.

const deployRow = (page: Page, status: string) =>
  page.locator(
    `[data-testid="deploy-row"][data-stack="web"][data-status="${status}"]`,
  );
const answerChip = (page: Page, chip: string) =>
  page.locator(`[data-testid="answer-chips"] [data-chip="${chip}"]`);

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

  // UAQ2 — the answer chips narrow the log; Esc returns to All.
  test("UAQ2: answer chips narrow the deploy log and Esc selects All again", async ({
    page,
    skipper,
  }) => {
    await rollBackThenRetry(page, skipper);

    await expect(page.locator('[data-testid="answer-chips"]')).toBeVisible();
    await expect(answerChip(page, "all").locator(".sc-count")).toHaveText("3");
    await expect(answerChip(page, "problems").locator(".sc-count")).toHaveText("1");
    await expect(answerChip(page, "live").locator(".sc-count")).toHaveText("2");

    // A chip click from the focused input keeps the chip (blur-before-click trap).
    await page.locator('[data-testid="deploy-filter"]').click();
    await answerChip(page, "problems").click();
    await expect(answerChip(page, "problems")).toHaveAttribute("aria-checked", "true");
    await expect(deployRow(page, "rolled_back")).toBeVisible();
    await expect(deployRow(page, "success").first()).toBeHidden();
    await expect(page.locator("#deploy-filter-count")).toHaveText("1/3");

    // One choice: the arrow keys move it to the next chip.
    await answerChip(page, "problems").focus();
    await page.keyboard.press("ArrowRight");
    await expect(answerChip(page, "live")).toBeFocused();
    await expect(answerChip(page, "live")).toHaveAttribute("aria-checked", "true");
    await expect(answerChip(page, "problems")).toHaveAttribute("aria-checked", "false");
    await expect(deployRow(page, "rolled_back")).toBeHidden();

    await page.keyboard.press("Escape");
    await expect(answerChip(page, "all")).toHaveAttribute("aria-checked", "true");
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

test.describe("Maske AQ: the answer chips beside a failed deploy", () => {
  // The first `up` of the startup run fails: one failed row, one success row.
  test.use({
    startOptions: {
      stacks: ["db", "web"],
      stubEnv: { STUB_DOCKER_FAIL_NTH_UP: "1" },
    },
  });

  const rows = (page: Page) => page.locator('[data-testid="deploy-row"]');
  const row = (page: Page, status: string) =>
    page.locator(`[data-testid="deploy-row"][data-status="${status}"]`);

  async function open(page: Page, skipper: import("../fixtures/harness").Skipper) {
    await page.goto(`${skipper.baseURL}/`);
    await expect(row(page, "failed")).toHaveCount(1);
    await expect(row(page, "success")).toHaveCount(1);
  }

  test("UAQ8: Problems leaves the failed deploy and counts it", async ({ page, skipper }) => {
    await open(page, skipper);

    await expect(answerChip(page, "problems")).toHaveText("Problems 1");
    await answerChip(page, "problems").click();
    await expect(row(page, "failed")).toBeVisible();
    await expect(row(page, "success")).toBeHidden();
  });

  test("UAQ9: a filter without match offers Show all", async ({ page, skipper }) => {
    await open(page, skipper);

    await answerChip(page, "problems").click();
    await page.locator('[data-testid="deploy-filter"]').fill("zzz");
    const empty = page.locator('[data-testid="deploy-filter-empty"]');
    await expect(empty.locator(".empty-main")).toHaveText("Nothing in this filter");
    await expect(empty.locator("[data-empty-action]")).toHaveText("Show all");

    await empty.locator("[data-empty-action]").click();
    await expect(answerChip(page, "all")).toHaveAttribute("aria-checked", "true");
    await expect(page.locator('[data-testid="deploy-filter"]')).toHaveValue("");
    await expect(rows(page).filter({ visible: true })).toHaveCount(2);
    await expect(empty).toBeHidden();
  });

  test("UAQ10: a chip with count 0 is hidden", async ({ page, skipper }) => {
    await open(page, skipper);

    await expect(page.locator('[data-testid="answer-chips"] [data-chip]')).toHaveText([
      "All 2",
      "Problems 1",
      "Live 1",
    ]);
  });

  // Nothing may scroll sideways and nothing may sit past the viewport.
  const overflow = (page: Page) =>
    page.evaluate(() => {
      const root = document.documentElement;
      return {
        page: root.scrollWidth - root.clientWidth,
        past: [...document.querySelectorAll("header *, #deploy-table *")]
          .filter((el) => !el.closest(".sr-only") && el.getClientRects().length > 0)
          .filter((el) => el.getBoundingClientRect().right > root.clientWidth + 0.5)
          .map((el) => el.outerHTML.slice(0, 120)),
      };
    });

  for (const viewport of [
    { width: 320, height: 700 },
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    test(`UAQ11: at ${viewport.width} px the answer chips keep the page from scrolling sideways`, async ({
      page,
      skipper,
    }) => {
      await page.setViewportSize(viewport);
      await open(page, skipper);
      await expect(page.locator('[data-testid="answer-chips"]')).toBeVisible();
      expect(await overflow(page)).toEqual({ page: 0, past: [] });

      await answerChip(page, "problems").click();
      await page.locator('[data-testid="deploy-filter"]').fill("zzz");
      await expect(page.locator('[data-testid="deploy-filter-empty"]')).toBeVisible();
      expect(await overflow(page)).toEqual({ page: 0, past: [] });
    });
  }
});

test.describe("Maske AQ: the answer chips follow the events", () => {
  test.use({ startOptions: { stacks: ["db", "web"] } });

  const rows = (page: Page) => page.locator('[data-testid="deploy-row"]');

  test("UAQ12: a deploy event leaves the scroll position with a chip focused", async ({
    page,
    skipper,
  }) => {
    await page.setViewportSize({ width: 390, height: 240 });
    await page.goto(`${skipper.baseURL}/`);
    await expect(rows(page)).toHaveCount(2);
    // Scroll anchoring would move scrollY for the new row by itself.
    await page.evaluate(() => {
      document.documentElement.style.overflowAnchor = "none";
      document.body.style.overflowAnchor = "none";
    });
    await answerChip(page, "all").click();
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    await expect(answerChip(page, "all")).not.toBeInViewport();
    const before = await page.evaluate(() => window.scrollY);
    expect(before).toBeGreaterThan(0);

    skipper.setStackImage("web", "1.26");
    expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
    await expect(answerChip(page, "live")).toHaveText("Live 3");

    expect(await page.evaluate(() => window.scrollY)).toBe(before);
    await expect(answerChip(page, "all")).toBeFocused();
  });

  test("UAQ13: a drained queued row leaves the Waiting chip and its note", async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(rows(page)).toHaveCount(2);
    expect(await skipper.postAutosync("", false)).toBe(200);
    skipper.setStackImage("web", "1.26");
    expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
    await expect(answerChip(page, "waiting")).toHaveText("Waiting 1");
    await answerChip(page, "waiting").click();

    skipper.revertLastCommit();
    expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);

    await expect(answerChip(page, "waiting")).toHaveText("Waiting 0");
    await expect(answerChip(page, "all")).toHaveText("All 2");
    await expect(
      page.locator('[data-testid="deploy-filter-empty"] .empty-main'),
    ).toHaveText("Nothing in this filter");
  });
});

