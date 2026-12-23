// Fails on a local link in a markdown file that points at no file or heading (docs/dev/local-ci.md).
import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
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
];
const HTML_TAG = /<(?:a|img|source)\b[^<>]*>/g;
const HTML_ATTRIBUTE = /\s(href|src|srcset)=(?:"([^"]*)"|'([^']*)')/g;
const LINE_ANCHOR = /^L\d+(C\d+)?(-L\d+(C\d+)?)?$/;

// -z keeps paths unquoted; --others counts a doc that is not committed yet.
const files = execFileSync('git', ['-C', ROOT, 'ls-files', '-z', '--cached', '--others', '--exclude-standard'], {
  encoding: 'utf8',
  maxBuffer: 1 << 26,
})
  .split('\0')
  // git still lists a tracked file that is deleted but not staged.
  .filter((path) => path && !/(^|\/)(vendor|node_modules)\//.test(path) && existsSync(posix.join(ROOT, path)));
const present = new Set(files);
for (const path of files) {
  for (let dir = posix.dirname(path); dir !== '.'; dir = posix.dirname(dir)) present.add(dir);
}
present.add('.');

const read = (path) => readFileSync(posix.join(ROOT, path), 'utf8');
const blank = (text) => text.replace(/[^\n]/g, ' ');

const LIST_ITEM = /^ *(?:[-+*]|\d{1,9}[.)])(?: {1,4}(?! )| )/;
// Blocks whose body is indented by four: admonitions, tabs, footnotes.
const INDENTED_BODY = /^ *(?:!!!|\?\?\?\+?|===[!+]?|\[\^[^\]]+\]:)(?: |$)/;

// Code blocks are emptied, not removed, so line numbers survive.
function withoutCodeBlocks(text) {
  let fence = null;
  let comment = false;
  let indented = false;
  let afterBlank = true;
  const columns = [];
  const lines = text.split('\n').map((line) => {
    const body = line.replace(/^(?: {0,3}> ?)+/, '').replace(/\t/g, '    ');
    const marker = /^ *(`{3,}|~{3,})(.*)$/.exec(body);
    if (fence) {
      if (marker && marker[1].startsWith(fence) && !marker[2].trim()) {
        fence = null;
        afterBlank = true;
      }
      return '';
    }
    if (comment) {
      comment = !line.includes('-->');
      return line;
    }
    if (!body.trim()) {
      afterBlank = true;
      return line;
    }
    const indent = body.length - body.trimStart().length;
    const item = LIST_ITEM.exec(body);
    // A lazy continuation line ends no container.
    if (afterBlank || item) {
      while (columns.length && indent < columns.at(-1)) columns.pop();
    }
    const startsCode = indent >= (columns.at(-1) ?? 0) + 4 && (afterBlank || indented);
    afterBlank = false;
    indented = startsCode;
    if (indented) return '';
    if (marker && !(marker[1][0] === '`' && marker[2].includes('`'))) {
      fence = marker[1];
      return '';
    }
    // Masking leaves only a comment that does not close on this line.
    comment = prose(body).includes('<!--');
    if (item) columns.push(item[0].length);
    else if (INDENTED_BODY.test(body)) columns.push(indent + 4);
    if (/^ {0,3}#/.test(body)) afterBlank = true;
    return line;
  });
  return lines.join('\n');
}

// A code span never crosses a blank line.
const CODE_SPAN = /(?<!`)(`+)(?!`)((?:(?!\n[ \t]*\n)[\s\S])*?)(?<!`)\1(?!`)/g;
// One pattern, so whichever opens first wins: `<!--` in code is text, a backtick in a comment too.
const CODE_OR_COMMENT = new RegExp(`${CODE_SPAN.source}|<!--[\\s\\S]*?-->`, 'g');

// Overwrites the matches `hide` accepts with spaces, keeping every offset.
function mask(text, hide) {
  let out = '';
  let end = 0;
  for (const match of text.matchAll(CODE_OR_COMMENT)) {
    if (!hide(match[0])) continue;
    out += text.slice(end, match.index) + blank(match[0]);
    end = match.index + match[0].length;
  }
  return out + text.slice(end);
}
const prose = (text) => mask(text, () => true);
const uncommented = (text) => mask(text, (match) => match.startsWith('<!--'));

function slug(heading, mkdocs) {
  const text = heading
    .replace(/!?\[([^\]]*)\](\([^)]*\)|\[[^\]]*\])/g, '$1')
    .replace(CODE_SPAN, (_, ticks, code) => code.replace(/</g, '\u0001'))
    .split(/<\/?[a-zA-Z][^<>]*>/)
    .join('')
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
  const text = withoutCodeBlocks(read(path));
  const anchors = new Set();
  for (const [, double, single] of prose(text).matchAll(/<[a-z]+\b[^<>]*?\s(?:id|name)=(?:"([^"]+)"|'([^']+)')/g)) {
    anchors.add(double ?? single);
  }
  for (const [, heading] of uncommented(text).matchAll(/^ {0,3}#{1,6}[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$/gm)) {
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
  // GitHub numbers the lines of a file; the published site does not.
  const lineLink = LINE_ANCHOR.test(anchor) && (own || beforeHash.includes('plain=1') || ![from, target].every((path) => path.startsWith(MKDOCS_DIR)));
  if (lineLink) return '';
  if (anchor && target.endsWith('.md') && !anchorsOf(target).has(anchor)) return `no such heading in ${target}`;
  return '';
}

function linksIn(text) {
  const found = [];
  for (const pattern of LINK_PATTERNS) {
    for (const match of text.matchAll(pattern)) {
      found.push({ at: match.index + match[0].lastIndexOf(match[1]), link: match[1].replace(/^<|>$/g, '') });
    }
  }
  for (const tag of text.matchAll(HTML_TAG)) {
    for (const attribute of tag[0].matchAll(HTML_ATTRIBUTE)) {
      const [, name, double, single] = attribute;
      const value = double ?? single;
      const list = name === 'srcset' && !value.startsWith('data:');
      const links = list ? value.split(',').map((candidate) => candidate.trim().split(/\s+/)[0]) : [value];
      for (const link of links.filter(Boolean)) found.push({ at: tag.index + attribute.index + attribute[0].indexOf(name), link });
    }
  }
  // The inline pattern stops at the image of `[![i](a)](b)`; its `](b)` matches on its own.
  return found.sort((a, b) => a.at - b.at);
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
  const text = prose(withoutCodeBlocks(read(doc)));
  for (const { at, link } of linksIn(text)) {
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
