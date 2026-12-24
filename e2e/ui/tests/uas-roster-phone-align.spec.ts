import { test, expect } from "../fixtures/test";
import type { Page } from "@playwright/test";

// Maske AS: rows line up on a phone (2026-08-10). See docs/dev/e2e-tests.md §4.46.
// A wide `auto` status track squeezed the version cell; two-line row per UI_SPEC Responsive — phone: UAS1 right edge, UAS2 version width, UAS3 long chip, UAS4 Deploys row, UAS5 no entrance replay. Behaviour-only.

const PHONE = { width: 448, height: 900 }; // Pixel 9 Pro, portrait

const rosterRow = (page: Page, stack: string) =>
  page.locator(`[data-testid="roster-row"][data-stack="${stack}"]`);

// Rect of a locator that must exist, so a miss fails as "not visible", not a boundingBox timeout.
async function rect(loc: ReturnType<Page["locator"]>) {
  await expect(loc).toBeVisible();
  const box = await loc.boundingBox();
  expect(box).not.toBeNull();
  return box!;
}

type Box = { x: number; y: number; width: number; height: number };

// Rects of a row and its parts ('' is the row), read in one page task: a rebuild between calls would mix rows.
async function rowRects(
  page: Page,
  stack: string,
  parts: string[],
): Promise<Box[]> {
  await expect(rosterRow(page, stack)).toBeVisible();
  return page.evaluate(
    ([rowSel, sels]) => {
      const row = document.querySelector(rowSel);
      if (!row) throw new Error(`no ${rowSel}`);
      return sels.map((sel) => {
        const el = sel ? row.querySelector(sel) : row;
        if (!el) throw new Error(`no ${sel} in ${rowSel}`);
        const r = el.getBoundingClientRect();
        return { x: r.x, y: r.y, width: r.width, height: r.height };
      });
    },
    [`[data-testid="roster-row"][data-stack="${stack}"]`, parts] as const,
  );
}

async function openStacksView(page: Page): Promise<void> {
  await page
    .locator('[data-testid="view-toggle"] button[data-view="stacks"]')
    .click();
  await expect(
    page.locator('[data-testid="roster-row"]').first(),
  ).toBeVisible();
}

// Leaves a papered-over incident: startup success, rollback (STUB_DOCKER_FAIL_NTH_UP=2), successful retry.
async function rollBackThenRetry(
  page: Page,
  skipper: import("../fixtures/harness").Skipper,
): Promise<void> {
  const deployRow = (status: string) =>
    page.locator(
      `[data-testid="deploy-row"][data-stack="web"][data-status="${status}"]`,
    );
  await page.goto(`${skipper.baseURL}/`);
  await expect(deployRow("success")).toHaveCount(1);
  skipper.setStackImage("web", "1.26");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(deployRow("rolled_back")).toHaveCount(1);
  skipper.setStackImage("web", "1.27");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(deployRow("success")).toHaveCount(2);

  await openStacksView(page);
  await expect(
    rosterRow(page, "web").locator('[data-testid="status-badge"]'),
  ).toHaveAttribute("data-status", "success");
}

