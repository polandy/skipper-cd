// Unit layer for app-helpers.js: `node --test` (`make ui-unit`). Not embedded or served.
const test = require('node:test');
const { describe } = test;
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const h = require('./app-helpers.js');

function hexHue(hex) {
  const r = parseInt(hex.slice(1, 3), 16) / 255;
  const g = parseInt(hex.slice(3, 5), 16) / 255;
  const b = parseInt(hex.slice(5, 7), 16) / 255;
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const d = max - min;
  if (d === 0) return -1;
  let hue;
  if (max === r) hue = ((g - b) / d) % 6;
  else if (max === g) hue = (b - r) / d + 2;
  else hue = (r - g) / d + 4;
  hue *= 60;
  return hue < 0 ? hue + 360 : hue;
}

function hueDist(a, b) {
  const d = Math.abs(a - b) % 360;
  return Math.min(d, 360 - d);
}

test('formatDuration', () => {
  assert.equal(h.formatDuration(0), '—');
  assert.equal(h.formatDuration(-5), '—');
  assert.equal(h.formatDuration(undefined), '—');
  assert.equal(h.formatDuration(1), '0s'); // sub-second rounds down
  assert.equal(h.formatDuration(5000), '5s');
  assert.equal(h.formatDuration(59000), '59s');
  assert.equal(h.formatDuration(60000), '1m 0s');
  assert.equal(h.formatDuration(90500), '1m 30s');
  assert.equal(h.formatDuration(3661000), '61m 1s'); // no hour rollover, by design
});

test('formatTime relative boundaries', () => {
  const now = Date.now();
  assert.equal(h.formatTime(now), 'just now');
  assert.equal(h.formatTime(now - 3000), 'just now'); // < 5s
  assert.equal(h.formatTime(now - 10000), '10s ago');
  assert.equal(h.formatTime(now - 5 * 60000), '5m ago');
  assert.equal(h.formatTime(now - 3 * 3600000), '3h ago');
  assert.equal(h.formatTime(now - 2 * 86400000), '2d ago');
});

test('fullTime is a non-empty locale string', () => {
  assert.equal(typeof h.fullTime(Date.now()), 'string');
  assert.ok(h.fullTime(Date.now()).length > 0);
});

test('classifyDiffLine', () => {
  assert.equal(h.classifyDiffLine('+++ b/file'), 'diff-meta');
  assert.equal(h.classifyDiffLine('--- a/file'), 'diff-meta');
  assert.equal(h.classifyDiffLine('diff --git a b'), 'diff-meta');
  assert.equal(h.classifyDiffLine('index abc..def'), 'diff-meta');
  assert.equal(h.classifyDiffLine('@@ -1,2 +1,2 @@'), 'diff-hunk');
  assert.equal(h.classifyDiffLine('+added'), 'diff-add');
  assert.equal(h.classifyDiffLine('-removed'), 'diff-del');
  assert.equal(h.classifyDiffLine(' context'), '');
  // The +++/--- meta check must win over +/- add/del.
  assert.equal(h.classifyDiffLine('+++ x'), 'diff-meta');
});

test('shortSHA', () => {
  assert.equal(h.shortSHA('0123456789abcdef'), '0123456');
  assert.equal(h.shortSHA('abc'), 'abc');
  assert.equal(h.shortSHA(''), '');
  assert.equal(h.shortSHA(null), '');
  assert.equal(h.shortSHA(undefined), '');
});

test('commitURL builds the forge commit page from the repo browse URL', () => {
  const base = 'https://forge.example.com/owner/repo';
  const sha = '0123456789abcdef';
  assert.equal(h.commitURL(base, sha), base + '/commit/' + sha);
  assert.equal(h.commitURL(base, h.shortSHA(sha)), base + '/commit/0123456');
  assert.equal(h.commitURL(base + '/', sha), base + '/commit/' + sha);
  assert.equal(
    h.commitURL('http://forge.example.com:3000/o/r', sha),
    'http://forge.example.com:3000/o/r/commit/' + sha,
  );
});

test('commitURL yields no link without a usable base or sha', () => {
  const sha = '0123456789abcdef';
  assert.equal(h.commitURL('', sha), '');
  assert.equal(h.commitURL(null, sha), '');
  assert.equal(h.commitURL(undefined, sha), '');
  assert.equal(h.commitURL('https://forge.example.com/owner/repo', ''), '');
  assert.equal(h.commitURL('https://forge.example.com/owner/repo', null), '');
  // A non-http(s) base must never reach an href.
  assert.equal(h.commitURL('javascript:alert(1)', sha), '');
  assert.equal(h.commitURL('file:///srv/git/repo', sha), '');
  assert.equal(h.commitURL('/srv/git/repo', sha), '');
});

test('parseImageRef splits tag and digest, dropping registry/repo', () => {
  assert.deepEqual(h.parseImageRef('ghcr.io/acme/api:1.5.0'), { tag: '1.5.0', digest: '' });
  assert.deepEqual(h.parseImageRef('app@sha256:ab34cd90ef56'), { tag: '', digest: 'ab34cd90ef56' });
  assert.deepEqual(h.parseImageRef('app:1.25@sha256:ab34cd90ef56'), {
    tag: '1.25',
    digest: 'ab34cd90ef56',
  });
  assert.deepEqual(h.parseImageRef('registry:5000/app'), { tag: '', digest: '' });
  assert.deepEqual(h.parseImageRef('registry:5000/app:2.0'), { tag: '2.0', digest: '' });
  assert.deepEqual(h.parseImageRef(''), { tag: '', digest: '' });
});

test('shortImageTag — shortest identifying token of one reference', () => {
  assert.equal(h.shortImageTag('ghcr.io/acme/api:1.5.0'), '1.5.0');
  assert.equal(h.shortImageTag('app@sha256:ab34cd90ef56'), 'ab34cd90');
  assert.equal(h.shortImageTag('busybox'), 'busybox');
  assert.equal(h.shortImageTag(''), '');
  assert.equal(h.shortImageTag(null), '');
});

test('imageDelta — shows the tokens that actually differ', () => {
  assert.deepEqual(h.imageDelta('nginx:1.25', 'nginx:1.26'), {
    from: '1.25',
    to: '1.26',
    tag: '',
  });
  assert.deepEqual(h.imageDelta('nginx:1.25@sha256:aaaa1111', 'nginx:1.26@sha256:bbbb2222'), {
    from: '1.25',
    to: '1.26',
    tag: '',
  });
  // Shared tag kept as context so it doesn't read "1.25 → 1.25".
  assert.deepEqual(h.imageDelta('nginx:1.25@sha256:aaaa1111ff', 'nginx:1.25@sha256:bbbb2222ff'), {
    from: 'aaaa1111',
    to: 'bbbb2222',
    tag: '1.25',
  });
  // Moved floating tag: same tag, bare short image id.
  assert.deepEqual(h.imageDelta('nextcloud:latest@a1b2c3d4e5f6', 'nextcloud:latest@9f8e7d6c5b4a'), {
    from: 'a1b2c3d4',
    to: '9f8e7d6c',
    tag: 'latest',
  });
  assert.deepEqual(h.imageDelta('nginx@sha256:aaaa1111ff', 'nginx@sha256:bbbb2222ff'), {
    from: 'aaaa1111',
    to: 'bbbb2222',
    tag: '',
  });
});

test('imageRepoName — bare repository name, registry and tag dropped', () => {
  assert.equal(h.imageRepoName('ghcr.io/immich-app/immich-server:v1.119.0'), 'immich-server');
  assert.equal(h.imageRepoName('nextcloud:30.0.2'), 'nextcloud');
  assert.equal(h.imageRepoName('localhost:5000/app:1.0'), 'app');
  assert.equal(h.imageRepoName('paperless-ngx@sha256:aaaa1111'), 'paperless-ngx');
  assert.equal(h.imageRepoName(''), '');
});

test('rosterVersion — leads with the service the stack is named after', () => {
  assert.deepEqual(
    h.rosterVersion('nextcloud', [
      { name: 'app', image: 'nextcloud:30.0.2' },
      { name: 'db', image: 'postgres:16' },
      { name: 'redis', image: 'redis:7.2' },
    ]),
    { service: 'app', image: 'nextcloud:30.0.2', more: 2 },
  );
  // The shorter name wins, not alphabetical `compose ps` order.
  assert.deepEqual(
    h.rosterVersion('immich', [
      { name: 'database', image: 'ghcr.io/tensorchord/pgvecto-rs:pg16-v0.3.0' },
      {
        name: 'immich-machine-learning',
        image: 'ghcr.io/immich-app/immich-machine-learning:v1.119.0',
      },
      { name: 'immich-server', image: 'ghcr.io/immich-app/immich-server:v1.119.0' },
      { name: 'redis', image: 'redis:7.2' },
    ]),
    { service: 'immich-server', image: 'ghcr.io/immich-app/immich-server:v1.119.0', more: 3 },
  );
  assert.deepEqual(
    h.rosterVersion('gitea', [
      { name: 'gitea-runner', image: 'gitea/act_runner:0.2.11' },
      { name: 'gitea', image: 'gitea/gitea:1.22.3' },
    ]),
    { service: 'gitea', image: 'gitea/gitea:1.22.3', more: 1 },
  );
  assert.deepEqual(h.rosterVersion('app', [{ name: 'app', image: 'app@sha256:ab34cd90ef' }]), {
    service: 'app',
    image: 'app@sha256:ab34cd90ef',
    more: 0,
  });
});

test('rosterVersion — a single service is the lead whatever it is called', () => {
  assert.deepEqual(
    h.rosterVersion('monitoring', [{ name: 'grafana', image: 'grafana/grafana:11.3.0' }]),
    {
      service: 'grafana',
      image: 'grafana/grafana:11.3.0',
      more: 0,
    },
  );
});

test('rosterVersion — no lead when the stack name identifies none of the services', () => {
  // Role-named stack: no single version can speak for it.
  assert.deepEqual(
    h.rosterVersion('monitoring', [
      { name: 'prometheus', image: 'prom/prometheus:v3.0.0' },
      { name: 'grafana', image: 'grafana/grafana:11.3.0' },
      { name: 'loki', image: 'grafana/loki:3.2.1' },
    ]),
    { service: '', image: '', more: 3 },
  );
});

test('rosterVersion — null when no service reports an image', () => {
  assert.equal(h.rosterVersion('gitea', []), null);
  assert.equal(h.rosterVersion('gitea', null), null);
  assert.equal(h.rosterVersion('gitea', [{ name: 'server', state: 'running' }]), null);
});

test('statusText flattens the stacked statuses', () => {
  assert.equal(h.statusText('rolled_back'), 'rolled back');
  assert.equal(h.statusText('rolled_back_unhealthy'), 'rolled back · unhealthy');
  assert.equal(h.statusText('heal_exhausted'), 'self-heal failed');
  assert.equal(h.statusText('success'), 'success');
  assert.equal(h.statusText(''), '');
  assert.equal(h.statusText(undefined), '');
});

test('auditStatusLabel', () => {
  assert.equal(h.auditStatusLabel('rolled_back'), 'rolled back');
  assert.equal(h.auditStatusLabel('rolled_back_unhealthy'), 'rolled back · unhealthy');
  assert.equal(h.auditStatusLabel('heal_exhausted'), 'self-heal failed');
  assert.equal(h.auditStatusLabel('success'), 'success');
});

test('statusIcon maps each terminal status to a distinct leading glyph', () => {
  // deploying and unknown/label-only statuses return '' (T3.14).
  const iconStatuses = [
    'success',
    'failed',
    'rolled_back',
    'rolled_back_unhealthy',
    'healed',
    'heal_exhausted',
    'queued',
    'blocked',
    'removed',
    'held',
  ];
  for (const s of iconStatuses) {
    const svg = h.statusIcon(s);
    assert.match(svg, /^<svg class="badge-ico"/, `${s} should render a badge-ico svg`);
    assert.match(svg, /aria-hidden="true"/, `${s} icon is decorative`);
    assert.match(svg, /currentColor/, `${s} icon inherits the badge colour`);
  }

  assert.equal(h.statusIcon('deploying'), '');
  assert.equal(h.statusIcon('skipped'), '');
  assert.equal(h.statusIcon(''), '');
  assert.equal(h.statusIcon(undefined), '');

  // The two worst states share the warning glyph by design.
  assert.notEqual(h.statusIcon('success'), h.statusIcon('failed'));
  assert.notEqual(h.statusIcon('queued'), h.statusIcon('blocked'));
  assert.notEqual(h.statusIcon('removed'), h.statusIcon('blocked'));
  assert.notEqual(h.statusIcon('held'), h.statusIcon('queued'));
  assert.notEqual(h.statusIcon('held'), h.statusIcon('blocked'));
  assert.notEqual(h.statusIcon('healed'), h.statusIcon('rolled_back'));
  assert.equal(h.statusIcon('rolled_back_unhealthy'), h.statusIcon('heal_exhausted'));
});

test('phaseDuration coarse units', () => {
  assert.equal(h.phaseDuration(0), '0s');
  assert.equal(h.phaseDuration(500), '0s'); // < 1s
  assert.equal(h.phaseDuration(5000), '5s');
  assert.equal(h.phaseDuration(5 * 60000), '5m');
  assert.equal(h.phaseDuration(6 * 3600000 + 12 * 60000), '6h12m');
  assert.equal(h.phaseDuration(3 * 3600000), '3h'); // exact hour, no trailing minutes
  assert.equal(h.phaseDuration(3 * 86400000 + 4 * 3600000), '3d4h');
  assert.equal(h.phaseDuration(2 * 86400000), '2d'); // exact day, no trailing hours
});

// Phases are newest-first and statuses alternate (transitions only).
function ph(status, since, extra) {
  return Object.assign({ status, since }, extra);
}
const FOLD_NOW = Date.parse('2026-08-09T12:05:00Z');

test('foldPhases absorbs a routine start into the current phase and summarizes older cycles', () => {
  const items = h.foldPhases(
    [
      ph('healthy', '2026-08-09T12:00:00Z'),
      ph('starting', '2026-08-09T11:59:00Z'), // 1m — routine, absorbed into the head
      ph('healthy', '2026-08-09T10:00:00Z'),
      ph('starting', '2026-08-09T09:59:00Z', { deploy_correlated: true, commit: 'aaa111' }),
      ph('healthy', '2026-08-09T08:00:00Z'),
      ph('starting', '2026-08-09T07:59:30Z', { deploy_correlated: true, commit: 'bbb222' }),
      ph('healthy', '2026-08-09T06:00:00Z'),
    ],
    { nowMs: FOLD_NOW },
  );
  assert.equal(items.length, 2);
  assert.equal(items[0].kind, 'phase');
  assert.equal(items[0].phase.status, 'healthy');
  assert.equal(items[0].current, true);
  assert.equal(items[0].startedInMs, 60000);
  assert.equal(items[1].kind, 'starts');
  assert.equal(items[1].count, 2);
  assert.equal(items[1].since, '2026-08-09T06:00:00Z'); // oldest covered phase
  assert.equal(items[1].maxStartMs, 60000);
  assert.deepEqual(items[1].commits, ['aaa111', 'bbb222']);
  assert.equal(items[1].idle, false);
});

test('foldPhases keeps an incident line-by-line and expands the last-good cycle after it', () => {
  const items = h.foldPhases(
    [
      ph('unhealthy', '2026-08-09T12:00:00Z'),
      ph('healthy', '2026-08-09T09:00:00Z'),
      ph('starting', '2026-08-09T08:59:00Z'),
      ph('healthy', '2026-08-09T07:00:00Z'),
      ph('starting', '2026-08-09T06:59:00Z'),
      ph('healthy', '2026-08-09T05:00:00Z'),
      ph('starting', '2026-08-09T04:59:00Z'),
      ph('healthy', '2026-08-09T03:00:00Z'),
    ],
    { nowMs: FOLD_NOW },
  );
  assert.equal(items.length, 3);
  assert.equal(items[0].kind, 'phase');
  assert.equal(items[0].phase.status, 'unhealthy'); // never folded
  assert.equal(items[0].startedInMs, undefined);
  // The healthy phase before the incident stays expanded as its context.
  assert.equal(items[1].kind, 'phase');
  assert.equal(items[1].phase.status, 'healthy');
  assert.equal(items[1].startedInMs, 60000);
  assert.equal(items[1].current, undefined);
  assert.equal(items[2].kind, 'starts');
  assert.equal(items[2].count, 2);
});

test('foldPhases leaves a slow start, a failed start and a stop as full lines', () => {
  const slow = h.foldPhases(
    [
      ph('healthy', '2026-08-09T12:00:00Z'),
      ph('starting', '2026-08-09T11:50:00Z'), // 10m — over FOLD_START_MAX_MS
      ph('healthy', '2026-08-09T10:00:00Z'),
    ],
    { nowMs: FOLD_NOW },
  );
  assert.deepEqual(
    slow.map((it) => [it.kind, it.phase.status]),
    [
      ['phase', 'healthy'],
      ['phase', 'starting'],
      ['phase', 'healthy'],
    ],
  );
  // A start that ended unhealthy is a failed start; all full lines.
  const crash = h.foldPhases(
    [
      ph('unhealthy', '2026-08-09T12:00:00Z'),
      ph('starting', '2026-08-09T11:59:00Z'),
      ph('stopped', '2026-08-09T11:00:00Z'),
      ph('healthy', '2026-08-09T10:00:00Z'),
    ],
    { nowMs: FOLD_NOW },
  );
  assert.deepEqual(
    crash.map((it) => [it.kind, it.phase.status]),
    [
      ['phase', 'unhealthy'],
      ['phase', 'starting'],
      ['phase', 'stopped'],
      ['phase', 'healthy'],
    ],
  );
});

test('foldPhases folds an on-demand service’s idle cycles', () => {
  const items = h.foldPhases(
    [
      ph('stopped', '2026-08-09T12:00:00Z'),
      ph('healthy', '2026-08-09T11:00:00Z'),
      ph('starting', '2026-08-09T10:59:20Z'),
      ph('stopped', '2026-08-09T08:00:00Z'),
      ph('healthy', '2026-08-09T07:00:00Z'),
      ph('starting', '2026-08-09T06:59:00Z'),
      ph('stopped', '2026-08-09T04:00:00Z'),
    ],
    { nowMs: FOLD_NOW, onDemand: true },
  );
  assert.equal(items.length, 2);
  assert.equal(items[0].kind, 'phase');
  assert.equal(items[0].phase.status, 'stopped'); // current idle — the head line
  assert.equal(items[1].kind, 'starts');
  assert.equal(items[1].idle, true);
  assert.equal(items[1].count, 2); // two completed run→idle cycles
  assert.equal(items[1].since, '2026-08-09T04:00:00Z');
  const plain = h.foldPhases(
    [
      ph('stopped', '2026-08-09T12:00:00Z'),
      ph('healthy', '2026-08-09T11:00:00Z'),
      ph('starting', '2026-08-09T10:59:20Z'),
      ph('stopped', '2026-08-09T08:00:00Z'),
    ],
    { nowMs: FOLD_NOW },
  );
  assert.equal(plain.filter((it) => it.kind === 'starts').length, 0);
});

test('foldPhases renders a lone trailing pair as an expanded line, not a summary of one', () => {
  const items = h.foldPhases(
    [
      ph('healthy', '2026-08-09T12:00:00Z'),
      ph('starting', '2026-08-09T11:59:00Z'),
      ph('healthy', '2026-08-09T10:00:00Z'),
      ph('starting', '2026-08-09T09:59:32Z'),
    ],
    { nowMs: FOLD_NOW },
  );
  assert.equal(items.length, 2);
  assert.equal(items[0].startedInMs, 60000);
  assert.equal(items[1].kind, 'phase');
  assert.equal(items[1].phase.status, 'healthy');
  assert.equal(items[1].startedInMs, 28000);
});

test('foldPhases keeps a trailing baseline phase as a plain line', () => {
  const items = h.foldPhases(
    [
      ph('healthy', '2026-08-09T12:00:00Z'),
      ph('unhealthy', '2026-08-09T11:00:00Z'),
      ph('healthy', '2026-08-01T10:00:00Z'),
    ],
    { nowMs: FOLD_NOW },
  );
  assert.deepEqual(
    items.map((it) => [it.kind, it.phase.status]),
    [
      ['phase', 'healthy'],
      ['phase', 'unhealthy'],
      ['phase', 'healthy'],
    ],
  );
});

test('healthClass maps state/health to the rollup vocabulary', () => {
  assert.equal(h.healthClass({ health: 'unhealthy' }), 'unhealthy');
  assert.equal(h.healthClass({ state: 'restarting' }), 'unhealthy');
  assert.equal(h.healthClass({ state: 'dead' }), 'unhealthy');
  assert.equal(h.healthClass({ health: 'starting' }), 'starting');
  assert.equal(h.healthClass({ state: 'created' }), 'starting');
  assert.equal(h.healthClass({ health: 'healthy' }), 'healthy');
  assert.equal(h.healthClass({ state: 'running' }), 'healthy');
  assert.equal(h.healthClass({ state: 'exited' }), 'stopped');
  assert.equal(h.healthClass({}), 'stopped');
  assert.equal(h.healthClass({ health: 'unhealthy', state: 'running' }), 'unhealthy');
});

test('HEALTH exposes the per-stack rollup status vocabulary', () => {
  assert.equal(h.HEALTH.HEALTHY, 'healthy');
  assert.equal(h.HEALTH.UNHEALTHY, 'unhealthy');
  assert.equal(h.HEALTH.STARTING, 'starting');
  assert.equal(h.HEALTH.STOPPED, 'stopped');
  assert.equal(h.HEALTH.UNKNOWN, 'unknown');
});

test('levelClass clamps unknown levels to INFO', () => {
  for (const lvl of ['DEBUG', 'INFO', 'WARN', 'ERROR']) assert.equal(h.levelClass(lvl), lvl);
  assert.equal(h.levelClass('TRACE'), 'INFO');
  assert.equal(h.levelClass(''), 'INFO');
  assert.equal(h.levelClass(undefined), 'INFO');
});

test('logTime: same-day is time-only, other-day carries a date prefix', () => {
  const now = new Date();
  const sameDay = h.logTime(now.getTime());
  const otherDay = h.logTime(now.getTime() - 3 * 86400000);
  assert.equal(typeof sameDay, 'string');
  assert.ok(otherDay.length > sameDay.length, `expected date prefix: ${otherDay}`);
});

test('reasonFromSnap', () => {
  assert.equal(h.reasonFromSnap({ effective: true }), '');
  assert.equal(h.reasonFromSnap({ effective: false, overridden: true }), 'stack');
  assert.equal(h.reasonFromSnap({ effective: false, config: false }), 'stack');
  assert.equal(h.reasonFromSnap({ effective: false }), 'global');
});

test('snapshotIsFresh drops a payload older than the one already applied', () => {
  assert.equal(h.snapshotIsFresh(null, { version: 0 }), true);
  assert.equal(h.snapshotIsFresh(null, { version: 7 }), true);

  assert.equal(h.snapshotIsFresh(3, { version: 4 }), true);
  assert.equal(h.snapshotIsFresh(3, { version: 3 }), true); // a republish of the same state
  assert.equal(h.snapshotIsFresh(3, { version: 2 }), false); // the race this guards
  assert.equal(h.snapshotIsFresh(3, { version: 0 }), false);
});

test('snapshotIsFresh accepts an unversioned payload rather than freezing', () => {
  assert.equal(h.snapshotIsFresh(3, {}), true);
  assert.equal(h.snapshotIsFresh(3, { version: null }), true);
  assert.equal(h.snapshotIsFresh(3, null), true);
});

test('orphanMeta: state-only vs container count with pluralization', () => {
  assert.equal(h.orphanMeta({ state_only: true }), 'state only');
  assert.equal(h.orphanMeta({ containers: [{ name: 'a' }] }), '1 container');
  assert.equal(
    h.orphanMeta({ containers: [{ name: 'a' }, { name: 'b' }, { name: 'c' }] }),
    '3 containers',
  );
  assert.equal(h.orphanMeta({}), '0 containers');
});

test('orphanStateClass maps docker state to the dot vocabulary', () => {
  assert.equal(h.orphanStateClass('running'), 'healthy');
  assert.equal(h.orphanStateClass('restarting'), 'unhealthy');
  assert.equal(h.orphanStateClass('dead'), 'unhealthy');
  assert.equal(h.orphanStateClass('exited'), 'stopped');
  assert.equal(h.orphanStateClass('created'), 'stopped');
});

test('containerMatchesQuery scans a container across its fields', () => {
  const c = {
    name: 'legacy-redis-1',
    service: 'redis',
    image: 'redis:7',
    ports: '6379',
    status: 'Up 5 days',
  };
  assert.equal(h.containerMatchesQuery(c, 'redis'), true);
  assert.equal(h.containerMatchesQuery(c, '6379'), true);
  assert.equal(h.containerMatchesQuery(c, 'up 5'), true);
  assert.equal(h.containerMatchesQuery(c, 'nginx'), false);
  assert.equal(h.containerMatchesQuery(c, ''), false); // inactive search never matches
});

test('orphanMatchesQuery scans project fields and containers', () => {
  const o = {
    project: 'legacy-cache',
    working_dir: '/repo/stacks/legacy-cache',
    config_file: '/repo/stacks/legacy-cache/docker-compose.yml',
    volumes: ['legacy_data'],
    containers: [{ name: 'legacy-redis-1', image: 'redis:7' }],
  };
  assert.equal(h.orphanMatchesQuery(o, 'legacy'), true); // project name
  assert.equal(h.orphanMatchesQuery(o, 'legacy_data'), true); // volume
  assert.equal(h.orphanMatchesQuery(o, 'redis'), true); // container
  assert.equal(h.orphanMatchesQuery(o, 'nginx'), false);
  assert.equal(h.orphanMatchesQuery(o, ''), false);
});

test('logLineVisible: empty query shows all, else case-insensitive contains', () => {
  assert.equal(h.logLineVisible('GET /api/health 200', ''), true); // no filter
  assert.equal(h.logLineVisible('GET /api/health 200', 'api'), true);
  assert.equal(h.logLineVisible('GET /api/health 200', 'API'), true); // case-insensitive
  assert.equal(h.logLineVisible('GET /api/health 200', 'wget'), false);
  assert.equal(h.logLineVisible('', 'x'), false);
});

test('hostColorIndex: deterministic function of the name, in palette range', () => {
  assert.equal(h.hostColorIndex('host-b'), h.hostColorIndex('host-b'));
  for (const n of ['host-a', 'host-b', 'host-c', 'nuc', 'argoneon', '']) {
    const i = h.hostColorIndex(n);
    assert.ok(Number.isInteger(i) && i >= 0 && i < h.HOST_COLOR_COUNT, n + ' -> ' + i);
  }
});

test('hostColorIndex: independent of order/count (name-based, not positional)', () => {
  // The colour follows the name, not its position.
  const solo = h.hostColorIndex('host-c');
  assert.equal(h.hostColorIndex('host-c'), solo);
});

test('hostMonogram: initials of a separated name, else first three letters', () => {
  assert.equal(h.hostMonogram('nuc'), 'NUC');
  assert.equal(h.hostMonogram('argoneon'), 'ARG');
  assert.equal(h.hostMonogram('host-a'), 'HA');
  assert.equal(h.hostMonogram('host-b'), 'HB');
  assert.equal(h.hostMonogram('web_server_1'), 'WS1'); // up to three segments
  assert.equal(h.hostMonogram('a'), 'A');
  assert.equal(h.hostMonogram(''), '');
  assert.equal(h.hostMonogram(undefined), '');
});

test('assignHostColors: never reuses a colour while the palette has free slots', () => {
  // Prove the set-aware assigner separates a raw-hash collision.
  const names = [];
  for (let i = 0; i < h.HOST_COLOR_COUNT; i++) names.push('host-' + i);
  const colors = h.assignHostColors(names);
  const slots = names.map((n) => colors[n]);
  assert.equal(
    new Set(slots).size,
    names.length,
    'all ' + names.length + ' hosts distinct: ' + slots.join(','),
  );
  for (const s of slots) assert.ok(s >= 0 && s < h.HOST_COLOR_COUNT);
});

test('assignHostColors: a colliding pair is separated onto different slots', () => {
  let a, b;
  outer: for (const x of ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k']) {
    for (const y of ['l', 'm', 'n', 'o', 'p', 'q', 'r', 's', 't', 'u', 'v']) {
      if (h.hostColorIndex(x) === h.hostColorIndex(y)) {
        a = x;
        b = y;
        break outer;
      }
    }
  }
  assert.ok(a && b, 'found a colliding pair to test');
  const colors = h.assignHostColors([a, b]);
  assert.notEqual(colors[a], colors[b]);
});

test('assignHostColors: independent of input order and of which host is primary', () => {
  const c1 = h.assignHostColors(['host-a', 'host-b', 'host-c']);
  const c2 = h.assignHostColors(['host-c', 'host-a', 'host-b']);
  assert.deepEqual(c1, c2);
});

