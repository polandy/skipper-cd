// S5 token floor over app.css: shadows, z-index, durations and reduced motion are tokens (`make ui-unit`). Not embedded or served.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const MARKER = '/* == tokens end == */';
const src = fs.readFileSync(path.join(__dirname, 'app.css'), 'utf8');
const body = src.slice(src.indexOf(MARKER) + MARKER.length).replace(/\/\*[\s\S]*?\*\//g, '');
const lines = body.split('\n');
const hits = (re) => lines.filter((l) => re.test(l)).map((l) => l.trim());

test('marker exists, so the scan covers the rules', () => {
  assert.ok(src.includes(MARKER));
  assert.ok(lines.length > 1000);
});

test('every elevation shadow is a --shadow-* token (inset bars, rings and glows are not elevation)', () => {
  const elevation = hits(/box-shadow:/).filter((l) => !/box-shadow:\s*(var\(|none|inset |0 0 )/.test(l));
  assert.deepEqual(elevation, []);
});

test('no z-index literal', () => {
  assert.deepEqual(hits(/z-index:\s*-?\d/), []);
});

test('no duration literal in a transition or a one-shot animation', () => {
  const lit = hits(/(transition|animation)[a-z-]*:[^;]*[\d.]+m?s([^a-z]|$)/).filter((l) => !/infinite/.test(l));
  assert.deepEqual(lit, []);
});

test('looping pulses use only the four named keyframes', () => {
  const names = new Set(hits(/animation:[^;]*infinite/).map((l) => l.match(/animation:\s*([\w-]+)/)[1]));
  assert.deepEqual([...names].sort(), ['breathe', 'hpulse', 'shimmer', 'spin']);
});

test('exactly one prefers-reduced-motion block, at the end, zeroing the durations', () => {
  const blocks = [...body.matchAll(/@media[^{]*prefers-reduced-motion/g)];
  assert.equal(blocks.length, 1);
  const tail = body.slice(blocks[0].index);
  assert.match(tail, /--dur-fast:\s*0ms/);
  assert.match(tail, /animation:\s*none/);
  // nothing but the block's own closing follows it: it is the last rule in the file
  const depth = [...tail].reduce((d, c) => d + (c === '{') - (c === '}'), 0);
  assert.equal(depth, 0);
});
