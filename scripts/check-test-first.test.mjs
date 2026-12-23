// Behaviour of scripts/check-test-first.mjs, run against throwaway git repositories.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { test } from 'node:test';

const SCRIPT = resolve('scripts/check-test-first.mjs');
const MODULE = 'example.com/app';
const BASE = 'base';

const GIT_ENV = {
  ...process.env,
  GIT_CONFIG_GLOBAL: '/dev/null',
  GIT_CONFIG_NOSYSTEM: '1',
  GIT_AUTHOR_NAME: 't',
  GIT_AUTHOR_EMAIL: 't@example.com',
  GIT_COMMITTER_NAME: 't',
  GIT_COMMITTER_EMAIL: 't@example.com',
  PR_TITLE: '',
};

/** A repo whose branch `work` starts at the branch `base`. */
function repo(t) {
  const root = mkdtempSync(join(tmpdir(), 'check-test-first-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const git = (...args) => {
    const res = spawnSync('git', args, { cwd: root, env: GIT_ENV, encoding: 'utf8' });
    assert.equal(res.status, 0, `git ${args.join(' ')}: ${res.stderr}`);
    return res.stdout.trim();
  };
  const commit = (message, files) => {
    for (const [path, body] of Object.entries(files)) {
      mkdirSync(join(root, dirname(path)), { recursive: true });
      writeFileSync(join(root, path), body);
    }
    git('add', '-A');
    git('commit', '-q', '--allow-empty', '-m', message);
    return git('rev-parse', 'HEAD').slice(0, 12);
  };
  const check = (env = {}, args = [BASE]) => {
    const res = spawnSync(process.execPath, [SCRIPT, ...args], {
      cwd: root,
      env: { ...GIT_ENV, ...env },
      encoding: 'utf8',
    });
    return { status: res.status, out: (res.stdout + res.stderr).trim() };
  };
  git('init', '-q', '-b', BASE);
  commit('chore: start', { 'go.mod': `module ${MODULE}\n` });
  git('switch', '-q', '-c', 'work');
  return { git, commit, check };
}

const passes = (reason) => ({ status: 0, out: `test-first order: ${reason}` });

function assertBroken(got, reason) {
  assert.equal(got.status, 1, got.out);
  assert.equal(got.out.split('\n')[0], `test-first order: broken (${reason})`);
}

test('tests committed before the source pass', (t) => {
  const r = repo(t);
  const tests = r.commit('feat: add a', { 'a_test.go': 'package a\n' });
  const source = r.commit('feat: implement a', { 'a.go': 'package a\n' });
  assert.deepEqual(r.check(), passes(`test first (tests first change in ${tests}, source in ${source})`));
});

test('tests and source in one commit fail', (t) => {
  const r = repo(t);
  const both = r.commit('fix: a', { 'a_test.go': 'package a\n', 'a.go': 'package a\n' });
  assertBroken(r.check(),
    `tests and source first change together in ${both}; the failing test is no commit of its own`);
});

test('source before its tests fails', (t) => {
  const r = repo(t);
  const source = r.commit('feat(ui): a', { 'a.go': 'package a\n' });
  const tests = r.commit('test: a', { 'a_test.go': 'package a\n' });
  assertBroken(r.check(), `source first changes in ${source}, tests only later in ${tests}`);
});

test('source without any test fails and says how to repair it', (t) => {
  const r = repo(t);
  const source = r.commit('feat!: a', { 'a.go': 'package a\n' });
  const got = r.check();
  assertBroken(got, `source first changes in ${source} and no commit changes test files`);
  assert.match(got.out, /git push --force-with-lease/);
  assert.match(got.out, /Test-First-Waived: <reason>/);
});

for (const path of [
  'x/a_test.go', 'ui/app.test.js', 'e2e/ui/a.spec.ts', 'scripts/test-release.sh', 'scripts/test_release.sh',
  'scripts/release-test.sh', 'scripts/release_test.py', 'scripts/a.bats', 'x/testdata/in.yml', 'x/fixtures/in.txt',
  'e2e/pipeline.go', 'tests/a.sh', 'x/__tests__/a.js',
]) {
  test(`${path} counts as a test`, (t) => {
    const r = repo(t);
    r.commit('feat: a', { [path]: 'x\n' });
    r.commit('feat: implement a', { 'a.go': 'package a\n' });
    assert.equal(r.check().status, 0);
  });
}

for (const path of ['README.md', 'docs/dev/x.yml', 'vendor/x/x.go', 'go.sum', 'flake.lock', 'notes.txt', 'LICENSE']) {
  test(`${path} counts as neither test nor source`, (t) => {
    const r = repo(t);
    r.commit('fix: a', { [path]: 'x\n' });
    assert.deepEqual(r.check(), passes('not applicable (no commit changes source files)'));
  });
}

test('a docs file with a non-ASCII name counts as neither test nor source', (t) => {
  const r = repo(t);
  r.commit('fix: a', { 'docs/dev/über.md': 'x\n' });
  assert.deepEqual(r.check(), passes('not applicable (no commit changes source files)'));
});

test('a branch without a feat or fix commit needs no test', (t) => {
  const r = repo(t);
  r.commit('refactor: rename', { 'a.go': 'package a\n' });
  r.commit('ci: pin an action', { 'ci.yml': 'x\n' });
  assert.deepEqual(r.check(), passes('not applicable (no feat or fix commit or PR title)'));
});

test('a feat PR title applies the rule to commits of other types', (t) => {
  const r = repo(t);
  const source = r.commit('chore: a', { 'a.go': 'package a\n' });
  assertBroken(r.check({ PR_TITLE: 'fix(deploy): a' }),
    `source first changes in ${source} and no commit changes test files`);
});

test('a branch without commits of its own passes', (t) => {
  const r = repo(t);
  assert.deepEqual(r.check(), passes(`not applicable (no commit above ${BASE})`));
});

test('commits merged in from the base do not count', (t) => {
  const r = repo(t);
  const tests = r.commit('feat: a', { 'a_test.go': 'package a\n' });
  r.git('switch', '-q', BASE);
  r.commit('feat: unrelated', { 'b.go': 'package b\n' });
  r.git('switch', '-q', 'work');
  r.git('merge', '-q', '--no-ff', '--no-edit', BASE);
  const source = r.commit('feat: implement a', { 'a.go': 'package a\n' });
  assert.deepEqual(r.check(), passes(`test first (tests first change in ${tests}, source in ${source})`));
});

const helper = { 'internal/logtest/logtest.go': 'package logtest\n' };
const importsHelper = `package a\n\nimport _ "${MODULE}/internal/logtest"\n`;

test('a helper package only tests import counts as a test', (t) => {
  const r = repo(t);
  r.commit('fix: a', { ...helper, 'a/a_test.go': importsHelper });
  r.commit('fix: implement a', { 'a/a.go': 'package a\n' });
  assert.equal(r.check().status, 0);
});

test('a helper package committed before the first test importing it counts as a test', (t) => {
  const r = repo(t);
  const tests = r.commit('fix: a', helper);
  r.commit('test: a', { 'a/a_test.go': importsHelper });
  const source = r.commit('fix: implement a', { 'a/a.go': 'package a\n' });
  assert.deepEqual(r.check(), passes(`test first (tests first change in ${tests}, source in ${source})`));
});

test('a helper package that production code imports later stays source', (t) => {
  const r = repo(t);
  const first = r.commit('fix: a', { ...helper, 'a/a_test.go': importsHelper });
  r.commit('fix: implement a', { 'a/a.go': importsHelper });
  assertBroken(r.check(),
    `tests and source first change together in ${first}; the failing test is no commit of its own`);
});

test('a helper package no test imports stays source', (t) => {
  const r = repo(t);
  const first = r.commit('fix: a', { ...helper, 'a/a_test.go': 'package a\n' });
  assertBroken(r.check(),
    `tests and source first change together in ${first}; the failing test is no commit of its own`);
});

test('a waiver trailer with a reason passes and is printed', (t) => {
  const r = repo(t);
  r.commit('fix: a\n\nTest-First-Waived: owner waived it on the PR', { 'a.go': 'package a\n' });
  assert.deepEqual(r.check(), passes('waived (owner waived it on the PR)'));
});

test('a waiver trailer without a reason does not waive', (t) => {
  const r = repo(t);
  const source = r.commit('fix: a\n\nTest-First-Waived:', { 'a.go': 'package a\n' });
  assertBroken(r.check(), `source first changes in ${source} and no commit changes test files`);
});

test('the head argument is checked instead of HEAD', (t) => {
  const r = repo(t);
  r.commit('feat: a', { 'a_test.go': 'package a\n' });
  r.commit('feat: implement a', { 'a.go': 'package a\n' });
  r.git('switch', '-q', '-c', 'other', BASE);
  const source = r.commit('feat: b', { 'b.go': 'package b\n' });
  r.git('switch', '-q', 'work');
  assertBroken(r.check({}, [BASE, 'other']), `source first changes in ${source} and no commit changes test files`);
});

test('an unreadable base is an error, not a verdict', (t) => {
  const r = repo(t);
  const got = r.check({}, ['origin/main']);
  assert.equal(got.status, 2, got.out);
  assert.match(got.out, /cannot list the commits origin\/main\.\.HEAD; run git fetch origin/);
});