test('host palette: adjacent colour slots stay visually distinct in every theme', () => {
  // Adjacent slots must stay far apart in hue: guards against a re-monotonised ramp in app.css.
  const css = fs.readFileSync(path.join(__dirname, 'app.css'), 'utf8');
  const re =
    /--host-0:(#[0-9a-f]{6}); --host-1:(#[0-9a-f]{6}); --host-2:(#[0-9a-f]{6}); --host-3:(#[0-9a-f]{6}); --host-4:(#[0-9a-f]{6}); --host-5:(#[0-9a-f]{6});/g;
  const blocks = [...css.matchAll(re)];
  // 5 themes × dark + light; the fallback :root shares the catppuccin-dark line.
  assert.ok(blocks.length >= 10, `expected >= 10 host palettes in app.css, found ${blocks.length}`);
  const MIN_DEG = 38;
  for (const m of blocks) {
    const hexes = m.slice(1, 7);
    const hues = hexes.map(hexHue);
    for (let i = 0; i < 5; i++) {
      const dist = hueDist(hues[i], hues[i + 1]);
      assert.ok(
        dist >= MIN_DEG,
        `adjacent slots ${i}/${i + 1} only ${dist.toFixed(0)}° apart (${hexes[i]} vs ${hexes[i + 1]})`,
      );
    }
    assert.equal(new Set(hexes).size, 6, `six distinct host colours, got ${hexes.join(',')}`);
  }
});

test('assignHostColors: beyond the palette size colours may repeat', () => {
  const names = [];
  for (let i = 0; i < h.HOST_COLOR_COUNT + 3; i++) names.push('overflow-host-' + i);
  const colors = h.assignHostColors(names);
  const slots = names.map((n) => colors[n]);
  assert.equal(slots.length, names.length);
  for (const s of slots) assert.ok(s >= 0 && s < h.HOST_COLOR_COUNT);
  assert.ok(new Set(slots).size <= h.HOST_COLOR_COUNT);
});

test('hostFilterActive: only a strict non-empty subset lights the control', () => {
  assert.equal(h.hostFilterActive(3, 3), false); // all selected
  assert.equal(h.hostFilterActive(2, 3), true); // subset
  assert.equal(h.hostFilterActive(0, 3), false); // none (guard, treated inactive)
  assert.equal(h.hostFilterActive(1, 1), false); // single host, all selected
});

test('hostReachability: an unreachable host carries a visible label, a reachable one only its dot', () => {
  assert.deepEqual(h.hostReachability({ self: true }), {
    dot: 'up',
    label: '',
    title: 'this host',
  });
  assert.deepEqual(h.hostReachability({ reachable: true }), {
    dot: 'up',
    label: '',
    title: 'reachable',
  });
  assert.deepEqual(h.hostReachability({ reachable: false, stale: true }), {
    dot: 'stale',
    label: 'last-known',
    title: 'unreachable — showing last-known',
  });
  assert.deepEqual(h.hostReachability({ reachable: false }), {
    dot: 'down',
    label: 'unreachable',
    title: 'unreachable',
  });
});

test('reconcileHostFilter: restores a saved subset against the current host set', () => {
  assert.equal(h.reconcileHostFilter(null, ['host-a', 'host-b']), null); // nothing saved
  assert.equal(h.reconcileHostFilter([], ['host-a', 'host-b']), null); // nothing saved
  assert.deepEqual(h.reconcileHostFilter(['host-b'], ['host-a', 'host-b', 'host-c']), ['host-b']); // subset restored
  assert.equal(h.reconcileHostFilter(['host-x'], ['host-a', 'host-b']), null); // saved host gone → fall back to all
  assert.deepEqual(h.reconcileHostFilter(['host-b', 'host-x'], ['host-a', 'host-b']), ['host-b']); // stale name pruned
  assert.equal(h.reconcileHostFilter(['host-a', 'host-b'], ['host-a', 'host-b']), null); // full set → normalize to all
});

test('clogStreamStatus: a closed stream never promises a retry it will not make', () => {
  assert.equal(h.clogStreamStatus(0).text, 'reconnecting…');
  assert.equal(h.clogStreamStatus(1).text, 'reconnecting…');
  assert.match(h.clogStreamStatus(2).text, /closed/);
  assert.match(h.clogStreamStatus(2).text, /retry/);
  assert.equal(h.clogStreamStatus(2).cls, 'err');
  // `closed` also drives the live/pause pill.
  assert.equal(h.clogStreamStatus(2).closed, true);
  assert.equal(h.clogStreamStatus(0).closed, false);
  assert.equal(h.clogStreamStatus(1).closed, false);
});

test('watchedSummary: only a settled stack claims nothing changed', () => {
  assert.match(h.watchedSummary('success', 'a1b2c3d4e5', 3), /^Unchanged since a1b2c3d\./);
  assert.match(h.watchedSummary('healed', 'a1b2c3d4e5', 3), /^Unchanged since a1b2c3d\./);
  for (const s of ['failed', 'rolled_back', 'queued', 'blocked', 'heal_exhausted']) {
    assert.doesNotMatch(h.watchedSummary(s, 'a1b2c3d4e5', 3), /Unchanged/);
  }
  // A first deploy has no prior commit.
  assert.match(h.watchedSummary('success', '', 3), /^Unchanged since the last deploy\./);
  assert.match(h.watchedSummary('', '', 0), /has not deployed/);
  assert.match(h.watchedSummary('', '', 1), /this file changes/);
  assert.match(h.watchedSummary('', '', 2), /any of these change/);
  assert.match(h.watchedSummary('success', 'a1b2c3d4e5', 3, true), /^Parked/);
});

test('deployAnnouncement: only terminal outcomes get a spoken phrase (T2.8)', () => {
  assert.equal(h.deployAnnouncement('success', 'gitea'), 'gitea deployed successfully');
  assert.equal(h.deployAnnouncement('failed', 'gitea'), 'gitea deploy failed');
  assert.equal(h.deployAnnouncement('rolled_back', 'gitea'), 'gitea deploy failed, rolled back');
  assert.equal(
    h.deployAnnouncement('rolled_back_unhealthy', 'gitea'),
    'gitea rolled back, still unhealthy',
  );
  assert.equal(h.deployAnnouncement('healed', 'gitea'), 'gitea self-healed');
  assert.equal(h.deployAnnouncement('heal_exhausted', 'gitea'), 'gitea self-heal failed');
  assert.equal(h.deployAnnouncement('removed', 'blog'), 'blog removed from the deploy set');
  for (const s of ['deploying', 'queued', 'blocked', 'skipped', '', undefined]) {
    assert.equal(h.deployAnnouncement(s, 'gitea'), null);
  }
  assert.equal(h.deployAnnouncement('success', ''), null); // no stack → nothing to say
});

test('waitedSince renders one coarse unit per magnitude', () => {
  const now = Date.parse('2026-07-28T12:00:00Z');
  const ago = (ms) => new Date(now - ms).toISOString();
  assert.equal(h.waitedSince(ago(0), now), '0s');
  assert.equal(h.waitedSince(ago(45000), now), '45s');
  assert.equal(h.waitedSince(ago(59999), now), '59s');
  assert.equal(h.waitedSince(ago(60000), now), '1m');
  assert.equal(h.waitedSince(ago(90 * 60000), now), '1h'); // no compound "1h30m"
  assert.equal(h.waitedSince(ago(3 * 86400000), now), '3d');
});

test('runLine names the one deploying stack', () => {
  assert.equal(h.runLine(['web'], []), 'skipper is deploying web.');
});

test('runLine joins two deploying stacks with "and", and more with commas', () => {
  assert.equal(h.runLine(['web', 'db'], []), 'skipper is deploying web and db.');
  assert.equal(h.runLine(['web', 'db', 'api'], []), 'skipper is deploying web, db and api.');
});

test('runLine names up to three stacks still to come and counts the rest', () => {
  assert.equal(h.runLine(['web'], ['a']), 'skipper is deploying web. Next: a.');
  assert.equal(h.runLine(['web'], ['a', 'b', 'c']), 'skipper is deploying web. Next: a, b, c.');
  assert.equal(
    h.runLine(['web'], ['a', 'b', 'c', 'd', 'e']),
    'skipper is deploying web. Next: a, b, c and 2 more.',
  );
});

test('runLine stays up between two stacks of a run and is empty without one', () => {
  assert.equal(h.runLine([], ['a', 'b']), 'skipper is deploying. Next: a, b.');
  assert.equal(h.runLine([], []), '');
});

test('rowClass marks live arrivals as new but replayed history not', () => {
  assert.equal(h.rowClass(false), 'event-row new-row');
  assert.equal(h.rowClass(true), 'event-row');
});

test('rowClass carries no status class — the row states that in data-status', () => {
  // The stylesheet and row handlers read data-status, so the class list must not repeat it.
  assert.equal(h.rowClass(true).includes('-row '), false);
  assert.equal(h.rowClass(false), 'event-row new-row');
});

test('auditCountText pluralises the history count and hides a zero', () => {
  assert.equal(h.auditCountText(0), '');
  assert.equal(h.auditCountText(1), '1 deploy');
  assert.equal(h.auditCountText(2), '2 deploys');
});

test('logLineLevel tags child-process output as cmd', () => {
  const cmd = { level: 'info', attrs: { cmd: 'docker', stream: 'stdout' } };
  assert.equal(h.logLineLevel(cmd), 'cmd');
  // Both attrs are required.
  assert.equal(h.logLineLevel({ level: 'info', attrs: { cmd: 'docker' } }), 'info');
  assert.equal(h.logLineLevel({ level: 'error', attrs: { stream: 'stderr' } }), 'error');
  assert.equal(h.logLineLevel({ level: 'warn' }), 'warn');
});

test('phaseSince shows only the time for today, and adds the date otherwise', () => {
  // Fixed clock: a self-read clock would flake once a day at the date boundary.
  const now = new Date('2026-07-29T18:00:00Z').getTime();
  const sameDay = new Date('2026-07-29T09:30:00Z').getTime();
  const otherDay = new Date('2026-07-20T09:30:00Z').getTime();
  // Asserted against the platform's own formatting, independent of locale/timezone.
  const time = new Date(sameDay).toLocaleTimeString([], {
    hour: '2-digit',
    minute: '2-digit',
  });
  assert.equal(h.phaseSince(sameDay, now), time);
  const older = h.phaseSince(otherDay, now);
  assert.ok(older.endsWith(time), `expected a date before ${time}, got ${older}`);
  assert.ok(older.length > time.length, `expected a date prefix, got ${older}`);
});

test('phaseSince treats a later time on the same local day as today', () => {
  // "Today" is the local calendar day, not within 24 hours.
  const now = new Date('2026-07-29T00:30:00').getTime();
  const justBeforeMidnight = new Date('2026-07-28T23:30:00').getTime();
  const earlierToday = new Date('2026-07-29T00:05:00').getTime();
  assert.notEqual(
    h.phaseSince(justBeforeMidnight, now).length,
    h.phaseSince(earlierToday, now).length,
  );
});

test('watchedSummary opens its settled lead with UNCHANGED_SINCE', () => {
  // watchedLeadHTML locates the commit by this exact prefix; a reworded lead would silently stop linking.
  for (const status of ['success', 'healed']) {
    const settled = h.watchedSummary(status, 'abc1234def', 2, false);
    assert.ok(
      settled.startsWith(h.UNCHANGED_SINCE),
      `lead must open with ${JSON.stringify(h.UNCHANGED_SINCE)}, got ${settled}`,
    );
    assert.match(settled, new RegExp(h.UNCHANGED_SINCE + 'abc1234'));
  }
  assert.ok(h.watchedSummary('success', '', 2, false).startsWith(h.UNCHANGED_SINCE));
  assert.ok(!h.watchedSummary('failed', 'abc1234def', 2, false).includes(h.UNCHANGED_SINCE));
});

// Records what was scheduled so the backoff is asserted directly, not waited out.
function fakeTimer() {
  const armed = [];
  const cleared = [];
  const setTimer = (fn, delay) => {
    armed.push({ fn, delay });
    return armed.length; // a truthy handle, like the browser's
  };
  const clearTimer = (handle) => cleared.push(handle);
  return {
    setTimer,
    clearTimer,
    delays: () => armed.map((a) => a.delay),
    fireLast: () => armed[armed.length - 1].fn(),
    count: () => armed.length,
    cleared: () => cleared.slice(),
  };
}

test('isPseudoStack covers every run-phase key skipper reports under', () => {
  // The list is the contract: no container-logs button, no Stacks jump.
  assert.deepEqual(h.PSEUDO_STACKS, ['_nixos', '_config', '_project_dir']);
  for (const name of h.PSEUDO_STACKS) {
    assert.equal(h.isPseudoStack(name), true, name);
  }
});

test('isPseudoStack leaves real stacks alone', () => {
  for (const name of ['web', 'nixos', 'config', '_web', '', undefined]) {
    assert.equal(h.isPseudoStack(name), false, String(name));
  }
});

// `closed` is the positive signal that close() ran, for asserting others were left alone.
function fakeSurface(name, open) {
  const s = { surface: name, open: open, closed: 0 };
  s.isOpen = () => s.open;
  s.close = () => {
    s.closed++;
    s.open = false;
  };
  return s;
}

test('makeSurfaceRegistry closes every open surface but the one opening', () => {
  const r = h.makeSurfaceRegistry();
  const drawer = fakeSurface('drawer', true);
  const popover = fakeSurface('popover', true);
  const opening = fakeSurface('opening', false);
  [drawer, popover, opening].forEach((s) => r.add(s));

  r.closeOthers(opening.surface);

  assert.equal(drawer.closed, 1);
  assert.equal(popover.closed, 1);
  assert.equal(opening.closed, 0); // the surface opening is never dismissed
});

test('makeSurfaceRegistry leaves a surface that is already closed alone', () => {
  const r = h.makeSurfaceRegistry();
  // close() restores focus to the opener, so an idle surface must not be closed again.
  const idle = fakeSurface('idle', false);
  r.add(idle);

  r.closeOthers('other');

  assert.equal(idle.closed, 0);
});

test('makeSurfaceRegistry never closes the opener, even when it reads as open', () => {
  const r = h.makeSurfaceRegistry();
  // Identity, not open-state, exempts the opener; otherwise it would dismiss itself and re-open.
  const other = fakeSurface('other', true);
  const opener = fakeSurface('opener', true);
  r.add(other);
  r.add(opener);

  r.closeOthers(opener.surface);

  assert.equal(other.closed, 1);
  assert.equal(other.open, false);
  assert.equal(opener.closed, 0);
  assert.equal(opener.open, true);
});

test('makeSurfaceRegistry with nothing registered closes nothing', () => {
  const r = h.makeSurfaceRegistry();
  assert.doesNotThrow(() => r.closeOthers('anything'));
});

test('makeSurfaceRegistry says whether any surface is open', () => {
  const r = h.makeSurfaceRegistry();
  assert.equal(r.anyOpen(), false);
  const drawer = fakeSurface('drawer', false);
  r.add(fakeSurface('idle', false));
  r.add(drawer);
  assert.equal(r.anyOpen(), false);
  drawer.open = true;
  assert.equal(r.anyOpen(), true);
});

test('makeReconnector doubles the delay up to the cap', () => {
  const t = fakeTimer();
  const r = h.makeReconnector(() => {}, t.setTimer, t.clearTimer);
  for (let i = 0; i < 8; i++) {
    r.schedule();
    t.fireLast(); // clear the pending retry so the next schedule() arms
  }
  assert.deepEqual(t.delays(), [1000, 2000, 4000, 8000, 16000, 30000, 30000, 30000]);
  assert.equal(t.delays()[0], h.RECONNECT_BASE_DELAY_MS);
  assert.equal(t.delays()[t.delays().length - 1], h.RECONNECT_MAX_DELAY_MS);
});

test('makeReconnector ignores a second schedule while one is pending', () => {
  const t = fakeTimer();
  const r = h.makeReconnector(() => {}, t.setTimer, t.clearTimer);
  r.schedule();
  r.schedule();
  r.schedule();
  assert.equal(t.count(), 1);
  t.fireLast();
  r.schedule();
  assert.equal(t.count(), 2);
});

test('makeReconnector runs the connect callback when the timer fires', () => {
  const t = fakeTimer();
  let connects = 0;
  const r = h.makeReconnector(() => connects++, t.setTimer, t.clearTimer);
  r.schedule();
  assert.equal(connects, 0, 'must not connect before the delay elapses');
  t.fireLast();
  assert.equal(connects, 1);
});

test('makeReconnector reset returns the backoff to the base delay', () => {
  const t = fakeTimer();
  const r = h.makeReconnector(() => {}, t.setTimer, t.clearTimer);
  for (let i = 0; i < 3; i++) {
    r.schedule();
    t.fireLast();
  }
  r.reset(); // what a good connection does
  r.schedule();
  assert.equal(t.delays()[t.delays().length - 1], h.RECONNECT_BASE_DELAY_MS);
});

test('makeReconnector instances keep separate backoff state', () => {
  // One stream backing off must not slow the other's first retry.
  const t = fakeTimer();
  const a = h.makeReconnector(() => {}, t.setTimer, t.clearTimer);
  const b = h.makeReconnector(() => {}, t.setTimer, t.clearTimer);
  for (let i = 0; i < 3; i++) {
    a.schedule();
    t.fireLast();
  }
  b.schedule();
  assert.equal(t.delays()[t.delays().length - 1], h.RECONNECT_BASE_DELAY_MS);
});

// A suspended tab drops its retry timer, so the wake-up itself must drive the reconnect.
test('makeReconnector resume reconnects at once when the stream is not open', () => {
  const t = fakeTimer();
  let connects = 0;
  const r = h.makeReconnector(() => connects++, t.setTimer, t.clearTimer);
  r.resume(false); // came back to a stream that did not survive
  assert.equal(connects, 1, 'must connect on the wake-up, not on a timer');
  assert.equal(t.count(), 0, 'no retry armed — the connection attempt is immediate');
});

test('makeReconnector resume leaves an already-open stream alone', () => {
  const t = fakeTimer();
  let connects = 0;
  const r = h.makeReconnector(() => connects++, t.setTimer, t.clearTimer);
  r.resume(true); // a brief tab switch: the stream stayed open
  assert.equal(connects, 0, 'reconnecting a live stream would drop its events');
});

test('makeReconnector resume clears the pending retry so the wake-up connects once', () => {
  const t = fakeTimer();
  let connects = 0;
  const r = h.makeReconnector(() => connects++, t.setTimer, t.clearTimer);
  r.schedule(); // the stream died while hidden and armed a retry
  const pending = t.count();
  r.resume(false);
  assert.equal(connects, 1);
  // The armed timer must be cancelled, else it would open a duplicate stream.
  assert.deepEqual(t.cleared(), [pending]);
});

test('makeReconnector resume returns the backoff to the base delay', () => {
  const t = fakeTimer();
  const r = h.makeReconnector(() => {}, t.setTimer, t.clearTimer);
  for (let i = 0; i < 4; i++) {
    r.schedule(); // back off to 8s while the tab was hidden and the server unreachable
    t.fireLast();
  }
  r.resume(false);
  r.schedule(); // the resumed attempt failed too — retry promptly, not at the old delay
  assert.equal(t.delays()[t.delays().length - 1], h.RECONNECT_BASE_DELAY_MS);
});

// A stream the browser retries itself never reaches schedule(), so the outage is counted from the failures.
test('makeReconnector reports offline only once attempts keep failing', () => {
  const t = fakeTimer();
  const r = h.makeReconnector(() => {}, t.setTimer, t.clearTimer);
  assert.equal(r.isOffline(), false, 'a page that has not failed yet is not offline');
  for (let i = 1; i < h.OFFLINE_AFTER_FAILURES; i++) {
    r.failed();
    assert.equal(r.isOffline(), false, 'one blip must not claim the server is unreachable');
  }
  r.failed();
  assert.equal(r.isOffline(), true);
});

test('makeReconnector clears the offline state on a good connection', () => {
  const t = fakeTimer();
  const r = h.makeReconnector(() => {}, t.setTimer, t.clearTimer);
  for (let i = 0; i < h.OFFLINE_AFTER_FAILURES + 2; i++) r.failed();
  r.reset(); // what onopen calls
  assert.equal(r.isOffline(), false);
});

test('makeReconnector resume keeps the offline state until a connection succeeds', () => {
  const t = fakeTimer();
  const r = h.makeReconnector(() => {}, t.setTimer, t.clearTimer);
  for (let i = 0; i < h.OFFLINE_AFTER_FAILURES; i++) r.failed();
  r.resume(false); // woke up, trying again — but nothing has answered yet
  assert.equal(r.isOffline(), true, 'only a connection that works may retract "offline"');
});

const NOW = Date.parse('2026-08-10T12:00:00Z');
const ago = (days) => new Date(NOW - days * 86400000).toISOString();
const testFmt = {
  clock: (ms) => `clock(${new Date(ms).toISOString()})`,
  ago: (ms, now) => `${Math.round((now - ms) / 86400000)}d ago`,
};
// The input of stackState for one roster entry under a health snapshot, everything else quiet.
const stateUnder = (health) => (entry) =>
  h.stackState(
    { entry, health: (health || {})[entry.name], autosyncOn: true, nowMs: NOW },
    testFmt,
  );

test('rosterAttentionRank is the rank of the stack state', () => {
  const stateOf = stateUnder({ bad: { status: 'unhealthy', services: [] } });
  assert.equal(h.rosterAttentionRank({ name: 'bad', last_status: 'success' }, stateOf), 0);
  assert.equal(h.rosterAttentionRank({ name: 'ok', last_status: 'success' }, stateOf), 3);
  assert.equal(h.rosterAttentionRank({ name: 'new' }, stateOf), 4);
});

test('rosterOrdered sorts by rank, parked last, backend order kept within a rank', () => {
  const names = (list) => list.map((e) => e.name);
  const snap = [
    { name: 'parked', disabled: true, last_status: 'failed' },
    { name: 'a', last_status: 'success' },
    { name: 'new' },
    { name: 'b', last_status: 'rolled_back' },
    { name: 'slow', last_status: 'success' },
    { name: 'c', last_status: 'success' },
    { name: 'healed', last_status: 'success', healed_7d: 2 },
    { name: 'sick', last_status: 'success' },
  ];
  const stateOf = stateUnder({
    sick: { status: 'unhealthy', services: [] },
    slow: { status: 'starting', services: [] },
  });
  assert.deepEqual(names(h.rosterOrdered(snap, stateOf)), [
    'b',
    'sick',
    'slow',
    'healed',
    'a',
    'c',
    'new',
    'parked',
  ]);
  assert.equal(snap[0].name, 'parked');
  assert.deepEqual(h.rosterOrdered(undefined, stateOf), []);
});

test('rosterOrdered keeps parked stacks last among the rows of a lost host', () => {
  const lost = (entry) => h.stackState({ entry, hostLost: true, nowMs: NOW }, testFmt);
  const snap = [{ name: 'off', disabled: true }, { name: 'on' }];
  assert.deepEqual(
    h.rosterOrdered(snap, lost).map((e) => e.name),
    ['on', 'off'],
  );
});

test('rosterMatchesQuery finds a stack by name, service, image, tag and commit', () => {
  const entry = { name: 'Media', last_commit: 'abc1234def' };
  const health = {
    services: [{ name: 'jellyfin', image: 'ghcr.io/Jellyfin/server:10.9.7' }, { name: 'bare' }, {}],
  };
  const m = (q) => h.rosterMatchesQuery(entry, health, q);
  assert.equal(m(''), true);
  assert.equal(m('med'), true); // stack name
  assert.equal(m('jellyf'), true); // service name
  assert.equal(m('ghcr.io/jellyfin'), true); // image reference
  assert.equal(m('10.9.7'), true); // tag
  assert.equal(m('abc1'), true); // commit prefix of 4
  assert.equal(m('ABC1234'), true); // upper case
  assert.equal(m('MEDIA'), true);
  assert.equal(m('abc'), false); // 3 hex characters do not match a commit
  assert.equal(m('bc12'), false); // prefix only
  assert.equal(m('nope'), false);
});

test('rosterMatchesQuery needs no health, services, image or commit', () => {
  const entry = { name: 'api' };
  for (const health of [undefined, null, {}, { services: [] }, { services: [{}] }]) {
    assert.equal(h.rosterMatchesQuery(entry, health, 'api'), true);
    assert.equal(h.rosterMatchesQuery(entry, health, 'abcd'), false);
    assert.equal(h.rosterMatchesQuery(entry, health, ''), true);
  }
});

const sortedNames = (entries, health, sort) =>
  h.rosterSorted(entries, stateUnder(health), sort).map((e) => e.name);
const at = (day) => `2026-01-${day}T10:00:00Z`;
const SORT_SNAP = [
  { name: 'Charlie', last_at: at('03') },
  { name: 'alpha' },
  { name: 'bravo', last_at: at('05') },
  { name: 'delta', last_at: at('03') },
  { name: 'parked-z', disabled: true, last_at: at('09') },
  { name: 'parked-a', disabled: true },
];

test('rosterSorted trouble keeps rosterOrdered, with parked stacks last', () => {
  const health = { delta: { status: h.HEALTH.UNHEALTHY, services: [] } };
  // Charlie and bravo were deployed, alpha never: it ranks behind them.
  const snap = SORT_SNAP.map((e) =>
    e.name === 'alpha' || e.disabled ? e : { ...e, last_status: 'success' },
  );
  const want = ['delta', 'Charlie', 'bravo', 'alpha', 'parked-z', 'parked-a'];
  assert.deepEqual(sortedNames(snap, health, 'trouble'), want);
  assert.deepEqual(sortedNames(snap, health, 'bogus'), want);
  assert.deepEqual(sortedNames(snap, health, null), want);
});

test('rosterSorted name is alphabetical ignoring case, parked stacks last', () => {
  assert.deepEqual(sortedNames(SORT_SNAP, {}, 'name'), [
    'alpha',
    'bravo',
    'Charlie',
    'delta',
    'parked-a',
    'parked-z',
  ]);
});

test('rosterSorted deployed is newest first, never deployed last, ties by name', () => {
  assert.deepEqual(sortedNames(SORT_SNAP, {}, 'deployed'), [
    'bravo',
    'Charlie',
    'delta',
    'alpha',
    'parked-z',
    'parked-a',
  ]);
  const zones = [
    { name: 'b' },
    { name: 'a' },
    { name: 'late', last_at: '2026-01-01T12:00:00.5+02:00' },
    { name: 'later', last_at: '2026-01-01T11:00:00Z' },
  ];
  assert.deepEqual(sortedNames(zones, {}, 'deployed'), ['later', 'late', 'a', 'b']);
});

test('rosterSorted leaves its input alone and takes an empty snapshot', () => {
  const snap = [{ name: 'b' }, { name: 'a' }];
  assert.deepEqual(sortedNames(snap, {}, 'name'), ['a', 'b']);
  assert.deepEqual(
    snap.map((e) => e.name),
    ['b', 'a'],
  );
  for (const sort of ['trouble', 'name', 'deployed']) {
    assert.deepEqual(h.rosterSorted(undefined, stateUnder(), sort), []);
  }
});

// A peers snapshot as applyPeers stores it: one full peer, one older peer predating every per-stack section.
function peersFixture() {
  return {
    self: 'primary',
    peers: [
      {
        name: 'host-b',
        url: 'https://host-b:8001',
        reachable: true,
        stale: false,
        state: {
          health: { stacks: { web: { status: 'healthy' } } },
          healthwatch: { stacks: { web: { app: [] } } },
          app_links: { stacks: { web: ['web.example.com'] } },
          stacks: { repo_web_url: 'https://forge-b.example.com/o/r' },
        },
      },
      { name: 'old-peer', url: 'https://old:8001', reachable: false, stale: true, state: {} },
    ],
  };
}

test('resolvePeerView finds the fanned-in peer, never self', () => {
  const peers = peersFixture();
  assert.equal(h.resolvePeerView(peers, 'primary', 'host-b').name, 'host-b');
  assert.equal(h.resolvePeerView(peers, 'primary', 'primary'), null);
  assert.equal(h.resolvePeerView(null, 'primary', 'host-b'), null); // single-host
  assert.equal(h.resolvePeerView(peers, 'primary', ''), null);
  assert.equal(h.resolvePeerView(peers, 'primary', 'ghost'), null);
  assert.equal(h.resolvePeerView({ self: 'primary' }, 'primary', 'host-b'), null);
});

test('per-host map resolvers return the self snapshot for self', () => {
  const peers = peersFixture();
  const selfHealth = { app: { status: 'unhealthy' } };
  const selfWatch = { app: { web: [] } };
  const selfLinks = { app: ['app.example.com'] };
  assert.equal(h.resolveHealthMap(peers, 'primary', 'primary', selfHealth), selfHealth);
  assert.equal(h.resolveHealthwatchMap(peers, 'primary', 'primary', selfWatch), selfWatch);
  assert.equal(h.resolveAppLinksMap(peers, 'primary', 'primary', selfLinks), selfLinks);
  assert.equal(h.resolveHealthMap(null, '', '', selfHealth), selfHealth);
});

test("per-host map resolvers read a peer's own fanned-in state", () => {
  const peers = peersFixture();
  assert.deepEqual(h.resolveHealthMap(peers, 'primary', 'host-b', {}), {
    web: { status: 'healthy' },
  });
  assert.deepEqual(h.resolveHealthwatchMap(peers, 'primary', 'host-b', {}), {
    web: { app: [] },
  });
  assert.deepEqual(h.resolveAppLinksMap(peers, 'primary', 'host-b', {}), {
    web: ['web.example.com'],
  });
});

test('per-host map resolvers tolerate an older peer missing the section', () => {
  const peers = peersFixture();
  const selfHealth = { app: { status: 'healthy' } };
  // Each resolver must fall to an empty map, never the primary's snapshot, never throw.
  assert.deepEqual(h.resolveHealthMap(peers, 'primary', 'old-peer', selfHealth), {});
  assert.deepEqual(h.resolveHealthwatchMap(peers, 'primary', 'old-peer', selfHealth), {});
  assert.deepEqual(h.resolveAppLinksMap(peers, 'primary', 'old-peer', selfHealth), {});
  peers.peers.push({ name: 'fresh', url: 'https://fresh:8001' });
  assert.deepEqual(h.resolveHealthMap(peers, 'primary', 'fresh', selfHealth), {});
});

test('resolveRepoWebURL links each host through its own forge', () => {
  const peers = peersFixture();
  const selfURL = 'https://forge.example.com/o/self';
  assert.equal(h.resolveRepoWebURL(peers, 'primary', 'primary', selfURL), selfURL);
  assert.equal(
    h.resolveRepoWebURL(peers, 'primary', 'host-b', selfURL),
    'https://forge-b.example.com/o/r',
  );
  // '' keeps SHAs plain text, never linked through the primary's forge.
  assert.equal(h.resolveRepoWebURL(peers, 'primary', 'old-peer', selfURL), '');
  assert.equal(h.resolveRepoWebURL(null, 'primary', 'primary', ''), '');
});

test('buildHostList puts self first and coerces peer flags to booleans', () => {
  assert.deepEqual(h.buildHostList(null, 'primary'), [
    { name: 'primary', url: '', self: true, reachable: true, stale: false, lastSeen: '' },
  ]);
  const peers = peersFixture();
  peers.peers.push({ name: 'fresh', url: 'https://fresh:8001' }); // older shape: no flags
  const list = h.buildHostList(peers, 'primary');
  assert.deepEqual(
    list.map((x) => {
      return x.name;
    }),
    ['primary', 'host-b', 'old-peer', 'fresh'],
  );
  assert.deepEqual(list[1], {
    name: 'host-b',
    url: 'https://host-b:8001',
    self: false,
    reachable: true,
    stale: false,
    lastSeen: '',
  });
  assert.deepEqual(list[2], {
    name: 'old-peer',
    url: 'https://old:8001',
    self: false,
    reachable: false,
    stale: true,
    lastSeen: '',
  });
  // Flags coerce to booleans; renderers branch on them.
  assert.deepEqual(list[3], {
    name: 'fresh',
    url: 'https://fresh:8001',
    self: false,
    reachable: false,
    stale: false,
    lastSeen: '',
  });
  assert.deepEqual(h.buildHostList({ self: 'primary' }, 'primary').length, 1);
});

test('resolveUpdates returns the local snapshot for self and the fanned-in one for a peer', () => {
  const selfUpdates = { stacks: { gitea: { server: { latest: '1.22.6' } } } };
  const peers = {
    peers: [
      {
        name: 'argoneon',
        state: { stacks: { updates: { stacks: { pihole: { pihole: { rebuilt: true } } } } } },
      },
      { name: 'bare' }, // an older peer without the field
    ],
  };
  assert.equal(h.resolveUpdates(peers, 'nuc', 'nuc', selfUpdates), selfUpdates);
  assert.equal(h.resolveUpdates(peers, 'nuc', '', selfUpdates), selfUpdates);
  assert.deepEqual(h.resolveUpdates(peers, 'nuc', 'argoneon', selfUpdates).stacks.pihole.pihole, {
    rebuilt: true,
  });
  assert.equal(h.resolveUpdates(peers, 'nuc', 'bare', selfUpdates), null);
  assert.equal(h.resolveUpdates(null, 'nuc', 'nuc', null), null);
});

test('rosterVersion — a service with an available update outranks the lead', () => {
  // monitoring names none of its services; the update makes grafana the one shown.
  const services = [
    { name: 'prometheus', image: 'prom/prometheus:v3.1.0' },
    { name: 'grafana', image: 'grafana/grafana:11.6.0' },
    { name: 'loki', image: 'grafana/loki:3.4.1' },
  ];
  assert.deepEqual(h.rosterVersion('monitoring', services), {
    service: '',
    image: '',
    more: 3,
  });
  assert.deepEqual(h.rosterVersion('monitoring', services, { grafana: { latest: '12.0.1' } }), {
    service: 'grafana',
    image: 'grafana/grafana:11.6.0',
    more: 2,
  });
});

test('rosterVersion — the lead keeps the cell when the lead itself has the update', () => {
  const services = [
    { name: 'immich-server', image: 'immich-app/immich-server:v1.140.1' },
    { name: 'redis', image: 'redis:7.4' },
  ];
  assert.deepEqual(
    h.rosterVersion('immich', services, {
      'immich-server': { latest: 'v1.141.0' },
      redis: { rebuilt: true },
    }),
    { service: 'immich-server', image: 'immich-app/immich-server:v1.140.1', more: 1 },
  );
});

test('rosterVersion — among updates of the same size the first service by name wins', () => {
  const services = [
    { name: 'broker', image: 'nats:2.10' },
    { name: 'db', image: 'postgres:17' },
  ];
  assert.deepEqual(
    h.rosterVersion('platform', services, { broker: { latest: '2.11' }, db: { latest: '18' } }),
    { service: 'broker', image: 'nats:2.10', more: 1 },
  );
});

test('rosterVersion — an applicable update or a rebuild outranks a major-only one, even the lead', () => {
  const services = [
    { name: 'gitea', image: 'gitea/gitea:1.23.5' },
    { name: 'db', image: 'postgres:16.4' },
  ];
  const major = { latest: '2.0', level: 'major' };
  const shown = (db) => h.rosterVersion('gitea', services, { gitea: major, db: db }).service;
  assert.equal(shown({ latest: '16.6', in_major: '16.6', level: 'minor' }), 'db');
  assert.equal(shown({ latest: '17.2', level: 'major', rebuilt: true }), 'db');
  // An older peer sends no level: its update counts as applicable.
  assert.equal(shown({ latest: '16.6' }), 'db');
  assert.equal(shown({ latest: '17.2', level: 'major' }), 'db');
});

test('rosterVersion — an update for a service the stack no longer runs falls back to the lead', () => {
  const services = [{ name: 'gitea', image: 'gitea/gitea:1.23.5' }];
  assert.deepEqual(h.rosterVersion('gitea', services, { retired: { latest: '9' } }), {
    service: 'gitea',
    image: 'gitea/gitea:1.23.5',
    more: 0,
  });
});

test('stackUpdate picks the nearest update of a stack, and is null without one', () => {
  const patch = { latest: '1.4.3', in_major: '1.4.3', level: 'patch' };
  assert.deepEqual(h.stackUpdate({ b: patch, a: { rebuilt: true } }), {
    service: 'b',
    level: 'patch',
    text: 'patch 1.4.3',
    title: 'a: rebuilt\nb: patch 1.4.3',
  });
  assert.equal(h.stackUpdate({}), null);
  assert.equal(h.stackUpdate(undefined), null);
  assert.equal(h.stackUpdate({ web: {} }), null);
});

test('stackHasUpdate is true only for a non-empty update map', () => {
  assert.equal(h.stackHasUpdate({ web: { latest: '2' } }), true);
  assert.equal(h.stackHasUpdate({ web: { rebuilt: true } }), true);
  assert.equal(h.stackHasUpdate({}), false);
  assert.equal(h.stackHasUpdate(null), false);
  assert.equal(h.stackHasUpdate(undefined), false);
});

test('logKind separates child-process output, the deploy lifecycle and everything else', () => {
  assert.equal(
    logKindOf('INFO', 'Container app-1  Recreated', { cmd: 'docker', stream: 'stdout' }),
    'output',
  );
  // The cmd+stream pairing is what marks child output.
  assert.equal(logKindOf('INFO', 'something', { cmd: 'docker' }), 'plain');
  assert.equal(logKindOf('INFO', 'deploying stack', { stack: 'gitea' }), 'deploy');
  assert.equal(logKindOf('INFO', 'run complete', { skipped: '29' }), 'deploy');
  assert.equal(logKindOf('ERROR', 'deploy failed', { stack: 'gitea' }), 'deploy');
  assert.equal(logKindOf('INFO', 'web UI enabled', {}), 'plain');
  assert.equal(logKindOf('WARN', 'peer unreachable', { peer: 'argoneon' }), 'plain');
});

const logEntry = (level, msg, attrs) => ({ time: '2026-08-02T14:31:04Z', level, msg, attrs });

test('a running self-heal counts as deploy and is narrated', () => {
  // The message HealStack logs (internal/deploy/heal.go).
  const msg = 'self-heal: restoring stack to its deployed version';
  assert.equal(logKindOf('INFO', msg, { stack: 'gitea', drift: '1' }), 'deploy');
  assert.deepEqual(h.logNarrative(logEntry('INFO', msg, { stack: 'gitea', drift: '1' })), {
    glyph: '⟲',
    tone: 'ok',
    stack: 'gitea',
    text: 'self-heal: restoring',
    textTone: 'ok',
  });
});

function logKindOf(level, msg, attrs) {
  return h.logKind(logEntry(level, msg, attrs));
}

test('the severity filter is a threshold: the selected level and worse', () => {
  const info = logEntry('INFO', 'web UI enabled', {});
  const warn = logEntry('WARN', 'peer unreachable', {});
  const error = logEntry('ERROR', 'deploy failed', {});
  const output = logEntry('INFO', 'Container app-1  Recreated', {
    cmd: 'docker',
    stream: 'stdout',
  });

  const at = (sev) =>
    [info, warn, error, output].filter((e) => h.logQuickVisible(e, { sev, kinds: [], stacks: [] }));

  assert.equal(at('ALL').length, 4);
  assert.deepEqual(at('WARN'), [warn, error]);
  assert.deepEqual(at('ERROR'), [error]);
});

test('narrated outcome lines classify by outcome, not their record level', () => {
  // The 2026-08-05 failure mode: a rollback outcome is WARN, and a sticky `errors` chip hid it.
  const rolledBack = logEntry('WARN', 'deploy failed but rolled back', { stack: 'nextcloud' });
  assert.equal(h.logFilterSeverity(rolledBack), 'ERROR');
  assert.equal(h.logQuickVisible(rolledBack, { sev: 'ERROR', kinds: [], stacks: [] }), true);

  assert.equal(h.logFilterSeverity(logEntry('ERROR', 'deploy failed', {})), 'ERROR');
  assert.equal(
    h.logFilterSeverity(
      logEntry('WARN', 'self-heal exhausted: stack still degraded after repeated redeploys', {}),
    ),
    'ERROR',
  );
  assert.equal(h.logFilterSeverity(logEntry('INFO', 'deploy complete', {})), 'INFO');
  assert.equal(h.logFilterSeverity(logEntry('WARN', 'peer unreachable', {})), 'WARN');
});

test('a run summary containing a failure or rollback classifies as errors-tier', () => {
  const bad = logEntry('INFO', 'run complete', { deployed: '1', rolled_back: '1', failed: '0' });
  const clean = logEntry('INFO', 'run complete', { deployed: '2', failed: '0' });
  assert.equal(h.logFilterSeverity(bad), 'ERROR');
  assert.equal(h.logQuickVisible(bad, { sev: 'ERROR', kinds: [], stacks: [] }), true);
  assert.equal(h.logFilterSeverity(clean), 'INFO');
});

test('isLogOutcome marks exactly the terminal outcome lines', () => {
  assert.equal(h.isLogOutcome(logEntry('INFO', 'deploy complete', {})), true);
  assert.equal(h.isLogOutcome(logEntry('WARN', 'deploy failed but rolled back', {})), true);
  // The reconcile's no-op line (one per tick) must not crowd the pinned set; skipped is a deferral tally.
  assert.equal(h.isLogOutcome(logEntry('INFO', 'run complete', { deployed: '1' })), true);
  assert.equal(h.isLogOutcome(logEntry('INFO', 'run complete', { rolled_back: '2' })), true);
  assert.equal(h.isLogOutcome(logEntry('INFO', 'run complete', {})), false);
  assert.equal(
    h.isLogOutcome(logEntry('INFO', 'run complete', { deployed: '0', skipped: '21' })),
    false,
  );
  assert.equal(h.isLogOutcome(logEntry('INFO', 'deploying stack', {})), false);
  assert.equal(h.isLogOutcome(logEntry('INFO', 'Recreated', { cmd: 'docker' })), false);
});

test('mergeLogView folds evicted outcome lines back in chronological position', () => {
  const e = (id, msg) => ({ id, msg });
  const pinned = [e(1, 'deploy failed but rolled back'), e(5, 'deploy complete')];
  const ring = [e(4, 'a'), e(5, 'deploy complete'), e(6, 'b')];
  assert.deepEqual(
    h.mergeLogView(pinned, ring).map((x) => x.id),
    [1, 4, 5, 6],
  );
  assert.deepEqual(
    h.mergeLogView(pinned, []).map((x) => x.id),
    [1, 5],
  );
  assert.deepEqual(h.mergeLogView([], ring), ring);
});

test('kind and stack filters are membership tests, and an empty set means no restriction', () => {
  const deploy = logEntry('INFO', 'deploying stack', { stack: 'gitea' });
  const output = logEntry('INFO', 'Container app-1  Recreated', {
    cmd: 'docker',
    stream: 'stdout',
    stack: 'gitea',
  });
  const other = logEntry('INFO', 'deploying stack', { stack: 'immich' });
  const noStack = logEntry('INFO', 'web UI enabled', {});

  const show = (f) => [deploy, output, other, noStack].filter((e) => h.logQuickVisible(e, f));

  assert.equal(show({ sev: 'ALL', kinds: [], stacks: [] }).length, 4);
  assert.deepEqual(show({ sev: 'ALL', kinds: ['deploy'], stacks: [] }), [deploy, other]);
  assert.deepEqual(show({ sev: 'ALL', kinds: ['output'], stacks: [] }), [output]);
  assert.deepEqual(show({ sev: 'ALL', kinds: ['deploy', 'output'], stacks: [] }), [
    deploy,
    output,
    other,
  ]);
  assert.deepEqual(show({ sev: 'ALL', kinds: [], stacks: ['gitea'] }), [deploy, output]);
  assert.deepEqual(show({ sev: 'ALL', kinds: ['deploy'], stacks: ['gitea'] }), [deploy]);
  assert.deepEqual(show({ sev: 'ALL', kinds: [], stacks: ['immich'] }), [other]);
});

test('logQuickVisible without filters shows everything', () => {
  const e = logEntry('INFO', 'web UI enabled', {});
  assert.equal(h.logQuickVisible(e, null), true);
  assert.equal(h.logQuickVisible(e, h.NO_LOG_FILTERS), true);
  assert.equal(h.logQuickVisible(e, h.DEFAULT_LOG_FILTERS), false);
});

test('logFiltersActive reports whether the view is narrowed', () => {
  assert.equal(h.logFiltersActive(h.NO_LOG_FILTERS), false);
  assert.equal(h.logFiltersActive(h.DEFAULT_LOG_FILTERS), true);
  assert.equal(h.logFiltersActive(null), false);
  assert.equal(h.logFiltersActive({ sev: 'WARN', kinds: [], stacks: [] }), true);
  assert.equal(h.logFiltersActive({ sev: 'ALL', kinds: ['deploy'], stacks: [] }), true);
  assert.equal(h.logFiltersActive({ sev: 'ALL', kinds: [], stacks: ['gitea'] }), true);
});

test('parseLogFilters opens on Problems for anything it cannot trust', () => {
  const problems = { sev: 'WARN', kinds: [], stacks: [] };
  assert.deepEqual(h.parseLogFilters(null), problems);
  assert.deepEqual(h.parseLogFilters('not json'), problems);
  assert.deepEqual(h.parseLogFilters('[1,2]'), problems);
  assert.deepEqual(h.parseLogFilters('"a string"'), problems);
  assert.equal(h.parseLogFilters('{"sev":"LOUD"}').sev, 'WARN');
  assert.equal(h.parseLogFilters('{"sev":"DEBUG"}').sev, 'WARN');
  assert.equal(h.parseLogFilters('{"sev":"INFO"}').sev, 'WARN');
  assert.deepEqual(h.parseLogFilters('{"kinds":["deploy","nonsense",7]}').kinds, ['deploy']);
  assert.deepEqual(h.parseLogFilters('{"stacks":["gitea","",null]}').stacks, ['gitea']);
});

test('parseLogFilters keeps a stored "everything"', () => {
  const stored = '{"sev":"ALL","kinds":[],"stacks":[]}';
  assert.deepEqual(h.parseLogFilters(stored), { sev: 'ALL', kinds: [], stacks: [] });
});

test('logWindowDrop counts the window in shown rows, capped at the buffer', () => {
  const shown = [true, false, true, false, false];
  assert.equal(h.logWindowDrop([], 2, 10), 0);
  assert.equal(h.logWindowDrop([true, true, true], 2, 10), 1);
  assert.equal(h.logWindowDrop(shown, 2, 10), 0);
  assert.equal(h.logWindowDrop(shown, 1, 10), 2);
  assert.equal(h.logWindowDrop(shown, 3, 10), 0);
  assert.equal(h.logWindowDrop(shown, 3, 4), 1);
  assert.equal(h.logWindowDrop(shown, 1, 2), 3);
});

test('parseLogFilters round-trips a state the UI wrote', () => {
  const state = { sev: 'WARN', kinds: ['output'], stacks: ['gitea', 'immich'] };
  assert.deepEqual(h.parseLogFilters(JSON.stringify(state)), state);
});

const nar = (msg, attrs) => h.logNarrative({ level: 'INFO', msg, attrs: attrs || {} });

test('the run summary drops zero counts and takes its tone from the worst outcome', () => {
  const all = {
    deployed: '1',
    rolled_back: '1',
    rolled_back_unhealthy: '0',
    queued: '0',
    blocked: '0',
    skipped: '29',
    failed: '0',
  };
  const n = nar('run complete', all);
  assert.deepEqual(
    n.segments.map((s) => s.text),
    ['1 deployed', '1 rolled back', '29 skipped'],
  );
  assert.equal(n.tone, 'roll');
  assert.equal(n.glyph, '↺');

  assert.equal(nar('run complete', { ...all, failed: '1' }).tone, 'bad');
  const idle = nar('run complete', {
    deployed: '0',
    rolled_back: '0',
    rolled_back_unhealthy: '0',
    queued: '0',
    blocked: '0',
    skipped: '0',
    failed: '0',
  });
  assert.equal(idle.dim, '· no changes');
  assert.equal(idle.segments, undefined);
});

test('a deploy line names its stack and summarises the change without the path list', () => {
  const one = nar('deploying stack', {
    stack: 'gitea',
    changed_files: '[gitea/docker-compose.yml]',
  });
  assert.equal(one.stack, 'gitea');
  assert.equal(one.dim, 'changed · gitea/docker-compose.yml');

  const many = nar('deploying stack', { stack: 'gitea', changed_files: '[a.yml b.yml c.yml]' });
  assert.equal(many.dim, 'changed · 3 files');

  assert.equal(nar('deploying stack', { stack: 'gitea', changed_files: '[]' }).dim, 'changed');
});

test('failure lines carry the error and the tone that matches it', () => {
  const failed = nar('deploy failed', { stack: 'arr', err: 'health check failed' });
  assert.equal(failed.tone, 'bad');
  assert.equal(failed.dim, '— health check failed');

  assert.equal(nar('deploy failed but rolled back', { stack: 'arr', err: 'boom' }).tone, 'roll');
  assert.equal(
    nar('deploy failed, rollback ran but stack is still unhealthy', { stack: 'arr' }).tone,
    'bad',
  );
  assert.equal(nar('deploy failed', { stack: 'arr' }).dim, '');
});

test('a changed file carries its diff so the pane can render it like the console', () => {
  const n = nar('file changed', { file: 'flake.nix', diff: '@@ -1 +1 @@\n-old\n+new\n' });
  assert.equal(n.dim, 'flake.nix');
  assert.match(n.diff, /\+new/);
  assert.equal(nar('file changed', { file: 'flake.lock' }).diff, '');
});

test('the roster line reports hooks and watch dirs, with an em dash for neither', () => {
  assert.equal(
    nar('stack discovered', {
      stack: 'nc',
      pre_deploy_hooks: '1',
      post_deploy_hooks: '1',
      watch_dirs: '[./nc]',
    }).dim,
    'hooks pre_deploy·1 post_deploy·1   watch ./nc',
  );
  assert.equal(
    nar('stack discovered', {
      stack: 'nc',
      pre_deploy_hooks: '0',
      post_deploy_hooks: '0',
      watch_dirs: '[]',
    }).dim,
    'hooks —   watch —',
  );
});

test('a message with no narrative falls back rather than being dropped', () => {
  assert.equal(
    h.logNarrative({ level: 'INFO', msg: 'notifications enabled', attrs: { targets: '1' } }),
    null,
  );
  assert.equal(
    h.logNarrative({ level: 'WARN', msg: 'something new nobody mapped', attrs: {} }),
    null,
  );
});

test('classifyDiffLine already covers the log block, so it is not reimplemented', () => {
  assert.equal(h.classifyDiffLine('+++ b/flake.nix'), 'diff-meta');
  assert.equal(h.classifyDiffLine('@@ -1,2 +1,2 @@'), 'diff-hunk');
  assert.equal(h.classifyDiffLine('+added'), 'diff-add');
  assert.equal(h.classifyDiffLine('-removed'), 'diff-del');
  assert.equal(h.classifyDiffLine(' context'), '');
});

function rec(status, day, extra) {
  return Object.assign(
    {
      status,
      timestamp: new Date(Date.UTC(2026, 7, day, 12, 0, 0)).toISOString(),
      duration_ms: 1000,
      changed_files: 1,
    },
    extra || {},
  );
}

test('foldAuditRecords folds a run of routine outcomes into one summary item', () => {
  const records = [rec('success', 9), rec('success', 8), rec('success', 7), rec('success', 6)];
  const items = h.foldAuditRecords(records);
  assert.deepEqual(
    items.map((it) => it.kind),
    ['record', 'run'],
  );
  assert.equal(items[1].status, 'success');
  assert.equal(items[1].records.length, 3);
});

test('foldAuditRecords leaves a short run line-by-line', () => {
  // Built from the constant: the newest is always expanded, so one short of the threshold needs MIN records.
  const records = [];
  for (let d = 0; d < h.AUDIT_FOLD_MIN; d++) records.push(rec('success', 9 - d));
  const items = h.foldAuditRecords(records);
  assert.equal(items.length, h.AUDIT_FOLD_MIN);
  assert.equal(
    items.every((it) => it.kind === 'record'),
    true,
  );
});

test('foldAuditRecords never folds a bad outcome', () => {
  const records = [
    rec('heal_exhausted', 9),
    rec('failed', 8),
    rec('rolled_back', 7),
    rec('rolled_back_unhealthy', 6),
  ];
  const items = h.foldAuditRecords(records);
  assert.deepEqual(
    items.map((it) => it.kind),
    ['record', 'record', 'record', 'record'],
  );
});

test('foldAuditRecords keeps the record below an incident expanded as its context', () => {
  const records = [
    rec('failed', 20),
    rec('success', 19),
    rec('success', 18),
    rec('success', 17),
    rec('success', 16),
  ];
  const items = h.foldAuditRecords(records);
  assert.deepEqual(
    items.map((it) => it.kind),
    ['record', 'record', 'run'],
  );
  assert.equal(items[1].record.timestamp, records[1].timestamp);
  assert.equal(items[2].records.length, 3);
});

test('foldAuditRecords splits runs by status, so healed and success never merge', () => {
  const records = [
    rec('healed', 20),
    rec('healed', 19),
    rec('healed', 18),
    rec('healed', 17),
    rec('success', 16),
    rec('success', 15),
    rec('success', 14),
  ];
  const items = h.foldAuditRecords(records);
  assert.deepEqual(
    items.map((it) => it.kind),
    ['record', 'run', 'run'],
  );
  assert.equal(items[1].status, 'healed');
  assert.equal(items[1].records.length, 3);
  assert.equal(items[2].status, 'success');
  assert.equal(items[2].records.length, 3);
});

test('foldAuditRecords is a no-op on a history too short or too varied to fold', () => {
  assert.deepEqual(h.foldAuditRecords([]), []);
  const alternating = [
    rec('success', 9),
    rec('healed', 8),
    rec('success', 7),
    rec('healed', 6),
    rec('success', 5),
  ];
  assert.equal(
    h.foldAuditRecords(alternating).every((it) => it.kind === 'record'),
    true,
  );
});

test('foldAuditRecords keeps every record reachable in order', () => {
  const records = [
    rec('success', 20),
    rec('success', 19),
    rec('success', 18),
    rec('success', 17),
    rec('failed', 16),
    rec('success', 15),
    rec('success', 14),
    rec('success', 13),
    rec('success', 12),
  ];
  const flat = h.foldAuditRecords(records).flatMap(function (it) {
    return it.kind === 'run' ? it.records : [it.record];
  });
  assert.deepEqual(
    flat.map((r) => r.timestamp),
    records.map((r) => r.timestamp),
  );
});

test('foldAuditRecords folds a repeat of one incident, keeping the newest expanded', () => {
  const boom = { error: 'docker compose up: exit status 1' };
  const records = [
    rec('rolled_back', 20, boom),
    rec('rolled_back', 19, boom),
    rec('rolled_back', 18, boom),
    rec('rolled_back', 17, boom),
    rec('success', 16),
  ];
  const items = h.foldAuditRecords(records);
  assert.deepEqual(
    items.map((it) => it.kind),
    ['record', 'run', 'record'],
  );
  assert.equal(items[0].record.timestamp, records[0].timestamp);
  assert.equal(items[1].status, 'rolled_back');
  assert.equal(items[1].records.length, 3);
  assert.equal(items[2].record.timestamp, records[4].timestamp);
});

test('foldAuditRecords never merges incidents that failed differently', () => {
  const records = [
    rec('failed', 20, { error: 'port 8080 already allocated' }),
    rec('failed', 19, { error: 'image pull denied' }),
    rec('failed', 18, { error: 'image pull denied' }),
  ];
  const items = h.foldAuditRecords(records);
  assert.deepEqual(
    items.map((it) => it.kind),
    ['record', 'record', 'record'],
  );
});

test('foldAuditRecords leaves a lone incident repeat expanded', () => {
  const boom = { error: 'same cause' };
  const records = [rec('failed', 20, boom)];
  for (let d = 1; d < h.AUDIT_FOLD_INCIDENT_MIN; d++) records.push(rec('failed', 20 - d, boom));
  const items = h.foldAuditRecords(records);
  assert.equal(
    items.every((it) => it.kind === 'record'),
    true,
  );
  assert.equal(items.length, h.AUDIT_FOLD_INCIDENT_MIN);
});

test('foldAuditRecords folds a repeat of errorless incidents too', () => {
  const items = h.foldAuditRecords([
    rec('heal_exhausted', 20),
    rec('heal_exhausted', 19),
    rec('heal_exhausted', 18),
    rec('heal_exhausted', 17),
  ]);
  assert.deepEqual(
    items.map((it) => it.kind),
    ['record', 'run'],
  );
  assert.equal(items[1].records.length, 3);
});

test('repeatNote is null for an outcome that happened once', () => {
  assert.equal(h.repeatNote({ status: 'failed', timestamp: '2026-08-18T02:43:00Z' }), null);
  assert.equal(h.repeatNote({ status: 'failed', repeat_count: 1 }), null);
  assert.equal(h.repeatNote(null), null);
});

test('repeatNote counts a collapsed run and spans its first and last occurrence', () => {
  const note = h.repeatNote({
    status: 'failed',
    repeat_count: 199,
    first_seen: '2026-08-18T02:43:00Z',
    timestamp: '2026-08-18T19:13:00Z',
    error: 'no stack directory',
  });
  assert.equal(note.count, 199);
  assert.equal(note.label, '×199');
  assert.match(note.title, /199 identical failures/);
  assert.match(note.title, /→/);
});

test('repeatNote names the outcome per status', () => {
  assert.match(
    h.repeatNote({ status: 'rolled_back', repeat_count: 4 }).title,
    /identical rollbacks/,
  );
  assert.match(
    h.repeatNote({ status: 'heal_exhausted', repeat_count: 2 }).title,
    /identical self-heal failures/,
  );
});

test('repeatNote survives a run with no recorded first_seen', () => {
  const note = h.repeatNote({
    status: 'failed',
    repeat_count: 3,
    timestamp: '2026-08-18T19:13:00Z',
  });
  assert.equal(note.count, 3);
  assert.equal(note.title.includes('→'), false);
});

test('timeLabelPair shows the chosen mode and titles the other one', () => {
  const ts = '2020-01-02T03:04:05Z';
  assert.deepEqual(h.timeLabelPair(ts, false), { text: h.formatTime(ts), title: h.fullTime(ts) });
  assert.deepEqual(h.timeLabelPair(ts, true), { text: h.fullTime(ts), title: h.formatTime(ts) });
});

test('timeLabelPair renders nothing for a missing timestamp', () => {
  assert.deepEqual(h.timeLabelPair('', true), { text: '', title: '' });
  assert.deepEqual(h.timeLabelPair(undefined, false), { text: '', title: '' });
});

test('rosterLastDeploy carries time and commit only for a settled past deploy', () => {
  const entry = { name: 'web', last_status: 'success', last_at: 'T', last_commit: 'abc1234' };
  assert.deepEqual(h.rosterLastDeploy(entry, false), { at: 'T', commit: 'abc1234' });
  const none = { at: '', commit: '' };
  assert.deepEqual(h.rosterLastDeploy(entry, true), none);
  assert.deepEqual(h.rosterLastDeploy({ ...entry, disabled: true }, false), none);
  assert.deepEqual(h.rosterLastDeploy({ name: 'new' }, false), none);
  assert.deepEqual(h.rosterLastDeploy({ name: 'x', last_status: 'failed' }, false), none);
});

test('detailSelection keys a row by view, host, stack and deploy event', () => {
  assert.deepEqual(
    h.detailSelection(
      h.DETAIL_VIEW.deploys,
      { stack: 'web', host: 'b', eventId: '42' },
      h.DETAIL_TAB.deploy,
    ),
    { view: 'deploys', host: 'b', stack: 'web', eventId: '42', tab: 'deploy' },
  );
  assert.deepEqual(
    h.detailSelection(h.DETAIL_VIEW.stacks, { stack: 'web' }, h.DETAIL_TAB.overview),
    {
      view: 'stacks',
      host: '',
      stack: 'web',
      eventId: '',
      tab: 'overview',
    },
  );
});

test('detailMatchesRow finds the selected row again after a rebuild', () => {
  const sel = h.detailSelection(h.DETAIL_VIEW.stacks, { stack: 'web' }, h.DETAIL_TAB.overview);
  assert.equal(h.detailMatchesRow(sel, { stack: 'web' }), true);
  assert.equal(h.detailMatchesRow(sel, { stack: 'db' }), false);
  assert.equal(h.detailMatchesRow(sel, { stack: 'web', host: 'b' }), false);
  const peer = h.detailSelection(
    h.DETAIL_VIEW.stacks,
    { stack: 'web', host: 'b' },
    h.DETAIL_TAB.overview,
  );
  assert.equal(h.detailMatchesRow(peer, { stack: 'web', host: 'b' }), true);
  const dep = h.detailSelection(
    h.DETAIL_VIEW.deploys,
    { stack: 'web', eventId: '7' },
    h.DETAIL_TAB.deploy,
  );
  assert.equal(h.detailMatchesRow(dep, { stack: 'web', eventId: '7' }), true);
  assert.equal(h.detailMatchesRow(dep, { stack: 'web', eventId: '8' }), false);
  assert.equal(h.detailMatchesRow(null, { stack: 'web' }), false);
});

test('stackDeepLink names a local or peer stack and its tab', () => {
  assert.equal(h.stackDeepLink({ host: '', stack: 'web' }), '#stacks/web');
  assert.equal(
    h.stackDeepLink({ host: 'nuc', stack: 'web', tab: 'history' }),
    '#stacks/nuc/web?tab=history',
  );
  assert.equal(h.stackDeepLink({ host: '', stack: 'a b/c' }), '#stacks/a%20b%2Fc');
});

test('parseStackDeepLink reads back what stackDeepLink writes', () => {
  const links = [
    { host: '', stack: 'web', tab: '' },
    { host: 'nuc', stack: 'web', tab: '' },
    { host: '', stack: 'web', tab: 'containers' },
    { host: 'host-b', stack: 'a b/c', tab: 'setup' },
    { host: '', stack: 'web', tab: 'logs' },
  ];
  for (const link of links) assert.deepEqual(h.parseStackDeepLink(h.stackDeepLink(link)), link);
});

test('parseStackDeepLink rejects any other hash', () => {
  for (const hash of [
    '',
    '#',
    '#stacks',
    '#stacks/',
    '#deploys/web',
    '#stacks/a/b/c',
    '#stacks/%E0%A4%A',
    'stacks/web',
  ]) {
    assert.equal(h.parseStackDeepLink(hash), null, hash);
  }
  assert.equal(h.parseStackDeepLink(undefined), null);
});

test('stackDefaultTab opens where the row needs attention', () => {
  const cases = [
    [{ name: 'a', disabled: true, last_status: 'success' }, 'setup'],
    [{ name: 'a' }, 'setup'],
    [{ name: 'a', last_status: 'success', held: { status: 'failed' } }, 'history'],
    [{ name: 'a', last_status: 'failed' }, 'history'],
    [{ name: 'a', last_status: 'rolled_back' }, 'history'],
    [{ name: 'a', last_status: 'healed' }, 'history'],
    [{ name: 'a', last_status: 'success' }, 'containers'],
  ];
  for (const [entry, want] of cases) {
    assert.equal(h.stackDefaultTab(entry), want, JSON.stringify(entry));
    assert.equal(h.STACK_TAB[want], want);
  }
});

const svc = (name, state, health, extra) =>
  Object.assign({ name, state, health: health || '' }, extra);

test('stackTabs is always the same four, red where containers or history hold a problem', () => {
  const entry = { name: 'a', last_status: 'success', watched: ['a/.env'] };
  const health = { services: [svc('web', 'running'), svc('db', 'running', 'unhealthy')] };
  assert.deepEqual(h.stackTabs(entry, health), [
    { id: 'containers', label: 'Containers', count: 2, bad: true },
    { id: 'history', label: 'History', count: null, bad: false },
    { id: 'logs', label: 'Logs', count: null, bad: false },
    { id: 'setup', label: 'Setup', count: null, bad: false },
  ]);
});

test('stackTabs keeps all four without health and marks a held stack\u2019s history', () => {
  const tabs = h.stackTabs({ name: 'a', last_status: 'failed', held: { status: 'failed' } }, null);
  assert.deepEqual(
    tabs.map((t) => [t.id, t.count, t.bad]),
    [
      ['containers', null, false],
      ['history', null, true],
      ['logs', null, false],
      ['setup', null, false],
    ],
  );
});

test('deployFailure: splits the stage off and drops the exit status', () => {
  const f = h.deployFailure(
    'docker compose up: exit status 1: Error response from daemon: port is already allocated',
  );
  assert.equal(f.phase, 'docker compose up');
  assert.equal(f.cause, 'Error response from daemon: port is already allocated');
  assert.equal(f.beforeStart, false);
  assert.equal(f.rollback, '');
});

test('deployFailure: pull, build, pre_deploy and a bare rollout fail before start', () => {
  for (const [err, phase] of [
    ['docker compose pull: exit status 1: manifest unknown', 'docker compose pull'],
    ['docker compose build: exit status 1: E: Unable to locate package', 'docker compose build'],
    ['pre_deploy hook 2 ("./migrate.sh"): exit status 3', 'pre_deploy hook 2 ("./migrate.sh")'],
    ['rollout: compose file could not be parsed', 'rollout'],
  ]) {
    const f = h.deployFailure(err);
    assert.equal(f.phase, phase, err);
    assert.equal(f.beforeStart, true, err);
  }
});

test('deployFailure: a stage alone keeps its exit status as the cause', () => {
  assert.equal(h.deployFailure('health check: exit status 1').cause, 'exit status 1');
});

test('deployFailure: reads the rollback outcome off the suffix', () => {
  const ok = h.deployFailure('health check: probe returned 503 (rolled back to previous version)');
  assert.equal(ok.phase, 'health check');
  assert.equal(ok.cause, 'probe returned 503');
  assert.equal(ok.rollback, 'ok');
  const bad = h.deployFailure(
    'rollout web: timeout (restored version did not come up healthy: exit status 1 (rolled back but still unhealthy))',
  );
  assert.equal(bad.phase, 'rollout web');
  assert.equal(bad.cause, 'timeout');
  assert.equal(bad.rollback, 'unhealthy');
  assert.equal(bad.restored, 'restored version did not come up healthy: exit status 1');
  const failed = h.deployFailure(
    'post_deploy hook: exit status 2 (rollback also failed: no previous commit available for rollback)',
  );
  assert.equal(failed.phase, 'post_deploy hook');
  assert.equal(failed.cause, 'exit status 2');
  assert.equal(failed.rollback, 'failed');
  assert.equal(failed.restored, 'no previous commit available for rollback');
});

test('deployFailure: an unknown format is all cause', () => {
  const f = h.deployFailure('something odd');
  assert.equal(f.phase, '');
  assert.equal(f.cause, 'something odd');
});

test('deployVerdict: a success or a running deploy needs no verdict', () => {
  assert.deepEqual(h.deployVerdict({ status: 'success' }), []);
  assert.deepEqual(h.deployVerdict({ status: 'deploying' }), []);
  assert.deepEqual(h.deployVerdict({ status: 'skipped' }), []);
});

test('deployVerdict: a retry after a rollback names the rollback it supersedes', () => {
  const v = h.deployVerdict({ status: 'success', follows_rollback: true, rollback_event_id: 42 });
  assert.equal(v.length, 1);
  assert.equal(v[0].kind, 'after_rollback');
  assert.equal(v[0].tone, 'rollback');
  assert.equal(v[0].head, 'Retry after a rollback.');
  assert.deepEqual(v[0].action, { kind: 'rollback', id: '42' });
  const evicted = h.deployVerdict({ status: 'success', follows_rollback: true });
  assert.deepEqual(evicted[0].action, { kind: 'rollback', id: '' });
});

test('deployVerdict: a failure after start names phase and cause and says it is held', () => {
  const v = h.deployVerdict({
    status: 'failed',
    error: 'docker compose up: exit status 1: port is already allocated',
  });
  assert.equal(v.length, 1);
  assert.equal(v[0].tone, 'danger');
  assert.equal(v[0].head, 'Failed at docker compose up.');
  assert.equal(v[0].text, 'port is already allocated');
  assert.match(v[0].sub, /left running/);
  assert.match(v[0].sub, /held/);
  assert.match(v[0].sub, /retry/);
  assert.equal(v[0].action, null);
});

const HELD_FAIL = { status: 'failed', error: 'docker compose up: exit status 1: boom' };

test('deployVerdict: an active hold carries the retry action', () => {
  const v = h.deployVerdict(HELD_FAIL, { hold: h.HOLD.active });
  assert.deepEqual(v[0].action, { kind: 'retry' });
  assert.match(v[0].sub, /retry/);
});

test('deployVerdict: a released hold drops the sentence and the action', () => {
  const v = h.deployVerdict(HELD_FAIL, { hold: h.HOLD.released });
  assert.equal(v[0].action, null);
  assert.doesNotMatch(v[0].sub || '', /retry|held/);
});

test('deployVerdict: an unknown hold keeps the sentence and shows no button', () => {
  const v = h.deployVerdict(HELD_FAIL, {});
  assert.match(v[0].sub, /retry/);
  assert.equal(v[0].action, null);
});

test('deployVerdict: a failure with no deploy stage claims no hold', () => {
  const v = h.deployVerdict({
    stack: '_config',
    status: 'failed',
    error: 'skipper.yaml at stacks_base_dir is no longer read',
  });
  assert.equal(v[0].head, 'Failed.');
  assert.equal(v[0].text, 'skipper.yaml at stacks_base_dir is no longer read');
  assert.equal(v[0].sub, '');
});

test('deployVerdict: a failure before start says nothing was touched and it retries', () => {
  const v = h.deployVerdict({
    status: 'failed',
    error: 'docker compose pull: exit status 1: manifest unknown',
  });
  assert.equal(v[0].head, 'Failed at docker compose pull.');
  assert.equal(v[0].text, 'manifest unknown');
  assert.match(v[0].sub, /Nothing was touched/);
  assert.doesNotMatch(v[0].sub, /left running/);
});

test('deployVerdict: a failed rollback says so', () => {
  const v = h.deployVerdict({
    status: 'failed',
    error:
      'health check: timeout (rollback also failed: no previous commit available for rollback)',
  });
  assert.match(v[0].sub, /rollback failed too: no previous commit/);
});

test('deployVerdict: a rollback names its target and says the change is held', () => {
  const v = h.deployVerdict({
    status: 'rolled_back',
    error: 'health check: probe returned 503 (rolled back to previous version)',
    image_changes: [{ service: 'web', old: 'nginx:1.25', new: 'nginx:1.26' }],
  });
  assert.equal(v[0].tone, 'rollback');
  assert.equal(v[0].head, 'Rolled back to web 1.25.');
  assert.equal(v[0].text, 'health check failed: probe returned 503');
  assert.match(v[0].sub, /previous version is running/);
  assert.match(v[0].sub, /held/);
});

test('deployVerdict: a rollback without one image change targets the previous version', () => {
  const v = h.deployVerdict({
    status: 'rolled_back',
    error: 'docker compose up: exit status 1 (rolled back to previous version)',
  });
  assert.equal(v[0].head, 'Rolled back to the previous version.');
});

test('deployVerdict: an unhealthy rollback is danger and names the restored failure', () => {
  const v = h.deployVerdict({
    status: 'rolled_back_unhealthy',
    error:
      'health check: timeout (restored version did not come up healthy: exit status 1 (rolled back but still unhealthy))',
  });
  assert.equal(v[0].tone, 'danger');
  assert.match(v[0].head, /restored version is unhealthy/);
  assert.equal(v[0].text, 'health check failed: timeout');
  assert.match(v[0].sub, /restored version did not come up healthy: exit status 1/);
  assert.match(v[0].sub, /held/);
});

test('deployVerdict: a blocked deploy names the stack that blocks it', () => {
  const v = h.deployVerdict({ status: 'blocked', error: 'dependency db failed this run' });
  assert.equal(v[0].tone, 'warn');
  assert.equal(v[0].head, 'Not deployed.');
  assert.equal(v[0].text, 'It depends on db, which failed in this run.');
  assert.match(v[0].sub, /once db succeeds/);
});

test('deployVerdict: a queued change says autosync is paused, per stack or globally', () => {
  const stack = h.deployVerdict({ status: 'queued' }, { queueReason: 'stack' });
  assert.equal(stack[0].tone, 'muted');
  assert.equal(stack[0].head, 'Waiting.');
  assert.equal(stack[0].text, 'Autosync is paused for this stack.');
  assert.match(stack[0].sub, /Resume autosync/);
  const global = h.deployVerdict({ status: 'queued' }, { queueReason: 'global' });
  assert.equal(global[0].text, 'Autosync is paused for every stack.');
  assert.equal(h.deployVerdict({ status: 'queued' })[0].text, 'Autosync is paused.');
});

test('deployVerdict: a heal names the drift and says there is no diff', () => {
  const v = h.deployVerdict({
    status: 'healed',
    heal_drift: [
      { name: 'web', status: 'exited' },
      { name: 'db', status: 'missing' },
    ],
  });
  assert.equal(v[0].tone, 'muted');
  assert.equal(v[0].head, 'Self-heal restarted web (exited), db (missing).');
  assert.equal(v[0].text, 'No git change, so there is no diff.');
});

test('deployVerdict: an exhausted heal is danger', () => {
  const v = h.deployVerdict({
    status: 'heal_exhausted',
    heal_drift: [{ name: 'web', status: 'exited' }],
  });
  assert.equal(v[0].tone, 'danger');
  assert.equal(v[0].head, 'Self-heal gave up.');
  assert.match(v[0].text, /web \(exited\)/);
});

test('deployVerdict: a repeated outcome adds a muted ×N since line', () => {
  const v = h.deployVerdict({
    status: 'failed',
    error: 'docker compose up: exit status 1',
    repeat_count: 4,
    first_seen: '2026-11-01T10:00:00Z',
    timestamp: '2026-11-02T10:00:00Z',
  });
  assert.equal(v.length, 2);
  assert.equal(v[1].kind, 'repeat');
  assert.equal(v[1].tone, 'muted');
  assert.equal(v[1].head, '×4');
  assert.equal(v[1].text, 'since ' + h.fullTime('2026-11-01T10:00:00Z') + '.');
  const once = h.deployVerdict({ status: 'failed', error: 'x', repeat_count: 1 });
  assert.equal(once.length, 1);
});

test('deployTabs: changes, output for a failure, commits only beyond one', () => {
  const evt = {
    status: 'failed',
    error: 'docker compose up: exit status 1',
    has_diffs: true,
    changed_files: ['a/docker-compose.yml', 'a/.env'],
  };
  assert.deepEqual(h.deployTabs(evt, { commits: 1 }), [
    { id: 'changes', label: 'Changes', count: 2, bad: false },
    { id: 'output', label: 'Output', count: null, bad: true },
  ]);
  const three = h.deployTabs(evt, { commits: 3 });
  assert.deepEqual(three[2], { id: 'commits', label: 'Commits', count: 3, bad: false });
});

test('deployTabs: a peer record counts its changed files as a number', () => {
  assert.deepEqual(h.deployTabs({ status: 'success', changed_files: 3 }, {}), [
    { id: 'changes', label: 'Changes', count: 3, bad: false },
  ]);
});

test('deployTabs: a heal shows Drift instead of Changes', () => {
  const tabs = h.deployTabs(
    { status: 'healed', heal_drift: [{ name: 'web', status: 'exited' }] },
    {},
  );
  assert.deepEqual(tabs, [{ id: 'drift', label: 'Drift', count: 1, bad: false }]);
});

test('deployTabs: no diffs and no error means no tabs', () => {
  assert.deepEqual(h.deployTabs({ status: 'success' }, {}), []);
  assert.deepEqual(
    h.deployTabs({ status: 'blocked', error: 'dependency db failed this run' }, {}),
    [],
  );
});

test('diffStat counts added and removed lines, not the file headers', () => {
  const diff = '--- a/x\n+++ b/x\n@@ -1,2 +1,2 @@\n-old\n+new\n+more\n same';
  assert.deepEqual(h.diffStat(diff), { add: 2, del: 1 });
  assert.deepEqual(h.diffStat(''), { add: 0, del: 0 });
});

test('deployRowCause: a failure names its stage and condensed cause', () => {
  const err = 'docker compose up: exit status 1: port is already allocated';
  assert.equal(
    h.deployRowCause('failed', err),
    'docker compose up failed: port is already allocated',
  );
  assert.equal(
    h.deployRowCause(
      'rolled_back',
      'health check: probe returned 503 (rolled back to previous version)',
    ),
    'health check failed: probe returned 503',
  );
  assert.equal(
    h.deployRowCause('rolled_back_unhealthy', 'health check: exit status 1'),
    'health check failed: exit status 1',
  );
  assert.equal(h.deployRowCause('failed', ''), '');
});

test('deployRowCause: a blocked row names the dependency', () => {
  assert.equal(h.deployRowCause('blocked', 'dependency db failed this run'), 'blocked by db');
  assert.equal(h.deployRowCause('blocked', '', 'blocked by db'), 'blocked by db');
  assert.equal(h.deployRowCause('blocked', ''), 'blocked');
});

test('deployRowCause: a queued row says autosync is paused, and where', () => {
  assert.equal(h.deployRowCause('queued', '', 'stack'), 'autosync paused for this stack');
  assert.equal(h.deployRowCause('queued', '', 'global'), 'autosync paused for every stack');
  assert.equal(h.deployRowCause('queued', ''), 'autosync paused');
});

test('deployRowCause: every other outcome has no cause line', () => {
  for (const s of ['success', 'deploying', 'healed', 'heal_exhausted', 'skipped', 'removed']) {
    assert.equal(h.deployRowCause(s, 'boom'), '', s);
  }
});

function drow(stack, status, extra) {
  return Object.assign(
    { stack, host: 'h', status, kind: 'image', key: stack + status, open: false },
    extra || {},
  );
}

test('foldDeployRows folds six routine deploys of one stack into a lead plus one run', () => {
  const rows = [];
  for (let i = 0; i < 6; i++) rows.push(drow('gitea', 'success', { key: 'g' + i }));
  const runs = h.foldDeployRows(rows);
  assert.equal(runs.length, 1);
  assert.equal(runs[0].lead, 0);
  assert.deepEqual(runs[0].members, [1, 2, 3, 4, 5]);
  assert.equal(runs[0].key, 'g5'); // the oldest member keys the run
  assert.equal(runs[0].expanded, false);
});

test('foldDeployRows leaves a run below the threshold alone', () => {
  const rows = [];
  for (let i = 0; i < h.AUDIT_FOLD_MIN - 1; i++) rows.push(drow('gitea', 'success'));
  assert.deepEqual(h.foldDeployRows(rows), []);
});

test('foldDeployRows breaks the run at a failure, another stack, status, host or kind', () => {
  for (const breaker of [
    drow('gitea', 'failed'),
    drow('other', 'success'),
    drow('gitea', 'healed'),
    drow('gitea', 'success', { host: 'peer' }),
    drow('gitea', 'success', { kind: 'files' }),
  ]) {
    const rows = [
      drow('gitea', 'success'),
      drow('gitea', 'success'),
      breaker,
      drow('gitea', 'success'),
    ];
    assert.deepEqual(
      h.foldDeployRows(rows),
      [],
      breaker.status + breaker.stack + breaker.host + breaker.kind,
    );
  }
});

test('foldDeployRows never folds failures, rollbacks, blocked or queued rows', () => {
  for (const status of [
    'failed',
    'rolled_back',
    'rolled_back_unhealthy',
    'blocked',
    'queued',
    'deploying',
  ]) {
    const rows = [drow('s', status), drow('s', status), drow('s', status), drow('s', status)];
    assert.deepEqual(h.foldDeployRows(rows), [], status);
  }
});

test('foldDeployRows sees only the rows the caller kept, so a filter acts before the fold', () => {
  const all = [
    drow('g', 'success'),
    drow('g', 'success'),
    drow('g', 'failed'),
    drow('g', 'success'),
  ];
  assert.deepEqual(h.foldDeployRows(all), []);
  const visible = all.filter((r) => r.status === 'success');
  assert.equal(h.foldDeployRows(visible).length, 1);
});

test('foldDeployRows reports a run expanded for an open detail or a remembered key', () => {
  const rows = [
    drow('g', 'success', { key: 'a' }),
    drow('g', 'success', { key: 'b' }),
    drow('g', 'success', { key: 'c' }),
  ];
  assert.equal(h.foldDeployRows(rows, new Set(['c']))[0].expanded, true);
  rows[1].open = true;
  assert.equal(h.foldDeployRows(rows)[0].expanded, true);
});

test('deployFoldLabel names count, noun, stack and span', () => {
  const now = new Date(2026, 10, 18, 12, 0).getTime();
  const label = h.deployFoldLabel(
    5,
    'success',
    'gitea',
    new Date(2026, 10, 18, 9, 0).toISOString(),
    new Date(2026, 10, 18, 11, 0).toISOString(),
    now,
  );
  assert.match(label, /^↻ 5 more successful deploys of gitea · .+ – .+$/);
});

test('deployDayLabel names Today, Yesterday, then the date, in local time across midnight', () => {
  const now = new Date(2026, 10, 18, 0, 5).getTime(); // just after midnight
  const at = (d, hh, mm) => new Date(2026, 10, d, hh, mm).toISOString();
  assert.equal(h.deployDayLabel(at(18, 0, 1), now), 'Today');
  assert.equal(h.deployDayLabel(at(17, 23, 59), now), 'Yesterday');
  assert.equal(h.deployDayLabel(at(16, 23, 59), now), '16 Nov');
  assert.equal(h.deployDayLabel(new Date(2025, 11, 31, 10, 0).toISOString(), now), '31 Dec 2025');
  assert.notEqual(h.deployDayKey(at(17, 23, 59)), h.deployDayKey(at(18, 0, 1)));
});

test('retryRefusalText names why a retry was refused, the server reason first', () => {
  const plain = 'text/plain; charset=utf-8';
  assert.equal(
    h.retryRefusalText(409, plain, 'stack web has no held change to retry\n'),
    'Retry refused: stack web has no held change to retry.',
  );
  assert.equal(h.retryRefusalText(403, plain, '  '), 'Retry refused (HTTP 403).');
  assert.equal(
    h.retryRefusalText(502, 'text/html', '<html><body>Bad Gateway</body></html>'),
    'Retry refused (HTTP 502).',
    'an HTML error page is not a reason',
  );
  assert.equal(
    h.retryRefusalText(0, '', ''),
    "Retry didn't reach the server. Check the connection and try again.",
  );
});

test('tabKeyIndex moves along the tab strip and wraps at both ends', () => {
  assert.equal(h.tabKeyIndex('ArrowRight', 0, 3), 1);
  assert.equal(h.tabKeyIndex('ArrowRight', 2, 3), 0);
  assert.equal(h.tabKeyIndex('ArrowLeft', 0, 3), 2);
  assert.equal(h.tabKeyIndex('ArrowLeft', 2, 3), 1);
  assert.equal(h.tabKeyIndex('Home', 2, 3), 0);
  assert.equal(h.tabKeyIndex('End', 0, 3), 2);
});

test('tabKeyIndex ignores every other key and a tab outside the strip', () => {
  assert.equal(h.tabKeyIndex('Enter', 0, 3), -1);
  assert.equal(h.tabKeyIndex('ArrowDown', 0, 3), -1);
  assert.equal(h.tabKeyIndex('ArrowRight', -1, 3), -1);
});

test('STATUS mirrors the events.Status constants and is frozen', () => {
  const src = fs.readFileSync(path.join(__dirname, '../../events/events.go'), 'utf8');
  const goValues = [...src.matchAll(/^\s*Status\w+\s+Status = "(\w+)"/gm)].map((m) => m[1]);
  assert.deepEqual(Object.values(h.STATUS).sort(), goValues.sort());
  assert.ok(Object.isFrozen(h.STATUS));
});

test('createStore: a throwing storage falls back to memory instead of throwing', () => {
  const boom = () => {
    throw new Error('SecurityError');
  };
  const throwing = { getItem: boom, setItem: boom, removeItem: boom };
  for (const getStorage of [() => throwing, boom, () => null]) {
    const s = h.createStore(getStorage);
    assert.equal(s.get('k'), null);
    s.set('k', 'v');
    assert.equal(s.get('k'), 'v');
    s.set('n', 5);
    assert.equal(s.get('n'), '5');
    s.remove('k');
    assert.equal(s.get('k'), null);
  }
});

test('createStore: delegates to a working storage and a removal hides a stored value', () => {
  const data = new Map([['a', '1']]);
  const backing = {
    getItem: (k) => (data.has(k) ? data.get(k) : null),
    setItem: (k, v) => data.set(k, v),
    removeItem: (k) => data.delete(k),
  };
  const s = h.createStore(() => backing);
  assert.equal(s.get('a'), '1');
  s.set('b', 'x');
  assert.equal(data.get('b'), 'x');
  s.remove('a');
  assert.equal(data.has('a'), false);
  assert.equal(s.get('a'), null);
});

test('createStore: a refused write still reads back within the session', () => {
  const backing = {
    getItem: () => 'stale',
    setItem: () => {
      throw new Error('QuotaExceededError');
    },
    removeItem: () => {},
  };
  const s = h.createStore(() => backing);
  assert.equal(s.get('k'), 'stale');
  s.set('k', 'fresh');
  assert.equal(s.get('k'), 'fresh');
});

test('rowKeyIndex steps one row, stops at the ends and jumps with Home/End', () => {
  assert.equal(h.rowKeyIndex('ArrowDown', 0, 3), 1);
  assert.equal(h.rowKeyIndex('ArrowUp', 2, 3), 1);
  assert.equal(h.rowKeyIndex('ArrowDown', 2, 3), 2);
  assert.equal(h.rowKeyIndex('ArrowUp', 0, 3), 0);
  assert.equal(h.rowKeyIndex('Home', 2, 3), 0);
  assert.equal(h.rowKeyIndex('End', 0, 3), 2);
});

test('rowKeyIndex ignores other keys, an empty list and a row outside it', () => {
  assert.equal(h.rowKeyIndex('Enter', 0, 3), -1);
  assert.equal(h.rowKeyIndex('ArrowDown', 0, 0), -1);
  assert.equal(h.rowKeyIndex('ArrowDown', -1, 3), -1);
  assert.equal(h.rowKeyIndex('ArrowDown', 3, 3), -1);
});

test('httpURL lets only http(s) through', () => {
  assert.equal(h.httpURL('http://host-b:8001'), 'http://host-b:8001');
  assert.equal(h.httpURL('HTTPS://host-b'), 'HTTPS://host-b');
  assert.equal(h.httpURL('javascript:alert(1)'), '');
  assert.equal(h.httpURL('ftp://host-b'), '');
  assert.equal(h.httpURL(''), '');
  assert.equal(h.httpURL(null), '');
});

test('matchRanges finds every case-insensitive hit and escapes the query', () => {
  assert.deepEqual(h.matchRanges('Error: error', 'ERROR'), [
    { start: 0, end: 5 },
    { start: 7, end: 12 },
  ]);
  assert.deepEqual(h.matchRanges('a.c abc', 'a.c'), [{ start: 0, end: 3 }]);
  assert.deepEqual(h.matchRanges('x', ''), []);
  assert.deepEqual(h.matchRanges('nothing', 'zzz'), []);
});

test('matchRanges keeps indices right where lowercasing changes the length', () => {
  // 'İ'.toLowerCase() is two code units, which shifted every later index.
  assert.deepEqual(h.matchRanges('İİ error', 'error'), [{ start: 3, end: 8 }]);
});

test('the header labels are human words in sentence case (design concept Q1)', () => {
  const html = fs.readFileSync(path.join(__dirname, 'index.html'), 'utf8');
  const word = (id) => {
    const m = html.match(
      new RegExp('id="' + id + '"[\\s\\S]*?class="(?:hdr-word|vo-name)">([^<]*)</span>'),
    );
    assert.ok(m, id);
    return m[1];
  };
  assert.equal(word('hosts-btn'), 'Hosts');
  assert.equal(word('stack-search-btn'), 'Find');
  assert.equal(word('more-btn'), 'More');
  assert.equal(word('autosync-btn'), 'Autosync');
});

test('autosyncRowState: no state before a snapshot, the global switch, the waiting count', () => {
  assert.equal(h.autosyncRowState(null, 0), '');
  assert.equal(h.autosyncRowState(undefined, 3), '');
  assert.equal(h.autosyncRowState({ global: true }, 0), 'On');
  assert.equal(h.autosyncRowState({ global: true }, 1), 'On · 1 waiting');
  assert.equal(h.autosyncRowState({ global: false }, 0), 'Paused');
  assert.equal(h.autosyncRowState({ global: false }, 12), 'Paused · 12 waiting');
});

test('appearanceRow names the other scheme and the one in use', () => {
  assert.deepEqual(h.appearanceRow(true), { label: 'Dark appearance', state: 'Now: light' });
  assert.deepEqual(h.appearanceRow(false), { label: 'Light appearance', state: 'Now: dark' });
});

test('exactTimesState shows the newest time in the chosen form, or the state alone', () => {
  const ts = new Date(Date.now() - 2 * 86400 * 1000).toISOString();
  assert.equal(h.exactTimesState(false, ts), 'Off: 2d ago');
  assert.equal(h.exactTimesState(true, ts), 'On: ' + h.timeLabelPair(ts, true).text);
  assert.equal(h.exactTimesState(false, ''), 'Off');
  assert.equal(h.exactTimesState(true, ''), 'On');
});

test('the retry button shows one progress form, capitalised', () => {
  assert.equal(h.RETRY_BUSY_LABEL, 'Retrying…');
});

// Notice bar (S10, P7): at most one global notice, priority Update > Theme; the next one shows after a dismiss.
test('activeNotice picks the highest-priority due notice, or none', () => {
  assert.deepEqual(h.NOTICE_PRIORITY, ['update', 'whatsnew', 'theme']);
  assert.equal(h.activeNotice({}), 'none');
  assert.equal(h.activeNotice({ tour: true }), 'none');
  assert.equal(h.activeNotice({ theme: true }), 'theme');
  assert.equal(h.activeNotice({ theme: true, update: true }), 'update');
  assert.equal(h.activeNotice({ update: false, theme: true }), 'theme');
  assert.equal(h.activeNotice({ whatsnew: true, theme: true }), 'whatsnew');
  assert.equal(h.activeNotice({ whatsnew: true, update: true }), 'update');
  assert.equal(h.activeNotice({ bogus: true }), 'none');
});

test('every registry icon is <group>-<meaning> on a 24 viewBox, stroke 2, aria-hidden', () => {
  const names = Object.keys(h.ICONS);
  assert.ok(names.length >= 28, 'the registry is not empty');
  for (const name of names) {
    assert.match(name, /^[a-z]+-[a-z_]+$/, `${name} is <group>-<meaning>`);
    const svg = h.iconHTML(name);
    assert.match(
      svg,
      /^<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">/,
      name,
    );
    assert.match(svg, /<\/svg>$/, name);
  }
});

test('iconHTML puts the class on the svg and renders nothing for an unknown name', () => {
  assert.match(
    h.iconHTML('status-success', 'badge-ico'),
    /^<svg class="badge-ico" viewBox="0 0 24 24"/,
  );
  assert.equal(h.iconHTML('status-nope'), '');
  assert.equal(h.iconHTML(undefined), '');
});

test('the registry is the only place an <svg is written in the app scripts', () => {
  const left = [];
  for (const f of fs.readdirSync(__dirname)) {
    if (!/^app-.*\.js$/.test(f) || f.endsWith('.test.js') || f === 'app-helpers.js') continue;
    if (/<svg/.test(fs.readFileSync(path.join(__dirname, f), 'utf8'))) left.push(f);
  }
  assert.deepEqual(left, []);
});

test('deployMatchesQuery matches the stack name or a commit id prefix', () => {
  const sha = 'a1b2c3d4e5f6a7b8c9d0a1b2c3d4e5f6a7b8c9d0';
  const cases = [
    ['empty query', 'web', sha, '', true],
    ['name hit', 'Web-App', sha, 'web', true],
    ['name miss', 'web', sha, 'gitea', false],
    ['4-character prefix hit', 'web', sha, 'a1b2', true],
    ['3 hex characters not in the name', 'web', sha, 'a1b', false],
    ['hex string in the middle of the commit', 'web', sha, 'c3d4', false],
    ['non-hex character', 'web', sha, 'a1bz', false],
    ['upper-case query', 'web', sha, 'A1B2C3D', true],
    ['upper-case name hit', 'web', sha, 'WEB', true],
    ['missing commit', 'web', undefined, 'a1b2', false],
    ['missing commit, name hit', 'web', undefined, 'web', true],
  ];
  for (const [label, stack, commit, q, want] of cases) {
    assert.equal(h.deployMatchesQuery(stack, commit, q), want, label);
  }
});

describe('retryConfirm', () => {
  const commit = '0123456789abcdef';
  const held = { commit };
  const hooks = { pre_deploy: ['./backup.sh'] };
  const noHook =
    'Nothing runs before the deploy: this stack has no pre_deploy hook, so no backup is taken.';
  const oneHook = 'Before the deploy this runs: ./backup.sh';
  const last = 'It cannot be undone from here. To go back, revert the commit in Git.';
  const lead = 'skipper deploys commit 0123456 to web again, exactly as it is in Git.';

  test('rollback always puts the old version back', () => {
    assert.deepEqual(h.retryConfirm({ name: 'web', held, hooks, rollback: 'always' }, ''), {
      title: 'Retry web once?',
      lead,
      points: [
        oneHook,
        'If it fails again, skipper puts the old version back and holds the change again.',
        last,
      ],
      okLabel: 'Retry once',
    });
  });

  test('rollback never leaves the new version running', () => {
    assert.deepEqual(h.retryConfirm({ name: 'web', held, hooks, rollback: 'never' }, '').points, [
      oneHook,
      'If it fails again, the new version stays running. skipper does not roll this stack back.',
      last,
    ]);
  });

  test('rollback patch_only names the condition', () => {
    assert.deepEqual(
      h.retryConfirm({ name: 'web', held, hooks, rollback: 'patch_only' }, '').points,
      [
        oneHook,
        'If it fails again, skipper puts the old version back only if the change is a patch update; otherwise the new version stays running. Either way the change is held again.',
        last,
      ],
    );
  });

  test('a missing or unknown rollback drops the point', () => {
    for (const rollback of [undefined, '', 'sometimes', 'toString']) {
      assert.deepEqual(h.retryConfirm({ name: 'web', held, hooks, rollback }, '').points, [
        oneHook,
        last,
      ]);
    }
  });

  test('a change that failed before it started promises no rollback under any policy', () => {
    const point =
      'If it fails before it starts again, nothing changes; after the third failed attempt the change is held.';
    const backoff = { commit, attempts: 1, retry_at: '2026-12-23T12:00:00Z' };
    for (const h2 of [backoff, { commit, attempts: 3 }]) {
      for (const rollback of ['always', 'never', 'patch_only', undefined]) {
        assert.deepEqual(h.retryConfirm({ name: 'web', held: h2, hooks, rollback }, '').points, [
          oneHook,
          point,
          last,
        ]);
      }
    }
  });

  test('three hooks name the first and count the rest', () => {
    const entry = { name: 'web', held, hooks: { pre_deploy: ['./backup.sh', 'b', 'c'] } };
    assert.equal(
      h.retryConfirm(entry, '').points[0],
      'Before the deploy this runs: ./backup.sh and 2 more',
    );
  });

  test('without pre_deploy hooks it says no backup is taken', () => {
    for (const hk of [undefined, {}, { pre_deploy: [] }, { post_deploy: ['x'] }]) {
      assert.equal(h.retryConfirm({ name: 'web', held, hooks: hk }, '').points[0], noHook);
    }
  });

  test('a host is named in the lead', () => {
    assert.equal(
      h.retryConfirm({ name: 'web', held }, 'nuc').lead,
      'skipper deploys commit 0123456 to web on nuc again, exactly as it is in Git.',
    );
  });

  test('without a held commit the lead names only the stack', () => {
    for (const entry of [{ name: 'web' }, { name: 'web', held: {} }]) {
      assert.equal(
        h.retryConfirm(entry, '').lead,
        'skipper deploys web again, exactly as it is in Git.',
      );
    }
    assert.equal(
      h.retryConfirm({ name: 'web' }, 'nuc').lead,
      'skipper deploys web on nuc again, exactly as it is in Git.',
    );
  });
});

describe('resumeStackConfirm', () => {
  const pending = { position: 1, stack: 'web', changed_files: ['docker-compose.yml'] };
  const hooks = { pre_deploy: ['./backup.sh'] };
  const oneHook = 'Before the deploy this runs: ./backup.sh';
  const noHook =
    'Nothing runs before the deploy: this stack has no pre_deploy hook, so no backup is taken.';
  const last = 'It cannot be undone from here. To go back, revert the commit in Git.';
  const rollbackPoints = {
    always: 'If it fails again, skipper puts the old version back and holds the change again.',
    never:
      'If it fails again, the new version stays running. skipper does not roll this stack back.',
    patch_only:
      'If it fails again, skipper puts the old version back only if the change is a patch update; otherwise the new version stays running. Either way the change is held again.',
  };

  test('the whole question for a stack with a hook', () => {
    assert.deepEqual(h.resumeStackConfirm({ name: 'web', hooks, rollback: 'always' }, pending), {
      title: 'Resume web?',
      lead: 'Its waiting change deploys at once.',
      points: [oneHook, rollbackPoints.always, last],
      okLabel: 'Resume and deploy',
    });
  });

  test('each rollback policy has its point, with and without a hook', () => {
    for (const [rollback, point] of Object.entries(rollbackPoints)) {
      assert.deepEqual(h.resumeStackConfirm({ name: 'web', hooks, rollback }, pending).points, [
        oneHook,
        point,
        last,
      ]);
      assert.deepEqual(h.resumeStackConfirm({ name: 'web', rollback }, pending).points, [
        noHook,
        point,
        last,
      ]);
    }
  });

  test('an unknown rollback drops the point', () => {
    for (const rollback of [undefined, '', 'toString']) {
      assert.deepEqual(h.resumeStackConfirm({ name: 'web', rollback }, pending).points, [
        noHook,
        last,
      ]);
    }
  });

  test('without a roster entry only the last point is left', () => {
    for (const entry of [undefined, null]) {
      assert.deepEqual(h.resumeStackConfirm(entry, pending), {
        title: 'Resume web?',
        lead: 'Its waiting change deploys at once.',
        points: [last],
        okLabel: 'Resume and deploy',
      });
    }
  });
});

// A log entry at a given second, so the oldest and newest of a run are distinguishable.
function logAt(second, msg, attrs, level = 'WARN') {
  return {
    id: second,
    time: `2026-07-28T10:00:${String(second).padStart(2, '0')}Z`,
    level,
    msg,
    attrs,
  };
}

test('sameLogLine ignores time and id, and the order of the attributes', () => {
  const a = logAt(1, 'webhook rejected', { stack: 'web', a: '1', b: '2' });
  assert.equal(
    h.sameLogLine(a, logAt(2, 'webhook rejected', { b: '2', a: '1', stack: 'web' })),
    true,
  );
  assert.equal(h.sameLogLine(logAt(1, 'x'), logAt(2, 'x', {})), true);
});

test('sameLogLine tells level, message, stack and attributes apart', () => {
  const a = logAt(1, 'x', { stack: 'web', a: '1' });
  assert.equal(h.sameLogLine(a, logAt(1, 'x', { stack: 'web', a: '1' }, 'ERROR')), false);
  assert.equal(h.sameLogLine(a, logAt(1, 'y', { stack: 'web', a: '1' })), false);
  assert.equal(h.sameLogLine(a, logAt(1, 'x', { stack: 'db', a: '1' })), false);
  assert.equal(h.sameLogLine(a, logAt(1, 'x', { a: '1' })), false);
  assert.equal(h.sameLogLine(a, logAt(1, 'x', { stack: 'web', a: '2' })), false);
});

test('foldLogLines folds nothing in an empty list or without a repeat', () => {
  assert.deepEqual(h.foldLogLines([]), []);
  const a = logAt(1, 'a');
  const b = logAt(2, 'b');
  assert.deepEqual(h.foldLogLines([a, b]), [
    { entry: a, count: 1, first: a.time },
    { entry: b, count: 1, first: b.time },
  ]);
});

test('foldLogLines shows a run as its newest entry with the oldest time', () => {
  const run = [logAt(1, 'a'), logAt(2, 'a'), logAt(3, 'a')];
  assert.deepEqual(h.foldLogLines(run), [{ entry: run[2], count: 3, first: run[0].time }]);
});

test('foldLogLines keeps separate runs apart and folds neighbours only', () => {
  const rows = h.foldLogLines([
    logAt(1, 'a'),
    logAt(2, 'a'),
    logAt(3, 'b'),
    logAt(4, 'b'),
    logAt(5, 'a'),
  ]);
  assert.deepEqual(
    rows.map((r) => [r.entry.msg, r.count]),
    [
      ['a', 2],
      ['b', 2],
      ['a', 1],
    ],
  );
});

test('foldLogLines never folds an outcome line', () => {
  const rows = h.foldLogLines([logAt(1, 'deploy failed'), logAt(2, 'deploy failed')]);
  assert.deepEqual(
    rows.map((r) => r.count),
    [1, 1],
  );
});

test('logWindowRows folds across hidden lines and keeps each hidden line as its own row', () => {
  const view = [logAt(1, 'a'), logAt(2, 'i', {}, 'INFO'), logAt(3, 'i', {}, 'INFO'), logAt(4, 'a')];
  const rows = h.logWindowRows(view, { sev: 'WARN', kinds: [], stacks: [] });
  assert.deepEqual(
    rows.map((r) => [r.entry.id, r.count]),
    [
      [2, 1],
      [3, 1],
      [4, 2],
    ],
  );
  assert.equal(rows[2].first, view[0].time);
  assert.deepEqual(h.logWindowRows([], { sev: 'ALL', kinds: [], stacks: [] }), []);
});

describe('pause all / resume all', () => {
  const later =
    'A banner stays on every page until you resume. The pause ends by itself when skipper restarts.';
  const running = 'A deploy that is running right now still finishes.';
  const noUndo = 'It cannot be undone from here. To go back, revert the commit in Git.';

  test('pauseAllConfirm without a host and without own switches', () => {
    assert.deepEqual(h.pauseAllConfirm('', 0), {
      title: 'Pause all deploys?',
      lead: 'Autosync goes off for every stack.',
      points: ['Pushes are still received and collected, but nothing deploys.', running, later],
      okLabel: 'Pause all',
    });
  });

  test('pauseAllConfirm names the host and the stacks that still deploy', () => {
    assert.deepEqual(h.pauseAllConfirm('nuc', 2), {
      title: 'Pause all deploys on nuc?',
      lead: 'Autosync goes off for every stack on nuc.',
      points: [
        'Pushes are still received and collected. Only stacks that are switched on by themselves (2) still deploy.',
        running,
        later,
      ],
      okLabel: 'Pause all',
    });
  });

  test('resumeAllConfirm with one waiting stack', () => {
    assert.deepEqual(h.resumeAllConfirm('', ['web']), {
      title: 'Resume all deploys?',
      lead: 'Autosync goes on again for every stack that is not paused by itself.',
      points: ['1 waiting change deploys at once: web.', noUndo],
      okLabel: 'Resume and deploy',
    });
  });

  test('resumeAllConfirm lists three stacks in the given order, with the host', () => {
    const q = h.resumeAllConfirm('nuc', ['_nixos', 'web', 'api']);
    assert.equal(q.title, 'Resume all deploys on nuc?');
    assert.equal(q.points[0], '3 waiting changes deploy at once: _nixos, web, api.');
  });

  test('resumeAllConfirm names five of five and counts the rest beyond', () => {
    const names = ['a', 'b', 'c', 'd', 'e', 'f', 'g'];
    assert.equal(
      h.resumeAllConfirm('', names.slice(0, 5)).points[0],
      '5 waiting changes deploy at once: a, b, c, d, e.',
    );
    assert.equal(
      h.resumeAllConfirm('', names).points[0],
      '7 waiting changes deploy at once: a, b, c, d, e and 2 more.',
    );
  });

  const snap = (global, globalConfig, overridden, stacks) => ({
    global,
    global_config: globalConfig,
    global_overridden: overridden,
    stacks,
  });
  const stack = (config, overridden, effective) => ({ name: 's', config, overridden, effective });

  test('ownOnCount counts what deploys during a global pause', () => {
    assert.equal(h.ownOnCount(null), 0);
    assert.equal(h.ownOnCount({ global: false }), 0);
    assert.equal(
      h.ownOnCount(
        snap(false, null, true, [
          stack(true, false, true),
          stack(null, true, true),
          stack(null, false, false),
          stack(false, false, false),
          stack(true, true, false),
          stack(null, false, true),
        ]),
      ),
      2,
    );
  });

  test('waitingForGlobal leaves out stacks paused by themselves', () => {
    const item = (name, reason) => ({ stack: name, reason });
    const stacks = [
      { name: 'cfg-off', config: false, overridden: false, effective: false },
      { name: 'ui-off', config: null, overridden: true, effective: false },
      { name: 'collapsed', config: null, overridden: false, effective: false },
      { name: 'plain', config: null, overridden: false, effective: false },
    ];
    const pending = [
      item('cfg-off', 'stack'),
      item('ui-off', 'global'),
      item('collapsed', 'stack'),
      item('plain', 'global'),
      item('unknown', 'global'),
    ];
    assert.deepEqual(h.waitingForGlobal(pending, stacks), ['collapsed', 'plain', 'unknown']);
    assert.deepEqual(h.waitingForGlobal(undefined, undefined), []);
  });

  test('waitingChanges adds the changes the roster names before the queue has them', () => {
    const entry = (name, kind) => ({ name, pending_change: kind ? { kind } : undefined });
    const queued = [{ stack: 'db' }];
    const roster = [
      entry('gitea', 'paused'),
      entry('db', 'paused'),
      entry('web', 'waiting'),
      entry('held', 'held'),
      entry('retrying', 'retrying'),
      entry('blocked', 'blocked'),
      entry('idle'),
    ];
    const names = (items) => items.map((it) => it.stack);
    assert.deepEqual(names(h.waitingChanges(queued, roster)), ['db', 'gitea', 'web']);
    assert.deepEqual(names(h.waitingChanges(queued, undefined)), ['db']);
    assert.deepEqual(names(h.waitingChanges(undefined, roster)), ['gitea', 'db', 'web']);
    assert.deepEqual(h.waitingChanges(undefined, []), []);
  });

  test('pauseBannerText is empty while global is on or before the first snapshot', () => {
    assert.equal(h.pauseBannerText(null, 'nuc'), '');
    assert.equal(h.pauseBannerText(snap(true, null, false, []), ''), '');
    assert.equal(h.pauseBannerText(snap(true, false, true, []), 'nuc'), '');
  });

  test('pauseBannerText for a pause set here', () => {
    const none = snap(false, null, true, []);
    const own = snap(false, null, true, [stack(true, false, true)]);
    assert.equal(
      h.pauseBannerText(none, ''),
      'Autosync is paused. Pushes are collected, nothing deploys.',
    );
    assert.equal(
      h.pauseBannerText(none, 'nuc'),
      'Autosync is paused on nuc. Pushes are collected, nothing deploys.',
    );
    assert.equal(
      h.pauseBannerText(own, ''),
      'Autosync is paused. Pushes are collected, only stacks switched on by themselves deploy.',
    );
    assert.equal(
      h.pauseBannerText(own, 'nuc'),
      'Autosync is paused on nuc. Pushes are collected, only stacks switched on by themselves deploy.',
    );
    // A config that says off but was overridden here counts as paused here.
    assert.equal(
      h.pauseBannerText(snap(false, false, true, []), ''),
      'Autosync is paused. Pushes are collected, nothing deploys.',
    );
  });

  test('pauseBannerText for a pause from the config', () => {
    const none = snap(false, false, false, []);
    const own = snap(false, false, false, [stack(true, false, true)]);
    assert.equal(
      h.pauseBannerText(none, ''),
      'Autosync is off in the config. Pushes are collected, nothing deploys.',
    );
    assert.equal(
      h.pauseBannerText(none, 'nuc'),
      'Autosync is off in the config on nuc. Pushes are collected, nothing deploys.',
    );
    assert.equal(
      h.pauseBannerText(own, ''),
      'Autosync is off in the config. Pushes are collected, only stacks switched on by themselves deploy.',
    );
    assert.equal(
      h.pauseBannerText(own, 'nuc'),
      'Autosync is off in the config on nuc. Pushes are collected, only stacks switched on by themselves deploy.',
    );
  });
});

test('deployBadgeHealth marks only the newest success of an unhealthy stack', () => {
  assert.equal(h.deployBadgeHealth('success', true, 'unhealthy'), 'unhealthy');
  assert.equal(h.deployBadgeHealth('success', false, 'unhealthy'), '');
  assert.equal(h.deployBadgeHealth('failed', true, 'unhealthy'), '');
  for (const health of ['healthy', 'starting', 'stopped', 'unknown', '', undefined]) {
    assert.equal(h.deployBadgeHealth('success', true, health), '', String(health));
  }
});

test('newestTerminalDeploys picks the first terminal row per stack and host', () => {
  const row = (stack, status, host = '') => ({ stack, host, status });
  assert.deepEqual(
    h.newestTerminalDeploys([
      row('web', 'deploying'),
      row('web', 'queued'),
      row('web', 'blocked'),
      row('web', 'held'),
      row('web', 'skipped'),
      row('web', 'success'),
      row('web', 'success'),
      row('web', 'success', 'host-b'),
      row('db', 'healed'),
      row('db', 'success'),
    ]),
    [false, false, false, false, false, true, false, true, true, false],
  );
  assert.deepEqual(h.newestTerminalDeploys([]), []);
});

test('liveStackHealthStatus reads a live host and nothing from an unreachable or stale peer', () => {
  const health = { health: { stacks: { web: { status: 'unhealthy' } } } };
  const snap = (peer) => ({ self: 'a', peers: [{ name: 'b', state: health, ...peer }] });
  const own = { web: { status: 'starting' } };
  assert.equal(h.liveStackHealthStatus(null, '', '', own, 'web'), 'starting');
  assert.equal(h.liveStackHealthStatus(null, '', '', own, 'db'), '');
  assert.equal(
    h.liveStackHealthStatus(snap({ reachable: true }), 'a', 'a', own, 'web'),
    'starting',
  );
  assert.equal(
    h.liveStackHealthStatus(snap({ reachable: true }), 'a', 'b', own, 'web'),
    'unhealthy',
  );
  assert.equal(h.liveStackHealthStatus(snap({ reachable: false }), 'a', 'b', own, 'web'), '');
  assert.equal(
    h.liveStackHealthStatus(snap({ reachable: true, stale: true }), 'a', 'b', own, 'web'),
    '',
  );
});

test('the Stacks view’s empty states say what to expect', () => {
  assert.deepEqual(
    { ...h.EMPTY_STATES.stacksNone },
    {
      kind: 'none',
      text: 'The list is empty',
      sub: 'Every stack skipper finds in your deploy repo appears here, on every host, healthy or not.',
    },
  );
  assert.deepEqual(
    { ...h.EMPTY_STATES.stacksLoading },
    { kind: 'loading', text: 'Loading the state of your stacks…' },
  );
});

test('orphanExplanation says what an opened project is and how to remove it', () => {
  const o = (over) => ({ project: 'old', class: 'orphaned', containers: [{ name: 'a' }], ...over });
  const first = 'skipper never removes a project by itself, because data hangs on it';
  assert.equal(
    h.orphanExplanation(o(), 'nas'),
    first + '. To remove it, run this on nas. Volumes stay.',
  );
  assert.equal(
    h.orphanExplanation(o(), ''),
    first + '. To remove it, run this on the host. Volumes stay.',
  );
  assert.equal(h.orphanExplanation(o({ containers: [] }), 'nas'), first + '.');
  assert.equal(h.orphanExplanation(o({ project: 'Bad Name' }), 'nas'), first + '.');
  assert.equal(h.orphanExplanation(o({ name_shared: true }), 'nas'), first + '.');
  assert.equal(
    h.orphanExplanation(o({ class: 'unmanaged' }), 'nas'),
    'Shown so you know it runs. skipper did not start it and does not touch it.',
  );
});

test('orphanDownCommand names the one command for an orphaned project with containers', () => {
  const o = (over) => ({
    project: 'old-blog_2',
    class: 'orphaned',
    containers: [{ name: 'a' }],
    ...over,
  });
  assert.equal(h.orphanDownCommand(o()), 'docker compose -p old-blog_2 down');
  assert.equal(h.orphanDownCommand(o({ class: 'unmanaged' })), '');
  assert.equal(h.orphanDownCommand(o({ name_shared: true })), '');
  assert.equal(h.orphanDownCommand(o({ containers: [] })), '');
  assert.equal(h.orphanDownCommand(o({ containers: undefined, state_only: true })), '');
  for (const project of ['', '-x', '_x', 'Blog', 'a b', 'a;reboot', 'a$(id)', 'a\nb', '../a']) {
    assert.equal(h.orphanDownCommand(o({ project })), '', String(project));
  }
});

test('rosterChipCounts counts every chip, an update beside its category', () => {
  const items = [
    { cat: 'need', update: true },
    { cat: 'ok', update: false },
    { cat: 'look', update: true },
    { cat: 'wait', update: false },
    { cat: 'idle', update: false },
    { cat: 'stale', update: true },
  ];
  assert.deepEqual(h.rosterChipCounts(items), {
    all: 6,
    need: 1,
    wait: 1,
    ok: 2,
    update: 2,
    changed: 0,
    idle: 1,
    stale: 1,
  });
  assert.equal(h.rosterChipCounts([]).all, 0);
});

test('rosterChipMatches maps the categories onto the chips', () => {
  const chips = ['all', 'need', 'wait', 'ok', 'idle'];
  const matched = (cat) => chips.filter((c) => h.rosterChipMatches(c, { cat, update: false }));
  assert.deepEqual(matched('need'), ['all', 'need']);
  assert.deepEqual(matched('wait'), ['all', 'wait']);
  assert.deepEqual(matched('ok'), ['all', 'ok']);
  assert.deepEqual(matched('look'), ['all', 'ok']);
  assert.deepEqual(matched('idle'), ['all', 'idle']);
  assert.deepEqual(matched('stale'), ['all']);
  assert.equal(h.rosterChipMatches('update', { cat: 'ok', update: true }), true);
  assert.equal(h.rosterChipMatches('update', { cat: 'ok', update: false }), false);
  assert.equal(h.rosterChipMatches('update', { cat: 'stale', update: true }), false);
});

describe('stackState', () => {
  const deployed = { name: 'web', last_status: 'success' };
  const health = (status, services = [{ name: 'app' }]) => ({ status, services });
  const deviation = { since: ago(1), items: [{ service: 'app', kind: 'image' }] };
  const held = (status, extra) => ({ status, since: ago(2), ...extra });
  const retryAt = '2026-08-10T12:10:00Z';
  const incident = (days, status = 'failed') => ({ status, at: ago(days) });
  const state = (entry, c) => h.stackState({ entry, autosyncOn: true, nowMs: NOW, ...c }, testFmt);
  const word = (entry, c) => state(entry, c).word;
  const tags = (entry, c) => state(entry, c).tags.map((t) => [t.kind, t.text]);
  const result = (w, cat, tone, rank, compare, t = []) => ({
    word: w,
    cat,
    tone,
    rank,
    tags: t,
    compare,
  });
  const heldTag = { kind: 'held', text: 'held' };

  // Everything a later row could match: each case adds what its own row needs on top.
  const worst = {
    ...deployed,
    last_status: 'failed',
    held: held('failed'),
    healed_7d: 0,
  };
  const busy = { health: health('unhealthy'), pending: {}, autosyncOn: false };

  const rows = [
    [
      1,
      { ...worst, disabled: true },
      { ...busy, hostLost: true, deploying: true, upcoming: true },
      result('last known', 'stale', 'muted', 5, 'last known'),
    ],
    [
      2,
      { ...worst, disabled: true },
      { ...busy, deploying: true, upcoming: true },
      result('parked', 'idle', 'muted', 4, 'same'),
    ],
    [
      3,
      worst,
      { ...busy, deploying: true, upcoming: true },
      result('deploying', 'wait', 'accent', 1, 'waiting', [heldTag]),
    ],
    [
      4,
      worst,
      { ...busy, upcoming: true },
      result('waiting', 'wait', 'accent', 1, 'waiting', [heldTag]),
    ],
    [
      5,
      { ...worst, held: held('rolled_back') },
      busy,
      result('rolled back', 'need', 'warn', 0, 'waiting', [heldTag]),
    ],
    [6, worst, busy, result('update failed', 'need', 'bad', 0, 'waiting', [heldTag])],
    [
      7,
      { ...worst, held: held('failed', { retry_at: retryAt }) },
      busy,
      result('retrying', 'wait', 'warn', 1, 'waiting', [
        { kind: 'retry', text: 'next try clock(2026-08-10T12:10:00.000Z)' },
      ]),
    ],
    [8, { name: 'web' }, busy, result('not healthy', 'need', 'bad', 0, 'waiting')],
    [
      9,
      { name: 'web' },
      { ...busy, health: health('stopped') },
      result('never deployed', 'idle', 'muted', 4, 'waiting'),
    ],
    [
      10,
      { ...deployed, last_status: 'failed' },
      { ...busy, health: health('stopped') },
      result('stopped', 'need', 'off', 0, 'waiting'),
    ],
    [
      11,
      { ...deployed, last_status: 'rolled_back' },
      { ...busy, health: health('starting') },
      result('rolled back', 'need', 'warn', 0, 'waiting'),
    ],
    [
      12,
      { ...deployed, last_status: 'failed' },
      { ...busy, health: health('starting') },
      result('update failed', 'need', 'bad', 0, 'waiting'),
    ],
    [
      13,
      deployed,
      { ...busy, health: health('starting') },
      result('paused', 'wait', 'warn', 1, 'waiting'),
    ],
    [
      14,
      deployed,
      { health: health('starting'), pending: {} },
      result('waiting', 'wait', 'warn', 1, 'waiting'),
    ],
    [15, deployed, { health: health('starting') }, result('starting', 'wait', 'accent', 1, 'same')],
    [16, deployed, { health: health('healthy') }, result('healthy', 'ok', 'ok', 3, 'same')],
    [17, deployed, {}, result('deployed', 'ok', 'muted', 3, 'same')],
  ];
  for (const [n, entry, c, want] of rows) {
    test(`row ${n} is ${want.word}`, () => {
      assert.deepEqual(state(entry, c), want);
    });
  }

  test('row 12 covers every bad outcome', () => {
    for (const status of ['failed', 'rolled_back_unhealthy', 'heal_exhausted']) {
      assert.equal(word({ name: 'web', last_status: status }, {}), 'update failed', status);
    }
  });

  test('unknown health is deployed, or never deployed without an outcome', () => {
    assert.equal(word(deployed, { health: health('unknown') }), 'deployed');
    assert.equal(word({ name: 'web' }, { health: health('unknown') }), 'never deployed');
    assert.equal(word({ name: 'web' }, {}), 'never deployed');
  });

  test('a stopped stack of on demand services only is healthy', () => {
    const rest = { name: 'job', on_demand: true };
    assert.equal(word(deployed, { health: health('stopped', [rest, rest]) }), 'healthy');
    assert.equal(word(deployed, { health: health('stopped', [rest, { name: 'app' }]) }), 'stopped');
    assert.equal(word(deployed, { health: health('stopped', []) }), 'stopped');
    assert.equal(word(deployed, { health: { status: 'stopped' } }), 'stopped');
  });

  test('never deployed only when nothing runs', () => {
    assert.equal(word({ name: 'web' }, { health: health('stopped') }), 'never deployed');
    assert.equal(word(deployed, { health: health('stopped') }), 'stopped');
    assert.equal(word({ name: 'web' }, { health: health('healthy') }), 'healthy');
    assert.equal(word({ name: 'web' }, { health: health('starting') }), 'starting');
  });

  test('an ok stack that was healed or failed lately is worth a look', () => {
    const cat = (extra) => {
      const s = state({ ...deployed, ...extra }, { health: health('healthy') });
      return [s.word, s.cat, s.tone, s.rank];
    };
    const look = ['healthy', 'look', 'ok', 2];
    const ok = ['healthy', 'ok', 'ok', 3];
    assert.deepEqual(cat({ healed_7d: 2 }), look);
    assert.deepEqual(cat({ healed_7d: 1 }), ok);
    assert.deepEqual(cat({ last_incident: incident(6) }), look);
    assert.deepEqual(cat({ last_incident: incident(7) }), ok);
    assert.deepEqual(cat({ last_incident: incident(8) }), ok);
    assert.deepEqual(cat({ deviation }), look);
    assert.deepEqual(cat({ deviation: { since: ago(1), items: [] } }), ok);
    assert.deepEqual(cat({ deviation: {} }), ok);
  });

  test('a look never softens a stack that needs you', () => {
    const entry = { ...deployed, healed_7d: 3, deviation, last_incident: incident(1) };
    const s = state(entry, { health: health('unhealthy') });
    assert.deepEqual([s.word, s.cat, s.tone], ['not healthy', 'need', 'bad']);
  });

  test('each tag alone', () => {
    const ok = { health: health('healthy') };
    assert.deepEqual(tags({ ...deployed, held: held('failed') }, ok), [['held', 'held']]);
    assert.deepEqual(tags({ ...deployed, held: held('failed', { retry_at: retryAt }) }, ok), [
      ['retry', 'next try clock(2026-08-10T12:10:00.000Z)'],
    ]);
    assert.deepEqual(tags({ ...deployed, healed_7d: 2 }, ok), [['healed', 'healed 2× in 7 d']]);
    assert.deepEqual(tags({ ...deployed, healed_7d: 1 }, ok), []);
    assert.deepEqual(tags({ ...deployed, last_incident: incident(3) }, ok), [
      ['incident', 'failed 3d ago'],
    ]);
    assert.deepEqual(tags({ ...deployed, last_incident: incident(3, 'rolled_back') }, ok), [
      ['incident', 'rolled back 3d ago'],
    ]);
    assert.deepEqual(tags({ ...deployed, last_incident: incident(8) }, ok), []);
  });

  test('tags come in one order', () => {
    const entry = { ...deployed, healed_7d: 4, last_incident: incident(1) };
    assert.deepEqual(tags({ ...entry, held: held('failed') }, { deploying: true }), [
      ['held', 'held'],
      ['healed', 'healed 4× in 7 d'],
      ['incident', 'failed 1d ago'],
    ]);
    assert.deepEqual(
      tags({ ...entry, held: held('failed', { retry_at: retryAt }) }, {}).map((t) => t[0]),
      ['retry', 'healed', 'incident'],
    );
  });

  test('a parked or lost stack has no tags', () => {
    const entry = { ...deployed, held: held('failed'), healed_7d: 4, last_incident: incident(1) };
    assert.deepEqual(tags({ ...entry, disabled: true }, {}), []);
    assert.deepEqual(tags(entry, { hostLost: true }), []);
  });

  test('the incident tag is dropped when the word already says it', () => {
    const entry = { ...deployed, last_incident: incident(1) };
    assert.deepEqual(tags({ ...entry, last_status: 'failed' }, {}), []);
    assert.deepEqual(tags({ ...entry, last_status: 'rolled_back' }, {}), []);
  });

  test('the rank follows the category order', () => {
    assert.deepEqual(h.STATE_CATS, ['need', 'wait', 'look', 'ok', 'idle', 'stale']);
  });

  test('STATE_WORDS holds exactly the words of the table', () => {
    assert.deepEqual([...h.STATE_WORDS].sort(), [...new Set(rows.map((r) => r[3].word))].sort());
    assert.equal(h.STATE_WORDS.length, 14);
    assert.ok(Object.isFrozen(h.STATE_WORDS));
  });

  test('compare: the first matching branch wins', () => {
    assert.deepEqual(h.COMPARE_WORDS, ['same', 'waiting', 'different', 'last known']);
    const compare = (extra, c) => state({ ...deployed, ...extra }, c).compare;
    assert.equal(compare({ deviation }, { hostLost: true }), 'last known');
    assert.equal(compare({ deviation, disabled: true }, {}), 'same');
    assert.equal(compare({ deviation }, { autosyncOn: false }), 'different');
    assert.equal(compare({ held: held('failed') }, {}), 'waiting');
    assert.equal(compare({ held: held('failed', { retry_at: retryAt }) }, {}), 'waiting');
    assert.equal(compare({}, { pending: {} }), 'waiting');
    assert.equal(compare({ pending_change: { kind: 'config' } }, {}), 'waiting');
    assert.equal(compare({}, { deploying: true }), 'waiting');
    assert.equal(compare({}, { upcoming: true }), 'waiting');
    for (const status of [undefined, '', 'failed', 'rolled_back', 'rolled_back_unhealthy']) {
      assert.equal(compare({ last_status: status }, {}), 'waiting', String(status));
    }
    assert.equal(compare({}, { health: health('healthy') }), 'same');
    assert.equal(compare({ last_status: 'heal_exhausted' }, {}), 'same');
  });

  test('a deviation leaves word, tone and tags alone', () => {
    const c = { health: health('healthy') };
    const s = state({ ...deployed, deviation }, c);
    assert.deepEqual(s, result('healthy', 'look', 'ok', 2, 'different'));
  });

  test('missing deviation and pending_change fields count as not set', () => {
    const c = { health: health('healthy') };
    assert.deepEqual(
      state({ ...deployed, deviation: null, pending_change: null }, c),
      state(deployed, c),
    );
  });
});

test('seenTime is the clock alone for today', () => {
  const now = new Date(2026, 11, 24, 23, 59).getTime();
  assert.equal(h.seenTime(new Date(2026, 11, 24, 0, 0).getTime(), now), '00:00');
  assert.equal(h.seenTime(new Date(2026, 11, 24, 8, 5).getTime(), now), '08:05');
});

test('seenTime adds the date for another day, and the year for another year', () => {
  const now = new Date(2026, 11, 24, 0, 5).getTime();
  assert.equal(h.seenTime(new Date(2026, 11, 23, 23, 59).getTime(), now), '23 Dec 23:59');
  assert.equal(h.seenTime(new Date(2026, 11, 2, 8, 30).getTime(), now), '2 Dec 08:30');
  assert.equal(h.seenTime(new Date(2026, 10, 24, 0, 5).getTime(), now), '24 Nov 00:05');
  assert.equal(h.seenTime(new Date(2025, 11, 24, 8, 30).getTime(), now), '24 Dec 2025 08:30');
});

test('clockTime is two-digit hours and minutes in local time', () => {
  assert.equal(h.clockTime(new Date(2026, 0, 2, 3, 5).getTime()), '03:05');
  assert.equal(h.clockTime(new Date(2026, 0, 2, 23, 59).getTime()), '23:59');
});

test('rosterCountLine is singular for one stack', () => {
  assert.equal(h.rosterCountLine(1, 3), 'Showing 1 of 3 stacks');
  assert.equal(h.rosterCountLine(0, 1), 'Showing 0 of 1 stack');
  assert.equal(h.rosterCountLine(10, 12), 'Showing 10 of 12 stacks');
});

test('rosterNoMatch names the chip or the text', () => {
  assert.deepEqual(h.rosterNoMatch(''), {
    text: 'No stack matches.',
    sub: 'No stack is in this state right now.',
    action: 'Show all stacks',
  });
  assert.equal(
    h.rosterNoMatch('zz').sub,
    'Nothing fits “zz” in this filter. The search looks at names, images, versions and commits.',
  );
});

describe('stackStory', () => {
  const LAST_LOGS = 'Open the logs of the failing container.';
  const RETRY_OR_REVERT =
    'Read the output of the last deploy, then fix the commit or revert it. Or retry it once.';
  const NOT_AGAIN = 'skipper does not try this change again by itself.';
  const FIX_PUSH =
    'Fix the commit or revert it in Git; a new push is tried by itself. Or retry it once.';
  const DIFF_COST =
    'Git no longer says what runs here. The next deploy of this stack puts the deployed version back without asking.';
  const DIFF_TODO =
    'To keep the change, put it into Git. To drop it, do nothing: skipper corrects nothing by itself.';
  const HEAL_TODO = 'Open the logs and look at the time of the last heal.';
  const HEAL_COST = 'Something makes it fall over again and again.';

  const ok = { name: 'web', last_status: 'success' };
  const svc = (name, status = 'healthy', state = 'running') => ({ name, status, state });
  const bad = (name, state) => svc(name, 'unhealthy', state);
  const health = (status, services = [svc('app')]) => ({ status, services });
  const deviates = (...services) => ({
    since: ago(1),
    items: services.map((service) => ({ service, kind: 'image' })),
  });
  const hold = (extra) => ({ status: 'failed', since: ago(2), commit: 'abcdef0123456', ...extra });
  const retryAt = '2026-08-10T12:10:00Z';
  const story = (entry, c) => {
    const input = { entry, autosyncOn: true, nowMs: NOW, ...c };
    return h.stackStory(input, h.stackState(input, testFmt), testFmt);
  };
  const says = (sentence, cost = '', todo = '', action = '') => ({ sentence, cost, todo, action });
  const check = (name, entry, c, want) => test(name, () => assert.deepEqual(story(entry, c), want));

  const HEALTHY = 'Healthy. It runs what Git asks for.';
  check('healthy', ok, { health: health('healthy') }, says(HEALTHY));
  check(
    'healed once is still plainly healthy',
    { ...ok, healed_7d: 1 },
    { health: health('healthy') },
    says(HEALTHY),
  );
  check(
    'healed twice',
    { ...ok, healed_7d: 2 },
    { health: health('healthy') },
    says(
      'Healthy now, but skipper had to heal it 2 times in 7 days.',
      HEAL_COST,
      HEAL_TODO,
      'logs',
    ),
  );
  check(
    'differs in one service',
    { ...ok, deviation: deviates('db', 'db') },
    { health: health('healthy') },
    says('Healthy, but “db” differs from what skipper deployed.', DIFF_COST, DIFF_TODO, 'diff'),
  );
  check(
    'differs in three services',
    { ...ok, deviation: deviates('a', 'b', 'c') },
    { health: health('healthy') },
    says(
      'Healthy, but 3 services differ from what skipper deployed.',
      DIFF_COST,
      DIFF_TODO,
      'diff',
    ),
  );
  const limits = (...stays) => ({
    since: ago(1),
    items: stays.map((s, i) => ({ service: 's' + i, kind: 'limits', stays: s })),
  });
  const LEAD = 'Git no longer says what runs here. ';
  const healthyWith = { health: health('healthy') };
  check(
    'the one difference stays: no promise that a deploy puts it back',
    { ...ok, deviation: limits(true) },
    healthyWith,
    says(
      'Healthy, but “s0” differs from what skipper deployed.',
      LEAD +
        'A deploy of this stack does not necessarily put it back: it stays until the container is recreated.',
      'To keep the change, put it into Git. To drop it, recreate the container on the host: skipper corrects nothing by itself.',
      'diff',
    ),
  );
  check(
    'every difference stays',
    { ...ok, deviation: limits(true, true) },
    healthyWith,
    says(
      'Healthy, but 2 services differ from what skipper deployed.',
      LEAD +
        'A deploy of this stack does not necessarily put them back: they stay until their container is recreated.',
      'To keep the changes, put them into Git. To drop them, recreate their containers on the host: skipper corrects nothing by itself.',
      'diff',
    ),
  );
  check(
    'some differences stay',
    { ...ok, deviation: limits(false, true) },
    healthyWith,
    says(
      'Healthy, but 2 services differ from what skipper deployed.',
      LEAD +
        'The next deploy of this stack puts the deployed version back without asking, but some changes stay until their container is recreated.',
      'To keep the changes, put them into Git. To drop them, recreate their containers on the host: skipper corrects nothing by itself.',
      'diff',
    ),
  );
  check(
    'the heal sentence wins over a difference',
    { ...ok, healed_7d: 10, deviation: deviates('db') },
    { health: health('healthy') },
    says(
      'Healthy now, but skipper had to heal it 10 times in 7 days.',
      HEAL_COST,
      HEAL_TODO,
      'logs',
    ),
  );
  check(
    'deployed',
    ok,
    {},
    says(
      'The last deploy succeeded. Its health is not known: the health poll is off or has not answered yet.',
    ),
  );
  check(
    'deployed keeps its text when it differs',
    { ...ok, deviation: deviates('db') },
    {},
    says(
      'The last deploy succeeded. Its health is not known: the health poll is off or has not answered yet.',
    ),
  );

  const DOWN = 'The app may be down or degraded.';
  check(
    'one service restarting',
    ok,
    { health: health('unhealthy', [bad('api', 'restarting'), svc('db')]) },
    says('“api” keeps restarting.', DOWN, LAST_LOGS, 'logs'),
  );
  check(
    'one bad service that is not restarting',
    ok,
    { health: health('unhealthy', [bad('api'), svc('db')]) },
    says('1 of 2 containers are not healthy: api.', DOWN, LAST_LOGS, 'logs'),
  );
  check(
    'two bad services, one restarting',
    ok,
    { health: health('unhealthy', [bad('api', 'restarting'), bad('db')]) },
    says('2 of 2 containers are not healthy: api, db.', DOWN, LAST_LOGS, 'logs'),
  );
  check(
    'three bad of five',
    ok,
    { health: health('unhealthy', [bad('a'), bad('b'), svc('c'), bad('d'), svc('e')]) },
    says('3 of 5 containers are not healthy: a, b and 1 more.', DOWN, LAST_LOGS, 'logs'),
  );
  check(
    'self-heal on',
    { ...ok, self_heal: true },
    { health: health('unhealthy', [bad('api', 'restarting')]) },
    says(
      '“api” keeps restarting.',
      DOWN,
      'skipper tries to heal it by itself. If that does not help, open the logs.',
      'logs',
    ),
  );
  check(
    'self-heal gave up',
    { ...ok, last_status: 'heal_exhausted', self_heal: true },
    { health: health('unhealthy', [bad('api')]) },
    says(
      '1 of 1 containers are not healthy: api. skipper gave up healing it.',
      DOWN,
      LAST_LOGS,
      'logs',
    ),
  );
  check(
    'unhealthy stack without an unhealthy service',
    ok,
    { health: health('unhealthy') },
    says('The stack is not healthy.', DOWN, LAST_LOGS, 'logs'),
  );
  check(
    'unhealthy stack without a service list',
    ok,
    { health: { status: 'unhealthy' } },
    says('The stack is not healthy.', DOWN, LAST_LOGS, 'logs'),
  );

  check(
    'stopped with self-heal',
    { ...ok, self_heal: true },
    { health: health('stopped') },
    says(
      'No container is running.',
      'The app is down.',
      'skipper tries to start it again by itself. If it stays down, open the logs.',
      'logs',
    ),
  );
  check(
    'stopped without self-heal',
    ok,
    { health: health('stopped') },
    says(
      'No container is running.',
      'The app is down.',
      'skipper does not start it by itself (self_heal is off). Start it on the host or push a change.',
      'logs',
    ),
  );

  const neverStarted = (commit) =>
    says(
      'The update could not start after 3 tries. Nothing was changed; the old version keeps running.',
      commit,
      RETRY_OR_REVERT,
      'retry',
    );
  check(
    'held, never started',
    { ...ok, held: hold({ attempts: 3 }) },
    {},
    neverStarted('The change in Git (commit abcdef0) is not live.'),
  );
  check(
    'held, never started, no commit',
    { ...ok, held: hold({ attempts: 3, commit: undefined }) },
    {},
    neverStarted('The change in Git is not live.'),
  );
  const heldAfterStart = (sentence) => says(sentence, NOT_AGAIN, RETRY_OR_REVERT, 'retry');
  for (const [name, extra, under, sentence] of [
    [
      'unhealthy',
      {},
      health('unhealthy'),
      'Update failed. The new version was left running and is not healthy.',
    ],
    [
      'healthy',
      {},
      health('healthy'),
      'Update failed, but the new version was left running and is healthy now.',
    ],
    ['unknown health', {}, undefined, 'Update failed. The new version was left running.'],
    [
      'a failed rollback',
      { status: 'rolled_back_unhealthy' },
      health('unhealthy'),
      'Update failed, and the rollback did not bring the stack back to healthy.',
    ],
  ]) {
    check(
      `held after start, ${name}`,
      { ...ok, held: hold(extra) },
      { health: under },
      heldAfterStart(sentence),
    );
  }
  check(
    'failed and not held',
    { ...ok, last_status: 'failed' },
    {},
    says(
      'The last deploy failed.',
      'The change in Git may not be live.',
      'Read the output of the last deploy.',
    ),
  );

  for (const [name, under, sentence] of [
    [
      'healthy',
      health('healthy'),
      'Update failed and was rolled back. The old version is running and healthy.',
    ],
    [
      'unhealthy',
      health('unhealthy'),
      'Update failed and was rolled back. The old version is running, but it is not healthy.',
    ],
    ['unknown health', undefined, 'Update failed and was rolled back. The old version is running.'],
  ]) {
    check(
      `rolled back and held, ${name}`,
      { ...ok, last_status: 'rolled_back', held: hold({ status: 'rolled_back' }) },
      { health: under },
      says(sentence, 'The change in Git (commit abcdef0) is not live.', FIX_PUSH, 'retry'),
    );
  }
  check(
    'rolled back and held without a commit',
    { ...ok, held: hold({ status: 'rolled_back', commit: '' }) },
    {},
    says(
      'Update failed and was rolled back. The old version is running.',
      'The change in Git is not live.',
      FIX_PUSH,
      'retry',
    ),
  );
  // An unhealthy stack outranks the last status, so a released hold shows only without a health failure.
  check(
    'rolled back and not held',
    { ...ok, last_status: 'rolled_back' },
    { health: health('healthy') },
    says(
      'Update failed and was rolled back. The old version is running and healthy.',
      'The change in Git is not live.',
      'Fix the commit or revert it in Git.',
    ),
  );

  const held = (extra) => ({ ...ok, held: hold(extra) });
  check(
    'held after start, stopped',
    held(),
    { health: health('stopped') },
    heldAfterStart('Update failed. No container is running.'),
  );
  check(
    'held after a failed rollback, stopped',
    held({ status: 'rolled_back_unhealthy' }),
    { health: health('stopped') },
    heldAfterStart('Update failed, and the rollback did not bring the stack back to healthy.'),
  );
  check(
    'held after start, resting on demand',
    held(),
    { health: health('stopped', [{ ...svc('app'), on_demand: true }]) },
    heldAfterStart('Update failed, but the new version was left running and is healthy now.'),
  );
  check(
    'held, never started, stopped',
    held({ attempts: 3 }),
    { health: health('stopped') },
    says(
      'The update could not start after 3 tries. Nothing was changed. No container is running.',
      'The change in Git (commit abcdef0) is not live.',
      RETRY_OR_REVERT,
      'retry',
    ),
  );
  check(
    'rolled back and held, stopped',
    held({ status: 'rolled_back' }),
    { health: health('stopped') },
    says(
      'Update failed and was rolled back. No container is running.',
      'The change in Git (commit abcdef0) is not live.',
      FIX_PUSH,
      'retry',
    ),
  );
  check(
    'retrying, stopped',
    held({ attempts: 1, retry_at: retryAt }),
    { health: health('stopped') },
    says(
      'The update could not start. skipper tries again at clock(2026-08-10T12:10:00.000Z) (try 2 of 3).',
      'No container is running.',
      'Nothing yet. If the third try fails, the change is held.',
      'retry',
    ),
  );

  const exhausted = { ...ok, last_status: 'heal_exhausted', self_heal: true };
  for (const [name, under, sentence] of [
    ['healthy', health('healthy'), 'skipper gave up healing this stack. It is healthy now.'],
    ['starting', health('starting'), 'skipper gave up healing this stack.'],
    ['unknown health', undefined, 'skipper gave up healing this stack.'],
  ]) {
    check(
      `gave up healing, ${name}`,
      exhausted,
      { health: under },
      says(sentence, '', 'Open the logs.', 'logs'),
    );
  }
  check(
    'gave up healing, stopped',
    exhausted,
    { health: health('stopped') },
    says(
      'No container is running. skipper gave up healing it.',
      'The app is down.',
      'Start it on the host or push a change.',
      'logs',
    ),
  );

  check(
    'retrying',
    { ...ok, held: hold({ attempts: 1, retry_at: retryAt }) },
    {},
    says(
      'The update could not start. skipper tries again at clock(2026-08-10T12:10:00.000Z) (try 2 of 3).',
      'Until then the old version keeps running.',
      'Nothing yet. If the third try fails, the change is held.',
      'retry',
    ),
  );
  check(
    'deploying',
    ok,
    { deploying: true },
    says(
      'A deploy is running: the new containers start, then skipper waits until they are healthy.',
    ),
  );
  check(
    'next in the running deploy',
    ok,
    { upcoming: true, pending: { reason: 'global' } },
    says('Next in the deploy that is running now.'),
  );
  for (const [reason, sentence] of [
    ['global', 'A change is waiting: autosync is off for the whole host.'],
    ['stack', 'A change is waiting: autosync is off for this stack.'],
    ['other', 'A change is waiting.'],
    [undefined, 'A change is waiting.'],
  ]) {
    check(`waiting, reason ${reason}`, ok, { pending: { reason } }, says(sentence));
  }

  const COLLECTED = 'Pushes for this stack are collected, not deployed.';
  const pausedWithChange = says(
    'Paused. 1 change is waiting, queued 2d ago.',
    COLLECTED,
    'Resume it to deploy the waiting change.',
    'resume',
  );
  check(
    'paused with a change',
    ok,
    { autosyncOn: false, pending: { since: ago(2) } },
    pausedWithChange,
  );
  check(
    'paused that differs keeps the paused texts',
    { ...ok, deviation: deviates('db') },
    { autosyncOn: false, pending: { since: ago(2) }, health: health('healthy') },
    pausedWithChange,
  );
  check(
    'paused without a change',
    ok,
    { autosyncOn: false },
    says(
      'Paused. No change is waiting.',
      COLLECTED,
      'Resume it so pushes deploy by themselves again.',
      'resume',
    ),
  );

  check(
    'starting',
    ok,
    { health: health('starting') },
    says('Containers are starting; skipper waits until they are healthy.'),
  );
  check(
    'parked',
    { ...ok, disabled: true },
    {},
    says('Parked in Git (disabled: true). skipper neither watches nor deploys it.'),
  );
  check(
    'never deployed',
    { name: 'web' },
    {},
    says('In Git, but not deployed yet. The next run deploys it.'),
  );
  check(
    'last known names the underlying word',
    { ...ok, held: hold({ status: 'rolled_back' }) },
    { hostLost: true },
    says('Its host is not reachable. Last reported state: rolled back.'),
  );

  test('every state word has a sentence', () => {
    const c = {
      entry: { ...ok, held: hold({ attempts: 1, retry_at: retryAt }) },
      pending: { since: ago(1) },
      nowMs: NOW,
    };
    for (const word of h.STATE_WORDS) {
      assert.notEqual(
        h.stackStory(c, { word, cat: 'ok', compare: 'same' }, testFmt).sentence,
        '',
        word,
      );
    }
  });

  test('deviationServices counts distinct services', () => {
    const ten = Array.from({ length: 10 }, (_, i) => 'svc' + i);
    assert.equal(h.deviationServices({}), 0);
    assert.equal(h.deviationServices({ deviation: { since: ago(1) } }), 0);
    assert.equal(h.deviationServices({ deviation: deviates('db') }), 1);
    assert.equal(h.deviationServices({ deviation: deviates('db', 'db') }), 1);
    assert.equal(h.deviationServices({ deviation: deviates(...ten) }), 10);
  });
});

describe('gitRunningFact', () => {
  const sha = (c) => c.repeat(40);
  const app = { name: 'app', image: 'ghcr.io/x/app:1.22.3' };
  const three = [app, { name: 'db', image: 'postgres:16' }, { name: 'redis', image: 'redis:7' }];
  const base = { name: 'web', last_status: 'success', last_commit: sha('a') };
  const fact = (entry, c) => {
    const input = {
      entry,
      health: { status: 'healthy', services: [app] },
      autosyncOn: true,
      nowMs: NOW,
      ...c,
    };
    return h.gitRunningFact(input, h.stackState(input, testFmt));
  };
  const git = (extra) => ({ version: '1.22.3', more: 0, sha: 'aaaaaaa', note: '', ...extra });
  const runs = (extra) => ({ version: '1.22.3', more: 0, note: '1 container', ...extra });
  const want = (word, tone, hint, extra) => ({
    word,
    tone,
    git: git(),
    runs: runs(),
    hint,
    canDiff: false,
    ...extra,
  });
  const item = (service, kind = 'image') => ({
    service,
    kind,
    deployed: 'ghcr.io/x/app:1.22.2',
    running: 'ghcr.io/x/app:1.22.3',
  });
  const pending = (changes) => ({ kind: 'paused', commit: sha('b'), image_changes: changes });
  const bump = [{ service: 'app', old: 'ghcr.io/x/app:1.22.3', new: 'ghcr.io/x/app:1.23.0' }];

  test('healthy and same', () => {
    assert.deepStrictEqual(fact(base), want('same', 'ok', 'Nothing differs.'));
  });

  test('paused with a pending change: what the change asks for', () => {
    assert.deepStrictEqual(
      fact({ ...base, pending_change: pending(bump) }, { autosyncOn: false }),
      want('waiting', 'warn', 'Not applied yet.', {
        git: git({ version: '1.23.0', sha: 'bbbbbbb' }),
        canDiff: true,
      }),
    );
  });

  test('a removed lead service asks for no version', () => {
    const gone = [{ service: 'app', old: 'ghcr.io/x/app:1.22.3', new: '' }];
    assert.deepStrictEqual(
      fact({ ...base, pending_change: pending(gone) }).git,
      git({ version: '', sha: 'bbbbbbb' }),
    );
  });

  test('held: the commit of the held change', () => {
    const held = { status: 'failed', since: ago(1), commit: sha('c') };
    assert.deepStrictEqual(
      fact({ ...base, last_status: 'failed', held, pending_change: pending([]) }),
      want('waiting', 'warn', 'Not applied yet.', {
        git: git({ sha: 'ccccccc' }),
        canDiff: true,
      }),
    );
  });

  test('held without a commit falls back to the pending one', () => {
    const held = { status: 'failed', since: ago(1) };
    assert.equal(fact({ ...base, held, pending_change: pending([]) }).git.sha, 'bbbbbbb');
  });

  for (const kind of ['image', 'build']) {
    test(`a deviation of kind ${kind} on the lead: Git asks for the deployed version`, () => {
      assert.deepStrictEqual(
        fact({ ...base, deviation: { items: [item('app', kind)] } }),
        want('different', 'accent', 'Changed on the host.', {
          git: git({ version: '1.22.2' }),
          runs: runs({ note: '1 of 1 changed on the host' }),
          canDiff: true,
        }),
      );
    });
  }

  test('a deviation on another service only keeps the lead version', () => {
    assert.deepStrictEqual(
      fact(
        { ...base, deviation: { items: [item('db')] } },
        { health: { status: 'healthy', services: three } },
      ),
      want('different', 'accent', 'Changed on the host.', {
        git: git({ more: 2 }),
        runs: runs({ more: 2, note: '1 of 3 changed on the host' }),
        canDiff: true,
      }),
    );
  });

  test('a changed service that is not running counts into the total', () => {
    const items = [item('db', 'missing'), item('redis', 'missing')];
    assert.equal(fact({ ...base, deviation: { items } }).runs.note, '2 of 3 changed on the host');
  });

  test('deviation and pending change together are different', () => {
    assert.deepStrictEqual(
      fact({ ...base, deviation: { items: [item('app')] }, pending_change: pending(bump) }),
      want('different', 'accent', 'Changed on the host.', {
        git: git({ version: '1.23.0', sha: 'bbbbbbb' }),
        runs: runs({ note: '1 of 1 changed on the host' }),
        canDiff: true,
      }),
    );
  });

  test('deploying', () => {
    assert.deepStrictEqual(
      fact(base, { deploying: true }),
      want('waiting', 'warn', 'Being deployed right now, not compared meanwhile.'),
    );
  });

  test('never deployed', () => {
    assert.deepStrictEqual(
      fact({ name: 'web' }, { health: null }),
      want('waiting', 'warn', 'The next run deploys it.', {
        git: { version: '', more: 0, sha: '', note: 'this stack, not deployed yet' },
        runs: { version: '', more: 0, note: 'nothing' },
      }),
    );
  });

  test('parked', () => {
    assert.deepStrictEqual(
      fact({ ...base, disabled: true }, { health: null }),
      want('same', 'ok', 'Nothing is asked for, nothing runs.', {
        git: git({ version: '', note: 'nothing: parked in Git' }),
        runs: { version: '', more: 0, note: 'nothing' },
      }),
    );
  });

  test('stopped: no version and no count is claimed as running', () => {
    assert.deepStrictEqual(
      fact(base, { health: { status: 'stopped', services: [app] } }),
      want('same', 'ok', 'Nothing runs, so nothing is compared.', {
        runs: { version: '', more: 0, note: 'nothing' },
      }),
    );
  });

  test('a resting on-demand stack counts as running', () => {
    const health = { status: 'stopped', services: [{ ...app, on_demand: true }] };
    assert.deepStrictEqual(fact(base, { health }).runs, runs());
  });

  for (const [name, ref, shown] of [
    ['tagged', 'ghcr.io/x/app:1.22.2', '1.22.2'],
    ['untagged', 'ghcr.io/x/app', 'ghcr.io/x/app'],
  ]) {
    test(`a build deviation on a ${name} image: Git asks for no image ID`, () => {
      const deviation = {
        items: [{ ...item('app', 'build'), deployed: `${ref}, build 0123456789ab` }],
      };
      assert.equal(fact({ ...base, deviation }).git.version, shown);
    });
  }

  test('a lost host with a deviation says what the host reported', () => {
    assert.deepStrictEqual(
      fact({ ...base, deviation: { items: [item('app')] } }, { hostLost: true }),
      want('last known', 'muted', 'This is what its host reported last.', {
        git: git({ version: '1.22.2' }),
        runs: runs({ note: '1 of 1 changed on the host' }),
        canDiff: true,
      }),
    );
  });

  test('a parked stack with a deviation has nothing to apply', () => {
    const entry = { ...base, disabled: true, deviation: { items: [item('app')] } };
    assert.equal(fact(entry).hint, 'Nothing is asked for, nothing runs.');
  });

  test('last known', () => {
    assert.deepStrictEqual(
      fact(base, { hostLost: true }),
      want('last known', 'muted', 'This is what its host reported last.'),
    );
  });

  test('last deploy failed without a hold', () => {
    assert.deepStrictEqual(
      fact({ ...base, last_status: 'failed' }),
      want('waiting', 'warn', 'The last deploy did not bring it live.'),
    );
  });

  test('no health', () => {
    assert.deepStrictEqual(
      fact(base, { health: null }),
      want('same', 'ok', 'Nothing differs.', {
        git: git({ version: '' }),
        runs: { version: '', more: 0, note: 'nothing' },
      }),
    );
  });

  test('neither a commit nor a version: nothing yet', () => {
    assert.equal(
      fact({ name: 'web', last_status: 'success' }, { health: null }).git.note,
      'nothing yet',
    );
  });

  test('several containers without a deviation', () => {
    const c = { health: { status: 'healthy', services: three } };
    assert.equal(fact(base, c).runs.note, '3 containers');
  });

  test('empty new fields read like an entry without them', () => {
    assert.deepStrictEqual(fact({ ...base, deviation: { items: [] } }), fact(base));
  });
});

test('DEVIATION_WORDS has exactly the eight kinds', () => {
  assert.ok(Object.isFrozen(h.DEVIATION_WORDS));
  assert.deepStrictEqual(h.DEVIATION_WORDS, {
    image: 'other image',
    build: 'same tag, other build',
    settings: 'other settings',
    limits: 'limits changed',
    networks: 'networks changed',
    missing: 'missing',
    extra: 'not in the deploy',
    count: 'other number',
  });
});

const groupRow = (name, cat, host = 'host-a', extra = {}) => ({
  host,
  self: host === 'host-a',
  entry: { name, ...extra },
  state: {
    cat,
    word: cat === 'ok' || cat === 'look' ? 'healthy' : cat,
    rank: ['need', 'wait', 'look', 'ok', 'idle', 'stale'].indexOf(cat),
  },
});
const groupHost = (name, extra = {}) => ({
  name,
  self: name === 'host-a',
  reachable: true,
  stale: false,
  ...extra,
});
const groupView = (groups) =>
  groups.map((g) => [
    g.key,
    g.title,
    g.note,
    g.tone,
    g.rows.map((r) => r.host + '/' + r.entry.name),
  ]);
const TWO_HOSTS = [groupHost('host-a'), groupHost('host-b')];

test('rosterGroups by state orders the groups, drops empty ones and keeps look inside Healthy', () => {
  const rows = [
    groupRow('parked', 'idle'),
    groupRow('fine', 'ok'),
    groupRow('odd', 'look'),
    groupRow('later', 'wait'),
    groupRow('broken', 'need'),
    groupRow('gone', 'stale', 'host-b'),
  ];
  assert.deepEqual(groupView(h.rosterGroups(rows, 'state', 'trouble', TWO_HOSTS)), [
    ['need', 'Needs you', '', 'bad', ['host-a/broken']],
    ['wait', 'Waiting', '', 'warn', ['host-a/later']],
    ['healthy', 'Healthy', '', 'ok', ['host-a/odd', 'host-a/fine']],
    ['idle', 'Parked or not deployed yet', '', 'off', ['host-a/parked']],
    ['stale', 'Last known', '', 'muted', ['host-b/gone']],
  ]);
  assert.deepEqual(
    h.rosterGroups([groupRow('fine', 'ok')], 'state', 'trouble', TWO_HOSTS).map((g) => g.key),
    ['healthy'],
  );
});

test('rosterGroups sorts inside a group across hosts, ties in host order', () => {
  const rows = [
    groupRow('b', 'ok', 'host-b'),
    groupRow('a', 'ok', 'host-c'),
    groupRow('a', 'ok', 'host-b'),
    groupRow('c', 'ok'),
    groupRow('a', 'ok'),
  ];
  const hosts = [...TWO_HOSTS, groupHost('host-c')];
  assert.deepEqual(groupView(h.rosterGroups(rows, 'state', 'name', hosts))[0][4], [
    'host-a/a',
    'host-b/a',
    'host-c/a',
    'host-b/b',
    'host-a/c',
  ]);
  assert.deepEqual(groupView(h.rosterGroups(rows, 'none', 'trouble', hosts))[0][4], [
    'host-a/c',
    'host-a/a',
    'host-b/b',
    'host-b/a',
    'host-c/a',
  ]);
});

test('rosterGroups leaves out rows of a host that is not selected', () => {
  const rows = [groupRow('x', 'need', 'host-b'), groupRow('y', 'ok')];
  for (const by of ['state', 'host', 'none']) {
    assert.deepEqual(
      h
        .rosterGroups(rows, by, 'name', [groupHost('host-a')])
        .flatMap((g) => g.rows.map((r) => r.entry.name)),
      ['y'],
      by,
    );
  }
});

test('rosterGroups falls back to state for an unknown choice', () => {
  const rows = [groupRow('x', 'need')];
  assert.deepEqual(
    h.rosterGroups(rows, 'bogus', 'name', TWO_HOSTS).map((g) => g.key),
    ['need'],
  );
});

test('rosterGroups none is one untitled list, and nothing without rows', () => {
  assert.deepEqual(groupView(h.rosterGroups([groupRow('x', 'ok')], 'none', 'name', TWO_HOSTS)), [
    ['all', '', '', '', ['host-a/x']],
  ]);
  assert.deepEqual(h.rosterGroups([], 'none', 'name', TWO_HOSTS), []);
  assert.deepEqual(h.rosterGroups([], 'state', 'name', TWO_HOSTS), []);
});

test('rosterGroups by host puts self first and says what each host needs', () => {
  const rows = [
    groupRow('p', 'ok', 'host-b'),
    groupRow('x', 'need'),
    groupRow('y', 'need'),
    groupRow('z', 'wait'),
    groupRow('i', 'idle', 'host-c'),
    groupRow('w', 'wait', 'host-d'),
    groupRow('n', 'need', 'host-e'),
  ];
  const hosts = [...TWO_HOSTS, groupHost('host-c'), groupHost('host-d'), groupHost('host-e')];
  assert.deepEqual(
    h.rosterGroups(rows, 'host', 'name', hosts).map((g) => [g.key, g.title, g.note, g.tone]),
    [
      ['host-a', 'host-a', '2 need you, 1 waiting', 'up'],
      ['host-b', 'host-b', 'all healthy', 'up'],
      ['host-c', 'host-c', '', 'up'],
      ['host-d', 'host-d', '1 waiting', 'up'],
      ['host-e', 'host-e', '1 needs you', 'up'],
    ],
  );
});

test('rosterGroups by host says all healthy only when every stack that is not idle is healthy', () => {
  const unknown = { ...groupRow('u', 'ok'), state: { cat: 'ok', word: 'deployed', rank: 3 } };
  const note = (rows) => h.rosterGroups(rows, 'host', 'name', [groupHost('host-a')])[0].note;
  assert.equal(
    note([groupRow('a', 'ok'), groupRow('b', 'look'), groupRow('p', 'idle')]),
    'all healthy',
  );
  assert.equal(note([groupRow('a', 'ok'), unknown]), '');
  assert.equal(note([unknown]), '');
  assert.equal(note([groupRow('p', 'idle')]), '');
});

test('rosterGroups by host keeps a lost peer with its last-seen time, with or without rows', () => {
  const seen = new Date(Date.now() - 2 * 86400000 - 1000).toISOString();
  const hosts = [
    groupHost('host-a'),
    groupHost('host-b', { reachable: false, stale: true, last_seen: seen }),
    groupHost('host-c', { reachable: false }),
    groupHost('host-d'),
  ];
  const groups = h.rosterGroups([groupRow('x', 'stale', 'host-b')], 'host', 'name', hosts);
  assert.deepEqual(groupView(groups), [
    ['host-b', 'host-b', 'not reachable, last known 2d ago', 'stale', ['host-b/x']],
    ['host-c', 'host-c', 'not reachable', 'down', []],
  ]);
});

test('rosterGroups by host names a single host that has no name', () => {
  const rows = [{ ...groupRow('x', 'ok'), host: '' }];
  const groups = h.rosterGroups(rows, 'host', 'name', [{ name: '', self: true, reachable: true }]);
  assert.deepEqual(
    groups.map((g) => [g.title, g.rows.length]),
    [['This host', 1]],
  );
});

test('rosterChipCounts counts Last known with one stale row and with none', () => {
  assert.equal(h.rosterChipCounts([{ cat: 'stale', update: false }]).stale, 1);
  assert.equal(h.rosterChipCounts([{ cat: 'ok', update: false }]).stale, 0);
});

test('rosterGroupFolded unfolds by default, except Parked or not deployed yet', () => {
  assert.equal(h.rosterGroupFolded('state', 'healthy', null, null, false), false);
  assert.equal(h.rosterGroupFolded('state', 'idle', null, null, false), true);
  assert.equal(h.rosterGroupFolded('host', 'idle', null, null, false), false);
});

test('rosterGroupFolded follows the stored fold of its grouping only', () => {
  const folded = '["state:healthy"]';
  assert.equal(h.rosterGroupFolded('state', 'healthy', folded, null, false), true);
  assert.equal(h.rosterGroupFolded('host', 'healthy', folded, null, false), false);
});

test('rosterGroupFolded keeps the default-folded group open once the reader opened it', () => {
  assert.equal(h.rosterGroupFolded('state', 'idle', null, '["state:idle"]', false), false);
});

test('rosterGroupFolded is never folded when forced open by a target or a filter', () => {
  assert.equal(h.rosterGroupFolded('state', 'healthy', '["state:healthy"]', null, true), false);
  assert.equal(h.rosterGroupFolded('state', 'idle', null, null, true), false);
});

test('rosterGroupFolded counts a broken stored value as empty', () => {
  for (const broken of ['{', '{"state:healthy":1}', '"state:healthy"', 'null', '7']) {
    assert.equal(h.rosterGroupFolded('state', 'healthy', broken, broken, false), false, broken);
    assert.equal(h.rosterGroupFolded('state', 'idle', broken, broken, false), true, broken);
  }
});

test('rosterFoldChoice stores a fold under rosterFolded and drops it on unfold', () => {
  assert.deepEqual(h.rosterFoldChoice('state', 'healthy', true, '["host:a"]', null), {
    storeKey: 'rosterFolded',
    value: '["host:a","state:healthy"]',
  });
  assert.deepEqual(h.rosterFoldChoice('state', 'healthy', false, '["state:healthy",7]', null), {
    storeKey: 'rosterFolded',
    value: '[]',
  });
});

test('rosterFoldChoice keeps the default-folded group under rosterUnfolded', () => {
  assert.deepEqual(h.rosterFoldChoice('state', 'idle', false, null, 'broken'), {
    storeKey: 'rosterUnfolded',
    value: '["state:idle"]',
  });
  assert.deepEqual(h.rosterFoldChoice('state', 'idle', true, null, '["state:idle"]'), {
    storeKey: 'rosterUnfolded',
    value: '[]',
  });
});

describe('updatesModel', () => {
  const NOW = Date.parse('2026-11-10T12:00:00Z');
  const fmt = { clock: () => 'CLOCK', ago: (ms, now) => (now - ms) / 3600000 + 'h ago' };
  const at = (h) => new Date(NOW - h * 3600000).toISOString();
  const host = (stacks, extra, over) =>
    Object.assign(
      {
        host: 'nuc',
        self: true,
        reachable: true,
        updates: Object.assign({ stacks, checked_at: at(2) }, extra),
      },
      over,
    );
  const roster = { nuc: [{ name: 'web' }], pi: [{ name: 'web' }] };
  const model = (perHost, r) => h.updatesModel(perHost, r || roster, NOW, fmt);
  const one = (upd, extra) => model([host(upd ? { web: { app: upd } } : {}, extra)]);
  const brief = (m) =>
    m.groups.map((g) => [g.key, g.entries.map((e) => [e.word, e.target, e.releaseNotes])]);
  const NOTICE =
    'skipper only reports updates. An update is a change in Git: once the new tag is merged, it deploys like any push.';

  test('a patch update is small', () => {
    const m = one({
      running: '1.0.0',
      latest: '1.0.1',
      in_major: '1.0.1',
      level: 'patch',
      release_notes: 'https://x/n',
    });
    assert.deepEqual(m.groups, [
      {
        key: 'small',
        title: 'Small updates',
        note: '',
        entries: [
          {
            host: 'nuc',
            stack: 'web',
            service: 'app',
            running: '1.0.0',
            target: '1.0.1',
            word: 'patch',
            releaseNotes: 'https://x/n',
            entryRollback: '',
            entryHooks: {},
          },
        ],
      },
    ]);
    assert.equal(m.empty, null);
  });

  test('a minor update is small', () => {
    const m = one({ running: '1.0.0', latest: '1.1.0', in_major: '1.1.0', level: 'minor' });
    assert.deepEqual(brief(m), [['small', [['minor', '1.1.0', '']]]]);
  });

  test('a major alone is read first and owns the release notes', () => {
    const m = one({ running: '1.0.0', latest: '2.0.0', level: 'major', release_notes: 'u' });
    assert.deepEqual(brief(m), [['major', [['major', '2.0.0', 'u']]]]);
    assert.equal(m.groups[0].title, 'Major: read first');
    assert.equal(m.groups[0].note, 'may need a manual step');
  });

  test('a minor beside a major is in both groups and only the minor has the notes', () => {
    const m = one({
      running: '1.0.0',
      latest: '2.0.0',
      in_major: '1.1.0',
      level: 'minor',
      release_notes: 'u',
    });
    assert.deepEqual(brief(m), [
      ['small', [['minor', '1.1.0', 'u']]],
      ['major', [['major', '2.0.0', '']]],
    ]);
  });

  test('a rebuild is small with the running tag and no notes', () => {
    const m = one({ running: 'v3', rebuilt: true, release_notes: 'u' });
    assert.deepEqual(brief(m), [['small', [['rebuilt', 'v3', '']]]]);
  });

  test('a rebuild beside a major is in both groups', () => {
    const m = one({ running: '1', latest: '2', level: 'major', rebuilt: true, release_notes: 'u' });
    assert.deepEqual(brief(m), [
      ['small', [['rebuilt', '1', '']]],
      ['major', [['major', '2', 'u']]],
    ]);
  });

  test('an older peer without a level lands in Small updates as update', () => {
    const m = one({ running: '1.0.0', latest: '2.0.0' });
    assert.deepEqual(brief(m), [['small', [['update', '2.0.0', '']]]]);
  });

  test('a failed check names the last good one, or that there is none', () => {
    const m = one(undefined, { stacks: {}, failed: { web: { db: at(5), app: null } } });
    assert.deepEqual(m.groups, [
      {
        key: 'unknown',
        title: 'Not known',
        note: 'the check failed',
        entries: [
          { host: 'nuc', stack: 'web', service: 'app', text: 'No good check yet' },
          { host: 'nuc', stack: 'web', service: 'db', text: 'Last good check 5h ago' },
        ],
      },
    ]);
  });

  test('a hidden update names the rule that hid it', () => {
    const m = one(undefined, {
      stacks: {},
      hidden: {
        web: {
          a: { tag: '9.0', rule: 'ignore' },
          b: { tag: '3.0', rule: 'max', limit: '2' },
        },
      },
    });
    assert.equal(m.groups[0].key, 'hidden');
    assert.equal(m.groups[0].title, 'Hidden by your rules');
    assert.equal(m.groups[0].note, 'set in Git');
    assert.deepEqual(
      m.groups[0].entries.map((e) => e.text),
      ['9.0 is hidden by update_check.ignore', '3.0 is hidden by update_check.max (2)'],
    );
  });

  test('entries order by host with this one first, then stack and service numerically', () => {
    const upd = { running: '1', latest: '1.1', in_major: '1.1', level: 'minor' };
    const stacks = { app10: { b: upd, a: upd }, app2: { z: upd } };
    const m = model([
      host(stacks, {}, { host: 'zed', self: false }),
      host({ web: { a: upd } }, {}, { host: 'beta', self: false }),
      host(stacks, {}),
    ]);
    assert.deepEqual(
      m.groups[0].entries.map((e) => `${e.host}/${e.stack}/${e.service}`),
      [
        'nuc/app2/z',
        'nuc/app10/a',
        'nuc/app10/b',
        'beta/web/a',
        'zed/app2/z',
        'zed/app10/a',
        'zed/app10/b',
      ],
    );
  });

  test('the roster entry of the same host gives rollback and hooks', () => {
    const upd = { running: '1', latest: '2', level: 'major' };
    const m = model(
      [
        host({ web: { a: upd } }, {}),
        host({ web: { a: upd }, gone: { a: upd } }, {}, { host: 'pi', self: false }),
      ],
      {
        nuc: [{ name: 'web', rollback: 'never', hooks: { pre_deploy: ['b'] } }],
        pi: [{ name: 'web', rollback: 'always' }],
      },
    );
    assert.deepEqual(
      m.groups[0].entries.map((e) => [e.host, e.stack, e.entryRollback, e.entryHooks]),
      [
        ['nuc', 'web', 'never', { pre_deploy: ['b'] }],
        ['pi', 'gone', '', null],
        ['pi', 'web', 'always', {}],
      ],
    );
  });

  test('an unreachable host contributes nothing', () => {
    const upd = { running: '1', latest: '2', level: 'major' };
    const down = host(
      { web: { a: upd } },
      { failed: { web: { a: null } }, checked_at: at(90) },
      { host: 'pi', self: false, reachable: false },
    );
    const m = model([host({}, {}), down]);
    assert.deepEqual(m.groups, []);
    assert.equal(m.head, 'checked 2h ago');
    assert.deepEqual(m.notices, [NOTICE]);
  });

  test('the head counts both kinds and takes the oldest check', () => {
    const small = { running: '1', latest: '1.1', in_major: '1.1', level: 'minor' };
    const major = { running: '1', latest: '2', level: 'major' };
    const m = model([
      host({ web: { a: small, b: small, c: major, d: major } }, {}),
      host({}, { checked_at: at(7) }, { host: 'pi', self: false }),
    ]);
    assert.equal(m.head, '2 small updates · 2 major to read first · checked 7h ago');
  });

  test('the head is singular and leaves zero parts out', () => {
    const small = { running: '1', latest: '1.1', in_major: '1.1', level: 'minor' };
    assert.equal(one(small).head, '1 small update · checked 2h ago');
    const major = { running: '1', latest: '2', level: 'major' };
    assert.equal(one(major).head, '1 major to read first · checked 2h ago');
  });

  test('the head leaves checked out without a time', () => {
    const small = { running: '1', latest: '1.1', in_major: '1.1', level: 'minor' };
    assert.equal(one(small, { checked_at: undefined }).head, '1 small update');
    assert.equal(one(small, { checked_at: '0001-01-01T00:00:00Z' }).head, '1 small update');
  });

  test('a failed check adds a notice, singular and plural', () => {
    assert.deepEqual(one(undefined, { failed: { web: { a: null } } }).notices, [
      NOTICE,
      '1 image could not be checked. It is listed as “not known” below, not as up to date.',
    ]);
    assert.deepEqual(one(undefined, { failed: { web: { a: null, b: null } } }).notices, [
      NOTICE,
      '2 images could not be checked. They are listed as “not known” below, not as up to date.',
    ]);
  });

  test('empty without any stack on a reachable host', () => {
    const down = host({}, {}, { host: 'pi', reachable: false });
    const m = model([host({}, {}, { updates: null }), down], { nuc: [], pi: [{ name: 'web' }] });
    assert.deepEqual(m.empty, { text: 'No stack, no updates', sub: '' });
    assert.deepEqual(model([host({}, {}, { updates: null })], {}).empty, m.empty);
  });

  test('empty when no host has an update snapshot', () => {
    const m = model([host({}, {}, { updates: null })]);
    assert.deepEqual(m.empty, {
      text: 'No update check has run',
      sub: 'The update check is off or has not finished its first run.',
    });
    assert.equal(m.head, '');
  });

  test('empty when everything is up to date, also with a bare snapshot', () => {
    const m = model([host(undefined, {})]);
    assert.deepEqual(m.empty, {
      text: 'Everything is up to date',
      sub: 'No newer image for any running service.',
    });
    assert.deepEqual(m.groups, []);
  });

  test('a host nothing was checked on is named and nothing is up to date', () => {
    const pi = host({}, {}, { host: 'pi', self: false, updates: null });
    const mixed = model([host({}, {}), pi]);
    assert.equal(mixed.empty, null);
    assert.deepEqual(mixed.notices, [
      NOTICE,
      'No update check has run on pi, so its images are not listed here.',
    ]);
    const nas = host({}, {}, { host: 'nas', self: false, updates: null });
    const two = model([host({}, {}), pi, nas], Object.assign({ nas: [{ name: 'web' }] }, roster));
    assert.equal(
      two.notices[1],
      'No update check has run on nas, pi, so their images are not listed here.',
    );
  });

  test('an unchecked host without stacks is not named', () => {
    const pi = host({}, {}, { host: 'pi', self: false, updates: null });
    const m = model([host({}, {}), pi], { nuc: [{ name: 'web' }] });
    assert.deepEqual(m.notices, [NOTICE]);
    assert.equal(m.empty.text, 'Everything is up to date');
  });

  test('a listed update counts as a stack without a roster', () => {
    const m = model([host({ web: { a: { running: '1', latest: '2' } } }, {})], {});
    assert.equal(m.empty, null);
    assert.equal(m.groups.length, 1);
  });
});

describe('the Updates tab and its entries', () => {
  const model = {
    groups: [
      { key: 'small', entries: [{ host: 'a', stack: 'db', service: 'pg' }] },
      {
        key: 'major',
        entries: [
          { host: 'a', stack: 'db', service: 'pg' },
          { host: 'b', stack: 'mq', service: 'broker' },
        ],
      },
      { key: 'unknown', entries: [{ host: 'a', stack: 'dark', service: 'app', text: 'x' }] },
    ],
  };

  test('tabUpdates names the count and caps the pill', () => {
    assert.deepEqual(h.tabUpdates(0), { pill: '', label: 'Updates' });
    assert.deepEqual(h.tabUpdates(1), { pill: '1', label: 'Updates, 1 available' });
    assert.deepEqual(h.tabUpdates(99), { pill: '99', label: 'Updates, 99 available' });
    assert.deepEqual(h.tabUpdates(100), { pill: '99+', label: 'Updates, 100 available' });
  });

  test('updatesCount counts the small and major entries only', () => {
    assert.equal(h.updatesCount(model), 3);
    assert.equal(h.updatesCount({ groups: [] }), 0);
  });

  test('updateKey tells the groups of one service apart', () => {
    assert.equal(h.updateKey('a', 'db', 'pg', 'small'), 'a/db/pg/small');
  });

  test('firstUpdateKey is the first entry of the stack that opens', () => {
    assert.equal(h.firstUpdateKey(model, 'a', 'db'), 'a/db/pg/small');
    assert.equal(h.firstUpdateKey(model, 'b', 'mq'), 'b/mq/broker/major');
    assert.equal(h.firstUpdateKey(model, 'a', 'mq'), '');
    assert.equal(h.firstUpdateKey(model, 'a', 'dark'), '');
  });
});

describe('updateAdvice', () => {
  const entry = (over) =>
    Object.assign(
      {
        service: 'app',
        target: '1.0.1',
        word: 'patch',
        releaseNotes: '',
        entryRollback: 'always',
        entryHooks: {},
      },
      over,
    );
  const NO_HOOK =
    'Nothing runs before the deploy: this stack has no pre_deploy hook, so no backup is taken.';

  test('the four parts of a tag update', () => {
    assert.deepEqual(h.updateAdvice(entry()), {
      apply:
        'Change the tag of app to 1.0.1 in the stack’s compose file in Git and push. skipper deploys it like any push.',
      before: NO_HOOK,
      fails: 'If it fails, skipper puts the old version back and holds the change.',
      know: '',
    });
  });

  test('a rebuild asks for a new reference', () => {
    assert.equal(
      h.updateAdvice(entry({ word: 'rebuilt' })).apply,
      'The tag did not change, only the image behind it. skipper pulls only when the image reference changes in Git: pin the new digest or change the tag, then push.',
    );
  });

  test('a major warns, and points at release notes only when it has them', () => {
    const warn = 'A major version can need a manual step.';
    assert.equal(h.updateAdvice(entry({ word: 'major' })).know, warn);
    assert.equal(
      h.updateAdvice(entry({ word: 'major', releaseNotes: 'u' })).know,
      warn + ' Read the release notes first.',
    );
  });

  test('each rollback value, without the word again', () => {
    const fails = (entryRollback) => h.updateAdvice(entry({ entryRollback })).fails;
    assert.equal(
      fails('never'),
      'If it fails, the new version stays running. skipper does not roll this stack back.',
    );
    assert.equal(
      fails('patch_only'),
      'If it fails, skipper puts the old version back only if the change is a patch update; otherwise the new version stays running. Either way the change is held.',
    );
    assert.equal(fails(''), '');
    assert.equal(fails('toString'), '');
  });

  test('the hooks', () => {
    const before = (entryHooks) => h.updateAdvice(entry({ entryHooks })).before;
    assert.equal(before({ pre_deploy: ['a', 'b'] }), 'Before the deploy this runs: a and 1 more');
    assert.equal(before({ post_deploy: ['a'] }), NO_HOOK);
    assert.equal(before(null), '');
  });
});

describe('pushesFrom', () => {
  const S = h.STATUS;
  const at = (n) => new Date(Date.UTC(2026, 11, 1, 10, n)).toISOString();
  const ev = (id, stack, status, over) =>
    Object.assign({ id, stack, status, timestamp: at(id), head: 'aaa', run: 1000 }, over);
  const shape = (entries) =>
    entries.map((e) => [e.id, e.kind, e.items.map((i) => i.stack + ':' + i.status)]);

  test('one push holds its stacks, the pseudo stack first', () => {
    const got = h.pushesFrom(
      [
        ev(1, 'web', S.SUCCESS),
        ev(2, 'db', S.SUCCESS),
        ev(3, '_nixos', S.SUCCESS),
        ev(4, 'app', S.SUCCESS),
      ],
      'nas',
      {},
    );
    assert.deepEqual(shape(got), [
      ['nas:aaa', 'push', ['_nixos:success', 'app:success', 'db:success', 'web:success']],
    ]);
    assert.equal(got[0].host, 'nas');
    assert.equal(got[0].head, 'aaa');
    assert.equal(got[0].run, 1000);
    assert.equal(got[0].at, at(4));
  });

  test('a deploy in flight is an item, and its outcome replaces it', () => {
    const flying = [ev(1, 'web', S.DEPLOYING)];
    assert.deepEqual(shape(h.pushesFrom(flying, 'nas', {})), [
      ['nas:aaa', 'push', ['web:deploying']],
    ]);
    const done = flying.concat(ev(2, 'web', S.SUCCESS));
    assert.deepEqual(shape(h.pushesFrom(done, 'nas', {})), [['nas:aaa', 'push', ['web:success']]]);
  });

  test('a queued change resumed under a later head stays with its push', () => {
    const got = h.pushesFrom(
      [
        ev(1, 'web', S.QUEUED, { commit: 'c1' }),
        ev(2, 'web', S.SUCCESS, { commit: 'c1', head: 'bbb' }),
      ],
      'nas',
      {},
    );
    assert.deepEqual(shape(got), [['nas:aaa', 'push', ['web:success']]]);
    assert.equal(h.pushAnswer(got[0], {}, h.newestDeploys(got[0].items)).key, 'live');
  });

  test('a deploy in flight under a later head is a push of its own until its commit is known', () => {
    const files = { changed_files: ['web/docker-compose.yml'] };
    const flying = [
      ev(1, 'web', S.FAILED, { commit: 'c1', ...files }),
      ev(2, 'web', S.DEPLOYING, { head: 'bbb', ...files }),
    ];
    assert.deepEqual(shape(h.pushesFrom(flying, 'nas', {})), [
      ['nas:bbb', 'push', ['web:deploying']],
      ['nas:aaa', 'push', ['web:failed']],
    ]);
    const fixed = flying.concat(ev(3, 'web', S.SUCCESS, { commit: 'c2', head: 'bbb' }));
    assert.deepEqual(shape(h.pushesFrom(fixed, 'nas', {})), [
      ['nas:bbb', 'push', ['web:success']],
      ['nas:aaa', 'push', ['web:failed']],
    ]);
    const retried = flying.concat(ev(3, 'web', S.SUCCESS, { commit: 'c1', head: 'bbb' }));
    assert.deepEqual(shape(h.pushesFrom(retried, 'nas', {})), [
      ['nas:aaa', 'push', ['web:success']],
    ]);
  });

  test('entries of the same instant are ordered by event id as a number, newest first', () => {
    const got = h.pushesFrom(
      [
        ev(9, 'old', S.REMOVED, { timestamp: at(1) }),
        ev(10, 'gone', S.REMOVED, { timestamp: at(1) }),
      ],
      'nas',
      {},
    );
    assert.deepEqual(
      got.map((e) => e.id),
      ['nas:e10', 'nas:e9'],
    );
  });

  test('a failure followed by a newer commit keeps its failure', () => {
    const got = h.pushesFrom(
      [
        ev(1, 'web', S.FAILED, { commit: 'c1' }),
        ev(2, 'web', S.SUCCESS, { commit: 'c2', head: 'bbb' }),
      ],
      'nas',
      {},
    );
    assert.deepEqual(shape(got), [
      ['nas:bbb', 'push', ['web:success']],
      ['nas:aaa', 'push', ['web:failed']],
    ]);
  });

  test('an overtaken waiting change is dropped with its empty entry', () => {
    const got = h.pushesFrom(
      [
        ev(1, 'web', S.QUEUED, { commit: 'c1' }),
        ev(2, 'web', S.SUCCESS, { commit: 'c2', head: 'bbb' }),
      ],
      'nas',
      null,
    );
    assert.deepEqual(shape(got), [['nas:bbb', 'push', ['web:success']]]);
  });

  test('a withdrawn waiting change is dropped, an unknown queue keeps it', () => {
    const events = [ev(1, 'web', S.QUEUED)];
    assert.deepEqual(h.pushesFrom(events, 'nas', {}), []);
    assert.deepEqual(shape(h.pushesFrom(events, 'nas', null)), [
      ['nas:aaa', 'push', ['web:queued']],
    ]);
    assert.deepEqual(shape(h.pushesFrom(events, 'nas', { web: {} })), [
      ['nas:aaa', 'push', ['web:queued']],
    ]);
  });

  test('a blocked stack waits, dated by its run', () => {
    const run = Date.UTC(2026, 11, 1, 9, 0);
    const got = h.pushesFrom([ev(1, 'web', S.BLOCKED, { run })], 'nas', { web: {} });
    assert.equal(got[0].at, new Date(run).toISOString());
    assert.equal(h.pushAnswer(got[0], {}, {}).key, 'notyet');
    const noRun = h.pushesFrom([ev(1, 'web', S.BLOCKED, { run: 0 })], 'nas', null);
    assert.equal(noRun[0].at, at(1));
  });

  test('a replaced event and a held one never appear', () => {
    const got = h.pushesFrom(
      [
        ev(1, 'web', S.FAILED),
        ev(2, 'web', S.FAILED, { supersedes_id: 1 }),
        ev(3, 'web', S.HELD, { head: 'bbb' }),
      ],
      'nas',
      {},
    );
    assert.deepEqual(
      got.map((e) => e.items.map((i) => i.id)),
      [[2]],
    );
  });

  test('a skipped run of a new head is an entry of its own, of a known head is not', () => {
    const got = h.pushesFrom(
      [
        ev(1, 'web', S.SUCCESS),
        ev(2, 'web', S.SKIPPED),
        ev(3, 'web', S.SKIPPED, { head: 'bbb' }),
        ev(4, 'db', S.SKIPPED, { head: 'bbb' }),
        ev(5, 'web', S.SKIPPED, { head: 'bbb' }),
        ev(6, 'web', S.SKIPPED, { head: '' }),
      ],
      'nas',
      {},
    );
    assert.deepEqual(shape(got), [
      ['nas:bbb', 'nothing', ['db:skipped', 'web:skipped']],
      ['nas:aaa', 'push', ['web:success']],
    ]);
    assert.equal(got[0].at, at(3));
  });

  test('a skipped run of a head known from a heal is left out', () => {
    const got = h.pushesFrom([ev(1, 'web', S.HEALED), ev(2, 'web', S.SKIPPED)], 'nas', {});
    assert.deepEqual(shape(got), [['nas:e1', 'heal', ['web:healed']]]);
  });

  test('the first head seen is not called nothing', () => {
    assert.deepEqual(h.pushesFrom([ev(1, 'web', S.SKIPPED)], 'nas', {}), []);
  });

  test('removals and heals are entries of their own, a push of only a removal', () => {
    const got = h.pushesFrom(
      [ev(1, 'old', S.REMOVED), ev(2, 'web', S.HEALED), ev(3, 'db', S.HEAL_EXHAUSTED)],
      'nas',
      {},
    );
    assert.deepEqual(shape(got), [
      ['nas:e3', 'heal', ['db:heal_exhausted']],
      ['nas:e2', 'heal', ['web:healed']],
      ['nas:e1', 'removed', ['old:removed']],
    ]);
  });

  test('a push that only removed a stack is a removal entry', () => {
    const got = h.pushesFrom([ev(1, 'old', S.REMOVED)], 'nas', {});
    assert.deepEqual(shape(got), [['nas:e1', 'removed', ['old:removed']]]);
  });

  test('without a head the run names the push, without both the event', () => {
    const got = h.pushesFrom(
      [
        ev(1, 'web', S.SUCCESS, { head: '' }),
        ev(2, 'db', S.SUCCESS, { head: '' }),
        ev(3, 'app', S.SUCCESS, { head: undefined, run: undefined }),
      ],
      'nas',
      {},
    );
    assert.deepEqual(
      got.map((e) => [e.id, e.run, e.head]),
      [
        ['nas:e3', 0, ''],
        ['nas:r1000', 1000, ''],
      ],
    );
  });

  test('entries at the same instant order by id', () => {
    const got = h.pushesFrom(
      [
        ev(1, 'web', S.SUCCESS, { head: 'aaa', timestamp: at(1) }),
        ev(2, 'db', S.SUCCESS, { head: 'bbb', timestamp: at(1) }),
      ],
      'nas',
      {},
    );
    assert.deepEqual(
      got.map((e) => e.id),
      ['nas:bbb', 'nas:aaa'],
    );
  });

  test('order of the input does not matter and the input is not changed', () => {
    const events = [ev(2, 'web', S.SUCCESS), ev(1, 'web', S.DEPLOYING)];
    const before = JSON.stringify(events);
    assert.deepEqual(shape(h.pushesFrom(events, 'nas', {})), [
      ['nas:aaa', 'push', ['web:success']],
    ]);
    assert.equal(JSON.stringify(events), before);
  });

  test('no events, no entries', () => {
    assert.deepEqual(h.pushesFrom([], 'nas', null), []);
  });
});

describe('pushAnswer', () => {
  const S = h.STATUS;
  const entry = (statuses, kind) => ({
    kind: kind || 'push',
    items: statuses.map((status, i) => ({ id: i + 1, stack: 's' + i, status })),
  });
  const key = (statuses, kind, health, newest) =>
    h.pushAnswer(entry(statuses, kind), health || {}, newest || {}).key;
  const sick = { s0: { status: h.HEALTH.UNHEALTHY } };

  test('each answer', () => {
    assert.equal(key([S.REMOVED], 'removed'), 'removed');
    assert.equal(key([S.HEALED], 'heal'), 'healed');
    assert.equal(key([S.HEAL_EXHAUSTED], 'heal'), 'gaveup');
    assert.equal(key([S.SKIPPED], 'nothing'), 'nothing');
    assert.equal(key([S.DEPLOYING]), 'deploying');
    assert.equal(key([S.ROLLED_BACK]), 'notlive');
    assert.equal(key([S.QUEUED]), 'notyet');
    assert.equal(key([S.BLOCKED]), 'notyet');
    assert.equal(key([S.SUCCESS], 'push', sick, { s0: 1 }), 'unhealthy');
    assert.equal(key([S.SUCCESS]), 'live');
  });

  test('a failed stack outranks a queued one', () => {
    assert.equal(key([S.QUEUED, S.FAILED]), 'notlive');
  });

  test('a superseded success is live however the stack is now', () => {
    assert.equal(key([S.SUCCESS], 'push', sick, { s0: 9 }), 'live');
    assert.equal(key([S.SUCCESS], 'push', { s0: { status: h.HEALTH.HEALTHY } }, { s0: 1 }), 'live');
  });

  test('answerChips adds all to the answer chips', () => {
    const chips = {
      deploying: ['all', 'waiting'],
      notlive: ['all', 'problems'],
      notyet: ['all', 'waiting'],
      unhealthy: ['all', 'problems'],
      live: ['all', 'live'],
      nothing: ['all', 'nothing'],
      healed: ['all', 'selfheal'],
      gaveup: ['all', 'problems', 'selfheal'],
      removed: ['all', 'removed'],
    };
    assert.deepEqual(Object.keys(h.PUSH_ANSWER), Object.keys(chips));
    Object.entries(chips).forEach(([k, want]) =>
      assert.deepEqual(h.answerChips(h.PUSH_ANSWER[k]), want, k),
    );
  });

  test('statusChips names the answer chips of every deploy status', () => {
    const want = {
      failed: ['all', 'problems'],
      rolled_back: ['all', 'problems'],
      rolled_back_unhealthy: ['all', 'problems'],
      heal_exhausted: ['all', 'problems', 'selfheal'],
      queued: ['all', 'waiting'],
      blocked: ['all', 'waiting'],
      deploying: ['all', 'waiting'],
      success: ['all', 'live'],
      healed: ['all', 'selfheal'],
      removed: ['all', 'removed'],
      skipped: ['all', 'nothing'],
      held: ['all'],
      no_such_status: ['all'],
      constructor: ['all'],
    };
    Object.entries(want).forEach(([status, chips]) =>
      assert.deepEqual(h.statusChips(status), chips, status),
    );
  });

  test('statusChipCounts counts every row under each of its chips', () => {
    assert.deepEqual(h.statusChipCounts(['heal_exhausted', 'failed', 'success', 'held']), {
      all: 4,
      problems: 2,
      waiting: 0,
      live: 1,
      selfheal: 1,
      removed: 0,
      nothing: 0,
    });
    assert.equal(h.statusChipCounts([]).all, 0);
  });

  test('every chip an answer names exists', () => {
    assert.deepEqual(
      h.PUSH_CHIPS.map((c) => c.join(':')),
      [
        'all:All',
        'problems:Problems',
        'waiting:Waiting',
        'live:Live',
        'selfheal:Self-heal',
        'removed:Removed',
        'nothing:Nothing to deploy',
      ],
    );
  });

  test('newestDeploys ignores heals, removals and waiting', () => {
    const got = h.newestDeploys([
      { id: 5, stack: 'web', status: S.SUCCESS },
      { id: 3, stack: 'web', status: S.FAILED },
      { id: 7, stack: 'web', status: S.HEALED },
      { id: 8, stack: 'web', status: S.QUEUED },
      { id: 9, stack: 'db', status: S.REMOVED },
      { id: 2, stack: 'app', status: S.ROLLED_BACK },
      { id: 4, stack: 'app', status: S.ROLLED_BACK_UNHEALTHY },
    ]);
    assert.deepEqual(got, { web: 5, app: 4 });
  });

  test('pushEventFromRecord renames the commit and keeps the file count', () => {
    const rec = { id: 1, stack: 'web', commit_sha: 'c1', changed_files: 3 };
    assert.deepEqual(h.pushEventFromRecord(rec), {
      id: 1,
      stack: 'web',
      commit_sha: 'c1',
      commit: 'c1',
      changed_files: 3,
    });
    assert.equal(h.pushEventFromRecord({ id: 2 }).commit, '');
    assert.equal(rec.changed_files, 3);
  });
});

describe('tabNeed', () => {
  test('nothing to do means no pill and the plain name', () => {
    assert.deepEqual(h.tabNeed(0), { pill: '', label: 'Now' });
  });
  test('the pill and the name carry the count', () => {
    assert.deepEqual(h.tabNeed(1), { pill: '1', label: 'Now, 1 need you' });
    assert.deepEqual(h.tabNeed(99), { pill: '99', label: 'Now, 99 need you' });
  });
  test('from 100 the pill says 99+ and the name keeps the number', () => {
    assert.deepEqual(h.tabNeed(100), { pill: '99+', label: 'Now, 100 need you' });
  });
});

describe('nowModel', () => {
  const fmt = {
    clock: (ms) => new Date(ms).toISOString().slice(11, 16),
    seen: (ms) => `seen(${new Date(ms).toISOString().slice(0, 16)})`,
    ago: () => '1h ago',
  };
  const NOW = Date.parse('2026-12-24T12:00:00Z');
  const HOME = { name: 'nuc', url: '', self: true, reachable: true, stale: false, lastSeen: '' };
  const peer = (name, over) => ({
    name,
    url: 'https://' + name,
    self: false,
    reachable: true,
    stale: false,
    lastSeen: '',
    ...over,
  });
  const LIVE = { connected: true, asOfMs: NOW, deploying: false };

  // A row as the view builds it: the state comes from stackState, never written by hand.
  function row(name, kind, over = {}) {
    const inputs = {
      need: { entry: { last_status: 'success' }, health: { status: 'unhealthy' } },
      wait: { entry: { last_status: 'success' }, health: { status: 'starting' } },
      ok: { entry: { last_status: 'success' }, health: { status: 'healthy' } },
      look: { entry: { last_status: 'success', healed_7d: 3 }, health: { status: 'healthy' } },
      changed: {
        entry: { last_status: 'success', deviation: { items: [{ service: 'web' }] } },
        health: { status: 'healthy' },
      },
      idle: { entry: { disabled: true }, health: undefined },
      unknown: { entry: { last_status: 'success' }, health: undefined },
      unknownLook: { entry: { last_status: 'success', healed_7d: 3 }, health: undefined },
      pending: {
        entry: { last_status: 'success', pending_change: { to: 'def' } },
        health: { status: 'healthy' },
      },
      retryStopped: {
        entry: { last_status: 'failed', held: { retry_at: '2026-12-24T12:05:00Z' } },
        health: { status: 'stopped' },
      },
      retryUnhealthy: {
        entry: { last_status: 'failed', held: { retry_at: '2026-12-24T12:05:00Z' } },
        health: { status: 'unhealthy' },
      },
      retryUnknown: {
        entry: { last_status: 'failed', held: { retry_at: '2026-12-24T12:05:00Z' } },
        health: undefined,
      },
      nextStopped: {
        entry: { last_status: 'success' },
        health: { status: 'stopped' },
        upcoming: true,
      },
      nextNew: { entry: {}, health: { status: 'stopped' }, upcoming: true },
      nextNewUnhealthy: { entry: {}, health: { status: 'unhealthy' }, upcoming: true },
      deployingStopped: {
        entry: { last_status: 'success' },
        health: { status: 'stopped' },
        deploying: true,
      },
      stale: { entry: { last_status: 'failed' }, health: { status: 'unhealthy' }, hostLost: true },
    };
    const i = inputs[kind];
    const input = {
      entry: { name, ...i.entry },
      health: i.health,
      autosyncOn: true,
      deploying: !!i.deploying,
      upcoming: !!i.upcoming,
      hostLost: !!i.hostLost,
      nowMs: NOW,
    };
    const host = over.host || 'nuc';
    return {
      host,
      self: host === 'nuc',
      entry: input.entry,
      state: h.stackState(input, fmt),
      input,
    };
  }
  const model = (rows, o = {}) =>
    h.nowModel(rows, o.orphans || [], o.hosts || [HOME], { ...LIVE, ...o.live }, fmt, o.failing);

  test('headline: need, singular and plural, outranks a running deploy', () => {
    const one = model([row('a', 'need'), row('b', 'wait')], { live: { deploying: true } });
    assert.equal(one.headline, '1 stack needs you');
    assert.equal(one.tone, 'bad');
    assert.equal(model([row('a', 'need'), row('b', 'need')]).headline, '2 stacks need you');
  });

  test('nowFailures lists this host first, then live peers only', () => {
    const snap = (failing) => ({ stacks: { failing } });
    const peers = {
      peers: [
        { name: 'host-b', reachable: true, state: snap(['_config']) },
        { name: 'host-c', reachable: false, state: snap(['_nixos']) },
        { name: 'host-d', reachable: true, stale: true, state: snap(['_nixos']) },
        { name: 'host-e', reachable: true, state: {} },
      ],
    };
    assert.deepEqual(h.nowFailures('nuc', ['_nixos'], peers), [
      { host: 'nuc', self: true, name: '_nixos' },
      { host: 'host-b', self: false, name: '_config' },
    ]);
    assert.deepEqual(h.nowFailures('', undefined, null), []);
  });

  test('a standing failure needs you, first in its group, and counts on its host', () => {
    const failing = [
      { host: 'nuc', self: true, name: '_nixos' },
      { host: 'nuc', self: true, name: '_config' },
      { host: 'nuc', self: true, name: '_project_dir' },
      { host: 'nuc', self: true, name: 'ghost' },
    ];
    const m = model([row('a', 'need'), row('b', 'ok')], { failing });
    assert.equal(m.headline, '5 things need you');
    assert.equal(m.tone, 'bad');
    assert.equal(m.groups[0].key, 'need');
    assert.deepEqual(
      m.groups[0].entries.map((e) => [e.kind, e.name, e.sentence]),
      [
        ['failure', '_nixos', 'The NixOS rebuild failed.'],
        ['failure', '_config', 'The stack configuration could not be applied.'],
        ['failure', '_project_dir', 'The project directory could not be fast-forwarded.'],
        ['failure', 'ghost', 'Left out by an error in its configuration.'],
        ['stack', 'a', m.groups[0].entries[4].sentence],
      ],
    );
    assert.equal(m.hostsCard.lines[0].text, '5 need you · 1 healthy');
  });

  test('a standing failure is told with no stack at all, a single one as one thing', () => {
    const m = model([], { failing: [{ host: 'nuc', self: true, name: '_config' }] });
    assert.equal(m.empty, false);
    assert.equal(m.headline, '1 thing needs you');
    assert.equal(m.groups[0].entries.length, 1);
  });

  test('an excluded stack counts as a stack, and a name with a roster row is listed once', () => {
    const ghost = model([row('a', 'ok')], {
      failing: [{ host: 'nuc', self: true, name: 'ghost' }],
    });
    assert.equal(ghost.headline, '1 stack needs you');
    const doubled = model([row('a', 'need')], {
      failing: [{ host: 'nuc', self: true, name: 'a' }],
    });
    assert.equal(doubled.groups[0].entries.length, 1);
  });

  test('headline: a running deploy outranks waiting stacks', () => {
    const m = model([row('a', 'wait')], { live: { deploying: true } });
    assert.equal(m.headline, 'Nothing is broken, a deploy is running');
    assert.equal(m.tone, 'accent');
  });

  test('headline: waiting, singular and plural', () => {
    const one = model([row('a', 'wait'), row('b', 'ok')]);
    assert.equal(one.headline, 'Nothing is broken, 1 stack waits');
    assert.equal(one.tone, 'warn');
    assert.equal(
      model([row('a', 'wait'), row('b', 'wait')]).headline,
      'Nothing is broken, 2 stacks wait',
    );
  });

  test('headline: healthy, singular and plural, look counts as healthy', () => {
    const one = model([row('a', 'ok')]);
    assert.equal(one.headline, 'Your stack is healthy');
    assert.equal(one.tone, 'ok');
    assert.equal(one.sub, 'It runs what Git asks for · updated just now');
    const two = model([row('a', 'ok'), row('b', 'look')]);
    assert.equal(two.headline, 'All 2 stacks are healthy');
    assert.equal(two.sub, 'They run what Git asks for · updated just now');
    assert.equal(two.empty, false);
  });

  test('health not known: only such stacks are never called healthy', () => {
    const m = model([row('a', 'unknown'), row('b', 'unknown'), row('c', 'unknownLook')]);
    assert.equal(m.headline, 'Nothing needs you');
    assert.equal(m.tone, 'muted');
    assert.equal(m.sub, '3 health not known · updated just now');
    assert.equal(m.hostsCard.lines[0].text, '3 health not known');
  });

  test('health not known: mixed with healthy stacks', () => {
    const m = model([row('a', 'ok'), row('b', 'unknown'), row('c', 'idle')]);
    assert.equal(m.headline, 'Nothing needs you');
    assert.equal(
      m.sub,
      '1 healthy · 1 health not known · 1 parked or not deployed · updated just now',
    );
    assert.equal(m.hostsCard.lines[0].text, '1 healthy · 1 health not known · 1 not deployed');
  });

  test('health not known: counted apart under a waiting headline', () => {
    const m = model([row('a', 'wait'), row('b', 'unknown')]);
    assert.equal(m.headline, 'Nothing is broken, 1 stack waits');
    assert.equal(m.sub, '1 waiting, 0 healthy · 1 health not known · updated just now');
  });

  test('sub line: a healthy stack with a change not live drops the “run” sentence', () => {
    const m = model([row('a', 'pending'), row('b', 'ok')]);
    assert.equal(m.headline, 'All 2 stacks are healthy');
    assert.equal(m.sub, 'updated just now');
  });

  test('a waiting stack with no healthy container needs you', () => {
    for (const kind of ['retryStopped', 'retryUnhealthy', 'nextStopped', 'nextNewUnhealthy']) {
      const m = model([row('a', kind)]);
      assert.equal(m.headline, '1 stack needs you', kind);
      assert.deepEqual(
        m.groups.map((g) => g.key),
        ['need'],
        kind,
      );
      assert.equal(m.hostsCard.lines[0].text, '1 needs you', kind);
    }
  });

  test('a waiting stack stays waiting when nothing says it is down', () => {
    for (const kind of ['retryUnknown', 'nextNew', 'deployingStopped']) {
      const m = model([row('a', kind)]);
      assert.equal(m.headline, 'Nothing is broken, 1 stack waits', kind);
    }
  });

  test('headline: only parked stacks', () => {
    const m = model([row('a', 'idle'), row('b', 'idle')]);
    assert.equal(m.headline, 'No stack is deployed');
    assert.equal(m.tone, 'muted');
    assert.equal(m.sub, '2 parked or not deployed · updated just now');
    assert.equal(m.empty, false);
  });

  test('empty: no row on a reachable host, even with a deploy, an orphan or stale rows', () => {
    for (const rows of [[], [row('a', 'stale', { host: 'nas' })]]) {
      const m = model(rows, {
        orphans: [{ project: 'old', class: 'orphaned' }],
        hosts: [HOME, peer('nas', { reachable: false })],
        live: { deploying: true },
      });
      assert.equal(m.empty, true);
      assert.equal(m.headline, '');
      assert.equal(m.sub, '');
      assert.deepEqual(m.groups, []);
      assert.equal(m.hostsCard.title, '0 stacks on 2 hosts');
    }
  });

  test('sub line: counts, changed, idle, hosts and time, in that order', () => {
    const rows = [
      row('a', 'need'),
      row('b', 'wait'),
      row('c', 'ok'),
      row('d', 'changed'),
      row('e', 'idle'),
      row('f', 'stale', { host: 'nas' }),
    ];
    const m = model(rows, {
      hosts: [HOME, peer('nas', { reachable: false }), peer('pi')],
    });
    assert.equal(
      m.sub,
      '1 waiting, 2 healthy · 1 changed on the host · 1 parked or not deployed · ' +
        '2 of 3 hosts reachable · updated just now',
    );
  });

  test('sub line: healthy but changed drops the “run” sentence', () => {
    const m = model([row('a', 'changed'), row('b', 'ok')]);
    assert.equal(m.sub, '1 changed on the host · updated just now');
  });

  test('sub line: not connected shows the time of the last message, or nothing', () => {
    const off = model([row('a', 'wait')], { live: { connected: false } });
    assert.equal(off.sub, '1 waiting, 0 healthy · as of seen(2026-12-24T12:00)');
    const never = model([row('a', 'wait')], { live: { connected: false, asOfMs: 0 } });
    assert.equal(never.sub, '1 waiting, 0 healthy');
  });

  test('a stale row is counted nowhere and listed nowhere', () => {
    const m = model([row('a', 'ok'), row('b', 'stale', { host: 'nas' })], {
      hosts: [HOME, peer('nas', { stale: true })],
    });
    assert.equal(m.headline, 'Your stack is healthy');
    assert.equal(m.sub, 'It runs what Git asks for · 1 of 2 hosts reachable · updated just now');
    assert.deepEqual(m.groups, []);
    assert.equal(m.hostsCard.title, '1 stack on 2 hosts');
  });

  test('groups: order, membership, notes and empty ones left out', () => {
    const m = model([
      row('d', 'look'),
      row('c', 'ok'),
      row('b', 'wait'),
      row('a', 'need'),
      row('e', 'idle'),
    ]);
    assert.deepEqual(
      m.groups.map((g) => [g.key, g.title, g.note, g.entries.map((e) => e.name)]),
      [
        ['need', 'Needs you', '', ['a']],
        ['wait', 'Waiting', 'nothing is down', ['b']],
        ['look', 'Worth a look', 'no hurry', ['d']],
      ],
    );
    assert.deepEqual(
      model([row('a', 'wait')]).groups.map((g) => g.key),
      ['wait'],
    );
  });

  test('entry: word, tone, sentence and tags come from the state and its story', () => {
    const r = row('a', 'look');
    const [e] = model([r]).groups[0].entries;
    assert.equal(e.kind, 'stack');
    assert.equal(e.host, 'nuc');
    assert.equal(e.word, 'healthy');
    assert.equal(e.tone, 'ok');
    assert.equal(e.compare, 'same');
    assert.equal(e.sentence, 'Healthy now, but skipper had to heal it 3 times in 7 days.');
    assert.deepEqual(e.tags, [{ kind: 'healed', text: 'healed 3× in 7 d' }]);
    assert.equal(e.roster, r.entry);
  });

  test('orphans: only class orphaned is listed, after the look rows, sorted by name', () => {
    const orphans = [
      { project: 'zz', class: 'orphaned' },
      { project: 'other', class: 'unmanaged' },
      { project: 'aa', class: 'orphaned' },
    ];
    const m = model([row('mm', 'look')], { orphans });
    assert.deepEqual(
      m.groups[0].entries.map((e) => e.name),
      ['mm', 'aa', 'zz'],
    );
    assert.deepEqual(m.groups[0].entries[1], {
      kind: 'orphan',
      host: 'nuc',
      name: 'aa',
      word: 'not in Git',
      tone: 'muted',
      sentence: 'Runs on this host, but is not in Git.',
      tags: [],
      compare: '',
      roster: null,
      slot: m.groups[0].entries[1].slot,
    });
    assert.equal(h.nowModel([row('a', 'ok')], null, [HOME], LIVE, fmt).groups.length, 0);
  });

  test('inside a group: this host first, then host name, then stack name', () => {
    const hosts = [HOME, peer('zeta'), peer('alpha')];
    const m = model(
      [
        row('b', 'need', { host: 'zeta' }),
        row('z', 'need', { host: 'alpha' }),
        row('c', 'need'),
        row('a', 'need', { host: 'zeta' }),
        row('B', 'need'),
      ],
      { hosts },
    );
    assert.deepEqual(
      m.groups[0].entries.map((e) => e.host + '/' + e.name),
      ['nuc/B', 'nuc/c', 'alpha/z', 'zeta/a', 'zeta/b'],
    );
    const slots = h.assignHostColors(hosts.map((x) => x.name));
    assert.equal(m.groups[0].entries[2].slot, slots.alpha);
  });

  test('hosts card title: one stack, one host, several hosts', () => {
    assert.equal(model([row('a', 'ok')]).hostsCard.title, '1 stack');
    assert.equal(model([row('a', 'ok'), row('b', 'idle')]).hostsCard.title, '2 stacks');
    const hosts = [HOME, peer('nas'), peer('pi')];
    assert.equal(model([row('a', 'ok')], { hosts }).hostsCard.title, '1 stack on 3 hosts');
  });

  test('hosts card line: all non-zero parts, one part, and none', () => {
    const m = model(
      [
        row('a', 'need'),
        row('b', 'wait'),
        row('c', 'look'),
        row('d', 'changed'),
        row('e', 'idle'),
        row('f', 'ok', { host: 'nas' }),
      ],
      { hosts: [HOME, peer('nas'), peer('pi')] },
    );
    assert.deepEqual(m.hostsCard.lines, [
      {
        host: 'nuc',
        reachable: true,
        text: '1 needs you · 1 waiting · 2 healthy · 1 not deployed · 1 changed on host',
      },
      { host: 'nas', reachable: true, text: '1 healthy' },
      { host: 'pi', reachable: true, text: '' },
    ]);
    assert.equal(model([row('a', 'need'), row('b', 'need')]).hostsCard.lines[0].text, '2 need you');
  });

  test('hosts card: an unreachable or stale host says only when it was last known', () => {
    const lastSeen = '2026-12-24T08:30:00Z';
    const m = model([row('a', 'stale', { host: 'nas' }), row('b', 'ok')], {
      hosts: [HOME, peer('nas', { reachable: false, lastSeen }), peer('pi', { stale: true })],
    });
    assert.deepEqual(m.hostsCard.lines.slice(1), [
      { host: 'nas', reachable: false, text: 'last known seen(2026-12-24T08:30)' },
      { host: 'pi', reachable: false, text: 'not reachable' },
    ]);
  });

  test('a single host without a name is called “This host” on the card', () => {
    const own = { ...row('a', 'ok'), host: '', self: true };
    const m = model([own], { hosts: [{ ...HOME, name: '' }] });
    assert.equal(m.hostsCard.lines[0].host, 'This host');
  });
});

test('buildHostList carries a peer’s last_seen, and none for this host', () => {
  const list = h.buildHostList(
    { peers: [{ name: 'nas', last_seen: '2026-12-24T08:30:00Z' }, { name: 'pi' }] },
    'nuc',
  );
  assert.deepEqual(
    list.map((x) => x.lastSeen),
    ['', '2026-12-24T08:30:00Z', ''],
  );
});

test('samePeersView ignores only the last_seen of a peer that answers', () => {
  const snap = (peer) => ({
    self: 'a',
    peers: [{ name: 'b', reachable: true, last_seen: '1', state: { health: 'ok' }, ...peer }],
  });
  assert.equal(h.samePeersView(snap(), snap({ last_seen: '2' })), true);
  assert.equal(h.samePeersView(snap(), snap({ state: { health: 'bad' } })), false);
  assert.equal(h.samePeersView(snap(), snap({ reachable: false })), false);
  assert.equal(h.samePeersView(snap(), snap({ stale: true })), false);
  const lost = (at) => snap({ reachable: false, stale: true, last_seen: at });
  assert.equal(h.samePeersView(lost('1'), lost('2')), false);
  assert.equal(h.samePeersView(snap(), { self: 'a', peers: [] }), false);
  assert.equal(h.samePeersView(snap(), { ...snap(), self: 'c' }), false);
});

test('samePeersView: the first snapshot and the loss of peers are changes', () => {
  const snap = { self: 'a', peers: [] };
  assert.equal(h.samePeersView(null, snap), false);
  assert.equal(h.samePeersView(snap, null), false);
  assert.equal(h.samePeersView(null, null), true);
});

describe('needsView', () => {
  const line = (over) =>
    Object.assign({ state: 'not_read', steps: 0, done: 0, notes: 3, flagged: 0 }, over);
  const view = (over, hasModel) => h.needsView(line(over), hasModel);

  test('is null without a line or with a state this build does not know', () => {
    assert.equal(h.needsView(undefined, true), null);
    assert.equal(view({ state: 'from_the_future' }, true), null);
    assert.equal(view({ state: 'constructor' }, true), null);
  });

  test('has the display word of each state', () => {
    const words = {
      not_read: 'not read',
      reading: 'reading…',
      nothing: 'nothing to do',
      todo: 'to do',
      unclear: 'unclear',
      no_notes: 'no notes',
      offline: 'reader offline',
    };
    Object.entries(words).forEach(([state, word]) => {
      assert.equal(view({ state }).word, word);
      assert.equal(view({ state }).state, state);
    });
  });

  test('says who the statement is by', () => {
    assert.equal(view({ rule: 'database major' }).by, 'by skipper’s rules');
    assert.equal(
      view({ rule: 'database major', by_model: true }).by,
      'rules + read by a model · may be wrong',
    );
    assert.equal(view({ by_model: true }).by, 'read by a model · may be wrong');
    assert.equal(view({}).by, 'no model involved');
    assert.equal(view({ state: 'reading', rule: 'x' }).by, 'a model is reading the notes');
  });

  test('says that a reading can be left', () => {
    assert.equal(
      view({ state: 'reading', text: 'x' }).sentence,
      'Reading the release notes. You can leave; the result is kept.',
    );
  });

  test('counts the steps to do and the ticked ones', () => {
    const todo = { state: 'todo', by_model: true };
    assert.equal(view({ ...todo, steps: 3, done: 1 }).sentence, '3 steps to do. 1 of 3 ticked.');
    assert.equal(view({ ...todo, steps: 1 }).sentence, '1 step to do. 0 of 1 ticked.');
    assert.equal(
      view({ state: 'todo', text: 'A database major.', steps: 4, done: 4 }).sentence,
      'A database major. 4 of 4 ticked.',
    );
    assert.equal(view({ state: 'todo', steps: 2 }).sentence, '0 of 2 ticked.');
    assert.equal(view({ state: 'todo', text: 'Stop first.' }).sentence, 'Stop first.');
  });

  test('says how many notes a model read for nothing to do', () => {
    const nothing = { state: 'nothing', by_model: true };
    assert.equal(view(nothing).sentence, '3 release notes read. None names a step.');
    assert.equal(view({ ...nothing, notes: 1 }).sentence, '1 release note read. It names no step.');
    assert.equal(view({ state: 'nothing', text: 'A patch.' }).sentence, 'A patch.');
  });

  test('takes the server’s sentence for unclear, no notes and offline', () => {
    ['unclear', 'no_notes', 'offline'].forEach((state) => {
      assert.equal(view({ state, text: 'Why it is so.' }).sentence, 'Why it is so.');
      assert.equal(view({ state }).sentence, '');
    });
  });

  test('warns about flagged notes nobody read', () => {
    assert.equal(
      view({ flagged: 2 }).sentence,
      '3 releases lie between the two versions. 2 of their notes contain upgrade words or name something of this stack. Read them before you update.',
    );
    assert.equal(
      view({ flagged: 1 }).sentence,
      '3 releases lie between the two versions. 1 of their notes contains upgrade words or names something of this stack. Read it before you update.',
    );
    assert.equal(
      view({ notes: 1, flagged: 1 }).sentence,
      '1 release lies between the two versions. Its note contains upgrade words or names something of this stack. Read it before you update.',
    );
  });

  test('says that there is no rule only when none fired', () => {
    assert.equal(
      view({}).sentence,
      '3 releases lie between the two versions. skipper has no rule for this image.',
    );
    assert.equal(
      view({ notes: 1 }).sentence,
      '1 release lies between the two versions. skipper has no rule for this image.',
    );
    assert.equal(
      view({ rule: 'database patch' }).sentence,
      '3 releases lie between the two versions.',
    );
    assert.equal(
      view({ notes: 0 }).sentence,
      'skipper has no list of the releases between the two versions.',
    );
  });

  test('opens the steps when there are any, else the details', () => {
    assert.equal(view({ steps: 1 }).action.open, 'steps');
    assert.equal(view({}).action.open, 'details');
  });

  test('offers to read, stop or retry by state', () => {
    const run = (state, hasModel) => view({ state }, hasModel).action.run;
    ['not_read', 'unclear', 'nothing'].forEach((state) => {
      assert.equal(run(state, true), 'read');
      assert.equal(run(state, false), null);
    });
    assert.equal(run('reading', false), 'stop');
    assert.equal(run('offline', true), 'retry');
    assert.equal(run('offline', false), null);
    assert.equal(run('todo', true), null);
    assert.equal(run('no_notes', true), null);
  });
});

describe('describesUpdate', () => {
  const upd = { running: '1.0.0', in_major: '1.0.1', latest: '2.0.0', level: 'patch' };

  test('holds for the near and the major target, and for no other', () => {
    ['1.0.1', '2.0.0'].forEach((target) => assert.equal(h.describesUpdate({ target }, upd), true));
    ['1.0.0', '2.0.1', ''].forEach((target) =>
      assert.equal(h.describesUpdate({ target }, upd), false),
    );
  });

  test('a rebuild is described under the running tag', () => {
    assert.equal(h.describesUpdate({ target: 'v3' }, { running: 'v3', rebuilt: true }), true);
  });

  test('nothing without a line or an update', () => {
    assert.equal(h.describesUpdate(null, upd), false);
    assert.equal(h.describesUpdate({ target: '1.0.1' }, undefined), false);
  });
});

describe('findResults', () => {
  const row = (name, host, rank = 3, self = host === 'alpha', health) => ({
    host,
    self,
    entry: { name },
    input: { health },
    state: { rank },
  });
  const names = (found) => found.stacks.map((r) => `${r.host}/${r.entry.name}`);
  const dep = (stack, commit, ts) => ({ stack, host: 'alpha', commit, status: 'success', ts });

  test('an empty or blank query finds nothing', () => {
    for (const q of ['', '   ']) {
      const found = h.findResults(
        q,
        [row('web', 'alpha')],
        [dep('web', 'abcd1234', '2026-01-01T00:00:00Z')],
      );
      assert.deepEqual(found, { stacks: [], deploys: [], moreStacks: 0 });
    }
  });

  test('a name hits the stack on both hosts, this host first', () => {
    const rows = [row('web', 'beta'), row('web', 'alpha'), row('db', 'alpha')];
    assert.deepEqual(names(h.findResults(' WEB ', rows, [])), ['alpha/web', 'beta/web']);
  });

  test('a host name hits every stack of that host', () => {
    const rows = [row('web', 'alpha'), row('db', 'Beta'), row('api', 'Beta')];
    assert.deepEqual(names(h.findResults('bet', rows, [])), ['Beta/api', 'Beta/db']);
  });

  test('a service or image of the health snapshot hits', () => {
    const health = { services: [{ name: 'server', image: 'jellyfin:10.9' }] };
    const rows = [row('media', 'alpha', 3, true, health), row('web', 'alpha')];
    assert.deepEqual(names(h.findResults('jellyfin', rows, [])), ['alpha/media']);
  });

  test('eight stacks at most, the rest counted', () => {
    const rows = Array.from({ length: 11 }, (_, i) =>
      row(`svc-${String(i).padStart(2, '0')}`, 'alpha'),
    );
    const found = h.findResults('svc', rows, []);
    assert.equal(found.stacks.length, 8);
    assert.equal(found.stacks[7].entry.name, 'svc-07');
    assert.equal(found.moreStacks, 3);
    assert.equal(h.findResults('svc', rows.slice(0, 8), []).moreStacks, 0);
  });

  test('the state rank orders before the name', () => {
    const rows = [
      row('a-fine', 'alpha', 3),
      row('z-broken', 'alpha', 0),
      row('b-waiting', 'alpha', 1),
    ];
    assert.deepEqual(names(h.findResults('-', rows, [])), [
      'alpha/z-broken',
      'alpha/b-waiting',
      'alpha/a-fine',
    ]);
  });

  test('a commit needs 4 hex characters and matches as a prefix', () => {
    const deploys = [
      dep('web', 'abcd1234ef', '2026-01-01T00:00:00Z'),
      dep('db', '', '2026-01-02T00:00:00Z'),
    ];
    const stacks = (q) => h.findResults(q, [], deploys).deploys.map((d) => d.stack);
    assert.deepEqual(stacks('abcd'), ['web']);
    assert.deepEqual(stacks(' ABCD12 '), ['web']);
    assert.deepEqual(stacks('abc'), []);
    assert.deepEqual(stacks('bcd1'), []);
    assert.deepEqual(stacks('abcx'), []);
    assert.deepEqual(stacks('a'.repeat(65)), []);
  });

  test('eight deploys at most, newest first', () => {
    const deploys = Array.from({ length: 10 }, (_, i) =>
      dep(`s${i}`, 'feed0000', `2026-01-${String(i + 1).padStart(2, '0')}T00:00:00Z`),
    );
    const found = h.findResults('feed', [], deploys).deploys;
    assert.deepEqual(
      found.map((d) => d.stack),
      ['s9', 's8', 's7', 's6', 's5', 's4', 's3', 's2'],
    );
  });

  test('a query that is part of a name and hex finds both', () => {
    const found = h.findResults(
      'cafe',
      [row('cafe-api', 'alpha')],
      [dep('web', 'cafe0123', '2026-01-01T00:00:00Z')],
    );
    assert.deepEqual(names(found), ['alpha/cafe-api']);
    assert.equal(found.deploys[0].stack, 'web');
  });
});

describe('setupRows', () => {
  const full = {
    name: 'web',
    hooks: { pre_deploy: ['backup'], post_deploy: ['verify', 'notify'] },
    rollback: 'always',
    self_heal: true,
    rollout: { services: ['app', 'api'] },
    depends_on: ['db', 'proxy'],
    watched: ['web/docker-compose.yml'],
  };
  const byId = (rows) => Object.fromEntries(rows.map((r) => [r.id, r]));

  test('lists every row in order with its label', () => {
    assert.deepEqual(
      h.setupRows(full, true, true).map((r) => [r.id, r.label]),
      [
        ['autosync', 'Autosync'],
        ['pre_deploy', 'Before a deploy'],
        ['post_deploy', 'After a deploy'],
        ['rollback', 'If a new version fails'],
        ['self_heal', 'Self-heal'],
        ['compare', 'Compared with the last deploy'],
        ['rollout', 'Rollout without downtime'],
        ['depends_on', 'Waits for'],
        ['triggers', 'What triggers a deploy'],
      ],
    );
  });

  test('states a stack with everything set', () => {
    const rows = byId(h.setupRows(full, true, true));
    assert.deepEqual(rows.autosync, {
      id: 'autosync',
      label: 'Autosync',
      text: 'On: pushes deploy by themselves',
      on: true,
      switchable: true,
      note: 'A pause set here lasts until skipper restarts.',
    });
    assert.deepEqual(rows.pre_deploy.commands, ['backup']);
    assert.deepEqual(rows.post_deploy.commands, ['verify', 'notify']);
    assert.equal(rows.self_heal.text, 'On: skipper corrects the stack when it stays unhealthy.');
    assert.deepEqual(rows.rollout.services, ['app', 'api']);
    assert.equal(rows.depends_on.text, 'db, proxy');
    assert.equal(rows.triggers.entry, full);
  });

  test('says what is absent for a stack with nothing set', () => {
    const rows = byId(h.setupRows({ name: 'a', rollback: 'always' }, false, true));
    assert.equal(rows.autosync.text, 'Paused: pushes wait');
    assert.equal(rows.autosync.on, false);
    assert.equal(rows.pre_deploy.text, 'Nothing runs before a deploy.');
    assert.equal(rows.post_deploy.text, 'Nothing runs after a deploy.');
    assert.equal(rows.self_heal.text, 'Off: skipper reports it and leaves it alone.');
    assert.equal(rows.rollout.text, 'Off: containers are replaced in place.');
    assert.equal(rows.depends_on.text, 'No other stack.');
  });

  test('words each rollback policy, and an unrecognised one as not known', () => {
    const text = (rollback) => byId(h.setupRows({ name: 'a', rollback }, true, true)).rollback.text;
    assert.equal(text('always'), 'skipper puts the old version back and holds the change.');
    assert.equal(
      text('never'),
      'The new version stays running; skipper does not roll this stack back.',
    );
    assert.equal(
      text('patch_only'),
      'skipper puts the old version back only for a patch update; otherwise the new version stays running.',
    );
    assert.equal(text('toString'), 'not known');
  });

  test('gives a peer its autosync as text without a switch, and not known when unheard of', () => {
    const on = byId(h.setupRows(full, true, false)).autosync;
    assert.deepEqual(
      [on.text, on.switchable, on.note],
      ['On: pushes deploy by themselves', false, ''],
    );
    assert.equal(byId(h.setupRows(full, false, false)).autosync.text, 'Paused: pushes wait');
    assert.equal(byId(h.setupRows(full, null, false)).autosync.text, 'not known');
  });

  test('reads a parked stack as parked, without a switch', () => {
    const rows = byId(h.setupRows({ name: 'wip', disabled: true }, true, true));
    assert.equal(rows.autosync.text, 'Parked in Git (disabled: true).');
    assert.equal(rows.autosync.switchable, false);
    assert.equal(rows.autosync.note, '');
    for (const id of [
      'pre_deploy',
      'post_deploy',
      'rollback',
      'self_heal',
      'rollout',
      'depends_on',
    ]) {
      assert.equal(rows[id].text, 'not known', id);
    }
  });

  test('shows not known for what an older peer does not send', () => {
    const rows = byId(h.setupRows({ name: 'a' }, null, false));
    for (const id of ['rollback', 'self_heal', 'depends_on']) {
      assert.equal(rows[id].text, 'not known', id);
    }
    assert.equal(rows.pre_deploy.text, 'Nothing runs before a deploy.');
  });
});

test('parseStackDeepLink opens Setup for the links of the retired tabs', () => {
  for (const old of ['triggers', 'hooks', 'rollout']) {
    assert.equal(h.parseStackDeepLink('#stacks/web?tab=' + old).tab, 'setup', old);
  }
  assert.equal(h.parseStackDeepLink('#stacks/web?tab=logs').tab, 'logs');
});

test('historyEntryKey names a record by its event id, else its time', () => {
  assert.equal(h.historyEntryKey({ id: 7, timestamp: 't' }), '7');
  assert.equal(h.historyEntryKey({ timestamp: 't' }), 't');
});

test('keptEntry closes an entry whose record is gone', () => {
  const records = [{ id: 7 }, { id: 8 }];
  assert.equal(h.keptEntry('8', records), '8');
  assert.equal(h.keptEntry('9', records), '');
  assert.equal(h.keptEntry('', records), '');
});

describe('differenceModel', () => {
  const ctx = {
    host: 'atlas',
    fmt: { clock: () => '10:00', ago: (ms) => 'ago ' + ms },
    nowMs: 0,
  };
  const pendingChange = (kind) => ({
    kind,
    commit: '4f2a9c1aaaa',
    image_changes: [{ service: 'app', old: 'app:1.0', new: 'app:1.1' }],
  });
  const item = (service, kind = 'image', more = {}) => ({
    service,
    kind,
    deployed: 'app:1.0',
    running: 'app:0.9',
    ...more,
  });
  const deviation = (...items) => ({ since: '2026-12-24T09:30:00Z', items });
  const next = {
    paused: 'It deploys when you resume.',
    blocked: 'It deploys by itself once the stack it waits for has succeeded.',
    waiting: 'It deploys by itself once the stack it waits for has succeeded.',
    held: 'It failed and is held: Retry once applies exactly this again; a fix or a revert in Git replaces it.',
    retrying:
      'The last try failed before any container was touched; skipper tries again by itself.',
  };
  const off = (what, where) =>
    `Git and the last deploy agree, but ${what} changed on ${where}. skipper corrects nothing by itself; the next deploy of this stack puts the deployed version back. To keep the change, put it into Git.`;

  test('each pending kind says what happens next', () => {
    for (const [kind, text] of Object.entries(next)) {
      const m = h.differenceModel({ pending_change: pendingChange(kind) }, null, ctx);
      assert.equal(m.lead, 'Git is ahead.', kind);
      assert.equal(m.sentence, 'This change is in Git but not applied yet. ' + text, kind);
      assert.equal(m.running, null);
    }
  });

  test('an unknown pending kind promises nothing', () => {
    const m = h.differenceModel({ pending_change: pendingChange('toString') }, null, ctx);
    assert.equal(m.sentence, 'This change is in Git but not applied yet.');
  });

  test('a deviation alone counts services, not items', () => {
    const one = h.differenceModel(
      { deviation: deviation(item('db'), item('db', 'limits')) },
      null,
      ctx,
    );
    assert.equal(one.lead, 'Running is off.');
    assert.equal(one.sentence, off('1 service was', 'atlas'));
    assert.equal(one.git, null);
    const three = h.differenceModel(
      { deviation: deviation(item('a'), item('b'), item('c')) },
      null,
      ctx,
    );
    assert.equal(three.sentence, off('3 services were', 'atlas'));
    const lone = h.differenceModel({ deviation: deviation(item('a')) }, null, { ...ctx, host: '' });
    assert.equal(lone.sentence, off('1 service was', 'the host'));
  });

  test('both cases are named together', () => {
    const m = h.differenceModel(
      { pending_change: pendingChange('paused'), deviation: deviation(item('a')) },
      null,
      ctx,
    );
    assert.equal(m.lead, 'Both.');
    assert.equal(
      m.sentence,
      'Git is ahead by one change that is not applied yet, and the running containers were changed on the host. It deploys when you resume. Applying the change also puts back what was changed on the host.',
    );
  });

  test('git without a record holds what the roster knows', () => {
    const entry = { pending_change: pendingChange('paused') };
    assert.deepEqual(h.differenceModel(entry, null, ctx).git, {
      commit: '4f2a9c1aaaa',
      imageChanges: entry.pending_change.image_changes,
    });
    assert.deepEqual(h.differenceModel({ pending_change: { kind: 'paused' } }, null, ctx).git, {
      commit: '',
      imageChanges: [],
    });
  });

  test('git with a record lists every changed file', () => {
    const detail = {
      kind: 'paused',
      commit: 'abc',
      base: 'def',
      image_changes: [{ service: 'app', old: 'app:1.0', new: 'app:1.1' }],
      file_changes: [
        { file: 'web/docker-compose.yml', kind: 'compose', services: ['app'] },
        { file: 'web/blob', kind: 'watch' },
      ],
      diffs: { 'web/docker-compose.yml': '+x' },
      commits: [{ sha: 'abc' }],
    };
    assert.deepEqual(
      h.differenceModel({ pending_change: pendingChange('paused') }, detail, ctx).git,
      {
        count: 2,
        files: detail.file_changes,
        diffs: { 'web/docker-compose.yml': '+x', 'web/blob': '' },
        commits: detail.commits,
        base: 'def',
        commit: 'abc',
        imageChanges: detail.image_changes,
      },
    );
  });

  test('an empty record gives empty git fields', () => {
    assert.deepEqual(
      h.differenceModel({ pending_change: { kind: 'paused' } }, { kind: 'paused' }, ctx).git,
      { count: 0, files: [], diffs: {}, commits: null, base: '', commit: '', imageChanges: [] },
    );
  });

  test('each deviation kind has its two lines and its note', () => {
    const both = ['skipper deployed app:1.0', 'runs app:0.9'];
    const rows = {
      image: ['other image', ...both, ''],
      build: ['same tag, other build', ...both, ''],
      settings: ['other settings', 'the settings skipper deployed', 'other settings', ''],
      limits: ['limits changed', ...both, ''],
      networks: ['networks changed', ...both, ''],
      missing: ['missing', 'no container exists', '', 'skipper deployed app:1.0'],
      extra: ['not in the deploy', '', 'runs app:0.9', ''],
      count: ['other number', ...both, ''],
    };
    for (const [kind, [word, minus, plus, context]] of Object.entries(rows)) {
      const m = h.differenceModel({ deviation: deviation(item('db', kind)) }, null, ctx);
      assert.deepEqual(
        m.running.items,
        [
          {
            service: 'db',
            word,
            minus,
            plus,
            context,
            note: 'The next deploy of this stack puts it back.',
          },
        ],
        kind,
      );
    }
    const stays = h.differenceModel(
      { deviation: deviation(item('db', 'limits', { stays: true })) },
      null,
      ctx,
    );
    assert.equal(stays.running.items[0].note, 'Stays until this container is recreated.');
  });

  test('an unknown kind keeps its own word', () => {
    const m = h.differenceModel({ deviation: deviation(item('db', 'novel')) }, null, ctx);
    assert.equal(m.running.items[0].word, 'novel');
  });

  test('since is told by the formatter, and left out when unknown', () => {
    const m = h.differenceModel({ deviation: deviation(item('a')) }, null, ctx);
    assert.equal(m.running.since, 'ago ' + Date.parse('2026-12-24T09:30:00Z'));
    const unknown = h.differenceModel({ deviation: { items: [item('a')] } }, null, ctx);
    assert.equal(unknown.running.since, '');
  });

  test('an entry with neither is empty', () => {
    for (const entry of [{}, { deviation: { items: [] } }]) {
      assert.deepEqual(h.differenceModel(entry, null, ctx), {
        sentence: '',
        git: null,
        running: null,
      });
    }
  });
});

describe('the questions that apply a change', () => {
  const extra = 'It also replaces what was changed on the host.';
  const last = 'It cannot be undone from here. To go back, revert the commit in Git.';
  const pending = { stack: 'web' };
  const deviation = { items: [{ service: 'app', kind: 'image' }] };
  const change = (more) => ({ kind: 'paused', commit: '0123456789', ...more });
  const images = [
    { service: 'app', old: 'nginx:1.27', new: 'nginx:1.28' },
    { service: 'db', old: 'pg:1', new: 'pg:2' },
  ];
  const lead = (entry) => h.resumeStackConfirm(entry, pending).lead;

  test('resume names the commit and the first image change', () => {
    assert.equal(
      lead({ name: 'web', pending_change: change({ image_changes: images }) }),
      'Its waiting change (commit 0123456, app 1.27 → 1.28) deploys at once.',
    );
  });

  test('resume leaves the versions out without an image change', () => {
    assert.equal(
      lead({ name: 'web', pending_change: change() }),
      'Its waiting change (commit 0123456) deploys at once.',
    );
  });

  test('resume names only what the change carries', () => {
    assert.equal(
      lead({ name: 'web', pending_change: { kind: 'paused' } }),
      'Its waiting change deploys at once.',
    );
  });

  test('a new or removed service reads none, a moved registry keeps the refs', () => {
    const one = (i) => lead({ name: 'web', pending_change: { image_changes: [i] } });
    assert.equal(
      one({ service: 'app', old: '', new: 'nginx:1.28' }),
      'Its waiting change (app none → 1.28) deploys at once.',
    );
    assert.equal(
      one({ service: 'app', old: 'nginx:1.28', new: '' }),
      'Its waiting change (app 1.28 → none) deploys at once.',
    );
    assert.equal(
      one({ service: 'app', old: 'a.io/x:1', new: 'b.io/x:1' }),
      'Its waiting change (app a.io/x:1 → b.io/x:1) deploys at once.',
    );
  });

  test('a deviation adds one point before the last, to both questions', () => {
    const entry = { name: 'web', deviation };
    for (const q of [h.resumeStackConfirm(entry, pending), h.retryConfirm(entry, '')]) {
      assert.deepEqual(q.points.slice(-2), [extra, last], q.title);
      assert.equal(q.points.filter((p) => p === extra).length, 1, q.title);
    }
  });

  test('without a deviation there is no extra point', () => {
    const entry = { name: 'web', deviation: { items: [] } };
    for (const q of [h.resumeStackConfirm(entry, pending), h.retryConfirm(entry, '')]) {
      assert.ok(!q.points.includes(extra), q.title);
    }
  });
});

describe('the deep link of the open difference view', () => {
  test('diff=1 is written and read, with or without a tab', () => {
    const links = [
      { host: '', stack: 'web', tab: '', diff: true },
      { host: 'b', stack: 'web', tab: 'history', diff: true },
    ];
    assert.equal(h.stackDeepLink(links[0]), '#stacks/web?diff=1');
    assert.equal(h.stackDeepLink(links[1]), '#stacks/b/web?tab=history&diff=1');
    for (const link of links) assert.deepEqual(h.parseStackDeepLink(h.stackDeepLink(link)), link);
  });

  test('any other value of diff is no link', () => {
    for (const hash of ['#stacks/web?diff=0', '#stacks/web?diff=1x', '#stacks/web?tab=a&x=1'])
      assert.equal(h.parseStackDeepLink(hash), null, hash);
  });
});

describe('differences that stay', () => {
  const ctx = { host: 'atlas', fmt: { ago: () => '' }, nowMs: 0 };
  const item = (stays, i = 0) => ({ service: 's' + i, kind: 'limits', stays });
  const entry = (...stays) => ({ deviation: { items: stays.map(item) } });
  const pending = { kind: 'paused' };
  const sentence = (e) => h.differenceModel(e, null, ctx).sentence;
  const points = (e) => [
    h.resumeStackConfirm(e, { stack: 'web' }).points,
    h.retryConfirm({ name: 'web', ...e }, '').points,
  ];
  const off = (tail) =>
    `Git and the last deploy agree, but 2 services were changed on atlas. skipper corrects nothing by itself; ${tail} To keep the change, put it into Git.`;
  const both = (tail) =>
    `Git is ahead by one change that is not applied yet, and the running containers were changed on the host. It deploys when you resume. ${tail}`;
  const someStay = 'some changes stay until their container is recreated.';

  test('all stay: no promise that a deploy puts them back', () => {
    assert.equal(
      sentence({ deviation: { items: [item(true)] } }),
      'Git and the last deploy agree, but 1 service was changed on atlas. skipper corrects nothing by itself; a deploy of this stack does not necessarily put it back: it stays until the container is recreated. To keep the change, put it into Git.',
    );
    assert.equal(
      sentence(entry(true, true)),
      off(
        'a deploy of this stack does not necessarily put them back: they stay until their container is recreated.',
      ),
    );
    assert.equal(
      sentence({ pending_change: pending, ...entry(true, true) }),
      both(
        'Applying the change does not necessarily put back what was changed on the host: those changes stay until their container is recreated.',
      ),
    );
    assert.equal(
      sentence({ pending_change: pending, ...entry(true) }),
      both(
        'Applying the change does not necessarily put back what was changed on the host: it stays until the container is recreated.',
      ),
    );
    for (const p of points(entry(true, true)))
      assert.ok(!p.some((x) => x.includes('replaces')), p.join());
  });

  test('some stay: each text says so', () => {
    assert.equal(
      sentence(entry(true, false)),
      off(`the next deploy of this stack puts the deployed version back, but ${someStay}`),
    );
    assert.equal(
      sentence({ pending_change: pending, ...entry(false, true) }),
      both(`Applying the change also puts back what was changed on the host, but ${someStay}`),
    );
    for (const p of points(entry(true, false)))
      assert.equal(p.at(-2), `It also replaces what was changed on the host; ${someStay}`);
  });
});

describe('filterButtonLabel', () => {
  const label = h.filterButtonLabel;

  test('nothing set reads Filter', () => {
    assert.equal(label('stacks', 'All', false, 0), 'Filter');
  });

  test('a secondary chip is named', () => {
    assert.equal(label('stacks', 'Has update', true, 0), 'Filter: Has update');
  });

  test('a primary chip with 1 and with 2 extras counts them', () => {
    assert.equal(label('stacks', 'Needs you', false, 1), 'Filter +1');
    assert.equal(label('stacks', 'All', false, 2), 'Filter +2');
  });

  test('a secondary chip with 2 extras has both', () => {
    assert.equal(label('stacks', 'Has update', true, 2), 'Filter: Has update +2');
  });

  test('Activity never has extras', () => {
    assert.equal(label('activity', 'All', false, 2), 'Filter');
    assert.equal(label('activity', 'Live', true, 1), 'Filter: Live');
  });
});

test('isSecondaryChip keeps the three chips of each list in the row', () => {
  const secondary = (table) => table.map((c) => c[0]).filter(h.isSecondaryChip);
  assert.deepEqual(secondary(h.ROSTER_CHIPS), ['ok', 'update', 'changed', 'idle', 'stale']);
  assert.deepEqual(secondary(h.PUSH_CHIPS), ['live', 'selfheal', 'removed', 'nothing']);
});

describe('Changed on host', () => {
  const deviation = { items: [{ service: 'app', kind: 'image' }] };
  const fmt = { clock: () => '', ago: () => '' };
  const stateOf = (entry, extra) =>
    h.stackState({ entry: { name: 'web', ...entry }, autosyncOn: true, nowMs: 0, ...extra }, fmt);
  const states = {
    different: stateOf({ last_status: 'success', deviation }),
    same: stateOf({ last_status: 'success' }),
    waiting: stateOf({ last_status: 'success', pending_change: {} }),
    'last known': stateOf({ last_status: 'success', deviation }, { hostLost: true }),
  };

  test('the chip takes only a stack that differs, never a lost host’s', () => {
    for (const [compare, state] of Object.entries(states)) {
      assert.equal(state.compare, compare);
      assert.equal(h.rosterChipMatches('changed', state), compare === 'different', compare);
    }
    assert.equal(h.rosterChipCounts(Object.values(states)).changed, 1);
  });

  test('the chip is no category: the stack stays in its state chip', () => {
    assert.equal(h.rosterChipMatches('ok', states.different), true);
    assert.equal(h.ROSTER_CHIPS.find((c) => c[0] === 'changed')[1], 'Changed on host');
  });

  test('the search finds the words, at least 4 characters, on a stack that differs', () => {
    const m = (q, compare) => h.rosterMatchesQuery({ name: 'web' }, null, q, compare);
    for (const q of ['changed', 'chan', 'CHANGED ON HOST', 'on host']) {
      assert.equal(m(q, 'different'), true, q);
      assert.equal(m(q, 'same'), false, q);
    }
    assert.equal(m('cha', 'different'), false);
    assert.equal(m('changed', undefined), false);
  });

  test('Find and the Stacks search share the words', () => {
    const entry = { name: 'web' };
    assert.equal(h.findMatchesStack(entry, null, '', 'changed', 'different'), true);
    const rows = [{ entry, host: '', state: { compare: 'different', rank: 0 } }];
    assert.equal(h.findResults('changed', rows, []).stacks.length, 1);
  });

  test('setupRows says whether the comparison is on', () => {
    const value = (entry) =>
      h.setupRows({ name: 'a', ...entry }, true, true).find((r) => r.id === 'compare').text;
    assert.equal(
      value({ deviation_check: true }),
      'On: image, settings, limits, networks, the services and their number. skipper reports a difference and corrects nothing.',
    );
    assert.equal(value({ deviation_check: false }), 'Off: skipper does not compare this stack.');
    assert.equal(value({}), 'not known');
    assert.equal(value({ disabled: true, deviation_check: false }), 'not known');
  });

  test('changedServices splits the items into rows that exist and rows to add', () => {
    const items = [
      { service: 'app', kind: 'image' },
      { service: 'db', kind: 'missing' },
      { service: 'app', kind: 'limits' },
    ];
    const got = h.changedServices({ items }, [{ name: 'app' }, { name: 'web' }]);
    assert.deepEqual(got.lines, { app: [items[0], items[2]] });
    assert.deepEqual(got.rowless, [{ service: 'db', items: [items[1]] }]);
    for (const none of [undefined, null, {}]) {
      assert.deepEqual(h.changedServices(none, []), { lines: {}, rowless: [] });
    }
  });
});

describe('the pushes mode', () => {
  const S = h.STATUS;
  const ev = (id, stack, status, over) =>
    Object.assign({ id, stack, status, head: 'aaa1111' }, over);
  const stored = (events) => {
    const store = new Map();
    events.forEach((e) => h.storePushEvent(store, e));
    return Array.from(store.keys());
  };

  test('keptAnswerChip keeps a chip that counts something in the other mode', () => {
    assert.equal(h.keptAnswerChip('problems', { all: 3, problems: 1 }), 'problems');
    assert.equal(h.keptAnswerChip('all', { all: 0 }), 'all');
  });

  test('keptAnswerChip goes back to All at a count of zero', () => {
    assert.equal(h.keptAnswerChip('nothing', { all: 3, nothing: 0 }), 'all');
    assert.equal(h.keptAnswerChip('live', {}), 'all');
  });

  test('answerChipCounts counts every entry under all and its answer’s chips', () => {
    const counts = h.answerChipCounts([h.PUSH_ANSWER.live, h.PUSH_ANSWER.gaveup]);
    assert.deepEqual(
      [counts.all, counts.live, counts.problems, counts.selfheal, counts.nothing],
      [2, 1, 1, 1, 0],
    );
  });

  test('pushEventFromRecord gives a record without an id the fallback', () => {
    assert.equal(h.pushEventFromRecord({ stack: 'web' }, -3).id, -3);
    assert.equal(h.pushEventFromRecord({ id: 7 }, -3).id, 7);
  });

  test('activityMode reads anything but deploys as pushes', () => {
    assert.equal(h.activityMode('deploys'), 'deploys');
    assert.equal(h.activityMode('pushes'), 'pushes');
    assert.equal(h.activityMode(null), 'pushes');
    assert.equal(h.activityMode('rows'), 'pushes');
  });

  test('storePushEvent drops the event a repeat supersedes', () => {
    const events = [ev(1, 'web', S.FAILED), ev(2, 'web', S.FAILED, { supersedes_id: 1 })];
    assert.deepEqual(stored(events), [2]);
  });

  test('storePushEvent never keeps held', () => {
    assert.deepEqual(stored([ev(1, 'web', S.HELD)]), []);
  });

  test('storePushEvent keeps the first skipped event of a head only', () => {
    const events = [
      ev(1, 'web', S.SKIPPED),
      ev(2, 'db', S.SKIPPED),
      ev(3, 'web', S.SKIPPED, { head: 'bbb2222' }),
      ev(4, 'web', S.SKIPPED, { head: '' }),
      ev(5, 'web', S.SUCCESS),
    ];
    assert.deepEqual(stored(events), [1, 3, 5]);
  });

  test('storePushEvent lets the oldest go beyond the limit', () => {
    const events = [];
    for (let id = 1; id <= h.PUSH_STORE_LIMIT + 2; id++) events.push(ev(id, 'web', S.SUCCESS));
    const ids = stored(events);
    assert.equal(ids.length, 500);
    assert.equal(ids[0], 3);
  });

  test('pushMatchesQuery matches any stack name, or a head or commit by prefix', () => {
    const entry = {
      head: 'abcdef1234',
      items: [{ stack: 'web' }, { stack: 'db', commit: '1234abcd' }],
    };
    ['', 'we', 'DB', 'abcd', 'ABCDEF1', '1234ab'].forEach((q) =>
      assert.equal(h.pushMatchesQuery(entry, q), true, q),
    );
    // Too short for a commit, not a prefix, and no such name.
    ['abc', 'bcde', 'cache'].forEach((q) => assert.equal(h.pushMatchesQuery(entry, q), false, q));
    assert.equal(h.pushMatchesQuery({ head: '', items: [{ stack: 'web' }] }, 'abcd'), false);
  });
});

describe('push page', () => {
  test('pushDeepLink and parsePushDeepLink round trip', () => {
    const ids = [
      'nuc:abc1234def',
      ':abc1234def',
      'nuc:8080:abc1234',
      'my.host:r123',
      'my host:e7',
      'a/b?c#d%:abc',
    ];
    for (const id of ids) {
      const link = h.pushDeepLink(id);
      assert.ok(link.startsWith('#activity/push/'), link);
      assert.equal(h.parsePushDeepLink(link), id);
    }
    assert.equal(h.pushDeepLink('nuc:abc'), '#activity/push/nuc%3Aabc');
  });

  test('parsePushDeepLink refuses what is not a push hash', () => {
    for (const hash of [
      '',
      null,
      '#activity',
      '#activity/push/',
      '#activity/push/a/b',
      '#activity/push/a?tab=x',
      '#activity/push/%E0%A4%A',
      '#stacks/web',
    ])
      assert.equal(h.parsePushDeepLink(hash), null, String(hash));
    assert.equal(h.parseStackDeepLink(h.pushDeepLink('nuc:abc')), null);
  });

  test('pushSentence answers each key, live by the health of every stack', () => {
    const entry = { items: [{ stack: 'web' }, { stack: 'db' }] };
    const ok = { status: 'healthy' };
    assert.equal(
      h.pushSentence('live', entry, { web: ok, db: ok }),
      'Yes. It is live and healthy.',
    );
    assert.equal(h.pushSentence('live', entry, { web: ok }), 'Yes. It is live.');
    assert.equal(
      h.pushSentence('live', entry, { web: ok, db: { status: 'starting' } }),
      'Yes. It is live.',
    );
    const rest = {
      notlive: 'No.',
      notyet: 'Not yet.',
      deploying: 'Not yet. The deploy is running.',
      unhealthy: 'It was deployed, but it is not healthy.',
      nothing: 'Nothing to deploy.',
    };
    for (const [key, sentence] of Object.entries(rest))
      assert.equal(h.pushSentence(key, entry, { web: ok, db: ok }), sentence);
  });

  test('pushItemWord names each status', () => {
    const word = (s) => h.pushItemWord(s);
    assert.deepEqual(word('success'), { word: 'live', tone: 'ok' });
    for (const s of ['failed', 'rolled_back', 'rolled_back_unhealthy'])
      assert.deepEqual(word(s), { word: 'not live', tone: 'bad' });
    for (const s of ['queued', 'blocked'])
      assert.deepEqual(word(s), { word: 'waiting', tone: 'warn' });
    assert.deepEqual(word('deploying'), { word: 'waiting', tone: 'accent' });
    assert.deepEqual(word('skipped'), { word: 'nothing to deploy', tone: 'muted' });
  });

  test('pushHasDiff: only an outcome with files and an id', () => {
    const item = (status, over) => ({ id: 4, status, changed_files: ['a'], ...over });
    for (const s of ['success', 'failed', 'rolled_back', 'rolled_back_unhealthy'])
      assert.equal(h.pushHasDiff(item(s)), true, s);
    for (const s of ['queued', 'blocked', 'deploying', 'skipped'])
      assert.equal(h.pushHasDiff(item(s)), false, s);
    assert.equal(h.pushHasDiff(item('success', { changed_files: [] })), false);
    assert.equal(h.pushHasDiff(item('success', { changed_files: 2 })), true);
    assert.equal(h.pushHasDiff(item('success', { id: -1 })), false);
  });

  test('pushCommits de-duplicates and orders newest first', () => {
    const c = (sha, date) => ({ sha, date });
    const merged = h.pushCommits([
      [c('a', '2026-12-01T10:00:00Z'), c('b', '2026-12-02T10:00:00Z')],
      null,
      [c('b', '2026-12-02T10:00:00Z'), c('c', '2026-12-03T10:00:00Z')],
    ]);
    assert.deepEqual(
      merged.map((x) => x.sha),
      ['c', 'b', 'a'],
    );
    assert.deepEqual(h.pushCommits([]), []);
  });

  test('pushDecided waits for the replay, and for peers when the id names a host', () => {
    assert.equal(h.pushDecided(':abc', false, false), false);
    assert.equal(h.pushDecided(':abc', true, false), true);
    assert.equal(h.pushDecided('nuc:abc', true, false), false);
    assert.equal(h.pushDecided('nuc:abc', false, true), false);
    assert.equal(h.pushDecided('nuc:abc', true, true), true);
  });

  test('nowModel names the latest push of a reachable host', () => {
    const fmt = { clock: () => '', seen: () => '', ago: () => '' };
    const host = (name, over) => ({
      name,
      url: '',
      self: false,
      reachable: true,
      stale: false,
      lastSeen: '',
      ...over,
    });
    const hosts = [host('nuc', { self: true }), host('gone', { reachable: false })];
    const push = (id, host, at, kind = 'push') => ({
      entry: { id, host, at, kind, items: [{ stack: 'web' }, { stack: 'db' }] },
      answer: h.PUSH_ANSWER.notlive,
    });
    const rows = [];
    const failing = [{ host: 'nuc', self: true, name: '_nixos' }];
    const model = (pushes) =>
      h.nowModel(rows, [], hosts, { connected: true }, fmt, failing, pushes);

    assert.deepEqual(
      model([
        push('nuc:a', 'nuc', '2026-12-01T10:00:00Z'),
        push('gone:b', 'gone', '2026-12-03T10:00:00Z'),
        push('nuc:n', 'nuc', '2026-12-03T10:00:00Z', 'nothing'),
        push('nuc:c', 'nuc', '2026-12-02T10:00:00Z'),
      ]).latestPush,
      {
        id: 'nuc:c',
        answerLabel: 'Not live',
        tone: 'bad',
        stacks: ['web', 'db'],
        at: '2026-12-02T10:00:00Z',
      },
    );
    assert.equal(model([]).latestPush, null);
    assert.equal(model(undefined).latestPush, null);
  });
});

describe('a reading in the sentence of an update', () => {
  const sentence = (over) =>
    h.needsView({ state: 'reading', progress: [1, 3], asking: ['a', 'b', 'c'], ...over }, true)
      .sentence;
  const head = 'Reading release notes 2 of 3. You can leave; the result is kept.';

  test('counts the releases and names what rules already know', () => {
    assert.equal(sentence({}), head);
    assert.equal(
      sentence({ rule: 'r', steps: 2 }),
      head + ' 2 steps by skipper’s rules are known already.',
    );
    assert.equal(
      sentence({ rule: 'r', steps: 1 }),
      head + ' 1 step by skipper’s rules is known already.',
    );
    // Steps of an earlier reading are not the rules' own.
    assert.equal(sentence({ rule: 'r', steps: 2, by_model: true }), head);
  });

  test('without a release there is no Read button', () => {
    assert.equal(h.needsView({ state: 'not_read', notes: 0 }, true).action.run, null);
    assert.equal(h.needsView({ state: 'not_read', notes: 1 }, true).action.run, 'read');
  });
});

describe('the waiting change in the questions before a deploy', () => {
  const entry = {
    name: 'web',
    pending_change: {
      image_changes: [
        { service: 'app', old: 'r.test/app:1.0', new: 'r.test/app:1.1' },
        { service: 'db', old: 'db:16', new: 'db:16' },
        { service: 'new', old: '', new: 'new:1' },
      ],
    },
  };
  const bumps = { stack: 'web', changes: [{ service: 'app', running: '1.0', target: '1.1' }] };

  test('Retry once and Resume carry the tags that move', () => {
    assert.deepEqual(h.retryConfirm(entry, '').bumps, bumps);
    assert.deepEqual(h.resumeStackConfirm(entry, { stack: 'web' }).bumps, bumps);
  });

  test('a change that moves no tag carries none', () => {
    assert.equal(h.retryConfirm({ name: 'web' }, '').bumps, undefined);
    assert.equal(h.resumeStackConfirm(undefined, { stack: 'web' }).bumps, undefined);
  });
});

describe('needsConfirmLine', () => {
  const line = (over) => Object.assign({ state: 'todo', steps: 3, done: 1 }, over);
  const text = (over) => h.needsConfirmLine(line(over), 'server', '1.22.3', '1.22.6');
  const head = 'Release notes of server 1.22.3 → 1.22.6: to do, 1 of 3 steps ticked.';

  test('a model reading is marked, also beside a rule', () => {
    assert.equal(text({ by_model: true }), head + ' Read by a model; may be wrong.');
    assert.equal(
      text({ by_model: true, rule: 'database' }),
      head + ' Read by a model; may be wrong.',
    );
  });

  test('a rule alone says so', () => {
    assert.equal(text({ rule: 'database' }), head + ' By skipper’s rules.');
  });

  test('without a rule or a model no source is named, and no steps means no ticks', () => {
    assert.equal(
      text({ state: 'no_notes', steps: 0, done: 0 }),
      'Release notes of server 1.22.3 → 1.22.6: no notes.',
    );
    assert.equal(
      text({ steps: 1, done: 0 }),
      'Release notes of server 1.22.3 → 1.22.6: to do, 0 of 1 step ticked.',
    );
  });

  test('without a line there is nothing to say', () => {
    assert.equal(h.needsConfirmLine(undefined, 'server', '1.22.3', '1.22.6'), '');
    assert.equal(text({ state: 'something_new' }), '');
  });

  test('notes that were not read add no line', () => {
    assert.equal(text({ state: 'not_read' }), '');
  });
});

describe('askableCommit', () => {
  test('7 to 64 hex characters, trimmed and lower-cased', () => {
    assert.equal(h.askableCommit(' ABCDEF1 '), 'abcdef1');
    assert.equal(h.askableCommit('a'.repeat(64)), 'a'.repeat(64));
  });

  test('anything else is no commit to ask about', () => {
    for (const q of ['', 'abcdef', 'a'.repeat(65), 'abcdefg', 'web-abcdef1']) {
      assert.equal(h.askableCommit(q), '', q);
    }
  });
});

describe('commitAnswer', () => {
  const status = (state, stacks, extra) => ({ state, stacks: stacks || [], ...extra });
  const stack = (name, state, extra) => ({ stack: name, state, ...extra });
  const answer = (s) => {
    const { sentence, tone, why, todo } = h.commitAnswer(s);
    return { sentence, tone, why, todo };
  };
  const plain = (sentence, tone, why = [], todo = '') => ({ sentence, tone, why, todo });

  test('applied is live', () => {
    const got = answer(status('applied', [stack('web', 'applied', { health: 'healthy' })]));
    assert.deepEqual(got, plain('Yes. It is live.', 'ok'));
  });

  test('applied with an unhealthy stack is deployed, not healthy', () => {
    const got = answer(
      status('applied', [stack('db', 'applied'), stack('web', 'applied', { health: 'unhealthy' })]),
    );
    assert.deepEqual(got, plain('It was deployed, but it is not healthy.', 'bad'));
  });

  test('failed is no', () => {
    const got = answer(status('failed', [stack('web', 'failed'), stack('db', 'blocked')]));
    assert.deepEqual(got, plain('No.', 'bad'));
  });

  test('failed with only a blocked stack is not yet, with its reason', () => {
    const stacks = [stack('db', 'applied'), stack('web', 'blocked', { reason: 'blocked by db' })];
    assert.deepEqual(
      answer(status('failed', stacks)),
      plain('Not yet.', 'warn', ['A stack waits: blocked by db.']),
    );
    assert.deepEqual(
      answer(status('failed', [stack('web', 'blocked')])),
      plain('Not yet.', 'warn', ['A stack waits for another one.']),
    );
  });

  test('an aborted run is no and says what stopped it', () => {
    const extra = { aborted_by: '_nixos', error: 'exit status 1' };
    assert.deepEqual(
      answer(status('failed', [], extra)),
      plain('No.', 'bad', [
        'The last run stopped before it reached the stacks (_nixos): exit status 1',
      ]),
    );
    // A blocked stack of an aborted run is no "Not yet".
    assert.equal(answer(status('failed', [stack('web', 'blocked')], extra)).sentence, 'No.');
  });

  test('an abort without a recorded message has no colon', () => {
    assert.deepEqual(answer(status('failed', [], { aborted_by: 'vars_file' })).why, [
      'The last run stopped before it reached the stacks (vars_file)',
    ]);
  });

  test('pending, deploying, no_change and unknown', () => {
    assert.deepEqual(
      answer(status('pending')),
      plain('Not yet.', 'warn', [
        'No finished deploy run has looked at this commit yet, or a stack is waiting.',
      ]),
    );
    assert.deepEqual(
      answer(status('deploying')),
      plain('Not yet. The deploy is running.', 'accent'),
    );
    assert.deepEqual(
      answer(status('no_change')),
      plain('Nothing to deploy.', 'muted', [
        'The commit touched no file of any stack on this host.',
      ]),
    );
    assert.deepEqual(
      answer(status('unknown')),
      plain(
        'skipper does not know this commit.',
        'muted',
        [
          'It is not the commit skipper has synced nor one before it: not pushed to the followed branch yet, or not synced yet.',
        ],
        'Check that the commit is on the branch skipper follows, then ask again.',
      ),
    );
  });

  test('a paused stack says so, like the push page', () => {
    const reasons = (...list) =>
      h
        .commitAnswer(
          status(
            'pending',
            list.map((reason) => stack(reason, 'queued', { reason })),
          ),
        )
        .items.map((i) => i.reason);
    assert.deepEqual(reasons('stack', 'global'), [
      'autosync paused for this stack',
      'autosync paused for every stack',
    ]);
  });

  test('no stacks, no items', () => {
    assert.deepEqual(h.commitAnswer(status('no_change')).items, []);
  });

  test('each stack has its word, a failed one its error, a waiting one its reason', () => {
    const extra = { error: 'boom', reason: 'why' };
    const states = ['applied', 'failed', 'queued', 'blocked', 'pending', 'deploying'];
    const { items } = h.commitAnswer(
      status(
        'deploying',
        states.map((s) => stack(s, s, extra)),
      ),
    );
    const item = (name, word, tone, error = '', reason = '') => ({
      stack: name,
      word,
      tone,
      error,
      reason,
    });
    assert.deepEqual(items, [
      item('applied', 'live', 'ok'),
      item('failed', 'not live', 'bad', 'boom'),
      item('queued', 'waiting', 'warn', '', 'why'),
      item('blocked', 'waiting', 'warn', '', 'why'),
      item('pending', 'waiting', 'warn', '', 'why'),
      item('deploying', 'waiting', 'accent', '', 'why'),
    ]);
    assert.deepEqual(h.commitAnswer(status('failed', [stack('web', 'failed')])).items, [
      item('web', 'not live', 'bad'),
    ]);
  });
});

describe('commitAskError', () => {
  test('a 400 names the text and offers no retry', () => {
    assert.deepEqual(h.commitAskError(400, 'abcdef1'), {
      text: '“abcdef1” is not one commit: it is no commit id or more than one commit starts with it. Type more characters.',
      retry: false,
    });
  });

  test('a 429 and every other failure offer a retry', () => {
    assert.deepEqual(h.commitAskError(429, 'abcdef1'), {
      text: 'Too many questions at once. Try again in a moment.',
      retry: true,
    });
    for (const code of [503, 500, 0]) {
      assert.deepEqual(h.commitAskError(code, 'abcdef1'), {
        text: 'skipper did not answer. Try again.',
        retry: true,
      });
    }
  });
});
