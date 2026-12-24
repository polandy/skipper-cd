import { test, expect } from "../fixtures/test";
import type { Page } from "@playwright/test";
import type { OrphanContainer } from "../fixtures/harness";

// Maske AT: a removed stack yields one removed row while its containers surface as orphans (ADR-0036).
// See docs/dev/e2e-tests.md §4.17. Discovery mode, health poll on (orphan detection rides it). Behaviour-only.

test.use({
  startOptions: { stacks: ["web", "blog"], discovery: {}, healthPoll: 1 },
});

const removedRow = (p: Page, stack: string) =>
  p.locator(
    `[data-testid="deploy-row"][data-stack="${stack}"][data-status="removed"]`,
  );
const section = (p: Page) => p.locator('[data-testid="orphans"]');
const orphan = (p: Page, project: string) =>
  p.locator(`[data-testid="orphan-item"][data-project="${project}"]`);

// The removed stack's leftover containers plus the surviving stack's (managed, so excluded).
function listingAfterRemoval(base: string): OrphanContainer[] {
  return [
    {
      project: "web",
      workingDir: `${base}/web`,
      name: "web-1",
      service: "app",
      image: "nginx:1.25",
      state: "running",
      status: "Up 4 minutes",
    },
    {
      project: "blog",
      workingDir: `${base}/blog`,
      name: "blog-app-1",
      service: "app",
      image: "nginx:1.25",
      state: "running",
      status: "Up 4 minutes",
    },
  ];
}

// UAT1 — the removal is its own row and its leftover containers surface without a click.
test("UAT1: a removed stack lands in the deploy history and shows in the Stacks orphans group", async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);
  await expect(section(page)).not.toHaveClass(/\bshown\b/);

  skipper.removeStack("blog");
  skipper.setOrphans(listingAfterRemoval(skipper.stacksBaseDir));
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);

  const row = removedRow(page, "blog");
  await expect(row).toHaveCount(1);
  await expect(row.locator('[data-testid="status-badge"]')).toHaveText(
    "removed",
  );
  await expect(row.locator(".stack-name")).toHaveText("blog");

  // The orphan surfaces in the Stacks view and the group is unfolded.
  await page
    .locator('[data-testid="view-toggle"] button[data-view="stacks"]')
    .click();
  await expect(section(page)).toHaveClass(/\bshown\b/);
  await expect(
    page.locator('[data-testid="orphans-head"]'),
  ).toHaveAttribute("aria-expanded", "true");
  await expect(orphan(page, "blog")).toHaveAttribute("data-class", "orphaned");
  await expect(orphan(page, "web")).toHaveCount(0); // still managed
});

// UAT2 — the removal is announced once, not per reconcile tick.
test("UAT2: the removal is recorded once, not on every later sync", async ({
  page,
  skipper,
}) => {
  await page.goto(`${skipper.baseURL}/`);

  skipper.removeStack("blog");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(removedRow(page, "blog")).toHaveCount(1);

  // A second push changing the surviving stack: its success row (2 total) is the positive signal the run re-evaluated the set.
  skipper.setStackImage("web", "1.26");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(
    page.locator(
      '[data-testid="deploy-row"][data-stack="web"][data-status="success"]',
    ),
  ).toHaveCount(2);

  await expect(removedRow(page, "blog")).toHaveCount(1);
});
