// Contrast floor over the parsed theme palettes of app.css (`make ui-unit`). Not embedded or served.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const css = fs
  .readFileSync(path.join(__dirname, 'app.css'), 'utf8')
  .replace(/\/\*[\s\S]*?\*\//g, '');
const THEMES = ['catppuccin', 'nord', 'solarized', 'gruvbox', 'rose-pine', 'flake'];
const AA_TEXT = 4.5;
const AA_NONTEXT = 3.0;

// Custom-property rules whose selector is a :root form, in source order (later wins, as in the cascade).
const rules = [];
for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
  const decls = [...m[2].matchAll(/(--[\w-]+)\s*:\s*([^;]+);?/g)].map((d) => [d[1], d[2].trim()]);
  if (!decls.length) continue;
  for (const sel of m[1].split(',').map((s) => s.trim())) {
    if (sel.startsWith(':root')) rules.push({ sel, decls });
  }
}

function matches(sel, theme, light) {
  if (/^:root$/.test(sel)) return true;
  const isLight = /\.light$/.test(sel);
  if (isLight && !light) return false;
  const base = sel.replace(/\.light$/, '');
  if (base === ':root') return true;
  let m = base.match(/^:root\[data-theme="([^"]+)"\]$/);
  if (m) return m[1] === theme;
  m = base.match(/^:root\[data-theme\]:not\(\[data-theme="([^"]+)"\]\)$/);
  if (m) return m[1] !== theme;
  return false;
}

// The computed custom properties of one theme variant.
function palette(theme, light) {
  const props = {};
  for (const r of rules) {
    if (!matches(r.sel, theme, light)) continue;
    for (const [k, v] of r.decls) props[k] = v;
  }
  return props;
}

const hex = (s) => {
  const h = s.replace('#', '');
  return {
    r: parseInt(h.slice(0, 2), 16),
    g: parseInt(h.slice(2, 4), 16),
    b: parseInt(h.slice(4, 6), 16),
    a: 1,
  };
};

function colour(expr, props, depth = 0) {
  assert.ok(depth < 12, `custom property cycle at ${expr}`);
  expr = expr.trim();
  if (expr === 'transparent') return { r: 0, g: 0, b: 0, a: 0 };
  if (/^#[0-9a-f]{3}$/i.test(expr)) return hex(`#${[...expr.slice(1)].map((d) => d + d).join('')}`);
  if (/^#[0-9a-f]{6}$/i.test(expr)) return hex(expr);
  let m = expr.match(/^var\((--[\w-]+)\)$/);
  if (m) {
    assert.ok(props[m[1]] !== undefined, `${m[1]} is not defined`);
    return colour(props[m[1]], props, depth + 1);
  }
  m = expr.match(/^color-mix\(in srgb,\s*(.+?)\s+(\d+)%,\s*(.+)\)$/);
  if (m) {
    const p = Number(m[2]) / 100;
    const a = colour(m[1], props, depth + 1);
    const b = colour(m[3], props, depth + 1);
    // Premultiplied mix, as CSS does it.
    const al = a.a * p + b.a * (1 - p);
    const ch = (k) => (al === 0 ? 0 : (a[k] * a.a * p + b[k] * b.a * (1 - p)) / al);
    return { r: ch('r'), g: ch('g'), b: ch('b'), a: al };
  }
  throw new Error(`cannot resolve colour ${expr}`);
}

const over = (fg, bg) => ({
  r: fg.r * fg.a + bg.r * (1 - fg.a),
  g: fg.g * fg.a + bg.g * (1 - fg.a),
  b: fg.b * fg.a + bg.b * (1 - fg.a),
  a: 1,
});

function lum(c) {
  const f = (v) => {
    v /= 255;
    return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * f(c.r) + 0.7152 * f(c.g) + 0.0722 * f(c.b);
}

function ratio(a, b) {
  const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const STATES = ['accent', 'success', 'diff-add', 'queued', 'danger', 'rollback'];
const SURFACES = {
  base: '--bg-base',
  deep: '--bg-deep',
  sunken: '--bg-sunken',
  raised: '--bg-raised',
};

// Every pair of the concept's contrast rules that fails in one theme variant, as "<variant>: <pair> <ratio>".
function violations(theme, light) {
  const props = palette(theme, light);
  const c = (token) => colour(`var(${token})`, props);
  const out = [];
  const need = (pair, fg, bg, min) => {
    const r = ratio(fg, bg);
    if (r < min) out.push(`${theme} ${light ? 'light' : 'dark'}: ${pair}`);
  };
  const base = c('--bg-base');
  for (const [tok, surfaces] of [
    ['--text-primary', Object.keys(SURFACES)],
    ['--text-secondary', Object.keys(SURFACES)],
    ['--text-muted', ['base', 'sunken']],
  ]) {
    for (const s of surfaces) need(`${tok} on ${s}`, c(tok), c(SURFACES[s]), AA_TEXT);
  }
  for (const st of STATES) {
    need(`--${st}-text on base`, c(`--${st}-text`), base, AA_TEXT);
    if (props[`--${st}-dim`] !== undefined) {
      need(`--${st}-text on --${st}-dim`, c(`--${st}-text`), over(c(`--${st}-dim`), base), AA_TEXT);
    }
    need(`--${st} icon on base`, c(`--${st}`), base, AA_NONTEXT);
  }
  need('sunken on solid --danger', c('--bg-sunken'), c('--danger'), AA_TEXT);
  return out;
}

const all = THEMES.flatMap((t) => [false, true].map((l) => violations(t, l))).flat();

// Failures that predate the contrast floor and that no S2 row item fixes; each is a later slice's job.
// An entry that no longer fails must be deleted, so the list can only shrink.
const KNOWN_GAPS = [
  'catppuccin light: --accent-text on --accent-dim',
  'catppuccin light: --accent icon on base',
  'catppuccin light: --success-text on --success-dim',
  'catppuccin light: --diff-add icon on base',
  'catppuccin light: --queued icon on base',
  'catppuccin light: sunken on solid --danger',
  'nord dark: --accent-text on --accent-dim',
  'nord dark: --success-text on --success-dim',
  'nord dark: --danger-text on base',
  'nord dark: --danger-text on --danger-dim',
  'nord dark: --danger icon on base',
  'nord dark: --rollback-text on base',
  'nord dark: --rollback-text on --rollback-dim',
  'nord dark: sunken on solid --danger',
  'nord light: --text-muted on sunken',
  'nord light: sunken on solid --danger',
  'solarized dark: --accent-text on base',
  'solarized dark: --accent-text on --accent-dim',
  'solarized dark: --success-text on base',
  'solarized dark: --success-text on --success-dim',
  'solarized dark: --diff-add-text on base',
  'solarized dark: --queued-text on base',
  'solarized dark: --queued-text on --queued-dim',
  'solarized dark: --danger-text on base',
  'solarized dark: --danger-text on --danger-dim',
  'solarized dark: --danger icon on base',
  'solarized dark: --rollback-text on base',
  'solarized dark: --rollback-text on --rollback-dim',
  'solarized dark: --rollback icon on base',
  'solarized dark: sunken on solid --danger',
  'solarized light: --text-muted on sunken',
  'solarized light: --success icon on base',
  'solarized light: sunken on solid --danger',
  'gruvbox dark: --accent-text on --accent-dim',
  'gruvbox dark: --danger-text on base',
  'gruvbox dark: --danger-text on --danger-dim',
  'gruvbox dark: --rollback-text on --rollback-dim',
  'gruvbox light: --text-muted on sunken',
  'gruvbox light: --success-text on base',
  'gruvbox light: --success-text on --success-dim',
  'gruvbox light: --diff-add-text on base',
  'rose-pine light: --text-muted on sunken',
  'rose-pine light: --queued icon on base',
  'rose-pine light: --rollback icon on base',
  'rose-pine light: sunken on solid --danger',
  'flake light: --queued icon on base',
  'flake light: sunken on solid --danger',
];

test('contrast: the palette parser sees all twelve theme variants', () => {
  for (const theme of THEMES) {
    for (const light of [false, true]) {
      assert.match(
        palette(theme, light)['--base'] ?? '',
        /^#[0-9a-f]{6}$/i,
        `${theme} ${light}: --base`,
      );
    }
  }
  assert.notEqual(palette('nord', true)['--base'], palette('nord', false)['--base']);
});

test('contrast: no pair of the concept floor fails beyond the known gaps', () => {
  assert.deepEqual(
    all.filter((v) => !KNOWN_GAPS.includes(v)),
    [],
  );
});

test('contrast: every known gap still fails', () => {
  assert.deepEqual(
    KNOWN_GAPS.filter((g) => !all.includes(g)),
    [],
  );
});

// Colour maps (S3): one status map, one health map.
const HEALTH = ['healthy', 'unhealthy', 'starting', 'stopped', 'unknown'];
test('each health colour is assigned to --hc by exactly one rule', () => {
  for (const h of HEALTH) {
    const n = [...css.matchAll(new RegExp(`--hc:\\s*var\\(--h-${h}\\)`, 'g'))].length;
    assert.equal(n, 1, `--hc: var(--h-${h}) should appear once, found ${n}`);
  }
});

test('the health map is one grouped rule over every health surface', () => {
  const m = css.match(/:is\(([^)]*)\)\[data-health="healthy"\]\s*\{\s*--hc/);
  assert.ok(m, 'no grouped :is(...)[data-health="healthy"] { --hc } rule');
  for (const sel of [
    '.health-pill',
    '.health-panel',
    '.hp-status',
    '.hp-phase',
    '.hp-strip span',
  ]) {
    assert.ok(m[1].includes(sel), `${sel} missing from the health map`);
  }
});

test('no status colour class .badge-<status> remains in the stylesheet', () => {
  const left = [...css.matchAll(/\.badge-([a-z_]+)/g)]
    .map((x) => x[1])
    .filter((n) => n !== 'ico' && n !== 'lbl');
  assert.deepEqual(left, []);
});

test('badge and event row take --st from the one status map', () => {
  const map = css.match(/\{\s*--st:\s*var\(--danger\);\s*--st-text/);
  assert.ok(map, 'the danger group of the map sets --st and --st-text together');
  const sel = css.match(/([^{}]*)\{\s*--st:\s*var\(--danger\)/)[1];
  for (const c of ['.badge', '.event-row'])
    assert.ok(sel.includes(c), `${c} not in the status map`);
});

// S5 token floor: shadows, z-index, durations and reduced motion are tokens.

const MARKER = '/* == tokens end == */';
const src = fs.readFileSync(path.join(__dirname, 'app.css'), 'utf8'); // with comments: the marker is one
const body = src.slice(src.indexOf(MARKER) + MARKER.length).replace(/\/\*[\s\S]*?\*\//g, '');
const lines = body.split('\n');
const hits = (re) => lines.filter((l) => re.test(l)).map((l) => l.trim());

test('marker exists, so the scan covers the rules', () => {
  assert.ok(src.includes(MARKER));
  assert.ok(lines.length > 1000);
});

test('every elevation shadow is a --shadow-* token (inset bars, rings and glows are not elevation)', () => {
  const elevation = hits(/box-shadow:/).filter(
    (l) => !/box-shadow:\s*(var\(|none|inset |0 0 )/.test(l),
  );
  assert.deepEqual(elevation, []);
});

test('no z-index literal', () => {
  assert.deepEqual(hits(/z-index:\s*-?\d/), []);
});

test('no duration literal in a transition or a one-shot animation', () => {
  const lit = hits(/(transition|animation)[a-z-]*:[^;]*[\d.]+m?s([^a-z]|$)/).filter(
    (l) => !/infinite/.test(l),
  );
  assert.deepEqual(lit, []);
});

test('looping pulses use only the four named keyframes', () => {
  const names = new Set(
    hits(/animation:[^;]*infinite/).map((l) => l.match(/animation:\s*([\w-]+)/)[1]),
  );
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

// Radius scale (S6): every radius after the marker is a token.
const TOKENS_END = '/* == tokens end == */';
const rawCss = fs.readFileSync(path.join(__dirname, 'app.css'), 'utf8');
const stripComments = (s) => s.replace(/\/\*[\s\S]*?\*\//g, '');

test('no border-radius after the token marker is a px literal', () => {
  const after = stripComments(rawCss.slice(rawCss.indexOf(TOKENS_END) + TOKENS_END.length));
  const hits = after.split('\n').filter((l) => /border-radius:[^;]*\d+px/.test(l));
  assert.deepEqual(
    hits.map((l) => l.trim()),
    [],
  );
});

test('the --radius alias is gone and the radius scale is defined', () => {
  const all = stripComments(rawCss);
  assert.doesNotMatch(all, /var\(--radius\)|--radius:/);
  for (const [name, value] of [
    ['xs', '4px'],
    ['chip', '5px'],
    ['md', '8px'],
    ['sheet', '12px'],
    ['pill', '999px'],
  ]) {
    assert.match(all, new RegExp(`--r-${name}:\\s*${value};`));
  }
});

// Type scale (S7): sizes, weights, tracking and line heights after the marker come from the scale.
const afterMarker = () =>
  stripComments(rawCss.slice(rawCss.indexOf(TOKENS_END) + TOKENS_END.length))
    .split('\n')
    .map((l) => l.trim());
const declValues = (prop) =>
  afterMarker().flatMap((l) =>
    [...l.matchAll(new RegExp(`(?:^|[;{\\s])${prop}:\\s*([^;}]+)`, 'g'))].map((m) => m[1].trim()),
  );

test('every font-size after the token marker is an --fs-* token', () => {
  const bad = declValues('font-size').filter(
    (v) => !/^var\(--fs-(2xs|xs|sm|md|lg|xl)\)$/.test(v) && v !== 'inherit',
  );
  assert.deepEqual(bad, []);
  const shorthand = declValues('font').filter((v) => /\d(px|em|rem)/.test(v));
  assert.deepEqual(shorthand, []);
});

test('font weights are 400, 500 or 600 and <b>/<strong> do not synthesise 700', () => {
  const bad = declValues('font-weight').filter((v) => !/^(400|500|600|inherit)$/.test(v));
  assert.deepEqual(bad, []);
  assert.match(stripComments(rawCss), /(^|[\s,}])b,\s*strong\s*\{[^}]*font-weight:\s*600/);
});

test('letter-spacing is --track-eyebrow or -0.01em', () => {
  const bad = declValues('letter-spacing').filter(
    (v) => v !== 'var(--track-eyebrow)' && v !== '-0.01em',
  );
  assert.deepEqual(bad, []);
});

test('line-height is --lh-tight, --lh-body or 1 for a glyph box', () => {
  const bad = declValues('line-height').filter((v) => !/^(var\(--lh-(tight|body)\)|1)$/.test(v));
  assert.deepEqual(bad, []);
});

// Spacing scale (S8): gap, padding and margin after the marker come from --sp-*; dimming opacities from four values.
const SPACING_PROPS =
  '(?:row-gap|column-gap|gap|padding(?:-(?:top|right|bottom|left|inline|block)[a-z-]*)?|margin(?:-(?:top|right|bottom|left|inline|block)[a-z-]*)?)';
const spacingDecls = () =>
  afterMarker().flatMap((l) =>
    [...l.matchAll(new RegExp(`(?:^|[;{\\s])(${SPACING_PROPS}):\\s*([^;}]+)`, 'g'))].map(
      (m) => `${m[1]}: ${m[2].trim()}`,
    ),
  );

test('gap, padding and margin after the token marker carry no positive px literal', () => {
  const bad = spacingDecls().filter((d) => /(^|[^-\w.])\d+(\.\d+)?px/.test(d));
  assert.deepEqual(bad, []);
});

test('a deploy row pads --sp-5 --sp-7, a one-line stack row --sp-4 --sp-7, a two-line row --sp-4 --sp-5', () => {
  const all = stripComments(rawCss);
  const rowRule = (sel) => all.match(new RegExp(`(?:^|\\n)\\s*${sel}\\s*\\{([^}]*)\\}`))[1];
  assert.match(rowRule('\\.event-row'), /padding:\s*var\(--sp-5\) var\(--sp-7\);/);
  assert.match(rowRule('\\.roster-row'), /padding:\s*var\(--sp-4\) var\(--sp-7\);/);
  assert.match(all, /padding:\s*var\(--sp-4\) var\(--sp-5\);/);
});

test('every opacity after the token marker is 0, 1 or one of 0.3 / 0.5 / 0.62 / 0.72', () => {
  const bad = declValues('opacity').filter((v) => !/^(0|1|0\.3|0\.5|0\.62|0\.72)$/.test(v));
  assert.deepEqual(bad, []);
});

// Button (S9): one .btn component; the parallel families, their own focus rings and per-family touch rules are gone.
const MERGED_BUTTON_CLASSES = [
  'dp-act',
  'retry-btn',
  'le-retry',
  'update-banner-reload',
  'hp-fold-toggle',
  'clog-tool',
  'drawer-close',
  'theme-notice-close',
  'update-banner-close',
  'dp-close',
];
const uiSources = () =>
  fs
    .readdirSync(__dirname)
    .filter((f) => /^app-.*\.js$/.test(f) && !f.endsWith('.test.js'))
    .concat('index.html', 'app.css')
    .map((f) => [f, fs.readFileSync(path.join(__dirname, f), 'utf8')]);

test('the merged button and close classes no longer exist in the UI sources', () => {
  const left = [];
  for (const [f, src] of uiSources()) {
    for (const c of MERGED_BUTTON_CLASSES) {
      const asClass = new RegExp(`\\.${c}(?![\\w-])|class="[^"]*\\b${c}(?![\\w-])`);
      if (asClass.test(stripComments(src))) left.push(`${f}: ${c}`);
    }
  }
  assert.deepEqual(left, []);
});

test('no .btn rule sets its own focus ring: the global ring is the only one', () => {
  const own = [
    ...stripComments(rawCss).matchAll(/([^{}]*\.btn[^{}]*:focus(?:-visible)?[^{}]*)\{([^}]*)\}/g),
  ]
    .filter((m) => /outline/.test(m[2]))
    .map((m) => m[1].trim());
  assert.deepEqual(own, []);
});

test('one pointer: coarse rule lifts every free-standing .btn and tab to 44px', () => {
  const all = stripComments(rawCss);
  const blocks = [...all.matchAll(/@media \(pointer: coarse\)\s*\{([\s\S]*?\})\s*\}/g)];
  assert.equal(blocks.length, 1, 'exactly one pointer: coarse block');
  assert.match(
    blocks[0][1],
    /\.btn:not\(\[data-size="sm"\]\)[^{]*\{[^}]*min-height:\s*44px;[^}]*min-width:\s*44px/,
  );
});

test('a dense .btn keeps a 24px hit area through ::after', () => {
  assert.match(
    stripComments(rawCss),
    /\.btn\[data-size="sm"\]::after[^{]*\{[^}]*min-width:\s*24px;\s*min-height:\s*24px/,
  );
});

// Notice (S10, K12): one .notice[data-tone] anatomy; the five parallel frames are gone; one role="status" for notices.
const MERGED_NOTICE_CLASSES = [
  'theme-notice',
  'update-banner',
  'host-stale-banner',
  'load-error',
  'le-msg',
  'le-ico',
  'ht-text',
  'ht-ico',
];
const html = fs.readFileSync(path.join(__dirname, 'index.html'), 'utf8');

test('the five notice frames no longer exist as classes in the UI sources', () => {
  const left = [];
  for (const [f, src] of uiSources()) {
    for (const c of MERGED_NOTICE_CLASSES) {
      const asClass = new RegExp(
        `\\.${c}(?![\\w-])|class(Name)?(=|\\s*=\\s*)['"][^'"]*\\b${c}(?![\\w-])|classList\\.\\w+\\('${c}'`,
      );
      if (asClass.test(stripComments(src))) left.push(`${f}: ${c}`);
    }
  }
  assert.deepEqual(left, []);
});

test('every notice in index.html is .notice with one tone: icon, text, then its buttons', () => {
  const opens = html.match(/class="notice"/g) || [];
  assert.equal(
    opens.length,
    7,
    'update, whats-new, theme, stale host, pause banner and the two status lines',
  );
  for (const m of html.matchAll(/<div class="notice"([^>]*)>/g)) {
    const tones = m[1].match(/data-tone="(info|warn|ok|danger)"/g) || [];
    assert.equal(tones.length, 1, m[0]);
    // The pause banner and the offline line sit outside the bar, so they announce themselves.
    if (/id="(pause|offline)-banner"/.test(m[1])) assert.match(m[1], /role="status"/);
    else assert.doesNotMatch(m[1], /role=/, `a notice is no live region of its own: ${m[0]}`);
  }
  const body = (id) => html.slice(html.indexOf(`id="${id}"`)).split('\n</div>')[0];
  for (const id of ['update-banner', 'whatsnew-notice', 'theme-notice']) {
    assert.match(
      body(id),
      /<svg class="notice-ico"[^]*<span class="notice-text"[^]*<button class="btn dismiss"[^>]*aria-label="Dismiss">&times;<\/button>$/,
      id,
    );
  }
});

test('notices announce through the bar or the pause banner; the toast, the needs status and the failed-tick row are live regions too', () => {
  const live = [...html.matchAll(/<[^>]*role="status"[^>]*>/g)].map(
    (m) => (m[0].match(/data-testid="([^"]+)"/) || [])[1],
  );
  assert.deepEqual(live.sort(), [
    'a11y-announce',
    'needs-status',
    'needs-tick-error',
    'notice-bar',
    'offline-banner',
    'pause-banner',
    'toast',
  ]);
  const bar = html.slice(html.indexOf('data-testid="notice-bar"'));
  for (const id of ['update-banner', 'whatsnew-notice', 'theme-notice']) {
    assert.ok(
      bar.indexOf(`id="${id}"`) < bar.indexOf('</section>'),
      `${id} sits in the notice bar`,
    );
  }
  for (const [f, src] of uiSources()) {
    if (f.endsWith('.js')) assert.doesNotMatch(src, /role="status"/, `${f} renders no live region`);
  }
});

test('one .notice rule set carries the four tones through one map', () => {
  const all = stripComments(rawCss);
  for (const tone of ['info', 'warn', 'ok', 'danger']) {
    assert.match(all, new RegExp(`\\.notice\\[data-tone="${tone}"\\]\\s*\\{[^}]*--nt:`), tone);
  }
});

const MERGED_EYEBROW_CLASSES = [
  'dp-k',
  'drawer-title',
  'vo-label',
  'sec-label',
  'hk-label',
  'of-key',
];
const MERGED_HOST_CLASSES = ['host-mono', 'host-tag'];

test('the six eyebrow classes and the two host chip forms no longer exist in the UI sources', () => {
  const left = [];
  for (const [f, src] of uiSources()) {
    for (const c of [...MERGED_EYEBROW_CLASSES, ...MERGED_HOST_CLASSES]) {
      const asClass = new RegExp(
        `\\.${c}(?![\\w-])|class(Name)?(=|\\s*=\\s*)['"][^'"]*\\b${c}(?![\\w-])|querySelector\\w*\\('[^']*\\.${c}`,
      );
      if (asClass.test(stripComments(src))) left.push(`${f}: ${c}`);
    }
  }
  assert.deepEqual(left, []);
});

test('one .eyebrow rule: 10px mono uppercase, 0.06em, weight 500', () => {
  const rule = stripComments(rawCss).match(/\n\s*\.eyebrow\s*\{([^}]*)\}/);
  assert.ok(rule, '.eyebrow is defined');
  assert.match(rule[1], /font-family:\s*var\(--font-mono\)/);
  assert.match(rule[1], /font-size:\s*var\(--fs-2xs\)/);
  assert.match(rule[1], /font-weight:\s*500/);
  assert.match(rule[1], /letter-spacing:\s*var\(--track-eyebrow\)/);
  assert.match(rule[1], /text-transform:\s*uppercase/);
});

test('the host chip has one colour mix for both sizes', () => {
  const css = stripComments(rawCss);
  const base = css.match(/\n\s*\.host-chip\s*\{([^}]*)\}/);
  assert.ok(base, 'the base .host-chip rule exists');
  assert.match(base[1], /\bcolor:\s*color-mix\(/);
  assert.match(base[1], /background:\s*color-mix\(/);
  for (const m of css.matchAll(/\.host-chip\[data-size="(?:inline|tag)"\]\s*\{([^}]*)\}/g)) {
    assert.doesNotMatch(m[1], /(?:^|[;\s])color:/, 'a size sets no colour of its own');
  }
  assert.match(css, /\.host-chip\[data-size="tag"\]/);
  assert.match(css, /\.host-chip\[data-size="inline"\]/);
});
