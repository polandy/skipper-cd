import { test, expect } from "../fixtures/test";
import type { Page } from "@playwright/test";
import type { OrphanContainer } from "../fixtures/harness";

// Maske Q: orphan detection (ADR-0036). See docs/dev/e2e-tests.md §4.17.
// Discovery mode with the health poll on (orphan detection rides it); the stub's `docker ps -a` is scripted via setOrphans. Behaviour-only (no snapshot).

test.use({
  startOptions: { stacks: ["web", "api"], discovery: {}, healthPoll: 1 },
});

// orphanListing: the managed pair plus an orphaned and an unmanaged project, keyed off stacks_base_dir so the working_dir classification is deterministic.
function orphanListing(base: string): OrphanContainer[] {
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
      project: "api",
      workingDir: `${base}/api`,
      name: "api-1",
      service: "app",
      image: "nginx:1.25",
      state: "running",
      status: "Up 4 minutes",
    },
    {
      project: "legacy-cache",
      workingDir: `${base}/legacy-cache`,
      name: "legacy-cache-redis-1",
      service: "redis",
      image: "redis:7",
      state: "running",
      status: "Up 5 days",
      ports: "0.0.0.0:6379->6379/tcp",
    },
    {
      project: "legacy-cache",
      workingDir: `${base}/legacy-cache`,
      name: "legacy-cache-worker-1",
      service: "worker",
      image: "redis:7",
      state: "exited",
      status: "Exited (0) 2 days ago",
    },
    {
      project: "portainer",
      workingDir: "/opt/portainer",
      name: "portainer",
      service: "portainer",
      image: "portainer/portainer-ce:2.19",
      state: "running",
      status: "Up 3 weeks",
      ports: "0.0.0.0:9000->9000/tcp",
    },
  ];
}

const section = (p: Page) => p.locator('[data-testid="orphans"]');
const head = (p: Page) => p.locator('[data-testid="orphans-head"]');
const count = (p: Page) => p.locator('[data-testid="orphans-count"]');
const item = (p: Page, project: string) =>
  p.locator(`[data-testid="orphan-item"][data-project="${project}"]`);
const filterCount = (p: Page) => p.locator("#roster-filter-count");
const emptyNote = (p: Page) =>
  p.locator('[data-testid="roster-filter-empty"]');
const stacksBtn = (p: Page) =>
  p.locator('[data-testid="view-toggle"] button[data-view="stacks"]');
const deploysBtn = (p: Page) =>
  p.locator('[data-testid="view-toggle"] button[data-view="deploys"]');

// UQ1 — the orphaned and unmanaged projects surface (managed excluded); each row expands to its containers and data-safety facts.
test("UQ1: lists orphaned + unmanaged projects, expandable to containers and data-safety facts", async ({
  page,
  skipper,
}) => {
  skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
  skipper.setVolumes([
    { project: "legacy-cache", volume: "legacy-cache_redis-data" },
    { project: "legacy-cache", volume: "legacy-cache_backups" },
    { project: "web", volume: "web_data" },
  ]);
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();

  await expect(head(page)).toBeVisible();
  await expect(count(page)).toHaveText("2");
  await expect(item(page, "web")).toHaveCount(0);
  await expect(item(page, "api")).toHaveCount(0);

  // Unfolded by default, the count toned while an orphaned project is present.
  await expect(head(page)).toHaveAttribute("aria-expanded", "true");
  await expect(count(page)).toHaveAttribute("data-tone", "orphaned");
  await expect(item(page, "legacy-cache")).toHaveAttribute(
    "data-class",
    "orphaned",
  );
  await expect(item(page, "portainer")).toHaveAttribute(
    "data-class",
    "unmanaged",
  );

  await head(page).click();
  await expect(head(page)).toHaveAttribute("aria-expanded", "false");
  await expect(item(page, "legacy-cache")).toBeHidden();
  await head(page).click();
  await expect(item(page, "legacy-cache")).toBeVisible();

  const legacy = item(page, "legacy-cache");
  await legacy.locator(".orphan-row").click();
  await expect(legacy).toHaveClass(/\bopen\b/);
  await expect(legacy.locator('[data-testid="orphan-cont"]')).toHaveCount(2);
  await expect(legacy).toContainText(
    `${skipper.stacksBaseDir}/legacy-cache/docker-compose.yml`,
  );
  await expect(legacy).toContainText("legacy-cache_redis-data");
  await expect(legacy).toContainText("never removed");
});

