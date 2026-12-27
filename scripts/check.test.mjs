// Behaviour of scripts/check.sh, run in a throwaway tree with stub go, gofmt, make and git.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { chmodSync, copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { delimiter, dirname, join } from 'node:path';
import { test } from 'node:test';

const STUBS = {
  go: `if [ "$1" = list ]; then printf '%s\\n' $GO_LIST; exit "\${GO_LIST_EXIT:-0}"; fi`,
  gofmt: `printf '%s' "$GOFMT_OUT"; [ "\${GOFMT_EXIT:-0}" = 0 ] || exit "$GOFMT_EXIT"`,
  make: '',
  git: `[ "\${GIT_EXIT:-0}" = 0 ] || exit "$GIT_EXIT"
case $1 in diff) printf '%s' "$GIT_DIFF" ;; status) printf '%s' "$GIT_STATUS" ;; esac`,
};

const STEPS = [
  'gofmt', 'build', 'vet', 'no-sleeps', 'e2e-trace', 'action-pins', 'backup-hook',
  'host-colors', 'playwright-pin', 'ci-ui', 'ci-reuse', 'check-gate', 'ui-tokens', 'doc-links', 'docs-sync', 'whatsnew', 'test-first', 'dead-code', 'test',
];
const UI_STEPS = ['ui-fmt', 'ui-lint', 'ui-unit', 'e2e-ui-lint'];
const SKIP = 'skip ui (no UI file changed)';
const CI_ONLY = 'CI only: golangci-lint, govulncheck, CodeQL (Analyze), go test -race, vendor-check, lint-workflows, ' +
  'nix flake check, e2e, e2e-ui, pixel compare, check-baselines, ui-preview-smoke, docker-build, docs, check-pr';

// No user or system config, so rename detection is git's default.
const GIT_ENV = {
  GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1',
  GIT_AUTHOR_NAME: 't', GIT_AUTHOR_EMAIL: 't@example.invalid',
  GIT_COMMITTER_NAME: 't', GIT_COMMITTER_EMAIL: 't@example.invalid',
};

// renamed(from, to) builds a repository whose one commit since origin/main renames from to to.
const renamed = (from, to) => (root) => {
  const git = (...args) => {
    const run = spawnSync('git', args, { cwd: root, encoding: 'utf8', env: { ...process.env, ...GIT_ENV } });
    assert.equal(run.status, 0, `git ${args.join(' ')}: ${run.stderr}`);
  };
  git('init', '-q');
  mkdirSync(dirname(join(root, from)), { recursive: true });
  writeFileSync(join(root, from), 'body\n');
  git('add', from);
  git('commit', '-q', '-m', 'base');
  git('update-ref', 'refs/remotes/origin/main', 'HEAD');
  mkdirSync(dirname(join(root, to)), { recursive: true });
  git('mv', from, to);
  git('commit', '-q', '-m', 'rename');
};

const lines = (names) => names.map((name) => `ok   ${name}`);

