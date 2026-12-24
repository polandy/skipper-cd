// Behaviour of scripts/ui-changed.mjs: the one list of UI paths and CI's pixel compare decision.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { test } from 'node:test';

const SCRIPT = fileURLToPath(new URL('ui-changed.mjs', import.meta.url));

// No user or system config, so rename detection is git's default.
const GIT_ENV = {
  GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1',
  GIT_AUTHOR_NAME: 't', GIT_AUTHOR_EMAIL: 't@example.invalid',
  GIT_COMMITTER_NAME: 't', GIT_COMMITTER_EMAIL: 't@example.invalid',
};

function tempDir(t) {
  const root = mkdtempSync(join(tmpdir(), 'ui-changed-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  return root;
}

function gitIn(root) {
  return (...args) => {
    const run = spawnSync('git', args, { cwd: root, encoding: 'utf8', env: { ...process.env, ...GIT_ENV } });
    assert.equal(run.status, 0, `git ${args.join(' ')}: ${run.stderr}`);
  };
}

function put(root, path) {
  mkdirSync(dirname(join(root, path)), { recursive: true });
  writeFileSync(join(root, path), `${path}\n`);
}

// Checks out what a pull_request run tests: the pull request merged into a main that moved on.
function mergeRef(t, change) {
  const root = tempDir(t);
  const git = gitIn(root);
  const commit = (message) => {
    git('add', '-A');
    git('commit', '-q', '--allow-empty', '-m', message);
  };
  git('init', '-q', '-b', 'main');
  put(root, 'README.md');
  put(root, 'internal/ui/static/app.js');
  commit('base');
  git('checkout', '-q', '-b', 'pr');
  change({ root, git });
  commit('pr');
  git('checkout', '-q', 'main');
  put(root, 'e2e/ui/tests/someone-elses.spec.ts');
  commit('main moved on');
  git('merge', '-q', '--no-ff', '-m', 'merge', 'pr');
  return root;
}

function ci(t, cwd, env = {}) {
  const output = join(tempDir(t), 'output');
  writeFileSync(output, '');
  const run = spawnSync(process.execPath, [SCRIPT, 'ci'], {
    cwd,
    encoding: 'utf8',
    env: { ...process.env, ...GIT_ENV, EVENT: 'pull_request', SNAPSHOTS_LABEL: 'false', GITHUB_OUTPUT: output, ...env },
  });
  assert.equal(run.status, 0, run.stderr);
  const log = run.stdout.trimEnd().split('\n');
  assert.equal(log.length, 1, run.stdout);
  return { output: readFileSync(output, 'utf8'), log: log[0] };
}

const match = (listing) =>
  spawnSync(process.execPath, [SCRIPT, 'match'], { input: listing, encoding: 'utf8' }).stdout;

for (const path of [
  'internal/ui/static/app.css',
  'internal/ui/templates/index.html',
  'internal/ui/ui.go',
  'internal/uitheme/theme.go',
  'e2e/ui/tests/a.spec.ts',
  'e2e/ui/__screenshots__/a.png',
  'e2e/ui/playwright.config.ts',
  'scripts/ci-ui.sh',
  ' M scripts/ci-ui.sh',
  'R  e2e/ui/a.ts -> e2e/a.ts',
  '?? "e2e/ui/a b.ts"',
  '"internal/ui/static/\\303\\244.js"',
]) {
  test(`a UI path: ${path}`, () => assert.equal(match(`README.md\n${path}\n`), 'ui\n'));
}

for (const path of [
  'internal/deploy/deploy.go',
  'docs/e2e/ui/a.md',
  'docs/internal/ui/a.md',
  'internal/uix/a.go',
  'scripts/ci-ui.test.mjs',
  'scripts/ci-ui.shx',
  'e2e/e2e_test.go',
]) {
  test(`not a UI path: ${path}`, () => assert.equal(match(`${path}\n`), 'none\n'));
}

test('an empty listing is not a UI change', () => assert.equal(match(''), 'none\n'));

const RUNS = 'compare=true\n';
const SKIPS = 'compare=false\n';

test('a pull request that changes a UI file compares', (t) => {
  const root = mergeRef(t, ({ root }) => put(root, 'e2e/ui/tests/new.spec.ts'));
  const run = ci(t, root);
  assert.equal(run.output, RUNS);
  assert.equal(run.log, 'pixel compare runs: the pull request changes a UI file');
});

for (const [name, path] of [
  ['a file outside the UI', 'internal/deploy/deploy.go'],
  ['only docs', 'docs/dev/e2e-tests.md'],
]) {
  test(`a pull request with ${name} does not compare, although main changed the UI`, (t) => {
    const run = ci(t, mergeRef(t, ({ root }) => put(root, path)));
    assert.equal(run.output, SKIPS);
    assert.equal(run.log, 'pixel compare skipped: the pull request changes no UI file and has no `snapshots` label');
  });
}

test('a rename out of the UI compares', (t) => {
  const root = mergeRef(t, ({ git, root }) => {
    mkdirSync(join(root, 'docs'));
    git('mv', 'internal/ui/static/app.js', 'docs/app.js');
  });
  assert.equal(ci(t, root).output, RUNS);
});

test('the snapshots label alone compares', (t) => {
  const run = ci(t, mergeRef(t, ({ root }) => put(root, 'docs/a.md')), { SNAPSHOTS_LABEL: 'true' });
  assert.equal(run.output, RUNS);
  assert.equal(run.log, 'pixel compare runs: the pull request has the `snapshots` label');
});

for (const event of ['push', 'workflow_dispatch', 'workflow_call', '']) {
  test(`event "${event}" always compares`, (t) => {
    const run = ci(t, tempDir(t), { EVENT: event });
    assert.equal(run.output, RUNS);
    assert.equal(run.log, `pixel compare runs: event "${event}" is not a pull request`);
  });
}

const UNKNOWN = /^pixel compare runs: the changed files are unknown \(.+\)$/;

for (const [name, repo] of [
  ['no repository', (t) => tempDir(t)],
  ['no second parent (shallow or not a merge commit)', (t) => {
    const root = tempDir(t);
    const git = gitIn(root);
    git('init', '-q');
    put(root, 'docs/a.md');
    git('add', '-A');
    git('commit', '-q', '-m', 'only');
    return root;
  }],
  ['no merge base', (t) => {
    const root = tempDir(t);
    const git = gitIn(root);
    git('init', '-q', '-b', 'main');
    put(root, 'README.md');
    git('add', '-A');
    git('commit', '-q', '-m', 'base');
    git('checkout', '-q', '--orphan', 'pr');
    put(root, 'docs/a.md');
    git('add', '-A');
    git('commit', '-q', '-m', 'unrelated');
    git('checkout', '-q', 'main');
    git('merge', '-q', '--allow-unrelated-histories', '-m', 'merge', 'pr');
    // The merge has both parents, but the parents share no commit.
    return root;
  }],
  ['an empty change list', (t) => mergeRef(t, () => {})],
]) {
  test(`unknown changed files compare: ${name}`, (t) => {
    const run = ci(t, repo(t));
    assert.equal(run.output, RUNS);
    assert.match(run.log, UNKNOWN);
  });
}

test('an unknown mode fails', () => {
  const run = spawnSync(process.execPath, [SCRIPT, 'nope'], { encoding: 'utf8' });
  assert.equal(run.status, 2);
  assert.match(run.stderr, /usage: .*ci\|match/);
});
