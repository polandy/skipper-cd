// Which runs of ci.yml share a concurrency group: a pull_request run must never cancel a run of main.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const workflow = readFileSync(new URL('../.github/workflows/ci.yml', import.meta.url), 'utf8');
const block = workflow.match(/^concurrency:\n((?: {2}.*\n)+)/m)?.[1] ?? '';

// Actions' `==`, `&&` and `||` behave as in JS for these operands; a missing property is null there.
function evaluate(expression, github) {
  const js = expression
    .replace(/==/g, '===')
    .replace(/\bgithub(\.\w+)+/g, (path) => path.replaceAll('.', '?.'));
  return new Function('github', `return (${js});`)(github);
}

function setting(key) {
  const value = block.match(new RegExp(`^ {2}${key}: (.*)$`, 'm'))?.[1];
  assert.ok(value, `ci.yml: no concurrency ${key}`);
  return value;
}

const group = (github) =>
  setting('group').replace(/\$\{\{ (.*?) \}\}/g, (_, expression) => evaluate(expression, github));

function cancels(github) {
  const expression = setting('cancel-in-progress').match(/^\$\{\{ (.*) \}\}$/)?.[1];
  assert.ok(expression, 'ci.yml: cancel-in-progress is not one expression');
  return evaluate(expression, github);
}

const run = (event_name, ref, { workflow: name = 'CI', number } = {}) => ({
  workflow: name,
  event_name,
  ref,
  event: number === undefined ? {} : { pull_request: { number } },
});

const mainPush = run('push', 'refs/heads/main');
const openPR = run('pull_request', 'refs/pull/12/merge', { number: 12 });
// GitHub gives a merged PR's event the base branch as ref.
const mergedPR = run('pull_request', 'refs/heads/main', { number: 12 });
// A called workflow sees the caller's name, event and ref.
const releaseTag = run('push', 'refs/tags/v1.2.3', { workflow: 'docker' });

test('a pull_request run is grouped by its PR number, open or merged', () => {
  assert.equal(group(openPR), 'ci-CI-12');
  assert.equal(group(mergedPR), 'ci-CI-12');
  assert.equal(group(run('pull_request', 'refs/heads/main', { number: 130 })), 'ci-CI-130');
});

test('every other run is grouped by its ref', () => {
  assert.equal(group(mainPush), 'ci-CI-refs/heads/main');
  assert.equal(group(run('workflow_dispatch', 'refs/heads/main')), 'ci-CI-refs/heads/main');
  assert.equal(group(releaseTag), 'ci-docker-refs/tags/v1.2.3');
});

test('a pull_request run and a push to a fanin ref cancel the running one', () => {
  for (const branch of ['fanin/full', 'fanin/train']) {
    const push = run('push', `refs/heads/${branch}`);
    assert.equal(group(push), `ci-CI-refs/heads/${branch}`);
    assert.equal(cancels(push), true);
  }
  assert.equal(cancels(openPR), true);
  assert.equal(cancels(mergedPR), true);
  assert.equal(cancels(mainPush), false);
  assert.equal(cancels(releaseTag), false);
  assert.equal(cancels(run('push', 'refs/tags/fanin/full')), false);
  assert.equal(cancels(run('workflow_dispatch', 'refs/heads/main')), false);
});

test('a label still starts a run, for the `snapshots` label', () => {
  assert.match(workflow, /^ {2}pull_request:\n(?: {4}#.*\n)* {4}types: \[[^\]]*\blabeled\b/m);
});

// A skipped required check reports success, so a label on a closed PR could turn a red head green.
test('no job is conditioned on the state of the pull request', () => {
  const jobs = workflow.slice(workflow.indexOf('\njobs:\n'));
  const conditions = [...jobs.matchAll(/^ {4}if: (.*)$/gm)].map(([, condition]) => condition);
  assert.ok(conditions.length > 0, 'ci.yml: found no job condition to check');
  for (const condition of conditions) {
    assert.ok(!/^[>|]/.test(condition), `write the job condition on one line: ${condition}`);
    assert.doesNotMatch(condition, /github\.event(?!_name)/);
  }
});