// UQ4 — orphans are Stacks-view inventory: absent from Deploys, and the path is shown relative to the repo clone.
test("UQ4: orphans live in the Stacks view only, the path relative to the repo", async ({
  page,
  skipper,
}) => {
  skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
  await page.goto(`${skipper.baseURL}/`);
  await expect(section(page)).toBeHidden(); // Deploys view

  await stacksBtn(page).click();
  await expect(section(page)).toBeVisible();
  await expect(item(page, "legacy-cache").locator(".orphan-dir")).toHaveText(
    "legacy-cache",
  );
  // Outside the clone there is nothing to relativise.
  await expect(item(page, "portainer").locator(".orphan-dir")).toHaveText(
    "/opt/portainer",
  );

  await deploysBtn(page).click();
  await expect(section(page)).toBeHidden();
});

// UQ2 — the stack search also scans orphans: a match auto-expands its row and hides the rest; badge and hits/total follow.
test("UQ2: the stack search scans orphans — matches auto-expand, non-matches hide, counts follow", async ({
  page,
  skipper,
}) => {
  skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(count(page)).toHaveText("2");

  // A term only an orphan container carries (the redis image) unfolds a folded group and expands the hit.
  await head(page).click();
  await expect(item(page, "legacy-cache")).toBeHidden();
  await page.keyboard.type("redis");
  await expect(head(page)).toHaveAttribute("aria-expanded", "true");
  await expect(head(page)).toHaveAttribute("aria-disabled", "true");
  await expect(item(page, "legacy-cache")).toBeVisible();
  await expect(item(page, "legacy-cache")).toHaveClass(/\bopen\b/);
  await expect(item(page, "portainer")).toBeHidden();
  await expect(count(page)).toHaveText("1");
  // Orphans are no stacks: the line counts the stack rows only.
  await expect(filterCount(page)).toHaveText("Showing 0 of 2 stacks");
  await expect(emptyNote(page)).toBeHidden(); // the orphan hit is on screen

  await page.keyboard.press("Escape");
  await page.keyboard.type("portainer");
  await expect(item(page, "portainer")).toBeVisible();
  await expect(item(page, "legacy-cache")).toBeHidden();
  await expect(count(page)).toHaveText("1");
  await expect(filterCount(page)).toHaveText("Showing 0 of 2 stacks");
  await expect(emptyNote(page)).toBeHidden();

  await page.keyboard.press("Escape");
  await page.keyboard.type("zzz");
  await expect(item(page, "legacy-cache")).toBeHidden();
  await expect(item(page, "portainer")).toBeHidden();
  await expect(emptyNote(page)).toBeVisible();
  await expect(section(page)).toBeHidden(); // a group without a match goes, like the others
});

// UQ3 — a manually expanded orphan is not re-collapsed when fresh orphan data lands (expansion is tracked client-side).
test("UQ3: a manually expanded orphan stays open across an orphan-data refresh", async ({
  page,
  skipper,
}) => {
  skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(head(page)).toHaveAttribute("aria-expanded", "true");
  const legacy = item(page, "legacy-cache");
  await legacy.locator(".orphan-row").click();
  await expect(legacy).toHaveClass(/\bopen\b/);

  const changed = orphanListing(skipper.stacksBaseDir);
  changed.find((c) => c.name === "legacy-cache-worker-1")!.status =
    "Exited (0) 3 days ago";
  skipper.setOrphans(changed);

  await expect(legacy).toContainText("Exited (0) 3 days ago");
  await expect(legacy).toHaveClass(/\bopen\b/);
});

