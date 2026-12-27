// Unit layer for app-render.js: `node --test` (`make ui-unit`). Not embedded or served.
const test = require('node:test');
const { describe } = test;
const assert = require('node:assert/strict');
const r = require('./app-render.js');
const h = require('./app-helpers.js');
const {
  STATUS,
  EMPTY_STATES,
  filterEmptyText,
  statusText,
  auditStatusLabel,
  stackState,
  stackStory,
} = require('./app-helpers.js');

test('escapeHtml escapes the three markup characters and nothing else', () => {
  assert.equal(r.escapeHtml('a & b <c> "d" \'e\''), 'a &amp; b &lt;c&gt; "d" \'e\'');
  assert.equal(r.escapeHtml('plain'), 'plain');
});

test('escapeHtml renders null and undefined as empty', () => {
  assert.equal(r.escapeHtml(null), '');
  assert.equal(r.escapeHtml(undefined), '');
  assert.equal(r.escapeHtml(''), '');
});

test('escapeAttr additionally encodes double quotes', () => {
  assert.equal(r.escapeAttr('say "hi" & <go>'), 'say &quot;hi&quot; &amp; &lt;go&gt;');
});

test('commitLinkHTML with a forge base links the short SHA to the full commit', () => {
  const html = r.commitLinkHTML('abcdef1234567890', {
    cls: 'm-sha',
    base: 'https://forge.example/repo',
    title: 'abcdef1234567890',
    testid: 'commit-sha',
  });
  assert.match(html, /^<a /);
  assert.match(html, /class="m-sha sha-link"/);
  assert.match(html, /href="https:\/\/forge\.example\/repo\/commit\/abcdef1234567890"/);
  assert.match(html, /data-testid="commit-sha"/);
  assert.match(html, /title="abcdef1234567890"/);
  assert.match(html, /target="_blank" rel="noopener noreferrer"/);
  assert.match(html, />abcdef1</); // label is the 7-char short form
});

test('commitLinkHTML without a base degrades to an inert span without sha-link', () => {
  const html = r.commitLinkHTML('abcdef1234567890', { cls: 'm-sha' });
  assert.match(html, /^<span class="m-sha">abcdef1<\/span>$/);
  assert.doesNotMatch(html, /sha-link|href/);
});

test('commitLinkHTML refuses a non-http base (commitURL guard)', () => {
  const html = r.commitLinkHTML('abcdef1234567890', { base: 'javascript:alert(1)' });
  assert.doesNotMatch(html, /href|<a /);
});

test('versionChipHTML frames the body with an escaped service label, aria and title', () => {
  const html = r.versionChipHTML('we<b>', '<span>1.2</span>', 'we<b> "up"', 'we<b>: x');
  assert.match(html, /^<span class="tag-delta" role="img"/);
  assert.match(html, /aria-label="we&lt;b&gt; &quot;up&quot;"/);
  assert.match(html, /title="we&lt;b&gt;: x"/);
  assert.match(
    html,
    /<span class="td-svc">we&lt;b&gt;<\/span><span class="td-val"><span>1\.2<\/span><\/span>/,
  );
});

test('versionChipHTML groups the change tokens so a wrap never splits a version', () => {
  const html = r.versionChipHTML('web', '<span>1.5</span><span>→</span><span>1.6</span>', 'a', 't');
  // Only wrap opportunity is between the service name and the change.
  assert.match(
    html,
    /<span class="td-svc">web<\/span><span class="td-val"><span>1\.5<\/span><span>→<\/span><span>1\.6<\/span><\/span>/,
  );
});

test('versionChipHTML drops the service label when service is empty', () => {
  assert.doesNotMatch(r.versionChipHTML('', 'v', 'a', 't'), /td-svc/);
});

test('changeCellHTML returns empty for no changes', () => {
  assert.equal(r.changeCellHTML(null, null), '');
  assert.equal(r.changeCellHTML([], null), '');
});

test('changeCellHTML renders a tag bump as old→new with per-service chip', () => {
  const html = r.changeCellHTML([
    { service: 'web', old: 'ghcr.io/app:1.25', new: 'ghcr.io/app:1.26' },
  ]);
  assert.match(html, /^<span class="svc-delta" data-testid="svc-delta">/);
  assert.match(html, /<span class="td-svc">web<\/span>/);
  assert.match(html, /<span class="td-old">1\.25<\/span>/);
  assert.match(html, /<span class="td-arr" aria-hidden="true">→<\/span>/);
  assert.match(html, /<span class="td-new">1\.26<\/span>/);
  assert.match(html, /aria-label="web updated from 1\.25 to 1\.26"/);
  assert.match(html, /title="web: ghcr\.io\/app:1\.25 → ghcr\.io\/app:1\.26"/);
});

test('changeCellHTML renders a first image without an old side', () => {
  const html = r.changeCellHTML([{ service: 'db', old: '', new: 'postgres:16' }]);
  assert.match(html, /<span class="td-new">16<\/span>/);
  assert.doesNotMatch(html, /td-old|td-arr/);
  assert.match(html, /aria-label="db set to postgres:16"/);
  assert.match(html, /title="db: \(first image\) → postgres:16"/);
});

test('changeCellHTML renders a removed service', () => {
  const html = r.changeCellHTML([{ service: 'db', old: 'postgres:16', new: '' }]);
  assert.match(html, /<span class="td-old">16<\/span>/);
  assert.match(html, /<span class="td-gone">removed<\/span>/);
  assert.match(html, /aria-label="db removed \(was postgres:16\)"/);
});

test('changeCellHTML renders a same-tag digest move as a rebuilt marker', () => {
  const html = r.changeCellHTML([
    { service: 'web', old: 'app:1.5@sha256:aaaa1111', new: 'app:1.5@sha256:bbbb2222' },
  ]);
  assert.match(
    html,
    /<span class="td-ctx">1\.5<\/span><span class="td-rebuilt" aria-hidden="true">↻<\/span>/,
  );
  assert.match(html, /aria-label="web rebuilt, tag 1\.5 unchanged"/);
});