// repo(root) replaces the git stub with real git on a throwaway repository.
function check(t, env = {}, args = [], repo) {
  const root = mkdtempSync(join(tmpdir(), 'check-sh-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  mkdirSync(join(root, 'scripts'));
  mkdirSync(join(root, 'bin'));
  const script = join(root, 'scripts', 'check.sh');
  copyFileSync(new URL('check.sh', import.meta.url), script);
  copyFileSync(new URL('ui-changed.mjs', import.meta.url), join(root, 'scripts', 'ui-changed.mjs'));
  chmodSync(script, 0o755);
  const calls = join(root, 'calls');
  writeFileSync(calls, '');
  repo?.(root);
  for (const [name, body] of Object.entries(STUBS)) {
    if (name === 'git' && repo) continue;
    const stub = `#!/bin/sh
echo "${name} $*" >>"$CALLS"
if [ "${name} $*" = "$FAIL_CALL" ]; then echo boom; echo oops >&2; exit 3; fi
${body}
`;
    writeFileSync(join(root, 'bin', name), stub, { mode: 0o755 });
  }
  const run = spawnSync(script, args, {
    encoding: 'utf8',
    env: {
      ...process.env,
      PATH: join(root, 'bin') + delimiter + process.env.PATH,
      CALLS: calls,
      ...(repo && GIT_ENV),
      GO_LIST: 'ex/cmd ex/internal/a',
      ...env,
    },
  });
  return {
    status: run.status,
    out: run.stdout.trimEnd().split('\n'),
    err: run.stderr,
    calls: readFileSync(calls, 'utf8').trimEnd().split('\n'),
  };
}

test('a clean tree prints ok per step, the skip line and the CI only line, and exits 0', (t) => {
  const run = check(t);
  assert.deepEqual(run.out, [...lines(STEPS), SKIP, CI_ONLY]);
  assert.equal(run.status, 0);
});

test('a failing step prints its whole output, the run goes on and exits 1', (t) => {
  const run = check(t, { FAIL_CALL: 'make -s check-no-sleeps' });
  const want = lines(STEPS);
  want.splice(STEPS.indexOf('no-sleeps'), 1, 'FAIL no-sleeps', 'boom', 'oops');
  assert.deepEqual(run.out, [...want, SKIP, CI_ONLY]);
  assert.equal(run.status, 1);
});

test('the check targets of the ui-unit CI job are steps', (t) => {
  const run = check(t);
  for (const target of ['check-host-colors', 'check-playwright-pin', 'check-ci-reuse']) {
    assert.ok(run.calls.includes(`make -s ${target}`), `${target} did not run`);
  }
});

test('gofmt fails and names the unformatted files', (t) => {
  const run = check(t, { GOFMT_OUT: 'cmd/a.go\n' });
  assert.deepEqual(run.out.slice(0, 3), ['FAIL gofmt', 'not formatted, run gofmt -w on:', 'cmd/a.go']);
  assert.equal(run.status, 1);
});

test('gofmt fails when gofmt itself fails without listing a file', (t) => {
  const run = check(t, { GOFMT_EXIT: '2' });
  assert.equal(run.out[0], 'FAIL gofmt');
  assert.equal(run.status, 1);
});

test('build, vet and test leave out node_modules packages', (t) => {
  const run = check(t, { GO_LIST: 'ex/cmd ex/e2e/ui/node_modules/flatted/golang ex/internal/a' });
  for (const verb of ['build', 'vet', 'test']) {
    assert.ok(run.calls.includes(`go ${verb} ex/cmd ex/internal/a`), run.calls.join('\n'));
  }
});

test('a failing go list fails build, vet and test instead of checking nothing', (t) => {
  const run = check(t, { GO_LIST_EXIT: '1' });
  for (const name of ['build', 'vet', 'test']) assert.ok(run.out.includes(`FAIL ${name}`), name);
  assert.equal(run.status, 1);
});

for (const [name, env] of [
  ['a committed static file', { GIT_DIFF: 'internal/ui/static/app.css\n' }],
  ['a committed e2e/ui file', { GIT_DIFF: 'README.md\ne2e/ui/tests/a.spec.ts\n' }],
  ['a modified file', { GIT_STATUS: ' M internal/ui/static/app.css\n' }],
  ['an untracked file', { GIT_STATUS: '?? e2e/ui/tests/new.spec.ts\n' }],
  ['a rename into the UI', { GIT_STATUS: 'R  old.js -> internal/ui/static/new.js\n' }],
  ['a quoted path', { GIT_STATUS: '?? "e2e/ui/a b.ts"\n' }],
  ['a Go file under internal/ui', { GIT_STATUS: ' M internal/ui/static.go\n' }],
  ['the pinned browser image script', { GIT_DIFF: 'scripts/ci-ui.sh\n' }],
]) {
  test(`the UI steps run for ${name}`, (t) => {
    const run = check(t, env);
    assert.deepEqual(run.out, [...lines([...STEPS, ...UI_STEPS]), CI_ONLY]);
    assert.ok(run.calls.includes('git diff --name-only --no-renames origin/main...HEAD'));
  });
}

for (const [name, from, to] of [
  ['out of internal/ui/static', 'internal/ui/static/app.js', 'docs/app.js'],
  ['out of e2e/ui', 'e2e/ui/a.spec.ts', 'e2e/a.spec.ts'],
  ['into a UI directory', 'docs/app.js', 'internal/ui/static/app.js'],
]) {
  test(`the UI steps run for a committed rename ${name}`, (t) => {
    const run = check(t, {}, [], renamed(from, to));
    assert.deepEqual(run.out, [...lines([...STEPS, ...UI_STEPS]), CI_ONLY]);
  });
}

test('the UI steps are skipped for a committed rename outside the UI directories', (t) => {
  const run = check(t, {}, [], renamed('docs/a.md', 'docs/b.md'));
  assert.deepEqual(run.out, [...lines(STEPS), SKIP, CI_ONLY]);
});

test('the UI steps are skipped for paths that only resemble UI paths', (t) => {
  const run = check(t, {
    GIT_DIFF: 'internal/uix/a.go\ndocs/e2e/ui/a.md\n',
    GIT_STATUS: ' M scripts/ci-ui.test.mjs\n',
  });
  assert.deepEqual(run.out, [...lines(STEPS), SKIP, CI_ONLY]);
});

test('a failing UI step exits 1', (t) => {
  const run = check(t, { GIT_STATUS: ' M e2e/ui/a.ts\n', FAIL_CALL: 'make -s ui-lint' });
  assert.ok(run.out.includes('FAIL ui-lint'));
  assert.equal(run.status, 1);
});

test('unlistable changes (no origin/main) exit 1 and say what to do', (t) => {
  const run = check(t, { GIT_EXIT: '128' });
  assert.match(run.err, /cannot list changed files; run git fetch origin/);
  assert.deepEqual(run.out, lines(STEPS));
  assert.equal(run.status, 1);
});

test('a failing UI path rule fails the gate instead of skipping the UI steps', (t) => {
  const run = check(t, {}, [], (root) => {
    writeFileSync(join(root, 'scripts', 'ui-changed.mjs'), 'process.exit(1);\n');
    renamed('docs/a.md', 'docs/b.md')(root);
  });
  assert.match(run.err, /cannot tell whether a UI file changed/);
  assert.equal(run.status, 1);
});

test('an unknown argument exits 2 without running a step', (t) => {
  const run = check(t, {}, ['--fast']);
  assert.match(run.err, /usage: .*\[--self-test\]/);
  assert.equal(run.status, 2);
  assert.deepEqual(run.calls, ['']);
});
