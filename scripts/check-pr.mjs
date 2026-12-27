// Checks a PR's title and body against the repo's conventions (CLAUDE.md); run in CI and via `make check-pr`.
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { checkDecisions } from './decision-items.mjs';
import { checkDocsDuty } from './docs-duty.mjs';

const TYPES = ['feat', 'fix', 'docs', 'chore', 'refactor', 'test', 'ci'];
const TITLE_RE = new RegExp(`^(${TYPES.join('|')})(\\([a-z0-9][a-z0-9._/-]*\\))?(!)?: \\S`);
const MIN_BODY = 20;
const IMAGE_RE = /!\[[^\]]*\]\([^)]+\)|<img\s[^>]*src=/i;
// Shipped UI sources whose change is visible; tests, docs and lockfiles are not.
const UI_SOURCE_RE = /^internal\/ui\/static\/[^/]+\.(css|html|js)$/;
const UI_TEST_RE = /\.test\.[cm]?js$/;
// Bare "flake" is the Nix flake and a UI theme here.
const FLAKY_RE = /\bflak(y|ed|ing|iness)\b|\bintermittent(ly)?\b/i;
// "Root cause: …", "**Root cause:** …" or a "## Root cause" heading; prose that only says the words does not count.
const ROOT_CAUSE_RE = /^(?:#{1,6}\s+(?:\*\*)?root cause(?:\*\*)?(?=:|\s*$)|(?:\*\*)?root cause(?=:|\*\*:))(?::\*\*|\*\*:|:)?(.*)$/i;
// A heading, bold line, label or trailer, issue reference or rule: not the text of an empty "Root cause:".
const NEXT_SECTION_RE = /^(#{1,6}\s|\*\*[^*]+(:\*\*|\*\*:|\*\*$)|([A-Z][\w-]*|BREAKING CHANGE|Test plan):(\s|$)|(close[sd]?|fix(es|ed)?|resolve[sd]?|refs) #\d|([-*_]\s*){3,}$)/i;
const INDENT_RE = /^( {4}| {0,3}\t)/;
const LIST_INDENT_RE = /^( {8}|\t{2})/;
const LIST_ITEM_RE = /^\s*([-*+]|\d+[.)])\s/;

const RELEASE_TEXT = 'internal/whatsnew/whatsnew.md';
const NO_NEWS_RE = /^Whats-New:[ \t]*none[ \t]*\([ \t]*[^ \t)\n][^\n]*\)[ \t]*$/m;

const isBot = (author) => /\[bot\]$|^app\//.test(author ?? '');
// An unterminated comment swallows the rest; repeats until stable so a comment split by another one cannot survive.
function stripComments(s) {
  let cur = s ?? '';
  for (;;) {
    const next = stripOnce(cur);
    if (next === cur) return cur;
    cur = next;
  }
}
function stripOnce(text) {
  let out = '';
  let i = 0;
  for (;;) {
    const open = text.indexOf('<!--', i);
    if (open < 0) return out + text.slice(i);
    out += text.slice(i, open);
    const close = text.indexOf('-->', open + 4);
    if (close < 0) return out;
    i = close + 3;
  }
}
const touchesUI = (files) => files.some((f) => UI_SOURCE_RE.test(f) && !UI_TEST_RE.test(f));

// Indented code starts after a blank line or heading; inside a list it needs one level more.
function withoutIndentedCode(text) {
  let open = true;
  let inList = false;
  return text.split('\n').filter((line) => {
    if (!line.trim()) {
      open = true;
      return true;
    }
    const indented = INDENT_RE.test(line);
    if (open && (inList ? LIST_INDENT_RE : INDENT_RE).test(line) && !LIST_ITEM_RE.test(line)) return false;
    if (LIST_ITEM_RE.test(line)) inList = true;
    else if (open && !indented) inList = false;
    open = /^#{1,6}\s/.test(line);
    return true;
  }).join('\n');
}