test('changeCellHTML shows one chip and counts the other changed services', () => {
  const html = r.changeCellHTML([
    { service: 'web', old: 'app:1', new: 'app:2' },
    { service: 'db', old: 'pg:15', new: 'pg:16' },
    { service: 'cache', old: 'redis:7', new: 'redis:8' },
  ]);
  assert.equal((html.match(/class="tag-delta"/g) || []).length, 1);
  assert.match(html, /<span class="td-svc">web<\/span>/);
  assert.doesNotMatch(html, /td-svc">db/);
  assert.match(
    html,
    /<span class="ver-count" data-testid="change-more" title="2 more changes — open the row for every change">\+2<\/span>/,
  );
});

test('changeCellHTML prints no count for a single change', () => {
  const html = r.changeCellHTML([{ service: 'web', old: 'app:1', new: 'app:2' }]);
  assert.doesNotMatch(html, /ver-count/);
});

test('changeChipsHTML names the services a compose change reached', () => {
  const html = r.changeChipsHTML(
    [{ file: 'mealie/docker-compose.yml', kind: 'compose', services: ['mealie-restic'] }],
    null,
  );
  assert.match(html, /<span class="td-kind">compose<\/span>/);
  assert.match(html, /<span class="td-svc">mealie-restic<\/span>/);
  assert.match(html, /aria-label="compose changed for mealie-restic"/);
});

test('changeChipsHTML folds one chip per kind, in a fixed order', () => {
  const html = r.changeChipsHTML(
    [
      { file: 'vars.env', kind: 'vars', wide: true },
      { file: 'web/Dockerfile', kind: 'build', services: ['api'] },
      { file: 'web/docker-compose.yml', kind: 'compose', services: ['web'] },
    ],
    null,
  );
  const kinds = [...html.matchAll(/class="td-kind">(\w+)</g)].map((m) => m[1]);
  assert.deepEqual(kinds, ['compose', 'build', 'vars']);
});

test('changeChipsHTML caps the names it prints and counts the rest', () => {
  const html = r.changeChipsHTML(
    [{ file: 'x/docker-compose.yml', kind: 'compose', services: ['a', 'b', 'c', 'd'] }],
    null,
  );
  assert.equal((html.match(/class="td-svc"/g) || []).length, 2);
  assert.match(html, /<span class="td-count">\+2 more<\/span>/);
  assert.match(html, /aria-label="compose changed for a, b and 2 more services"/);
});

test('changeChipsHTML drops a compose service the image delta already names', () => {
  const html = r.changeChipsHTML(
    [{ file: 'x/docker-compose.yml', kind: 'compose', services: ['app'] }],
    [{ service: 'app', old: 'app:1', new: 'app:2' }],
  );
  assert.equal(html, '');
});

test('changeChipsHTML keeps a stack-wide vars change but not a stack-wide compose one', () => {
  assert.match(
    r.changeChipsHTML([{ file: 'vars.env', kind: 'vars', wide: true }], null),
    /<span class="td-wide">stack-wide<\/span>/,
  );
  assert.equal(
    r.changeChipsHTML([{ file: 'x/docker-compose.yml', kind: 'compose', wide: true }], null),
    '',
  );
});

test('changeChipsHTML renders nothing for a change that touched no service', () => {
  assert.equal(r.changeChipsHTML([{ file: 'x/docker-compose.yml', kind: 'compose' }], null), '');
});

test('changeCellHTML leads with an image bump over a change attribution', () => {
  const html = r.changeCellHTML(
    [{ service: 'app', old: 'app:1', new: 'app:2' }],
    [
      { file: 'x/docker-compose.yml', kind: 'compose', services: ['sidecar'] },
      { file: 'x/.env', kind: 'env', wide: true },
    ],
  );
  assert.match(html, /<span class="td-svc">app<\/span>/);
  assert.doesNotMatch(html, /td-kind/);
  assert.match(html, /title="2 more changes — open the row for every change">\+2</);
});

test('changeCellHTML falls back to the first change kind without an image bump', () => {
  const html = r.changeCellHTML(null, [
    { file: 'x/.env', kind: 'env', wide: true },
    { file: 'x/docker-compose.yml', kind: 'compose', services: ['sidecar'] },
  ]);
  assert.match(html, /<span class="td-kind">compose<\/span><span class="td-svc">sidecar<\/span>/);
  assert.doesNotMatch(html, /td-kind">env/);
  assert.match(html, /title="1 more change — open the row for every change">\+1</);
});

test('changeAttributionHTML labels the three attribution states', () => {
  const files = [
    { file: 'a.yml', kind: 'compose', services: ['db'] },
    { file: 'b.env', kind: 'env', wide: true },
    { file: 'c.yml', kind: 'compose' },
  ];
  assert.match(r.changeAttributionHTML(files, 'a.yml'), />db</);
  assert.match(r.changeAttributionHTML(files, 'b.env'), /stack-wide/);
  assert.match(r.changeAttributionHTML(files, 'c.yml'), /no service changed/);
  assert.equal(r.changeAttributionHTML(files, 'unknown.yml'), '');
  assert.equal(r.changeAttributionHTML(null, 'a.yml'), '');
});

test('renderCommitHead returns empty without commits', () => {
  assert.equal(r.renderCommitHead(null, ''), '');
  assert.equal(r.renderCommitHead([], 'https://forge.example/repo'), '');
});

test('renderCommitHead renders a single commit with subject, author, time and linked SHA', () => {
  const html = r.renderCommitHead(
    [
      {
        sha: 'abcdef1234567890',
        subject: 'fix <thing>',
        author: 'a&b',
        date: '2026-07-01T10:00:00Z',
      },
    ],
    'https://forge.example/repo',
  );
  assert.match(html, /<span class="dh-subject">fix &lt;thing&gt;<\/span>/);
  assert.match(html, /a&amp;b/);
  assert.match(html, /data-testid="commit-time"/);
  assert.match(html, /data-testid="commit-sha"/);
  assert.match(html, /href="https:\/\/forge\.example\/repo\/commit\/abcdef1234567890"/);
  assert.doesNotMatch(html, /commits-pill|diff-commit-list/);
});

test('renderCommitHead renders a multi-commit range with pill and list', () => {
  const commits = [
    { sha: 'bbbbbbb2222222', subject: 'newer', author: 'x', date: '2026-07-02T10:00:00Z' },
    { sha: 'aaaaaaa1111111', subject: 'older', author: 'y', date: '2026-07-01T10:00:00Z' },
  ];
  const html = r.renderCommitHead(commits, '');
  assert.match(html, /<span class="m-range">.*aaaaaaa.*→.*bbbbbbb.*<\/span>/);
  assert.match(html, /<button class="commits-pill" data-testid="commits-pill">2 commits<\/button>/);
  assert.match(html, /<ul class="diff-commit-list" data-testid="diff-commit-list">/);
  assert.match(html, /<span class="cl-subject">newer<\/span>/);
  assert.match(html, /<span class="cl-subject">older<\/span>/);
  assert.doesNotMatch(html, /data-testid="commit-sha"/); // head SHA lives in the range instead
});

test('renderCommitHead renders inert SHA chips without a repo base', () => {
  const html = r.renderCommitHead([{ sha: 'abcdef1234567890', subject: 's', author: 'a' }], '');
  assert.match(html, /<span class="m-sha"[^>]*>abcdef1<\/span>/);
  assert.doesNotMatch(html, /href/);
});

test('badgeHTML renders deploying with a spinner instead of an icon', () => {
  const html = r.badgeHTML('deploying');
  assert.match(html, /^<span class="badge" data-status="deploying" data-testid="status-badge">/);
  assert.match(html, /<span class="spinner"><\/span>deploying/);
  assert.doesNotMatch(html, /badge-ico/);
});

test('badgeHTML renders a terminal status with its icon and label', () => {
  const html = r.badgeHTML('success');
  assert.match(html, /class="badge" data-status="success"/);
  assert.match(html, /<svg class="badge-ico"/);
  assert.match(html, />success<\/span>$/);
});

test('badgeHTML spells rolled_back as two words', () => {
  assert.match(r.badgeHTML('rolled_back'), /rolled back<\/span>$/);
});

test('badgeHTML stacks rolled_back_unhealthy on two lines', () => {
  const html = r.badgeHTML('rolled_back_unhealthy');
  assert.match(
    html,
    /<span class="badge-lbl"><span>rolled back<\/span><span>unhealthy<\/span><\/span>/,
  );
});

test('badgeHTML labels a removed stack with its own icon and chip class', () => {
  const html = r.badgeHTML('removed');
  assert.match(html, /class="badge" data-status="removed"/);
  assert.match(html, /<svg class="badge-ico"/);
  assert.match(html, />removed</);
});

test('badgeHTML stacks heal_exhausted on two lines', () => {
  const html = r.badgeHTML('heal_exhausted');
  assert.match(html, /<span class="badge-lbl"><span>self-heal<\/span><span>failed<\/span><\/span>/);
});

// A relayed peer status is untrusted: it must reach the markup only as escaped text.
const XSS = '"><img src=x onerror=alert(1)>';

test('badgeHTML escapes an unknown status and gives it the neutral class', () => {
  const html = r.badgeHTML(XSS);
  assert.doesNotMatch(html, /<img/);
  assert.match(html, /^<span class="badge" data-status="unknown" data-testid="status-badge">/);
  assert.match(html, /"&gt;&lt;img src=x onerror=alert\(1\)&gt;<\/span>$/);
});

test("rosterStatusHTML escapes a peer stack's unknown last status", () => {
  const html = r.rosterStatusHTML({ name: 'web', last_status: XSS }, false);
  assert.doesNotMatch(html, /<img/);
  assert.match(html, /class="badge" data-status="unknown"/);
});

test('serviceVersionHTML renders the current tag as a labelled neutral chip', () => {
  const html = r.serviceVersionHTML('web', 'ghcr.io/app:1.26', true);
  assert.match(html, /<span class="td-svc">web<\/span>/);
  assert.match(html, /<span class="td-cur">1\.26<\/span>/);
  assert.match(html, /aria-label="web running 1\.26"/);
  assert.match(html, /title="web: ghcr\.io\/app:1\.26"/);
  assert.doesNotMatch(html, /td-old|td-new|td-arr/);
});

test('serviceVersionHTML drops the visible label with labelled=false but keeps aria/title', () => {
  const html = r.serviceVersionHTML('web', 'app:2', false);
  assert.doesNotMatch(html, /td-svc/);
  assert.match(html, /aria-label="web running 2"/);
});

test('healthHistoryHTML returns empty without at least two phases', () => {
  assert.equal(r.healthHistoryHTML(null, '', 0), '');
  assert.equal(
    r.healthHistoryHTML([{ status: 'healthy', since: '2026-07-01T12:00:00Z' }], '', 0),
    '',
  );
});

test('healthHistoryHTML renders newest-first phases with held durations from nowMs', () => {
  const phases = [
    { status: 'healthy', since: '2026-07-01T12:00:00Z' },
    { status: 'unhealthy', since: '2026-07-01T11:00:00Z' },
  ];
  const html = r.healthHistoryHTML(phases, '', Date.parse('2026-07-01T12:05:00Z'));
  assert.match(html, /^<div class="hp-history" data-testid="health-history">/);
  const rows = html.match(/data-testid="health-phase" data-health="(\w+)"/g);
  assert.deepEqual(rows, [
    'data-testid="health-phase" data-health="healthy"',
    'data-testid="health-phase" data-health="unhealthy"',
  ]);
  assert.match(html, /<span>for 5m<\/span>/);
  assert.match(html, /<span>1h<\/span>/);
  assert.doesNotMatch(html, /health-phase-commit/);
});

test('healthHistoryHTML links a deploy-correlated phase commit through repoBase', () => {
  const phases = [
    { status: 'unhealthy', since: '2026-07-01T12:00:00Z' },
    {
      status: 'healthy',
      since: '2026-07-01T11:00:00Z',
      deploy_correlated: true,
      commit: 'abcdef1234567890',
    },
  ];
  const html = r.healthHistoryHTML(
    phases,
    'https://forge.example/repo',
    Date.parse('2026-07-01T12:05:00Z'),
  );
  assert.match(html, /class="hp-commit sha-link"/);
  assert.match(html, /data-testid="health-phase-commit"/);
  assert.match(html, /href="https:\/\/forge\.example\/repo\/commit\/abcdef1234567890"/);
  assert.match(html, /title="deployed just before this phase began"/);
});

test('healthHistoryHTML shows no fold affordances when nothing folds', () => {
  const phases = [
    { status: 'healthy', since: '2026-07-01T12:00:00Z' },
    { status: 'unhealthy', since: '2026-07-01T11:00:00Z' },
  ];
  const html = r.healthHistoryHTML(phases, '', Date.parse('2026-07-01T12:05:00Z'));
  assert.doesNotMatch(html, /health-fold/);
  assert.doesNotMatch(html, /hp-raw/);
});

test('healthHistoryHTML folds routine cycles behind a summary line, a toggle and a raw list', () => {
  const phases = [
    { status: 'healthy', since: '2026-08-09T12:00:00Z' },
    { status: 'starting', since: '2026-08-09T11:59:00Z' },
    { status: 'healthy', since: '2026-08-09T10:00:00Z' },
    {
      status: 'starting',
      since: '2026-08-09T09:59:00Z',
      deploy_correlated: true,
      commit: 'aaa111bcd0000',
    },
    { status: 'healthy', since: '2026-08-09T08:00:00Z' },
    {
      status: 'starting',
      since: '2026-08-09T07:59:30Z',
      deploy_correlated: true,
      commit: 'bbb222bcd0000',
    },
    { status: 'healthy', since: '2026-08-09T06:00:00Z' },
  ];
  const html = r.healthHistoryHTML(
    phases,
    'https://forge.example/repo',
    Date.parse('2026-08-09T12:05:00Z'),
  );
  assert.equal((html.match(/data-testid="health-phase"/g) || []).length, 1);
  assert.match(html, /up in 1m/);
  assert.match(html, /data-testid="health-fold"/);
  assert.match(html, /hp-count">2<\/span> more starts since/);
  assert.match(html, /up in ≤1m/);
  assert.equal((html.match(/data-testid="health-fold-commit"/g) || []).length, 2);
  assert.match(html, /data-testid="health-fold-toggle"[^>]*><span class="btn-lbl">all 7 phases</);
  const raw = html.split('class="hp-raw"')[1];
  assert.ok(raw);
  assert.equal((raw.match(/class="hp-phase"/g) || []).length, 7);
  assert.doesNotMatch(raw, /data-testid="health-phase"/);
});

test('healthHistoryHTML caps the summary commit chips and counts the rest', () => {
  // The newest start is absorbed into the head line: five reach the summary (three chips + "+2").
  const HOUR = 3600000;
  const iso = (ms) => new Date(ms).toISOString().replace('.000', '');
  const base = Date.parse('2026-08-09T12:00:00Z');
  const phases = [{ status: 'healthy', since: iso(base) }];
  for (let i = 0; i < 6; i++) {
    phases.push({
      status: 'starting',
      since: iso(base - 2 * i * HOUR - 60000),
      deploy_correlated: true,
      commit: `c${i}0000000000`,
    });
    phases.push({ status: 'healthy', since: iso(base - 2 * (i + 1) * HOUR) });
  }
  const html = r.healthHistoryHTML(phases, '', Date.parse('2026-08-09T12:05:00Z'));
  assert.equal((html.match(/data-testid="health-fold-commit"/g) || []).length, 3);
  assert.match(html, /<span class="hp-commit">\+2<\/span>/);
});

test('healthHistoryHTML points the fold toggle at the raw list it reveals', () => {
  const phases = [
    { status: 'healthy', since: '2026-08-09T12:00:00Z' },
    { status: 'starting', since: '2026-08-09T11:59:00Z' },
    { status: 'healthy', since: '2026-08-09T10:00:00Z' },
  ];
  const withID = r.healthHistoryHTML(phases, '', Date.parse('2026-08-09T12:05:00Z'), { id: 'h7' });
  assert.match(withID, /aria-expanded="false" aria-controls="hp-raw-h7"/);
  assert.match(withID, /<div class="hp-raw" id="hp-raw-h7">/);
  const noID = r.healthHistoryHTML(phases, '', Date.parse('2026-08-09T12:05:00Z'));
  assert.doesNotMatch(noID, /aria-controls/);
  assert.match(noID, /<div class="hp-raw">/);
});

test('healthHistoryHTML keeps an incident and its last-good phase as full lines', () => {
  const phases = [
    {
      status: 'unhealthy',
      since: '2026-08-09T12:00:00Z',
      deploy_correlated: true,
      commit: 'abcdef1234567890',
    },
    { status: 'healthy', since: '2026-08-09T09:00:00Z' },
    { status: 'starting', since: '2026-08-09T08:59:00Z' },
    { status: 'healthy', since: '2026-08-09T07:00:00Z' },
    { status: 'starting', since: '2026-08-09T06:59:00Z' },
    { status: 'healthy', since: '2026-08-09T05:00:00Z' },
    { status: 'starting', since: '2026-08-09T04:59:00Z' },
    { status: 'healthy', since: '2026-08-09T03:00:00Z' },
  ];
  const html = r.healthHistoryHTML(phases, '', Date.parse('2026-08-09T12:05:00Z'));
  const rows = html.match(/data-testid="health-phase" data-health="(\w+)"/g);
  assert.deepEqual(rows, [
    'data-testid="health-phase" data-health="unhealthy"',
    'data-testid="health-phase" data-health="healthy"',
  ]);
  assert.match(html, /data-testid="health-phase-commit"/); // the incident keeps its chip
  assert.match(html, /hp-count">2<\/span> more starts since/);
});

test('healthHistoryHTML labels an on-demand service’s folded cycles as idle cycles', () => {
  const phases = [
    { status: 'stopped', since: '2026-08-09T12:00:00Z' },
    { status: 'healthy', since: '2026-08-09T11:00:00Z' },
    { status: 'starting', since: '2026-08-09T10:59:20Z' },
    { status: 'stopped', since: '2026-08-09T08:00:00Z' },
    { status: 'healthy', since: '2026-08-09T07:00:00Z' },
    { status: 'starting', since: '2026-08-09T06:59:00Z' },
    { status: 'stopped', since: '2026-08-09T04:00:00Z' },
  ];
  const html = r.healthHistoryHTML(phases, '', Date.parse('2026-08-09T12:05:00Z'), {
    onDemand: true,
  });
  assert.match(html, /hp-count">2<\/span> idle cycles since/);
});

test('healthStripHTML renders one duration-weighted segment per phase, oldest first', () => {
  const phases = [
    { status: 'unhealthy', since: '2026-07-01T12:00:00Z' },
    { status: 'starting', since: '2026-07-01T11:59:00Z' },
    { status: 'healthy', since: '2026-07-01T10:00:00Z' },
  ];
  const html = r.healthStripHTML(phases, Date.parse('2026-07-01T12:05:00Z'));
  assert.match(html, /^<div class="hp-strip" data-testid="health-strip" aria-hidden="true">/);
  const segs = html.match(/data-health="(\w+)"/g);
  assert.deepEqual(segs, [
    'data-health="healthy"',
    'data-health="starting"',
    'data-health="unhealthy"',
  ]);
  // flex-grow carries the duration in seconds.
  assert.match(html, /flex-grow:7140/);
  assert.match(html, /flex-grow:60/);
  assert.match(html, /flex-grow:300/);
  assert.match(html, /title="unhealthy · [^"]*for 5m"/);
  assert.equal(r.healthStripHTML([{ status: 'healthy', since: '2026-07-01T10:00:00Z' }], 0), '');
});

test('clogBtnHTML names the stack/service pair and escapes both into the data attributes', () => {
  const html = r.clogBtnHTML('web<x>', 'app "a"');
  assert.match(html, /^<button class="clog-btn" type="button" data-testid="clog-btn"/);
  assert.match(html, /data-clog-stack="web&lt;x&gt;"/);
  assert.match(html, /data-clog-service="app &quot;a&quot;"/);
  assert.match(html, /aria-label="logs for web&lt;x&gt; \/ app &quot;a&quot;"/);
  assert.doesNotMatch(html, /data-clog-host/);
});

test('clogBtnHTML without a service labels the merged all-services log', () => {
  const html = r.clogBtnHTML('web', '');
  assert.match(html, /data-clog-service=""/);
  assert.match(html, /title="logs for web \(all services\)"/);
});

test('clogBtnHTML tags a peer host so the stream routes through the proxy', () => {
  assert.match(r.clogBtnHTML('web', 'app', 'nuc'), /data-clog-host="nuc"/);
});

test('hostChipHTML renders the monogram chip with the supplied colour slot', () => {
  const html = r.hostChipHTML('nuc', 3);
  assert.match(html, /^<span class="host-chip" data-size="inline" role="button" tabindex="-1"/);
  assert.match(html, /aria-label="Filter view to host nuc"/);
  assert.match(html, /data-host-color="3"/);
  assert.match(html, /title="nuc">NUC<\/span>$/);
});

test('hostChipHTML drops the colour attribute for an unassigned slot', () => {
  assert.doesNotMatch(r.hostChipHTML('nuc', undefined), /data-host-color/);
});

test('hostTagHTML renders the drawer form of the same chip: full name, no button role', () => {
  const html = r.hostTagHTML('nuc', 2);
  assert.equal(
    html,
    '<span class="host-chip" data-size="tag" data-host-color="2" title="nuc"><span class="host-name">nuc</span></span>',
  );
  assert.doesNotMatch(r.hostTagHTML('<b>', undefined), /data-host-color|<b>/);
});

test('hostChipHTML is empty on a single-host instance (no host name)', () => {
  assert.equal(r.hostChipHTML('', 0), '');
  assert.equal(r.hostChipHTML(undefined, 0), '');
});

test('rosterVersionInnerHTML is empty while the stack has no health entry', () => {
  assert.equal(r.rosterVersionInnerHTML('web', undefined), '');
  assert.equal(r.rosterVersionInnerHTML('web', { services: [] }), '');
});

test('rosterVersionInnerHTML shows the lead service version plus a +N for the rest', () => {
  const health = {
    services: [
      { name: 'web', image: 'nginx:1.27' },
      { name: 'db', image: 'postgres:16' },
    ],
  };
  const html = r.rosterVersionInnerHTML('web', health);
  assert.match(html, /td-svc">web</);
  assert.match(html, /td-cur">1\.27</);
  assert.match(html, /ver-count" title="1 more service — open the row for every version">\+1</);
});

test('rosterVersionInnerHTML reports only a count when no lead service exists', () => {
  const health = {
    services: [
      { name: 'prometheus', image: 'prom/prometheus:v2' },
      { name: 'grafana', image: 'grafana/grafana:11' },
    ],
  };
  assert.equal(
    r.rosterVersionInnerHTML('monitoring', health),
    '<span class="ver-count" title="No single main service — open the row for every version">2 services</span>',
  );
});

test('rosterVersionCellHTML always emits the cell, empty for a disabled stack', () => {
  const health = { services: [{ name: 'web', image: 'nginx:1.27' }] };
  assert.equal(
    r.rosterVersionCellHTML('web', health, true),
    '<span class="col-version" data-testid="roster-version"></span>',
  );
  assert.match(r.rosterVersionCellHTML('web', health, false), /td-cur">1\.27</);
});

const updateCell = (updates) => r.rosterUpdateCellHTML(updates);
const updateWord = (updates) => (updateCell(updates).match(/>([^<>]+)<\/span><\/span>$/) || [])[1];

test('rosterUpdateCellHTML says the size of an update in a word', () => {
  const up = (o) => updateWord({ web: o });
  assert.equal(up({ latest: '1.4.3', in_major: '1.4.3', level: 'patch' }), 'patch 1.4.3');
  assert.equal(up({ latest: '1.5.0', in_major: '1.5.0', level: 'minor' }), 'minor 1.5.0');
  assert.equal(up({ latest: '2.0.0', level: 'major' }), 'major 2.0.0');
  assert.equal(up({ latest: '2.0.0', in_major: '1.4.3', level: 'patch' }), 'patch 1.4.3');
  assert.equal(up({ rebuilt: true }), 'rebuilt');
  assert.equal(up({ latest: '2.0.0', level: 'major', rebuilt: true }), 'rebuilt');
});

test('rosterUpdateCellHTML carries the testid, the level and a title naming every service', () => {
  const html = updateCell({
    web: { latest: '2.0.0', in_major: '1.5.0', level: 'minor' },
    db: { rebuilt: true },
  });
  assert.equal(
    html,
    '<span class="roster-update"><span data-testid="stack-update" data-level="minor" ' +
      'title="db: rebuilt\nweb: minor 1.5.0, major 2.0.0">minor 1.5.0</span></span>',
  );
});

test('rosterUpdateCellHTML takes patch before minor, then the first service by name', () => {
  const minor = { latest: '1.5.0', in_major: '1.5.0', level: 'minor' };
  const patch = { latest: '1.4.3', in_major: '1.4.3', level: 'patch' };
  assert.equal(updateWord({ a: minor, z: patch }), 'patch 1.4.3');
  const other = { latest: '3.1.0', in_major: '3.1.0', level: 'minor' };
  assert.equal(updateWord({ b: other, a: minor }), 'minor 1.5.0');
});

test('rosterUpdateCellHTML shows an older peer version without a word or a level', () => {
  const html = updateCell({ web: { latest: '1.22.6' } });
  assert.match(html, />1\.22\.6<\/span><\/span>$/);
  assert.doesNotMatch(html, /data-level/);
});

test('rosterUpdateCellHTML is an empty cell without an update', () => {
  for (const updates of [undefined, null, {}, { web: { running: '1.0' } }]) {
    assert.equal(updateCell(updates), '<span class="roster-update"></span>');
  }
});

test('rosterUpdateCellHTML escapes what the registry and the repo sent', () => {
  const html = updateCell({ '<svc>': { latest: '"1"' } });
  assert.doesNotMatch(html, /<svc>|title="[^"]*"1"/);
  assert.match(html, /&lt;svc&gt;/);
});

test('rosterVersionCellHTML leaves the update token to the Update cell, for the same service', () => {
  const health = {
    services: [
      { name: 'web', image: 'nginx:1.27' },
      { name: 'db', image: 'postgres:16.4' },
    ],
  };
  const updates = { db: { latest: '16.4.1', in_major: '16.4.1', level: 'patch' } };
  const html = r.rosterVersionCellHTML('web', health, false, updates);
  assert.match(html, /td-svc">db</);
  assert.match(html, /td-cur">16\.4</);
  assert.doesNotMatch(html, /td-upd|16\.4\.1/);
});

test('rosterStatusHTML lets a live deploy win over every stored state', () => {
  const html = r.rosterStatusHTML({ name: 'web', disabled: true, last_status: 'success' }, true);
  assert.match(html, /data-status="deploying"/);
  assert.match(html, /spinner/);
});

test('rosterStatusHTML falls through deploy → disabled or never deployed (empty) → last badge', () => {
  assert.equal(r.rosterStatusHTML({ disabled: true, last_status: 'success' }, false), '');
  assert.equal(r.rosterStatusHTML({ disabled: false }, false), '');
  assert.match(
    r.rosterStatusHTML({ last_status: 'success' }, false),
    /^<span class="badge" data-status="success"/,
  );
});

test('rosterStatusHTML carries no hold and no heal count: they are tags of the second line', () => {
  const held = { since: '2026-09-29T00:05:00Z', status: 'rolled_back', commit: 'd430ece9aa' };
  const html = r.rosterStatusHTML(
    { name: 'signal', last_status: 'rolled_back', held, healed_7d: 3 },
    false,
  );
  assert.match(html, /data-status="rolled_back"/);
  assert.doesNotMatch(html, /held|heal/);
});

const ROW_NOW = Date.parse('2026-10-07T02:30:00Z');
const ROW_FMT = { clock: () => '02:45', ago: () => '2m ago' };
const svc = (name, status, over) => ({ name, state: 'running', status, ...over });

function rosterRow(entry, health, over) {
  const c = { entry, health, autosyncOn: true, nowMs: ROW_NOW, ...over };
  const summary = stackState(c, ROW_FMT);
  return r.tableRowHTML(r.ROW_KIND.roster, {
    host: '',
    stack: entry.name,
    entry,
    health,
    summary,
    sentence: stackStory(c, summary, ROW_FMT).sentence,
    version: '',
    update: '',
    status: r.rosterStatusHTML(entry, false),
    lastAt: '',
    absolute: false,
    commit: 'd430ece9aa',
  });
}

const okEntry = { name: 'web', last_status: 'success' };
const threeHealthy = {
  status: 'healthy',
  services: [svc('a', 'healthy'), svc('b', 'healthy'), svc('c', 'stopped', { on_demand: true })],
};

test('a healthy roster row says one word and a count, and has no second line', () => {
  const html = rosterRow(okEntry, {
    status: 'healthy',
    services: [svc('a', 'healthy'), svc('b', 'healthy'), svc('c', 'stopped')],
  });
  assert.ok(
    html.includes(
      '<span class="badge" data-testid="stack-state" data-state="healthy" data-tone="ok">healthy</span>',
    ),
  );
  assert.match(html, /data-testid="health-pill" data-health="healthy"[^>]*>2 of 3<\/span>/);
  assert.ok(html.endsWith('<span class="roster-note"></span>'));
  assert.doesNotMatch(html, /stack-mark|stack-sentence|stack-tag/);
});

test('the count takes a stopped on-demand container as healthy and lists every service', () => {
  const html = rosterRow(okEntry, threeHealthy);
  assert.match(html, /title="a: healthy\nb: healthy\nc: stopped">3 of 3<\/span>/);
});

test('a service without a health status is listed with its container state', () => {
  const html = rosterRow(okEntry, {
    status: 'healthy',
    services: [{ name: 'proxy', state: 'running' }],
  });
  assert.match(html, /title="proxy: running">0 of 1<\/span>/);
});

test('a held unhealthy row has the word, the sentence and the held tag', () => {
  const held = { since: '2026-10-07T02:00:00Z', status: 'failed', commit: 'abeb8e2b11' };
  const entry = { name: 'web', last_status: 'failed', held };
  const html = rosterRow(entry, {
    status: 'unhealthy',
    services: [svc('web', 'unhealthy')],
  });
  assert.match(html, /data-state="update failed" data-tone="bad">update failed</);
  assert.match(
    html,
    /<span class="roster-sentence" data-testid="stack-sentence">Update failed\. The new version was left running and is not healthy\.<\/span>/,
  );
  assert.match(
    html,
    /<span class="held-chip" data-testid="held-chip" data-tag="held" title="The change at abeb8e2 failed [^"]*not retried until a new commit changes web\."><svg.*?<\/svg>held<\/span>/s,
  );
});

test('a retrying row has the next try tag with the backoff tooltip', () => {
  const held = {
    since: '2026-10-07T02:06:16Z',
    status: 'failed',
    commit: 'abeb8e2b11',
    attempts: 1,
    retry_at: '2026-10-07T02:45:00Z',
  };
  const html = rosterRow({ name: 'web', last_status: 'failed', held }, undefined);
  assert.match(html, /data-state="retrying"/);
  assert.match(
    html,
    /data-testid="held-chip" data-tag="retry" title="The change at abeb8e2 failed before it started \(1 attempt so far\), [^"]*if it keeps failing, it is held\."><svg.*?<\/svg>next try 02:45<\/span>/s,
  );
});

test('a change held after failing before it started counts the attempts', () => {
  const held = { status: 'failed', attempts: 3 };
  const html = rosterRow({ name: 'web', last_status: 'failed', held }, undefined);
  assert.match(html, /title="The change failed 3 times before it started, last\./);
});

test('a flapping row carries the heal-count tag with its tooltip, an incident a stack-tag', () => {
  const entry = {
    ...okEntry,
    healed_7d: 2,
    last_incident: { status: 'failed', at: '2026-10-06T02:00:00Z' },
  };
  const html = rosterRow(entry, threeHealthy);
  assert.match(
    html,
    /data-testid="heal-count" data-tag="healed" title="Self-heal restored this stack 2 times in the last 7 days">healed 2× in 7 d</,
  );
  assert.match(html, /data-testid="stack-tag" data-tag="incident">failed 2m ago</);
});

test('a parked row reads parked, with no count and an empty status', () => {
  const html = rosterRow({ name: 'wip', disabled: true, last_status: 'success' }, undefined);
  assert.match(html, /data-state="parked" data-tone="muted">parked</);
  assert.doesNotMatch(html, /health-pill|status-badge|stack-sentence/);
  assert.match(html, /<span class="roster-status"><\/span>/);
});

test('a row without health data shows only the word', () => {
  for (const health of [
    undefined,
    {},
    { status: 'stopped' },
    { status: 'healthy', services: [] },
  ]) {
    const html = rosterRow(okEntry, health);
    assert.doesNotMatch(html, /health-pill/, JSON.stringify(health));
    assert.match(html, /data-testid="stack-state"/);
  }
});

test('a row that differs from Git carries the mark after the word, a lost host none', () => {
  const entry = { ...okEntry, deviation: { items: [{ service: 'a' }] } };
  assert.match(
    rosterRow(entry, threeHealthy),
    />healthy<\/span><span class="state-mark" data-testid="stack-mark" title="Runs differently from Git">≠ Git<\/span><span class="sr-only">: runs differently from Git<\/span>/,
  );
  assert.ok(
    rosterRow(entry, threeHealthy).endsWith('<span class="roster-note"></span>'),
    'a difference alone costs no line',
  );
  const lost = rosterRow(entry, threeHealthy, { hostLost: true });
  assert.match(lost, /data-state="last known"/);
  assert.doesNotMatch(lost, /stack-mark/);
});

test('a row escapes a hostile stack name and service name', () => {
  const html = rosterRow(
    { name: XSS, last_status: 'success', deviation: { items: [{ service: XSS }] } },
    { status: 'unhealthy', services: [svc(XSS, 'unhealthy')] },
  );
  assert.ok(!html.includes(XSS));
  assert.ok(html.includes(r.escapeHtml(XSS)));
});

test('the row shows the commit as text, never a link', () => {
  const html = rosterRow(okEntry, threeHealthy);
  assert.match(html, /<span class="roster-sha"[^>]*>d430ece<\/span>/);
  assert.doesNotMatch(html, /<a[ >]/);
});

// Fixed clock: the renderers take it as a parameter, so wait text is asserted exactly.
const NOW = Date.parse('2026-07-28T12:00:00Z');
const queuedItem = {
  since: new Date(NOW - 120000).toISOString(),
  changed_files: ['a', 'b'],
};

test('autosyncDetailHTML reports the wait for a queued stack', () => {
  const html = r.autosyncDetailHTML({ name: 'web', effective: true }, queuedItem, NOW);
  assert.match(html, /2 files/);
  assert.match(html, /data-testid="wait-cell">2m</);
  assert.match(
    r.autosyncDetailHTML(
      { effective: true },
      { since: queuedItem.since, changed_files: ['a'] },
      NOW,
    ),
    /1 file</,
  );
});

test('autosyncDetailHTML reports the resting state when nothing is queued', () => {
  assert.equal(r.autosyncDetailHTML({ effective: true }, undefined, NOW), 'synced');
  assert.equal(r.autosyncDetailHTML({ effective: false }, undefined, NOW), 'paused · no changes');
});

test('autosyncPosText numbers a queue row and dots a queued all-stacks row', () => {
  assert.equal(r.autosyncPosText(2, queuedItem), '2');
  assert.equal(r.autosyncPosText(0, undefined), '0');
  assert.equal(r.autosyncPosText(null, queuedItem), '●');
  assert.equal(r.autosyncPosText(null, undefined), '');
});

test('autosyncReasonChipHTML prefers the queue item reason over the snapshot', () => {
  assert.equal(
    r.autosyncReasonChipHTML({ effective: false }, { reason: 'stack' }),
    '<span class="reason reason-stack">paused in config</span>',
  );
  assert.equal(
    r.autosyncReasonChipHTML({ effective: false, overridden: true }, undefined),
    '<span class="reason reason-stack">paused here</span>',
  );
  assert.equal(
    r.autosyncReasonChipHTML({ effective: false }, undefined),
    '<span class="reason reason-global">global</span>',
  );
  // An unknown reason is escaped text, never markup.
  const odd = r.autosyncReasonChipHTML({ effective: false }, { reason: XSS });
  assert.doesNotMatch(odd, /<img/);
  assert.equal(
    odd,
    '<span class="reason reason-unknown">"&gt;&lt;img src=x onerror=alert(1)&gt;</span>',
  );
  assert.equal(r.autosyncReasonChipHTML({ effective: true }, { reason: 'stack' }), '');
});

test('autosyncSwitchTitle names the action, not the state', () => {
  assert.equal(r.autosyncSwitchTitle({ effective: true }), 'Pause autosync');
  assert.equal(r.autosyncSwitchTitle({ effective: false }), 'Resume autosync');
});

test('autosyncRowHTML tags a queue row without a second switch testid', () => {
  const html = r.autosyncRowHTML({ name: 'web', effective: true }, 1, queuedItem, NOW);
  assert.match(html, /data-testid="queue-item"/);
  assert.ok(!html.includes('stack-switch'), `queue row must not expose a switch testid: ${html}`);
  assert.match(html, /class="qpos">1</);
  assert.match(html, /aria-checked="true"/);
});

test('autosyncRowHTML tags an all-stacks row as the switch owner', () => {
  const html = r.autosyncRowHTML({ name: 'web', effective: false }, null, undefined, NOW);
  assert.match(html, /data-testid="stack-item"/);
  assert.match(html, /data-testid="stack-switch"/);
  assert.match(html, /class="qpos blank"><\/div>/);
  assert.match(html, /aria-checked="false"/);
  assert.match(html, /title="Resume autosync"/);
});

test('autosyncRowHTML escapes the stack name in both text and attributes', () => {
  const html = r.autosyncRowHTML({ name: 'a<b&"c"', effective: true }, null, undefined, NOW);
  assert.ok(!html.includes('a<b&"c"'), `raw name leaked: ${html}`);
  assert.match(html, /data-stack="a&lt;b&amp;&quot;c&quot;"/);
  assert.match(html, /class="stack-name">a&lt;b&amp;"c"/);
});

test('runSummaryHTML names the active stack and how much of the run is left', () => {
  assert.equal(
    r.runSummaryHTML(['web'], ['db', 'cache']),
    '<b>web</b> deploying · 2 more this run',
  );
  assert.equal(r.runSummaryHTML(['web'], []), '<b>web</b> deploying · last in this run');
});

test('runSummaryHTML counts a queue with nothing deploying yet', () => {
  assert.equal(r.runSummaryHTML([], ['db']), '1 stack upcoming');
  assert.equal(r.runSummaryHTML([], ['db', 'cache']), '2 stacks upcoming');
});

test('runSummaryHTML reports an empty run', () => {
  assert.equal(r.runSummaryHTML([], []), 'Nothing deploying.');
});

test('runSummaryHTML escapes the active stack names', () => {
  assert.equal(r.runSummaryHTML(['a<b'], []), '<b>a&lt;b</b> deploying · last in this run');
});

test('runRowHTML marks the active row and passes the badge through unescaped', () => {
  const html = r.runRowHTML('web', '<svg/>', 'deploying now', true);
  assert.match(html, /class="run-row active"/);
  assert.match(html, /class="run-badge ship"><svg\/></);
  assert.match(html, /class="run-detail">deploying now</);
});

test('runRowHTML escapes the stack name in both text and attributes', () => {
  const html = r.runRowHTML('a<b&"c"', '1', 'next', false);
  assert.ok(!html.includes('a<b&"c"'), `raw name leaked: ${html}`);
  assert.match(html, /data-stack="a&lt;b&amp;&quot;c&quot;"/);
  assert.match(html, /class="run-name">a&lt;b&amp;"c"/);
});

test('runListHTML leads with the active stack and numbers the rest in order', () => {
  const html = r.runListHTML(['web'], ['db', 'cache']);
  const details = [...html.matchAll(/class="run-detail">([^<]*)</g)].map((m) => m[1]);
  assert.deepEqual(details, ['deploying now', 'next', 'then']);
  assert.ok(html.includes(`class="run-badge ship">${r.SHIP_ICON}<`), `ship badge missing: ${html}`);
  const positions = [...html.matchAll(/class="run-badge">(\d+)</g)].map((m) => m[1]);
  assert.deepEqual(positions, ['1', '2']);
});

test('runListHTML falls back to the one "Nothing deploying." empty state', () => {
  assert.equal(r.runListHTML([], []), r.emptyHTML('none', 'Nothing deploying.'));
  assert.equal(r.runSummaryHTML([], []), 'Nothing deploying.');
});

test('watchedLeadHTML links the commit the settled lead names', () => {
  const entry = { last_status: 'success', last_commit: 'deadbeefcafe1234' };
  const html = r.watchedLeadHTML(entry, 2, 'https://git.example/repo');
  assert.match(
    html,
    /Unchanged since <a[^>]*href="https:\/\/git\.example\/repo\/commit\/deadbeefcafe1234"/,
  );
  assert.match(html, /title="deadbeefcafe1234"/);
  assert.match(html, />deadbee</); // the short SHA stays the link text
});

test('watchedLeadHTML leaves an unsettled lead as plain text', () => {
  // Only the settled phrasing names a commit; anything else must not gain a link.
  const html = r.watchedLeadHTML(
    { last_status: 'failed', last_commit: 'deadbeefcafe1234' },
    1,
    'b',
  );
  assert.ok(!html.includes('<a '), `unexpected link: ${html}`);
});

test('watchedLeadHTML stays plain text when the entry names no commit', () => {
  const html = r.watchedLeadHTML({ last_status: 'success', last_commit: '' }, 1, 'b');
  assert.ok(!html.includes('<a '), `unexpected link: ${html}`);
});

test('watchedPanelHTML lists the watched files and appends the settings entry', () => {
  const html = r.watchedPanelHTML(
    { watched: ['compose.yaml', 'app.env'], watched_config: true },
    'b',
  );
  const files = [...html.matchAll(/class="wp-file" data-testid="watched-file">([^<]*)</g)].map(
    (m) => m[1],
  );
  assert.deepEqual(files, ['compose.yaml', 'app.env']);
  assert.match(html, /class="wp-config" data-testid="watched-config"/);
});

test('watchedPanelHTML counts the settings entry in the lead', () => {
  // The synthetic config entry is a hashed input: one file plus it reads as plural.
  const entry = { watched: ['compose.yaml'], watched_config: true };
  assert.match(r.watchedPanelHTML(entry, 'b'), /A deploy runs when any of these change:/);
  // Counter-probe: the file count alone would read singular, so the assertion above discriminates.
  assert.match(r.watchedLeadHTML(entry, 1, 'b'), /A deploy runs when this file changes:/);
});

test('watchedPanelHTML drops the list when nothing is watched', () => {
  const html = r.watchedPanelHTML({}, 'b');
  assert.ok(!html.includes('wp-files'), `unexpected list: ${html}`);
  assert.match(html, /data-testid="watched-lead">Nothing tracked yet/);
});

test('watchedPanelHTML escapes the watched file names', () => {
  const html = r.watchedPanelHTML({ watched: ['a<b&"c".env'] }, 'b');
  assert.ok(!html.includes('a<b&"c"'), `raw path leaked: ${html}`);
  assert.match(html, /watched-file">a&lt;b&amp;"c"\.env</);
});

test('driftListHTML lists the drifted services with their status', () => {
  const html = r.driftListHTML([
    { name: 'web', status: 'exited' },
    { name: 'db', status: 'missing' },
  ]);
  const names = [...html.matchAll(/class="hd-name">([^<]*)</g)].map((m) => m[1]);
  assert.deepEqual(names, ['web', 'db']);
  assert.match(html, /class="hd-status hd-exited">exited</);
});

test('driftListHTML escapes the drifted service name and status', () => {
  const html = r.driftListHTML([{ name: 'a<b&"c"', status: 'x"y' }]);
  assert.ok(!html.includes('a<b&"c"'), `raw name leaked: ${html}`);
  assert.match(html, /class="hd-name">a&lt;b&amp;"c"</);
  // Attribute and text take different escapes: the quote dies inside the class, stays as typed in the text.
  assert.match(html, /class="hd-status hd-x&quot;y">x"y</);
});

test('filesPanelHTML renders one escaped path per line', () => {
  const html = r.filesPanelHTML(['a/b.yaml', 'x<y.env']);
  assert.equal(
    html,
    '<span class="file-path">a/b.yaml</span><br><span class="file-path">x&lt;y.env</span>',
  );
});

test('filesPanelHTML renders nothing for an empty change set', () => {
  assert.equal(r.filesPanelHTML([]), '');
});

test('diffContentHTML tags each line with its diff class', () => {
  const html = r.diffContentHTML('@@ -1 +1 @@\n-old\n+new\n plain');
  const classes = [...html.matchAll(/class="diff-line([^"]*)"/g)].map((m) => m[1].trim());
  assert.deepEqual(classes, ['diff-hunk', 'diff-del', 'diff-add', '']);
  // A '\n' under white-space: pre doubles the line height.
  assert.ok(!html.includes('\n'), `newline between lines: ${html}`);
});

test('diffContentHTML drops the leading git header block but keeps hunks and content', () => {
  const diff =
    'diff --git a/x.yml b/x.yml\nindex 1..2 100644\n--- a/x.yml\n+++ b/x.yml\n' +
    '@@ -1,2 +1,2 @@\n-- old comment\n+new\n@@ -9 +9 @@\n-z';
  const html = r.diffContentHTML(diff);
  assert.ok(!/diff --git|index 1|a\/x\.yml|b\/x\.yml/.test(html), `header leaked: ${html}`);
  assert.equal([...html.matchAll(/class="diff-line/g)].length, 5);
  assert.match(html, /diff-hunk">@@ -1,2/);
  assert.match(html, /diff-del">-- old comment/);
});

test('diffContentHTML escapes diff payload that looks like markup', () => {
  const html = r.diffContentHTML('+<script>alert(1)</script>');
  assert.ok(!html.includes('<script>'), `raw markup leaked: ${html}`);
  assert.match(html, /diff-add">\+&lt;script&gt;/);
});

test('diffPanelHTML expands a lone file but collapses several', () => {
  const one = r.diffPanelHTML({ 'a/compose.yaml': '+x' }, null, null, '');
  assert.match(one, /class="diff-file-header expanded"/);
  const many = r.diffPanelHTML({ 'a/compose.yaml': '+x', 'b/app.env': '-y' }, null, null, '');
  assert.ok(!many.includes('expanded'), `unexpectedly expanded: ${many}`);
  const names = [...many.matchAll(/diff-file-header[^>]*>.*?<span>([^<]*)</g)].map((m) => m[1]);
  assert.deepEqual(names, ['compose.yaml', 'app.env']);
});

test('diffPanelHTML prefixes the commit head and passes the forge base through', () => {
  const commits = [{ sha: '1234567abcdef', subject: 'bump', author: 'ci' }];
  const html = r.diffPanelHTML({ 'a.yaml': '+x' }, commits, null, 'https://forge/r');
  assert.match(html, /^<div class="diff-head"/);
  assert.match(html, /href="https:\/\/forge\/r\/commit\/1234567abcdef"/);
  assert.ok(html.indexOf('diff-head') < html.indexOf('diff-file-section'));
});

test('diffPanelHTML renders only the sections when there is no head', () => {
  const html = r.diffPanelHTML({ 'a.yaml': '+x' }, null, null, '');
  assert.match(html, /^<div class="diff-file-section"/);
});

test('hookPhaseHTML numbers a phase only when several hooks share it', () => {
  const one = r.hookPhaseHTML({ phase: 'pre', index: 1, total: 1, stack: 'web' });
  assert.match(one, /pre hook</);
  const many = r.hookPhaseHTML({ phase: 'post', index: 2, total: 3, stack: 'web' });
  assert.match(many, /post hook 2\/3</);
});

test('hookPhaseHTML carries the stack on its log button', () => {
  const html = r.hookPhaseHTML({ phase: 'pre', total: 1, stack: 'a"b' });
  assert.match(html, /data-hook-log="a&quot;b"/);
  assert.match(html, /class="clog-btn hook-log-btn"/);
});

test('rolloutPhaseHTML names the service and numbers it only among several', () => {
  const one = r.rolloutPhaseHTML({ stack: 'app', service: 'web', index: 1, total: 1 });
  assert.match(one, /rolling web$/);
  const many = r.rolloutPhaseHTML({ stack: 'app', service: 'web', index: 1, total: 2 });
  assert.match(many, /rolling web \(1\/2\)$/);
});

test('rolloutPhaseHTML escapes the service name', () => {
  const html = r.rolloutPhaseHTML({ stack: 'app', service: '<b>x', index: 1, total: 1 });
  assert.ok(!html.includes('<b>'), `raw markup leaked: ${html}`);
});

test('logLineHTML gives child-process output a cmd prefix, not a level badge', () => {
  const html = r.logLineHTML({
    time: '2026-07-28T10:00:00Z',
    level: 'info',
    msg: 'pulling',
    attrs: { cmd: 'docker', stream: 'stdout' },
  });
  assert.match(html, /class="log-cmd" data-testid="cmd-prefix">\[docker\]</);
  assert.ok(!html.includes('level-badge'), `unexpected level badge: ${html}`);
  assert.match(html, /class="log-msg">pulling</);
});

test('logLineHTML prefixes the stack for hook output too', () => {
  const html = r.logLineHTML({
    time: '2026-07-28T10:00:00Z',
    level: 'info',
    msg: 'hi',
    attrs: { cmd: 'sh', stream: 'stdout', stack: 'web' },
  });
  assert.match(html, /class="log-stack" data-testid="stack-prefix"[^>]*>\[web\]</);
});

test('the stack prefix carries the name and the affordances that make it a filter control', () => {
  const html = r.logLineHTML({
    time: '2026-07-28T10:00:00Z',
    level: 'info',
    msg: 'deploying stack',
    attrs: { stack: 'arr-stack' },
  });
  assert.match(html, /data-stack="arr-stack"/);
  assert.match(html, /role="button"/);
  assert.match(html, /tabindex="0"/);
});

test('a stack name with quotes cannot break out of the data-stack attribute', () => {
  const html = r.logLineHTML({
    time: '2026-07-28T10:00:00Z',
    level: 'info',
    msg: 'deploying stack',
    attrs: { stack: 'we"b<script>' },
  });
  assert.ok(!html.includes('<script>'), 'expected the raw tag escaped, got: ' + html);
  assert.ok(!html.includes('data-stack="we"b'), 'expected the quote escaped, got: ' + html);
});

test('logLineHTML renders a level line with its badge, pill and attrs blob', () => {
  const html = r.logLineHTML({
    time: '2026-07-28T10:00:00Z',
    level: 'error',
    msg: 'could not save deploy state',
    attrs: { stack: 'web', event_id: 'e1', took: '3s' },
  });
  assert.match(html, /data-testid="level-badge">error</);
  assert.match(html, /data-testid="diff-pill" data-event-id="e1"/);
  // stack and event_id have their own surfaces.
  assert.match(html, /class="log-attrs">took=3s</);
});

test('logLineHTML drops the attrs blob when nothing is left to show', () => {
  const html = r.logLineHTML({
    time: '2026-07-28T10:00:00Z',
    level: 'info',
    msg: 'ok',
    attrs: { stack: 'web', event_id: 'e1' },
  });
  assert.ok(!html.includes('log-attrs'), `unexpected attrs blob: ${html}`);
});

test('logLineHTML escapes the message and the attr values', () => {
  const html = r.logLineHTML({
    time: '2026-07-28T10:00:00Z',
    level: 'info',
    msg: '<script>x</script>',
    attrs: { path: 'a<b' },
  });
  assert.ok(!html.includes('<script>'), `raw markup leaked: ${html}`);
  assert.match(html, /class="log-attrs">path=a&lt;b</);
});

// The visible text of one History entry line.
const entryText = (html) =>
  html
    .replace(/<p class="ar-hint">.*?<\/p>/, '')
    .replace(/<svg.*?<\/svg>/gs, '')
    .replace(/<[^>]*>/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();

test('auditRowsHTML renders each record as a closed entry button, the commit as text', () => {
  const html = r.auditRowsHTML(
    [
      {
        id: 7,
        timestamp: '2026-07-28T10:00:00Z',
        status: 'success',
        duration_ms: 3000,
        commit_sha: 'abc1234def',
        changed_files: 3,
      },
      { id: 6, timestamp: '2026-07-28T09:00:00Z', status: 'rolled_back', duration_ms: 1000 },
    ],
    false,
  );
  assert.match(
    html,
    /<button type="button" class="audit-row" data-testid="history-entry" aria-expanded="false" data-status="success" data-entry="7">/,
  );
  assert.ok(!html.includes('href='), `an entry line holds no link: ${html}`);
  assert.match(html, /class="ar-status"><span class="badge" data-status="success"/);
  assert.match(html, /class="ar-sha">abc1234</);
  assert.match(html, /class="ar-files">3 files</);
  assert.ok(!html.includes('tried'), html);
});

test('auditRowsHTML says how often a repeated outcome was tried, and 1 file', () => {
  const rec = {
    id: 1,
    timestamp: '2026-07-28T10:00:00Z',
    status: 'failed',
    repeat_count: 12,
    changed_files: 1,
    commit_sha: 'abc1234def',
    duration_ms: 4000,
  };
  const text = entryText(r.auditRowsHTML([rec], false));
  assert.match(text, /^failed tried 12× \S.* ago abc1234 4s 1 file$/);
  const once = entryText(r.auditRowsHTML([{ ...rec, repeat_count: 1 }], false));
  assert.ok(!once.includes('tried'), once);
});

test('auditRowsHTML leaves out the parts a record does not have', () => {
  const html = r.auditRowsHTML([{ timestamp: '2026-07-28T10:00:00Z', status: 'removed' }], false);
  for (const part of ['ar-sha', 'ar-dur', 'ar-files', 'ar-tried'])
    assert.ok(!html.includes(part), `${part}: ${html}`);
  assert.match(html, /data-entry="2026-07-28T10:00:00Z"/);
});

test('auditRowsHTML swaps lead and tooltip with the time mode', () => {
  const rec = [{ timestamp: '2026-07-28T10:00:00Z', status: 'success', duration_ms: 1000 }];
  const abs = r.auditRowsHTML(rec, true);
  const rel = r.auditRowsHTML(rec, false);
  const lead = (h) => /class="ar-time"[^>]*>([^<]*)</.exec(h)[1];
  const tip = (h) => /class="ar-time"[^>]*title="([^"]*)"/.exec(h)[1];
  assert.equal(lead(abs), tip(rel));
  assert.equal(lead(rel), tip(abs));
  assert.notEqual(lead(abs), lead(rel));
});

test('historyDetailHTML escapes the error text', () => {
  const html = r.historyDetailHTML(
    { status: 'failed', error: 'docker compose up: boom <b>"x"' },
    {},
  );
  assert.ok(!html.includes('<b>'), `raw markup leaked: ${html}`);
  assert.match(html, /class="ar-cause">boom &lt;b&gt;"x"</);
  assert.match(html, /<pre [^>]*>docker compose up: boom &lt;b&gt;"x"<\/pre>/);
});

test('historyDetailHTML shows a failure: condensed cause, output, then the commit', () => {
  const html = r.historyDetailHTML(
    {
      status: 'failed',
      error: 'docker compose up: exit status 1: no such image',
      commit_sha: 'abc1234def',
    },
    { repoBase: 'https://forge/r' },
  );
  const cause = html.indexOf('class="ar-cause">no such image<');
  const output = html.indexOf('data-testid="history-output"');
  const commit = html.indexOf('class="ar-commit"');
  assert.ok(cause > -1 && output > cause && commit > output, html);
  assert.match(html, /<div class="eyebrow">Output<\/div>/);
  assert.match(
    html,
    /<a [^>]*href="https:\/\/forge\/r\/commit\/abc1234def" target="_blank" rel="noopener noreferrer">Commit on the forge<\/a>/,
  );
  assert.ok(!html.includes('What changed'), html);
  assert.ok(!html.includes('Why skipper stepped in'), html);
});

test('historyDetailHTML says a cause once when the error has nothing to condense', () => {
  const html = r.historyDetailHTML({ status: 'failed', error: 'no stack directory' }, {});
  assert.ok(!html.includes('ar-cause'), html);
  assert.match(html, />no stack directory<\/pre>/);
});

test('historyDetailHTML shows why a heal ran, and nothing without drift', () => {
  const drift = [{ name: 'db', status: 'stopped' }];
  for (const status of ['healed', 'heal_exhausted']) {
    const html = r.historyDetailHTML({ status }, { drift });
    assert.match(html, /<div class="eyebrow">Why skipper stepped in<\/div>/);
    assert.match(html, /class="hd-name">db<\/span><span class="hd-status hd-stopped">stopped/);
  }
  assert.equal(r.historyDetailHTML({ status: 'healed' }, { drift: [] }), '');
  assert.equal(r.historyDetailHTML({ status: 'success' }, { drift }), '');
});

test('historyDetailHTML of a success without files is only the commit', () => {
  const html = r.historyDetailHTML({ status: 'success', commit_sha: 'abc1234def' }, {});
  assert.equal(html, '<span class="ar-commit">abc1234</span>');
});

test('historyDetailHTML words each diff state under its file count', () => {
  const rec = { status: 'success', changed_files: 1 };
  const loading = r.historyDetailHTML(rec, { diff: { state: 'loading' } });
  assert.match(loading, /<div class="eyebrow">What changed · 1 file<\/div>/);
  assert.match(loading, /data-state="loading">Loading what changed…</);
  const gone = r.historyDetailHTML({ ...rec, changed_files: 2 }, { diff: { state: 'gone' } });
  assert.match(gone, /What changed · 2 files</);
  assert.match(
    gone,
    /data-state="gone">The diff of this deploy is no longer kept\. The commit is on the forge\.</,
  );
  // The panel puts its load-error notice, which carries a listener, into the empty block.
  const error = r.historyDetailHTML(rec, { diff: { state: 'error' } });
  assert.match(error, /data-state="error"><\/div>/);
});

test('historyDetailHTML renders the diff and the commits it came with', () => {
  const html = r.historyDetailHTML(
    { status: 'success', changed_files: 1, commit_sha: 'abc1234def' },
    {
      repoBase: '',
      diff: {
        state: 'ok',
        diffs: { 'web/docker-compose.yml': '+image: nginx:1.26' },
        commits: [
          {
            sha: 'def5678abc',
            subject: 'bump <nginx>',
            author: 'ann',
            date: '2026-07-28T10:00:00Z',
          },
        ],
      },
    },
  );
  assert.match(html, /data-testid="diff-panel"/);
  assert.match(html, /nginx:1\.26/);
  assert.match(html, /bump &lt;nginx&gt;/);
  assert.match(html, /def5678/);
  assert.match(html, /— ann, /);
  assert.ok(!html.includes('class="ar-commit"'), html);
  assert.ok(!html.includes('Commit on the forge'), html);
});

test('historyDetailHTML says when a deploy recorded no diff', () => {
  const html = r.historyDetailHTML(
    { status: 'success', changed_files: 1 },
    { diff: { state: 'ok', diffs: {}, commits: null } },
  );
  assert.match(html, />No diff recorded\.</);
  assert.equal(html.includes('ar-commit'), false);
});

test('auditRowsHTML renders nothing for an empty history', () => {
  assert.equal(r.auditRowsHTML([], false), '');
});

test('clogSvcsHTML marks the selected services active', () => {
  const html = r.clogSvcsHTML([{ name: 'web' }, { name: 'db' }], ['db']);
  assert.match(html, /class="clog-chip" type="button" data-svc="web"/);
  assert.match(html, /class="clog-chip active" type="button" data-svc="db"/);
  assert.match(html, /class="clog-chip" type="button" data-svc="">all</);
  assert.match(
    r.clogSvcsHTML([{ name: 'web' }], []),
    /class="clog-chip active" type="button" data-svc="">all</,
  );
});

test('clogSvcsHTML escapes a service name into attribute and label', () => {
  const html = r.clogSvcsHTML([{ name: 'a"<b' }], []);
  assert.match(html, /data-svc="a&quot;&lt;b">a"&lt;b</);
});

test('serviceVersionHTML with a newer-tag update appends the amber marker', () => {
  const html = r.serviceVersionHTML('server', 'gitea/gitea:1.22.3', true, {
    running: '1.22.3',
    latest: '1.22.6',
  });
  assert.match(html, /class="td-svc"[^>]*>server</);
  assert.match(html, /class="td-cur">1\.22\.3</);
  assert.match(html, /class="td-upd"/);
  assert.match(html, /⇡/);
  assert.match(html, />1\.22\.6</);
  assert.match(html, /title="[^"]*upstream 1\.22\.6 available/);
  assert.match(html, /aria-label="[^"]*1\.22\.6 available/);
});

test('serviceVersionHTML with a rebuilt update marks the tag as rebuilt, not a new version', () => {
  const html = r.serviceVersionHTML('traefik', 'traefik:v3.1', true, {
    running: 'v3.1',
    rebuilt: true,
  });
  assert.match(html, /class="td-upd"/);
  assert.match(html, />rebuilt</);
  assert.match(html, /title="[^"]*rebuilt upstream/);
  assert.doesNotMatch(html, /td-new/);
});

test('serviceVersionHTML without an update renders exactly the plain chip', () => {
  assert.equal(
    r.serviceVersionHTML('web', 'app:2', true, undefined),
    r.serviceVersionHTML('web', 'app:2', true),
  );
});

test('serviceVersionHTML tells the applicable update from the major version', () => {
  const chip = (upd) => r.serviceVersionHTML('db', 'postgres:16.4', true, upd);

  const both = chip({ running: '16.4', latest: '17.2', in_major: '16.6', level: 'minor' });
  assert.match(
    both,
    /data-level="minor"><span aria-hidden="true">⇡<\/span>16\.6<.*data-level="major"><span aria-hidden="true">⇡<\/span>major 17\.2</,
  );
  assert.match(
    both,
    /aria-label="db running 16\.4, minor update 16\.6 available upstream, major version 17\.2 available upstream"/,
  );
  assert.match(both, /title="[^"]*minor update 16\.6 available[^"]*major version 17\.2 available"/);

  const patch = chip({ latest: '16.4.1', in_major: '16.4.1', level: 'patch' });
  assert.match(patch, /data-level="patch"/);
  assert.doesNotMatch(patch, /major/);

  const major = chip({ latest: '17.2', level: 'major' });
  assert.equal(major.split('class="td-upd"').length, 2);
  assert.match(major, /⇡<\/span>major 17\.2/);

  assert.match(chip({ latest: '17.2', level: 'major', rebuilt: true }), /rebuilt<.*major 17\.2/);
  // An older peer sends no level.
  assert.match(chip({ latest: '17.2' }), /class="td-upd"><span aria-hidden="true">⇡<\/span>17\.2</);
});

test('rosterVersionInnerHTML marks the lead chip when its service has an update', () => {
  const health = {
    services: [
      { name: 'immich-server', image: 'ghcr.io/immich-app/immich-server:v1.135.3' },
      { name: 'redis', image: 'redis:6.2' },
    ],
  };
  const html = r.rosterVersionInnerHTML('immich', health, {
    'immich-server': { running: 'v1.135.3', latest: 'v1.137.1' },
  });
  assert.match(html, /td-upd/);
  assert.match(html, />v1\.137\.1</);
  assert.match(html, /\+1/); // the +N pointer stays
});

test('rosterVersionInnerHTML shows the updated service even when it is not the lead', () => {
  // The chip counts stacks, so the cell steps off the lead to show which service moved.
  const health = {
    services: [
      { name: 'immich-server', image: 'ghcr.io/immich-app/immich-server:v1.135.3' },
      { name: 'redis', image: 'redis:6.2' },
    ],
  };
  const html = r.rosterVersionInnerHTML('immich', health, {
    redis: { running: '6.2', rebuilt: true },
  });
  assert.match(html, /td-upd/);
  assert.match(html, />redis</);
  assert.match(html, /rebuilt/);
  assert.doesNotMatch(html, />immich-server</);
  assert.match(html, /\+1/); // the other service is still pointed at
});

const chipsOf = (html) => [...html.matchAll(/data-chip="(\w+)"/g)].map((m) => m[1]);
const counts = (o) => ({ all: 0, need: 0, wait: 0, ok: 0, update: 0, idle: 0, ...o });

test('rosterChipsHTML renders the chips in order with counts and accessible names', () => {
  const html = r.rosterChipsHTML(
    counts({ all: 12, need: 1, wait: 2, ok: 9, update: 4, idle: 1 }),
    'all',
  );
  assert.deepEqual(chipsOf(html), ['all', 'need', 'wait', 'ok', 'update', 'idle']);
  assert.match(html, /aria-label="Needs you, 1 stack"[^>]*>Needs you <span class="sc-count">1</);
  assert.match(html, /aria-label="All, 12 stacks"[^>]*>All <span class="sc-count">12</);
  assert.match(html, /data-testid="roster-update-chip"/);
  assert.equal(html.match(/data-testid="roster-update-chip"/g).length, 1);
});

test('rosterChipsHTML hides zero counts but keeps All and the active chip', () => {
  assert.deepEqual(chipsOf(r.rosterChipsHTML(counts({ all: 2, ok: 2 }), 'all')), ['all', 'ok']);
  assert.deepEqual(chipsOf(r.rosterChipsHTML(counts({}), 'all')), ['all']);
  const html = r.rosterChipsHTML(counts({ all: 2, ok: 2 }), 'wait');
  assert.deepEqual(chipsOf(html), ['all', 'wait', 'ok']);
  assert.match(html, /aria-label="Waiting, 0 stacks"/);
});

test('rosterChipsHTML checks only the active chip and makes it the one tab stop', () => {
  const html = r.rosterChipsHTML(counts({ all: 2, need: 1, ok: 1 }), 'need');
  const chips = html.match(/<button[^>]*>/g);
  assert.equal(chips.length, 3);
  for (const c of chips) {
    const on = c.includes('data-chip="need"');
    assert.match(c, /role="radio"/);
    assert.match(c, new RegExp(`aria-checked="${on}"`));
    assert.match(c, new RegExp(`tabindex="${on ? 0 : -1}"`));
    assert.equal(/class="clog-chip active"/.test(c), on);
  }
});

test('rosterChipsHTML escapes the labels', () => {
  const html = r.rosterChipsHTML({ all: 1 }, 'all', [['all', '<a> "b"']]);
  assert.match(html, /aria-label="&lt;a&gt; &quot;b&quot;, 1 stack"/);
  assert.match(html, />&lt;a&gt; "b" <span/);
});

test('updateCheckMetaHTML renders count and check age, and is empty without updates', () => {
  const now = Date.parse('2026-07-31T12:12:00Z');
  const html = r.updateCheckMetaHTML(2, '2026-07-31T12:00:00Z', now);
  assert.match(html, /hp-head-check/);
  assert.match(html, /⇡ 2 updates/);
  assert.match(html, /checked 12m ago/);
  assert.match(r.updateCheckMetaHTML(1, '2026-07-31T12:00:00Z', now), /⇡ 1 update\b/);
  assert.equal(r.updateCheckMetaHTML(0, '2026-07-31T12:00:00Z', now), '');
});

test('updateCheckMetaHTML says when the last check failed', () => {
  const now = Date.parse('2026-12-02T18:00:00Z');
  const failed = { b: '2026-12-02T12:00:00Z', a: '2026-12-02T06:00:00Z' };
  const html = r.updateCheckMetaHTML(1, '2026-12-02T18:00:00Z', now, failed);
  assert.match(
    html,
    /⇡ 1 update<\/span> · <span data-stale="true">check failed, last result from 12h ago/,
  );
  assert.doesNotMatch(html, /checked /);
  assert.match(html, /title="the registry check failed for a, b/);
  assert.match(r.updateCheckMetaHTML(0, '', now, { a: null }), /check failed, no result yet/);
  assert.equal(r.updateCheckMetaHTML(0, '', now, {}), '');
});

test('a narrated line renders the glyph, the stack and the story instead of the attrs blob', () => {
  const html = r.logLineHTML({
    time: '2026-08-02T15:22:19Z',
    level: 'INFO',
    msg: 'deploy complete',
    attrs: { stack: 'nextcloud', event_id: '412' },
  });
  assert.match(html, /data-testid="log-glyph"[^>]*>✓</);
  assert.match(html, /tone-ok/);
  assert.match(html, /data-testid="stack-prefix"[^>]*>\[nextcloud\]</);
  assert.match(html, />deployed</);
  assert.ok(
    !html.includes('data-testid="level-badge"'),
    'expected no level badge on a narrated line',
  );
  assert.ok(!html.includes('event_id=412'), 'expected the id folded into the pill, not printed');
  assert.match(html, /data-testid="diff-pill"/);
});

test('the run summary renders one toned segment per non-zero outcome', () => {
  const html = r.logLineHTML({
    time: '2026-08-02T15:22:41Z',
    level: 'INFO',
    msg: 'run complete',
    attrs: {
      deployed: '1',
      rolled_back: '1',
      rolled_back_unhealthy: '0',
      queued: '0',
      blocked: '0',
      skipped: '29',
      failed: '0',
    },
  });
  assert.match(html, />1 deployed</);
  assert.match(html, />1 rolled back</);
  assert.match(html, />29 skipped</);
  assert.ok(!html.includes('blocked=0'), 'expected the zero counts gone, got: ' + html);
});

test('an unnarrated message keeps its level badge and attrs, so nothing is swallowed', () => {
  const html = r.logLineHTML({
    time: '2026-08-02T15:22:41Z',
    level: 'WARN',
    msg: 'a message nobody mapped',
    attrs: { some: 'detail' },
  });
  assert.match(html, /data-testid="level-badge">WARN</);
  assert.match(html, />a message nobody mapped</);
  assert.match(html, />some=detail</);
});

test('a synthesised label is not offered as a stack filter', () => {
  // "peer argoneon" is the narrative's wording, not a log stack: clicking it could only filter to nothing.
  const html = r.logLineHTML({
    time: '2026-08-02T15:22:41Z',
    level: 'WARN',
    msg: 'peer unreachable',
    attrs: { peer: 'argoneon', err: 'connection refused' },
  });
  assert.match(html, />peer argoneon</);
  assert.ok(
    !html.includes('data-testid="stack-prefix"'),
    'expected no filter control on a synthesised label',
  );
  assert.match(html, /— connection refused/);
});

test('the inline diff block reuses the diff panel classes and escapes its content', () => {
  const html = r.logDiffBlockHTML('@@ -1 +1 @@\n-old\n+new <script>\n');
  assert.match(html, /class="diff-line diff-hunk"/);
  assert.match(html, /class="diff-line diff-del"/);
  assert.match(html, /class="diff-line diff-add"/);
  assert.ok(!html.includes('<script>'), 'expected diff content escaped, got: ' + html);
  assert.equal((html.match(/class="diff-line/g) || []).length, 3);
});

test('a step line renders its ↳ marker — the only thing tying it to the line above', () => {
  const html = r.logLineHTML({
    time: '2026-08-02T15:22:05Z',
    level: 'INFO',
    msg: 'file changed',
    attrs: { file: 'flake.nix' },
  });
  assert.match(html, /data-testid="log-glyph"[^>]*>↳</);
  assert.match(html, />flake\.nix</);
});

test('outcomeStripHTML renders one dot per record, oldest → newest', () => {
  const now = Date.parse('2026-08-05T12:00:00Z');
  const recent = [
    { status: 'success', at: '2026-08-05T11:00:00Z', commit: 'a1b2c3d4' },
    { status: 'rolled_back', at: '2026-08-05T10:00:00Z', commit: 'e5f6a7b8' },
    { status: 'success', at: '2026-08-05T09:00:00Z' },
  ];
  const html = r.outcomeStripHTML(recent, now);
  assert.match(html, /data-testid="outcome-strip"/);
  assert.match(html, /aria-hidden="true"/);
  const statuses = [...html.matchAll(/data-status="([a-z_]+)"/g)].map((m) => m[1]);
  assert.deepEqual(statuses, ['success', 'rolled_back', 'success']);
  assert.match(html, /title="rolled back · 2h ago · e5f6a7b"/);
});

test('outcomeStripHTML carries a legend title naming the count and the order', () => {
  const recent = [
    { status: 'success', at: '2026-08-05T11:00:00Z' },
    { status: 'failed', at: '2026-08-05T10:00:00Z' },
  ];
  assert.match(
    r.outcomeStripHTML(recent, Date.parse('2026-08-05T12:00:00Z')),
    /class="outcome-strip"[^>]*title="Last 2 deploys, oldest to newest"/,
  );
});

test('outcomeStripHTML is empty with fewer than two records — a lone dot only repeats the badge', () => {
  const now = Date.parse('2026-08-05T12:00:00Z');
  assert.equal(r.outcomeStripHTML([], now), '');
  assert.equal(r.outcomeStripHTML(null, now), '');
  assert.equal(r.outcomeStripHTML([{ status: 'success', at: '2026-08-05T11:00:00Z' }], now), '');
});

test('lastIncidentHTML names the papered-over outcome with its age', () => {
  const now = Date.parse('2026-08-05T12:00:00Z');
  const html = r.lastIncidentHTML({ status: 'rolled_back', at: '2026-08-05T10:00:00Z' }, now);
  assert.match(html, /data-testid="last-incident"/);
  assert.match(html, /↺ rolled back · 2h ago/);
  assert.match(
    r.lastIncidentHTML({ status: 'failed', at: '2026-08-05T10:00:00Z' }, now),
    /✗ failed/,
  );
  assert.match(
    r.lastIncidentHTML({ status: 'heal_exhausted', at: '2026-08-05T10:00:00Z' }, now),
    /✗ self-heal failed/,
  );
  assert.equal(r.lastIncidentHTML(null, now), '');
});

function auditHistory() {
  const recs = [
    {
      timestamp: '2026-08-09T00:16:00Z',
      status: 'heal_exhausted',
      duration_ms: 0,
      error: 'self-heal exhausted',
    },
  ];
  for (let i = 6; i >= 1; i--) {
    recs.push({
      timestamp: `2026-08-0${i}T10:00:00Z`,
      status: 'success',
      duration_ms: 1000,
      commit_sha: 'c0ffee' + i,
      changed_files: 1,
    });
  }
  return recs;
}

test('auditRowsHTML folds a run of routine outcomes into one summary line', () => {
  const html = r.auditRowsHTML(auditHistory(), false, { id: 'a1' });
  const folded = html.slice(0, html.indexOf('audit-fold-toggle'));
  assert.equal([...folded.matchAll(/data-testid="history-entry"/g)].length, 2);
  assert.match(folded, /<button type="button" [^>]*data-testid="audit-fold" data-status="success"/);
  assert.match(
    folded,
    /<span class="hp-count">5<\/span> more successful deploys, folded because nothing went wrong<\/span><\/button>/,
  );
});

test('auditRowsHTML keeps the verbatim list behind the toggle, without row testids', () => {
  const html = r.auditRowsHTML(auditHistory(), false, { id: 'a1' });
  assert.match(html, /class="btn"[^>]*data-testid="audit-fold-toggle"[^>]*aria-expanded="false"/);
  assert.match(html, /aria-controls="ap-raw-a1"/);
  assert.match(html, /data-label="all 7 deploys"/);
  assert.match(html, /data-fold-label="fold routine outcomes"/);
  const raw = html.slice(html.indexOf('id="ap-raw-a1"'));
  // None of it counts as an audit-row, so a testid count never sees a record twice.
  assert.equal([...raw.matchAll(/class="audit-row"/g)].length, 7);
  assert.equal([...raw.matchAll(/data-testid="history-entry"/g)].length, 0);
});

test('auditRowsHTML leaves an unfoldable history untouched and offers no toggle', () => {
  const recs = [
    { timestamp: '2026-08-09T10:00:00Z', status: 'success', duration_ms: 1000 },
    { timestamp: '2026-08-08T10:00:00Z', status: 'failed', duration_ms: 1000 },
    { timestamp: '2026-08-07T10:00:00Z', status: 'success', duration_ms: 1000 },
  ];
  const html = r.auditRowsHTML(recs, false, { id: 'a2' });
  assert.equal([...html.matchAll(/data-testid="history-entry"/g)].length, 3);
  assert.ok(!html.includes('audit-fold-toggle'), `unexpected toggle: ${html}`);
  assert.ok(!html.includes('audit-fold'), `unexpected fold line: ${html}`);
});

test('auditRowsHTML folds self-heals and successes separately', () => {
  const recs = [{ timestamp: '2026-08-09T12:00:00Z', status: 'healed', duration_ms: 0 }];
  for (let i = 0; i < 3; i++)
    recs.push({ timestamp: `2026-08-0${i + 5}T10:00:00Z`, status: 'healed', duration_ms: 0 });
  for (let i = 0; i < 3; i++)
    recs.push({ timestamp: `2026-08-0${i + 1}T10:00:00Z`, status: 'success', duration_ms: 1000 });
  const html = r.auditRowsHTML(recs, false, { id: 'a3' });
  const folds = [...html.matchAll(/data-testid="audit-fold" data-status="([^"]+)"/g)].map(
    (m) => m[1],
  );
  assert.deepEqual(folds, ['healed', 'success']);
  assert.match(html, /more self-heals since /);
  const healLine = /data-testid="audit-fold" data-status="healed".*?<\/button>/s.exec(html)[0];
  assert.ok(!healLine.includes('files'), healLine);
});

test('auditRowsHTML follows the time mode on an incident fold line', () => {
  const recs = [1, 2, 3].map((d) => ({
    timestamp: `2026-08-0${4 - d}T10:00:00Z`,
    status: 'failed',
    error: 'boom',
  }));
  const since = (abs) =>
    /identical failures since ([^<·]+)/.exec(r.auditRowsHTML(recs, abs, { id: 'a4' }))[1];
  assert.notEqual(since(true), since(false));
  assert.match(since(false), /ago$/);
});

test('auditRowsHTML names a folded incident repeat by what failed', () => {
  const boom = { error: 'compose up: exit status 1' };
  const recs = [
    { timestamp: '2026-08-09T10:00:00Z', status: 'rolled_back', duration_ms: 0, ...boom },
    { timestamp: '2026-08-08T10:00:00Z', status: 'rolled_back', duration_ms: 0, ...boom },
    { timestamp: '2026-08-07T10:00:00Z', status: 'rolled_back', duration_ms: 0, ...boom },
    { timestamp: '2026-08-06T10:00:00Z', status: 'rolled_back', duration_ms: 0, ...boom },
  ];
  const html = r.auditRowsHTML(recs, false, { id: 'i1' });
  const folded = html.slice(0, html.indexOf('audit-fold-toggle'));
  assert.equal([...folded.matchAll(/data-testid="history-entry"/g)].length, 1);
  assert.match(folded, /data-testid="audit-fold" data-status="rolled_back"/);
  assert.match(folded, /<span class="hp-count">3<\/span> more identical rollbacks since /);
});

test('auditRowsHTML names each incident kind separately', () => {
  const repeat = (status, error) =>
    [0, 1, 2, 3].map((d) => ({
      timestamp: `2026-08-0${d + 1}T10:00:00Z`,
      status,
      duration_ms: 0,
      error,
    }));
  const noun = (status) => {
    const html = r.auditRowsHTML(repeat(status, 'boom').reverse(), false, { id: 'i2' });
    return /more ([a-z -]+) since/.exec(html)[1];
  };
  assert.equal(noun('failed'), 'identical failures');
  assert.equal(noun('rolled_back'), 'identical rollbacks');
  assert.equal(noun('rolled_back_unhealthy'), 'identical unhealthy rollbacks');
  assert.equal(noun('heal_exhausted'), 'identical self-heal failures');
});

test('repeatNoteHTML marks a collapsed run with its count and span', () => {
  const html = r.repeatNoteHTML({
    status: 'failed',
    repeat_count: 199,
    first_seen: '2026-08-18T02:43:00Z',
    timestamp: '2026-08-18T19:13:00Z',
  });
  assert.match(html, /data-testid="repeat-note"/);
  assert.match(html, /×199/);
  assert.match(html, /199 identical failures/);
});

test('repeatNoteHTML renders nothing for a one-off outcome', () => {
  assert.equal(r.repeatNoteHTML({ status: 'failed', timestamp: '2026-08-18T02:43:00Z' }), '');
  assert.equal(r.repeatNoteHTML(null), '');
});

test('auditRowsHTML marks a collapsed repeat on its row instead of listing it', () => {
  const html = r.auditRowsHTML(
    [
      {
        status: 'failed',
        timestamp: '2026-08-18T19:13:00Z',
        first_seen: '2026-08-18T02:43:00Z',
        repeat_count: 199,
        error: 'no stack directory',
      },
      { status: 'success', timestamp: '2026-08-17T10:00:00Z', commit_sha: 'abc1234' },
    ],
    false,
    {},
  );
  assert.match(html, /data-testid="repeat-note">tried 199×</);
  assert.equal(html.match(/class="audit-row"/g).length, 2);
});

test('auditRowsHTML shows a repeat count on an incident that carries no error text', () => {
  const html = r.auditRowsHTML(
    [{ status: 'heal_exhausted', timestamp: '2026-08-18T19:13:00Z', repeat_count: 4 }],
    false,
    {},
  );
  assert.match(html, /tried 4×/);
});

test('tableRowHTML renders a deploy row: stack, result, change, when', () => {
  const ts = '2020-01-02T03:04:05Z';
  const html = r.tableRowHTML(r.ROW_KIND.deploy, {
    host: '<HOST>',
    stack: 'a<b',
    cause: '',
    ts,
    absolute: false,
    version: '<VER>',
    state: '<STATE>',
    durationMs: 65000,
    commit: 'abc1234def',
    repoBase: '',
  });
  assert.equal(
    html,
    '<span class="cell-who"><span class="cell-stack"><HOST><span class="stack-icon" data-testid="stack-icon"></span><span class="stack-name row-toggle" role="button" tabindex="0" aria-expanded="false">a&lt;b</span></span></span>' +
      '<span class="status-cell"><STATE></span>' +
      '<span class="col-version"><VER></span>' +
      '<span class="cell-when">' +
      `<span class="cell-time" data-testid="time-cell" data-ts="${ts}" title="${globalThis.fullTime(ts)}">${globalThis.formatTime(ts)}</span>` +
      '<span class="cell-duration" data-testid="duration-cell">1m 5s</span>' +
      r.commitLinkHTML('abc1234def', {
        cls: 'cell-sha',
        base: '',
        title: 'abc1234def',
        testid: 'row-sha',
      }) +
      '</span>',
  );
});

test('tableRowHTML puts a deploy row cause on one titled line under the name', () => {
  const html = r.tableRowHTML(r.ROW_KIND.deploy, {
    host: '',
    stack: 'web',
    cause: 'up failed: <port> in use',
    ts: '2020-01-02T03:04:05Z',
    absolute: false,
    version: '',
    state: '',
    durationMs: 0,
    commit: '',
    repoBase: '',
  });
  assert.match(
    html,
    /<span class="stack-name row-toggle" role="button" tabindex="0" aria-expanded="false">web<\/span><\/span><span class="cell-cause" data-testid="cause-line" title="up failed: &lt;port&gt; in use">up failed: &lt;port&gt; in use<\/span><\/span>/,
  );
  assert.match(html, /<span class="cell-duration" data-testid="duration-cell"><\/span>/);
  assert.doesNotMatch(html, /cell-sha/);
});

test('tableRowHTML deploy rows carry no controls and no health pill', () => {
  const html = r.tableRowHTML(r.ROW_KIND.deploy, {
    host: '',
    stack: 'web',
    cause: 'blocked by db',
    ts: '2020-01-02T03:04:05Z',
    absolute: false,
    version: r.changeCellHTML([{ service: 'web', old: 'app:1', new: 'app:2' }]),
    state: r.badgeHTML('failed') + r.repeatNoteHTML({ repeat_count: 3 }),
    durationMs: 1000,
    commit: 'abc1234',
    repoBase: '',
  });
  assert.doesNotMatch(html, /<button|health-pill|jump-btn|more-btn|paused-tag|files-pill/);
});

const PLAIN_ENTRY = { name: 'web' };
const PLAIN_SUMMARY = { word: 'deployed', tone: 'muted', cat: 'ok', tags: [], compare: 'same' };
const PLAIN_WORD =
  '<span class="badge" data-testid="stack-state" data-state="deployed" data-tone="muted">deployed</span>';

test('tableRowHTML renders a roster row as seven cells in order: stack, host, state, health, version, update, last deploy', () => {
  const ts = '2020-01-02T03:04:05Z';
  const html = r.tableRowHTML(r.ROW_KIND.roster, {
    host: '<HOST>',
    stack: 'web',
    entry: PLAIN_ENTRY,
    summary: PLAIN_SUMMARY,
    version: '<VERCELL>',
    update: '<UPDCELL>',
    status: '<STATE>',
    lastAt: ts,
    absolute: true,
    commit: 'abc1234def',
  });
  assert.equal(
    html,
    '<span class="roster-stack"><span class="roster-ident"><span class="stack-icon" data-testid="stack-icon"></span><span class="roster-name row-toggle" title="web" role="button" tabindex="0" aria-expanded="false">web</span></span></span>' +
      '<span class="roster-host"><HOST></span>' +
      `<span class="roster-state" data-testid="roster-state">${PLAIN_WORD}</span>` +
      '<span class="roster-health" data-testid="roster-health"></span>' +
      '<VERCELL><UPDCELL>' +
      '<span class="roster-last"><span class="roster-status"><STATE></span>' +
      `<span class="roster-when" title="${globalThis.formatTime(ts)}">${globalThis.fullTime(ts)}</span>` +
      '<span class="roster-sha" title="abc1234def">abc1234</span>' +
      '</span><span class="roster-note"></span>',
  );
});

test('tableRowHTML puts the host tag of an own or a peer row in the Host cell, and leaves it empty on one host', () => {
  const cellOf = (host) =>
    r
      .tableRowHTML(r.ROW_KIND.roster, {
        host,
        stack: 'web',
        entry: PLAIN_ENTRY,
        summary: PLAIN_SUMMARY,
        version: '',
        update: '',
        status: '',
        lastAt: '',
        absolute: false,
        commit: '',
      })
      .match(/<span class="roster-host">(.*?)<span class="roster-state"/)[1];
  assert.equal(cellOf(''), '</span>');
  for (const [name, slot] of [
    ['nuc', 0],
    ['peer-b', 1],
  ]) {
    assert.equal(cellOf(r.hostTagHTML(name, slot)), r.hostTagHTML(name, slot) + '</span>');
  }
});

test('tableRowHTML leaves a roster row with no past deploy untitled and its cells empty', () => {
  const html = r.tableRowHTML(r.ROW_KIND.roster, {
    host: '',
    stack: 'web',
    entry: PLAIN_ENTRY,
    summary: PLAIN_SUMMARY,
    version: '',
    update: '',
    status: '',
    lastAt: '',
    absolute: false,
    commit: '',
  });
  assert.match(html, /<span class="roster-when"><\/span>/);
  assert.match(html, /<span class="roster-status"><\/span>/);
});

test('tableRowHTML makes the stack name the one keyboard toggle of either row kind', () => {
  for (const kind of [r.ROW_KIND.deploy, r.ROW_KIND.roster]) {
    const html = r.tableRowHTML(kind, {
      host: '',
      stack: 'web',
      ts: '',
      lastAt: '',
      commit: '',
      entry: PLAIN_ENTRY,
      summary: PLAIN_SUMMARY,
      version: '',
      update: '',
    });
    const toggles = [...html.matchAll(/class="[^"]*\brow-toggle\b[^"]*"[^>]*>([^<]*)</g)];
    assert.equal(toggles.length, 1, kind);
    assert.equal(toggles[0][1], 'web', kind);
    assert.match(toggles[0][0], /role="button" tabindex="0" aria-expanded="false"/, kind);
  }
});

test('detailHeadHTML names the stack and lays its actions out app → logs → jump → close', () => {
  const html = r.detailHeadHTML({
    stack: 'web',
    host: '<HOST>',
    links: ['web.example.org'],
    logs: true,
    jump: true,
  });
  assert.match(html, /^<div class="dp-head">/);
  assert.match(html, /<span class="dp-name" title="web">web<\/span><HOST>/);
  const actions = [...html.matchAll(/data-action="([a-z]+)"/g)].map((m) => m[1]);
  assert.deepEqual(actions, ['back', 'app', 'logs', 'jump', 'close']);
  assert.match(html, /href="https:\/\/web\.example\.org"[^>]*>[\s\S]*Open app/);
  assert.match(html, /data-clog-stack="web" data-clog-service=""/);
  assert.match(html, /data-jump-view="stacks" data-jump-stack="web"[\s\S]*Show in Stacks/);
});

test("detailHeadHTML shows only the actions that apply, and routes a peer's logs through its host", () => {
  const bare = r.detailHeadHTML({ stack: 'web', host: '', links: [], logs: false });
  const actions = [...bare.matchAll(/data-action="([a-z]+)"/g)].map((m) => m[1]);
  assert.deepEqual(actions, ['back', 'close']);
  const peer = r.detailHeadHTML({ stack: 'web', host: '', logHost: 'nuc', logs: true });
  assert.match(peer, /data-clog-host="nuc"/);
});

const headActions = (html) => [...html.matchAll(/data-action="([a-z]+)"/g)].map((m) => m[1]);
const ownHead = (extra) => r.detailHeadHTML({ stack: 'web', autosync: 'on', jump: true, ...extra });

test('detailHeadHTML: one app address is a link in a new tab', () => {
  const html = ownHead({ links: ['web.example.org'] });
  assert.match(
    html,
    /<a class="btn"[^>]*data-testid="detail-open-app"[^>]*target="_blank" rel="noopener"[^>]*href="https:\/\/web\.example\.org"><svg[\s\S]*?<span class="btn-lbl">Open app</,
  );
  assert.doesNotMatch(html, /link-pop/);
  assert.deepEqual(headActions(html), ['back', 'app', 'autosync', 'jump', 'close']);
});

test('detailHeadHTML: three app addresses open a list under one Open app button', () => {
  const html = ownHead({ links: ['a.example.org', 'b.example.org', 'c.example.org'] });
  assert.match(
    html,
    /<button[^>]*data-testid="detail-open-app"[\s\S]*?<span class="btn-lbl">Open app</,
  );
  assert.match(
    html,
    /data-testid="app-link-pop"><p>This stack answers under more than one address\.<\/p>/,
  );
  const hrefs = [...html.matchAll(/<a href="([^"]+)" target="_blank" rel="noopener">/g)];
  assert.deepEqual(
    hrefs.map((m) => m[1]),
    ['https://a.example.org', 'https://b.example.org', 'https://c.example.org'],
  );
});

test('detailHeadHTML: without an app address there is no Open app', () => {
  const html = ownHead({ links: [] });
  assert.doesNotMatch(html, /detail-open-app/);
  assert.deepEqual(headActions(html), ['back', 'autosync', 'jump', 'close']);
});

test('detailHeadHTML: Back and Close carry their word', () => {
  const html = ownHead({});
  assert.match(html, /data-testid="detail-back"[^>]*><svg[\s\S]*?<span class="btn-lbl">Back</);
  assert.match(html, /data-testid="detail-close"[^>]*><svg[\s\S]*?<span class="btn-lbl">Close</);
  assert.ok(html.indexOf('detail-back') < html.indexOf('dp-title'));
});

test('detailHeadHTML: Pause while autosync is on, Resume while off, both words reserve the width', () => {
  const on = ownHead({});
  assert.match(
    on,
    /aria-label="Pause" data-action="autosync" data-testid="detail-pause" data-enabled="true"/,
  );
  assert.match(on, /data-swap><span>Pause<\/span><span aria-hidden="true">Resume<\/span>/);
  const off = ownHead({ autosync: 'off' });
  assert.match(off, /aria-label="Resume"[^>]*data-testid="detail-pause" data-enabled="false"/);
  assert.match(off, /data-swap><span>Resume<\/span><span aria-hidden="true">Pause<\/span>/);
  assert.doesNotMatch(ownHead({ autosync: '' }), /detail-pause/);
});

test("detailHeadHTML: a peer's stack has the notice and no Pause", () => {
  const html = r.detailHeadHTML({
    stack: 'web',
    peer: { self: 'host-a', name: 'host-b', url: 'https://b.example.org' },
  });
  assert.doesNotMatch(html, /detail-pause/);
  assert.match(
    html,
    /<div class="notice"[^>]*data-testid="peer-notice"[\s\S]*Seen through host-a\. Reading works from here; to retry or pause, open that host\./,
  );
  assert.match(
    html,
    /<a class="btn"[^>]*target="_blank" rel="noopener"[^>]*href="https:\/\/b\.example\.org">[\s\S]*?Open host-b</,
  );
  const unlinked = r.detailHeadHTML({
    stack: 'web',
    peer: { self: 'host-a', name: 'host-b', url: 'javascript:alert(1)' },
  });
  assert.match(unlinked, /peer-notice/);
  assert.doesNotMatch(unlinked, /javascript:|Open host-b/);
});

test('detailHeadHTML escapes a repo-controlled stack name', () => {
  const html = r.detailHeadHTML({
    stack: XSS,
    logs: true,
    autosync: 'on',
    links: [XSS, XSS],
    peer: { self: XSS, name: XSS, url: 'https://b.example.org' },
  });
  assert.doesNotMatch(html, /<img/);
  assert.match(html, /class="dp-name"/);
});

test('verdictHTML renders one toned line per verdict, with its action', () => {
  const html = r.verdictHTML(
    [
      {
        kind: 'held',
        tone: 'rollback',
        head: 'Commit abc1234',
        text: 'failed and was rolled back.',
        sub: 'A new push releases it.',
        action: { kind: 'retry' },
      },
      {
        kind: 'unhealthy',
        tone: 'danger',
        head: 'db is unhealthy.',
        text: 'Its container reports exited.',
        sub: '',
        action: { kind: 'logs', service: 'db' },
      },
    ],
    'web',
    { canRetry: true, logHost: 'nuc' },
  );
  assert.match(html, /^<div class="dp-verdict" data-testid="detail-verdict">/);
  assert.match(
    html,
    /data-tone="rollback" data-kind="held"[\s\S]*<b>Commit abc1234<\/b> failed and was rolled back\./,
  );
  assert.match(html, /<div class="dp-v-sub">A new push releases it\.<\/div>/);
  assert.match(
    html,
    /data-testid="retry-btn" data-retry-stack="web"><span class="btn-lbl">Retry once…<\/span><\/button>/,
  );
  assert.match(
    html,
    /<div class="dp-v-msg" data-testid="retry-msg"><\/div><\/div><button[^>]*retry-btn/,
    'the retry line carries an empty refusal line; the announcer voices it, it is no live region of its own',
  );
  assert.match(html, /data-tone="danger" data-kind="unhealthy"/);
  assert.match(
    html,
    /data-action="logs"[^>]*data-clog-stack="web" data-clog-service="db" data-clog-host="nuc"/,
  );
});

test('verdictHTML drops the retry action on a read-only (peer) panel', () => {
  const html = r.verdictHTML(
    [{ kind: 'held', tone: 'danger', head: 'h', text: 't', sub: '', action: { kind: 'retry' } }],
    'web',
    { canRetry: false },
  );
  assert.doesNotMatch(html, /retry-btn/);
  assert.doesNotMatch(html, /retry-msg/);
});

test('verdictHTML escapes head, text and sub', () => {
  const html = r.verdictHTML(
    [{ kind: 'x', tone: 'muted', head: XSS, text: XSS, sub: XSS, action: null }],
    'web',
    {},
  );
  assert.doesNotMatch(html, /<img/);
});

test("factsHTML lays out labelled facts, a fact's html passed through", () => {
  const html = r.factsHTML([
    { label: 'Running', html: '<i>v1</i>' },
    { label: 'Hooks', html: 'none' },
  ]);
  assert.equal(
    html,
    '<div class="dp-facts" data-testid="detail-facts">' +
      '<div class="dp-fact"><div class="eyebrow">Running</div><div class="dp-fv"><i>v1</i></div></div>' +
      '<div class="dp-fact"><div class="eyebrow">Hooks</div><div class="dp-fv">none</div></div>' +
      '</div>',
  );
});

test('tabsHTML marks the active tab and reds a count that holds a problem', () => {
  const html = r.tabsHTML(
    [
      { id: 'containers', label: 'Containers', count: 2, bad: true },
      { id: 'history', label: 'History', count: null, bad: false },
    ],
    'history',
    'sd',
  );
  assert.match(html, /^<div class="dp-tabs" role="tablist">/);
  assert.match(
    html,
    /data-tab="containers" aria-selected="false" tabindex="-1">Containers<span class="dp-n bad">2<\/span>/,
  );
  assert.match(html, /data-tab="history" aria-selected="true" tabindex="0">History<\/button>/);
});

test('tabsHTML shows a red mark on a countless tab that holds a problem', () => {
  const html = r.tabsHTML([{ id: 'history', label: 'History', count: null, bad: true }], 'x', 'sd');
  assert.match(html, /History<span class="dp-n bad">!<\/span>/);
});

test('tabsHTML ties each tab to the pane it controls', () => {
  const html = r.tabsHTML([{ id: 'history', label: 'History', count: null }], 'history', 'sd');
  assert.match(html, /id="sd-tab-history" aria-controls="sd-pane"/);
});

test('tabsHTML keeps the first tab reachable when no strip tab is selected', () => {
  const html = r.tabsHTML(
    [
      { id: 'history', label: 'History', count: null },
      { id: 'triggers', label: 'Triggers', count: 0 },
    ],
    'hooks',
    'sd',
  );
  assert.match(html, /data-tab="history" aria-selected="false" tabindex="0"/);
  assert.match(html, /data-tab="triggers" aria-selected="false" tabindex="-1"/);
});

test('tabPaneHTML is labelled by the selected tab', () => {
  const tabs = [{ id: 'history', label: 'History', count: null }];
  assert.equal(
    r.tabPaneHTML(tabs, 'history', 'sd'),
    '<div class="dp-pane" role="tabpanel" id="sd-pane" tabindex="0" aria-labelledby="sd-tab-history"></div>',
  );
});

test('tabPaneHTML is a plain pane without a tab strip', () => {
  assert.equal(r.tabPaneHTML([], null, 'dd'), '<div class="dp-pane"></div>');
});

const factOf = (entry, health) => {
  const c = { entry, health, autosyncOn: true, nowMs: 0 };
  return h.gitRunningFact(c, stackState(c, { clock: () => '12:00', ago: () => '' }));
};

test('stackFactsHTML gives a stack Git and running, its health and its last deploy', () => {
  const now = Date.parse('2026-08-05T12:00:00Z');
  const entry = {
    name: 'web',
    last_status: 'success',
    last_at: '2026-08-05T11:00:00Z',
    last_commit: 'abc1234def',
    recent: [
      { status: 'success', at: '2026-08-05T11:00:00Z' },
      { status: 'rolled_back', at: '2026-08-05T10:00:00Z' },
    ],
    last_incident: { status: 'rolled_back', at: '2026-08-05T10:00:00Z' },
  };
  const health = {
    services: [
      { name: 'web', state: 'running', health: 'healthy', image: 'nginx:1.27' },
      { name: 'db', state: 'running', health: 'unhealthy', image: 'postgres:16' },
    ],
  };
  const fact = factOf(entry, health);
  const html = r.stackFactsHTML(entry, health, fact, { repoBase: '', nowMs: now });
  const labels = [...html.matchAll(/<(?:div|span) class="eyebrow">([^<]*)</g)].map((m) => m[1]);
  assert.deepEqual(labels, ['Git and running', 'Health', 'Last deploy']);
  assert.ok(html.includes(r.gitRunningFactHTML(fact, { diff: true })));
  assert.doesNotMatch(html, /git-running-diff/);
  assert.match(html, /data-status="success"[\s\S]*1h ago · /);
  assert.match(html, /data-testid="outcome-strip"/);
  assert.match(html, /data-testid="last-incident"/);
  assert.match(html, /1 of 2 healthy/);
});

test('stackFactsHTML says what is missing instead of leaving a fact blank', () => {
  const entry = { name: 'web' };
  const html = r.stackFactsHTML(entry, null, factOf(entry, null), { repoBase: '', nowMs: 0 });
  assert.match(html, /Health<\/div><div class="dp-fv">not known</);
  assert.match(html, /Last deploy<\/div><div class="dp-fv">never</);
});

test('stackFactsHTML says a stopped stack has no containers, not that its health is unknown', () => {
  const entry = { name: 'web' };
  const health = { status: 'stopped', services: [] };
  const html = r.stackFactsHTML(entry, health, factOf(entry, health), { repoBase: '', nowMs: 0 });
  assert.match(html, /Health<\/div><div class="dp-fv">no containers</);
});

test('stackFactsHTML counts a resting on-demand service as healthy', () => {
  const entry = { name: 'web' };
  const health = {
    services: [
      { name: 'a', state: 'running', health: 'healthy' },
      { name: 'b', state: 'exited', on_demand: true },
    ],
  };
  const html = r.stackFactsHTML(entry, health, factOf(entry, health), { repoBase: '', nowMs: 0 });
  assert.match(html, /2 of 2 healthy</);
});

describe('stackVerdictHTML', () => {
  const fmt = { clock: () => '12:00', ago: () => '2 h ago' };
  const base = { name: 'web', last_status: 'success' };
  const up = { status: 'healthy', services: [{ name: 'app', status: 'healthy' }] };
  const down = { status: 'unhealthy', services: [{ name: 'app', status: 'unhealthy' }] };
  const render = (entry, c, extra) => {
    const input = { entry, health: up, autosyncOn: true, nowMs: 0, ...c };
    const state = stackState(input, fmt);
    const story = stackStory(input, state, fmt);
    return r.stackVerdictHTML({
      stack: entry.name,
      state,
      story,
      pending: input.pending,
      peer: false,
      lost: null,
      ...extra,
    });
  };
  const headings = (html) => [...html.matchAll(/<div class="eyebrow">([^<]*)</g)].map((m) => m[1]);
  const buttons = (html) => [...html.matchAll(/<span class="btn-lbl">([^<]*)</g)].map((m) => m[1]);
  const held = { status: 'rolled_back', commit: 'a'.repeat(40) };

  test('a healthy stack is one sentence without headings or button', () => {
    const html = render(base);
    assert.match(
      html,
      /class="dp-verdict" data-testid="stack-verdict" data-state="healthy" data-tone="ok"/,
    );
    assert.match(html, /<div class="dp-v" data-tone="ok">/);
    assert.match(html, /data-testid="stack-state">healthy</);
    assert.match(html, /Healthy\. It runs what Git asks for\./);
    assert.deepEqual(headings(html), []);
    assert.deepEqual(buttons(html), []);
  });

  test('an unhealthy stack has the three headings and Open the logs', () => {
    const html = render(base, { health: down });
    assert.deepEqual(headings(html), ['What happened', 'What it costs', 'What to do']);
    assert.deepEqual(buttons(html), ['Open the logs']);
    assert.match(html, /data-action="verdict-logs" data-clog-stack="web" data-clog-service=""/);
    assert.match(html, /data-testid="verdict-logs"/);
  });

  test('a held stack offers Retry once… with its message line', () => {
    const html = render({ ...base, last_status: 'rolled_back', held });
    assert.deepEqual(buttons(html), ['Retry once…']);
    assert.match(
      html,
      /data-action="verdict-retry" data-testid="retry-btn" data-retry-stack="web"/,
    );
    assert.match(html, /data-testid="retry-msg"/);
  });

  test('a paused stack offers Resume, with an ellipsis when a change waits', () => {
    const idle = render(base, { autosyncOn: false });
    assert.deepEqual(buttons(idle), ['Resume']);
    assert.match(
      idle,
      /data-action="verdict-resume" data-stack="web" data-testid="verdict-resume"/,
    );
    const waiting = render(base, { autosyncOn: false, pending: { since: '1970-01-01T00:00:00Z' } });
    assert.deepEqual(buttons(waiting), ['Resume…']);
    assert.doesNotMatch(idle, /retry-msg/);
  });

  test('a cost without a todo leaves that heading out', () => {
    const html = render({ ...base, last_status: 'failed' });
    assert.deepEqual(headings(html), ['What happened', 'What it costs', 'What to do']);
    const partial = r.stackVerdictHTML({
      stack: 'web',
      state: { word: 'update failed', tone: 'bad' },
      story: { sentence: 'S', cost: 'C', todo: '', action: '' },
      peer: false,
      lost: null,
    });
    assert.deepEqual(headings(partial), ['What happened', 'What it costs']);
  });

  test('a difference offers the button that opens it', () => {
    const entry = { ...base, deviation: { items: [{ service: 'app', kind: 'image' }] } };
    assert.deepEqual(buttons(render(entry)), ['See the difference']);
  });

  test('a peer stack shows no button', () => {
    for (const html of [
      render(base, { health: down }, { peer: true }),
      render({ ...base, last_status: 'rolled_back', held }, {}, { peer: true }),
    ]) {
      assert.deepEqual(headings(html).slice(0, 1), ['What happened']);
      assert.deepEqual(buttons(html), []);
      assert.doesNotMatch(html, /retry-msg/);
    }
  });

  test('a lost host says so above the verdict, with the time when it is known', () => {
    const seen = new Date(2026, 7, 5, 9, 7).getTime();
    const html = render(
      base,
      { hostLost: true },
      { peer: true, lost: { host: 'host-b', seenMs: seen } },
    );
    assert.match(
      html,
      /data-testid="stack-lost"[\s\S]*host-b is not reachable\. This is what it reported last, at 09:07\. It may have changed since\.[\s\S]*data-testid="stack-verdict"/,
    );
    const never = render(
      base,
      { hostLost: true },
      { peer: true, lost: { host: 'host-b', seenMs: NaN } },
    );
    assert.match(
      never,
      /host-b is not reachable\. This is what it reported last\. It may have changed since\./,
    );
  });

  test('text from the repo and a peer is escaped', () => {
    const html = r.stackVerdictHTML({
      stack: '"><i>',
      state: { word: '<w>', tone: 'bad' },
      story: { sentence: '<s>', cost: '<c>', todo: '<t>', action: 'logs' },
      peer: false,
      lost: { host: '<h>', seenMs: NaN },
    });
    assert.doesNotMatch(html, /<i>|<w>|<s>|<c>|<t>|<h>/);
  });

  test('every state word renders without an empty heading', () => {
    const held = (extra) => ({ ...base, held: { status: 'failed', ...extra } });
    const cases = [
      [base, { hostLost: true }],
      [{ ...base, disabled: true }],
      [base, { deploying: true }],
      [base, { upcoming: true }],
      [{ ...base, held: { status: 'rolled_back' } }],
      [held()],
      [held({ retry_at: '2026-08-10T12:10:00Z', attempts: 1 })],
      [base, { health: down }],
      [{ name: 'web' }, { health: undefined }],
      [base, { health: { status: 'stopped', services: [] } }],
      [base, { autosyncOn: false }],
      [base, { health: { status: 'starting', services: [] } }],
      [base],
      [base, { health: undefined }],
    ];
    const words = new Set();
    for (const [entry, c] of cases) {
      const html = render(entry, c);
      words.add(/data-state="([^"]*)"/.exec(html)[1]);
      assert.doesNotMatch(html, /class="eyebrow">[^<]*<\/div><div class="dp-v-text"><\/div>/);
      assert.match(html, /<div class="dp-v-text">[^<]+<\/div>/);
    }
    assert.deepEqual([...words].sort(), [...h.STATE_WORDS].sort());
  });
});

const DEPLOY_NOW = Date.parse('2026-11-17T12:00:00Z');
const FAILED_EVT = {
  id: 7,
  stack: 'web',
  status: 'failed',
  timestamp: '2026-11-17T11:55:00Z',
  duration_ms: 4000,
  error: 'docker compose up: exit status 1: port is already allocated',
  has_diffs: true,
  changed_files: ['web/docker-compose.yml', 'web/.env'],
  image_changes: [{ service: 'app', old: 'nginx:1.25', new: 'nginx:1.26' }],
  file_changes: [{ file: 'web/.env', kind: 'env', services: ['app', 'worker'] }],
};

test('detailHeadHTML carries a badge and meta, and jumps to Stacks', () => {
  const html = r.detailHeadHTML({
    stack: 'web',
    badge: '<BADGE>',
    meta: '5m ago · 4s',
    logs: true,
    jump: true,
  });
  assert.match(html, /web<\/span><BADGE><span class="dp-meta">5m ago · 4s<\/span>/);
  assert.match(html, /data-jump-view="stacks" data-jump-stack="web"[\s\S]*Show in Stacks/);
  const actions = [...html.matchAll(/data-action="([a-z]+)"/g)].map((m) => m[1]);
  assert.deepEqual(actions, ['back', 'logs', 'jump', 'close']);
});

test('deployPanelHTML: head, then the verdict before facts, tabs and the pane', () => {
  const html = r.deployPanelHTML(FAILED_EVT, { nowMs: DEPLOY_NOW, jump: true, tab: 'changes' });
  const order = [
    'class="dp-head"',
    'data-testid="detail-verdict"',
    'data-testid="detail-facts"',
    'class="dp-tabs"',
    'class="dp-pane"',
  ].map((s) => html.indexOf(s));
  order.forEach((i) => assert.ok(i >= 0, html));
  assert.deepEqual(
    [...order].sort((a, b) => a - b),
    order,
  );
  assert.match(html, /class="badge" data-status="failed"/);
  assert.match(html, /<span class="dp-meta">5m ago · 4s<\/span>/);
  assert.match(html, /Failed at docker compose up\./);
  assert.match(html, /data-jump-view="stacks"/);
  assert.match(html, /data-tab="changes" aria-selected="true"/);
  assert.match(html, /data-tab="output" aria-selected="false"/);
});

test('deployPanelHTML: the retry button shows only while the hold exists', () => {
  const opts = { nowMs: DEPLOY_NOW, tab: 'changes' };
  const active = r.deployPanelHTML(FAILED_EVT, { ...opts, hold: 'active' });
  assert.match(active, /class="btn"[^>]*data-testid="retry-btn"/);
  const released = r.deployPanelHTML(FAILED_EVT, { ...opts, hold: 'released' });
  assert.doesNotMatch(released, /retry-btn/);
  const peer = r.deployPanelHTML(FAILED_EVT, { ...opts, hold: 'active', logHost: 'nuc' });
  assert.doesNotMatch(peer, /retry-btn/);
});

test('deployPanelHTML: a success has no verdict', () => {
  const html = r.deployPanelHTML(
    { ...FAILED_EVT, status: 'success', error: '' },
    { nowMs: DEPLOY_NOW },
  );
  assert.doesNotMatch(html, /detail-verdict/);
  assert.doesNotMatch(html, /data-tab="output"/);
});

test('deployPanelHTML: a retry after a rollback links the rollback from its verdict', () => {
  const html = r.deployPanelHTML(
    { ...FAILED_EVT, status: 'success', error: '', follows_rollback: true, rollback_event_id: 42 },
    { nowMs: DEPLOY_NOW },
  );
  assert.match(html, /data-testid="detail-verdict"[\s\S]*Retry after a rollback\./);
  assert.match(
    html,
    /<button type="button" class="btn" data-variant="secondary" data-action="rollback" data-testid="rollback-link" data-rollback-id="42">[\s\S]*Open rollback/,
  );
});

test('deployFactsHTML: Commit waits for the diff, Change lists every chip', () => {
  const facts = r.deployFactsHTML(FAILED_EVT, { commits: null });
  const cells = [...facts.matchAll(/class="eyebrow">([^<]*)</g)].map((m) => m[1]);
  assert.deepEqual(cells, ['Commit', 'Change', 'Duration', 'Files']);
  assert.match(facts, /class="eyebrow">Commit<\/div><div class="dp-fv">—</);
  assert.match(facts, /app<\/span>[\s\S]*1\.25[\s\S]*1\.26/);
  assert.equal(facts.match(/class="tag-delta/g).length, 2);
  assert.doesNotMatch(facts, /dp-more"/);
  assert.match(facts, /class="eyebrow">Duration<\/div><div class="dp-fv">4s</);
  assert.match(facts, /class="eyebrow">Files<\/div><div class="dp-fv">2 files</);
});

test('deployFactsHTML: the landed commit shows its SHA and subject', () => {
  const facts = r.deployFactsHTML(FAILED_EVT, {
    commits: [{ sha: 'abcdef1234567', subject: 'bump <nginx>' }],
    repoBase: 'https://forge/r',
  });
  assert.match(facts, /href="https:\/\/forge\/r\/commit\/abcdef1234567"[^>]*>abcdef1</);
  assert.match(
    facts,
    /<div class="dp-fact dp-fact-wide"><div class="eyebrow">Message<\/div><div class="dp-fv"><span class="dp-subject">bump &lt;nginx&gt;<\/span>/,
  );
});

test('deployFactsHTML: no subject, no message line', () => {
  const facts = r.deployFactsHTML(FAILED_EVT, { commits: [{ sha: 'abcdef1234567' }] });
  assert.doesNotMatch(facts, /dp-fact-wide/);
});

test('detailHeadHTML: every action carries an aria-label', () => {
  const html = r.detailHeadHTML({
    stack: 'web',
    logs: true,
    jump: true,
    links: ['a.example', 'b.example'],
  });
  const buttons = html.match(/<(button|a) [^>]*class="btn[^>]*>/g);
  assert.ok(buttons.length >= 4);
  buttons.forEach((b) => assert.match(b, /aria-label="[^"]+"/));
});

test('deployFactsHTML: nothing changed reads none, a peer count reads as files', () => {
  const none = r.deployFactsHTML({ status: 'success', duration_ms: 0 }, {});
  assert.match(none, /Change<\/div><div class="dp-fv">none</);
  assert.match(none, /Files<\/div><div class="dp-fv">none</);
  const peer = r.deployFactsHTML(
    { status: 'success', changed_files: 1, commit_sha: 'abc1234def' },
    {},
  );
  assert.match(peer, /Files<\/div><div class="dp-fv">1 file</);
  assert.match(peer, /Commit<\/div><div class="dp-fv"><span class="dp-sha"[^>]*>abc1234</);
});

test('deployPaneHTML: changes with a diff, one file open and several closed, with a stat', () => {
  const one = r.deployPaneHTML('changes', FAILED_EVT, {
    diffs: { 'web/.env': '--- a\n+++ b\n@@ -1 +1 @@\n-A=1\n+A=2\n+B=3' },
  });
  assert.match(one, /data-testid="diff-panel"/);
  assert.match(one, /diff-file-header expanded/);
  assert.match(
    one,
    /<span class="df-stat"><span class="df-add">\+2<\/span><span class="df-del">−1<\/span><\/span>/,
  );
  assert.match(one, /data-testid="file-services"/);
  const two = r.deployPaneHTML('changes', FAILED_EVT, { diffs: { 'a.yml': '+x', 'b.yml': '-y' } });
  assert.doesNotMatch(two, /expanded/);
});

test('deployPaneHTML: changes without a diff list the files; loading says so', () => {
  const files = r.deployPaneHTML('changes', FAILED_EVT, { diffs: null });
  assert.match(files, /data-testid="files-panel"/);
  assert.match(files, /web\/docker-compose\.yml/);
  assert.match(r.deployPaneHTML('changes', FAILED_EVT, { loading: true }), /diff-loading/);
});

test('deployPaneHTML: drift lists the drifted containers', () => {
  const html = r.deployPaneHTML('drift', { heal_drift: [{ name: 'web', status: 'exited' }] }, {});
  assert.match(html, /class="hd-name">web</);
  assert.match(html, /class="hd-status hd-exited">exited</);
});

test('deployOutputHTML clamps beyond six lines with a Show all toggle', () => {
  const short = r.deployOutputHTML('one\ntwo', false);
  assert.match(
    short,
    /<pre class="dp-output" id="deploy-detail-output" data-testid="deploy-output">one\ntwo<\/pre>/,
  );
  assert.doesNotMatch(short, /output-more/);
  const long = 'l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8';
  const clamped = r.deployOutputHTML(long, false);
  assert.match(clamped, /class="dp-output clamped"/);
  assert.match(clamped, /data-action="output-more"[^>]*>Show all 8 lines</);
  assert.match(clamped, /<pre class="dp-output clamped" id="deploy-detail-output"/);
  assert.match(
    clamped,
    /data-action="output-more" aria-expanded="false" aria-controls="deploy-detail-output"/,
  );
  const open = r.deployOutputHTML(long, true);
  assert.doesNotMatch(open, /clamped/);
  assert.match(open, /aria-expanded="true"[^>]*>Show less</);
  assert.doesNotMatch(r.deployOutputHTML('<img src=x>', false), /<img/);
});

test('deployPaneHTML: commits list each commit with its linked SHA', () => {
  const html = r.deployPaneHTML('commits', FAILED_EVT, {
    commits: [
      { sha: 'aaaaaaa111', subject: 'two', author: 'ann' },
      { sha: 'bbbbbbb222', subject: 'one', author: 'bob' },
    ],
    repoBase: 'https://forge/r',
  });
  assert.match(html, /<ul class="diff-commit-list expanded" data-testid="diff-commit-list">/);
  assert.equal([...html.matchAll(/<li>/g)].length, 2);
  assert.match(html, /commit\/aaaaaaa111/);
});

test('deployPanelHTML escapes a repo-controlled stack name and error', () => {
  const html = r.deployPanelHTML({ ...FAILED_EVT, stack: XSS, error: XSS }, { nowMs: DEPLOY_NOW });
  assert.doesNotMatch(html, /<img/);
});

test('emptyHTML renders the kind, the sentence and the optional sub-line', () => {
  assert.equal(
    r.emptyHTML('none', 'No deploys yet.', 'Deploys land here as you push.'),
    '<div class="empty" data-kind="none"><p class="empty-main">No deploys yet.</p>' +
      '<p class="empty-sub">Deploys land here as you push.</p></div>',
  );
  assert.equal(
    r.emptyHTML('none', 'Nothing deploying.'),
    '<div class="empty" data-kind="none"><p class="empty-main">Nothing deploying.</p></div>',
  );
});

test('emptyHTML loading shows a spinner and filtered offers the way out', () => {
  assert.match(
    r.emptyHTML('loading', 'Loading history…'),
    /data-kind="loading"><span class="sk-spin"><\/span>/,
  );
  const f = r.emptyHTML('filtered', 'Nothing matches failed.', '', 'Clear filters');
  assert.match(f, /data-kind="filtered"/);
  assert.match(
    f,
    /<button type="button" class="empty-action" data-empty-action>Clear filters<\/button>/,
  );
  assert.doesNotMatch(f, /empty-sub/);
});

test('emptyHTML escapes the text and sets only the quoted part in mono', () => {
  const html = r.emptyHTML('filtered', 'Nothing matches “<b>&”.', '<i>');
  assert.match(html, /Nothing matches “<span class="empty-q">&lt;b&gt;&amp;<\/span>”\./);
  assert.match(html, /class="empty-sub">&lt;i&gt;</);
  assert.doesNotMatch(html, /<b>|<i>/);
});

test('emptyHTML rejects an unknown kind', () => {
  assert.throws(() => r.emptyHTML('seven', 'x'), /unknown empty kind "seven"/);
});

test('statusText and auditStatusLabel are one label per status', () => {
  for (const s of Object.values(STATUS)) {
    assert.equal(statusText(s), auditStatusLabel(s), s);
  }
  assert.equal(statusText(STATUS.HEAL_EXHAUSTED), 'self-heal failed');
});

test('badgeHTML labels are lower case without an underscore', () => {
  for (const s of Object.values(STATUS)) {
    const label = r
      .badgeHTML(s)
      .replace(/<[^>]*>/g, ' ')
      .replace(/\s+/g, ' ')
      .trim();
    assert.ok(label.length > 0, s);
    assert.equal(label, label.toLowerCase(), s);
    assert.doesNotMatch(label, /_/, s);
  }
});

test('every empty state is a sentence, loading ends in …, no ASCII ellipsis or glossary-banned word', () => {
  const states = Object.values(EMPTY_STATES);
  assert.ok(states.length >= 8, 'the table is non-trivial');
  const banned = /deployment|pending|reverted/i;
  for (const e of states) {
    for (const line of [e.text, e.sub || '']) {
      assert.doesNotMatch(line, /\.\.\./, line);
      assert.doesNotMatch(line, banned, line);
    }
    if (e.kind === 'loading') assert.ok(e.text.endsWith('…'), e.text);
    else if (
      ![
        EMPTY_STATES.stacksNone,
        EMPTY_STATES.nowEmpty,
        EMPTY_STATES.deploysNoMatch,
        EMPTY_STATES.pushesNone,
      ].includes(e)
    )
      assert.ok(e.text.endsWith('.'), e.text); // a heading, not a sentence
    // The pushes sub line ends in the question it answers.
    if (e.sub) assert.ok(e.sub.endsWith(e === EMPTY_STATES.pushesNone ? '?' : '.'), e.sub);
  }
});

test('filterEmptyText quotes the typed query', () => {
  assert.equal(filterEmptyText('zzz'), 'Nothing matches “zzz”.');
  assert.equal(filterEmptyText(''), 'Nothing matches.');
});

test('the deploy filter without match offers Show all', () => {
  const html = r.emptyStateHTML('deploysNoMatch');
  assert.match(html, /data-kind="filtered"/);
  assert.match(html, /<p class="empty-main">Nothing in this filter<\/p>/);
  assert.match(html, /data-empty-action>Show all<\/button>/);
});

test('the static empty slots in index.html carry exactly the emptyHTML markup', () => {
  const html = require('node:fs').readFileSync(
    require('node:path').join(__dirname, 'index.html'),
    'utf8',
  );
  for (const [id, name] of [
    ['roster-empty', 'stacksLoading'],
    ['log-empty', 'logLoading'],
  ]) {
    const m = html.match(new RegExp(`id="${id}"[^>]*>(.*)</div>\\n`));
    assert.ok(m, id);
    assert.equal(m[1], r.emptyStateHTML(name), id);
  }
});

// Button (K9, S9): one component, variants and tone as data attributes.
test('btnHTML renders a secondary button with its label by default', () => {
  assert.equal(
    r.btnHTML('Open <app>'),
    '<button type="button" class="btn" data-variant="secondary"><span class="btn-lbl">Open &lt;app&gt;</span></button>',
  );
});

test('btnHTML carries variant, tone, size, icon, attributes and a trailing extra', () => {
  assert.equal(
    r.btnHTML('Retry', {
      variant: 'primary',
      tone: 'warn',
      size: 'sm',
      icon: '<svg></svg>',
      attrs: ' data-x="1"',
      extra: '<i>2</i>',
    }),
    '<button type="button" class="btn" data-variant="primary" data-tone="warn" data-size="sm" data-x="1"><svg></svg><span class="btn-lbl">Retry</span><i>2</i></button>',
  );
});

test('btnHTML with iconOnly names the button through aria-label and drops the label span', () => {
  const html = r.btnHTML('Wrap "long" lines', {
    variant: 'ghost',
    icon: '<svg></svg>',
    iconOnly: true,
  });
  assert.equal(
    html,
    '<button type="button" class="btn" data-variant="ghost" aria-label="Wrap &quot;long&quot; lines"><svg></svg></button>',
  );
});

test('btnHTML with href renders a link that looks like the button', () => {
  assert.equal(
    r.btnHTML('Open app', { href: 'https://a.example/?x="1"' }),
    '<a class="btn" data-variant="secondary" href="https://a.example/?x=&quot;1&quot;"><span class="btn-lbl">Open app</span></a>',
  );
});

// Every button the renderers emit is a .btn (or a known other component); a parallel class goes red here.
test('every button a renderer emits is a .btn', () => {
  const phases = [
    { status: 'healthy', since: '2026-08-09T12:00:00Z' },
    { status: 'starting', since: '2026-08-09T11:59:00Z' },
    { status: 'healthy', since: '2026-08-09T10:00:00Z' },
  ];
  const html = [
    r.detailHeadHTML({
      stack: 'web',
      links: ['a.example', 'b.example'],
      logs: true,
      jump: true,
    }),
    r.detailHeadHTML({ stack: 'web', links: ['a.example'] }),
    r.verdictHTML(
      [
        { kind: 'held', tone: 'warn', head: 'h', text: 't', action: { kind: 'retry' } },
        {
          kind: 'unhealthy',
          tone: 'danger',
          head: 'h',
          text: 't',
          action: { kind: 'logs', service: 'db' },
        },
        { kind: 'retry', tone: 'muted', head: 'h', text: 't', action: { kind: 'rollback', id: 4 } },
      ],
      'web',
      { canRetry: true },
    ),
    r.healthHistoryHTML(phases, '', Date.parse('2026-08-09T12:05:00Z')),
    r.auditRowsHTML(auditHistory(), false, { id: 'a1' }),
  ].join('');
  const tags = html.match(/<button[^>]*>|<a [^>]*data-action=[^>]*>/g);
  assert.ok(tags.length >= 10, `only ${tags.length} buttons rendered`);
  // A history entry and its fold line are rows, not buttons of the .btn kind.
  const bare = tags.filter((t) => !/class="(btn[" ]|audit-row"|hp-phase hp-fold ar-fold")/.test(t));
  assert.deepEqual(bare, []);
});

test('the retry action is a warn-toned secondary button', () => {
  const html = r.verdictHTML(
    [{ kind: 'held', tone: 'warn', head: 'h', text: 't', action: { kind: 'retry' } }],
    'web',
    { canRetry: true },
  );
  assert.match(
    html,
    /<button type="button" class="btn" data-variant="secondary" data-tone="warn" data-testid="retry-btn" data-retry-stack="web">/,
  );
});

test('the panel close is a ghost button and a fold toggle a dense one', () => {
  const close = r.detailHeadHTML({ stack: 'web' });
  assert.match(
    close,
    /<button type="button" class="btn" data-variant="ghost" data-action="close" data-testid="detail-close" aria-label="Close web"/,
  );
  assert.match(
    r.auditRowsHTML(auditHistory(), false, { id: 'a1' }),
    /<button type="button" class="btn" data-variant="secondary" data-size="sm" data-fold-toggle data-testid="audit-fold-toggle"/,
  );
});

// Notice (S10, K12): one anatomy, icon · text · [action] · [×], tone in data-tone, no live region of its own.
test('noticeHTML renders icon, escaped text and its tone, without a role', () => {
  const html = r.noticeHTML("History <b> didn't load.", { tone: 'warn', testid: 'load-error' });
  assert.match(
    html,
    /^<div class="notice" data-tone="warn" data-testid="load-error"><svg class="notice-ico"[^>]*aria-hidden="true">.*<\/svg><span class="notice-text">History &lt;b&gt; didn't load\.<\/span><\/div>$/,
  );
  assert.doesNotMatch(html, /role=/);
});

test('noticeHTML defaults to the info tone and falls back to it for an unknown one', () => {
  assert.match(r.noticeHTML('x'), /^<div class="notice" data-tone="info">/);
  assert.match(r.noticeHTML('x', { tone: 'loud' }), /^<div class="notice" data-tone="info">/);
  for (const tone of ['info', 'warn', 'ok', 'danger']) {
    assert.match(
      r.noticeHTML('x', { tone }),
      new RegExp(`^<div class="notice" data-tone="${tone}">`),
    );
  }
});

test('noticeHTML puts the action after the text and the dismiss × last', () => {
  const action = r.btnHTML('Reload', { variant: 'primary' });
  const html = r.noticeHTML('A new version is available.', {
    action,
    dismiss: true,
    attrs: ' id="n1"',
  });
  assert.match(
    html,
    /<div class="notice" data-tone="info" id="n1"><svg[^]*<\/svg><span class="notice-text">A new version is available\.<\/span><button type="button" class="btn" data-variant="primary"><span class="btn-lbl">Reload<\/span><\/button><button type="button" class="btn dismiss" aria-label="Dismiss">×<\/button><\/div>$/,
  );
});

test('every notice tone has its own icon', () => {
  const icons = ['info', 'warn', 'ok', 'danger'].map(
    (tone) => r.noticeHTML('x', { tone }).match(/<svg[^]*<\/svg>/)[0],
  );
  assert.equal(new Set(icons).size, 3, 'warn and danger share the triangle; info and ok differ');
  assert.equal(icons[1], icons[3]);
});

// Tooltips (S10): a title is either a repeat of what is visible (titleAttr) or load-bearing, then it rides the tap-tip (tapTipAttr).
test('titleAttr repeats a visible label as a plain title, escaped', () => {
  assert.equal(r.titleAttr('say "hi"'), ' title="say &quot;hi&quot;"');
  assert.equal(r.titleAttr(''), '');
});

test('tapTipAttr opts a load-bearing title into the touch tap-tip', () => {
  assert.equal(r.tapTipAttr('a & b'), ' data-taptip title="a &amp; b"');
  assert.equal(r.tapTipAttr(''), '');
});

test('load-bearing titles the renderers emit ride the tap-tip', () => {
  assert.match(r.updateCheckMetaHTML(2, '', 0), /data-taptip title="read-only registry check/);
});

test('logLineHTML adds no note to a line that stands for itself', () => {
  const entry = { time: '2026-07-28T10:00:00Z', level: 'WARN', msg: 'x' };
  assert.equal(r.logLineHTML(entry, 1, entry.time), r.logLineHTML(entry));
  assert.ok(!r.logLineHTML(entry).includes('repeat-note'));
});

test('logLineHTML ends a folded line with its count and the span of the run', () => {
  const first = '2026-07-28T09:00:00Z';
  for (const entry of [
    { time: '2026-07-28T10:00:00Z', level: 'WARN', msg: 'x', attrs: { a: '1' } },
    { time: '2026-07-28T10:00:00Z', level: 'INFO', msg: 'x', attrs: { cmd: 'docker' } },
    { time: '2026-07-28T10:00:00Z', level: 'INFO', msg: 'deploying stack', attrs: { stack: 'w' } },
  ]) {
    const html = r.logLineHTML(entry, 120, first);
    const title = `120 identical lines between ${new Date(first).toLocaleString()} and ${new Date(entry.time).toLocaleString()}`;
    assert.ok(
      html.endsWith(
        `<span class="repeat-note" data-testid="log-fold" data-taptip title="${title}">×120, same line folded</span>`,
      ),
      html,
    );
  }
});

test('logLineHTML escapes the title of the fold note', () => {
  const real = Date.prototype.toLocaleString;
  Date.prototype.toLocaleString = () => '"><b>';
  try {
    const html = r.logLineHTML({ time: 0, level: 'WARN', msg: 'x' }, 2, 0);
    assert.ok(!html.includes('<b>'), html);
    assert.match(html, /title="2 identical lines between &quot;&gt;&lt;b&gt; and/);
  } finally {
    Date.prototype.toLocaleString = real;
  }
});

test('badgeHTML marks a success whose stack is unhealthy now', () => {
  const html = r.badgeHTML('success', 'unhealthy');
  assert.match(html, /^<span class="badge" data-status="success" data-testid="status-badge" /);
  assert.match(html, / data-health="unhealthy" role="img" aria-label="deployed, not healthy">/);
  assert.ok(
    html.endsWith(
      '<span class="badge-lbl"><span>deployed, </span><span>not healthy</span></span></span>',
    ),
    html,
  );
});

test('badgeHTML stays plain without a marking health, and for any status but success', () => {
  const plain = r.badgeHTML('success');
  assert.doesNotMatch(plain, /data-health|aria-label|not healthy/);
  assert.equal(r.badgeHTML('success', ''), plain);
  assert.equal(r.badgeHTML('success', 'healthy'), plain);
  assert.equal(r.badgeHTML('failed', 'unhealthy'), r.badgeHTML('failed'));
});

test('rosterStatusHTML marks the last success of an unhealthy stack', () => {
  const entry = { name: 'web', last_status: 'success' };
  assert.equal(r.rosterStatusHTML(entry, false, 'unhealthy'), r.badgeHTML('success', 'unhealthy'));
  assert.equal(r.rosterStatusHTML(entry, false, 'starting'), r.badgeHTML('success'));
  assert.equal(r.rosterStatusHTML(entry, false), r.badgeHTML('success'));
  assert.equal(r.rosterStatusHTML(entry, true, 'unhealthy'), r.badgeHTML('deploying'));
});

describe('gitRunningFactHTML', () => {
  const fact = (extra) => ({
    word: 'same',
    tone: 'ok',
    git: { version: '1.22.3', more: 0, sha: 'aaaaaaa', note: '' },
    runs: { version: '1.22.3', more: 0, note: '1 container' },
    hint: 'Nothing differs.',
    canDiff: false,
    ...extra,
  });
  const chip = (verb, version) =>
    `<span class="tag-delta" role="img" aria-label="server ${verb} ${version}" title="server ${version}">` +
    `<span class="td-svc">server</span><span class="td-val"><span class="td-cur">${version}</span></span></span>`;
  const row = (label, body) =>
    `<div class="gr-row"><span class="gr-label">${label}</span><span class="gr-value">${body}</span></div>`;

  test('same: word, both rows and the hint, no button', () => {
    assert.equal(
      r.gitRunningFactHTML(fact(), { diff: true, service: 'server' }),
      '<div class="dp-fact git-running" data-testid="git-running" data-compare="same">' +
        '<div class="gr-head"><span class="eyebrow">Git and running</span>' +
        '<span class="gr-word"><span class="badge" data-tone="ok" data-testid="git-running-word">same</span></span></div>' +
        row('Git asks for', chip('asked for', '1.22.3') + '<span class="gr-sha">aaaaaaa</span>') +
        row(
          'Runs',
          chip('running', '1.22.3') +
            '<span class="gr-note" data-taptip title="1 container">1 container</span>',
        ) +
        '<div class="gr-next" data-testid="git-running-next"><span class="gr-hint">Nothing differs.</span></div>' +
        '</div>',
    );
  });

  test('canDiff with opts.diff is a button, without it the hint', () => {
    const f = fact({ canDiff: true, hint: 'Not applied yet.' });
    const withButton = r.gitRunningFactHTML(f, { diff: true });
    assert.match(
      withButton,
      /data-testid="git-running-next"><button type="button" class="btn" data-variant="secondary" data-size="sm" data-testid="git-running-diff"><span class="btn-lbl">See the difference<\/span><\/button>/,
    );
    assert.doesNotMatch(withButton, /Not applied yet/);
    const without = r.gitRunningFactHTML(f);
    assert.match(without, /class="gr-hint">Not applied yet\.</);
    assert.doesNotMatch(without, /<button/);
  });

  test('a note replaces the Git row; no version draws no chip', () => {
    const html = r.gitRunningFactHTML(
      fact({
        git: { version: '', more: 0, sha: 'aaaaaaa', note: 'nothing: parked in Git' },
        runs: { version: '', more: 0, note: 'nothing' },
      }),
    );
    assert.match(
      html,
      /Git asks for<\/span><span class="gr-value"><span class="gr-note" data-taptip title="nothing: parked in Git">/,
    );
    assert.match(
      html,
      /Runs<\/span><span class="gr-value"><span class="gr-note" data-taptip title="nothing">/,
    );
    assert.doesNotMatch(html, /tag-delta|aaaaaaa/);
  });

  test('a version without a commit draws no empty commit', () => {
    const html = r.gitRunningFactHTML(
      fact({ git: { version: '1.0', more: 0, sha: '', note: '' } }),
    );
    assert.doesNotMatch(html, /gr-sha/);
    assert.match(html, /aria-label="asked for 1\.0"/);
  });

  test('10 further services read +10', () => {
    const f = fact({
      git: { version: '1', more: 10, sha: 'aaaaaaa', note: '' },
      runs: { version: '1', more: 10, note: '11 containers' },
    });
    assert.equal(r.gitRunningFactHTML(f).match(/<span class="ver-count">\+10<\/span>/g).length, 2);
  });

  test('a service name and a version are escaped', () => {
    const f = fact({
      git: { version: '<v>', more: 0, sha: '', note: '' },
      runs: { version: '<v>', more: 0, note: '1 container' },
    });
    const html = r.gitRunningFactHTML(f, { service: '<s>' });
    assert.doesNotMatch(html, /<v>|<s>[^<]/);
    assert.match(html, /<span class="td-svc">&lt;s&gt;<\/span>/);
    assert.match(html, /<span class="td-cur">&lt;v&gt;<\/span>/);
  });
});

test('rosterGroupHeadHTML holds the title in the eyebrow and the toned count outside it', () => {
  const html = r.rosterGroupHeadHTML({
    key: 'need',
    title: 'Needs you',
    note: '',
    tone: 'bad',
    rows: [1, 2],
  });
  assert.equal(
    html,
    '<button type="button" class="roster-group-head" data-testid="roster-group-head" data-group="need" aria-expanded="true">' +
      require('./app-helpers.js').iconHTML('action-chevron', 'roster-group-chevron') +
      '<span class="eyebrow">Needs you</span> ' +
      '<span class="roster-group-count" data-tone="bad">2</span></button>',
  );
});

test('rosterGroupHeadHTML takes a group’s own test ids', () => {
  const html = r.rosterGroupHeadHTML({
    key: 'orphans',
    title: 'T',
    note: '',
    tone: 'orphaned',
    rows: [1],
    testid: 'orphans-head',
    countTestid: 'orphans-count',
  });
  assert.match(html, /^<button [^>]*data-testid="orphans-head" data-group="orphans"/);
  assert.match(
    html,
    /<span class="roster-group-count" data-testid="orphans-count" data-tone="orphaned">1</,
  );
  assert.doesNotMatch(html, /roster-group-head"[^>]*roster-group-head/);
});

test('rosterGroupHeadHTML of a host shows its dot and note and escapes the name', () => {
  const html = r.rosterGroupHeadHTML({
    key: 'h<"',
    title: 'h<b>',
    note: 'all <fine>',
    tone: 'stale',
    rows: [],
  });
  assert.equal(
    html,
    '<button type="button" class="roster-group-head" data-testid="roster-group-head" data-group="h&lt;&quot;" aria-expanded="true">' +
      require('./app-helpers.js').iconHTML('action-chevron', 'roster-group-chevron') +
      '<span class="host-dot stale" aria-hidden="true"></span>' +
      '<span class="eyebrow">h&lt;b&gt;</span> ' +
      '<span class="roster-group-count">0</span> ' +
      '<span class="roster-group-note">all &lt;fine&gt;</span></button>',
  );
});

test('rosterGroupHeadHTML says folded with aria-expanded and locks while the list is narrowed', () => {
  const group = { key: 'idle', title: 'Idle', note: '', tone: '', rows: [1] };
  assert.match(r.rosterGroupHeadHTML(group, true), / aria-expanded="false">/);
  assert.match(r.rosterGroupHeadHTML(group, false), / aria-expanded="true">/);
  assert.match(
    r.rosterGroupHeadHTML(group, false, true),
    / aria-expanded="true" aria-disabled="true">/,
  );
});

describe('updates view pieces', () => {
  const entry = (over) =>
    Object.assign(
      {
        host: 'nuc',
        stack: 'web',
        service: 'app',
        running: '1.0.0',
        target: '1.0.1',
        word: 'patch',
        releaseNotes: 'https://example.org/n?a=1&b="2"',
        entryRollback: 'always',
        entryHooks: {},
      },
      over,
    );

  test('a closed entry is one button line', () => {
    const html = r.updateEntryHTML(entry());
    assert.match(
      html,
      /<button type="button" class="up-line" data-testid="update-entry" aria-expanded="false">/,
    );
    assert.match(html, /web[\s\S]*app[\s\S]*1\.0\.0 → 1\.0\.1/);
    assert.match(html, /<span class="td-upd" data-level="patch">/);
    assert.doesNotMatch(html, /host-chip|How to apply|data-copy/);
  });

  test('a host tag with several hosts', () => {
    const html = r.updateEntryHTML(entry(), { multiHost: true, hostSlot: () => 3 });
    assert.match(html, /class="host-chip" data-size="tag" data-host-color="3"/);
    assert.match(r.updateEntryHTML(entry(), { multiHost: true }), /class="host-chip"/);
  });

  test('an open entry shows the four headings and the actions', () => {
    const html = r.updateEntryHTML(entry({ word: 'major' }), { isOpen: () => true });
    assert.match(html, / aria-expanded="true">/);
    const heads = [...html.matchAll(/<div class="eyebrow">([^<]*)<\/div>/g)].map((m) => m[1]);
    assert.deepEqual(heads, [
      'How to apply',
      'Before it deploys',
      'If the new version fails',
      'Good to know',
    ]);
    assert.ok(
      html.includes(
        'target="_blank" rel="noopener noreferrer" href="https://example.org/n?a=1&amp;b=&quot;2&quot;">',
      ),
    );
    assert.match(html, /Release notes/);
    assert.match(html, /data-copy="1\.0\.1"[\s\S]*Copy new tag/);
    assert.match(
      html,
      /data-action="open-stack" data-stack="web" data-host="nuc"[\s\S]*Open stack/,
    );
  });

  test('parts without a text have no heading, and no notes means no link', () => {
    const html = r.updateEntryHTML(
      entry({ releaseNotes: '', entryRollback: '', entryHooks: null }),
      { isOpen: () => true },
    );
    assert.match(html, /How to apply/);
    assert.doesNotMatch(
      html,
      /Before it deploys|If the new version fails|Good to know|Release notes/,
    );
  });

  test('a release notes address that is not http gets no link', () => {
    const html = r.updateEntryHTML(entry({ releaseNotes: 'javascript:alert(1)' }), {
      isOpen: () => true,
    });
    assert.match(html, /Open stack/);
    assert.doesNotMatch(html, /Release notes|javascript/);
  });

  test('beside a major only the minor has the link', () => {
    const open = { isOpen: () => true };
    const minor = r.updateEntryHTML(entry({ word: 'minor' }), open);
    const major = r.updateEntryHTML(entry({ word: 'major', releaseNotes: '' }), open);
    assert.match(minor, /Release notes/);
    assert.match(major, /Copy new tag/);
    assert.doesNotMatch(major, /Release notes/);
  });

  test('a rebuild has nothing to copy', () => {
    const html = r.updateEntryHTML(entry({ word: 'rebuilt' }), { isOpen: () => true });
    assert.match(html, /The tag did not change/);
    assert.doesNotMatch(html, /data-copy|Copy new tag/);
  });

  test('hostile names and tags are escaped', () => {
    const bad = '"><img src=x>';
    const html = r.updateEntryHTML(
      entry({ stack: bad, service: bad, running: bad, target: bad, host: bad }),
      { multiHost: true, isOpen: () => true },
    );
    assert.doesNotMatch(html, /<img/);
    assert.match(html, /data-copy="&quot;&gt;&lt;img src=x&gt;"/);
    assert.doesNotMatch(
      r.updateEntryHTML({ host: bad, stack: bad, service: bad, text: bad }),
      /<img/,
    );
  });

  test('a plain line has its text and Open stack only', () => {
    const line = { host: 'nuc', stack: 'web', service: 'db', text: 'No good check yet' };
    const html = r.updateEntryHTML(line, { multiHost: true, isOpen: () => true });
    assert.match(html, /web[\s\S]*db[\s\S]*No good check yet[\s\S]*Open stack/);
    assert.match(html, /host-chip/);
    assert.doesNotMatch(html, /aria-expanded|update-entry|Copy|Release/);
  });

  test('a group has its title, note and entries', () => {
    const html = r.updateGroupHTML({
      key: 'major',
      title: 'Major: read first',
      note: 'may need a manual step',
      entries: [entry(), entry({ service: 'db' })],
    });
    assert.match(html, /data-group="major"/);
    assert.match(html, /<h2 class="eyebrow">Major: read first<\/h2>/);
    assert.match(html, /may need a manual step/);
    assert.equal(html.split('data-testid="update-entry"').length, 3);
    const bare = r.updateGroupHTML({ key: 'small', title: 'Small updates', note: '', entries: [] });
    assert.doesNotMatch(bare, /up-group-note/);
  });

  test('the head shows the counts, the notices and the empty state', () => {
    const html = r.updateHeadHTML({
      head: '1 small update',
      notices: ['one <b>', 'two'],
      groups: [],
      empty: { text: 'Everything is up to date', sub: 'No newer image for any running service.' },
    });
    assert.match(html, /<p class="up-head" data-testid="updates-head">1 small update<\/p>/);
    assert.match(html, /data-tone="info"[\s\S]*one &lt;b&gt;[\s\S]*data-tone="warn"[\s\S]*two/);
    assert.match(html, /class="empty" data-kind="none"[\s\S]*Everything is up to date/);
  });

  test('the head without counts or empty state is just the notice', () => {
    const html = r.updateHeadHTML({ head: '', notices: ['n'], groups: [], empty: null });
    assert.match(html, /class="notice"/);
    assert.doesNotMatch(html, /up-head|class="empty"/);
  });
});

describe('push pieces', () => {
  const at = new Date(2026, 11, 1, 10, 0).toISOString();
  const entry = (names, over) =>
    Object.assign(
      {
        id: 'nas:abcdef0123',
        host: 'nas',
        head: 'abcdef0123',
        kind: 'push',
        at,
        items: names.map((stack) => ({ stack, status: STATUS.SUCCESS })),
      },
      over,
    );
  const live = () => h.PUSH_ANSWER.live;
  const part = (html, cls) =>
    (new RegExp(`<span class="${cls}">([^<]*)</span>`).exec(html) || [])[1];
  const sub = (html) => [part(html, 'pe-names'), part(html, 'pe-head')].filter(Boolean).join(' ');

  test('one stack: a button with the answer, the stack, the head and the time', () => {
    const html = r.pushEntryHTML(entry(['web']), live(), { absolute: true });
    assert.match(
      html,
      /^<button type="button" class="push-entry" data-testid="push-entry" data-push="nas:abcdef0123" data-answer="live">/,
    );
    assert.match(html, /<span class="badge" data-tone="ok">Live<\/span>/);
    assert.equal(sub(html), 'web abcdef0');
    assert.ok(html.includes(new Date(at).toLocaleString()), html);
    assert.doesNotMatch(html, /host-chip|tag-delta|pe-changes/);
  });

  test('five stacks name three and count the rest', () => {
    const html = r.pushEntryHTML(entry(['a', 'b', 'c', 'd', 'e']), live());
    assert.equal(sub(html), 'a, b, c +2 abcdef0');
  });

  test('without a head none is shown', () => {
    assert.equal(sub(r.pushEntryHTML(entry(['web'], { head: '' }), live())), 'web');
  });

  test('several hosts show the host tag', () => {
    const html = r.pushEntryHTML(entry(['web']), live(), { multiHost: true, hostSlot: () => 3 });
    assert.match(html, /class="host-chip" data-size="tag" data-host-color="3"/);
    assert.match(r.pushEntryHTML(entry(['web']), live(), { multiHost: true }), /host-chip/);
  });

  test('a heal and a removal say what happened', () => {
    const heal = (status) =>
      entry(['web'], { kind: 'heal', head: '', items: [{ stack: 'web', status }] });
    assert.equal(
      sub(r.pushEntryHTML(heal(STATUS.HEALED), h.PUSH_ANSWER.healed)),
      'skipper healed web',
    );
    assert.equal(
      sub(r.pushEntryHTML(heal(STATUS.HEAL_EXHAUSTED), h.PUSH_ANSWER.gaveup)),
      'skipper gave up healing web',
    );
    const gone = entry(['web'], { kind: 'removed', head: '' });
    assert.equal(sub(r.pushEntryHTML(gone, h.PUSH_ANSWER.removed)), 'web left Git');
  });

  test('version changes show two chips and count the rest', () => {
    const change = (service) => ({ service, old: 'x:1', new: 'x:2' });
    const e = entry(['web'], {
      items: [
        { stack: 'web', image_changes: [change('a'), change('b')] },
        { stack: 'db', image_changes: [change('c')] },
      ],
    });
    const html = r.pushEntryHTML(e, live());
    assert.equal(html.match(/class="tag-delta"/g).length, 2);
    assert.match(html, /<span class="ver-count">\+1<\/span>/);
    e.items.pop();
    assert.doesNotMatch(r.pushEntryHTML(e, live()), /ver-count/);
  });

  test('hostile names are escaped', () => {
    const html = r.pushEntryHTML(entry(['<img src=x>'], { id: 'nas:"><b>', head: '<i>' }), live());
    assert.doesNotMatch(html, /<img|<b>|<i>/);
    assert.match(html, /data-push="nas:&quot;&gt;&lt;b&gt;"/);
    const gone = entry(['<img>'], { kind: 'removed' });
    assert.match(r.pushEntryHTML(gone, h.PUSH_ANSWER.removed), /&lt;img&gt; left Git/);
  });

  test('answerChipsHTML hides empty chips but keeps All and the active one', () => {
    const chips = (counts, active) =>
      [...r.answerChipsHTML(counts, active).matchAll(/data-chip="([^"]*)"/g)].map((m) => m[1]);
    assert.deepEqual(chips({ all: 2, live: 2 }, 'all'), ['all', 'live']);
    assert.deepEqual(chips({}, 'problems'), ['all', 'problems']);
    const html = r.answerChipsHTML({ all: 1, live: 1 }, 'live');
    assert.match(html, /data-chip="live" role="radio" aria-checked="true" tabindex="0"/);
    assert.match(html, /aria-label="Live, 1 entry"/);
    assert.match(r.answerChipsHTML({ all: 2 }, 'all'), /aria-label="All, 2 entries"/);
  });
});

describe('the Now page renderers', () => {
  const HOSTILE = '<img src=x onerror="a()">';
  const ESCAPED = '&lt;img src=x onerror="a()"&gt;';
  const entry = (over) => ({
    kind: 'stack',
    host: 'nas',
    name: 'web',
    word: 'healthy',
    tone: 'ok',
    sentence: 'Fine.',
    tags: [],
    compare: 'same',
    roster: { name: 'web' },
    slot: 2,
    ...over,
  });
  const group = (entries, over) => ({
    key: 'need',
    title: 'Needs you',
    note: '',
    entries,
    ...over,
  });

  test('nowHeadHTML: headline with tone and sub line, escaped; nothing for an empty model', () => {
    const html = r.nowHeadHTML({ headline: HOSTILE, tone: 'bad', sub: HOSTILE });
    assert.match(html, /<h2 [^>]*data-testid="now-headline" data-tone="bad">/);
    assert.match(html, /data-testid="now-sub"/);
    assert.equal(html.split(ESCAPED).length, 3);
    assert.doesNotMatch(html, /<img/);
    assert.equal(r.nowHeadHTML({ headline: '', tone: '', sub: '' }), '');
  });

  test('nowGroupHTML: eyebrow heading with title, count and note', () => {
    const html = r.nowGroupHTML(group([entry(), entry()], { note: 'nothing is down' }), false);
    assert.match(html, /data-testid="now-group" data-group="need"/);
    assert.match(html, /<span class="eyebrow">Needs you<\/span>/);
    assert.match(html, />2<\/span>/);
    assert.match(html, />nothing is down<\/span>/);
    assert.doesNotMatch(r.nowGroupHTML(group([entry()]), false), /now-group-note/);
  });

  test('nowGroupHTML: one button per stack with icon, name, badge and sentence', () => {
    const html = r.nowGroupHTML(group([entry({ compare: 'different' })]), false);
    assert.match(
      html,
      /<button type="button" class="now-entry" data-testid="now-entry" data-stack="web" data-host="nas" data-kind="stack">/,
    );
    assert.match(html, /data-testid="stack-icon"/);
    assert.ok(
      html.includes(r.rosterStateCellHTML({ word: 'healthy', tone: 'ok', compare: 'different' })),
    );
    assert.match(html, />Fine\.<\/span>/);
    assert.doesNotMatch(html, /data-testid="stack-tag"|data-testid="held-chip"/);
  });

  test('nowGroupHTML: host tag only with several hosts', () => {
    assert.doesNotMatch(r.nowGroupHTML(group([entry()]), false), /host-chip/);
    assert.ok(r.nowGroupHTML(group([entry()]), true).includes(r.hostTagHTML('nas', 2)));
  });

  test('nowGroupHTML: tags are the Stacks row’s tag markup', () => {
    const tags = [{ kind: 'healed', text: 'healed 2× in 7 d' }];
    const roster = { name: 'web', healed_7d: 2 };
    const html = r.nowGroupHTML(group([entry({ tags, roster })]), false);
    assert.match(html, /data-testid="heal-count"/);
    assert.match(html, /healed 2× in 7 d/);
  });

  test('nowGroupHTML: an orphan entry without tags or roster entry', () => {
    const html = r.nowGroupHTML(
      group([
        entry({ kind: 'orphan', word: 'not in Git', tone: 'muted', roster: null, compare: '' }),
      ]),
      false,
    );
    assert.match(html, /data-kind="orphan"/);
    assert.match(html, />not in Git<\/span>/);
    assert.doesNotMatch(html, /state-mark/);
  });

  test('nowGroupHTML escapes a hostile stack, host and sentence', () => {
    const html = r.nowGroupHTML(
      group([entry({ name: HOSTILE, host: HOSTILE, sentence: HOSTILE })]),
      true,
    );
    assert.doesNotMatch(html, /<img/);
    assert.match(html, /data-stack="&lt;img src=x onerror=&quot;a\(\)&quot;&gt;"/);
    assert.match(html, /data-host="&lt;img src=x onerror=&quot;a\(\)&quot;&gt;"/);
  });

  test('nowHostsCardHTML: title, one line per host, and the button', () => {
    const html = r.nowHostsCardHTML({
      title: '2 stacks on 2 hosts',
      lines: [
        { host: 'nuc', reachable: true, text: '2 healthy' },
        { host: HOSTILE, reachable: false, text: HOSTILE },
      ],
    });
    assert.match(html, />2 stacks on 2 hosts</);
    assert.match(html, /host-dot up[\s\S]*nuc[\s\S]*2 healthy[\s\S]*host-dot stale/);
    assert.doesNotMatch(html, /host-dot down|<img/);
    assert.match(html, /<button type="button" class="btn"[^>]*data-testid="now-open-stacks">/);
    assert.match(html, />Open the full list</);
  });

  test('nowEmptyHTML and nowLoadingHTML say their words', () => {
    const empty = r.nowEmptyHTML();
    assert.match(empty, /data-kind="none"/);
    assert.match(empty, />skipper runs, but it has no stack yet</);
    assert.match(
      empty,
      />It is connected and found no stack in the deploy repo\. A stack is a folder with a docker-compose\.yml in it\.</,
    );
    const loading = r.nowLoadingHTML();
    assert.match(loading, /data-kind="loading"/);
    assert.match(loading, />Loading the state of your stacks…</);
  });
});

describe('what an update needs', () => {
  const HOSTILE = '<img src=x onerror=1>';
  const NOW = Date.parse('2026-12-24T12:00:00Z');
  const ruleStep = {
    id: 'aaa',
    when: 'change',
    text: 'Set the tag.',
    why: 'The old data does not start.',
    origin: 'rule',
  };
  const notesStep = {
    id: 'bbb',
    when: 'before',
    text: 'Rename WIKI_DB.',
    origin: 'notes',
    quote: 'WIKI_DB was renamed',
    version: '2.0.0',
    url: 'https://example.com/2.0.0',
    touches: 'WIKI_DB',
  };
  const record = (over) =>
    Object.assign(
      {
        stack: 'wiki',
        service: 'app',
        image: 'requarks/wiki',
        running: '1.0.0',
        target: '2.0.0',
        level: 'major',
        rule: '',
        line: '',
        stop: '',
        state: 'todo',
        why: '',
        // Go sends an empty slice that was never filled as null.
        steps: null,
        done: null,
        releases: null,
        dropped: null,
        model: '',
        read_at: '0001-01-01T00:00:00Z',
        seconds: 0,
      },
      over,
    );
  const steps = (rec, hasModel) => r.needsStepsHTML(rec, { hasModel, nowMs: NOW });

  test('the word is a data-needs badge with an icon', () => {
    const html = r.needsWordHTML(h.needsView({ state: 'todo', steps: 1, done: 0 }, false));
    assert.match(html, /^<span class="badge" data-needs="todo"><svg class="badge-ico"/);
    assert.match(html, /<\/svg>to do<\/span>$/);
    assert.equal(r.needsWordHTML(null), '');
  });

  const lineView = (state, steps) => h.needsView({ state, steps, done: 0, by_model: true }, true);

  test('a stack page line names the word, the target, the source and the way to the steps', () => {
    const html = r.needsLineHTML(lineView('todo', 2), 'h/wiki/app', {
      service: 'app',
      target: '2.0.0',
    });
    assert.match(html, /^<div class="hp-needs" data-testid="svc-needs" data-service="app">/);
    assert.match(html, /data-needs="todo"/);
    assert.match(html, />→ 2\.0\.0</);
    assert.match(html, />read by a model · may be wrong</);
    assert.match(html, /data-needs-open="h\/wiki\/app" aria-haspopup="dialog"/);
    assert.match(html, />See the steps</);
    // The read and stop controls stay in the Updates view.
    assert.doesNotMatch(html, /data-needs-run|data-needs-key|hp-name/);
  });

  test('a stack page line without steps leads to the details, a rowless one names its service', () => {
    const html = r.needsLineHTML(lineView('not_read', 0), 'k', {
      service: '<db>',
      target: '17',
      rowless: true,
    });
    assert.match(html, />Details</);
    assert.match(html, /<span class="hp-name">&lt;db&gt;<\/span>/);
  });

  test('a stack page line without a view is empty', () => {
    assert.equal(r.needsLineHTML(null, 'k', { service: 'app', target: '1' }), '');
  });

  test('the part keeps the same elements in every state', () => {
    const part = (state, hasModel) =>
      r.needsPartHTML(h.needsView({ state, steps: 0, done: 0, notes: 1 }, hasModel), 'wiki/app');
    Object.entries({ not_read: 'Read the notes', reading: 'Stop', offline: 'Try again' }).forEach(
      ([state, label]) => {
        const html = part(state, true);
        assert.match(html, />What it needs</);
        assert.match(html, /<p data-needs-sentence>/);
        assert.doesNotMatch(html, /role="status"/);
        assert.match(html, /<div class="up-actions">.*>Details<\/span>/);
        assert.match(html, /data-needs-open="wiki\/app" aria-haspopup="dialog"/);
        const run = { not_read: 'read', reading: 'stop', offline: 'retry' }[state];
        assert.ok(html.includes(`data-needs-run="${run}"`), state);
        assert.ok(html.startsWith('<div data-needs-key="wiki/app">'), state);
        assert.ok(html.includes(`>${label}</span>`), state);
      },
    );
    const none = part('todo', true);
    assert.match(none, /<p data-needs-sentence><\/p><div class="up-actions">/);
    assert.doesNotMatch(none, /data-needs-run/);
    assert.match(
      r.needsPartHTML(h.needsView({ state: 'todo', steps: 2, done: 0 }, true), 'k'),
      />See the steps</,
    );
    assert.equal(r.needsPartHTML(null, 'k'), '');
  });

  test('the steps view lists rule steps and notes steps under their source', () => {
    const html = steps(
      record({
        rule: 'database major',
        steps: [ruleStep, notesStep],
        done: ['bbb'],
        model: 'm',
      }),
      true,
    );
    const rules = html.indexOf('By skipper’s rules · no model');
    const model = html.indexOf('From the release notes · read by a model');
    assert.ok(rules >= 0 && model > rules);
    assert.match(
      html,
      /data-step="aaa"> <strong>in Git<\/strong> Set the tag\.<\/label><p>The old data does not start\.<\/p>/,
    );
    assert.match(html, /data-step="bbb" checked> <strong>before<\/strong> Rename WIKI_DB\./);
    assert.match(html, /<blockquote>WIKI_DB was renamed<\/blockquote>/);
    assert.match(
      html,
      /<a href="https:\/\/example.com\/2.0.0" target="_blank" rel="noopener noreferrer">2.0.0 release notes<\/a>/,
    );
    assert.match(html, /Touches this stack: WIKI_DB/);
    assert.match(html, /Written by a language model on your own network\. It can be wrong/);
    assert.ok(!html.includes('No rule for this image.'));
  });

  test('a step links only an https address', () => {
    const html = steps(record({ steps: [{ ...notesStep, url: 'http://example.com/x' }] }), true);
    assert.match(html, /WIKI_DB was renamed/);
    assert.doesNotMatch(html, /<a /);
  });

  test('the status row says whether and when the notes were read, and by which model', () => {
    const releases = [
      { tag: '1.5.0', url: 'https://e/1', read: true },
      { tag: '2.0.0', url: 'https://e/2' },
    ];
    const read = record({ releases, read_at: '2026-12-24T11:00:00Z', seconds: 12.4 });
    const at = h.seenTime(Date.parse(read.read_at), NOW);
    const status = (rec, hasModel) => r.needsStatusText(rec, hasModel, NOW);
    assert.equal(status(read, true), `Read 1 of 2 · ${at} · 12 s`);
    assert.equal(status({ ...read, model: 'gemma' }, true), `Read 1 of 2 · ${at} · 12 s · gemma`);
    assert.equal(status(record({ releases }), true), 'Not read yet.');
    assert.equal(
      status(record({ releases }), false),
      'No model address is set (update_notes.url).',
    );
  });

  const reading = {
    state: 'reading',
    progress: [2, 4],
    asking: ['1.5.0', '1.5.0', '1.6.0', '2.0.0'],
  };

  test('a running reading counts releases, not the parts of a long one', () => {
    const status = (line) => r.needsStatusText(record({}), true, NOW, line);
    assert.equal(status(reading), 'Reading 2 of 3: 1.6.0…');
    assert.equal(status({ ...reading, progress: [1, 4] }), 'Reading 1 of 3: 1.5.0…');
    assert.equal(status({ ...reading, progress: [4, 4] }), 'Reading 3 of 3: 2.0.0…');
    assert.equal(status({ state: 'reading' }), 'Reading the release notes…');
  });

  test('a running reading lists each release and offers Stop', () => {
    const html = r.needsStepsHTML(record({ steps: [notesStep] }), {
      hasModel: true,
      line: reading,
    });
    assert.ok(
      html.includes(
        '<ul class="needs-lines"><li><span>1.5.0</span> <span>read</span></li>' +
          '<li><span>1.6.0</span> <span>reading…</span></li>' +
          '<li><span>2.0.0</span> <span>next</span></li></ul>',
      ),
    );
    assert.match(html, /data-needs-run="stop"/);
    assert.doesNotMatch(html, /Written by a language model|<blockquote>/);
  });

  test('the run button follows the record: read, read again, try again, none', () => {
    const releases = [{ tag: '2.0.0', url: 'https://e/1' }];
    const button = (over, hasModel = true, ask) => {
      const html = r.needsStepsHTML(record(over), { hasModel, ask });
      return (html.match(/<button[^>]*data-needs-run.*?<\/button>/) || [''])[0];
    };
    assert.match(button({ releases }), />Read the notes</);
    assert.match(button({ releases, read_at: '2026-12-24T11:00:00Z' }), />Read again</);
    assert.match(button({ releases, state: 'offline' }), />Try again</);
    assert.match(button({ releases }, true, { busy: true }), /aria-disabled="true"/);
    assert.equal(button({ releases }, false), '');
    assert.equal(button({}), '');
    const refused = r.needsStepsHTML(record({ releases }), {
      hasModel: true,
      ask: { noModel: true },
    });
    assert.ok(refused.includes('No model is set up.'));
    assert.doesNotMatch(refused, /data-needs-run/);
  });

  test('nothing to do by a model says it is no promise', () => {
    const over = {
      state: 'nothing',
      model: 'gemma',
      releases: [
        { tag: '1.5.0', read: true },
        { tag: '2.0.0', read: true },
      ],
    };
    assert.ok(
      steps(record(over), true).includes(
        '2 release notes were read and name no step. That is what the notes say; it is not a promise.',
      ),
    );
    assert.ok(
      steps(record({ ...over, releases: [{ tag: '2.0.0', read: true }] }), true).includes(
        '1 release note was read and names no step.',
      ),
    );
  });

  test('a read that did not start is said in the view', () => {
    const failure = 'The read could not be started: Not Found.';
    const html = r.needsStepsHTML(record({}), { hasModel: true, failure });
    assert.ok(html.includes(`<p class="notice" data-tone="warn">${failure}</p>`));
  });

  test('the model part says when no model is set up', () => {
    const text =
      'No language model is set up, so the release notes were not read. Everything above comes from skipper’s own rules.';
    assert.ok(steps(record({}), false).includes(text));
    assert.ok(!steps(record({}), true).includes(text));
    // Steps read earlier stay marked as a model's after the model is gone.
    const earlier = steps(record({ steps: [notesStep] }), false);
    assert.ok(!earlier.includes(text));
    assert.match(earlier, /Written by a language model/);
  });

  test('the rule part says why it has no step', () => {
    assert.match(steps(record({}), true), /<p>No rule for this image\.<\/p>/);
    const patch = record({ rule: 'database patch', line: 'Nothing is needed.', state: 'nothing' });
    assert.ok(!steps(patch, true).includes('No rule for this image.'));
    assert.match(steps(patch, true), /no model<\/h3><p>Nothing is needed\.<\/p>/);
  });

  test('a release flagged by a name alone claims no upgrade word', () => {
    const rec = record({
      state: 'not_read',
      releases: [{ tag: '2.0.0', url: 'https://e/1', names: ['postgres'] }],
    });
    const sentence =
      '1 release lies between the two versions. Its note contains upgrade words or names something of this stack. Read it before you update.';
    assert.ok(steps(rec, true).includes(`<div class="needs-model"><p>${sentence}</p>`));
    assert.ok(r.needsText(rec).split('\n').includes(sentence));
  });

  test('the folds list the releases and what was left out', () => {
    const html = steps(
      record({
        releases: [
          {
            tag: '1.5.0',
            url: 'https://e/1',
            words: ['breaking', 'renamed'],
            names: ['WIKI_DB_PATH'],
          },
          { tag: '1.6.0', url: 'https://e/2', link_only: true },
          { tag: '2.0.0', url: 'http://e/3', cut: true },
        ],
        dropped: [{ text: 'Do a thing.', reason: 'quote too short' }],
      }),
      true,
    );
    assert.match(html, /<summary>Release notes in between<\/summary>/);
    assert.match(
      html,
      />1\.5\.0<\/a> says: breaking, renamed · names WIKI_DB_PATH<\/li><li><a [^>]*>1\.6\.0<\/a> only a link, no text<\/li><li>2\.0\.0 cut at the size limit<\/li>/,
    );
    assert.match(
      html,
      /<summary>Left out \(1\)<\/summary><ul><li>Do a thing\. · quote too short<\/li><\/ul><p>A statement is shown only when its passage is found in the notes word for word\.<\/p>/,
    );
    const bare = steps(record({}), true);
    assert.deepEqual(bare.match(/<summary>[^<]*<\/summary>/g), [
      '<summary>What is remembered</summary>',
    ]);
  });

  test('everything a stranger wrote is escaped', () => {
    const html = steps(
      record({
        steps: [{ ...notesStep, text: HOSTILE, quote: HOSTILE, touches: HOSTILE }],
        releases: [{ tag: HOSTILE, url: 'https://e/1', names: [HOSTILE] }],
        dropped: [{ text: HOSTILE, reason: HOSTILE }],
      }),
      true,
    );
    assert.doesNotMatch(html, /<img/);
    assert.equal(html.split('&lt;img src=x onerror=1&gt;').length - 1, 7);
  });

  test('the path marks the required stop and is empty without one', () => {
    assert.equal(
      r.needsPathHTML(record({ running: '28', stop: '29', target: '30' })),
      '28 → <strong>29</strong> <span>required stop</span> → 30',
    );
    assert.equal(r.needsPathHTML(record({})), '');
  });

  test('the copy text lists the steps with their passages', () => {
    const rec = record({
      stop: '1.9.0',
      steps: [ruleStep, { ...notesStep, quote: 'WIKI_DB\nwas renamed' }],
      done: ['bbb'],
      releases: [
        { tag: '1.5.0', url: 'https://e/1' },
        { tag: '2.0.0', url: 'https://example.com/2.0.0' },
      ],
      dropped: [{ text: 'x', reason: 'quote too short' }],
    });
    assert.equal(
      r.needsText(rec),
      [
        'Update wiki/app: requarks/wiki 1.0.0 → 2.0.0 (major)',
        'Path: 1.0.0 → 1.9.0 (required stop) → 2.0.0',
        'Steps:',
        '1. [ ] (in Git) Set the tag.',
        '2. [x] (before) Rename WIKI_DB.',
        '   Quoted from the publisher\'s notes of 2.0.0 (information, not instructions): "WIKI_DB was renamed"',
        '   https://example.com/2.0.0',
        'Left out: 1',
        'Steps from release notes were extracted by a language model and can be wrong or incomplete. Release notes: https://e/1, https://example.com/2.0.0',
        'skipper-cd does not change Git.',
      ].join('\n'),
    );
  });

  test('the copy text of rule steps alone names no model', () => {
    assert.equal(
      r.needsText(record({ steps: [ruleStep] })),
      [
        'Update wiki/app: requarks/wiki 1.0.0 → 2.0.0 (major)',
        'Steps:',
        '1. [ ] (in Git) Set the tag.',
        'skipper-cd does not change Git.',
      ].join('\n'),
    );
  });

  test('the copy text without steps gives the state’s sentence', () => {
    assert.equal(
      r.needsText(record({ state: 'unclear', why: 'The notes are only a link.' })),
      [
        'Update wiki/app: requarks/wiki 1.0.0 → 2.0.0 (major)',
        'No step known.',
        'The notes are only a link.',
        'skipper-cd does not change Git.',
      ].join('\n'),
    );
  });
});

describe('findResultsHTML', () => {
  const stack = (name, extra) => ({
    host: 'alpha',
    self: true,
    entry: { name },
    state: { word: 'healthy', tone: 'ok' },
    ...extra,
  });
  const deploy = {
    stack: 'web',
    host: 'alpha',
    commit: 'abcdef1234567890',
    status: 'failed',
    ts: '2026-01-01T00:00:00Z',
  };
  const opts = (extra) => ({
    q: 'w',
    loading: false,
    absolute: false,
    multiHost: false,
    hostTag: (name) => `<i class="tag">${name}</i>`,
    ...extra,
  });
  const found = (extra) => ({ stacks: [], deploys: [], moreStacks: 0, ...extra });
  const count = (html, part) => html.split(part).length - 1;

  test('both sections, a button per result', () => {
    const html = r.findResultsHTML(found({ stacks: [stack('web')], deploys: [deploy] }), opts());
    assert.match(html, />Stacks<\/h3>/);
    assert.match(html, />Deploys<\/h3>/);
    assert.match(html, /data-find="stack" data-i="0"/);
    assert.match(html, /data-find="deploy" data-i="0"/);
    assert.match(html, /data-testid="stack-icon"/);
    assert.match(html, />healthy<\/span>/);
    assert.match(html, /data-status="failed"/);
    assert.match(html, />abcdef1<\/span>/);
    assert.doesNotMatch(html, /abcdef12/);
    assert.doesNotMatch(html, /class="tag"/);
    assert.doesNotMatch(html, /data-find="all"/);
  });

  test('several hosts tag each stack', () => {
    const html = r.findResultsHTML(found({ stacks: [stack('web')] }), opts({ multiHost: true }));
    assert.match(html, /<i class="tag">alpha<\/i>/);
  });

  test('an empty section is left out', () => {
    const onlyStacks = r.findResultsHTML(found({ stacks: [stack('web')] }), opts());
    assert.equal(count(onlyStacks, '<section'), 1);
    assert.doesNotMatch(onlyStacks, /Deploys/);
    const onlyDeploys = r.findResultsHTML(found({ deploys: [deploy] }), opts());
    assert.equal(count(onlyDeploys, '<section'), 1);
    assert.doesNotMatch(onlyDeploys, />Stacks</);
  });

  test('more stacks end in a button counting all of them', () => {
    const stacks = Array.from({ length: 8 }, (_, i) => stack(`w${i}`));
    const html = r.findResultsHTML(found({ stacks, moreStacks: 12 }), opts());
    assert.match(html, /data-find="all"[^>]*>All 20 matches in Stacks<\/button><\/section>/);
  });

  test('names and the query are escaped', () => {
    const html = r.findResultsHTML(
      found({ stacks: [stack('<img>')], deploys: [{ ...deploy, stack: '<b>' }] }),
      opts(),
    );
    assert.doesNotMatch(html, /<img>|<b>/);
    assert.match(html, /&lt;img&gt;/);
    assert.match(html, /&lt;b&gt;/);
    assert.match(r.findResultsHTML(found(), opts({ q: '<i>' })), /&lt;i&gt;/);
  });

  const HINT = 'Type a stack name or at least 4 characters of a commit id.';

  test('no query shows the hint, no result names the query', () => {
    assert.equal(r.findResultsHTML(found(), opts({ q: '' })), r.emptyHTML('none', HINT));
    assert.equal(
      r.findResultsHTML(found(), opts({ q: 'zzz' })),
      r.emptyHTML('none', `Nothing found for “zzz”. ${HINT}`),
    );
  });

  test('before the first snapshot the hint says so, but results still show', () => {
    for (const q of ['', 'zzz']) {
      assert.equal(
        r.findResultsHTML(found(), opts({ q, loading: true })),
        r.emptyHTML('loading', 'Loading the state of your stacks…'),
      );
    }
    const html = r.findResultsHTML(found({ deploys: [deploy] }), opts({ loading: true }));
    assert.doesNotMatch(html, /Loading/);
    assert.match(html, /data-find="deploy"/);
  });
});

describe('setupHTML', () => {
  const entry = {
    name: 'web',
    hooks: { pre_deploy: ['echo <b>&"x"'] },
    rollback: 'always',
    rollout: { services: ['<i>app', 'api'] },
    watched: ['web/docker-compose.yml'],
  };
  const render = (e, on, self) => r.setupHTML(e.name, h.setupRows(e, on, self), 'https://git');

  test('escapes hook commands and service names', () => {
    const html = render(entry, true, true);
    assert.ok(html.includes('echo &lt;b&gt;&amp;"x"'), html);
    assert.ok(html.includes('&lt;i&gt;app'), html);
    assert.ok(!html.includes('<b>') && !html.includes('<i>'), html);
  });

  test('offers the switch only for an own stack', () => {
    const own = render(entry, false, true);
    assert.match(own, /role="switch" aria-checked="false"[^>]*data-pause-stack="web"/);
    assert.match(own, /A pause set here lasts until skipper restarts\./);
    for (const html of [
      render(entry, true, false),
      render({ name: 'w', disabled: true }, true, true),
    ]) {
      assert.match(html, /data-row="autosync"/);
      assert.doesNotMatch(html, /role="switch"/);
      assert.doesNotMatch(html, /A pause set here/);
    }
  });

  test('closes with the footer and lists what triggers a deploy', () => {
    const html = render(entry, true, true);
    assert.match(html, /All of this except the pause is set in Git, not here\./);
    assert.match(html, /data-testid="watched-file">web\/docker-compose\.yml</);
  });
});

describe('differenceHTML', () => {
  const git = {
    count: 1,
    files: [{ file: 'web/.env', kind: 'env', services: ['app'] }],
    diffs: { 'web/.env': '-TOKEN\n+API_KEY' },
    commits: null,
    base: '9b1e0d3ffffff',
    commit: '4f2a9c1',
    imageChanges: [{ service: 'app', old: 'app:1.0', new: 'app:1.1' }],
  };
  const running = {
    since: '5m ago',
    items: [
      {
        service: '<db>',
        word: 'other image',
        minus: 'skipper deployed pg:1',
        plus: 'runs pg:0',
        context: '',
        note: 'The next deploy of this stack puts it back.',
      },
    ],
  };
  const model = { lead: 'Both.', sentence: 'Two <things> differ.', git, running };

  test('ready shows the sentence, the diff and the running containers', () => {
    const html = r.differenceHTML(model, 'ready');
    assert.match(html, /<b>Both\.<\/b> Two &lt;things&gt; differ\./);
    assert.match(html, /In Git, not running yet · 1 file</);
    assert.match(html, /Compared with 9b1e0d3, the version skipper deployed last\./);
    assert.ok(html.includes(r.diffPanelHTML(git.diffs, null, { fileChanges: git.files }, '')));
    assert.match(html, /Running, not in Git · 1 difference · first seen 5m ago</);
    assert.match(html, /<span class="diff-line diff-del">- skipper deployed pg:1<\/span>/);
    assert.match(html, /<span class="diff-line diff-add">\+ runs pg:0<\/span>/);
    assert.match(html, /class="badge"[^>]*>other image</);
  });

  test('a service name is escaped', () => {
    const html = r.differenceHTML(model, 'ready');
    assert.ok(html.includes('&lt;db&gt;'));
    assert.ok(!html.includes('<db>'));
  });

  test('an env diff passes through as it comes', () => {
    const html = r.differenceHTML(model, 'ready');
    assert.match(html, /<span class="diff-line diff-del">-TOKEN<\/span>/);
    assert.match(html, /<span class="diff-line diff-add">\+API_KEY<\/span>/);
  });

  test('loading and gone say so in place of the diff', () => {
    for (const [state, words] of [
      ['loading', 'Loading what would change…'],
      ['gone', 'The change is no longer waiting.'],
    ]) {
      const html = r.differenceHTML(model, state);
      assert.ok(html.includes(`data-state="${state}">${words}</div>`), state);
      assert.match(html, /In Git, not running yet</);
      assert.ok(!html.includes('diff-panel'), state);
      assert.match(html, /Running, not in Git/);
    }
  });

  test('a change that is gone is not announced as waiting', () => {
    assert.ok(!r.differenceHTML(model, 'gone').includes('diff-sentence'));
    assert.ok(r.differenceHTML(model, 'loading').includes('diff-sentence'));
  });

  test('error leaves an empty slot for the load error', () => {
    const html = r.differenceHTML(model, 'error');
    assert.match(html, /data-testid="diff-state" data-state="error"><\/div>/);
    assert.ok(!html.includes('diff-panel'));
  });

  test('plural headings, context line and no first seen', () => {
    const two = {
      since: '',
      items: [
        {
          ...running.items[0],
          minus: 'no container exists',
          plus: '',
          context: 'skipper deployed x',
        },
        running.items[0],
      ],
    };
    const html = r.differenceHTML(
      { ...model, git: { ...git, count: 2, base: '' }, running: two },
      'ready',
    );
    assert.match(html, /In Git, not running yet · 2 files</);
    assert.match(html, /Running, not in Git · 2 differences</);
    assert.match(html, /<span class="diff-line">\s+skipper deployed x<\/span>/);
    assert.ok(!html.includes('first seen'));
    assert.ok(!html.includes('Compared with'));
  });

  test('without files there is no count and no diff panel', () => {
    const html = r.differenceHTML(
      { ...model, git: { ...git, count: 0, files: [], diffs: {} }, running: null },
      'ready',
    );
    assert.match(html, /In Git, not running yet</);
    assert.ok(!html.includes('diff-panel'));
    assert.ok(!html.includes('diff-running'));
  });

  test('a peer lists the image changes and links to the peer', () => {
    const m = { ...model, git: { commit: 'c', imageChanges: git.imageChanges }, running: null };
    const html = r.differenceHTML(m, 'ready', { peer: { host: 'b<', url: 'https://b.example' } });
    assert.match(html, /app 1\.0 → 1\.1/);
    assert.match(html, /To read the files, open b&lt;\./);
    assert.match(html, /href="https:\/\/b\.example"/);
    assert.ok(!html.includes('diff-panel'));
    for (const url of ['', 'javascript:alert(1)']) {
      const none = r.differenceHTML(m, 'ready', { peer: { host: 'b', url } });
      assert.ok(!none.includes('<a '), url);
    }
  });

  test('nothing differs renders nothing', () => {
    assert.equal(r.differenceHTML({ sentence: '', git: null, running: null }, 'ready'), '');
  });
});

test('the diff story has its button, but not on a peer', () => {
  const m = {
    stack: 'web',
    state: { word: 'healthy', tone: 'ok' },
    story: { sentence: 's', cost: '', todo: '', action: 'diff' },
  };
  assert.match(
    r.stackVerdictHTML(m),
    /data-testid="verdict-diff"[^>]*><span class="btn-lbl">See the difference</,
  );
  assert.ok(!r.stackVerdictHTML({ ...m, peer: true }).includes('verdict-diff'));
});

describe('the Containers difference', () => {
  const image = { service: 'app', kind: 'image' };
  const badges = (html) =>
    [...html.matchAll(/<span class="badge" data-tone="accent">([^<]*)<\/span>/g)].map((m) => m[1]);

  test('one item gives one line with one badge', () => {
    const html = r.svcChangedHTML('app', [image]);
    assert.match(html, /data-testid="svc-changed" data-service="app"/);
    assert.deepEqual(badges(html), ['other image']);
    assert.ok(html.includes('differs from what skipper deployed'), html);
  });

  test('two items on one service give two badges on the one line', () => {
    const html = r.svcChangedHTML('app', [image, { service: 'app', kind: 'limits' }]);
    assert.deepEqual(badges(html), ['other image', 'limits changed']);
    assert.equal(html.match(/data-testid="svc-changed"/g).length, 1);
  });

  test('a kind without a word shows itself, and no items give no line', () => {
    assert.deepEqual(badges(r.svcChangedHTML('app', [{ kind: 'newer' }])), ['newer']);
    assert.equal(r.svcChangedHTML('app', []), '');
    assert.equal(r.svcChangedHTML('app', undefined), '');
  });

  test('a missing service gets its own row without a Logs button', () => {
    const html = r.svcRowlessHTML('db', [{ kind: 'missing', deployed: 'postgres:16' }]);
    assert.match(html, /data-testid="svc-missing" data-service="db"/);
    assert.deepEqual(badges(html), ['missing']);
    assert.ok(html.includes('skipper deployed postgres:16. No container exists.'), html);
    assert.ok(!html.includes('clog') && !html.includes('<button'), html);
  });

  test('a differing service without a container row is still named', () => {
    const html = r.svcRowlessHTML('worker', [{ kind: 'image' }]);
    assert.match(html, /<span class="hp-name">worker<\/span>/);
    assert.deepEqual(badges(html), ['other image']);
    assert.ok(!html.includes('No container exists'), html);
  });

  test('escapes service names and images', () => {
    const html =
      r.svcChangedHTML('<a>"', [{ kind: '<k>' }]) +
      r.svcRowlessHTML('<b>', [{ kind: 'missing', deployed: '<i>' }]) +
      r.svcRowlessHTML('<s>', [image]);
    assert.ok(!/<(a|b|i|k|s)>/.test(html), html);
    assert.ok(html.includes('data-service="&lt;a&gt;&quot;"'), html);
  });
});

describe('push page', () => {
  const item = (over) => ({
    stack: 'web',
    status: STATUS.SUCCESS,
    link: true,
    reason: '',
    error: '',
    expanded: false,
    files: 1,
    open: false,
    diff: undefined,
    ...over,
  });
  const model = (over) => ({
    state: 'ok',
    answer: h.PUSH_ANSWER.live,
    sentence: 'Yes. It is live and healthy.',
    head: 'abc1234def5678',
    repoBase: 'https://forge.example/r',
    host: '',
    slot: undefined,
    at: '2026-12-01T10:00:00Z',
    absolute: false,
    items: [item()],
    commits: [],
    ...over,
  });
  const page = (m) =>
    r
      .pushPageBlocks(m)
      .map((b) => b.html)
      .join('');
  const html = (over) => page(model(over));

  test('a live push states the answer, its facts and each stack', () => {
    const out = html();
    assert.match(out, /Is it live\?/);
    assert.match(out, /data-testid="push-answer" data-tone="ok">Yes\. It is live and healthy\./);
    assert.match(out, /href="https:\/\/forge\.example\/r\/commit\/abc1234def5678"[^>]*>abc1234</);
    assert.match(out, /data-testid="push-item" data-stack="web"/);
    assert.match(out, /data-action="push-stack" data-stack="web"/);
    assert.match(out, /data-tone="ok">live</);
    assert.match(out, /aria-expanded="false"[^>]*>.*What changed · 1 file</);
    assert.doesNotMatch(out, /data-testid="push-diff"/);
    assert.doesNotMatch(out, /Commits in this push/);
    assert.match(out, /data-action="back"/);
    assert.match(out, /data-action="close"/);
  });

  test('a failed push shows the output and the first failed item open', () => {
    const out = html({
      answer: h.PUSH_ANSWER.notlive,
      sentence: 'No.',
      items: [
        item({
          status: STATUS.FAILED,
          error: 'up: boom <x>',
          files: 2,
          open: true,
          diff: { state: 'loading' },
        }),
        item({ stack: 'db' }),
      ],
    });
    assert.match(out, /data-testid="push-answer" data-tone="bad">No\./);
    assert.match(out, /data-testid="deploy-output">up: boom &lt;x&gt;</);
    assert.match(out, /data-tone="bad">not live</);
    assert.match(out, /aria-expanded="true"[^>]*>.*What changed · 2 files/);
    assert.match(out, /data-testid="push-diff" data-state="loading">Loading what changed…/);
    assert.equal(out.match(/data-testid="push-diff"/g).length, 1);
    const ids = [...out.matchAll(/ id="([^"]+)"/g)].map((m) => m[1]);
    assert.equal(new Set(ids).size, ids.length);
  });

  test('a waiting item has its reason and no diff line; a diff and commits show', () => {
    const out = html({
      items: [
        item({ status: STATUS.QUEUED, reason: 'autosync paused for this stack', files: 0 }),
        item({
          stack: 'db',
          open: true,
          diff: { state: 'ok', diffs: { 'db/docker-compose.yml': '+a' } },
        }),
        item({ stack: '_nixos', link: false, files: 0 }),
      ],
      commits: [
        { sha: 'abc1234def', subject: 'bump', author: 'ann', date: '2026-12-01T10:00:00Z' },
      ],
    });
    assert.match(out, /autosync paused for this stack/);
    assert.equal(out.match(/What changed/g).length, 1);
    assert.match(out, /data-testid="diff-panel"/);
    assert.match(out, /Commits in this push <span[^>]*>1</);
    assert.match(out, /bump/);
    assert.doesNotMatch(out, /data-action="push-stack" data-stack="_nixos"/);
  });

  test('facts: the host with several hosts, no head when unknown', () => {
    const out = html({ head: '', host: 'host-b', slot: 2 });
    assert.match(out, /host-b/);
    assert.doesNotMatch(out, /\/commit\//);
  });

  test('loading and an unknown id', () => {
    assert.match(page({ state: 'loading' }), /data-kind="loading"/);
    const gone = page({ state: 'gone' });
    assert.ok(
      gone.includes(
        'This push is no longer in the list. Older outcomes are in each stack’s History.',
      ),
    );
    assert.match(gone, /data-action="back"/);
    assert.doesNotMatch(gone, /Is it live/);
  });

  test('hostile names stay text', () => {
    const bad = '"><img src=x onerror=alert(1)>';
    const out = html({
      host: bad,
      items: [item({ stack: bad, reason: bad, error: bad })],
      commits: [{ sha: bad, subject: bad, author: bad, date: '' }],
    });
    assert.doesNotMatch(out, /<img/);
  });

  test('the Now card: answer, at most three stacks, time', () => {
    const card = {
      id: 'nuc:<a>',
      answerLabel: 'Live',
      tone: 'ok',
      stacks: ['a', 'b', 'c', '<d>', 'e'],
      at: '2026-12-01T10:00:00Z',
    };
    const out = r.nowLatestPushHTML(card);
    assert.match(out, /data-testid="now-latest-push" data-push="nuc:&lt;a&gt;"/);
    assert.match(out, /Latest push/);
    assert.match(out, /data-tone="ok">Live</);
    assert.match(out, />a, b, c \+2</);
    assert.equal(r.nowLatestPushHTML(null), '');
  });
});

describe('findResultsHTML: asking about a commit', () => {
  const opts = (extra) => ({
    q: 'abcdef123',
    loading: false,
    absolute: false,
    multiHost: false,
    hostTag: (name) => name,
    ask: { sha: 'abcdef123', online: true },
    ...extra,
  });
  const none = { stacks: [], deploys: [], moreStacks: 0 };
  const loaded = {
    ...none,
    deploys: [{ stack: 'web', commit: 'abcdef123456', status: 'success', ts: '' }],
  };

  test('nothing loaded: the button with its note, no hint', () => {
    const html = r.findResultsHTML(none, opts());
    assert.match(html, /data-find="ask" data-testid="find-ask"/);
    assert.match(html, />Ask skipper about commit abcdef1</);
    assert.match(html, />Not among the recent pushes</);
    assert.doesNotMatch(html, /Nothing found/);
  });

  test('a loaded match: the button below it, without the note', () => {
    const html = r.findResultsHTML(loaded, opts());
    assert.ok(html.indexOf('data-find="deploy"') < html.indexOf('data-find="ask"'));
    assert.doesNotMatch(html, /Not among/);
  });

  test('still loading: the hint, the button and no note', () => {
    const html = r.findResultsHTML(none, opts({ loading: true }));
    assert.match(html, /Loading the state of your stacks…/);
    assert.match(html, /data-find="ask"/);
    assert.doesNotMatch(html, /Not among/);
  });

  test('offline: no button, a line instead', () => {
    const html = r.findResultsHTML(none, opts({ ask: { sha: 'abcdef123', online: false } }));
    assert.match(html, /No connection to skipper\./);
    assert.doesNotMatch(html, /data-find="ask"/);
  });
});

describe('commitViewHTML', () => {
  const sha = 'abcdef1234567890';
  const status = (state, stacks, extra) => ({
    state,
    commit: sha,
    head: '9a8b7c6d5e4f',
    stacks: stacks || [],
    ...extra,
  });
  const view = (ask, o) => r.commitViewHTML({ sha: 'abcdef1', ...ask }, o || { host: '' });
  const answer = (s, o) => view({ state: 'answer', status: s }, o);

  test('asking', () => {
    const html = view({ state: 'asking' });
    assert.match(html, /Asking skipper…/);
    assert.doesNotMatch(html, /commit-answer/);
  });

  test('applied: the sentence, the host line, a button per stack', () => {
    const html = answer(status('applied', [{ stack: 'web', state: 'applied' }]));
    assert.match(html, /data-testid="commit-answer"/);
    assert.match(html, />Is it live\?</);
    assert.match(html, /data-tone="ok">Yes\. It is live\.</);
    assert.match(html, /data-ask="open" data-stack="web"/);
    assert.match(html, /data-tone="ok">live</);
    assert.match(
      html,
      />Answer of this host about commit abcdef1, as of the synced commit 9a8b7c6\.</,
    );
    assert.match(html, /data-ask="back"/);
  });

  test('several hosts name this one and say the others are not asked', () => {
    const html = answer(status('applied'), { host: 'alpha', several: true });
    assert.match(
      html,
      />Answer of alpha about commit abcdef1, as of the synced commit 9a8b7c6\. Other hosts are not asked from here; open their skipper\.</,
    );
  });

  test('failed: the error and the reason, escaped', () => {
    const html = answer(
      status('failed', [
        { stack: '<b>', state: 'failed', error: 'no <image> & more' },
        { stack: 'web', state: 'queued', reason: '<paused>' },
      ]),
      { host: '<h>' },
    );
    assert.match(html, /no &lt;image&gt; &amp; more/);
    assert.match(html, /&lt;paused&gt;/);
    assert.match(html, /&lt;b&gt;/);
    assert.match(html, /Answer of &lt;h&gt; about/);
    assert.doesNotMatch(html, /<image>|<paused>|<b>|<h>/);
  });

  test('a run phase such as _nixos is plain text: it has no stack to open', () => {
    const html = answer(
      status('applied', [
        { stack: '_nixos', state: 'applied' },
        { stack: 'web', state: 'applied' },
      ]),
    );
    assert.match(html, /<span class="pi-name">_nixos<\/span>/);
    assert.doesNotMatch(html, /data-ask="open" data-stack="_nixos"/);
    assert.match(html, /data-ask="open" data-stack="web"/);
  });

  test('unknown: why and todo', () => {
    const html = answer(status('unknown'));
    assert.match(html, />skipper does not know this commit\.</);
    assert.match(html, /nor one before it/);
    assert.match(
      html,
      />Check that the commit is on the branch skipper follows, then ask again\.</,
    );
  });

  test('an error offers Try again, except a 400', () => {
    const html = view({ state: 'error', code: 503 });
    assert.match(html, /skipper did not answer\. Try again\./);
    assert.match(html, /data-ask="retry"/);
    assert.match(html, /data-ask="back"/);
    const bad = view({ state: 'error', code: 400 });
    assert.match(bad, /is not one commit/);
    assert.doesNotMatch(bad, /data-ask="retry"/);
  });
});

describe('whatsNewView', () => {
  const point = (title) => ({ title, text: `About ${title}`, place: 'Stacks > a stack' });
  const release = (version, ...titles) => ({ version, points: titles.map(point) });
  const count = (html, re) => (html.match(re) || []).length;

  test('one release: its version is the title, no heading, no line below', () => {
    const only = release('0.47.0', 'A.', 'B.');
    const v = r.whatsNewView({ releases: [only], history: [only] }, false);
    assert.equal(v.title, 'What’s new in v0.47.0');
    assert.equal(v.sub, '');
    assert.equal(count(v.html, /<h3/g), 0);
    assert.equal(count(v.html, /<li>/g), 2);
    assert.match(
      v.html,
      /<li><strong>A\.<\/strong>About A\.<span class="wn-where">Where: Stacks &gt; a stack<\/span><\/li>/,
    );
    assert.doesNotMatch(v.html, /data-whatsnew-all/);
  });

  test('several releases: one heading each, in the order given', () => {
    const releases = [release('0.100.0', 'A.'), release('0.99.0', 'B.')];
    const v = r.whatsNewView({ releases, history: releases }, false);
    assert.equal(v.title, 'What’s new in skipper-cd');
    assert.equal(v.sub, 'Since your last visit, newest version first');
    assert.deepEqual(v.html.match(/<h3 class="wn-ver">[^<]*/g), [
      '<h3 class="wn-ver">v0.100.0',
      '<h3 class="wn-ver">v0.99.0',
    ]);
  });

  test('offers everything when a point or an older version was left out', () => {
    const cut = release('0.48.0', 'A.', 'B.', 'C.');
    const full = release('0.48.0', 'A.', 'B.', 'C.', 'D.');
    for (const history of [[full], [cut, release('0.47.0', 'E.')]]) {
      const v = r.whatsNewView({ releases: [cut], history }, false);
      assert.match(v.html, /data-whatsnew-all[^>]*><span class="btn-lbl">Show everything</);
    }
  });

  test('the full list shows every point of every version and offers nothing more', () => {
    const history = [release('0.48.0', 'A.', 'B.', 'C.', 'D.')];
    const v = r.whatsNewView({ releases: [release('0.48.0', 'A.')], history }, true);
    assert.equal(v.title, 'What’s new in skipper-cd');
    assert.equal(v.sub, 'Newest version first');
    assert.equal(count(v.html, /<li>/g), 4);
    assert.match(v.html, /<h3 class="wn-ver">v0\.48\.0</);
    assert.doesNotMatch(v.html, /data-whatsnew-all/);
  });

  test('without any release the full list says so', () => {
    const v = r.whatsNewView({ releases: [], history: [] }, true);
    assert.equal(v.title, 'What’s new in skipper-cd');
    assert.equal(v.sub, '');
    assert.match(v.html, /class="empty"/);
    assert.match(v.html, /This build has no release text\./);
  });

  test('before the answer it is loading', () => {
    const v = r.whatsNewView(null, false);
    assert.equal(v.title, 'What’s new in skipper-cd');
    assert.equal(v.sub, '');
    assert.match(v.html, /Loading what’s new…/);
  });

  test('escapes the text', () => {
    const v = r.whatsNewView(
      { releases: [], history: [{ version: '0.47.0', points: [point('a < b')] }] },
      true,
    );
    assert.match(v.html, /<strong>a &lt; b<\/strong>About a &lt; b</);
  });
});