test.describe("Maske AS: the Stacks row lines up on a phone", () => {
  test.use({
    viewport: PHONE,
    startOptions: {
      stacks: ["web"],
      stubEnv: { STUB_DOCKER_FAIL_NTH_UP: "2" },
      // The status cell is a column only when fully lit: health seeds the pill, the running image the version chip.
      healthPoll: 1,
      initialHealth: {
        web: [
          {
            Service: "web",
            Image:
              "ghcr.io/acme/web-application-server:30.0.2-alpine-hardened-build-2026",
            State: "running",
            Health: "healthy",
          },
        ],
      },
    },
  });

  // UAS1 — the state word (line one) and the last deploy's time (line two) share one right edge.
  test("UAS1: state word and last deploy share the row right edge", async ({
    page,
    skipper,
  }) => {
    await rollBackThenRetry(page, skipper);
    await expect(
      rosterRow(page, "web").locator('[data-testid="health-pill"]'),
    ).toBeVisible();
    const [state, when, pill] = await rowRects(page, "web", [
      ".roster-state",
      ".roster-when",
      '[data-testid="health-pill"]',
    ]);

    expect(when.y).toBeGreaterThanOrEqual(state.y + state.height);
    expect(pill.y).toBeGreaterThanOrEqual(state.y + state.height);
    expect(
      Math.abs(state.x + state.width - (when.x + when.width)),
    ).toBeLessThanOrEqual(1);
  });

  // UAS2 — the version keeps a real width on line two; badge and SHA are left to the detail.
  test("UAS2: the version cell keeps its width beside the last deploy", async ({
    page,
    skipper,
  }) => {
    await rollBackThenRetry(page, skipper);
    const row = rosterRow(page, "web");

    await expect(row.locator(".col-version")).toBeVisible();
    const [version, when, rowBox] = await rowRects(page, "web", [
      ".col-version",
      ".roster-when",
      "",
    ]);

    expect(version.width).toBeGreaterThan(60);
    expect(version.x + version.width).toBeLessThanOrEqual(when.x);
    // Same line: the time's vertical centre falls inside the version cell.
    const mid = when.y + when.height / 2;
    expect(mid).toBeGreaterThan(version.y);
    expect(mid).toBeLessThan(version.y + version.height);
    expect(version.y + version.height).toBeLessThanOrEqual(
      rowBox.y + rowBox.height,
    );
    await expect(row.locator(".roster-sha")).toBeHidden();
    await expect(row.locator('[data-testid="status-badge"]')).toBeHidden();
  });

  // UAS4 — the Deploys row gets the same edge (the views share one look, ui-design-concept.md).
  test("UAS4: the deploy row status cell shares the same right edge", async ({
    page,
    skipper,
  }) => {
    await rollBackThenRetry(page, skipper);
    await page
      .locator('[data-testid="view-toggle"] button[data-view="deploys"]')
      .click();

    const row = page
      .locator(
        '[data-testid="deploy-row"][data-stack="web"][data-status="success"]',
      )
      .first();
    // The row's entrance scales it, so badge and time read mid-run land on different frames.
    await expect(row).not.toHaveClass(/\bnew-row\b/);
    const status = await rect(row.locator(".status-cell"));
    const time = await rect(row.locator('[data-testid="time-cell"]'));
    expect(status.y).toBeGreaterThanOrEqual(time.y + time.height);
    expect(
      Math.abs(time.x + time.width - (status.x + status.width)),
    ).toBeLessThanOrEqual(1);
  });

  // UAS5 — a live row's entrance plays once; a row mid-entrance has no stable geometry (UAS4's flake).
  test("UAS5: returning to the Deploys view does not replay a row's entrance", async ({
    page,
    skipper,
  }) => {
    await rollBackThenRetry(page, skipper);
    await page
      .locator('[data-testid="view-toggle"] button[data-view="deploys"]')
      .click();

    const rows = page.locator('[data-testid="deploy-row"][data-stack="web"]');
    expect(await rows.count()).toBeGreaterThan(1);
    for (const row of await rows.all()) {
      await expect(row).not.toHaveClass(/\bnew-row\b/);
      expect(await row.evaluate((el) => el.getAnimations().length)).toBe(0);
    }
  });
});

// UAS3 — a too-long version chip ellipsises its service label, never the change; driven in the narrow Deploys column.
test.describe("Maske AS: a long version chip keeps its change whole", () => {
  const LONG_SERVICE = "web-application-server";
  const LONG_TAG = "30.0.2-alpine-hardened-build";

  test.use({
    viewport: PHONE,
    startOptions: {
      stacks: ["web"],
      initialCompose: {
        web: `services:\n  ${LONG_SERVICE}:\n    image: ghcr.io/acme/${LONG_SERVICE}:${LONG_TAG}\n`,
      },
    },
  });

  test("UAS3: the label gives way and the change tokens stay on one line", async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(
      page.locator(
        '[data-testid="deploy-row"][data-stack="web"][data-status="success"]',
      ),
    ).toHaveCount(1);

    skipper.setStackImage("web", "30.0.3-alpine-hardened-build");
    expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);

    // The bump row by what it shows, not by position: the startup row's chip has no old tag.
    const bumpRow = page
      .locator(
        '[data-testid="deploy-row"][data-stack="web"][data-status="success"]',
      )
      .filter({ has: page.locator(".tag-delta .td-old") });
    await expect(bumpRow).toHaveCount(1);
    const chip = bumpRow.locator(".tag-delta");
    await expect(chip).toBeVisible();

    const box = await rect(chip);
    const group = await rect(chip.locator(".td-val"));
    const label = chip.locator(".td-svc");

    // Positive signal: the label really is clipped, else the assertions hold trivially.
    expect(
      await label.evaluate((el) => el.scrollWidth > el.clientWidth),
    ).toBe(true);

    expect(box.height).toBeLessThan(group.height * 1.5);
    expect(group.x + group.width).toBeLessThanOrEqual(box.x + box.width + 1);
    const tops = await chip
      .locator(".td-val > *")
      .evaluateAll((els) =>
        els.map((e) => Math.round(e.getBoundingClientRect().top)),
      );
    expect(tops.length).toBeGreaterThan(1);
    expect(new Set(tops).size).toBe(1);
  });
});
