// Behaviour of scripts/check-doc-links.mjs, run against a throwaway git tree.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

const SCRIPT = fileURLToPath(new URL('check-doc-links.mjs', import.meta.url));

function check(t, files) {
  const root = mkdtempSync(join(tmpdir(), 'doc-links-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  assert.equal(spawnSync('git', ['init', '-q', root]).status, 0);
  for (const [path, body] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), body);
  }
  const run = spawnSync(process.execPath, [SCRIPT, root], { encoding: 'utf8' });
  return { status: run.status, out: run.stdout.trimEnd().split('\n') };
}

const breaches = (run) => run.out.filter((line) => line.startsWith('  ')).map((line) => line.trim());

function assertBreaches(run, want) {
  assert.deepEqual(breaches(run), want);
  assert.equal(run.status, 1);
}

function assertClean(run, links, docs) {
  assert.deepEqual(run.out, [`OK: ${links} local doc links in ${docs} markdown files resolve.`]);
  assert.equal(run.status, 0);
}

test('fails on a link to a missing file and names file, line and link', (t) => {
  const run = check(t, { 'docs/dev/adr/0029.md': '# A\n\nSee [ADR-0014](0014-gone.md).\n' });
  assertBreaches(run, ['docs/dev/adr/0029.md:3: 0014-gone.md (no such file: docs/dev/adr/0014-gone.md)']);
});

test('passes on relative, root-relative, directory and image links that exist', (t) => {
  const run = check(t, {
    'README.md': '[a](docs/a.md) [dir](docs/) ![i](docs/i%20x.png "t") <img src="docs/i x.png">\n',
    'docs/a.md': '[up](../README.md) [root](/README.md) [angle](<i x.png>)\n\n[ref]: ../README.md\n',
    'docs/i x.png': '',
  });
  assertClean(run, 8, 2);
});

test('fails on broken reference definitions, HTML sources and nested image links', (t) => {
  const run = check(t, {
    'README.md': '[r]: gone-ref.md\n<a href="gone-href.md">x</a>\n[![b](gone-img.png)](gone-target.md)\n',
  });
  assertBreaches(run, [
    'README.md:1: gone-ref.md (no such file: gone-ref.md)',
    'README.md:2: gone-href.md (no such file: gone-href.md)',
    'README.md:3: gone-img.png (no such file: gone-img.png)',
    'README.md:3: gone-target.md (no such file: gone-target.md)',
  ]);
});

test('fails on a link that leaves the repository', (t) => {
  const run = check(t, { 'README.md': '[x](../elsewhere.md)\n' });
  assertBreaches(run, ['README.md:1: ../elsewhere.md (points outside the repository)']);
});

test('fails on a file that exists but git ignores', (t) => {
  const run = check(t, { '.gitignore': 'local.md\n', 'local.md': '', 'README.md': '[x](local.md)\n' });
  assertBreaches(run, ['README.md:1: local.md (no such file: local.md)']);
});

test('checks anchors with GitHub heading slugs', (t) => {
  const doc = [
    '# The `state.yaml` file — v2.10',
    '## Twice',
    '## Twice',
    '## [Linked](x.md) heading {braces}',
    '<a id="explicit"></a>',
    '[1](#the-stateyaml-file--v210) [2](#twice-1) [3](#linked-heading-braces) [4](#explicit)',
    '[bad](#twice-2)',
  ].join('\n');
  const run = check(t, { 'a.md': doc, 'x.md': '', 'b.md': '[ok](a.md#twice) [bad](a.md#gone)\n' });
  assertBreaches(run, ['a.md:7: #twice-2 (no such heading in a.md)', 'b.md:1: a.md#gone (no such heading in a.md)']);
});

test('checks anchors under docs/user with MkDocs heading slugs', (t) => {
  const run = check(t, {
    'docs/user/a.md': '# A — b\n## Twice\n## Twice\n## Set {#own}\n[1](#a-b) [2](#twice_1) [3](#own) [4](#a--b)\n',
  });
  assertBreaches(run, ['docs/user/a.md:5: #a--b (no such heading in docs/user/a.md)']);
});

test('checks links to this repository written as GitHub URLs', (t) => {
  const base = 'https://github.com/pollux1024/skipper-cd';
  const run = check(t, {
    'a.md': `[ok](${base}/blob/main/README.md#t) [dir](${base}/tree/main/docs)\n[bad](${base}/blob/main/gone.md)\n`,
    'README.md': '# T\n',
    'docs/x.md': '',
  });
  assertBreaches(run, [`a.md:2: ${base}/blob/main/gone.md (no such file: gone.md)`]);
});

test('ignores external URLs, code, comments, generated screenshots and vendor', (t) => {
  const run = check(t, {
    'README.md': [
      '[web](https://example.com/x.md) [mail](mailto:a@example.com) `[c](gone.md)` ``a ` [d](gone.md)``',
      '```md',
      '[fenced](gone.md)',
      '```',
      '  ~~~~',
      '  [fenced](gone.md)',
      '  ~~~~',
      '<!-- [comment](gone.md) -->',
      'a `span over',
      '[two](gone.md) lines`',
      '[shot](docs/user/assets/screenshots/stacks.png)',
    ].join('\n'),
    'vendor/x/README.md': '[v](gone.md)\n',
  });
  assertClean(run, 0, 1);
});

test('a stray backtick does not hide the links of the next paragraph', (t) => {
  const run = check(t, { 'README.md': 'a ` tick\n\n[x](gone.md) and `code`\n' });
  assertBreaches(run, ['README.md:3: gone.md (no such file: gone.md)']);
});

test('fails when it finds no markdown file to check', (t) => {
  const run = check(t, { 'a.txt': '' });
  assert.deepEqual(run.out, ['ERROR: no markdown files found; nothing was checked.']);
  assert.equal(run.status, 1);
});
