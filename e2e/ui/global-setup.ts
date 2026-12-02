import { execFileSync } from 'node:child_process';
import { join } from 'node:path';
import { TempDirs } from './fixtures/tempdirs';
import { buildCommit, buildVersion, repoRoot } from './fixtures/harness';

// globalSetup builds the skipper binary once, injecting version/commit via -ldflags so the header label (UD5) is deterministic.
// SKIPPER_E2E_BIN publishes the path to workers (a caller-supplied value wins); the teardown removes the build dir.
export default function globalSetup() {
  if (process.env.SKIPPER_E2E_BIN) return; // caller supplied a binary
  const binDirs = new TempDirs();
  const bin = join(binDirs.create('skipper-ui-e2e-bin-'), 'skipper');
  process.env.SKIPPER_E2E_BIN = bin;
  const ldflags = `-X main.version=${buildVersion} -X main.commit=${buildCommit}`;
  // -buildvcs=false: ldflags supply version/commit, and VCS stamping fails in the pinned CI container (dubious ownership, git exits 128).
  try {
    execFileSync('go', ['build', '-buildvcs=false', '-ldflags', ldflags, '-o', bin, './cmd/skipper'], {
      cwd: repoRoot(),
      stdio: 'inherit',
    });
  } catch (err) {
    binDirs.removeAll(); // a failed setup runs no teardown
    throw err;
  }
  return () => binDirs.removeAll();
}
