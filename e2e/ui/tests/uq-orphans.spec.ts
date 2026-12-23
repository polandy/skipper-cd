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

  // A formerly-managed project is present, so the section opens itself.
  await expect(section(page)).toHaveClass(/\bopen\b/);
  await expect(head(page)).toHaveAttribute("aria-expanded", "true");
  await expect(count(page)).toHaveClass(/\bhas-orphaned\b/);
  await expect(item(page, "legacy-cache")).toHaveAttribute(
    "data-class",
    "orphaned",
  );
  await expect(item(page, "portainer")).toHaveAttribute(
    "data-class",
    "unmanaged",
  );

  await head(page).click();
  await expect(section(page)).not.toHaveClass(/\bopen\b/);
  await head(page).click();
  await expect(section(page)).toHaveClass(/\bopen\b/);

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

  // A term only an orphan container carries (the redis image) auto-opens the section and expands the hit.
  await page.keyboard.type("redis");
  await expect(section(page)).toHaveClass(/\bopen\b/);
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
  await expect(count(page)).toHaveText("0");
  await expect(emptyNote(page)).toBeVisible();
});

// UQ3 — a manually expanded orphan is not re-collapsed when fresh orphan data lands (expansion is tracked client-side).
test("UQ3: a manually expanded orphan stays open across an orphan-data refresh", async ({
  page,
  skipper,
}) => {
  skipper.setOrphans(orphanListing(skipper.stacksBaseDir));
  await page.goto(`${skipper.baseURL}/`);
  await stacksBtn(page).click();
  await expect(section(page)).toHaveClass(/\bopen\b/);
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
  await expect(remove.locator(".of-val")).toHaveText(
    "docker compose -p legacy-cache down",
  );
  await expect(remove.locator(".of-note")).toHaveText(
    "run it on the host; keeps volumes",
  );
  await expect(remove.locator("button, a")).toHaveCount(0);

  const portainer = item(page, "portainer");
  await portainer.locator(".orphan-row").click();
  await expect(portainer.locator('[data-testid="orphan-cont"]')).toBeVisible();
  await expect(portainer.locator('[data-testid="orphan-remove"]')).toHaveCount(
    0,
  );

  // Nothing in the Stacks view may scroll sideways, so there is no allowlist.
  for (const size of [
    { width: 360, height: 800 },
    { width: 390, height: 844 },
    { width: 1194, height: 834 },
  ]) {
    await page.setViewportSize(size);
    await expect(remove).toBeVisible();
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
      };
    });
    expect(overflow, `${size.width}x${size.height}`).toEqual({
      page: 0,
      past: [],
    });
  }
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
