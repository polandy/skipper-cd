#!/usr/bin/env node
// Which jobs a run of ci.yml starts, and whether its full set passed (docs/dev/local-ci.md, "The full set").
import { appendFileSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

export const SUMMARY_JOB = 'full set';
export const COSTLY_JOBS = ['baselines', 'e2e-ui', 'docker-build', 'nix-flake-check'];
export const FULL_BRANCH = 'fanin/full';
export const TRAIN_BRANCH = 'fanin/train';

// The costly jobs that main skips when ci-tree-reuse.mjs proved its tree.
const REUSED_ON_MAIN = ['docker-build', 'nix-flake-check'];
const RELEASE_PREFIX = 'release-please--';

const rerunCommand = (env) => `gh run rerun ${env.GITHUB_RUN_ID}`;

// A called workflow sees its caller's event and ref; only the workflow ref tells them apart.
function eventOf(env) {
  const own = `${env.GITHUB_REPOSITORY}/.github/workflows/ci.yml@`;
  return env.GITHUB_WORKFLOW_REF?.startsWith(own) ? env.GITHUB_EVENT_NAME : 'workflow_call';
}

function isReleasePR(env) {
  try {
    const { ref, repo } = JSON.parse(readFileSync(env.GITHUB_EVENT_PATH, 'utf8')).pull_request.head;
    return ref.startsWith(RELEASE_PREFIX) && repo.full_name === env.GITHUB_REPOSITORY;
  } catch (e) {
    console.log(`not taken for a release pull request: ${e.message.replaceAll(/\s+/g, ' ')}`);
    return false;
  }
}

function planOf(env) {
  const event = eventOf(env);
  const everything = { event, quick: true, costly: true, reason: 'everything runs' };
  const quickOnly = (reason) => ({ event, quick: true, costly: false, reason });
  if (event === 'pull_request' && isReleasePR(env)) {
    if (env.GITHUB_RUN_ATTEMPT !== '1') return everything;
    return quickOnly(`a release pull request runs its full set on demand only, start it with: ${rerunCommand(env)}`);
  }
  if (env.FULL_AT_TURN !== 'true') return everything;
  if (event === 'pull_request') return quickOnly(`the full set runs at the merge turn, on a push to ${FULL_BRANCH}`);
  if (event === 'push' && env.GITHUB_REF === `refs/heads/${FULL_BRANCH}`) {
    return { event, quick: false, costly: true, reason: 'only the costly jobs run' };
  }
  return everything;
}

// Why a skipped costly job was not needed; undefined when it was.
function notNeeded(job, { event, ref, compare, reuse }) {
  if (job === 'baselines' && event === 'pull_request' && compare === 'false') return 'no UI file changed';
  const proven = event === 'push' && ref === 'refs/heads/main' && reuse?.result === 'success' && reuse.outputs?.reuse === 'true';
  if (proven && REUSED_ON_MAIN.includes(job)) return 'it passed on the same tree before the merge';
  return undefined;
}

function plan(env) {
  const { event, quick, costly, reason } = planOf(env);
  console.log(`${event}: ${reason}`);
  appendFileSync(env.GITHUB_OUTPUT, `event=${event}\nquick=${quick}\ncostly=${costly}\n`);
}

function gate(env) {
  let needs;
  try {
    needs = JSON.parse(env.NEEDS);
    if (needs === null) throw new Error('NEEDS is null');
  } catch (e) {
    console.log(`::error::cannot read the job results: ${e.message.replaceAll(/\s+/g, ' ')}`);
    return 1;
  }
  const context = { event: eventOf(env), ref: env.GITHUB_REF, compare: env.COMPARE, reuse: needs.reuse };
  const open = [];
  for (const job of COSTLY_JOBS) {
    const result = needs[job]?.result ?? 'missing';
    const reason = result === 'skipped' ? notNeeded(job, context) : undefined;
    console.log(`${job}: ${reason ? `not needed, ${reason}` : result}`);
    if (result !== 'success' && !reason) open.push({ job, result });
  }
  if (open.length === 0) return 0;
  const { costly, reason } = planOf(env);
  let hint = '';
  if (!costly) hint = `; ${reason}`;
  else if (open.some(({ result }) => result === 'skipped')) hint = `; run every job again with: ${rerunCommand(env)}`;
  console.log(`::error::${SUMMARY_JOB}: ${open.map(({ job, result }) => `${job} is ${result}`).join(', ')}${hint}`);
  return 1;
}

function main() {
  const mode = process.argv[2];
  if (mode === 'plan') plan(process.env);
  else if (mode === 'gate') process.exitCode = gate(process.env);
  else {
    console.error(`usage: ${process.argv[1]} plan|gate`);
    process.exitCode = 2;
  }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) main();
