import { test, expect } from "../fixtures/test";
import type { Page } from "@playwright/test";

// Maske AZ: a held change and its retry on the Stacks view (ADR-0062). See docs/dev/e2e-tests.md §4.53.
// STUB_DOCKER_FAIL_NTH_UP=2: up#1 startup ok, up#2 fails, up#3 rollback ok, retry is up#4. A revert converges with a plain up, which is up#4 in the revert cases (ADR-0068; the keep-hold case fails it via =2,4); a failing post_deploy hook holds too (UAZ5). Behaviour-only.

const stacksBtn = (page: Page) =>
  page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const deployRow = (page: Page, status: string) =>
  page.locator(
    `[data-testid="deploy-row"][data-stack="web"][data-status="${status}"]`,
  );
const rosterRow = (page: Page) =>
  page.locator('[data-testid="roster-row"][data-stack="web"]');
const heldChip = (page: Page) =>
  rosterRow(page).locator('[data-testid="held-chip"]');
// The retry lives in the open detail panel's verdict line.
const retryBtn = (page: Page) =>
  page.locator(
    '[data-testid="detail-panel"][data-stack="web"] [data-testid="retry-btn"]',
  );
const retryMsg = (page: Page) =>
  page.locator(
    '[data-testid="detail-panel"][data-stack="web"] [data-testid="retry-msg"]',
  );

const dialog = (page: Page) => page.locator('[data-testid="confirm-dialog"]');
const confirmOk = (page: Page) => page.locator('[data-testid="confirm-ok"]');
const confirmCancel = (page: Page) =>
  page.locator('[data-testid="confirm-cancel"]');

// Drives the rollback and opens the Stacks view on the held row.
async function holdAChange(
  page: Page,
  skipper: import("../fixtures/harness").Skipper,
) {
  await page.goto(`${skipper.baseURL}/`);
  await expect(deployRow(page, "success")).toHaveCount(1); // startup settled
  skipper.setStackImage("web", "1.26");
  expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
  await expect(deployRow(page, "rolled_back")).toHaveCount(1);
  await stacksBtn(page).click();
  // The hold is published with the run's roster snapshot, after the event.
  await expect(heldChip(page)).toBeVisible();
  await rosterRow(page).click(); // open the detail panel carrying the retry
}

test.describe("Maske AZ: held change", () => {
  test.use({
    startOptions: {
      stacks: ["web"],
      stubEnv: { STUB_DOCKER_FAIL_NTH_UP: "2" },
    },
  });

  // UAZ1 — the chip explains the hold; retry deploys once more and the next snapshot drops the chip.
  test("UAZ1: the held chip names the failure and retry releases it", async ({
    page,
    skipper,
  }) => {
    await holdAChange(page, skipper);

    await expect(heldChip(page)).toHaveText("held");
    await expect(heldChip(page)).toHaveAttribute(
      "title",
      /rolled back .*not retried until a new commit changes web\.$/,
    );
    await expect(retryBtn(page)).toBeEnabled();

    await retryBtn(page).click();
    await confirmOk(page).click();

    await expect(heldChip(page)).toHaveCount(0);
    await expect(retryBtn(page)).toHaveCount(0);
    await expect(
      rosterRow(page).locator('[data-testid="status-badge"]'),
    ).toHaveText("success");
    await page
      .locator('[data-testid="view-toggle"] button[data-view="deploys"]')
      .click();
    await expect(deployRow(page, "success")).toHaveCount(2);
  });

  // UAZ2 — a refused retry shows its reason and re-enables the button; the announcement is the positive signal.
  test("UAZ2: a refused retry shows why and re-enables the button", async ({
    page,
    skipper,
  }) => {
    await holdAChange(page, skipper);

    await page.route("**/api/stacks/web/retry", (route) =>
      route.fulfill({
        status: 409,
        contentType: "text/plain; charset=utf-8",
        body: "stack web has no held change to retry",
      }),
    );
    const refused = page.waitForEvent("console", (m) =>
      m.text().includes("retry: refused for web"),
    );
    // The announcer speaks only once the replay gate opened.
    await expect(page.locator('[data-testid="a11y-announce"]')).toHaveAttribute("data-announce-ready", "1");
    await retryBtn(page).click();
    await confirmOk(page).click();
    const msg = await refused;
    expect(msg.text()).toContain("409");

    await expect(retryBtn(page)).toBeEnabled();
    await expect(retryBtn(page)).toHaveText("Retry once…");
    await expect(retryMsg(page)).toHaveText(
      "Retry refused: stack web has no held change to retry.",
    );
    // The line is no live region of its own (one notice region, S10); the announcer voices the refusal.
    await expect(retryMsg(page)).not.toHaveAttribute("role", /./);
    await expect(page.locator('[data-testid="a11y-announce"]')).toHaveText(
      "Retry refused: stack web has no held change to retry.",
    );
    await expect(heldChip(page)).toBeVisible();
    const notes = (
      await page.evaluate(
        () => (window as { __uiNotes?: string[] }).__uiNotes ?? [],
      )
    ).join("\n");
    expect(notes).toContain("retry: requesting web");
  });

  // UAZ15 — a retried stack that stays held can republish an unchanged snapshot; it still ends the busy state.
  test("UAZ15: an unchanged stacks snapshot re-enables a requested retry", async ({
    page,
    skipper,
  }) => {
    await holdAChange(page, skipper);
    await page.route("**/api/stacks/web/retry", (route) =>
      route.fulfill({ status: 202, contentType: "application/json", body: '{"stack":"web"}' }),
    );
    await retryBtn(page).click();
    await confirmOk(page).click();
    await expect(retryBtn(page)).toHaveText("Retrying…");

    // Already on: republishes the snapshots without changing any of them.
    expect(await skipper.postAutosync("web", true)).toBe(200);

    await expect(retryBtn(page)).toHaveText("Retry once…");
    await expect(retryBtn(page)).toBeEnabled();
  });

  // UAZ6 — the deploy detail carries the same retry while the hold stands, and drops the sentence once it is released.
  test("UAZ6: the deploy detail offers the retry and drops the sentence once released", async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(deployRow(page, "success")).toHaveCount(1);
    skipper.setStackImage("web", "1.26");
    expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
    await deployRow(page, "rolled_back").click();

    const panel = page.locator(
      '[data-testid="detail-panel"][data-kind="deploy"][data-stack="web"]',
    );
    const verdict = panel.locator('[data-testid="detail-verdict"]');
    await expect(verdict).toContainText("one retry releases it");
    await expect(panel.locator('[data-testid="retry-btn"]')).toBeEnabled();

    await panel.locator('[data-testid="retry-btn"]').click();
    await confirmOk(page).click();

    await expect(panel.locator('[data-testid="retry-btn"]')).toHaveCount(0);
    await expect(verdict).toContainText("The previous version is running");
    await expect(verdict).not.toContainText("releases it");
  });
});

