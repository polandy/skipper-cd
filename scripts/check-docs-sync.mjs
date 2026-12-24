// Fails when the code and its documents do not name the same surfaces (docs/dev/local-ci.md).
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { basename, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = process.argv[2] ?? fileURLToPath(new URL('..', import.meta.url));
const AGENT_DOC = 'CLAUDE.md';
const ARCHITECTURE = 'docs/dev/architecture.md';
const API_SPEC = 'docs/dev/http-api-spec.md';
const METRICS_DOC = 'docs/user/metrics.md';
const MCP_DOC = 'docs/user/mcp.md';
// Assets and pages of the UI are no API surface.
const API_ROUTE = /^\/(?:api\/|webhook|healthz|metrics)/;
const HISTOGRAM_SUFFIX = /_(?:bucket|sum|count)$/;

const read = (path) => readFileSync(join(ROOT, path), 'utf8');
const list = (dir) =>
  existsSync(join(ROOT, dir))
    ? readdirSync(join(ROOT, dir), { recursive: true, withFileTypes: true })
        .filter((e) => e.isFile())
        .map((e) => join(e.parentPath, e.name).slice(join(ROOT, '/').length))
        .filter((path) => !/(^|\/)(vendor|node_modules)\//.test(path))
    : [];

const sources = [...list('cmd'), ...list('internal')];
const goSources = sources.filter((p) => p.endsWith('.go') && !p.endsWith('_test.go'));
const userDocs = list('docs/user').filter((p) => p.endsWith('.md'));
const userText = userDocs.map(read).join('\n');

const found = (dir, pattern) => [
  ...new Set(goSources.filter((p) => p.startsWith(dir)).flatMap((p) => [...read(p).matchAll(pattern)].map((m) => m[1]))),
];
const escape = (text) => text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

const problems = [];
const counts = [];
function surface(name, items) {
  counts.push(`${items.length} ${name}`);
  if (items.length === 0) problems.push(`found no ${name} in the code; fix its pattern in scripts/check-docs-sync.mjs`);
  return items;
}

// A key counts as described in a code span or as a yaml key, not as a word of the text.
const describesKey = (key) =>
  new RegExp(`\`(?:[\\w.\\[\\]<>*-]*\\.)?${key}(?:\\[\\])?(?::[^\`\\n]*)?\`|^\\s*(?:#\\s*)?(?:- )?${key}:|[{,]\\s*${key}:`, 'm').test(userText);
for (const key of surface('config keys', found('internal/config/', /yaml:"([a-z0-9_]+)/g))) {
  if (!describesKey(key)) problems.push(`config key "${key}" (internal/config) is in no docs/user page; describe it in docs/user/configuration.md`);
}

// Names the code has against names one document has, in both directions.
function bothWays({ items, doc, missing, stale, ignore = () => false }) {
  const documented = new Set((existsSync(join(ROOT, doc)) ? read(doc) : '').match(/\bskipper_[a-z0-9_]+/g));
  for (const item of items) if (!documented.has(item)) problems.push(missing(item));
  for (const name of documented) {
    if (!name.endsWith('_') && !items.includes(name) && !ignore(name)) problems.push(stale(name));
  }
}
const metrics = surface('metrics', found('internal/metrics/', /Name:\s*"(skipper_\w+)"/g));
bothWays({
  items: metrics,
  doc: METRICS_DOC,
  missing: (m) => `metric ${m} is not in ${METRICS_DOC}`,
  stale: (m) => `${METRICS_DOC} names ${m}, which the code does not register`,
  ignore: (m) => metrics.includes(m.replace(HISTOGRAM_SUFFIX, '')),
});

const statuses = surface('event statuses', found('internal/events/', /\bStatus\w+\s+Status\s*=\s*"(\w+)"/g));
for (const status of statuses) {
  if (!userText.includes(`\`${status}\``)) problems.push(`event status "${status}" (internal/events) is in no docs/user page as \`${status}\``);
}

const routes = surface(
  'routes',
  found('cmd/skipper/', /\.Handle(?:Func)?\(\s*"(?:[A-Z]+ )?(\/[^"]*)"\s*,/g).filter((r) => API_ROUTE.test(r)),
);
// `{stack}` in the code may read `{stack}`, `<stack>` or an example value in a document.
const routePattern = (route, param) => route.split(/\{[^}]*\}/).map(escape).join(param);
const apiDocs = [API_SPEC, ...userDocs].filter((p) => existsSync(join(ROOT, p)));
for (const route of routes) {
  const named = new RegExp(`${routePattern(route, '(?:\\{\\w+\\}|<[\\w-]+>)')}(?![\\w/{<-])`);
  if (!apiDocs.some((doc) => named.test(read(doc)))) {
    problems.push(`route ${route} is in neither ${API_SPEC} nor a docs/user page`);
  }
}
const registered = routes.map((r) => new RegExp(`^${routePattern(r, '[^/]+')}$`));
for (const doc of apiDocs) {
  // A path behind a host or port belongs to some other server's example.
  for (const [path] of read(doc).matchAll(/(?<![\w.])\/api\/(?:[\w{}<>-]+\/)*[\w{}<>-]+(?![\w/{<-])/g)) {
    if (!registered.some((r) => r.test(path))) problems.push(`${doc} names ${path}, which cmd/skipper does not register`);
  }
}

bothWays({
  items: surface('MCP tools', found('internal/mcpserver/', /Name:\s*"(skipper_\w+)"/g)),
  doc: MCP_DOC,
  missing: (t) => `MCP tool ${t} is not in ${MCP_DOC}`,
  stale: (t) => `${MCP_DOC} names ${t}, which internal/mcpserver does not offer`,
  // The MCP docs also name the metrics a tool answers with.
  ignore: (t) => metrics.includes(t),
});

const packages = [...new Set(goSources.map((p) => p.split('/').slice(0, 2).join('/')))].sort();
counts.push(`${packages.length} packages`);
const packageSection = (doc) => read(doc).split(/^## Packages[ \t]*$/m)[1]?.split(/^## /m)[0] ?? '';
for (const doc of [AGENT_DOC, ARCHITECTURE]) {
  const listed = [...packageSection(doc).matchAll(/^- `((?:cmd|internal)\/[\w-]+)`/gm)].map((m) => m[1]);
  if (listed.length === 0) problems.push(`found no package lines under "## Packages" in ${doc}`);
  for (const p of packages) if (!listed.includes(p)) problems.push(`package ${p} has no line under "## Packages" in ${doc}`);
  for (const p of listed) if (!packages.includes(p)) problems.push(`${doc} lists package ${p}, which has no Go source`);
}

const fileNames = new Set(sources.map((p) => basename(p)));
for (const [name] of packageSection(ARCHITECTURE).matchAll(/(?<![\w*.-])[\w-]+(?:\.[\w-]+)*\.(?:go|js|ts)\b/g)) {
  if (!fileNames.has(name)) problems.push(`${ARCHITECTURE} names ${name} under "## Packages", which no directory of cmd/ or internal/ holds`);
}

if (problems.length) {
  console.log('ERROR: docs out of sync with the code:');
  for (const p of new Set(problems)) console.log(`  ${p}`);
  process.exit(1);
}
console.log(`OK: docs in sync: ${counts.join(', ')}.`);
