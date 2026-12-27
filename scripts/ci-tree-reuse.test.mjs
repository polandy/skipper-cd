import { test } from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { reuseVerdict } from './ci-tree-reuse.mjs';

const repo = 'owner/repo';
const sha = 'a'.repeat(40);
const head = 'b'.repeat(40);
const tree = 'c'.repeat(40);
const parent = 'e'.repeat(40);

const paths = {
  pulls: `repos/${repo}/commits/${sha}/pulls?per_page=100`,
  commit: `repos/${repo}/git/commits/${sha}`,
  headCommit: `repos/${repo}/git/commits/${head}`,
  compare: `repos/${repo}/compare/${parent}...${head}?per_page=1`,
  runs: `repos/${repo}/actions/workflows/ci.yml/runs?head_sha=${head}&event=pull_request&per_page=100`,
  jobs: `repos/${repo}/actions/runs/20/jobs?filter=latest&per_page=100`,
  turnRuns: `repos/${repo}/actions/workflows/ci.yml/runs?head_sha=${head}&event=push&per_page=100`,
  turnJobs: `repos/${repo}/actions/runs/30/jobs?filter=latest&per_page=100`,
  trainRuns: `repos/${repo}/actions/workflows/ci.yml/runs?branch=fanin/train&event=push&per_page=100`,
  trainJobs: `repos/${repo}/actions/runs/40/jobs?filter=latest&per_page=100`,
};

const pull = (over = {}) => ({ merged_at: '2026-12-22T10:00:00Z', merge_commit_sha: sha, base: { ref: 'main' }, head: { sha: head }, ...over });
const ciRun = (over = {}) => ({ id: 20, head_sha: head, event: 'pull_request', status: 'completed', conclusion: 'success', ...over });
const job = (name, conclusion = 'success') => ({ name, conclusion });
const jobList = (...jobs) => ({ total_count: jobs.length, jobs });

const costly = ['baselines', 'e2e-ui', 'docker-build', 'nix-flake-check'];
const fullSet = (conclusion = 'success') => job('full set', conclusion);
const costlyJobs = (conclusion) => costly.map((name) => job(name, conclusion));

// Switch on: the pull_request run did the quick jobs, the push to fanin/full the costly ones.
const quickRun = () => ({
  runs: { workflow_runs: [ciRun({ conclusion: 'failure' })] },
  jobs: jobList(job('test'), ...costlyJobs('skipped'), fullSet('failure')),
});
const turnRun = (over = {}) => ciRun({ id: 30, event: 'push', head_branch: 'fanin/full', ...over });
const atTurn = (over = {}) => ({
  ...quickRun(),
  turnRuns: { workflow_runs: [turnRun()] },
  turnJobs: jobList(job('test'), ...costlyJobs(), fullSet()),
  ...over,
});

// A train member: its own head has another tree than main.
const trainRun = (over = {}) =>
  ciRun({ id: 40, head_sha: 'f'.repeat(40), event: 'push', head_branch: 'fanin/train', head_commit: { tree_id: tree }, ...over });
const onTrain = (over = {}) => ({
  headCommit: { tree: { sha: 'd'.repeat(40) } },
  trainRuns: { workflow_runs: [trainRun()] },
  trainJobs: jobList(job('test'), ...costlyJobs(), fullSet()),
  ...over,
});

// Answers one green pull request; `over` replaces single answers, a function is called (to throw).
function fake(over = {}) {
  const answers = {
    pulls: [pull()],
    commit: { tree: { sha: tree }, parents: [{ sha: parent }] },
    headCommit: { tree: { sha: tree } },
    compare: { status: 'ahead' },
    runs: { workflow_runs: [ciRun()] },
    jobs: jobList(job('test'), job('e2e-ui'), fullSet()),
    turnRuns: { workflow_runs: [] },
    trainRuns: { workflow_runs: [] },
    ...over,
  };
  return (path) => {
    const key = Object.keys(paths).find((k) => paths[k] === path);
    assert.ok(key, `unexpected API path: ${path}`);
    return typeof answers[key] === 'function' ? answers[key]() : answers[key];
  };
}

function full(over, reason) {
  const verdict = reuseVerdict(repo, sha, fake(over));
  assert.equal(verdict.reuse, false, verdict.reason);
  assert.match(verdict.reason, reason);
}

function reused(over, id = 20) {
  const verdict = reuseVerdict(repo, sha, fake(over));
  assert.equal(verdict.reuse, true, verdict.reason);
  assert.equal(verdict.reason, `run ${id} passed on the same tree`);
}

test('same tree and a green run: reuse', () => reused());

test('same tree and a red run: full', () => {
  full({ runs: { workflow_runs: [ciRun({ conclusion: 'failure' })] } }, /run 20 is completed\/failure/);
});

test('same tree and a pending run: full', () => {
  full({ runs: { workflow_runs: [ciRun({ status: 'in_progress', conclusion: null })] } }, /run 20 is in_progress/);
});