test.describe("Maske AZ: the retry asks first", () => {
  test.use({
    startOptions: {
      stacks: ["web"],
      stubEnv: { STUB_DOCKER_FAIL_NTH_UP: "2" },
    },
  });

  // UAZ8 — the dialog says which commit runs, what runs before and what a second failure does.
  test("UAZ8: the dialog names the commit and the policy", async ({
    page,
    skipper,
  }) => {
    await holdAChange(page, skipper);
    const held = page.locator(
      '[data-testid="detail-panel"] [data-testid="stack-verdict"]',
    );
    const commit = /\(commit ([0-9a-f]{7})\)/.exec(await held.innerText())![1];

    await retryBtn(page).click();

    await expect(dialog(page)).toBeVisible();
    await expect(dialog(page).locator("h2")).toHaveText("Retry web once?");
    await expect(dialog(page).locator("p")).toHaveText(
      `skipper deploys commit ${commit} to web again, exactly as it is in Git.`,
    );
    await expect(dialog(page).locator("li")).toHaveText([
      "Nothing runs before the deploy: this stack has no pre_deploy hook, so no backup is taken.",
      "If it fails again, skipper puts the old version back and holds the change again.",
      "It cannot be undone from here. To go back, revert the commit in Git.",
    ]);
    await expect(confirmOk(page)).toHaveText("Retry once");
    await expect(confirmCancel(page)).toBeFocused();
  });

  // UAZ9 — the one recorded POST after the confirm proves the recorder saw nothing on cancel.
  test("UAZ9: Cancel sends nothing", async ({ page, skipper }) => {
    const sent: string[] = [];
    page.on("request", (r) => {
      if (r.url().includes("/api/stacks/")) sent.push(r.method());
    });
    await holdAChange(page, skipper);

    await retryBtn(page).click();
    await confirmCancel(page).click();
    await expect(dialog(page)).toBeHidden();
    await expect(heldChip(page)).toBeVisible();
    await expect(retryBtn(page)).toBeFocused();

    // A tap on the backdrop confirms nothing either.
    await retryBtn(page).click();
    await page.mouse.click(5, 5);
    await expect(dialog(page)).toBeHidden();
    await expect(retryBtn(page)).toBeFocused();

    await retryBtn(page).click();
    await confirmOk(page).click();
    await expect(heldChip(page)).toHaveCount(0);
    expect(sent.filter((m) => m === "POST")).toEqual(["POST"]);
  });

  // UAZ10 — the dialog keeps its Escape to itself; the keyboard alone opens and closes it.
  test("UAZ10: Escape closes the dialog, the detail stays open and focus returns to the button", async ({
    page,
    skipper,
  }) => {
    await holdAChange(page, skipper);

    await retryBtn(page).focus();
    await page.keyboard.press("Enter");
    await expect(confirmCancel(page)).toBeFocused();
    await page.keyboard.press("Escape");

    await expect(dialog(page)).toBeHidden();
    await expect(retryBtn(page)).toBeFocused();
    await expect(
      page.locator('[data-testid="detail-panel"][data-stack="web"]'),
    ).toBeVisible();
  });

  // UAZ11 — the Deploys detail goes through the same dialog.
  test("UAZ11: the retry in the Deploys detail asks too", async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(deployRow(page, "success")).toHaveCount(1);
    skipper.setStackImage("web", "1.26");
    expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
    await deployRow(page, "rolled_back").click();
    const retry = page.locator(
      '[data-testid="detail-panel"][data-kind="deploy"][data-stack="web"] [data-testid="retry-btn"]',
    );

    await retry.click();

    await expect(dialog(page).locator("h2")).toHaveText("Retry web once?");
    await confirmCancel(page).click();
    await expect(dialog(page)).toBeHidden();
    await expect(retry).toBeEnabled();
  });

  test.describe("live panel", () => {
    const healthy = [{ Service: "app", State: "running", Health: "healthy" }];
    const sick = [{ Service: "app", State: "running", Health: "unhealthy" }];
    test.use({
      startOptions: {
        stacks: ["web"],
        stubEnv: { STUB_DOCKER_FAIL_NTH_UP: "2" },
        healthPoll: 1,
        initialHealth: { web: healthy },
      },
    });

    // UAZ13 — a snapshot rebuilds the panel behind the dialog; focus and the confirmed retry follow the new button.
    test("UAZ13: the retry follows the button a snapshot rebuilt", async ({
      page,
      skipper,
    }) => {
      let refuse = () => {};
      const answered = new Promise<void>((resolve) => (refuse = resolve));
      await page.route("**/api/stacks/web/retry", async (route) => {
        await answered;
        await route.fulfill({
          status: 409,
          contentType: "text/plain",
          body: "not held",
        });
      });
      await holdAChange(page, skipper);
      const mark = () =>
        retryBtn(page).evaluate((b) => b.setAttribute("data-e2e-mark", "1"));

      await mark();
      await retryBtn(page).click();
      skipper.setStackHealth("web", sick);
      await expect(retryBtn(page)).not.toHaveAttribute("data-e2e-mark", "1");
      await page.keyboard.press("Escape");
      await expect(retryBtn(page)).toBeFocused();

      await mark();
      await retryBtn(page).click();
      skipper.setStackHealth("web", healthy);
      await expect(retryBtn(page)).not.toHaveAttribute("data-e2e-mark", "1");
      const width = (await retryBtn(page).boundingBox())!.width;
      await confirmOk(page).click();

      await expect(retryBtn(page)).toBeDisabled();
      await expect(retryBtn(page)).toHaveText("Retrying…");
      expect((await retryBtn(page).boundingBox())!.width).toBeCloseTo(width, 0);
      refuse();
      await expect(retryMsg(page)).toHaveText("Retry refused: not held.");
      await expect(retryBtn(page)).toBeEnabled();
    });
  });

  test.describe("with peers", () => {
    test.use({
      startOptions: {
        stacks: ["web"],
        stubEnv: { STUB_DOCKER_FAIL_NTH_UP: "2" },
        hostName: "host-a",
        peers: [{ name: "host-b", reachable: false }],
      },
    });

    // UAZ14 — with more than one host the lead says which one deploys.
    test("UAZ14: the dialog names the host on a multi-host instance", async ({
      page,
      skipper,
    }) => {
      await holdAChange(page, skipper);
      await retryBtn(page).click();
      await expect(dialog(page).locator("p")).toContainText(
        " to web on host-a again, ",
      );
    });
  });

  test.describe("phone", () => {
    test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

    // UAZ12 — a sheet at the bottom edge over the full width, its buttons side by side and thumb sized.
    test("UAZ12: at 390 px the dialog is a bottom sheet inside the screen", async ({
      page,
      skipper,
    }) => {
      await holdAChange(page, skipper);
      await retryBtn(page).click();
      await expect(dialog(page)).toBeVisible();

      const box = (await dialog(page).boundingBox())!;
      expect(box.x).toBe(0);
      expect(box.width).toBe(390);
      expect(box.y).toBeGreaterThanOrEqual(0);
      expect(Math.round(box.y + box.height)).toBe(844);
      const cancel = (await confirmCancel(page).boundingBox())!;
      const ok = (await confirmOk(page).boundingBox())!;
      expect(cancel.height).toBeGreaterThanOrEqual(44);
      expect(ok.height).toBeGreaterThanOrEqual(44);
      expect(ok.y).toBe(cancel.y);
      expect(ok.x).toBeGreaterThan(cancel.x + cancel.width);
      for (const size of [
        { width: 360, height: 800 },
        { width: 390, height: 844 },
        { width: 1194, height: 834 },
      ]) {
        await page.setViewportSize(size);
        const overflow = await page.evaluate(() => {
          const root = document.documentElement;
          const past = [
            ...document.querySelectorAll<HTMLElement>(
              "header *, main *, dialog, dialog *",
            ),
          ].filter(
            (el) =>
              el.getClientRects().length > 0 &&
              el.getBoundingClientRect().right > root.clientWidth + 0.5,
          );
          return {
            page: root.scrollWidth - root.clientWidth,
            past: past.map((el) => el.outerHTML.slice(0, 80)),
          };
        });
        expect(overflow, `at ${size.width}`).toEqual({ page: 0, past: [] });
      }
    });
  });
});

