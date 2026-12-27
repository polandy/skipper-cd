#!/usr/bin/env node
// May a push to main skip the jobs that already passed on the same tree (docs/dev/local-ci.md)?
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { COSTLY_JOBS, FULL_BRANCH, SUMMARY_JOB, TRAIN_BRANCH } from './ci-full.mjs';

const WORKFLOW_FILE = 'ci.yml';
const BASE_BRANCH = 'main';
// Runs on every push to main anyway.
const SKIPPABLE_JOB = 'baselines';

// Carries why a push needs a full run.
class FullRun extends Error {}

function need(value, message) {
  if (!value) throw new FullRun(message);
  return value;
}

// The reads both sources share; every answer is checked before it is used.
function api(repo, read) {
  const get = (path) => {
    try {
      return read(`repos/${repo}/${path}`);
    } catch (e) {
      throw new FullRun(`could not read repos/${repo}/${path}: ${e.message}`);
    }
  };
  const list = (value, what) => (need(Array.isArray(value), `${what} is missing`), value);
  return {
    get,
    list,
    commit(id) {
      const commit = get(`git/commits/${id}`);
      need(commit?.tree?.sha, `${id}: tree.sha is missing`);
      return commit;
    },
    // The newest run that `matches`, or undefined.
    newestRun(query, matches) {
      const runs = list(get(`actions/workflows/${WORKFLOW_FILE}/runs?${query}&per_page=100`)?.workflow_runs, 'workflow_runs').filter(matches);
      need(runs.every((r) => Number.isInteger(r.id)), 'a run id is missing');
      return runs.reduce((a, b) => (a && a.id > b.id ? a : b), undefined);
    },
    jobs(run) {
      const page = get(`actions/runs/${run.id}/jobs?filter=latest&per_page=100`);
      const jobs = list(page?.jobs, 'jobs');
      need(jobs.length > 0 && page.total_count === jobs.length, `received ${jobs.length} of ${page.total_count} jobs`);
      return jobs;
    },
  };
}

const describe = (run) => `run ${run.id} is ${run.status}/${run.conclusion}`;

// Every job succeeded, `full set` among them; `maySkip` names the jobs a skip is fine for.
function needGreen(run, github, maySkip) {
  need(run.status === 'completed' && run.conclusion === 'success', describe(run));
  const jobs = github.jobs(run);
  for (const { name, conclusion } of jobs) {
    need(conclusion === 'success' || (conclusion === 'skipped' && maySkip(name)), `job ${name} is ${conclusion}`);
  }
  need(jobs.some((j) => j.name === SUMMARY_JOB && j.conclusion === 'success'), `run ${run.id} has no green \`${SUMMARY_JOB}\``);
}

// The costly jobs ran in another run; `full set` may be red here for just that.
function needQuickGreen(run, github) {
  need(run.status === 'completed', describe(run));
  const jobs = github.jobs(run).filter((j) => j.name !== SUMMARY_JOB);
  for (const { name, conclusion } of jobs) {
    need(conclusion === 'success' || (conclusion === 'skipped' && COSTLY_JOBS.includes(name)), `job ${name} is ${conclusion}`);
  }
  need(jobs.some((j) => !COSTLY_JOBS.includes(j.name)), `run ${run.id} ran no quick job`);
}

function passedOnHead(sha, pushed, github) {
  const merged = github.list(github.get(`commits/${sha}/pulls?per_page=100`), 'pull request list').filter(
    (p) => p.merged_at && p.merge_commit_sha === sha && p.base?.ref === BASE_BRANCH,
  );
  need(merged.length === 1, `${merged.length} merged pull requests into ${BASE_BRANCH} have this merge commit`);
  const head = need(merged[0].head?.sha, 'pull request head.sha is missing');
  need(pushed.tree.sha === github.commit(head).tree.sha, `the tree differs from the pull request head ${head}`);
  // The run tested the merge into main, which is the head's tree only if the head holds all of main.
  const parent = need(pushed.parents?.[0]?.sha, `${sha}: parents is missing`);
  const status = github.get(`compare/${parent}...${head}?per_page=1`)?.status;
  need(status === 'ahead' || status === 'identical', `the head ${head} does not contain ${parent}, the previous main (${status})`);

  const onHead = (event) => (r) => r.head_sha === head && r.event === event;
  const run = github.newestRun(`head_sha=${head}&event=pull_request`, onHead('pull_request'));
  need(run, `no pull_request run of ${WORKFLOW_FILE} on ${head}`);
  const turn = github.newestRun(`head_sha=${head}&event=push`, (r) => onHead('push')(r) && r.head_branch === FULL_BRANCH);
  if (!turn) {
    needGreen(run, github, (name) => name === SKIPPABLE_JOB);
    return run.id;
  }
  needGreen(turn, github, (name) => name !== SUMMARY_JOB && !COSTLY_JOBS.includes(name));
  needQuickGreen(run, github);
  return turn.id;
}

function passedOnTrain(pushed, github) {
  const run = github.newestRun(
    `branch=${TRAIN_BRANCH}&event=push`,
    (r) => r.event === 'push' && r.head_branch === TRAIN_BRANCH && r.head_commit?.tree_id === pushed.tree.sha,
  );
  need(run, `no push run of ${WORKFLOW_FILE} on ${TRAIN_BRANCH} has the same tree`);
  needGreen(run, github, () => false);
  return run.id;
}

/** `read(path)` returns the parsed JSON of one API path or throws; anything unproven is `reuse: false`. */
export function reuseVerdict(repo, sha, read) {
  const reasons = [];
  // Runs one step; a failure leaves its reason and answers undefined.
  const attempt = (step) => {
    try {
      return step();
    } catch (e) {
      reasons.push(e instanceof FullRun ? e.message : `unexpected answer: ${e.message}`);
      return undefined;
    }
  };
  if (!repo || !sha) return { reuse: false, reason: 'no repository or commit given' };
  const github = api(repo, read);
  const pushed = attempt(() => github.commit(sha));
  const run = pushed && (attempt(() => passedOnHead(sha, pushed, github)) ?? attempt(() => passedOnTrain(pushed, github)));
  if (run) return { reuse: true, reason: `run ${run} passed on the same tree` };
  return { reuse: false, reason: reasons.join('; ') };
}

const ghRead = (path) => JSON.parse(execFileSync('gh', ['api', path], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }));

function main() {
  const [repo, sha] = process.argv.slice(2);
  const { reuse, reason } = reuseVerdict(repo, sha, ghRead);
  // One line only: gh errors span several.
  console.log(`${reuse ? 'reuse' : 'full run'}: ${reason.replaceAll(/\s+/g, ' ')}`);
  process.exitCode = reuse ? 0 : 1;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) main();
