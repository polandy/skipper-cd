// Every item under "## Decisions (self)" names a doc section the PR changes, or why none does (docs/dev/local-ci.md).
import { posix } from 'node:path';
import { CODE_SPAN, slug } from './md-slug.mjs';

const MKDOCS_DIR = 'docs/user/';
const SECTION = 'decisions (self)';
const HEADING = /^ {0,3}(#{1,6})[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$/;
const FENCE = /^ *(`{3,}|~{3,})/;
const LIST_ITEM = /^( *)(?:[-*+]|\d+[.)])[ \t]+(.*)$/;
const NONE = /^none\.?$/i;
const NO_IMPACT = /no spec impact[*_]*:(?![*_\s]*<reason>)[*_]*\s*[^\s*_]/i;
const DOC_REF = /(?:https?:\/\/github\.com\/[^/\s]+\/[^/\s]+\/blob\/)?[\w./-]+\.md(?![a-zA-Z0-9-])(?:\?[^\s#)\]`]*)?(?:#[^\s)\]`,;>*"']+)?/g;
const BLOB_URL = /^https?:\/\/github\.com\/[^/]+\/[^/]+\/blob\//;
const TITLE_LENGTH = 60;

// The lines with every fenced code block emptied.
function unfenced(text) {
  let fence = null;
  return text.replace(/\r\n?/g, '\n').split('\n').map((line) => {
    const marker = FENCE.exec(line)?.[1];
    if (fence) {
      if (marker?.startsWith(fence)) fence = null;
      return '';
    }
    fence = marker ?? null;
    return marker ? '' : line;
  });
}

// The lines below each "Decisions (self)" heading, up to the next heading of its level or higher.
function sections(body) {
  const found = [];
  let level = 0;
  for (const line of unfenced(body)) {
    const heading = HEADING.exec(line);
    if (heading && heading[1].length <= (level || 6)) level = 0;
    if (heading && !level && heading[2].replace(/[*_`]/g, '').toLowerCase().startsWith(SECTION)) {
      level = heading[1].length;
      found.push([]);
    } else if (level) {
      found.at(-1).push(line);
    }
  }
  return found;
}

// Top-level list items with their nested and continuation lines; prose after a blank line belongs to none.
function itemsOf(lines) {
  const items = [];
  let indent;
  let open = false;
  let blank = false;
  for (const line of lines) {
    const item = LIST_ITEM.exec(line);
    if (item && item[1].length <= (indent ??= item[1].length)) {
      items.push({ title: item[2].trim(), text: item[2] });
      open = true;
    } else if (open && line.trim()) {
      open = !blank || /^\s/.test(line);
      if (open) items.at(-1).text += `\n${line}`;
    }
    blank = !line.trim();
  }
  return items;
}

// The text under the heading or on the id line an anchor names; null when there is none.
function sectionOf(doc, anchor, mkdocs) {
  if (doc === null) return null;
  const lines = doc.split('\n');
  const prose = unfenced(doc);
  const seen = new Set();
  let from = -1;
  let level = 0;
  for (const [i, line] of prose.entries()) {
    const heading = HEADING.exec(line);
    if (!heading) continue;
    if (from >= 0) {
      if (heading[1].length <= level) return lines.slice(from, i).join('\n').trim();
      continue;
    }
    const base = slug(heading[2], mkdocs);
    let unique = base;
    for (let n = 1; seen.has(unique); n++) unique = `${base}${mkdocs ? '_' : '-'}${n}`;
    seen.add(unique);
    if (unique === anchor) [from, level] = [i, heading[1].length];
  }
  if (from >= 0) return lines.slice(from).join('\n').trim();
  const id = prose.findIndex((line) => line.includes(`id="${anchor}"`) || line.includes(`name="${anchor}"`));
  return id < 0 ? null : lines[id].trim();
}

function refsIn(text, headRef) {
  const targets = text.replace(/\[[^\]]*\]\(/g, '(');
  return [...targets.matchAll(DOC_REF)].map(([match]) => {
    const ref = match.replace(/^_+/, '');
    let [path, anchor = ''] = ref.replace(/[._:]+$/, '').split('#');
    path = path.split('?')[0];
    if (BLOB_URL.test(path)) {
      const rest = path.replace(BLOB_URL, '');
      path = rest.startsWith(`${headRef}/`) ? rest.slice(headRef.length + 1) : rest.slice(rest.indexOf('/') + 1);
    }
    return { path: posix.normalize(path).replace(/^(\.\.\/|\/)+/, ''), anchor };
  });
}

// Why a reference does not show the decision in this PR; '' when it does.
function breachOf({ path, anchor }, files, readDoc) {
  if (!files.includes(path)) return `${path} is not changed by this PR`;
  if (!anchor) return '';
  const { before, after } = readDoc(path);
  const mkdocs = path.startsWith(MKDOCS_DIR);
  const now = sectionOf(after, anchor, mkdocs);
  if (now === null) return `${path} has no heading #${anchor}`;
  return now === sectionOf(before, anchor, mkdocs) ? `section #${anchor} of ${path} is unchanged` : '';
}

function itemProblem({ title, text }, { files, headRef, readDoc }) {
  if (NONE.test(text.trim()) || NO_IMPACT.test(text.replace(CODE_SPAN, 'code'))) return [];
  const breaches = [];
  for (const ref of refsIn(text, headRef)) {
    const breach = breachOf(ref, files, readDoc);
    if (!breach) return [];
    breaches.push(breach);
  }
  const why = breaches.length ? `only points where nothing changed: ${breaches.join('; ')}` : 'names no document';
  const name = title.length > TITLE_LENGTH ? `${title.slice(0, TITLE_LENGTH)}…` : title;
  return [`decisions: "${name}" ${why}; write the decision into a doc in this PR and link that section, or write "no spec impact: <reason>"`];
}

/** Returns one message per decision item without a changed document; readDoc(path) gives {before, after}. */
export function checkDecisions({ files, body, headRef, readDoc }) {
  return sections(body).flatMap((lines) => {
    const items = itemsOf(lines);
    if (items.length) return items.flatMap((item) => itemProblem(item, { files, headRef, readDoc }));
    if (NONE.test(lines.find((line) => line.trim())?.trim() ?? '')) return [];
    return ['decisions: the "Decisions (self)" section needs one list item per decision, or "None."'];
  });
}
