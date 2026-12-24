#!/usr/bin/env node
// The one rule for what a UI file is, used by scripts/check.sh and ci.yml (docs/dev/local-ci.md).
import { execFileSync } from 'node:child_process';
import { appendFileSync, readFileSync } from 'node:fs';

// One path per line, plain, quoted by git, or as `git status --porcelain` prints it.
const UI_PATH_RE = /(^|[ "])((internal\/ui|internal\/uitheme|e2e\/ui)\/|scripts\/ci-ui\.sh($|[ "]))/m;

const touchesUI = (listing) => UI_PATH_RE.test(listing);

// The checkout is the merge ref, so this diffs from the merge base and leaves main's own files out.
function pullRequestFiles() {
  const files = execFileSync('git', ['diff', '--name-only', '--no-renames', 'HEAD^1...HEAD^2'], {
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  if (!files.trim()) throw new Error('git lists no changed file');
  return files;
}

function verdict({ EVENT, SNAPSHOTS_LABEL }) {
  if (EVENT !== 'pull_request') return [true, `event "${EVENT}" is not a pull request`];
  if (SNAPSHOTS_LABEL === 'true') return [true, 'the pull request has the `snapshots` label'];
  try {
    if (touchesUI(pullRequestFiles())) return [true, 'the pull request changes a UI file'];
  } catch (e) {
    return [true, `the changed files are unknown (${e.message.replaceAll(/\s+/g, ' ').trim()})`];
  }
  return [false, 'the pull request changes no UI file and has no `snapshots` label'];
}

const mode = process.argv[2];
if (mode === 'match') {
  console.log(touchesUI(readFileSync(0, 'utf8')) ? 'ui' : 'none');
} else if (mode === 'ci') {
  const [compare, reason] = verdict(process.env);
  console.log(`pixel compare ${compare ? 'runs' : 'skipped'}: ${reason}`);
  appendFileSync(process.env.GITHUB_OUTPUT, `compare=${compare}\n`);
} else {
  console.error(`usage: ${process.argv[1]} ci|match`);
  process.exitCode = 2;
}
