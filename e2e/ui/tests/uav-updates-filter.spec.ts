import { test, expect } from "../fixtures/test";
import type { Page } from "@playwright/test";

// Maske AV: the Stacks view's updates filter (ADR-0054). See docs/dev/e2e-tests.md §4.49.
// Fleet-level surface over the per-chip `⇡` marker (Maske AO): the `Has update` chip; `monitoring` updates a NON-lead service, which UAV4 guards.

const UPSTREAM_DIGEST =
  "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";

test.use({
  startOptions: {
    stacks: ["gitea", "monitoring", "plain"],
    healthPoll: 1,
    initialCompose: {
      gitea:
        "services:\n  server:\n    image: {{registry}}/gitea/gitea:1.22.3\n",
      monitoring:
        "services:\n  prometheus:\n    image: {{registry}}/prom/prometheus:v3.1.0\n" +
        "  grafana:\n    image: {{registry}}/grafana/grafana:11.6.0\n",
      plain: "services:\n  app:\n    image: {{registry}}/plain:1.0.0\n",
    },
    initialHealth: {
      gitea: [
        {
          Service: "server",
          Name: "gitea-server-1",
          Image: "{{registry}}/gitea/gitea:1.22.3",
          State: "running",
          Health: "healthy",
        },
      ],
      monitoring: [
        {
          Service: "prometheus",
          Name: "monitoring-prometheus-1",
          Image: "{{registry}}/prom/prometheus:v3.1.0",
          State: "running",
          Health: "healthy",
        },
        {
          Service: "grafana",
          Name: "monitoring-grafana-1",
          Image: "{{registry}}/grafana/grafana:11.6.0",
          State: "running",
          Health: "healthy",
        },
      ],
      plain: [
        {
          Service: "app",
          Name: "plain-app-1",
          Image: "{{registry}}/plain:1.0.0",
          State: "running",
          Health: "healthy",
        },
      ],
    },
    updateCheck: {
      tags: {
        // The lead service updates — the row chip stays on it.
        "gitea/gitea": ["1.21.0", "1.22.3", "1.22.6", "latest"],
        // A NON-lead service updates: the row names neither service, so it needs the non-lead marker.
        "grafana/grafana": ["11.6.0", "11.7.1"],
        "prom/prometheus": ["v3.1.0"],
        // Current: the control stack the filter must hide.
        plain: ["1.0.0"],
      },
      digest: UPSTREAM_DIGEST,
      repoDigests: {
        "{{registry}}/prom/prometheus:v3.1.0": [
          `{{registry}}/prom/prometheus@${UPSTREAM_DIGEST}`,
        ],
        "{{registry}}/plain:1.0.0": [`{{registry}}/plain@${UPSTREAM_DIGEST}`],
      },
    },
  },
});

const chip = (page: Page) => page.locator('[data-testid="roster-update-chip"]');
const allChip = (page: Page) =>
  page.locator('[data-testid="roster-chips"] [data-chip="all"]');
const emptyLine = (page: Page, cls: string) =>
  page.locator(`[data-testid="roster-filter-empty"] .${cls}`);
const filterWrap = (page: Page) =>
  page.locator('[data-testid="roster-filter-wrap"]');
const rows = (page: Page) =>
  page.locator('[data-testid="roster-row"]:not(.filtered-out)');
const row = (page: Page, stack: string) =>
  page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);

// The chip's final count (an SSE republish after the startup deploys) is the positive signal every case rests on.
async function openFiltered(page: Page, baseURL: string): Promise<void> {
  await page.goto(`${baseURL}/`);
  await page
    .locator('[data-testid="view-toggle"] button[data-view="stacks"]')
    .click();
  await expect(chip(page).locator(".sc-count")).toHaveText("2");
  await chip(page).click();
}

// UAV4 — the count is findable on the list: `monitoring` once showed `2 services` and no marker.
test("UAV4: every row the filter leaves standing carries a visible update marker", async ({
  page,
  skipper,
}) => {
  await openFiltered(page, skipper.baseURL);
  await expect(rows(page)).toHaveCount(2);
  await expect(rows(page).locator('[data-testid="stack-update"]')).toHaveCount(2);
  // The lead service keeps the cell when the lead is the one updating…
  const gitea = row(page, "gitea").locator('[data-testid="roster-version"]');
  await expect(gitea.locator(".td-svc")).toHaveText("server");
  await expect(row(page, "gitea").getByTestId("stack-update")).toHaveText("patch 1.22.6");
  // …and off the lead when the update sits elsewhere (else the cell reads "2 services").
  const mon = row(page, "monitoring").locator('[data-testid="roster-version"]');
  await expect(mon.locator(".td-svc")).toHaveText("grafana");
  await expect(row(page, "monitoring").getByTestId("stack-update")).toHaveText("minor 11.7.1");
  await expect(mon.locator(".ver-count")).toHaveText("+1");
});

// UAV5 — the chip and the query narrow independently, and Esc clears
// both before it leaves the field.
test("UAV5: the chip combines with the name query, and Esc clears both", async ({
  page,
  skipper,
}) => {
  await openFiltered(page, skipper.baseURL);
  await expect(rows(page)).toHaveCount(2);

  const input = page.locator('[data-testid="roster-filter"]');
  await input.fill("mon");
  await expect(rows(page)).toHaveCount(1);
  await expect(row(page, "monitoring")).not.toHaveClass(/filtered-out/);
  await expect(page.locator('[data-testid="roster-filter-count"]')).toHaveText(
    "Showing 1 of 3 stacks",
  );

  // A query no updated stack matches empties the list; the note names the combination.
  await input.fill("plain");
  await expect(rows(page)).toHaveCount(0);
  await expect(emptyLine(page, "empty-main")).toHaveText("No stack matches.");
  await expect(emptyLine(page, "empty-sub")).toHaveText(
    "Nothing fits “plain” in this filter. The search looks at names, images, versions and commits.",
  );

  await input.press("Escape"); // first press clears query AND chip
  await expect(rows(page)).toHaveCount(3);
  await expect(chip(page)).toHaveAttribute("aria-checked", "false");
  await expect(input).toBeFocused();
  await input.press("Escape"); // second press leaves the field
  await expect(input).not.toBeFocused();
  await expect(filterWrap(page)).toBeVisible();
});
