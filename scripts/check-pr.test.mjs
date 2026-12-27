import { test } from 'node:test';
import assert from 'node:assert/strict';
import { checkPR } from './check-pr.mjs';

const plain = 'Fixes the thing so it stops failing in the deploy path, with a test.';
const body = `${plain}\n\nRoot cause: the hold was saved before the lock.`;
const ok = { title: 'fix(deploy): stop dropping the hold', body, files: ['internal/safego/safego.go', 'internal/whatsnew/whatsnew.md'], author: 'andy' };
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
    const p = run({ title: 'docs: x', body: b });
    assert.equal(p.length, 1, String(b));
    assert.match(p[0], /body/i);
  }
  assert.equal(run({ title: 'docs: x', body: '<!-- describe the change -->' }).length, 1);
  assert.equal(run({ title: 'docs: x', body: '<!<!-- x -->-- describe the change here -->' }).length, 1);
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
  const files = ['internal/ui/static/app.css', 'internal/ui/UI_SPEC.md', 'internal/safego/x.go'];
  assert.match(run({ files }).join(), /screenshot/i);
  assert.deepEqual(run({ files, body: `${body}\n\n![light](https://x/y.png)` }), []);
  assert.match(run({ files, body: `${body}\n<!-- ![example](https://x/y.png) -->` }).join(), /screenshot/i);
});

test('screenshots: tests, docs and baselines under UI paths alone do not require them', () => {
  assert.deepEqual(run({ files: ['internal/ui/UI_SPEC.md', 'internal/ui/static/app-helpers.test.mjs', 'e2e/ui/tests/x.spec.ts', 'internal/ui/static/package-lock.json'] }), []);
  assert.match(run({ files: ['internal/ui/static/index.html', 'internal/ui/UI_SPEC.md'] }).join(), /screenshot/i);
  assert.match(run({ files: ['internal/ui/static/app-roster.js', 'internal/ui/UI_SPEC.md'] }).join(), /screenshot/i);
});

test('root cause: a fix PR without one is rejected', () => {
  for (const title of ['fix: x', 'fix(deploy)!: x']) {
    const p = run({ title, body: `${plain}\nBREAKING CHANGE: gone` });
    assert.equal(p.length, 1, title);
    assert.match(p[0], /^root cause: /);
  }
  assert.deepEqual(run({ title: 'feat: x', body: plain }), []);
});

test('root cause: a PR that calls a test flaky or intermittent needs one, whatever its type', () => {
  for (const over of [
    { title: 'feat: x', body: `${plain} This made UR12 flaky on main.` },
    { title: 'ci: x', body: `${plain} The job failed intermittently.` },
    { title: 'test: x', body: `${plain} This test flaked.` },
    { title: 'test: fix flaky UR12', body: plain },
  ]) {
    assert.match(run(over).join(), /^root cause: /, over.body);
  }
});

test('root cause: a flaky word in a code span, fence or comment does not count', () => {
  for (const extra of ['Matches `flaky` in bodies.', '```\nflaky\n```', '<!-- flaky -->']) {
    assert.deepEqual(run({ title: 'feat: x', body: `${plain}\n${extra}` }), [], extra);
  }
});

test('root cause: the Nix flake and the flake theme are not a flaky test', () => {
  for (const extra of ['The flake uses vendorHash = null.', 'Bumps the nix flake input in flake.nix and flake.lock.', 'Runs nix flake check; restyles the flake theme.', 'Two flakes share it.']) {
    assert.deepEqual(run({ title: 'chore(nix): bump the flake input', body: `${plain}\n${extra}` }), [], extra);
  }
});

test('root cause: an indented code block neither claims a flaky test nor states a cause', () => {
  for (const block of ['Log:\n\n    UR12 is flaky', '    flaky\n    again', '## Log\n\tflaky', '- item\n\n        flaky']) {
    assert.deepEqual(run({ title: 'feat: x', body: `${block}\n\n${plain}` }), [], block);
  }
  for (const section of ['    Root cause: a race.', '\tRoot cause: a race.', 'Root cause:\n\n    a race']) {
    assert.match(run({ body: `${plain}\n\n${section}` }).join(), /^root cause: /, section);
  }
  assert.match(run({ body: '    Root cause: a race in the deploy path.' }).join(), /root cause: /);
});

test('root cause: an indented list continuation or paragraph line still counts', () => {
  for (const section of ['- The fix.\n\n    Root cause: a race.', '- The fix.\n    Root cause: a race.', 'Why:\n    Root cause: a race.']) {
    assert.deepEqual(run({ body: `${plain}\n\n${section}` }), [], section);
  }
});

test('root cause: a label or a heading with text passes', () => {
  for (const section of [
    'Root cause: a race.',
    '**Root cause:** a race.',
    '**Root cause**: a race.',
    'Root cause:\n\nA race.',
    '## Root cause\nA race.',
    '### Root cause:\n\n- A race.',
    '## Root cause: a race.',
    '## **Root cause:** a race.',
    'Root cause:\r\n\r\nA race: two runs saved the hold.',
  ]) {
    assert.deepEqual(run({ body: `${plain}\n\n${section}` }), [], section);
  }
});

