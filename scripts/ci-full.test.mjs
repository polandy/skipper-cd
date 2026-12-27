// The decisions of ci-full.mjs, and ci.yml run through them: `full set` must never pass on work that did not run.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const script = fileURLToPath(new URL('./ci-full.mjs', import.meta.url));
const workflow = readFileSync(new URL('../.github/workflows/ci.yml', import.meta.url), 'utf8');

const costly = ['baselines', 'e2e-ui', 'docker-build', 'nix-flake-check'];
const quick = ['test', 'ui-unit', 'e2e', 'ui-tokens', 'ui-preview-smoke', 'lint', 'lint-workflows', 'govulncheck'];
const all = [...costly, ...quick].sort();
const rerun = 'gh run rerun 4711';

// One run of the script as the runner starts it; `context` overrides an ordinary pull request.
function runScript(mode, { payload, ...env }) {
  const dir = mkdtempSync(join(tmpdir(), 'ci-full-set-'));
  try {
    const output = join(dir, 'output');
    const eventPath = join(dir, 'event.json');
    writeFileSync(output, '');
    writeFileSync(eventPath, typeof payload === 'string' ? payload : JSON.stringify(payload ?? {}));
    const run = spawnSync(process.execPath, [script, mode], {
      encoding: 'utf8',
      env: { PATH: process.env.PATH, GITHUB_OUTPUT: output, GITHUB_EVENT_PATH: eventPath, ...env },
    });
    const outputs = Object.fromEntries(readFileSync(output, 'utf8').split('\n').filter(Boolean).map((l) => l.split('=')));
    return { status: run.status, log: run.stdout + run.stderr, outputs };
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

const context = (event, ref, over = {}) => ({
  GITHUB_EVENT_NAME: event,
  GITHUB_REF: ref,
  GITHUB_REPOSITORY: 'owner/repo',
  GITHUB_WORKFLOW_REF: `owner/repo/.github/workflows/ci.yml@${ref}`,
  GITHUB_RUN_ID: '4711',
  GITHUB_RUN_ATTEMPT: '1',
  FULL_AT_TURN: '',
  ...over,
});
const pullRequest = (headRef, over = {}, headRepo = 'owner/repo', login = 'someone') =>
  context('pull_request', 'refs/pull/12/merge', {
    payload: { pull_request: { user: { login }, head: { ref: headRef, repo: headRepo && { full_name: headRepo } } } },
    ...over,
  });
const push = (branch, over) => context('push', `refs/heads/${branch}`, over);
const releaseBot = 'polandy-release[bot]';
const releaseBranch = 'release-please--branches--main';
const release = (over, headRepo) => pullRequest(releaseBranch, over, headRepo, releaseBot);
const called = { GITHUB_WORKFLOW_REF: 'owner/repo/.github/workflows/docker.yml@refs/tags/v1.2.3' };
const on = { FULL_AT_TURN: 'true' };
const releaseOnly = { FULL_AT_TURN: 'release' };

const jobIn = (yml, id) => yml.match(new RegExp(`^ {2}${id}:\\n(?:(?: {4}.*)?\\n)+`, 'm'))?.[0] ?? '';
const jobIds = (yml) => [...yml.slice(yml.indexOf('\njobs:\n')).matchAll(/^ {2}([\w-]+):$/gm)].map(([, id]) => id);
const needsOf = (job) => (job.match(/^ {4}needs: (.*)$/m)?.[1] ?? '').split(/[[\],\s]+/).filter(Boolean);

// Evaluates a job's `if` as Actions would; an unknown term fails the test.
function starts(job, event, needs) {
  const condition = job.match(/^ {4}if: (.*)$/m)?.[1].replace(/^\$\{\{ (.*) \}\}$/, '$1');
  if (condition === undefined) return needsOf(job).every((id) => needs[id].result === 'success');
  const js = condition
    .replaceAll('!cancelled()', 'true')
    .replaceAll('always()', 'true')
    .replaceAll('github.event_name', JSON.stringify(event))
    .replace(/needs\.([\w-]+)\.outputs\.(\w+)/g, (_, id, name) => JSON.stringify(needs[id]?.outputs[name] ?? ''));
  assert.match(js, /^(?:"[^"]*"|'[^']*'|true|==|!=|&&|\|\||[\s()])+$/, `unknown term in: ${condition}`);
  return Function(`return (${js});`)();
}

// Plays one run of ci.yml: `ran` are the jobs that started, `gate` is what `full set` answers.
function play(ctx, { uiChanged = false, proven = false, results = {}, yml = workflow, reuseFails = false } = {}) {
  const plan = runScript('plan', ctx).outputs;
  const compare = String(plan.event !== 'pull_request' || uiChanged);
  const reuse = String(proven && plan.event === 'push' && ctx.GITHUB_REF === 'refs/heads/main');
  const needs = { reuse: reuseFails ? { result: 'failure', outputs: {} } : { result: 'success', outputs: { ...plan, compare, reuse } } };
  const gateJob = jobIn(yml, 'full-set');
  for (const id of jobIds(yml).filter((j) => j !== 'reuse' && j !== 'full-set')) {
    const started = starts(jobIn(yml, id), ctx.GITHUB_EVENT_NAME, needs);
    needs[id] = { result: started ? (results[id] ?? 'success') : 'skipped', outputs: {} };
  }
  const ran = Object.keys(needs).filter((id) => id !== 'reuse' && needs[id].result !== 'skipped').sort();
  assert.ok(starts(gateJob, ctx.GITHUB_EVENT_NAME, needs), '`full set` was skipped');
  const NEEDS = JSON.stringify(Object.fromEntries(needsOf(gateJob).map((id) => [id, needs[id]])));
  return { ran, gate: runScript('gate', { ...ctx, NEEDS, COMPARE: compare }) };
}

const green = (gate) => assert.equal(gate.status, 0, gate.log);
function red(gate, reason) {
  assert.equal(gate.status, 1, gate.log);
  assert.match(gate.log, /^::error::/m);
  assert.match(gate.log, reason);
}

// Every run that must do everything: [name, context].
const fullRuns = [
  ['an ordinary pull request, switch unset', pullRequest('feat/x', { FULL_AT_TURN: undefined })],
  ...['', 'false', 'TRUE', '1', ' true'].map((v) => [`an ordinary pull request, switch "${v}"`, pullRequest('feat/x', { FULL_AT_TURN: v })]),
  ['a fork, which sees no variables', pullRequest('feat/x', {}, 'fork/repo')],
  ['a push to main', push('main')],
  ['a push to main, switch on', push('main', on)],
  ['fanin/full, switch off', push('fanin/full')],
  ['fanin/train, switch off', push('fanin/train')],
  ['fanin/train, switch on', push('fanin/train', on)],
  ['fanin/full, switch on', push('fanin/full', on)],
  ['an ordinary pull request, switch "release"', pullRequest('feat/x', releaseOnly)],
  ['fanin/full, switch "release"', push('fanin/full', releaseOnly)],
  ['a push to main, switch "release"', push('main', releaseOnly)],
  ...[undefined, '', 'false', 'Release', 'TRUE', 'release ', 'true,release'].map((v) => [`the first run of a release PR, switch "${v}"`, release({ FULL_AT_TURN: v })]),
  ['a dispatch, switch on', context('workflow_dispatch', 'refs/heads/update_flake_lock_action', on)],
  ['a dispatch on fanin/full, switch on', context('workflow_dispatch', 'refs/heads/fanin/full', on)],
  ['a tag named like the ref, switch on', context('push', 'refs/tags/fanin/full', on)],
  ['the second attempt of a release PR', release({ GITHUB_RUN_ATTEMPT: '2', ...releaseOnly })],
  ['the third attempt of a release PR, switch on', release({ GITHUB_RUN_ATTEMPT: '3', ...on })],
  ['a release branch name from a fork', release(releaseOnly, 'fork/repo')],
  ['a release branch name from a deleted fork', release(releaseOnly, null)],
  ...['release-please--evil', `${releaseBranch}--components--x`, `my-${releaseBranch}`, 'Release-Please--branches--main', 'release-please--branches--main2'].map(
    (b) => [`the release bot on a branch named ${b}`, pullRequest(b, releaseOnly, undefined, releaseBot)],
  ),
  ...['someone', 'polandy-release', 'Polandy-Release[bot]', 'dependabot[bot]', undefined].map(
    (login) => [`the release branch by ${login}`, pullRequest(releaseBranch, { ...releaseOnly, payload: { pull_request: { user: login && { login }, head: { ref: releaseBranch, repo: { full_name: 'owner/repo' } } } } })],
  ),
  ['a pull request whose event cannot be read', pullRequest('', { payload: '<html>', ...releaseOnly })],
  ['a release tag through docker.yml, switch on', context('push', 'refs/tags/v1.2.3', { ...called, ...on })],
  ['a call on fanin/full, switch on', push('fanin/full', { ...called, ...on })],
  ['a call from a release PR, switch on', release({ ...called, ...on })],
  ['a call from a pull request, switch on', pullRequest('feat/x', { ...called, ...on })],
  ['a run without a workflow ref, switch on', pullRequest('feat/x', { GITHUB_WORKFLOW_REF: undefined, ...on })],
];

for (const [name, ctx] of fullRuns) {
  test(`everything runs: ${name}`, () => {
    const { ran, gate } = play(ctx, { uiChanged: true });
    assert.deepEqual(ran, all);
    green(gate);
  });
}

test('a call and a push compare pixels and reuse nothing', () => {
  for (const ctx of [pullRequest('feat/x', called), push('main', called)]) {
    assert.deepEqual(play(ctx, { proven: true }).ran, all);
  }
});

test('switch on: a pull request runs the quick jobs and `full set` is red', () => {
  for (const uiChanged of [true, false]) {
    const { ran, gate } = play(pullRequest('feat/x', on), { uiChanged });
    assert.deepEqual(ran, [...quick].sort());
    red(gate, /runs at the merge turn, on a push to fanin\/full/);
  }
});

// GitHub reads the newest check of a name, so a quick job skipped here would hide a red one of the pull request.
test('a quick job that is not green on a fanin ref makes `full set` red', () => {
  for (const ctx of [push('fanin/full', on), push('fanin/train', on), push('fanin/full')]) {
    for (const id of quick) {
      const { gate } = play(ctx, { results: { [id]: 'failure' } });
      red(gate, new RegExp(`${id} is failure`));
    }
    for (const result of ['cancelled', 'skipped']) red(play(ctx, { results: { lint: result } }).gate, new RegExp(`lint is ${result}`));
    const { test: _, ...missing } = okNeeds();
    red(gateOf(ctx, missing), /test is missing/);
  }
});

test('elsewhere a quick job answers in its own check', () => {
  green(play(pullRequest('feat/x'), { results: { lint: 'failure' } }).gate);
});

test('a Dependabot pull request, which merges by itself, has a red `full set` until the merge turn', () => {
  const { ran, gate } = play(pullRequest('dependabot/docker/x', on, undefined, 'dependabot[bot]'));
  assert.deepEqual(ran, [...quick].sort());
  red(gate, /runs at the merge turn/);
});

test('the first run of a release PR runs the quick jobs and `full set` names the command', () => {
  for (const over of [releaseOnly, on]) {
    const { ran, gate } = play(release(over), { uiChanged: true });
    assert.deepEqual(ran, [...quick].sort());
    red(gate, new RegExp(rerun));
  }
});

test('re-running only the failed job of a release PR stays red', () => {
  const skipped = Object.fromEntries(costly.map((id) => [id, { result: 'skipped', outputs: {} }]));
  const NEEDS = JSON.stringify({ reuse: { result: 'success', outputs: { costly: 'false' } }, ...skipped });
  red(runScript('gate', release({ GITHUB_RUN_ATTEMPT: '2', NEEDS, COMPARE: 'false', ...releaseOnly })), new RegExp(rerun));
});

test('a pull request without UI changes needs no baselines', () => {
  const { ran, gate } = play(pullRequest('feat/x'));
  assert.deepEqual(ran, all.filter((id) => id !== 'baselines'));
  green(gate);
  assert.match(gate.log, /baselines: not needed/);
});

test('main with a proven tree runs what it runs today', () => {
  const { ran, gate } = play(push('main'), { proven: true });
  assert.deepEqual(ran, ['baselines', 'e2e-ui', 'test', 'ui-unit']);
  green(gate);
});

test('a failed decision job runs everything', () => {
  for (const ctx of [pullRequest('feat/x', on), push('fanin/full', on), release(releaseOnly)]) {
    const { ran, gate } = play(ctx, { reuseFails: true });
    assert.deepEqual(ran, all);
    green(gate);
  }
});

test('a costly job that failed, was cancelled or was skipped makes `full set` red', () => {
  for (const ctx of [pullRequest('feat/x'), push('main'), push('fanin/full', on), push('fanin/train', on), release({ GITHUB_RUN_ATTEMPT: '2', ...releaseOnly })]) {
    for (const id of costly) {
      for (const result of ['failure', 'cancelled', 'skipped']) {
        const { gate } = play(ctx, { uiChanged: true, results: { [id]: result } });
        red(gate, new RegExp(`${id} is ${result}`));
      }
    }
  }
});

const okNeeds = () => ({
  reuse: { result: 'success', outputs: { reuse: 'false' } },
  ...Object.fromEntries(all.map((id) => [id, { result: 'success', outputs: {} }])),
});
const gateOf = (ctx, needs, COMPARE = 'true') => runScript('gate', { ...ctx, NEEDS: JSON.stringify(needs), COMPARE });

test('a skip counts only for its own reason', () => {
  const skip = (id, reuse = {}) => ({ ...okNeeds(), [id]: { result: 'skipped', outputs: {} }, reuse: { result: 'success', outputs: { reuse: 'true' }, ...reuse } });
  green(gateOf(push('main'), skip('docker-build')));
  red(gateOf(push('main'), skip('docker-build', { result: 'failure' })), /docker-build is skipped/);
  red(gateOf(push('main'), skip('docker-build', { outputs: { reuse: 'false' } })), /docker-build is skipped/);
  red(gateOf(push('main'), skip('docker-build', { outputs: undefined })), /docker-build is skipped/);
  red(gateOf(push('main'), skip('e2e-ui')), /e2e-ui is skipped/);
  red(gateOf(push('main'), skip('baselines'), 'false'), /baselines is skipped/);
  red(gateOf(push('main', called), skip('docker-build')), /docker-build is skipped/);
  red(gateOf(push('fanin/full', on), skip('docker-build')), /docker-build is skipped/);
  red(gateOf(pullRequest('feat/x'), skip('docker-build')), /docker-build is skipped/);
  green(gateOf(pullRequest('feat/x'), skip('baselines'), 'false'));
  red(gateOf(pullRequest('feat/x'), skip('baselines'), ''), /baselines is skipped/);
  red(gateOf(pullRequest('feat/x', called), skip('baselines'), 'false'), /baselines is skipped/);
});

test('unknown results make `full set` red', () => {
  const { 'nix-flake-check': _, ...missing } = okNeeds();
  red(gateOf(push('main'), missing), /nix-flake-check is missing/);
  red(gateOf(push('main'), {}), /e2e-ui is missing/);
  red(runScript('gate', push('main')), /cannot read the job results/);
  red(runScript('gate', push('main', { NEEDS: '<html>' })), /cannot read the job results/);
  red(runScript('gate', push('main', { NEEDS: 'null' })), /cannot read the job results/);
});

test('an unknown mode fails', () => {
  const run = runScript('', push('main'));
  assert.equal(run.status, 2);
  assert.match(run.log, /usage: .*ci-full\.mjs plan\|gate/);
});

// What ci.yml must hold beside the job conditions played above.
function problems(yml) {
  const found = [];
  const need = (ok, problem) => ok || found.push(problem);
  const gate = jobIn(yml, 'full-set');
  need(/^ {4}name: full set$/m.test(gate), 'the summary job is not named `full set`');
  need(/^ {4}if: always\(\)$/m.test(gate), '`full set` can be skipped');
  need(!/continue-on-error/.test(gate), '`full set` may fail and stay green');
  for (const id of ['reuse', ...all]) need(needsOf(gate).includes(id), `\`full set\` does not need ${id}`);
  need(!/^ {6,8}(- )?if:/m.test(gate), 'a step of `full set` is conditional');
  need(/^ {8}run: node scripts\/ci-full\.mjs gate$/m.test(gate), '`full set` does not run the gate');
  need(gate.includes('NEEDS: ${{ toJSON(needs) }}'), 'the gate gets no job results');
  need(gate.includes('COMPARE: ${{ steps.pixels.outputs.compare }}'), 'the gate does not check the changed files itself');
  need(/^ {8}run: node scripts\/ui-changed\.mjs ci$/m.test(gate), '`full set` does not look at the changed files');
  const reuse = jobIn(yml, 'reuse');
  need(reuse.includes('costly: ${{ steps.plan.outputs.costly }}'), 'reuse does not output costly');
  for (const job of [reuse, gate]) {
    need(job.includes('FULL_AT_TURN: ${{ vars.FULL_AT_TURN }}'), 'a decision does not see the switch');
    need(/^ {8}run: node scripts\/ci-full\.mjs plan$/m.test(job), 'a job does not run the plan');
    need(!job.includes('EVENT: ${{ github.event_name }}'), 'a step takes a call for its caller\'s event');
  }
  need(!/^ {4}if:/m.test(reuse), 'the decision job is conditional');
  need(/^ {2}push:\n {4}branches: \[main, fanin\/full, fanin\/train\]$/m.test(yml), 'a push to the refs starts no run');
  const known = ['reuse', 'full-set', ...all].sort();
  need(jobIds(yml).sort().join() === known.join(), 'a job is named neither quick nor costly in this test');
  return found;
}

test('a push to the fanin refs builds no branch image', () => {
  const docker = readFileSync(new URL('../.github/workflows/docker.yml', import.meta.url), 'utf8');
  const ignored = docker.match(/^ {4}branches-ignore:\n((?: {6}- .*\n)+)/m)?.[1] ?? '';
  for (const branch of ['fanin/full', 'fanin/train']) assert.match(ignored, new RegExp(`^ {6}- ${branch}$`, 'm'));
});

test('ci.yml ends in `full set`', () => assert.deepEqual(problems(workflow), []));

for (const [name, from, to, problem] of [
  ['a summary job that can be skipped', 'if: always()', "if: ${{ !cancelled() && needs.reuse.outputs.costly != 'false' }}", '`full set` can be skipped'],
  ['a forgotten costly job', 'docker-build, nix-flake-check]', 'docker-build]', '`full set` does not need nix-flake-check'],
  ['a forgotten quick job', ' lint, lint-workflows,', ' lint-workflows,', '`full set` does not need lint'],
  ['a new job nobody named', '\n  full-set:\n', '\n  shard-9:\n    runs-on: x\n\n  full-set:\n', 'a job is named neither quick nor costly in this test'],
  ['a gate that only plans', 'ci-full.mjs gate', 'ci-full.mjs plan', '`full set` does not run the gate'],
]) {
  test(`the guard fails for ${name}`, () => {
    const mutated = workflow.replace(from, to);
    assert.notEqual(mutated, workflow, 'the mutation changed nothing');
    assert.ok(problems(mutated).includes(problem), problems(mutated).join('\n'));
  });
}
