// Behaviour of scripts/ci-ui.sh and the Playwright pin check, run in a throwaway tree with a stub docker.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { chmodSync, copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { delimiter, dirname, join } from 'node:path';
import { test } from 'node:test';

const IMAGE = 'mcr.microsoft.com/playwright:v1.65.2-noble';

// Logs one line per call; `image inspect` succeeds once an image was loaded or pulled.
const DOCKER_STUB = `#!/bin/sh
echo "$*" >> "$DOCKER_LOG"
case $1 in
  load) [ "\${LOAD_EXIT:-0}" = 0 ] || exit "$LOAD_EXIT"; [ -n "$LOAD_WITHOUT_IMAGE" ] || : > "$HAVE_IMAGE" ;;
  pull) [ "\${PULL_EXIT:-0}" = 0 ] || exit "$PULL_EXIT"; : > "$HAVE_IMAGE" ;;
  image) [ -e "$HAVE_IMAGE" ] ;;
  save) echo saved > "$3" ;;
esac
`;

function tree(t, files) {
  const root = mkdtempSync(join(tmpdir(), 'ci-ui-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  for (const [path, content] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), content);
  }
  return root;
}

const GO_STUB = `#!/bin/sh
[ "\${GO_EXIT:-0}" = 0 ] || exit "$GO_EXIT"
[ "$*" = "env GOROOT" ] && echo /opt/go
`;

function ciUI(t, args, { env = {}, tarball } = {}) {
  const root = tree(t, { 'bin/docker': DOCKER_STUB, 'bin/go': GO_STUB, 'scripts/.keep': '' });
  chmodSync(join(root, 'bin/docker'), 0o755);
  chmodSync(join(root, 'bin/go'), 0o755);
  copyFileSync(new URL('ci-ui.sh', import.meta.url), join(root, 'scripts/ci-ui.sh'));
  const archive = join(root, 'image.tar');
  if (tarball !== undefined) writeFileSync(archive, tarball);
  const log = join(root, 'docker.log');
  const run = spawnSync('bash', [join(root, 'scripts/ci-ui.sh'), ...args.map((a) => (a === 'ARCHIVE' ? archive : a))], {
    encoding: 'utf8',
    env: {
      PATH: `${join(root, 'bin')}${delimiter}${process.env.PATH}`,
      DOCKER_LOG: log,
      HAVE_IMAGE: join(root, 'have-image'),
      ...env,
    },
  });
  const calls = existsSync(log) ? readFileSync(log, 'utf8').trim().split('\n') : [];
  return { ...run, calls, root, archive };
}

test('image prints the pinned reference', (t) => {
  const run = ciUI(t, ['image']);
  assert.equal(run.status, 0, run.stderr);
  assert.equal(run.stdout, `${IMAGE}\n`);
});

test('load takes a cached archive without any pull', (t) => {
  const run = ciUI(t, ['load', 'ARCHIVE'], { tarball: 'cached' });
  assert.equal(run.status, 0, run.stderr);
  assert.deepEqual(run.calls, [`load -i ${run.archive}`, `image inspect ${IMAGE}`]);
});

for (const [name, tarball] of [['a missing', undefined], ['an empty', '']]) {
  test(`load pulls once and saves ${name} archive`, (t) => {
    const run = ciUI(t, ['load', 'ARCHIVE'], { tarball });
    assert.equal(run.status, 0, run.stderr);
    assert.deepEqual(run.calls, [`pull ${IMAGE}`, `save -o ${run.archive} ${IMAGE}`]);
    assert.equal(readFileSync(run.archive, 'utf8'), 'saved\n');
  });
}

test('load pulls when the archive does not hold the pinned image', (t) => {
  const run = ciUI(t, ['load', 'ARCHIVE'], { tarball: 'other', env: { LOAD_WITHOUT_IMAGE: '1' } });
  assert.equal(run.status, 0, run.stderr);
  assert.deepEqual(run.calls.slice(2), [`pull ${IMAGE}`, `save -o ${run.archive} ${IMAGE}`]);
});

test('a failed pull fails once and saves nothing', (t) => {
  const run = ciUI(t, ['load', 'ARCHIVE'], { env: { PULL_EXIT: '7' } });
  assert.equal(run.status, 7);
  assert.deepEqual(run.calls, [`pull ${IMAGE}`]);
});

test('a failed load of the archive fails and neither pulls nor saves', (t) => {
  const run = ciUI(t, ['load', 'ARCHIVE'], { tarball: 'broken', env: { LOAD_EXIT: '5' } });
  assert.equal(run.status, 5);
  assert.deepEqual(run.calls, [`load -i ${run.archive}`]);
});

test('run starts the command in the image with the checkout, the Go toolchain and the caller as user', (t) => {
  const run = ciUI(t, ['run', 'e2e/ui', 'npx', 'playwright', 'test']);
  assert.equal(run.status, 0, run.stderr);
  const user = `${process.getuid()}:${process.getgid()}`;
  assert.deepEqual(run.calls, [
    `run --rm --init --pull never --user ${user} -e HOME=/tmp -e CI -e RUN_SNAPSHOTS -e SKIPPER_E2E_BIN` +
      ` -v /opt/go:/usr/local/go:ro -e PATH=/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin` +
      ` -v ${run.root}:/work -w /work/e2e/ui ${IMAGE} npx playwright test`,
  ]);
});

// Without Go in the container, specs that build a binary would skip instead of fail.
test('run fails without a Go toolchain and starts no container', (t) => {
  const run = ciUI(t, ['run', 'e2e/ui', 'true'], { env: { GO_EXIT: '3' } });
  assert.equal(run.status, 3);
  assert.deepEqual(run.calls, []);
});

for (const args of [[], ['load'], ['run'], ['run', 'e2e/ui'], ['pull']]) {
  test(`rejects "${args.join(' ')}" with the usage and no docker call`, (t) => {
    const run = ciUI(t, args);
    assert.equal(run.status, 2);
    assert.match(run.stderr, /^usage: scripts\/ci-ui\.sh /);
    assert.deepEqual(run.calls, []);
  });
}

function pinCheck(t, { script = '1.65.2', npm = '1.65.2' } = {}) {
  const root = tree(t, {
    'scripts/ci-ui.sh': `IMAGE=mcr.microsoft.com/playwright:v${script}-noble\n`,
    'e2e/ui/package.json': `{ "devDependencies": { "@playwright/test": "${npm}" } }\n`,
    'e2e/ui/package-lock.json': `"node_modules/@playwright/test": {\n  "version": "${npm}"\n}\n`,
    'flake.nix': `# @playwright/test ${npm}\n`,
  });
  copyFileSync(new URL('check-playwright-pin.sh', import.meta.url), join(root, 'scripts/check-playwright-pin.sh'));
  return spawnSync('sh', [join(root, 'scripts/check-playwright-pin.sh')], { encoding: 'utf8' });
}

test('the pin check passes when the script and the npm pins agree', (t) => {
  const run = pinCheck(t);
  assert.equal(run.status, 0, run.stdout);
  assert.match(run.stdout, /OK: all pinned to 1\.65\.2\./);
});

test('the pin check fails on a wrong version in scripts/ci-ui.sh', (t) => {
  const run = pinCheck(t, { script: '1.64.0' });
  assert.equal(run.status, 1);
  assert.match(run.stdout, /scripts\/ci-ui\.sh +1\.64\.0/);
  assert.match(run.stdout, /ERROR: the Playwright pins above are not all the same version\./);
});
