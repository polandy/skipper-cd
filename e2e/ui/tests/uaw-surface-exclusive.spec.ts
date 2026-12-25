import { test, expect } from "../fixtures/test";
import type { Page } from "@playwright/test";
import { openAutosync } from '../fixtures/more';

// Maske AW: one open header pop-out at a time. See docs/dev/e2e-tests.md §4.50.
// Drawers and popovers share one anchor under the header; sibling to Maske L (deploy row panels). Behaviour-only.

const autosyncBtn = (page: Page) =>
  page.locator('[data-testid="autosync-btn"]');
const autosyncDrawer = (page: Page) =>
  page.locator('[data-testid="autosync-drawer"]');
const beacon = (page: Page) => page.locator('[data-testid="health-beacon"]');
const beaconPop = (page: Page) =>
  page.locator('[data-testid="health-beacon-pop"]');
const hostsBtn = (page: Page) => page.locator('[data-testid="hosts-btn"]');
const hostsDrawer = (page: Page) =>
  page.locator('[data-testid="hosts-drawer"]');

// UAW1/UAW2 — beacon vs drawer, both directions. The beacon's click stops propagation, so the surface itself must close the drawer.
test.describe("UAW1: the beacon popover and a drawer never sit open together", () => {
  test.use({
    startOptions: {
      stacks: ["web", "api"],
      healthPoll: 1,
      initialHealth: {
        web: [{ Service: "app", State: "running", Health: "healthy" }],
        api: [{ Service: "app", State: "running", Health: "unhealthy" }],
      },
    },
  });

  test("opening the beacon popover closes an open drawer", async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(beacon(page)).toBeVisible();

    await openAutosync(page);
    await expect(autosyncDrawer(page)).toHaveClass(/\bopen\b/);
    await expect(autosyncBtn(page)).toHaveAttribute("aria-expanded", "true");

    await beacon(page).click();

    // The requested popover shows; the drawer has closed and dropped aria-expanded.
    await expect(beaconPop(page)).toBeVisible();
    await expect(beacon(page)).toHaveAttribute("aria-expanded", "true");
    await expect(autosyncDrawer(page)).not.toHaveClass(/\bopen\b/);
    await expect(autosyncBtn(page)).toHaveAttribute("aria-expanded", "false");
  });

  test("UAW2: opening a drawer closes the beacon popover", async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(beacon(page)).toBeVisible();

    await beacon(page).click();
    await expect(beaconPop(page)).toBeVisible();

    await openAutosync(page);

    await expect(autosyncDrawer(page)).toHaveClass(/\bopen\b/);
    await expect(beaconPop(page)).toBeHidden();
    await expect(beacon(page)).toHaveAttribute("aria-expanded", "false");
  });
});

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
