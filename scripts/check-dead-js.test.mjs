import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { check, deadNames, identifiers, parseAllow } from './check-dead-js.mjs';

const script = fileURLToPath(new URL('./check-dead-js.mjs', import.meta.url));

function fixture(t, files) {
  const dir = mkdtempSync(join(tmpdir(), 'dead-js-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  for (const [name, body] of Object.entries(files)) writeFileSync(join(dir, name), body);
  return dir;
}

test('the command fails on a function only a test uses, and passes once it is used', (t) => {
  const dir = fixture(t, {
    'app-a.js': 'function orphan() {}\n',
    'app-a.test.js': 'orphan();\n',
    allow: '',
  });
  const breach = spawnSync(process.execPath, [script, dir, join(dir, 'allow')], { encoding: 'utf8' });
  assert.equal(breach.status, 1);
  assert.equal(breach.stderr, `${dir}/app-a.js:orphan is used by no UI script; delete it\n`);

  writeFileSync(join(dir, 'app-b.js'), 'orphan();\n');
  const clean = spawnSync(process.execPath, [script, dir, join(dir, 'allow')], { encoding: 'utf8' });
  assert.deepEqual([clean.status, clean.stderr], [0, '']);
});

test('nested functions and top-level bindings are checked, object members are not', () => {
  const code = 'const LIMIT = 1;\nApp.x = (function () {\n  async function lost() {}\n  return { key: 1 };\n})();\n';
  assert.deepEqual(deadNames({ 'app-x.js': code }), ['app-x.js: LIMIT', 'app-x.js: lost']);
});

test('the unit-test export block is not a use', () => {
  const code = 'function a() {}\nif (typeof module !== "undefined") {\n  module.exports = {\n    a,\n  };\n}\n';
  assert.deepEqual(deadNames({ 'app-x.js': code }), ['app-x.js: a']);
});

test('a name declared twice and never used is dead twice', () => {
  const files = { 'app-a.js': 'function twin() {}\n', 'app-b.js': 'function twin() {}\n' };
  assert.deepEqual(deadNames(files), ['app-a.js: twin', 'app-b.js: twin']);
});

test('comments, strings and regex literals name nothing', () => {
  const code = `// a\n/* b */ 'c' "d" x = /e[/]f/g.test(y); return /g/; z = 1 / h / 2;`;
  assert.deepEqual(identifiers(code), ['x', 'test', 'y', 'return', 'z', 'h']);
});

test('template literals name only what they interpolate, also nested', () => {
  const code = 'a = `b ${c({ d: 1 })} e ${`f ${g}`} $h \\` i`; j();';
  assert.deepEqual(identifiers(code), ['a', 'c', 'd', 'g', 'j']);
});

test('a listed name that is no longer dead fails, and so does a line without a reason', (t) => {
  const dir = fixture(t, { 'app-a.js': 'function a() {}\na();\n', allow: '# note\napp-a.js:a later\n' });
  const allow = join(dir, 'allow');
  assert.deepEqual(check(dir, allow), [`${allow}: app-a.js:a is not dead; remove its line`]);
  assert.throws(() => parseAllow('app-a.js:a'), { message: 'app-a.js:a has no reason; write `app-a.js:a <why it stays>`' });
});

test('a directory without UI sources fails instead of passing', (t) => {
  const dir = fixture(t, { allow: '' });
  assert.throws(() => check(dir, join(dir, 'allow')), { message: `no UI source under ${dir}` });
});
