import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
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

const SPEC = 'docs/dev/demo-spec.md';
const before = '# Demo\n\n## Holds\n\nHeld for good.\n\n## Retries\n\nOnce.\n';
const after = before.replace('Once.', 'Twice.');
const docs = (file = SPEC, old = before, now = after) => (path) =>
  path === file ? { before: old, after: now } : assert.fail(`read of ${path}`);
const decisions = (items, over = {}) =>
  run({
    title: 'docs: x',
    body: `${plain}\n\n## Decisions (self)\n\n${items}\n`,
    files: [SPEC],
    headRef: 'feat/1-demo',
    readDoc: docs(),
    ...over,
  });

test('decisions: an item linking a section the PR changes passes, in every way of linking', () => {
  for (const item of [
    `- Retry twice: [Retries](${SPEC}#retries)`,
    `- Retry twice: [Retries](https://github.com/o/r/blob/feat/1-demo/${SPEC}#retries)`,
    `- Retry twice: [Retries](https://github.com/o/r/blob/4415dcbc/${SPEC}#retries)`,
    `* Retry twice: ${SPEC}#retries`,
    `1. Retry twice: \`${SPEC}\` (Retries)`,
    `- Retry twice:\n  [Retries](${SPEC}#retries)`,
    `- Both: [Holds](${SPEC}#holds), [Retries](${SPEC}#retries)`,
    `- Retry twice\n  - why: [Retries](${SPEC}#retries)`,
  ]) {
    assert.deepEqual(decisions(item), [], item);
  }
});

