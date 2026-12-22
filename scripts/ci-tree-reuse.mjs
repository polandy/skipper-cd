#!/usr/bin/env node
// May a push to main skip the jobs its pull request already passed on the same tree (docs/dev/local-ci.md)?
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const WORKFLOW_FILE = 'ci.yml';
const BASE_BRANCH = 'main';
const EVENT = 'pull_request';
// Runs on every push to main anyway.
const SKIPPABLE_JOB = 'baselines';

// Carries why a push needs a full run.
class FullRun extends Error {}

function need(value, message) {
  if (!value) throw new FullRun(message);
  return value;
}

function passedRun(repo, sha, read) {
  const get = (path) => {
    try {
      return read(path);
    } catch (e) {
      throw new FullRun(`could not read ${path}: ${e.message}`);
    }
  };
  const list = (value, what) => (need(Array.isArray(value), `${what} is missing`), value);
  const commitOf = (id) => {
    const commit = get(`repos/${repo}/git/commits/${id}`);
    need(commit?.tree?.sha, `${id}: tree.sha is missing`);
    return commit;
  };

  const merged = list(get(`repos/${repo}/commits/${sha}/pulls?per_page=100`), 'pull request list').filter(
    (p) => p.merged_at && p.merge_commit_sha === sha && p.base?.ref === BASE_BRANCH,
  );
  need(merged.length === 1, `${merged.length} merged pull requests into ${BASE_BRANCH} have this merge commit`);
  const head = need(merged[0].head?.sha, 'pull request head.sha is missing');
  const pushed = commitOf(sha);
  need(pushed.tree.sha === commitOf(head).tree.sha, `the tree differs from the pull request head ${head}`);
  // The run tested the merge into main, which is the head's tree only if the head holds all of main.
  const parent = need(pushed.parents?.[0]?.sha, `${sha}: parents is missing`);
  const status = get(`repos/${repo}/compare/${parent}...${head}?per_page=1`)?.status;
  need(status === 'ahead' || status === 'identical', `the head ${head} does not contain ${parent}, the previous main (${status})`);

  const answer = get(`repos/${repo}/actions/workflows/${WORKFLOW_FILE}/runs?head_sha=${head}&event=${EVENT}&per_page=100`);
  const runs = list(answer?.workflow_runs, 'workflow_runs').filter((r) => r.head_sha === head && r.event === EVENT);
  need(runs.length, `no ${EVENT} run of ${WORKFLOW_FILE} on ${head}`);
  need(runs.every((r) => Number.isInteger(r.id)), 'a run id is missing');
  const newest = runs.reduce((a, b) => (b.id > a.id ? b : a));
  need(newest.status === 'completed' && newest.conclusion === 'success', `run ${newest.id} is ${newest.status}/${newest.conclusion}`);

  const page = get(`repos/${repo}/actions/runs/${newest.id}/jobs?filter=latest&per_page=100`);
  const jobs = list(page?.jobs, 'jobs');
  need(jobs.length > 0 && page.total_count === jobs.length, `received ${jobs.length} of ${page.total_count} jobs`);
  for (const { name, conclusion } of jobs) {
    need(conclusion === 'success' || (conclusion === 'skipped' && name === SKIPPABLE_JOB), `job ${name} is ${conclusion}`);
  }
  return newest.id;
}

/** `read(path)` returns the parsed JSON of one API path or throws; anything unproven is `reuse: false`. */
export function reuseVerdict(repo, sha, read) {
  try {
    need(repo && sha, 'no repository or commit given');
    return { reuse: true, reason: `run ${passedRun(repo, sha, read)} passed on the same tree` };
  } catch (e) {
    return { reuse: false, reason: e instanceof FullRun ? e.message : `unexpected answer: ${e.message}` };
  }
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
