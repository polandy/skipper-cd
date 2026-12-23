// Behaviour of scripts/check-doc-links.mjs, run against a throwaway git tree.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

const SCRIPT = fileURLToPath(new URL('check-doc-links.mjs', import.meta.url));

function check(t, files, deleted = []) {
  const root = mkdtempSync(join(tmpdir(), 'doc-links-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  assert.equal(spawnSync('git', ['init', '-q', root]).status, 0);
  for (const [path, body] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), body);
  }
  // Staged, then removed: git still lists them.
  for (const path of deleted) {
    assert.equal(spawnSync('git', ['-C', root, 'add', path]).status, 0);
    rmSync(join(root, path));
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
    'docs/user/a.md': '# A — b\n## Twice\n## Twice\n## Set {#own}\n[1](#a-b) [2](#twice_1) [3](#set-own) [4](#a--b) [5](#own)\n',
  });
  // mkdocs.yml enables no attr_list, so `{#own}` is heading text.
  assertBreaches(run, [
    'docs/user/a.md:5: #a--b (no such heading in docs/user/a.md)',
    'docs/user/a.md:5: #own (no such heading in docs/user/a.md)',
  ]);
});

test('checks links to this repository written as GitHub URLs', (t) => {
  const base = 'https://github.com/polandy/skipper-cd';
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

test('treats a tracked file deleted from disk as absent and does not read it', (t) => {
  const run = check(t, { 'a.md': '[x](gone.md)\n', 'gone.md': '# G\n' }, ['gone.md']);
  assertBreaches(run, ['a.md:1: gone.md (no such file: gone.md)']);
});

test('a comment opener in inline code hides no link', (t) => {
  const run = check(t, { 'README.md': 'Write `<!--` to open.\n[x](gone.md)\n<!-- c -->\n' });
  assertBreaches(run, ['README.md:2: gone.md (no such file: gone.md)']);
});

test('a fence inside a comment opens no code block', (t) => {
  const run = check(t, { 'README.md': '<!--\n```\n-->\n[x](gone.md)\n' });
  assertBreaches(run, ['README.md:4: gone.md (no such file: gone.md)']);
});

test('a fence inside a comment that opens mid-line opens no code block', (t) => {
  const run = check(t, { 'README.md': 'text <!--\n```\n-->\n[x](gone.md)\n' });
  assertBreaches(run, ['README.md:4: gone.md (no such file: gone.md)']);
});

test('names the line of the attribute in a tag over several lines', (t) => {
  const run = check(t, { 'README.md': '<img\n  alt="x"\n  src="gone.png">\n' });
  assertBreaches(run, ['README.md:3: gone.png (no such file: gone.png)']);
});

test('ignores links and fences in indented code blocks', (t) => {
  const run = check(t, {
    'README.md': 'Text:\n\n    [a](gone.md)\n    ```\n\n    [b](gone.md)\n\n- item\n\n      [c](gone.md)\n\n[d](d.md)\n',
  });
  assertBreaches(run, ['README.md:12: d.md (no such file: d.md)']);
});

test('checks indented text that continues a paragraph, list item or admonition', (t) => {
  const run = check(t, {
    'README.md': [
      'para', '    [a](a.md)', '',
      '1. item', '', '    [b](b.md)', '',
      '- outer', '  - inner', '', '      [c](c.md)', '',
      '!!! note', '    [d](d.md)', '', '    [e](e.md)',
    ].join('\n'),
  });
  assertBreaches(run, [
    'README.md:2: a.md (no such file: a.md)',
    'README.md:6: b.md (no such file: b.md)',
    'README.md:11: c.md (no such file: c.md)',
    'README.md:14: d.md (no such file: d.md)',
    'README.md:16: e.md (no such file: e.md)',
  ]);
});

test('accepts line anchors where GitHub renders the file', (t) => {
  const url = 'https://github.com/polandy/skipper-cd/blob/main/README.md?plain=1#L10';
  const run = check(t, {
    'README.md': '# T\n',
    'a.md': `[u](${url}) [r](README.md#L1-L3)\n`,
    'docs/user/b.md': `[u](${url})\n[r](../../README.md#L1)\n[s](c.md#L1)\n`,
    'docs/user/c.md': '# C\n',
  });
  assertBreaches(run, ['docs/user/b.md:3: c.md#L1 (no such heading in docs/user/c.md)']);
});

test('checks single-quoted attributes and every srcset candidate', (t) => {
  const run = check(t, {
    'README.md': "<a href='gone-a.md'>a</a>\n<img src='x.png' srcset=\"x.png 1x, gone-b.png 2x\">\n<a id='here'></a> [h](#here)\n",
    'x.png': '',
  });
  assertBreaches(run, [
    'README.md:1: gone-a.md (no such file: gone-a.md)',
    'README.md:2: gone-b.png (no such file: gone-b.png)',
  ]);
});

test('fails when it finds no markdown file to check', (t) => {
  const run = check(t, { 'a.txt': '' });
  assert.deepEqual(run.out, ['ERROR: no markdown files found; nothing was checked.']);
  assert.equal(run.status, 1);
});
