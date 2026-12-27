// Guards when ci.yml compares pixels: pull requests by scripts/ui-changed.mjs, everything else always.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const workflow = readFileSync(new URL('../.github/workflows/ci.yml', import.meta.url), 'utf8');

const jobIn = (yml, name) => yml.match(new RegExp(`^ {2}${name}:\\n(?:(?: {4}.*)?\\n)+`, 'm'))?.[0] ?? '';
const stepIn = (job, line) => job.split(/^ {6}- /m).find((s) => s.split('\n').some((l) => l.trim() === line)) ?? '';

// Evaluates the job's `if` as Actions would, for the few terms it may use.
function baselinesRun(job, event, compare, costly = '') {
  const condition = job.match(/^ {4}if: (.*)$/m)?.[1].replace(/^\$\{\{ (.*) \}\}$/, '$1');
  if (condition === undefined) return true;
  const expression = condition
    .replaceAll('!cancelled()', 'true')
    .replaceAll('github.event_name', JSON.stringify(event))
    .replaceAll('needs.reuse.outputs.compare', JSON.stringify(compare))
    .replaceAll('needs.reuse.outputs.costly', JSON.stringify(costly));
  assert.match(expression, /^(?:"[^"]*"|'[^']*'|true|==|!=|&&|\|\||[\s()])+$/, `unknown term in baselines if: ${condition}`);
  return Function(`return (${expression});`)();
}

// A step `if` on the baselines result; anything else (no `if`, other terms) does not count.
function stepRuns(step, result) {
  const condition = step.match(/^ {8}if: (.*)$/m)?.[1] ?? step.match(/^if: (.*)$/m)?.[1];
  if (condition === undefined) return false;
  const expression = condition.replaceAll('needs.baselines.result', JSON.stringify(result));
  if (!/^(?:"[^"]*"|'[^']*'|==|!=|&&|\|\||[\s()])+$/.test(expression)) return false;
  return Function(`return (${expression});`)();
}

// The job must run and its first step must fail: a skipped job would satisfy a required check.
function baselinesFailureProblems(job) {
  const found = [];
  if (job.match(/^ {4}if: (.*)$/m)?.[1] !== "${{ !cancelled() && needs.reuse.outputs.costly != 'false' }}") {
    found.push('e2e-ui is skipped, not red, when baselines fails');
  }
  if (/^ {4,8}continue-on-error:/m.test(job)) found.push('e2e-ui may fail and stay green');
  const first = job.split(/^ {6}- /m)[1] ?? '';
  const fails = /^ {8}run: (?:.*; )?exit 1$/m.test(first);
  for (const result of ['failure', 'cancelled']) {
    if (!fails || !stepRuns(first, result)) found.push(`a ${result} baselines job does not fail e2e-ui`);
  }
  for (const result of ['success', 'skipped']) {
    if (stepRuns(first, result)) found.push(`a ${result} baselines job fails e2e-ui`);
  }
  return found;
}

function problems(yml) {
  const found = [];
  const reuse = jobIn(yml, 'reuse');
  const baselines = jobIn(yml, 'baselines');
  const e2eUI = jobIn(yml, 'e2e-ui');
  const need = (ok, problem) => ok || found.push(problem);

  const step = stepIn(reuse, 'id: pixels');
  need(/^ {8}run: node scripts\/ui-changed\.mjs ci$/m.test(step), 'the pixels step does not run the decision');
  need(step.includes('EVENT: ${{ steps.plan.outputs.event }}'), 'the pixels step gets no event');
  need(
    step.includes("SNAPSHOTS_LABEL: ${{ contains(github.event.pull_request.labels.*.name, 'snapshots') }}"),
    'the pixels step gets no label',
  );
  need(!/^ {8}(if|continue-on-error):/m.test(step), 'the pixels step is conditional');
  need(/^ {6}compare: \$\{\{ steps\.pixels\.outputs\.compare \}\}$/m.test(reuse), 'reuse does not output compare');
  need(
    reuse.includes("fetch-depth: ${{ github.event_name == 'pull_request' && '0' || '1' }}"),
    'reuse fetches no history, so there is no merge base',
  );
  need(/^ {4}needs: reuse$/m.test(baselines), 'baselines does not need reuse');
  need(/^ {4}if: .*!cancelled\(\)/m.test(baselines), 'a failed reuse would skip baselines');
  for (const event of ['push', 'workflow_dispatch', 'workflow_call']) {
    for (const compare of ['true', 'false', '']) {
      need(baselinesRun(baselines, event, compare), `${event} would skip the compare (output "${compare}")`);
    }
  }
  need(baselinesRun(baselines, 'pull_request', 'true'), 'a UI pull request would not compare');
  need(baselinesRun(baselines, 'pull_request', ''), 'an unknown decision would not compare');
  need(!baselinesRun(baselines, 'pull_request', 'true', 'false'), 'a run without the costly jobs would download the baselines');
  need(!baselinesRun(baselines, 'pull_request', 'false'), 'a pull request without UI changes would download the baselines');
  need(/^ {4}needs: \[reuse, baselines\]$/m.test(e2eUI), 'e2e-ui does not need baselines');
  need(
    e2eUI.includes("RUN_SNAPSHOTS: ${{ needs.baselines.result == 'success' && '1' || '' }}"),
    'e2e-ui does not compare when baselines ran',
  );
  found.push(...baselinesFailureProblems(e2eUI));
  return found;
}

test('ci.yml compares pixels by the decision', () => {
  assert.deepEqual(problems(workflow), []);
});

// Each mutation must be caught, so the guard cannot pass for any workflow.
for (const [name, from, to, problem] of [
  [
    'the label-only condition',
    /^ {4}if: .*needs\.reuse\.outputs\.compare.*$/m,
    "    if: github.event_name != 'pull_request' || contains(github.event.pull_request.labels.*.name, 'snapshots')",
    /unknown term/,
  ],
  ['a condition without the event', "github.event_name != 'pull_request' || needs", 'needs', 'push would skip the compare (output "false")'],
  ['a condition that needs a green decision', "compare != 'false'", "compare == 'true'", 'an unknown decision would not compare'],
  ['no decision in the step', 'node scripts/ui-changed.mjs ci', 'true', 'the pixels step does not run the decision'],
  ['a shallow checkout', /^ +fetch-depth: .*\n/m, '', 'reuse fetches no history, so there is no merge base'],
  [
    'an e2e-ui that skips after a failed download',
    "if: ${{ !cancelled() && needs.reuse.outputs.costly != 'false' }}\n    runs-on",
    "if: ${{ !cancelled() && needs.baselines.result != 'failure' }}\n    runs-on",
    'e2e-ui is skipped, not red, when baselines fails',
  ],
  ['a failing step that does not fail', 'exit 1\n', 'exit 0\n', 'a failure baselines job does not fail e2e-ui'],
  [
    'a timed-out download that passes',
    "needs.baselines.result != 'success' && needs.baselines.result != 'skipped'",
    "needs.baselines.result == 'failure'",
    'a cancelled baselines job does not fail e2e-ui',
  ],
  [
    'a skipped download that fails',
    " && needs.baselines.result != 'skipped'",
    '',
    'a skipped baselines job fails e2e-ui',
  ],
]) {
  test(`the guard fails for ${name}`, () => {
    const mutated = workflow.replace(from, to);
    assert.notEqual(mutated, workflow, 'the mutation changed nothing');
    if (problem instanceof RegExp) assert.throws(() => problems(mutated), problem);
    else assert.ok(problems(mutated).includes(problem), problems(mutated).join('\n'));
  });
}