test('root cause: an empty section, a comment, a code fence or prose does not pass', () => {
  for (const section of [
    'Root cause:',
    '**Root cause:**',
    '## Root cause',
    '## Root cause\n\n## Verification\nRan it.',
    'Root cause:\n\n**Verification:** ran it.',
    'Root cause:\nDocs-Unchanged: no surface',
    'Root cause:\n\nBREAKING CHANGE: x',
    'Root cause:\n\nVerification: ran it',
    'Root cause:\n\nTest plan:\n- ran it',
    'Root cause:\n\n**Verification**\nRan it.',
    'Root cause:\n\nCloses #12',
    'Root cause:\n\n---',
    '## Root cause analysis',
    '<!-- Root cause: a race. -->',
    '```\nRoot cause: a race.\n```',
    'The root cause is unknown.',
  ]) {
    assert.match(run({ body: `${plain}\n\n${section}` }).join(), /^root cause: /, section);
  }
});

test('bots are exempt', () => {
  assert.deepEqual(run({ author: 'dependabot[bot]', title: 'Bump x', body: '' }), []);
  assert.deepEqual(run({ author: 'app/dependabot', title: 'Bump x', body: '' }), []);
  assert.deepEqual(run({ author: 'github-actions[bot]', title: 'x', body: '' }), []);
});

test('all problems are reported together', () => {
  assert.equal(run({ title: 'x', body: '', files: ['internal/ui/static/app.css', 'internal/ui/UI_SPEC.md'] }).length, 3);
  assert.equal(run({ title: 'x', body: '', files: ['internal/ui/static/app.css'] }).length, 4);
});

test('docs duty: dev-only UI files need no UI_SPEC change', () => {
  const files = ['internal/ui/static/package.json', 'internal/ui/static/package-lock.json', 'internal/ui/static/eslint.config.js'];
  const docs = (fs) => run({ files: fs }).filter((m) => m.startsWith('docs:'));
  assert.deepEqual(docs(files), []);
  assert.equal(docs([...files, 'internal/ui/static/app-roster.js']).length, 1);
});

test('docs duty: mapped code without its document is rejected, with the document or an exception it passes', () => {
  const code = ['internal/metrics/metrics.go'];
  const p = run({ files: code });
  assert.equal(p.length, 1);
  assert.match(p[0], /docs: internal\/metrics\/metrics\.go.*docs\/user\/metrics\.md/);
  assert.deepEqual(run({ files: [...code, 'docs/user/metrics.md'] }), []);
  assert.deepEqual(run({ files: code, body: `${body}\n\nDocs-Unchanged: pure refactor` }), []);
});

test('docs duty: an exception without a reason, tests and unmapped paths', () => {
  assert.equal(run({ files: ['internal/metrics/metrics.go'], body: `${body}\n\nDocs-Unchanged:` }).length, 1);
  assert.equal(run({ files: ['internal/metrics/metrics.go'], body: `${body}\n\nDocs-Unchanged:   ` }).length, 1);
  assert.deepEqual(run({ files: ['internal/metrics/metrics_test.go', 'internal/ui/static/app-x.test.js'] }), []);
  assert.deepEqual(run({ files: ['internal/safego/safego.go'] }), []);
});

test('docs duty: a doc prefix entry and one report per rule', () => {
  assert.deepEqual(run({ files: ['internal/config/stack.go', 'docs/dev/adr/0099-x.md'] }), []);
  const p = run({ files: ['internal/config/stack.go', 'internal/metrics/m.go', 'internal/config/x.go'] });
  assert.equal(p.length, 2);
  assert.match(p[0], /\(\+1\)/);
});

test('docs duty: every mapped code prefix and document exists', async () => {
  const { existsSync, statSync } = await import('node:fs');
  const { loadRules } = await import('./docs-duty.mjs');
  const root = new URL('../', import.meta.url);
  for (const rule of loadRules()) {
    for (const entry of [...rule.code, ...rule.docs, ...(rule.except ?? [])]) {
      const path = new URL(entry, root);
      assert.ok(existsSync(path), `${entry} does not exist; fix docs/dev/docs-duty.json`);
      assert.equal(statSync(path).isDirectory(), entry.endsWith('/'), entry);
    }
  }
});

test('docs duty: an unrelated doc does not satisfy the deploy rule', () => {
  assert.equal(run({ files: ['internal/deploy/held.go', 'docs/dev/ui-preview.md'] }).length, 1);
  assert.deepEqual(run({ files: ['internal/deploy/held.go', 'docs/user/state.md'] }), []);
});

test("whats-new: a feat PR changes the release text or says why not", () => {
  const files = ['internal/safego/safego.go'];
  for (const title of ['feat: x', 'feat(ui): x', 'feat!: x']) {
    const p = run({ title, files, body: `${plain}\nBREAKING CHANGE: gone` });
    assert.equal(p.length, 1, title);
    assert.match(p[0], /^whats-new: /);
    assert.match(p[0], /\/whatsnew/);
  }
  assert.deepEqual(run({ title: 'feat: x', files: ['internal/whatsnew/whatsnew.md'], body: plain }), []);
  assert.deepEqual(run({ title: 'feat: x', files, body: `${plain}\nWhats-New: none (internals only)` }), []);
});

test('whats-new: an empty reason, a commented or a quoted line do not count', () => {
  const files = ['internal/safego/safego.go'];
  for (const line of ['Whats-New: none', 'Whats-New: none ()', 'Whats-New: none ( )', '<!-- Whats-New: none (x) -->', '```\nWhats-New: none (x)\n```', 'Say Whats-New: none (x)']) {
    assert.match(run({ title: 'feat: x', files, body: `${plain}\n${line}` }).join(), /^whats-new: /, line);
  }
});

test('whats-new: other types and bots need no line', () => {
  const files = ['internal/safego/safego.go'];
  assert.deepEqual(run({ files }), []);
  assert.deepEqual(run({ title: 'docs: x', files }), []);
  assert.deepEqual(run({ title: 'feat: x', files, author: 'app/dependabot' }), []);
});
