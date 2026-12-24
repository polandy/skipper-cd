import { expect, type Locator, type Page } from '@playwright/test';

// Pixels are deterministic only in Playwright's pinned container, so the compare is opt-in via RUN_SNAPSHOTS (set by the `e2e-ui` CI job); locally only behaviour is asserted (docs/dev/e2e-tests.md §5).
// Which CI runs set it: scripts/ui-changed.mjs.
export const snapshotsEnabled = !!process.env.RUN_SNAPSHOTS;

type ScreenshotOptions = Parameters<ReturnType<typeof expect<Locator>>['toHaveScreenshot']>[1];

/** visualSnapshot compares `target` to the named baseline, only when snapshots are enabled; otherwise a no-op. */
export async function visualSnapshot(
  target: Page | Locator,
  name: string,
  options?: ScreenshotOptions,
): Promise<void> {
  if (!snapshotsEnabled) return;
  await expect(target).toHaveScreenshot(name, options);
}
