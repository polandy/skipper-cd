import { execFileSync } from 'node:child_process';
import { writeFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Page } from '@playwright/test';
import { buildCommit, repoRoot, type Skipper } from './harness';
import type { TempDirs } from './tempdirs';

/** The release fixtures/whatsnew.md has nothing visible for; the one below it has five points. */
export const NEW = '10.10.1';
export const OLD = '10.9.0';

/** buildWithNews builds skipper as one version with fixtures/whatsnew.md in place of the shipped text. */
export function buildWithNews(dirs: TempDirs, version: string): string {
  const dir = dirs.create('skipper-ui-e2e-news-');
  const overlay = join(dir, 'overlay.json');
  const shipped = join(repoRoot(), 'internal/whatsnew/whatsnew.md');
  writeFileSync(overlay, JSON.stringify({ Replace: { [shipped]: join(__dirname, 'whatsnew.md') } }));
  const bin = join(dir, 'skipper');
  const ldflags = `-X main.version=${version} -X main.commit=${buildCommit}`;
  execFileSync('go', ['build', '-buildvcs=false', '-overlay', overlay, '-ldflags', ldflags, '-o', bin, './cmd/skipper'], {
    cwd: repoRoot(),
    stdio: 'inherit',
  });
  return bin;
}

/** deploy swaps the running skipper for another build on the same origin. */
export async function deploy(skipper: Skipper, bin: string): Promise<void> {
  await skipper.stop();
  await skipper.relaunch(bin);
}

export const seen = (page: Page) => page.evaluate(() => localStorage.getItem('whatsNewSeen'));

/** openWithSeen loads the page in a browser that last saw the given version. */
export async function openWithSeen(page: Page, skipper: Skipper, version: string): Promise<void> {
  await page.addInitScript((v) => {
    if (localStorage.getItem('whatsNewSeen') === null) localStorage.setItem('whatsNewSeen', v);
  }, version);
  await page.goto(`${skipper.baseURL}/`);
}
