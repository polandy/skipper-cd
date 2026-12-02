import { test } from 'node:test';
import assert from 'node:assert/strict';
import { checkPR } from './check-pr.mjs';

const body = 'Fixes the thing so it stops failing in the deploy path, with a test.';
const ok = { title: 'fix(deploy): stop dropping the hold', body, files: ['internal/deploy/held.go'], author: 'andy' };
const run = (over) => checkPR({ ...ok, ...over });

test('a conventional title with a body and no UI change passes', () => {
  assert.deepEqual(run({}), []);
});

test('title: every allowed type, optional scope and bang pass', () => {
  for (const t of ['feat', 'fix', 'docs', 'chore', 'refactor', 'test', 'ci']) {
    assert.deepEqual(run({ title: `${t}: do it` }), [], t);
  }
  assert.deepEqual(run({ title: 'feat(ui)!: drop it', body: `${body}\n\nBREAKING CHANGE: gone` }), []);
});

test('title: build type, missing description, uppercase type, no colon space are rejected', () => {
  for (const title of ['build: x', 'fix:', 'fix: ', 'Fix: x', 'fix(): x', 'fix x', 'fix:x', '']) {
    const p = run({ title });
    assert.equal(p.length, 1, title);
    assert.match(p[0], /title/i);
  }
});

test('body: empty, whitespace-only and too short are rejected; comments do not count', () => {
  for (const b of ['', '   \n', 'wip', null]) {
    const p = run({ body: b });
    assert.equal(p.length, 1, String(b));
    assert.match(p[0], /body/i);
  }
  assert.equal(run({ body: '<!-- describe the change -->' }).length, 1);
  assert.equal(run({ body: '<!<!-- x -->-- describe the change here -->' }).length, 1);
});

test('trailer: a bang title needs a BREAKING CHANGE line in the body', () => {
  const p = run({ title: 'fix!: rename key' });
  assert.equal(p.length, 1);
  assert.match(p[0], /BREAKING CHANGE/);
  const hidden = run({ title: 'fix!: rename key', body: `${body}\n<!-- BREAKING CHANGE: x -->` });
  assert.match(hidden.join(), /BREAKING CHANGE/);
  assert.deepEqual(run({ title: 'fix!: rename key', body: `${body}\nBREAKING CHANGE: key renamed` }), []);
});

test('screenshots: a UI path change needs an image in the body', () => {
  const files = ['internal/ui/static/app.css', 'internal/deploy/x.go'];
  assert.match(run({ files }).join(), /screenshot/i);
  assert.deepEqual(run({ files, body: `${body}\n\n![light](https://x/y.png)` }), []);
  assert.match(run({ files, body: `${body}\n<!-- ![example](https://x/y.png) -->` }).join(), /screenshot/i);
});

test('screenshots: tests, docs and baselines under UI paths alone do not require them', () => {
  assert.deepEqual(run({ files: ['internal/ui/UI_SPEC.md', 'internal/ui/static/app-helpers.test.mjs', 'e2e/ui/tests/x.spec.ts', 'internal/ui/static/package-lock.json'] }), []);
  assert.match(run({ files: ['internal/ui/static/index.html'] }).join(), /screenshot/i);
  assert.match(run({ files: ['internal/ui/static/app-roster.js'] }).join(), /screenshot/i);
});

test('bots are exempt', () => {
  assert.deepEqual(run({ author: 'dependabot[bot]', title: 'Bump x', body: '' }), []);
  assert.deepEqual(run({ author: 'app/dependabot', title: 'Bump x', body: '' }), []);
  assert.deepEqual(run({ author: 'github-actions[bot]', title: 'x', body: '' }), []);
});

test('all problems are reported together', () => {
  assert.equal(run({ title: 'x', body: '', files: ['internal/ui/static/app.css'] }).length, 3);
});