// Code quotes text; it neither claims a flaky test nor states a cause.
const withoutCode = (text) =>
  withoutIndentedCode(text.replace(/^[ \t]*(```|~~~)[\s\S]*?(^[ \t]*\1|(?![\s\S]))/gm, '')).replace(/`[^`\n]*`/g, 'code');

function statesRootCause(prose) {
  const lines = prose.split('\n').map((l) => l.trim()).filter(Boolean);
  return lines.some((line, i) => {
    const m = ROOT_CAUSE_RE.exec(line);
    if (!m) return false;
    if (m[1]?.trim()) return true;
    const next = lines[i + 1];
    return Boolean(next) && !NEXT_SECTION_RE.test(next);
  });
}

/** Returns one message per violated rule; empty when the PR is fine. */
export function checkPR({ title, body, files = [], author, headRef, readDoc }) {
  if (isBot(author)) return [];
  const problems = [];
  const m = TITLE_RE.exec(title ?? '');
  if (!m) {
    problems.push(`title: "${title}" is not a Conventional Commit; use "<type>(<scope>): <description>" with type one of ${TYPES.join(', ')}`);
  }
  const text = stripComments(body);
  if (text.trim().length < MIN_BODY) {
    problems.push(`body: write what the PR does and how it was verified (at least ${MIN_BODY} characters outside HTML comments)`);
  }
  if (m?.[3] && !/^BREAKING CHANGE: \S/m.test(text)) {
    problems.push('trailer: a "!" title needs a "BREAKING CHANGE: <what breaks>" line in the body');
  }
  const prose = withoutCode(text);
  const fixes = m?.[1] === 'fix' || FLAKY_RE.test(`${withoutCode(title ?? '')}\n${prose}`);
  if (fixes && !statesRootCause(prose)) {
    problems.push('root cause: a "fix" PR, or one about a flaky test, needs a "Root cause: <why it failed>" line or a "## Root cause" section in the body');
  }
  if (touchesUI(files) && !IMAGE_RE.test(text)) {
    problems.push('screenshots: a UI source changed; show the rendered change as an image in the PR body (CLAUDE.md "UI changes")');
  }
  if (m?.[1] === 'feat' && !files.includes(RELEASE_TEXT) && !NO_NEWS_RE.test(prose)) {
    problems.push(`whats-new: a "feat" PR changes ${RELEASE_TEXT} (skill /whatsnew) or carries a "Whats-New: none (<reason>)" line in the body`);
  }
  problems.push(...checkDocsDuty({ files, body: text }));
  problems.push(...checkDecisions({ files, body: text, headRef, readDoc }));
  return problems;
}

// `gh pr view --json files` stops at 100 files; the API listing is paginated.
function changedFiles(number) {
  const jq = '.[] | [.filename, .previous_filename // empty] | @tsv';
  const out = execFileSync('gh', ['api', '--paginate', `repos/{owner}/{repo}/pulls/${number}/files`, '--jq', jq], { encoding: 'utf8' });
  const rows = out.split('\n').filter(Boolean).map((row) => row.split('\t'));
  return { files: rows.map(([file]) => file), renames: new Map(rows.filter(([, old]) => old)) };
}

// A document as it was at the merge base and as the head has it; null where it does not exist.
function documentReader({ baseRefOid, headRefOid }, renames) {
  const gh = (args) => execFileSync('gh', ['api', ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'], maxBuffer: 1 << 26 });
  const at = (path, ref) => {
    try {
      return gh(['-H', 'Accept: application/vnd.github.raw+json', `repos/{owner}/{repo}/contents/${path}?ref=${ref}`]);
    } catch (e) {
      if (/HTTP 404/.test(String(e.stderr))) return null;
      throw e;
    }
  };
  let fork;
  return (path) => {
    fork ??= gh([`repos/{owner}/{repo}/compare/${baseRefOid}...${headRefOid}`, '--jq', '.merge_base_commit.sha']).trim();
    return { before: at(renames.get(path) ?? path, fork), after: at(path, headRefOid) };
  };
}

function main() {
  const args = ['pr', 'view', ...process.argv.slice(2), '--json', 'number,title,body,author,headRefName,headRefOid,baseRefOid'];
  let pr;
  try {
    pr = JSON.parse(execFileSync('gh', args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }));
  } catch (e) {
    if (!process.env.CI && /no pull requests found/i.test(String(e.stderr))) {
      console.log('OK: no PR for this branch yet; nothing to check.');
      return;
    }
    console.error(`ERROR: could not read the PR: ${e.stderr || e.message}`);
    process.exit(1);
  }
  const { files, renames } = changedFiles(pr.number);
  const problems = checkPR({
    title: pr.title,
    body: pr.body,
    files,
    author: pr.author?.login,
    headRef: pr.headRefName,
    readDoc: documentReader(pr, renames),
  });
  if (problems.length) {
    console.error('ERROR: PR title/body check failed:');
    for (const p of problems) console.error(`  - ${p}`);
    process.exit(1);
  }
  console.log('OK: PR title and body follow the conventions.');
}

if (process.argv[1] === fileURLToPath(import.meta.url)) main();
