// Behaviour of scripts/check-docs-sync.mjs, run against a throwaway tree.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

const SCRIPT = fileURLToPath(new URL('check-docs-sync.mjs', import.meta.url));

const PACKAGES = `## Packages

- \`cmd/skipper\`: wiring (routes.go)
- \`internal/config\`: config
- \`internal/events\`: events
- \`internal/metrics\`: metrics
- \`internal/mcpserver\`: tools

## Next
`;

// A tree in which every surface is in sync.
const BASE = {
  'CLAUDE.md': PACKAGES,
  'docs/dev/architecture.md': PACKAGES,
  'docs/dev/http-api-spec.md': '`GET /api/v1/stacks/{stack}`\n',
  'docs/user/configuration.md': '`repo_url`\n\n```yaml\nstacks:\n  - name: a\n```\n',
  'docs/user/state.md': 'Status `rolled_back`; `POST /webhook`.\n',
  'docs/user/metrics.md': '`skipper_deploys_total`\n',
  'docs/user/mcp.md': '`skipper_health` via `mcp__skipper__skipper_health`\n',
  'cmd/skipper/routes.go': [
    'mux.HandleFunc("POST /webhook", h)',
    'mux.Handle("GET /api/v1/stacks/{stack}", h)',
    'mux.Handle("GET /app.css", h)',
    'mux.Handle("GET /"+name+".js", h)',
  ].join('\n'),
  'internal/config/config.go': 'RepoURL string `yaml:"repo_url"`\nStacks []S `yaml:"stacks,omitempty"`\nName string `yaml:"name"`\nX int `yaml:"-"`\n',
  'internal/config/config_test.go': 'T string `yaml:"only_in_a_test"`\n',
  'internal/events/events.go': 'StatusRolledBack Status = "rolled_back"\n',
  'internal/metrics/metrics.go': 'Name: "skipper_deploys_total",\n',
  'internal/mcpserver/health.go': 'Name: "skipper_health",\n',
};

// `changes` overrides files of the base tree; null removes one.
function check(t, changes = {}) {
  const root = mkdtempSync(join(tmpdir(), 'docs-sync-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  for (const [path, body] of Object.entries({ ...BASE, ...changes })) {
    if (body === null) continue;
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), body);
  }
  const run = spawnSync(process.execPath, [SCRIPT, root], { encoding: 'utf8' });
  const out = run.stdout.trimEnd().split('\n');
  return { status: run.status, out, breaches: out.filter((l) => l.startsWith('  ')).map((l) => l.trim()) };
}

function assertBreaches(run, want) {
  assert.deepEqual(run.breaches, want);
  assert.equal(run.status, 1);
}

const append = (path, text) => ({ [path]: `${BASE[path]}\n${text}` });

test('passes on a tree in sync and counts what it compared', (t) => {
  const run = check(t);
  assert.deepEqual(run.out, ['OK: docs in sync: 3 config keys, 1 metrics, 1 event statuses, 2 routes, 1 MCP tools, 5 packages.']);
  assert.equal(run.status, 0);
});

test('fails on a config key no user page describes', (t) => {
  const run = check(t, append('internal/config/config.go', 'N int `yaml:"new_key"`'));
  assertBreaches(run, ['config key "new_key" (internal/config) is in no docs/user page; describe it in docs/user/configuration.md']);
});

test('does not take a key named only in running text as described', (t) => {
  const run = check(t, { ...append('internal/config/config.go', 'E bool `yaml:"enabled"`'), ...append('docs/user/state.md', 'It is enabled.') });
  assertBreaches(run, ['config key "enabled" (internal/config) is in no docs/user page; describe it in docs/user/configuration.md']);
});

for (const [form, text] of Object.entries({
  'a dotted code span': 'Set `health_watch.enabled`.',
  'a code span with a value': 'Set `enabled: true`.',
  'a yaml line': '```yaml\n  enabled: true\n```',
  'a commented yaml line': '```yaml\n  # enabled: true\n```',
  'a yaml flow mapping': '```yaml\nx: { enabled: true }\n```',
})) {
  test(`takes a key shown as ${form} as described`, (t) => {
    const run = check(t, { ...append('internal/config/config.go', 'E bool `yaml:"enabled"`'), ...append('docs/user/state.md', text) });
    assert.deepEqual(run.breaches, []);
    assert.equal(run.status, 0);
  });
}

test('fails on a metric metrics.md does not list, also when a longer name does', (t) => {
  const run = check(t, append('internal/metrics/metrics.go', 'Name: "skipper_deploys",'));
  assertBreaches(run, ['metric skipper_deploys is not in docs/user/metrics.md']);
});