test('decisions: no spec impact with a reason passes, without one it fails', () => {
  assert.deepEqual(decisions('- A helper name. No spec impact: internal only'), []);
  assert.deepEqual(decisions('- A helper name; **no spec impact:** internal only'), []);
  for (const item of ['- A name. No spec impact', '- A name. no spec impact:  ', '- A name. `no spec impact: <reason>`']) {
    assert.match(decisions(item).join(), /^decisions: "A name/, item);
  }
});

test('decisions: an item naming no document, or one the PR does not change, fails', () => {
  assert.match(decisions('- Retry twice').join(), /^decisions: "Retry twice" names no document/);
  const other = decisions('- Retry twice: [state](docs/user/state.md#holds)');
  assert.equal(other.length, 1);
  assert.match(other[0], /docs\/user\/state\.md is not changed by this PR/);
  assert.match(other[0], /no spec impact: <reason>/);
  assert.equal(decisions('- Retry twice: [Retries](docs/dev/demo-spec.md#retries)', { files: [] }).length, 1);
});

test('decisions: a link to an unchanged section of a changed document fails', () => {
  const p = decisions(`- Hold for good: [Holds](${SPEC}#holds)`);
  assert.equal(p.length, 1);
  assert.match(p[0], /section #holds of docs\/dev\/demo-spec\.md is unchanged/);
});

test('decisions: an anchor without a heading fails', () => {
  assert.match(decisions(`- Retry: [x](${SPEC}#nowhere)`).join(), /has no heading #nowhere/);
});

test('decisions: every breaching item is reported', () => {
  assert.equal(decisions(`- One\n- Two: [Retries](${SPEC}#retries)\n- Three`).length, 2);
});

test('decisions: a new document, a new section and a parent of a changed subsection count as changed', () => {
  assert.deepEqual(decisions(`- A: [x](${SPEC}#retries)`, { readDoc: docs(SPEC, null) }), []);
  assert.deepEqual(decisions(`- A: [x](${SPEC}#new)`, { readDoc: docs(SPEC, before, `${before}\n## New\n\nText.\n`) }), []);
  assert.deepEqual(decisions(`- A: [x](${SPEC}#demo)`), []);
});

test('decisions: a heading inside a code block is no section; repeated headings are numbered', () => {
  const old = '## A\n\n```\n## B\n```\nold\n\n## A\n\nsame\n';
  const now = old.replace('old', 'new');
  const readDoc = docs(SPEC, old, now);
  assert.match(decisions(`- x: ${SPEC}#b`, { readDoc }).join(), /no heading #b/);
  assert.deepEqual(decisions(`- x: ${SPEC}#a`, { readDoc }), []);
  assert.match(decisions(`- x: ${SPEC}#a-1`, { readDoc }).join(), /unchanged/);
});

test('decisions: docs/user anchors are MkDocs slugs', () => {
  const file = 'docs/user/demo.md';
  const readDoc = docs(file, '## A — b\n\nold\n', '## A — b\n\nnew\n');
  assert.deepEqual(decisions(`- x: ${file}#a-b`, { files: [file], readDoc }), []);
});

test('decisions: a deleted document fails for its sections', () => {
  assert.match(decisions(`- x: ${SPEC}#holds`, { readDoc: docs(SPEC, before, null) }).join(), /no heading #holds/);
});

test('decisions: CRLF bodies and any heading level are read; the section ends at the next heading', () => {
  const body = `${plain}\r\n\r\n### Decisions (self)\r\n\r\n- Bad\r\n\r\n### Size\r\n\r\n- 12 lines\r\n`;
  const p = run({ title: 'docs: x', body });
  assert.equal(p.length, 1);
  assert.match(p[0], /"Bad"/);
});

test('decisions: no section, "None." and a quoted or commented section pass', () => {
  for (const b of [
    plain,
    `${plain}\n\n## Decisions (self)\n\nNone.`,
    `${plain}\n\n## Decisions (self)\n\n- none\n\n## Size\n\n- x`,
    `${plain}\n\n\`\`\`\n## Decisions (self)\n- x\n\`\`\``,
    `${plain}\n\n<!--\n## Decisions (self)\n- x\n-->`,
  ]) {
    assert.deepEqual(run({ title: 'docs: x', body: b }), [], b);
  }
});

test('decisions: an empty section or prose instead of list items fails', () => {
  for (const text of ['', 'We retry twice now.', '| decision | spec |\n|---|---|\n| retry | x |']) {
    assert.match(decisions(text).join(), /^decisions: .*one list item per decision/, text);
  }
});

test('decisions: an id anchor is compared by its line', () => {
  const old = '## A\n\n- <a id="x"></a>Old text.\n- <a id="y"></a>Same.\n';
  const readDoc = docs(SPEC, old, old.replace('Old', 'New'));
  assert.deepEqual(decisions(`- x: ${SPEC}#x`, { readDoc }), []);
  assert.match(decisions(`- y: ${SPEC}#y`, { readDoc }).join(), /unchanged/);
});

test('decisions: a path as link label does not stand in for the link target', () => {
  assert.match(decisions(`- x: [${SPEC}](${SPEC}#holds)`).join(), /unchanged/);
});

test('decisions: prose after the list lends its link to no item', () => {
  assert.equal(decisions(`- Retry twice\n\nSee [Retries](${SPEC}#retries).`).length, 1);
});

test('decisions: a line anchor shows no decision, so it fails like any unknown anchor', () => {
  for (const anchor of ['L5', 'L3-L5']) {
    assert.match(decisions(`- x: [x](${SPEC}#${anchor})`).join(), new RegExp(`has no heading #${anchor}`), anchor);
  }
});

test('decisions: Markdown around a link is not part of its anchor', () => {
  for (const ref of [`**${SPEC}#retries**`, `_${SPEC}#retries_`, `"${SPEC}#retries"`, `'${SPEC}#retries'.`]) {
    assert.deepEqual(decisions(`- x: ${ref}`), [], ref);
  }
});

test('decisions: a query before the anchor keeps the section comparison', () => {
  assert.deepEqual(decisions(`- x: [x](${SPEC}?plain=1#retries)`), []);
  assert.match(decisions(`- x: [x](${SPEC}?plain=1#holds)`).join(), /section #holds .* is unchanged/);
});

test('decisions: the unedited placeholder is no reason', () => {
  for (const item of ['- A. No spec impact: <reason>', '- A. **No spec impact:** <reason>']) {
    assert.equal(decisions(item).length, 1, item);
  }
  assert.deepEqual(decisions('- A. No spec impact: <details> stays closed'), []);
});

// The script itself, against a fake `gh` answering from a table of API paths.
function runScript(body, contents, listed = SPEC) {
  const dir = mkdtempSync(join(tmpdir(), 'check-pr-'));
  const pr = { number: 7, title: 'docs: x', body, author: { login: 'andy' }, headRefName: 'feat/1-demo', headRefOid: 'head', baseRefOid: 'base' };
  const fake = `#!${process.execPath}
const args = process.argv.slice(2);
const path = args.find((a) => a.startsWith('repos/'));
const contents = ${JSON.stringify(contents)};
if (args[0] === 'pr') process.stdout.write(${JSON.stringify(JSON.stringify(pr))});
else if (path.includes('/pulls/7/files')) console.log(${JSON.stringify(listed)});
else if (path.endsWith('/compare/base...head')) console.log('fork');
else {
  const answer = contents[path.split('/contents/')[1]];
  if (answer === undefined) { console.error('gh: Not Found (HTTP 404)'); process.exit(1); }
  if (answer === null) { console.error('gh: Server Error (HTTP 500)'); process.exit(1); }
  process.stdout.write(answer);
}
`;
  writeFileSync(join(dir, 'gh'), fake, { mode: 0o755 });
  const script = fileURLToPath(new URL('./check-pr.mjs', import.meta.url));
  return spawnSync(process.execPath, [script], { encoding: 'utf8', env: { PATH: dir } });
}
const item = `${plain}\n\n## Decisions (self)\n\n- Retry twice: [Retries](${SPEC}#retries)`;

test('script: a section changed since the merge base passes, an unchanged one exits 1', () => {
  const changed = runScript(item, { [`${SPEC}?ref=fork`]: before, [`${SPEC}?ref=head`]: after });
  assert.equal(changed.status, 0, changed.stderr);
  const same = runScript(item, { [`${SPEC}?ref=fork`]: before, [`${SPEC}?ref=head`]: before });
  assert.equal(same.status, 1);
  assert.match(same.stderr, /section #retries of docs\/dev\/demo-spec\.md is unchanged/);
});

test('script: a document missing at the merge base is new; another API error fails the check', () => {
  const added = runScript(item, { [`${SPEC}?ref=head`]: after });
  assert.equal(added.status, 0, added.stderr);
  const broken = runScript(item, { [`${SPEC}?ref=fork`]: null, [`${SPEC}?ref=head`]: after });
  assert.equal(broken.status, 1);
  assert.match(broken.stderr, /HTTP 500/);
});

test('script: a renamed document is compared with its old path at the merge base', () => {
  const listed = `${SPEC}\tdocs/dev/old-spec.md`;
  const contents = { 'docs/dev/old-spec.md?ref=fork': before, [`${SPEC}?ref=head`]: before };
  const moved = runScript(item, contents, listed);
  assert.equal(moved.status, 1, moved.stdout);
  assert.match(moved.stderr, /section #retries .* is unchanged/);
  const edited = runScript(item, { ...contents, [`${SPEC}?ref=head`]: after }, listed);
  assert.equal(edited.status, 0, edited.stderr);
});
