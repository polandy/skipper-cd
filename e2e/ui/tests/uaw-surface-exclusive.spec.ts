import { test, expect } from "../fixtures/test";
import type { Page } from "@playwright/test";
import { openAutosync } from '../fixtures/more';

// Maske AW: one open header pop-out at a time. See docs/dev/e2e-tests.md §4.50.
// Drawers and popovers share one anchor under the header; sibling to Maske L (deploy row panels). Behaviour-only.

const autosyncBtn = (page: Page) =>
  page.locator('[data-testid="autosync-btn"]');
const autosyncDrawer = (page: Page) =>
  page.locator('[data-testid="autosync-drawer"]');
const hostsBtn = (page: Page) => page.locator('[data-testid="hosts-btn"]');
const hostsDrawer = (page: Page) =>
  page.locator('[data-testid="hosts-drawer"]');

// UAW3 — the two header drawers against each other, both orders.
test.describe("UAW3: the hosts and autosync drawers never sit open together", () => {
  const hostB = {
    name: "host-b",
    snapshot: {
      stacks: {
        roster: [
          {
            name: "gitea",
            disabled: false,
            last_status: "success",
            last_at: new Date().toISOString(),
            last_commit: "aaa1111",
          },
        ],
        disabled: [],
      },
      health: { stacks: {} },
      app_links: { stacks: {} },
    },
    audit: [],
  };

  test.use({
    startOptions: {
      stacks: ["api", "web"],
      hostName: "host-a",
      peers: [hostB],
    },
  });

  test("whichever drawer opens second replaces the first", async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);

    await hostsBtn(page).click();
    await expect(hostsDrawer(page)).toHaveClass(/\bopen\b/);
    await openAutosync(page);
    await expect(autosyncDrawer(page)).toHaveClass(/\bopen\b/);
    await expect(hostsDrawer(page)).not.toHaveClass(/\bopen\b/);
    await expect(hostsBtn(page)).toHaveAttribute("aria-expanded", "false");

    await hostsBtn(page).click();
    await expect(hostsDrawer(page)).toHaveClass(/\bopen\b/);
    await expect(autosyncDrawer(page)).not.toHaveClass(/\bopen\b/);
    await expect(autosyncBtn(page)).toHaveAttribute("aria-expanded", "false");
  });
});
