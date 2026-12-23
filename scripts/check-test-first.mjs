// Fails a feat or fix branch whose tests are not committed before its source (docs/dev/local-ci.md).
// Usage: node scripts/check-test-first.mjs [base] [head]; PR_TITLE adds the pull request's type.
import { execFileSync } from 'node:child_process';
import { posix } from 'node:path';

const COMMIT_MARK = '\x1e';
const BODY_MARK = '\x1f';
const RULED_TYPE = /^(feat|fix)(\([^)]*\))?!?:/;
const WAIVER = /^Test-First-Waived:[ \t]*(\S.*)$/m;
const TEST_DIRS = new Set(['testdata', 'tests', 'test', '__tests__', 'e2e', 'fixtures']);
const OTHER_DIRS = new Set(['docs', 'vendor']);
const HELPER_NAME = /(test|testutil)$/;
const EXIT_BROKEN = 1;
const EXIT_UNREADABLE = 2;

// Unquoted paths: git would wrap a non-ASCII name in quotes and escapes.
const git = (...args) => execFileSync('git', ['-c', 'core.quotePath=false', ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] });

// The path classes follow fanind's review fact.
function kindOf(path) {
  const base = posix.basename(path);
  for (const dir of path.split('/').slice(0, -1)) {
    if (TEST_DIRS.has(dir)) return 'test';
    if (OTHER_DIRS.has(dir)) return 'other';
  }
  const stem = base.slice(0, base.length - posix.extname(base).length);
  if (/_test\.go$|\.test\.|\.spec\.|^test[_-]|\.bats$/.test(base) || /[_-]test$/.test(stem)) return 'test';
  if (/\.(md|txt|lock|sum)$/.test(base) || base === 'LICENSE') return 'other';
  return 'source';
}

/** The first-parent commits of base..head, oldest first; a merge lists no files. */
function commitsOf(base, head) {
  const format = `--format=${COMMIT_MARK}%H%n%B${BODY_MARK}`;
  const out = git('log', '--reverse', '--first-parent', '--diff-merges=off', '--name-only', format, `${base}..${head}`);
  return out.split(COMMIT_MARK).slice(1).map((chunk) => {
    const [header, files] = chunk.split(BODY_MARK);
    const [sha, subject, ...body] = header.split('\n');
    return { sha, subject, body: body.join('\n'), files: files.split('\n').filter(Boolean) };
  });
}

function importPathOf(rev, dir) {
  for (let root = dir; ; root = posix.dirname(root)) {
    try {
      const mod = git('show', `${rev}:${posix.join(root, 'go.mod')}`).match(/^module\s+(\S+)/m);
      if (mod) return posix.join(mod[1], posix.relative(root, dir));
    } catch {
      // No go.mod here; look further up.
    }
    if (root === '.') return null;
  }
}

function filesImporting(rev, importPath) {
  try {
    const out = git('grep', '-l', '-F', `"${importPath}"`, rev, '--', '*.go', ':!vendor');
    return out.split('\n').filter(Boolean).map((line) => line.slice(rev.length + 1));
  } catch (err) {
    if (err.status === 1) return []; // git grep: no match
    throw err;
  }
}

/** A Go package named like a test helper that only tests import. */
function isTestHelper(path, commit, head) {
  const dir = posix.dirname(path);
  if (!path.endsWith('.go') || !HELPER_NAME.test(posix.basename(dir))) return false;
  const importPath = importPathOf(commit, dir);
  if (!importPath) return false;
  const importers = [...filesImporting(commit, importPath), ...filesImporting(head, importPath)];
  return importers.every((f) => f.endsWith('_test.go')) && importers.some((f) => posix.dirname(f) !== dir);
}

function orderOf(commits, kind) {
  const first = (wanted) => commits.findIndex((c) => c.files.some((f) => kind(f, c) === wanted));
  const test = first('test');
  const source = first('source');
  const at = (i) => commits[i].sha.slice(0, 12);
  if (source < 0) return { reason: 'not applicable (no commit changes source files)' };
  if (test < 0) return broken(`source first changes in ${at(source)} and no commit changes test files`);
  if (test < source) {
    return { reason: `test first (tests first change in ${at(test)}, source in ${at(source)})` };
  }
  if (test === source) {
    return broken(`tests and source first change together in ${at(source)}; the failing test is no commit of its own`);
  }
  return broken(`source first changes in ${at(source)}, tests only later in ${at(test)}`);
}

const broken = (why) => ({ broken: true, reason: `broken (${why})` });

function verdict(base, head, title) {
  const commits = commitsOf(base, head);
  if (commits.length === 0) return { reason: `not applicable (no commit above ${base})` };
  if (![title, ...commits.map((c) => c.subject)].some((s) => RULED_TYPE.test(s))) {
    return { reason: 'not applicable (no feat or fix commit or PR title)' };
  }
  const waiver = commits.map((c) => c.body.match(WAIVER)).find(Boolean);
  if (waiver) return { reason: `waived (${waiver[1].trim()})` };
  const byPath = orderOf(commits, kindOf);
  if (!byPath.broken) return byPath;
  return orderOf(commits, (file, commit) => {
    const kind = kindOf(file);
    return kind === 'source' && isTestHelper(file, commit.sha, head) ? 'test' : kind;
  });
}

const [base = 'origin/main', head = 'HEAD'] = process.argv.slice(2);
try {
  const result = verdict(base, head, process.env.PR_TITLE ?? '');
  console.log(`test-first order: ${result.reason}`);
  if (result.broken) {
    console.log(`Commit the failing test on its own, before the source: reorder the branch with an interactive rebase
and push it with git push --force-with-lease. Only an owner waiver skips this: add the line
"Test-First-Waived: <reason>" to a commit message.`);
    process.exitCode = EXIT_BROKEN;
  }
} catch (err) {
  console.error(`check-test-first: cannot list the commits ${base}..${head}; run git fetch origin\n${err.stderr ?? err}`);
  process.exitCode = EXIT_UNREADABLE;
}
