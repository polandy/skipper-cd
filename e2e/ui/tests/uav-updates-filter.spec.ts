import { test, expect } from "../fixtures/test";
import type { Page } from "@playwright/test";

// Maske AV: the Stacks view's updates filter (ADR-0054). See docs/dev/e2e-tests.md §4.49.
// Fleet-level surface over the per-chip `⇡` marker (Maske AO): the header badge counting STACKS and the `Has update` chip; `monitoring` updates a NON-lead service, which UAV4 guards.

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

const badge = (page: Page) => page.locator('[data-testid="update-badge"]');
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

// The badge's final count (an SSE republish after the startup deploys) is the positive signal every case rests on.
async function openWithBadge(page: Page, baseURL: string): Promise<void> {
  await page.goto(`${baseURL}/`);
  await expect(badge(page)).toBeVisible();
  await expect(page.locator('[data-testid="update-badge-count"]')).toHaveText(
    "2",
  );
}

// UAV1 — the badge counts STACKS, not services, and says so in words.
test("UAV1: the header badge counts the stacks an update is waiting on", async ({
  page,
  skipper,
}) => {
  await openWithBadge(page, skipper.baseURL);
  // monitoring contributes one (only one service updates), gitea one, plain none.
  await expect(badge(page)).toHaveAttribute(
    "aria-label",
    "2 stacks have an update available",
  );
  await expect(badge(page)).toHaveAttribute(
    "title",
    "2 stacks have an update available",
  );
});

// UAV2 — activating it lands on exactly the stacks the count promised.
test("UAV2: the badge opens the Stacks view filtered to the stacks with updates", async ({
  page,
  skipper,
}) => {
  await openWithBadge(page, skipper.baseURL);
  await badge(page).click();
  await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
  await expect(filterWrap(page)).toBeVisible();
  await expect(chip(page)).toHaveAttribute("aria-checked", "true");
  await expect(chip(page).locator(".sc-count")).toHaveText("2");
  await expect(rows(page)).toHaveCount(2);
  await expect(row(page, "gitea")).not.toHaveClass(/filtered-out/);
  await expect(row(page, "monitoring")).not.toHaveClass(/filtered-out/);
  // The control stack is hidden BY the filter; the unfiltered count is the positive signal.
  await expect(row(page, "plain")).toHaveClass(/filtered-out/);
  await expect(page.locator('[data-testid="roster-filter-count"]')).toHaveText(
    "Showing 2 of 3 stacks",
  );
});

// UAV3 — the way out is the same control as the way in; the search field stays.
test("UAV3: a second activation clears the filter and keeps the search field", async ({
  page,
  skipper,
}) => {
  await openWithBadge(page, skipper.baseURL);
  await badge(page).click();
  await expect(rows(page)).toHaveCount(2);
  await badge(page).click();
  await expect(rows(page)).toHaveCount(3); // every stack is back
  await expect(filterWrap(page)).toBeVisible();
  await expect(allChip(page)).toHaveAttribute("aria-checked", "true");
  await expect(page.locator('[data-testid="roster-filter-count"]')).toHaveText(
    "",
  );
});

// UAV4 — the count is findable on the list: `monitoring` once showed `2 services` and no marker.
test("UAV4: every row the filter leaves standing carries a visible update marker", async ({
  page,
  skipper,
}) => {
  await openWithBadge(page, skipper.baseURL);
  await badge(page).click();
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
  await openWithBadge(page, skipper.baseURL);
  await badge(page).click();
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

// UAV6 — the chip stands on its own: the field focused by the search trigger, the chip toggled by
// hand, with the badge tracking the same state.
test("UAV6: the chip works from the search trigger, and the badge follows its state", async ({
  page,
  skipper,
}) => {
  await openWithBadge(page, skipper.baseURL);
  await page
    .locator('[data-testid="view-toggle"] button[data-view="stacks"]')
    .click();
  await expect(page.locator('[data-testid="stacks-view"]')).toBeVisible();
  await page.locator('[data-testid="stack-search-btn"]').click();
  await expect(page.locator('[data-testid="roster-filter"]')).toBeFocused();
  await expect(chip(page)).toHaveAttribute("aria-checked", "false");
  await expect(rows(page)).toHaveCount(3); // nothing narrowed yet

  await chip(page).click();
  await expect(rows(page)).toHaveCount(2);
  await expect(badge(page)).toHaveClass(/active/); // its own preset now stands

  // The lit state means the roster is the list the badge points at, so it goes out over a roster-less view and returns.
  await page
    .locator('[data-testid="view-toggle"] button[data-view="deploys"]')
    .click();
  await expect(page.locator('[data-testid="stacks-view"]')).toBeHidden();
  await expect(badge(page)).not.toHaveClass(/active/);
  await page
    .locator('[data-testid="view-toggle"] button[data-view="stacks"]')
    .click();
  await expect(badge(page)).toHaveClass(/active/);
  await expect(rows(page)).toHaveCount(2); // the narrowing survived the round trip

  await allChip(page).click(); // the chips are one choice: All is the way out
  await expect(rows(page)).toHaveCount(3);
  await expect(badge(page)).not.toHaveClass(/active/);
});

// UAV7 — at zero the badge is gone: its `display` beats UA `[hidden]`, so CSS must hide it (it once cost 200 px of the dark baseline). Own instance.
test.describe("with no update check running", () => {
  test.use({ startOptions: { stacks: ["web"], healthPoll: 1 } });

  test("UAV7: the badge occupies no space when nothing has an update", async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    // Positive signal: the header is rendered, so the badge's absence is a decision.
    await expect(page.locator('[data-testid="view-toggle"]')).toBeVisible();
    await expect(badge(page)).toBeHidden();
    await expect(badge(page)).toHaveJSProperty("offsetWidth", 0);
    // The chip row stands, without the update chip.
    await expect(allChip(page)).toHaveCount(1);
    await expect(
      page.locator('[data-testid="roster-update-chip"]'),
    ).toHaveCount(0);
  });
});