test('fails on a metric metrics.md still lists after its removal', (t) => {
  const run = check(t, append('docs/user/metrics.md', '`skipper_gone_total`'));
  assertBreaches(run, ['docs/user/metrics.md names skipper_gone_total, which the code does not register']);
});

test('takes histogram series and name prefixes in metrics.md as known', (t) => {
  const run = check(t, append('docs/user/metrics.md', '`skipper_deploys_total_bucket` and all `skipper_*` or `skipper_deploys_*`'));
  assert.deepEqual(run.breaches, []);
});

test('fails on an event status no user page names', (t) => {
  const run = check(t, append('internal/events/events.go', 'StatusParked Status = "parked"'));
  assertBreaches(run, ['event status "parked" (internal/events) is in no docs/user page as `parked`']);
});

test('fails on a route no document names, also when a longer route is named', (t) => {
  const run = check(t, append('cmd/skipper/routes.go', 'mux.Handle("GET /api/v1/stacks", h)'));
  assertBreaches(run, ['route /api/v1/stacks is in neither docs/dev/http-api-spec.md nor a docs/user page']);
});

test('fails on a documented /api route that is not registered', (t) => {
  const run = check(t, append('docs/dev/http-api-spec.md', '`GET /api/v1/gone/<id>`'));
  assertBreaches(run, ['docs/dev/http-api-spec.md names /api/v1/gone/<id>, which cmd/skipper does not register']);
});

test('ignores API path prefixes and the paths of other servers', (t) => {
  const run = check(t, append('docs/user/state.md', 'Under `/api/v1/`; `curl http://localhost:8000/api/health`; `/api/v1/stacks/web`.'));
  assert.deepEqual(run.breaches, []);
});

test('fails on an MCP tool mcp.md does not list', (t) => {
  const run = check(t, append('internal/mcpserver/health.go', 'Name: "skipper_new",'));
  assertBreaches(run, ['MCP tool skipper_new is not in docs/user/mcp.md']);
});

test('fails on an MCP tool mcp.md still lists after its removal', (t) => {
  const run = check(t, append('docs/user/mcp.md', '`skipper_gone`'));
  assertBreaches(run, ['docs/user/mcp.md names skipper_gone, which internal/mcpserver does not offer']);
});

test('takes a metric named in mcp.md as known', (t) => {
  const run = check(t, append('docs/user/mcp.md', '`skipper_deploys_total`'));
  assert.deepEqual(run.breaches, []);
});

test('fails on a package missing from both package lists', (t) => {
  const run = check(t, { 'internal/new/new.go': 'package new\n' });
  assertBreaches(run, [
    'package internal/new has no line under "## Packages" in CLAUDE.md',
    'package internal/new has no line under "## Packages" in docs/dev/architecture.md',
  ]);
});

test('fails on a line for a package that is gone', (t) => {
  const run = check(t, { 'CLAUDE.md': PACKAGES.replace('\n## Next', '- `internal/gone`: old\n\n## Next') });
  assertBreaches(run, ['CLAUDE.md lists package internal/gone, which has no Go source']);
});

test('fails on a file the architecture file map names that is gone', (t) => {
  const run = check(t, { 'docs/dev/architecture.md': PACKAGES.replace('(routes.go)', '(routes.go, gone.go, app-*.js)') });
  assertBreaches(run, ['docs/dev/architecture.md names gone.go under "## Packages", which no directory of cmd/ or internal/ holds']);
});

// A pattern that stops matching must not turn the check silently green.
for (const [surface, path] of Object.entries({
  'config keys': 'internal/config/config.go',
  metrics: 'internal/metrics/metrics.go',
  'event statuses': 'internal/events/events.go',
  routes: 'cmd/skipper/routes.go',
  'MCP tools': 'internal/mcpserver/health.go',
})) {
  test(`fails when it finds no ${surface} at all`, (t) => {
    const run = check(t, { [path]: 'package x\n' });
    assert.ok(run.breaches.includes(`found no ${surface} in the code; fix its pattern in scripts/check-docs-sync.mjs`), run.out.join('\n'));
    assert.equal(run.status, 1);
  });
}

test('fails on a package list without its heading', (t) => {
  const run = check(t, { 'CLAUDE.md': '# no list\n' });
  assert.equal(run.breaches[0], 'found no package lines under "## Packages" in CLAUDE.md');
  assert.equal(run.status, 1);
});
