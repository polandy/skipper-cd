import { test as base, type Page } from '@playwright/test';
import { Skipper, type StartOptions } from './harness';
import { workspaces } from './tempdirs';

// The `skipper` fixture starts a fresh binary per test and tears it down; on failure it attaches the process output and window.__uiNotes.
// Both are read after the test, never via listeners while it runs: a listener changes race timing (UC11, T8).
export const test = base.extend<{
  skipper: Skipper;
  startOptions: StartOptions;
  seedTourSeen: boolean;
  seedLogFilters: boolean;
  seedParkedOpen: boolean;
  startView: string | null;
}>({
  // A Chromium per test, not per worker: a browser crash (headless-shell SEGV after ~60 contexts, CI run 46882819751) then fails only the running test, never the worker's next ones.
  // The browser is not the `browser` fixture: that one is worker-scoped; contexts made on this one still get the config's `use` options and tracing.
  context: async ({ playwright, browserName, launchOptions }, use) => {
    const browser = await playwright[browserName].launch(launchOptions);
    try {
      await use(await browser.newContext());
    } finally {
      await browser.close();
    }
  },

  startOptions: [{ stacks: ['web'] }, { option: true }],

  // Seed the first-run header tour (T3.15) as seen so baselines see the steady-state header; its own spec opts out with seedTourSeen: false.
  seedTourSeen: [true, { option: true }],

  // Seed the stored log filter "everything" so masks see every line; only when missing, as the script reruns on reload.
  seedLogFilters: [true, { option: true }],

  // Open the default-folded Stacks group, for specs that look at parked rows.
  seedParkedOpen: [false, { option: true }],

  // The stored view, seeded only when missing; null opens the app's own default (Now).
  startView: ['deploys', { option: true }],

  page: async ({ page, seedTourSeen, seedLogFilters, seedParkedOpen, startView }, use) => {
    if (startView !== null) {
      await page.addInitScript((view) => {
        if (localStorage.getItem('activeView') === null) localStorage.setItem('activeView', view);
      }, startView);
    }
    if (seedParkedOpen) {
      await page.addInitScript(() => {
        if (localStorage.getItem('rosterUnfolded') === null) {
          localStorage.setItem('rosterUnfolded', '["state:idle"]');
        }
      });
    }
    if (seedLogFilters) {
      await page.addInitScript(() => {
        if (localStorage.getItem('logQuickFilters') === null) {
          localStorage.setItem('logQuickFilters', '{"sev":"ALL","kinds":[],"stacks":[]}');
        }
      });
    }
    if (seedTourSeen) {
      await page.addInitScript(() => localStorage.setItem('headerTourSeen', '1'));
    }
    // Wait for document.fonts.ready after every goto/reload: a font-display swap between Playwright's click-point and dispatch shifts the target (UC11 flake).
    const fontsSettled = () => page.evaluate(() => document.fonts.ready.then(() => undefined));
    const goto = page.goto.bind(page);
    page.goto = async (url, options) => {
      const response = await goto(url, options);
      await fontsSettled();
      return response;
    };
    const reload = page.reload.bind(page);
    page.reload = async (options) => {
      const response = await reload(options);
      await fontsSettled();
      return response;
    };
    await use(page);
  },

  skipper: async ({ startOptions, page }, use, testInfo) => {
    const s = await Skipper.start(startOptions);
    try {
      await use(s);
      if (testInfo.status !== testInfo.expectedStatus) {
        await testInfo.attach('skipper-output', { body: s.output(), contentType: 'text/plain' });
        await attachUINotes(page, testInfo);
      }
    } finally {
      await s.dispose();
    }
    // Positive signal: the workspace is gone on pass and on fail alike.
    if (workspaces.leaked().length > 0) {
      throw new Error(`temp dirs leaked: ${workspaces.leaked().join(', ')}`);
    }
  },
});

// attachUINotes is best-effort: the page may already be closed, and losing the notes must not turn a failure into a second one.
async function attachUINotes(
  page: Page,
  testInfo: { attach: (name: string, o: { body: string; contentType: string }) => Promise<void> },
): Promise<void> {
  try {
    const notes = await page.evaluate(() => (window as { __uiNotes?: string[] }).__uiNotes ?? []);
    await testInfo.attach('ui-notes', {
      body: notes.length ? notes.join('\n') : '(the UI recorded no diagnostics)',
      contentType: 'text/plain',
    });
  } catch {
    // page gone — nothing to collect.
  }
}

export { expect } from '@playwright/test';
