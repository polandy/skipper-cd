import { defineConfig, devices } from '@playwright/test';

// Config for the docs screenshot renderer (screenshots/*.spec.ts), kept apart from the e2e config whose testDir excludes this directory.
// Images are generated, never committed (docs/dev/e2e-tests.md §6): `make docs-screenshots` locally, docs.yml in CI.
export default defineConfig({
  testDir: '.',
  // One instance at a time: the shots share a single seeded skipper.
  workers: 1,
  // A flaky render would publish a half-rendered page or fail the docs build, so retry once.
  retries: 1,
  reporter: [['line']],
  // Staging a full deploy history outlasts an assertion-sized test.
  timeout: 180_000,
  expect: { timeout: 30_000 },
  projects: [
    {
      name: 'chromium',
      use: {
        ...devices['Desktop Chrome'],
        // The UI follows the OS scheme; dark is what the baselines show.
        colorScheme: 'dark',
        // 2× for retina and zoom; the docs site renders these ~1000 px wide.
        viewport: { width: 1320, height: 900 },
        deviceScaleFactor: 2,
        // Same local Chromium escape hatch as the e2e config.
        ...(process.env.PW_CHROMIUM_EXECUTABLE
          ? { launchOptions: { executablePath: process.env.PW_CHROMIUM_EXECUTABLE } }
          : {}),
      },
    },
  ],
});
