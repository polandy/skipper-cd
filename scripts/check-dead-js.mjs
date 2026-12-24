// Fails on a function or top-level binding of the UI that only tests, or nothing, still name.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

const UI_DIR = 'internal/ui/static';
const ALLOW_FILE = 'scripts/dead-js.allow';
const SOURCE = /^(app-.*|sw)\.js$/;
const DECLARATION = /^(?:[ \t]*(?:async )?function\*? |(?:const|let|var|class) )([A-Za-z_$][\w$]*)/gm;
// After these a `/` starts a regex literal; after any other word it divides.
const BEFORE_REGEX = new Set(['return', 'typeof', 'case', 'in', 'of', 'delete', 'void', 'throw', 'new', 'else', 'do', 'yield', 'await']);
const TOKEN = /\/\/[^\n]*|\/\*[\s\S]*?\*\/|'(?:\\[\s\S]|[^'\\\n])*'|"(?:\\[\s\S]|[^"\\\n])*"|([A-Za-z_$][\w$]*)|(\d[\w.]*)|(\S)|\s+/y;
const REGEX = /\/(?:\\.|\[(?:\\.|[^\]\\\n])*\]|[^/\\[\n])+\/[a-z]*/y;
const TEMPLATE_PART = /(?:\\[\s\S]|\$(?!\{)|[^`\\$])*(`|\$\{)?/y;

// identifiers lists the names the code refers to: comments, strings and regex literals name nothing.
export function identifiers(code) {
  const names = [];
  const braces = []; // true where the closing brace resumes a template literal
  let value = false; // whether a value just ended, so `/` divides
  let at = 0;
  const template = () => {
    TEMPLATE_PART.lastIndex = at;
    const end = TEMPLATE_PART.exec(code)[1];
    at = TEMPLATE_PART.lastIndex;
    if (end === '${') braces.push(true);
    value = end === '`';
  };
  while (at < code.length) {
    if (code[at] === '`') {
      at += 1;
      template();
      continue;
    }
    if (!value && code[at] === '/' && code[at + 1] !== '/' && code[at + 1] !== '*') {
      REGEX.lastIndex = at;
      if (REGEX.test(code)) {
        at = REGEX.lastIndex;
        value = true;
        continue;
      }
    }
    TOKEN.lastIndex = at;
    const [text, word, number, punct] = TOKEN.exec(code);
    at = TOKEN.lastIndex;
    if (word) {
      names.push(word);
      value = !BEFORE_REGEX.has(word);
    } else if (number || text[0] === "'" || text[0] === '"') {
      value = true;
    } else if (punct === '{') {
      braces.push(false);
      value = false;
    } else if (punct === '}') {
      if (braces.pop()) template();
      else value = false;
    } else if (punct) {
      value = punct === ')' || punct === ']';
    }
  }
  return names;
}

// The export block for the unit tests is not a use.
function withoutExports(code) {
  return code.replace(/^ *module\.exports = \{[\s\S]*?\};/gm, '');
}

// deadNames returns `file: name` for every declaration whose only mention is itself.
export function deadNames(files) {
  const uses = new Map();
  const declared = [];
  for (const [file, source] of Object.entries(files)) {
    const code = withoutExports(source);
    for (const name of identifiers(code)) uses.set(name, (uses.get(name) ?? 0) + 1);
    for (const match of code.matchAll(DECLARATION)) declared.push({ file, name: match[1] });
  }
  const declarations = new Map();
  for (const { name } of declared) declarations.set(name, (declarations.get(name) ?? 0) + 1);
  return declared.filter(({ name }) => uses.get(name) <= declarations.get(name)).map(({ file, name }) => `${file}: ${name}`);
}

export function readSources(dir) {
  const names = readdirSync(dir).filter((f) => SOURCE.test(f) && !f.includes('.test.'));
  if (names.length === 0) throw new Error(`no UI source under ${dir}`);
  return Object.fromEntries(names.sort().map((f) => [f, readFileSync(join(dir, f), 'utf8')]));
}

// parseAllow reads `file:name reason` lines.
export function parseAllow(text) {
  const lines = text.split('\n').map((line) => line.trim());
  return lines
    .filter((line) => line !== '' && !line.startsWith('#'))
    .map((line) => {
      const [key, ...reason] = line.split(' ');
      if (reason.join(' ').trim() === '') throw new Error(`${key} has no reason; write \`${key} <why it stays>\``);
      return key;
    });
}

// check returns one message per unlisted dead name and per listed name that is not dead.
export function check(dir, allowFile) {
  const allowed = new Set(parseAllow(readFileSync(allowFile, 'utf8')));
  const dead = deadNames(readSources(dir)).map((line) => line.replace(': ', ':'));
  const unlisted = dead.filter((key) => !allowed.has(key)).map((key) => `${dir}/${key} is used by no UI script; delete it`);
  const stale = [...allowed].filter((key) => !dead.includes(key)).map((key) => `${allowFile}: ${key} is not dead; remove its line`);
  return [...unlisted, ...stale];
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  const [dir = UI_DIR, allowFile = ALLOW_FILE] = process.argv.slice(2);
  const problems = check(dir, allowFile);
  for (const line of problems) console.error(line);
  process.exit(problems.length > 0 ? 1 : 0);
}
