import { defineConfig, devices } from '@playwright/test';

// Playwright config for the UI E2E suite; baseURL is per-test from the `skipper` fixture (no shared server).
export default defineConfig({
  testDir: './tests',
  globalSetup: './global-setup.ts',
  // Baselines are Git LFS-tracked (ADR-0052, docs/dev/e2e-tests.md §5) and generated only in the pinned container, so the path has no platform suffix.
  snapshotPathTemplate: '__screenshots__/{testFileName}/{arg}{ext}',
  fullyParallel: true,
  // 50% in CI: each worker runs a skipper binary plus a Chromium, so 100% oversubscribes a 4-core runner.
  workers: process.env.CI ? '50%' : undefined,
  forbidOnly: !!process.env.CI,
  // No retries: a flake is a missing seam to fix, never a re-run (CLAUDE.md "Testing").
  retries: 0,
  reporter: [['list'], ['html', { open: 'never' }]],
  use: {
    trace: 'retain-on-failure',
  },
  expect: {
    timeout: 10_000,
    toHaveScreenshot: { animations: 'disabled' },
  },
  projects: [
    {
      name: 'chromium',
      use: {
        ...devices['Desktop Chrome'],
        // The UI follows the OS scheme; dark is what the baselines show.
        colorScheme: 'dark',
        launchOptions: {
          // No GPU process: it crashed the headless shell (docs/dev/e2e-tests.md §7).
          args: ['--disable-gpu'],
          // Escape hatch for hosts where the bundled Chromium cannot run (e.g. NixOS); unset in CI.
          ...(process.env.PW_CHROMIUM_EXECUTABLE ? { executablePath: process.env.PW_CHROMIUM_EXECUTABLE } : {}),
        },
      },
    },
  ],
});
