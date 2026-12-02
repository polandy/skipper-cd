// Docs duty: a changed code path must come with a change to its mapped document (docs/dev/docs-duty.json).
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const MAP_FILE = fileURLToPath(new URL('../docs/dev/docs-duty.json', import.meta.url));
const TEST_RE = /(_test\.go|\.test\.[cm]?js)$/;
const EXCEPTION_RE = /^Docs-Unchanged:[ \t]*(\S.*)$/m;

export const loadRules = () => JSON.parse(readFileSync(MAP_FILE, 'utf8')).rules;

const matches = (file, entry) => (entry.endsWith('/') ? file.startsWith(entry) : file === entry);

/** Returns one message per mapped code path that changed without any of its documents; empty with an exception line. */
export function checkDocsDuty({ files, body, rules = loadRules() }) {
  if (EXCEPTION_RE.test(body ?? '')) return [];
  const problems = [];
  for (const rule of rules) {
    const code = files.filter((f) => !TEST_RE.test(f) && rule.code.some((c) => matches(f, c)) && !(rule.except ?? []).some((e) => matches(f, e)));
    if (code.length === 0) continue;
    if (files.some((f) => rule.docs.some((d) => matches(f, d)))) continue;
    problems.push(`docs: ${code[0]}${code.length > 1 ? ` (+${code.length - 1})` : ''} changed without ${rule.docs.join(' or ')}; update it, or add a "Docs-Unchanged: <reason>" line to the PR body`);
  }
  return problems;
}