test.describe("Maske AZ: an old hold on the Now page", () => {
  test.use({
    startOptions: {
      stacks: ["web"],
      stubEnv: { STUB_DOCKER_FAIL_NTH_UP: "2" },
    },
  });

  // UAZ7 — a hold older than a day still needs you; the browser clock is faked, the server's stamp is real.
  test("UAZ7: a hold older than a day stays on the Now page", async ({
    page,
    skipper,
  }) => {
    await page.clock.install();
    await page.goto(`${skipper.baseURL}/`);
    await expect(deployRow(page, "success")).toHaveCount(1); // startup settled
    skipper.setStackImage("web", "1.26");
    expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
    await stacksBtn(page).click();
    await expect(heldChip(page)).toBeVisible();
    await page.clock.fastForward("25:00:00");

    await expect(page.getByTestId("tab-need")).toHaveText("1");
    await page.locator('[data-testid="view-toggle"] button[data-view="now"]').click();
    const entry = page.locator('[data-testid="now-group"][data-group="need"] [data-testid="now-entry"]');
    await expect(entry).toHaveAttribute("data-stack", "web");
    await entry.click();
    await expect(rosterRow(page)).toHaveClass(/jump-target/);
  });
});

test.describe("Maske AZ: a revert releases the hold", () => {
  test.use({
    startOptions: {
      stacks: ["web"],
      stubEnv: { STUB_DOCKER_FAIL_NTH_UP: "2" },
    },
  });

  // UAZ3 — a pushed revert drops the chip and the retry button without a retry.
  test("UAZ3: a pushed revert releases the held chip", async ({
    page,
    skipper,
  }) => {
    await holdAChange(page, skipper);

    skipper.revertLastCommit();
    expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);

    await expect(heldChip(page)).toHaveCount(0);
    await expect(retryBtn(page)).toHaveCount(0);
  });
});

