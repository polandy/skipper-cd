// Fails on a local link in a markdown file that points at no file or heading (docs/dev/local-ci.md).
import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { posix } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = process.argv[2] ?? fileURLToPath(new URL('..', import.meta.url));
const MKDOCS_DIR = 'docs/user/';
// Rendered by the docs workflow, never committed.
const GENERATED = 'docs/user/assets/screenshots/';
const OWN_REPO = /^https:\/\/github\.com\/polandy\/skipper-cd\/(?:blob|tree)\/main\//;
const EXTERNAL = /^(?:[a-z][a-z0-9+.-]*:|\/\/)/i;
const LINK_PATTERNS = [
  /\]\(\s*(<[^<>\n]*>|(?:[^()\s]|\([^()\s]*\))+)/g,
  /^ {0,3}\[(?!\^)[^\]\n]+\]:[ \t]*(<[^<>\n]*>|\S+)/gm,
  /<(?:a|img|source)\b[^<>]*?\s(?:href|src|srcset)="([^"]*)"/g,
];

// -z keeps paths unquoted; --others counts a doc that is not committed yet.
const files = execFileSync('git', ['-C', ROOT, 'ls-files', '-z', '--cached', '--others', '--exclude-standard'], {
  encoding: 'utf8',
  maxBuffer: 1 << 26,
})
  .split('\0')
  .filter((path) => path && !/(^|\/)(vendor|node_modules)\//.test(path));
const present = new Set(files);
for (const path of files) {
  for (let dir = posix.dirname(path); dir !== '.'; dir = posix.dirname(dir)) present.add(dir);
}
present.add('.');

const read = (path) => readFileSync(posix.join(ROOT, path), 'utf8');
const blank = (text) => text.replace(/[^\n]/g, ' ');

// Blanked rather than removed, so line numbers survive.
function withoutFencesAndComments(text) {
  let fence = null;
  const lines = text.split('\n').map((line) => {
    const marker = /^[\s>]*(`{3,}|~{3,})(.*)$/.exec(line);
    if (fence) {
      if (marker && marker[1].startsWith(fence) && !marker[2].trim()) fence = null;
      return '';
    }
    if (marker && !(marker[1][0] === '`' && marker[2].includes('`'))) {
      fence = marker[1];
      return '';
    }
    return line;
  });
  return lines.join('\n').replace(/<!--[\s\S]*?-->/g, blank);
}

// A code span never crosses a blank line.
const CODE_SPAN = /(?<!`)(`+)(?!`)((?:(?!\n[ \t]*\n)[\s\S])*?)(?<!`)\1(?!`)/g;

function slug(heading, mkdocs) {
  const text = heading
    .replace(/!?\[([^\]]*)\](\([^)]*\)|\[[^\]]*\])/g, '$1')
    .replace(CODE_SPAN, (_, ticks, code) => code.replace(/</g, '\u0001'))
    .replace(/<\/?[a-zA-Z][^>]*>/g, '')
    .trim()
    .toLowerCase();
  if (mkdocs) {
    return text.normalize('NFKD').replace(/[^a-z0-9_\s-]/g, '').trim().replace(/[\s-]+/g, '-');
  }
  return text.replace(/[^\p{L}\p{M}\p{N}_\s-]/gu, '').replace(/\s/g, '-');
}

const anchorCache = new Map();
function anchorsOf(path) {
  if (anchorCache.has(path)) return anchorCache.get(path);
  const mkdocs = path.startsWith(MKDOCS_DIR);
  const text = withoutFencesAndComments(read(path));
  const anchors = new Set();
  for (const [, id] of text.matchAll(/<[a-z]+\b[^<>]*?\s(?:id|name)="([^"]+)"/g)) anchors.add(id);
  for (const [, heading] of text.matchAll(/^ {0,3}#{1,6}[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$/gm)) {
    const explicit = mkdocs && /\s*\{:?\s*#([^\s}]+)[^}]*\}$/.exec(heading);
    if (explicit) {
      anchors.add(explicit[1]);
      continue;
    }
    const base = slug(heading, mkdocs);
    let unique = base;
    for (let n = 1; anchors.has(unique); n++) unique = `${base}${mkdocs ? '_' : '-'}${n}`;
    anchors.add(unique);
  }
  anchorCache.set(path, anchors);
  return anchors;
}

// The reason a link is broken, '' for a good one, null for one that is not checked.
function breach(from, link) {
  const own = OWN_REPO.test(link);
  if (!own && EXTERNAL.test(link)) return null;
  const [beforeHash, ...hash] = link.replace(OWN_REPO, '/').split('#');
  const raw = safeDecode(beforeHash.split('?')[0]);
  let target = from;
  if (raw) {
    target = posix.normalize(raw.startsWith('/') ? `.${raw}` : posix.join(posix.dirname(from), raw)).replace(/(?<=.)\/$/, '');
  }
  if (target === '..' || target.startsWith('../')) return 'points outside the repository';
  if (target.startsWith(GENERATED)) return null;
  if (!present.has(target)) return `no such file: ${target}`;
  const anchor = safeDecode(hash.join('#'));
  if (anchor && target.endsWith('.md') && !anchorsOf(target).has(anchor)) return `no such heading in ${target}`;
  return '';
}

function safeDecode(text) {
  try {
    return decodeURIComponent(text);
  } catch {
    return text;
  }
}

const docs = files.filter((path) => path.endsWith('.md'));
const broken = [];
let checked = 0;
for (const doc of docs) {
  const text = withoutFencesAndComments(read(doc)).replace(CODE_SPAN, blank);
  const found = [];
  for (const pattern of LINK_PATTERNS) {
    for (const match of text.matchAll(pattern)) {
      found.push({ at: match.index + match[0].lastIndexOf(match[1]), link: match[1].replace(/^<|>$/g, '') });
    }
  }
  // The inline pattern stops at the image of `[![i](a)](b)`; its `](b)` matches on its own.
  for (const { at, link } of found.sort((a, b) => a.at - b.at)) {
    const reason = breach(doc, link);
    if (reason === null) continue;
    checked++;
    if (reason) broken.push(`  ${doc}:${text.slice(0, at).split('\n').length}: ${link} (${reason})`);
  }
}

if (docs.length === 0) {
  console.log('ERROR: no markdown files found; nothing was checked.');
  process.exit(1);
}
if (broken.length) {
  console.log(`ERROR: broken local links in the docs:\n${broken.join('\n')}`);
  console.log('Fix the path or the #anchor, or drop the link.');
  process.exit(1);
}
console.log(`OK: ${checked} local doc links in ${docs.length} markdown files resolve.`);
