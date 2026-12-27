// Runs the shell of ci.yml's `verdict` step: a release tag must never yield reuse=true.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { chmodSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { delimiter, join } from 'node:path';

const workflow = readFileSync(new URL('../.github/workflows/ci.yml', import.meta.url), 'utf8');
const job = workflow.match(/^ {2}reuse:\n(?:(?: {4}.*)?\n)+/m)?.[0] ?? '';
const step = job.split(/^ {6}- /m).find((s) => /^id: verdict$/m.test(s)) ?? '';
const script = (step.match(/^ {8}run: \|\n((?: {10}.*\n|\n)+)/m)?.[1] ?? '').replace(/^ {10}/gm, '');
const env = [...(step.match(/^ {8}env:\n((?: {10}.*\n)+)/m)?.[1] ?? '').matchAll(/^ {10}(\w+): (.*)$/gm)];

// Evaluates the step's env as Actions would; an expression not listed here fails the test.
function stepEnv(event, ref) {
  const context = {
    'github.token': 'token',
    'steps.plan.outputs.event': event,
    'github.ref': ref,
    'github.repository': 'owner/repo',
    'github.sha': 'a'.repeat(40),
  };
  return Object.fromEntries(env.map(([, name, value]) => {
    const expression = value.match(/^\$\{\{ (\S+) \}\}$/)?.[1];
    assert.ok(Object.hasOwn(context, expression), `unknown env value ${name}: ${value}`);
    return [name, context[expression]];
  }));
}

// `node` is stubbed: `treeProven` is the answer of ci-tree-reuse.mjs.
function verdict(event, ref, treeProven = true) {
  assert.ok(script, 'ci.yml: no run block in the verdict step of job reuse');
  assert.ok(!script.includes('${{'), 'pass expressions through env, not inside run');
  const dir = mkdtempSync(join(tmpdir(), 'ci-reuse-guard-'));
  try {
    writeFileSync(join(dir, 'node'), `#!/bin/sh\nexit ${treeProven ? 0 : 1}\n`);
    chmodSync(join(dir, 'node'), 0o755);
    const output = join(dir, 'output');
    execFileSync('bash', ['-e', '-c', script], {
      // Bash reads bashrc when stdin is a socket, as node's default pipe is; that may reset PATH and drop the stub.
      stdio: ['ignore', 'pipe', 'inherit'],
      env: { ...stepEnv(event, ref), PATH: `${dir}${delimiter}${process.env.PATH}`, GITHUB_OUTPUT: output },
    });
    return readFileSync(output, 'utf8');
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

test('a push to main with a proven tree: reuse', () => {
  assert.equal(verdict('push', 'refs/heads/main'), 'reuse=true\n');
});

test('a push to main with an unproven tree: full', () => {
  assert.equal(verdict('push', 'refs/heads/main', false), 'reuse=false\n');
});

test('a tag ref: full, although the tree is proven', () => {
  for (const event of ['push', 'workflow_dispatch']) {
    for (const ref of ['refs/tags/v1.2.3', 'refs/tags/main', 'refs/tags/refs/heads/main']) {
      assert.equal(verdict(event, ref), 'reuse=false\n', `${event} ${ref}`);
    }
  }
});

test('another branch or event: full', () => {
  assert.equal(verdict('push', 'refs/heads/main-2'), 'reuse=false\n');
  assert.equal(verdict('pull_request', 'refs/pull/1/merge'), 'reuse=false\n');
  assert.equal(verdict('workflow_dispatch', 'refs/heads/main'), 'reuse=false\n');
});

test('a call on main: full, although the tree is proven', () => {
  assert.equal(verdict('workflow_call', 'refs/heads/main'), 'reuse=false\n');
});

test('the job output is the verdict step output', () => {
  assert.match(job, /^ {4}outputs:\n {6}reuse: \$\{\{ steps\.verdict\.outputs\.reuse \}\}\n/m);
});