test.describe("Maske AZ: a revert whose converge fails", () => {
  test.use({
    startOptions: {
      stacks: ["web"],
      stubEnv: { STUB_DOCKER_FAIL_NTH_UP: "2,4" },
    },
  });

  // UAZ4 — the converge up fails: the failure is reported (positive signal) and
  // the chip stays.
  test("UAZ4: a failed converge keeps the held chip", async ({
    page,
    skipper,
  }) => {
    await holdAChange(page, skipper);

    skipper.revertLastCommit();
    expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);

    await page
      .locator('[data-testid="view-toggle"] button[data-view="deploys"]')
      .click();
    await expect(deployRow(page, "failed")).toHaveCount(1);
    await stacksBtn(page).click();
    await expect(heldChip(page)).toBeVisible();
  });
});

// A post_deploy hook that passes until the test creates the hook-hold file, so
// the startup deploy settles and the pushed change is the one that fails.
const FAILING_POST_HOOK = `stacks:
  web:
    hooks:
      post_deploy:
        - '[ ! -f "$SKIPPER_E2E_HOOK_HOLD" ]'
`;

test.describe("Maske AZ: a failing post_deploy hook", () => {
  test.use({
    startOptions: {
      stacks: ["web"],
      discovery: { repoConfig: FAILING_POST_HOOK },
    },
  });

  // UAZ5 — every up succeeds; the hook alone rolls the change back and holds it.
  test("UAZ5: a failing post_deploy hook holds the change", async ({
    page,
    skipper,
  }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(deployRow(page, "success")).toHaveCount(1); // startup settled
    skipper.releaseHook();
    skipper.setStackImage("web", "1.26");
    expect(await skipper.sendWebhook("refs/heads/main")).toBe(202);
    await expect(deployRow(page, "rolled_back")).toHaveCount(1);
    await stacksBtn(page).click();
    await expect(heldChip(page)).toBeVisible();
    await rosterRow(page).click();
    await expect(retryBtn(page)).toBeEnabled();
  });
});