// UQ5 — an orphaned project shows the command that removes it, as text; an unmanaged one shows none.
test("UQ5: an orphaned project names its removal command, an unmanaged one none", async ({
  page,
  skipper,
}) => {
  skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();

  const legacy = item(page, "legacy-cache");
  await legacy.locator(".orphan-row").click();
  const remove = legacy.locator('[data-testid="orphan-remove"]');
  await expect(remove).toBeVisible();
  await expect(remove).toHaveText("docker compose -p legacy-cache down");
  await expect(remove.locator("button, a")).toHaveCount(0);

  const portainer = item(page, "portainer");
  await portainer.locator(".orphan-row").click();
  await expect(portainer.locator('[data-testid="orphan-cont"]')).toBeVisible();
  await expect(portainer.locator('[data-testid="orphan-remove"]')).toHaveCount(
    0,
  );

  // Nothing in the Stacks view may scroll sideways, so there is no allowlist.
  for (const size of [
    { width: 320, height: 640 },
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    await page.setViewportSize(size);
    await expect(remove).toBeVisible();
    // The layout class follows the resize a frame later; measure only once it has.
    await expect(page.getByTestId("orphans")).toHaveClass(
      size.width < 1000 ? /two-line/ : /^(?!.*two-line)/,
    );
    const overflow = await page.evaluate(() => {
      const root = document.documentElement;
      const past = Array.from(
        document.querySelectorAll('[data-testid="stacks-view"] *'),
      ).filter(
        (el) => el.getBoundingClientRect().right > root.clientWidth + 0.5,
      );
      return {
        page: root.scrollWidth - root.clientWidth,
        past: past.map((el) => el.className),
        // A directory cut by an ellipsis is one the reader cannot read.
        cut: Array.from(document.querySelectorAll<HTMLElement>(".orphan-dir"))
          .filter((el) => el.scrollWidth > el.clientWidth)
          .map((el) => el.textContent),
      };
    });
    expect(overflow, `${size.width}x${size.height}`).toEqual({
      page: 0,
      past: [],
      cut: [],
    });
  }
});

// UQ13 — the list sent before the first detection is not the starting set. Real orphan events are dropped, so the test alone delivers them.
test("UQ13: a not yet detected list leaves a folded group folded", async ({
  page,
  skipper,
}) => {
  skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await head(page).click();
  await expect(head(page)).toHaveAttribute("aria-expanded", "false");

  await page.addInitScript(() => {
    const Native = window.EventSource;
    window.EventSource = class extends Native {
      constructor(url: string | URL, init?: EventSourceInit) {
        super(url, init);
        (window as unknown as { stream: EventSource }).stream = this;
      }
      addEventListener(type: string, listener: EventListener) {
        super.addEventListener(type, (e: Event) => {
          if (type !== "orphans" || !e.isTrusted) listener(e);
        });
      }
    };
  });
  await page.reload();
  await stacksBtn(page).click();
  await expect(page.getByTestId("roster-row").first()).toBeVisible();

  const send = (orphans: unknown[] | null) =>
    page.evaluate((data) => {
      const stream = (window as unknown as { stream: EventSource }).stream;
      stream.dispatchEvent(new MessageEvent("orphans", { data }));
    }, JSON.stringify({ orphans }));
  const orphaned = (project: string) => ({
    project,
    class: "orphaned",
    containers: [],
  });
  await send(null);
  await send([orphaned("old")]);
  await expect(count(page)).toHaveText("1");
  await expect(head(page)).toHaveAttribute("aria-expanded", "false");

  // A restarted skipper sends it again to the open page.
  await send(null);
  await send([orphaned("old")]);
  await expect(count(page)).toHaveText("1");
  await expect(head(page)).toHaveAttribute("aria-expanded", "false");

  await send([orphaned("old"), orphaned("newer")]);
  await expect(head(page)).toHaveAttribute("aria-expanded", "true");
});

// UQ6 — the empty state follows the orphan snapshot itself. It is delivered by hand and read in the same task, so no health snapshot can refresh the note in between.
test("UQ6: the empty note follows orphan hits that go and come", async ({
  page,
  skipper,
}) => {
  await page.addInitScript(() => {
    const Native = window.EventSource;
    window.EventSource = class extends Native {
      constructor(url: string | URL, init?: EventSourceInit) {
        super(url, init);
        (window as unknown as { stream: EventSource }).stream = this;
      }
    };
  });
  skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(count(page)).toHaveText("2");
  await page.keyboard.type("portainer");
  await expect(item(page, "portainer")).toBeVisible();
  await expect(emptyNote(page)).toBeHidden();

  const hidden = await page.evaluate(() => {
    const stream = (window as unknown as { stream: EventSource }).stream;
    const note = document.getElementById("roster-filter-empty")!;
    const send = (orphans: unknown[]) => {
      const data = JSON.stringify({ orphans });
      stream.dispatchEvent(new MessageEvent("orphans", { data }));
      return note.hidden;
    };
    const hit = { project: "portainer", class: "unmanaged", containers: [] };
    return [send([]), send([hit])];
  });
  expect(hidden).toEqual([false, true]);
});

// UQ7 — the projects skipper does not manage close the one list, in every grouping mode.
test("UQ7: orphans are the last group with the heading and note", async ({
  page,
  skipper,
}) => {
  skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();

  for (const mode of ["state", "host", "none"]) {
    await page.getByTestId("roster-group").selectOption(mode);
    await expect(head(page).locator(".eyebrow")).toHaveText(
      "Running, but not in Git",
    );
    await expect(head(page).locator(".roster-group-note")).toHaveText(
      "skipper does not touch them",
    );
    await expect(count(page)).toHaveText("2");
    const last = await page.evaluate(() => {
      const list = document.getElementById("roster-list")!;
      const group = document.getElementById("orphans")!;
      const rows = list.querySelectorAll('[data-testid="roster-row"]');
      return (
        list.parentElement === group.parentElement &&
        rows[rows.length - 1].getBoundingClientRect().bottom <=
          group.getBoundingClientRect().top
      );
    });
    expect(last, mode).toBe(true);
  }
});

// UQ8 — the fold is stored under one key for every grouping mode.
test("UQ8: the group folds and stays folded after a reload", async ({
  page,
  skipper,
}) => {
  skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await head(page).click();
  await expect(head(page)).toHaveAttribute("aria-expanded", "false");

  await page.reload();
  await stacksBtn(page).click();
  await expect(count(page)).toHaveText("2");
  await expect(head(page)).toHaveAttribute("aria-expanded", "false");
  await page.getByTestId("roster-group").selectOption("none");
  await expect(head(page)).toHaveAttribute("aria-expanded", "false");
  await expect(item(page, "legacy-cache")).toBeHidden();
});

const NEVER_REMOVES =
  "skipper never removes a project by itself, because data hangs on it";

// UQ10 — an unmanaged project is only shown; without a host name the orphaned one says "the host".
test("UQ10: an unmanaged project shows no command", async ({
  page,
  skipper,
}) => {
  skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  const portainer = item(page, "portainer");
  await portainer.locator(".orphan-row").click();
  await expect(portainer.locator(".orphan-why")).toHaveText(
    "Shown so you know it runs. skipper did not start it and does not touch it.",
  );
  await expect(portainer.locator('[data-testid="orphan-remove"]')).toHaveCount(
    0,
  );

  const legacy = item(page, "legacy-cache");
  await legacy.locator(".orphan-row").click();
  await expect(legacy.locator(".orphan-why")).toHaveText(
    `${NEVER_REMOVES}. To remove it, run this on the host. Volumes stay.`,
  );
});

// UQ11 — a project that turns orphaned while the page is open unfolds the folded group once, without storing it.
test("UQ11: a new orphaned project unfolds the folded group", async ({
  page,
  skipper,
}) => {
  const all = orphanListing(skipper.stacksBaseDir);
  skipper.setOrphans(all.filter((c) => c.project !== "legacy-cache"));
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await head(page).click();
  await expect(head(page)).toHaveAttribute("aria-expanded", "false");

  skipper.setOrphans(all);
  await expect(count(page)).toHaveText("2");
  await expect(head(page)).toHaveAttribute("aria-expanded", "true");
  expect(await page.evaluate(() => localStorage.getItem("rosterFolded"))).toContain(
    "orphans",
  );

  // Folded by hand again, it stays so over the next snapshot.
  await head(page).click();
  all.find((c) => c.name === "legacy-cache-worker-1")!.status = "Exited (1)";
  skipper.setOrphans(all);
  await expect(item(page, "legacy-cache")).toContainText("Exited (1)");
  await expect(head(page)).toHaveAttribute("aria-expanded", "false");
});

// UQ9 — an opened orphaned project says why it is still there and where to remove it.
// UQ12 — the group belongs to this host: deselecting it in the Hosts drawer takes the group away.
test.describe("with a peer", () => {
  test.use({
    startOptions: {
      stacks: ["web", "api"],
      discovery: {},
      healthPoll: 1,
      hostName: "nas",
      peers: [{ name: "host-b", reachable: false }],
    },
  });

  test("UQ9: an orphaned project explains the removal and names the host", async ({
    page,
    skipper,
  }) => {
    skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    const legacy = item(page, "legacy-cache");
    await legacy.locator(".orphan-row").click();
    await expect(legacy.locator(".orphan-why")).toHaveText(
      `${NEVER_REMOVES}. To remove it, run this on nas. Volumes stay.`,
    );
    await expect(legacy.locator('[data-testid="orphan-remove"]')).toHaveText(
      "docker compose -p legacy-cache down",
    );
  });

  test("UQ12: the group follows this host's selection", async ({
    page,
    skipper,
  }) => {
    skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
    await page.goto(`${skipper.baseURL}/`);
    await stacksBtn(page).click();
    await expect(section(page)).toBeVisible();

    await page.getByTestId("hosts-btn").click();
    const drawer = page.getByTestId("hosts-drawer");
    await expect(drawer).toHaveAttribute("data-settled", "true");
    await page.locator('[data-testid="host-row"][data-host="nas"]').click();
    await expect(section(page)).toBeHidden();

    await page.locator('[data-testid="host-row"][data-host="nas"]').click();
    await expect(section(page)).toBeVisible();
  });
});