test('the newest run is red, an older one green: full', () => {
  full({ runs: { workflow_runs: [ciRun({ id: 9 }), ciRun({ conclusion: 'failure' })] } }, /run 20 is completed\/failure/);
});

test('the newest run is green, an older one red: reuse', () => {
  reused({ runs: { workflow_runs: [ciRun({ id: 100, head_sha: sha }), ciRun({ id: 9, conclusion: 'failure' }), ciRun()] } });
});

test('a green run with a skipped job: full', () => {
  full({ jobs: jobList(job('test'), job('docker-build', 'skipped')) }, /job docker-build is skipped/);
});

test('a green run with a failed or cancelled job: full', () => {
  full({ jobs: jobList(job('test'), job('lint', 'failure')) }, /job lint is failure/);
  full({ jobs: jobList(job('e2e', 'cancelled')) }, /job e2e is cancelled/);
});

test('a skipped baselines job: reuse', () => {
  reused({ jobs: jobList(job('test'), job('baselines', 'skipped'), fullSet()) });
});

test('a green run without a green `full set`: full', () => {
  full({ jobs: jobList(job('test'), job('e2e-ui')) }, /run 20 has no green `full set`/);
  full({ jobs: jobList(job('test'), fullSet('skipped')) }, /job full set is skipped/);
});

test('the quick jobs on the pull request and the full set on fanin/full: reuse', () => {
  reused(atTurn(), 30);
  // Switch off: both runs did everything.
  reused(atTurn({ runs: { workflow_runs: [ciRun()] }, jobs: jobList(job('test'), ...costlyJobs(), fullSet()) }), 30);
  // An older red run on the ref is replaced by the newer green one.
  reused(atTurn({ turnRuns: { workflow_runs: [turnRun({ id: 29, conclusion: 'failure' }), turnRun()] } }), 30);
});

test('no full set on the head: full', () => {
  full(quickRun(), /run 20 is completed\/failure/);
  for (const over of [{ head_branch: 'main' }, { head_sha: sha }, { event: 'workflow_dispatch' }, { head_branch: undefined }]) {
    full(atTurn({ turnRuns: { workflow_runs: [turnRun(over)] } }), /run 20 is completed\/failure/);
  }
});

test('the run on fanin/full is red, pending, cancelled or incomplete: full, also beside a green pull request run', () => {
  for (const pr of [quickRun(), {}]) {
    const { turnRuns, turnJobs } = atTurn();
    const turn = (over) => ({ turnRuns, turnJobs, ...pr, ...over });
    full(turn({ turnRuns: { workflow_runs: [turnRun({ conclusion: 'failure' })] } }), /run 30 is completed\/failure/);
    full(turn({ turnRuns: { workflow_runs: [turnRun({ conclusion: 'cancelled' })] } }), /run 30 is completed\/cancelled/);
    full(turn({ turnRuns: { workflow_runs: [turnRun({ status: 'queued', conclusion: null })] } }), /run 30 is queued/);
    full(turn({ turnJobs: jobList(...costlyJobs()) }), /run 30 has no green `full set`/);
    full(turn({ turnJobs: jobList(...costlyJobs('skipped'), fullSet()) }), /job baselines is skipped/);
    full(turn({ turnJobs: jobList(job('test', 'skipped'), ...costlyJobs(), fullSet()) }), /job test is skipped/);
    full(turn({ turnRuns: {} }), /workflow_runs is missing/);
  }
});

test('a quick job is not green beside a green fanin/full: full', () => {
  for (const conclusion of ['failure', 'cancelled', 'skipped']) {
    full(atTurn({ jobs: jobList(job('test'), job('lint', conclusion), ...costlyJobs('skipped'), fullSet('failure')) }), new RegExp(`job lint is ${conclusion}`));
  }
  full(atTurn({ jobs: jobList(job('test'), job('docker-build', 'failure'), fullSet('failure')) }), /job docker-build is failure/);
  full(atTurn({ jobs: jobList(...costlyJobs('skipped'), fullSet('failure')) }), /run 20 ran no quick job/);
  full(atTurn({ runs: { workflow_runs: [ciRun({ status: 'in_progress', conclusion: null })] } }), /run 20 is in_progress/);
});

test('a green train commit with the same tree: reuse', () => {
  reused(onTrain(), 40);
  reused(onTrain({ pulls: [] }), 40);
});

test('the train commit has another tree, ref or event: full', () => {
  for (const over of [
    { head_commit: { tree_id: 'd'.repeat(40) } },
    { head_commit: null },
    { head_commit: {} },
    { head_branch: 'fanin/full' },
    { event: 'pull_request' },
  ]) {
    full(onTrain({ trainRuns: { workflow_runs: [trainRun(over)] } }), /tree differs.*; no push run of ci\.yml on fanin\/train has the same tree/);
  }
});

