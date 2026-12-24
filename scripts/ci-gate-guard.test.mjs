// Run by another job than the one it guards: a dropped call must still turn CI red.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const workflow = readFileSync(new URL('../.github/workflows/ci.yml', import.meta.url), 'utf8');

test('the test CI job runs the dead-code check', () => {
  const job = workflow.match(/^ {2}test:\n(?:(?: {4}.*)?\n)+/m)?.[0] ?? '';
  assert.match(job, /^ {6}- run: make check-dead-code$/m);
});

test('the test CI job runs the self-test and tests of the local gate', () => {
  const job = workflow.match(/^ {2}test:\n(?:(?: {4}.*)?\n)+/m)?.[0] ?? '';
  assert.match(job, /^ {6}- run: make check-gate$/m);
});