test('the train run is red, pending or incomplete: full', () => {
  full(onTrain({ trainRuns: { workflow_runs: [trainRun({ conclusion: 'failure' })] } }), /run 40 is completed\/failure/);
  full(onTrain({ trainRuns: { workflow_runs: [trainRun({ id: 39 }), trainRun({ status: 'in_progress', conclusion: null })] } }), /run 40 is in_progress/);
  full(onTrain({ trainJobs: jobList(job('test'), ...costlyJobs()) }), /run 40 has no green `full set`/);
  for (const name of ['test', 'baselines']) {
    full(onTrain({ trainJobs: jobList(job(name, 'skipped'), fullSet()) }), new RegExp(`job ${name} is skipped`));
  }
  full(onTrain({ trainRuns: () => apiError() }), /could not read .*fanin\/train.*HTTP 502/);
  full(onTrain({ trainJobs: () => apiError() }), /could not read .*runs\/40\/jobs.*HTTP 502/);
});

test('different tree: full', () => {
  full({ headCommit: { tree: { sha: 'd'.repeat(40) } } }, /tree differs from the pull request head/);
});

// The pull_request run tests the merge into main, so the head must already hold all of main.
test('the head does not contain the previous main: full', () => {
  for (const status of ['diverged', 'behind']) {
    full({ compare: { status } }, new RegExp(`does not contain ${parent}, the previous main \\(${status}\\)`));
  }
});

test('the head is the previous main itself: reuse', () => reused({ compare: { status: 'identical' } }));

test('no pull request: full', () => {
  full({ pulls: [] }, /0 merged pull requests/);
});

test('two merged pull requests: full', () => {
  full({ pulls: [pull(), pull()] }, /2 merged pull requests/);
});

test('an unmerged pull request: full', () => {
  full({ pulls: [pull({ merged_at: null })] }, /0 merged pull requests/);
});

test('the pull request was merged as another commit: full', () => {
  full({ pulls: [pull({ merge_commit_sha: head })] }, /0 merged pull requests/);
});

test('the pull request went into another branch: full', () => {
  full({ pulls: [pull({ base: { ref: 'release' } })] }, /0 merged pull requests/);
});

test('no ci run on the head: full', () => {
  full({ runs: { workflow_runs: [] } }, /no pull_request run of ci\.yml/);
  full({ runs: { workflow_runs: [ciRun({ event: 'workflow_dispatch' })] } }, /no pull_request run of ci\.yml/);
});

test('more jobs than one page: full', () => {
  full({ jobs: { total_count: 101, jobs: Array.from({ length: 100 }, (_, i) => job(`j${i}`)) } }, /100 of 101 jobs/);
});

test('a run without jobs: full', () => {
  full({ jobs: jobList() }, /0 of 0 jobs/);
});

const apiError = () => {
  throw new Error('HTTP 502');
};
for (const [call, path] of Object.entries(paths)) {
  test(`API error: full (${call})`, () => {
    const base = { turnJobs: atTurn(), trainRuns: { pulls: [] }, trainJobs: onTrain() }[call] ?? {};
    const verdict = reuseVerdict(repo, sha, fake({ ...base, [call]: apiError }));
    assert.equal(verdict.reuse, false);
    assert.ok(verdict.reason.includes(`could not read ${path}: HTTP 502`), verdict.reason);
  });
}

test('malformed JSON: full', () => {
  full({ runs: () => JSON.parse('<html>') }, /could not read .*\/runs\?.*JSON/);
});

test('a field is missing: full', () => {
  full({ pulls: { message: 'Not Found' } }, /pull request list is missing/);
  full({ pulls: [pull({ head: undefined })] }, /head\.sha is missing/);
  full({ commit: {} }, /tree\.sha is missing/);
  full({ commit: { tree: { sha: '' } }, headCommit: { tree: { sha: '' } } }, /tree\.sha is missing/);
  full({ headCommit: {} }, /tree\.sha is missing/);
  full({ commit: { tree: { sha: tree } } }, /parents is missing/);
  full({ commit: { tree: { sha: tree }, parents: [] } }, /parents is missing/);
  full({ compare: {} }, /previous main \(undefined\)/);
  full({ runs: {} }, /workflow_runs is missing/);
  full({ runs: { workflow_runs: [ciRun(), ciRun({ id: undefined })] } }, /run id is missing/);
  full({ jobs: { jobs: [job('test')] } }, /1 of undefined jobs/);
  full({ jobs: { total_count: 1 } }, /jobs is missing/);
  full({ jobs: jobList({ name: 'test' }) }, /job test is undefined/);
});

test('no commit argument: full', () => {
  const read = () => assert.fail('no API call without a commit');
  assert.deepEqual(reuseVerdict(repo, undefined, read), { reuse: false, reason: 'no repository or commit given' });
  assert.deepEqual(reuseVerdict(undefined, sha, read), { reuse: false, reason: 'no repository or commit given' });
});

test('command line: no commit argument exits 1 and says why', () => {
  const script = fileURLToPath(new URL('./ci-tree-reuse.mjs', import.meta.url));
  assert.throws(
    () => execFileSync(process.execPath, [script, repo], { encoding: 'utf8', stdio: 'pipe' }),
    (e) => e.status === 1 && e.stdout === 'full run: no repository or commit given\n',
  );
});
