// ui-preview — boot a seeded skipper-cd instance (stub docker, local origin, every UI state) for
// eyeballing the web UI (`make ui-preview`). Needs only Node, git and Go.
// A deliberate dependency-free twin of e2e/ui/fixtures/harness.ts; the `-validate` call keeps its config honest.
import { spawn, execFileSync } from 'node:child_process';
import { createServer } from 'node:net';
import { createServer as createHttpServer } from 'node:http';
import { createHmac } from 'node:crypto';
import { mkdtempSync, mkdirSync, writeFileSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { setTimeout as sleep } from 'node:timers/promises';

const repoRoot = join(dirname(fileURLToPath(import.meta.url)), '..');
let PORT = Number(process.env.PORT || 3000);
// --smoke: seed, assert, exit. CI's only boot test with a full-featured config.
const SMOKE = process.argv.includes('--smoke');
const SECRET = 'ui-preview-secret';
// Happy-path image-delta demos, then the stacks that make every failure badge reachable.
const stacks = ['immich', 'nextcloud', 'paperless', 'gitea'];
const failureStacks = ['vaultwarden', 'wiki', 'backup', 'monitoring', 'syncthing'];

// Stub docker: succeeds at everything and answers the reads (health poller ADR-0069, orphans ADR-0036,
// app links ADR-0041) from seeded files. Subcommands nest under a `compose` check because
// `*" compose "*" ps "*` would miss the adjacent "compose ps" (the overlapping-space trap).
const stubDocker = `#!/bin/sh
case " $* " in
  *" compose "*)
    case " $* " in
      *" up "*)
        # Logged so the seeding can tell when self-heal's redeploy has run.
        basename "$(pwd)" >> "$STUB_FAIL_DIR/../ups.log"
        # A file named after the stack fails its up; content "once" is consumed so the rollback's up succeeds.
        f="$STUB_FAIL_DIR/$(basename "$(pwd)")"
        if [ -f "$f" ]; then
          [ "$(cat "$f")" = "once" ] && rm -f "$f"
          echo "Error response from daemon: driver failed programming external connectivity" >&2
          exit 1
        fi
        exit 0 ;;
      *" logs "*)
        svc="$(basename "$(pwd)")"
        # A single-service read passes --no-log-prefix.
        pfx="\${svc}-1  | "
        case " $* " in *" --no-log-prefix "*) pfx="" ;; esac
        ts() { date -u +%Y-%m-%dT%H:%M:%SZ; }
        echo "\${pfx}$(ts) starting \${svc} service"
        echo "\${pfx}$(ts) \${svc} listening on :8080"
        echo "\${pfx}$(ts) WARN slow upstream response 812ms"
        echo "\${pfx}$(ts) GET /api/health 200 3ms"
        case " $* " in
          *" --follow "*)
            i=0
            while :; do
              i=$((i+1))
              echo "\${pfx}$(ts) GET /api/health 200 \${i}ms"
              sleep 1
            done ;;
        esac
        exit 0 ;;
      *" images "*)
        # Second half of the running-image read (ADR-0053).
        f="$STUB_PS_DIR/$(basename "$(pwd)")-images.json"
        [ -f "$f" ] && cat "$f"
        exit 0 ;;
      *" ps --all --format json "*)
        # Readiness wait (ADR-0072): no output reads as ready, so seeded unhealthy rows still deploy.
        exit 0 ;;
      *" ps "*)
        f="$STUB_PS_DIR/$(basename "$(pwd)").json"
        [ -f "$f" ] && cat "$f"
        exit 0 ;;
    esac
    exit 0 ;;
  *" label=com.docker.compose.project.working_dir "*)
    cat "$STUB_PS_DIR"/health-*.tsv 2>/dev/null | awk -F'\\t' -v OFS='\\t' '{ n = $4; sub("^/", "", n); print $1, $8, $2, $3, n }'
    exit 0 ;;
  *" inspect --format {{.ID}}"*)
    cat "$STUB_PS_DIR"/health-*.tsv 2>/dev/null | awk -F'\\t' -v OFS='\\t' '{ print $1, $2, $3, $4, $5, $6, $7, "", "", "no", 0, 0, "" }'
    exit 0 ;;
  *" volume "*)
    [ -f "$STUB_PS_DIR/volumes.txt" ] && cat "$STUB_PS_DIR/volumes.txt"
    exit 0 ;;
  *" image inspect "*)
    # Local RepoDigests for the update check (ADR-0054); one glob to dodge the overlapping-space trap.
    for last; do :; done
    f="$STUB_PS_DIR/rd-$(printf %s "$last" | tr '/:' '__').json"
    if [ -f "$f" ]; then cat "$f"; else echo '[]'; fi
    exit 0 ;;
  *" inspect "*)
    shift 3 2>/dev/null # drop "inspect" "--format" "{{json .Config.Labels}}"
    for id in "$@"; do
      f="$STUB_PS_DIR/labels-$id.json"
      # One line per container, like real docker inspect; the seeded files lack a newline.
      if [ -f "$f" ]; then cat "$f"; echo; else echo null; fi
    done
    exit 0 ;;
  *" ps "*)
    case " $* " in
      *" -a "*)
        [ -f "$STUB_PS_DIR/orphans.txt" ] && cat "$STUB_PS_DIR/orphans.txt"
        ;;
      *)
        [ -f "$STUB_PS_DIR/applink-ps.txt" ] && cat "$STUB_PS_DIR/applink-ps.txt"
        ;;
    esac
    exit 0 ;;
esac
exit 0
`;

function git(dir, ...args) {
  execFileSync('git', ['-C', dir, '-c', 'user.name=preview', '-c', 'user.email=preview@localhost', ...args], {
    stdio: 'pipe',
  });
}
async function freePort() {
  const srv = createServer();
  await new Promise((r) => srv.listen(0, '127.0.0.1', r));
  const p = srv.address().port;
  await new Promise((r) => srv.close(r));
  return p;
}
async function webhook() {
  const body = JSON.stringify({ ref: 'refs/heads/main' });
  const sig = createHmac('sha256', SECRET).update(body).digest('hex');
  const resp = await fetch(`http://127.0.0.1:${PORT}/webhook`, {
    method: 'POST',
    headers: { 'X-Gitea-Signature': sig },
    body,
  });
  return resp.status;
}
// settled waits until a stack has `want` terminal audit records (ADR-0033); a fixed sleep was outrun by hooks.
async function settled(stack, want) {
  for (let i = 0; i < 300; i++) {
    try {
      const recs = await (await fetch(`http://127.0.0.1:${PORT}/api/audit?stack=${stack}`)).json();
      if (recs?.length >= (want ?? 1)) return;
    } catch {}
    await sleep(200);
  }
  console.error(`[ui-preview] warning: ${stack} did not settle in time; seeding continues`);
}
// repeated waits for the newest record's repeat_count, since a repeat adds no record (ADR-0056).
async function repeated(stack, want) {
  for (let i = 0; i < 300; i++) {
    try {
      const recs = await (await fetch(`http://127.0.0.1:${PORT}/api/audit?stack=${stack}`)).json();
      if ((recs?.[0]?.repeat_count ?? 0) >= want) return;
    } catch {}
    await sleep(200);
  }
  console.error(`[ui-preview] warning: ${stack} did not reach ×${want} in time; seeding continues`);
}
// sseEvents yields each frame of an SSE body as { event, data }.
async function* sseEvents(body) {
  const decoder = new TextDecoder();
  let buf = '';
  for await (const chunk of body) {
    buf += decoder.decode(chunk, { stream: true });
    for (let end; (end = buf.indexOf('\n\n')) >= 0; buf = buf.slice(end + 2)) {
      const frame = buf.slice(0, end);
      const event = frame.match(/^event: (.*)$/m)?.[1];
      if (event) yield { event, data: frame.match(/^data: (.*)$/m)?.[1] };
    }
  }
}
async function healthy() {
  try {
    return (await fetch(`http://127.0.0.1:${PORT}/healthz`)).status === 200;
  } catch {
    return false;
  }
}

const base = mkdtempSync(join(tmpdir(), 'skipper-ui-preview-'));
const origin = join(base, 'origin');
const repoDir = join(base, 'state', 'repo');
const healthDir = join(base, 'health');
const failDir = join(base, 'fail');
const stubDir = join(base, 'bin');
const bin = join(base, 'skipper');
for (const d of [join(base, 'state'), healthDir, failDir, stubDir]) mkdirSync(d, { recursive: true });
writeFileSync(join(stubDir, 'docker'), stubDocker, { mode: 0o755 });

function cleanup() {
  try {
    proc?.kill('SIGKILL');
  } catch {}
  try {
    peerServer?.close();
  } catch {}
  try {
    registryServer?.close();
  } catch {}
  rmSync(base, { recursive: true, force: true });
}
// 'exit' also covers an uncaught error or a crash before any explicit cleanup.
process.on('exit', cleanup);
process.on('SIGHUP', () => process.exit(0));
process.on('SIGINT', () => {
  cleanup();
  process.exit(0);
});
process.on('SIGTERM', () => {
  cleanup();
  process.exit(0);
});

// Stamped like a release so the header renders a version · commit identity.
console.error('[ui-preview] building skipper from the current checkout…');
const commit = execFileSync('git', ['-C', repoRoot, 'rev-parse', '--short', 'HEAD'], { encoding: 'utf8' }).trim();
execFileSync(
  'go',
  ['build', '-buildvcs=false', '-ldflags', `-X main.version=preview -X main.commit=${commit}`, '-o', bin, './cmd/skipper'],
  { cwd: repoRoot, stdio: 'inherit' },
);

// Registry stub for the update check (ADR-0054): gitea has a newer tag, nextcloud's tag was rebuilt.
// Loopback registries are plain HTTP; every other registry is unreachable via the refused proxy.
const NEXTCLOUD_REG_DIGEST = 'sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee';
const regTags = {
  'gitea/gitea': ['1.21.0', '1.22.3', '1.22.6', 'latest'],
  nextcloud: ['30.0.1', '30.0.2'],
};
const registryServer = createHttpServer((req, res) => {
  const tagsMatch = req.url.match(/^\/v2\/(.+)\/tags\/list/);
  const manifestMatch = req.url.match(/^\/v2\/(.+)\/manifests\//);
  if (tagsMatch && regTags[tagsMatch[1]]) {
    res.setHeader('Content-Type', 'application/json');
    return void res.end(JSON.stringify({ tags: regTags[tagsMatch[1]] }));
  }
  if (manifestMatch && regTags[manifestMatch[1]]) {
    res.setHeader('Docker-Content-Digest', NEXTCLOUD_REG_DIGEST);
    res.statusCode = 200;
    return void res.end();
  }
  res.statusCode = 404;
  res.end('{}');
});
const regPort = await freePort();
await new Promise((r) => registryServer.listen(regPort, '127.0.0.1', r));
const regHost = `127.0.0.1:${regPort}`;

git(base, 'init', '-b', 'main', origin);
const icon = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="#7aa2f7"><rect width="24" height="24" rx="5"/></svg>';
// Realistic multi-service shapes so the per-service image delta has meaningful labels.
const composeYaml = (services) =>
  'services:\n' + services.map(([svc, image]) => `  ${svc}:\n    image: ${image}\n`).join('');
// Digest-pinned so a later same-tag rebuild moves only the digest.
const PAPERLESS_DIGEST_OLD = 'sha256:1111111111111111111111111111111111111111111111111111111111111111';
const initCompose = {
  immich: composeYaml([
    ['immich-server', 'ghcr.io/immich-app/immich-server:v1.118.0'],
    ['machine-learning', 'ghcr.io/immich-app/immich-machine-learning:v1.118.0'],
    ['redis', 'redis:7.2'],
    ['database', 'ghcr.io/tensorchord/pgvecto-rs:pg16-v0.3.0'],
  ]),
  nextcloud: composeYaml([
    ['app', `${regHost}/nextcloud:30.0.1`],
    ['db', 'postgres:16'],
    ['redis', 'redis:7.2'],
  ]),
  paperless: composeYaml([
    ['webserver', `ghcr.io/paperless-ngx/paperless-ngx:2.13.0@${PAPERLESS_DIGEST_OLD}`],
    ['broker', 'redis:7.2'],
    ['db', 'postgres:16'],
  ]),
  gitea: composeYaml([
    ['server', `${regHost}/gitea/gitea:1.22.3`],
    ['db', 'postgres:16'],
  ]),
};
for (const n of stacks) {
  mkdirSync(join(origin, n), { recursive: true });
  writeFileSync(join(origin, n, 'docker-compose.yml'), initCompose[n]);
  writeFileSync(join(origin, n, 'icon.svg'), icon);
}
// Failure demos: plain composes; their overrides and pushes below make them interesting.
for (const n of failureStacks) {
  mkdirSync(join(origin, n), { recursive: true });
  writeFileSync(join(origin, n, 'docker-compose.yml'), composeYaml([['app', `${n}:1.0.0`]]));
  writeFileSync(join(origin, n, 'icon.svg'), icon);
}
// Parked via disabled: true below, so the roster shows a disabled row.
mkdirSync(join(origin, 'experiments'), { recursive: true });
writeFileSync(join(origin, 'experiments', 'docker-compose.yml'), composeYaml([['app', 'alpine:3.20']]));
writeFileSync(join(origin, 'experiments', 'icon.svg'), icon);
git(origin, 'add', '.');
git(origin, 'commit', '-m', 'initial');

// Multi-host fan-in (ADR-0048): a stub peer serving the read API, plus a dead-port peer for the offline path.
const peerAudit = (stack, minsAgo, status, files) => ({
  stack,
  timestamp: new Date(Date.now() - minsAgo * 60000).toISOString(),
  status,
  duration_ms: 1500 + minsAgo * 20,
  changed_files: files,
  commit_sha: 'abc' + minsAgo,
});
const peerRoster = (name, status, minsAgo) => ({
  name,
  disabled: false,
  last_status: status,
  last_at: status ? new Date(Date.now() - minsAgo * 60000).toISOString() : undefined,
  last_commit: status ? 'def' + minsAgo + '0abc' : undefined,
});
const peerBData = {
  snapshot: {
    stacks: {
      roster: [
        peerRoster('gitea', 'success', 2),
        peerRoster('postgres', 'failed', 15),
        peerRoster('cache', 'success', 18),
        peerRoster('worker', '', 0), // discovered but never deployed
      ],
      disabled: [],
      // A different forge than the primary's, on purpose.
      repo_web_url: 'https://forge.host-b.example/ops/deploy',
      // Its gitea lags further behind than the primary's (ADR-0054).
      updates: {
        stacks: { gitea: { gitea: { running: '1.22.1', latest: '1.22.6' } } },
        checked_at: new Date(Date.now() - 8 * 60000).toISOString(),
      },
    },
    // Fanned in so peer rows match the primary's containers and app links (ADR-0048).
    health: {
      stacks: {
        // Running images too, so peer rows get a version cell.
        gitea: { status: 'healthy', services: [{ name: 'gitea', image: 'gitea/gitea:1.22.1', state: 'running', status: 'healthy' }] },
        postgres: { status: 'unhealthy', services: [{ name: 'db', image: 'postgres:16', state: 'restarting', status: 'unhealthy' }] },
        cache: { status: 'healthy', services: [{ name: 'redis', image: 'redis:7.2', state: 'running', status: 'healthy' }] },
      },
    },
    healthwatch: {
      stacks: {
        postgres: {
          db: [
            { status: 'unhealthy', since: new Date(Date.now() - 4 * 60000).toISOString() },
            { status: 'healthy', since: new Date(Date.now() - 30 * 60000).toISOString() },
          ],
        },
      },
    },
    app_links: { stacks: { gitea: ['gitea.host-b.lan'] } },
  },
  audit: [
    peerAudit('web', 2, 'success', 1),
    peerAudit('api', 9, 'rolled_back', 2),
    peerAudit('cache', 18, 'success', 1),
    peerAudit('worker', 40, 'failed', 3),
  ],
};
// Canned SSE log frames per stack/service for the primary's peer-logs proxy (ADR-0048).
const peerLogs = {
  'gitea/gitea': ['2026-07-23T09:59:58Z Server listening on :3000', '2026-07-23T10:00:02Z Repository indexer ready'],
  'postgres/db': ['2026-07-23T09:59:55Z database system is ready to accept connections', '2026-07-23T10:00:07Z checkpoint complete'],
  'cache/redis': ['2026-07-23T09:59:59Z Ready to accept connections tcp'],
};
const peerServer = createHttpServer((req, res) => {
  const url = req.url.split('?')[0];
  const logMatch = url.match(/^\/api\/container-logs\/(.+)$/);
  if (logMatch) {
    const lines = peerLogs[decodeURIComponent(logMatch[1])];
    if (!lines) { res.statusCode = 404; return void res.end('{}'); }
    res.setHeader('Content-Type', 'text/event-stream');
    res.setHeader('Cache-Control', 'no-cache');
    res.writeHead(200);
    for (const ln of lines) res.write(`data: ${ln}\n\n`);
    return; // hold open (a real follow); drops when the client disconnects
  }
  res.setHeader('Content-Type', 'application/json');
  if (url === '/api/v1/snapshot') return void res.end(JSON.stringify(peerBData.snapshot));
  if (url === '/api/audit') return void res.end(JSON.stringify(peerBData.audit));
  res.statusCode = 404;
  res.end('{}');
});
const peerPort = await freePort();
await new Promise((r) => peerServer.listen(peerPort, '127.0.0.1', r));
const deadPeerPort = await freePort(); // nothing listens here → host-c is unreachable

// A smoke run must not collide with an open preview on the fixed port.
if (SMOKE && !process.env.PORT) PORT = await freePort();

const metricsPort = await freePort();
const cfg =
  `repo_url: ${JSON.stringify(origin)}\n` +
  `repo_dir: ${JSON.stringify(repoDir)}\n` +
  // A local clone has no derivable forge URL.
  `repo_web_url: "https://forge.host-a.example/ops/deploy"\n` +
  // stacks_base_dir omitted: stacks live at the repo root.
  `branch: main\n` +
  `webhook_secret: ${JSON.stringify(SECRET)}\n` +
  `port: ${PORT}\n` +
  `metrics_port: ${metricsPort}\n` +
  // Multi-host fan-in (ADR-0048).
  `host_name: host-a\n` +
  `peers:\n` +
  `  - name: host-b\n    url: ${JSON.stringify(`http://127.0.0.1:${peerPort}`)}\n` +
  `  - name: host-c\n    url: ${JSON.stringify(`http://127.0.0.1:${deadPeerPort}`)}\n` +
  `ui_enabled: true\n` +
  `ui_theme_switcher: true\n` +
  `runtime_health_poll_interval_seconds: 3\n` +
  `health_watch:\n  debounce_polls: 1\n` +
  // Self-heal (ADR-0029): global because only the global flag starts the poller under discovery;
  // the health demos opt out so it heals syncthing once (long cooldown).
  `self_heal: true\nself_heal_min_unhealthy_polls: 2\nself_heal_cooldown_seconds: 3600\n` +
  `command_timeout_seconds: 120\n` +
  // Reconcile off: a tick would resolve the seeded failure states into an all-green board.
  `reconcile_interval_seconds: 0\n` +
  // Dead source_url keeps icon fetches offline; committed icon.svg files still resolve.
  `icons:\n  cache_dir: ${JSON.stringify(join(base, 'icons'))}\n  source_url: "http://127.0.0.1:1"\n` +
  // Stack discovery (ADR-0034) with per-stack overrides (ADR-0043).
  `stack_discovery: true\n` +
  `stacks:\n` +
  // The health demos opt out of self-heal, which would otherwise erase their pills.
  `  - name: nextcloud\n    self_heal: false\n` +
  `    deploy_health_check:\n      timeout_seconds: 1\n` +
  `    hooks:\n      pre_deploy:\n        - "echo backing up nextcloud database"\n      post_deploy:\n        - "echo occ upgrade complete"\n` +
  `  - name: gitea\n    self_heal: false\n` +
  `  - name: paperless\n    self_heal: false\n    update_check: false\n` +
  `  - name: immich\n    update_check: false\n` +
  `    hooks:\n      pre_deploy:\n        - "echo pausing backups"\n        - "sleep 4"\n      post_deploy:\n        - "echo verifying immich"\n` +
  // vaultwarden → rolled_back, wiki (rollback off, ADR-0050) → failed, backup → blocked behind vaultwarden.
  `  - name: backup\n    depends_on: ["vaultwarden"]\n    update_check: false\n` +
  `  - name: wiki\n    rollback: false\n    update_check: false\n` +
  `  - name: vaultwarden\n    update_check: false\n` +
  `  - name: monitoring\n    update_check: false\n` +
  `  - name: syncthing\n    update_check: false\n` +
  `  - name: experiments\n    disabled: true\n`;
const cfgPath = join(base, 'skipper.yml');
writeFileSync(cfgPath, cfg);

// A renamed key once broke this hand-written config silently for two releases.
try {
  execFileSync(bin, ['-config', cfgPath, '-validate'], { stdio: 'pipe' });
} catch (err) {
  console.error('[ui-preview] the seeded config is not valid for this build:\n');
  console.error(String(err.stdout ?? '').trim() || String(err.stderr ?? '').trim());
  cleanup();
  process.exit(1);
}

// Health variety: nextcloud and gitea deployed yet unhealthy (ADR-0027), paperless stopped.
// Kept mutable because the version delta comes from what containers report (ADR-0053).
const running = {};
// writeHealth seeds both the `compose ps` JSON and the poller's container table.
const writeHealth = (n) => {
  writeFileSync(join(healthDir, `${n}.json`), JSON.stringify(running[n]));
  const table = running[n].map((s, i) =>
    [`${n}-${i}`, join(repoDir, n), s.Service, `/${s.Name ?? ''}`, s.State, s.Health ?? '', s.ExitCode ?? 0, s.Image ?? ''].join('\t') + '\n');
  writeFileSync(join(healthDir, `health-${n}.tsv`), table.join(''));
};
const setHealth = (n, svcs) => {
  running[n] = svcs;
  writeHealth(n);
};
// moveRunning sets what the containers report once the next push has deployed.
const moveRunning = (n, images) => {
  for (const svc of running[n]) {
    if (images[svc.Service]) svc.Image = images[svc.Service];
  }
  writeHealth(n);
};
setHealth('immich', [
  { Service: 'immich-server', Name: 'immich-server-1', Image: 'ghcr.io/immich-app/immich-server:v1.118.0', State: 'running', Health: 'healthy' },
  { Service: 'machine-learning', Name: 'immich-machine-learning-1', Image: 'ghcr.io/immich-app/immich-machine-learning:v1.118.0', State: 'running', Health: 'healthy' },
  { Service: 'redis', Name: 'immich-redis-1', Image: 'redis:7.2', State: 'running', Health: 'healthy' },
  { Service: 'database', Name: 'immich-database-1', Image: 'ghcr.io/tensorchord/pgvecto-rs:pg16-v0.3.0', State: 'running', Health: 'healthy' },
]);
setHealth('nextcloud', [
  { Service: 'app', Name: 'nextcloud-app-1', Image: `${regHost}/nextcloud:30.0.1`, State: 'running', Health: 'healthy' },
  { Service: 'db', Name: 'nextcloud-db-1', Image: 'postgres:16', State: 'restarting', Health: 'unhealthy' },
  { Service: 'redis', Name: 'nextcloud-redis-1', Image: 'redis:7.2', State: 'running', Health: 'healthy' },
]);
setHealth('paperless', [
  {
    Service: 'webserver',
    Name: 'paperless-webserver-1',
    Image: `ghcr.io/paperless-ngx/paperless-ngx:2.13.0@${PAPERLESS_DIGEST_OLD}`,
    State: 'exited',
    ExitCode: 0,
  },
]);
// syncthing starts degraded so self-heal has something to act on.
for (const n of ['vaultwarden', 'wiki', 'backup', 'monitoring']) {
  setHealth(n, [
    { Service: 'app', Name: `${n}-app-1`, Image: `${n}:1.0.0`, State: 'running', Health: 'healthy' },
  ]);
}
setHealth('syncthing', [
  { Service: 'app', Name: 'syncthing-app-1', Image: 'syncthing:1.0.0', State: 'restarting', Health: 'unhealthy' },
]);
setHealth('gitea', [
  { Service: 'server', Name: 'gitea-server-1', Image: `${regHost}/gitea/gitea:1.22.3`, State: 'restarting', Health: 'unhealthy' },
  { Service: 'db', Name: 'gitea-db-1', Image: 'postgres:16', State: 'running', Health: 'healthy' },
]);

// Update-check data (ADR-0054); nextcloud's local digest differs from the registry's, so it reads rebuilt.
const NEXTCLOUD_IMAGE_ID = '62e4f8f3faf2';
writeFileSync(
  join(healthDir, 'gitea-images.json'),
  JSON.stringify([
    { ContainerName: 'gitea-server-1', ID: 'sha256:40c2d6f1d8f0aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' },
    { ContainerName: 'gitea-db-1', ID: 'sha256:51d3e7f2e9f1bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb' },
  ]),
);
writeFileSync(
  join(healthDir, 'nextcloud-images.json'),
  JSON.stringify([
    { ContainerName: 'nextcloud-app-1', ID: `sha256:${NEXTCLOUD_IMAGE_ID}${'c'.repeat(52)}` },
  ]),
);
writeFileSync(
  join(healthDir, `rd-${NEXTCLOUD_IMAGE_ID}.json`),
  JSON.stringify([`${regHost}/nextcloud@sha256:1010101010101010101010101010101010101010101010101010101010101010`]),
);

// Orphans listing (psColumns order): managed stacks, a removed one still running, and an unmanaged project.
const compose = (dir) => join(dir, 'docker-compose.yml');
const orphanRow = (proj, dir, name, svc, image, state, status, ports) =>
  [proj, dir, compose(dir), name, svc, image, state, status, ports].join('\t');
writeFileSync(
  join(healthDir, 'orphans.txt'),
  [
    ...stacks.map((n) => orphanRow(n, join(repoDir, n), `${n}-1`, n, 'nginx:1.25', 'running', 'Up 4 minutes', '')),
    orphanRow('legacy-cache', join(repoDir, 'legacy-cache'), 'legacy-cache-redis-1', 'redis', 'redis:7', 'running', 'Up 5 days', '0.0.0.0:6379->6379/tcp'),
    orphanRow('legacy-cache', join(repoDir, 'legacy-cache'), 'legacy-cache-worker-1', 'worker', 'redis:7', 'exited', 'Exited (0) 2 days ago', ''),
    orphanRow('portainer', '/opt/portainer', 'portainer', 'portainer', 'portainer/portainer-ce:2.19', 'running', 'Up 3 weeks', '0.0.0.0:9000->9000/tcp'),
  ].join('\n') + '\n',
);

// Named volumes for the orphan data-safety note.
writeFileSync(
  join(healthDir, 'volumes.txt'),
  ['legacy-cache\tlegacy-cache_redis-data', 'legacy-cache\tlegacy-cache_backups', 'nextcloud\tnextcloud_data'].join('\n') + '\n',
);

// App links (ADR-0041): one host for nextcloud (a link), two for immich (a popover).
writeFileSync(
  join(healthDir, 'applink-ps.txt'),
  [`nextcloud-c1\t${join(repoDir, 'nextcloud')}`, `immich-c1\t${join(repoDir, 'immich')}`].join('\n') + '\n',
);
writeFileSync(
  join(healthDir, 'labels-nextcloud-c1.json'),
  JSON.stringify({ 'traefik.enable': 'true', 'traefik.http.routers.nextcloud.rule': 'Host(`cloud.example.com`)' }),
);
writeFileSync(
  join(healthDir, 'labels-immich-c1.json'),
  JSON.stringify({
    'traefik.enable': 'true',
    'traefik.http.routers.immich.rule': 'Host(`photos.example.com`,`immich-internal.example.com`)',
  }),
);

// Offline: non-loopback requests (Docker Hub) fail at once — see docs/dev/ui-preview.md.
const refused = 'http://127.0.0.1:1';
const offline = { HTTPS_PROXY: refused, HTTP_PROXY: refused, NO_PROXY: '', no_proxy: '' };
const proc = spawn(bin, ['-config', cfgPath], {
  env: { ...process.env, ...offline, PATH: `${stubDir}:${process.env.PATH}`, STUB_PS_DIR: healthDir, STUB_FAIL_DIR: failDir },
  stdio: ['ignore', 'inherit', 'inherit'],
});
proc.on('exit', (code) => {
  if (code) {
    console.error(`[ui-preview] skipper exited with code ${code}`);
    cleanup();
    process.exit(code);
  }
});

for (let i = 0; i < 150 && !(await healthy()); i++) await sleep(200);
if (!(await healthy())) {
  console.error('[ui-preview] skipper did not become healthy');
  cleanup();
  process.exit(1);
}
console.error('[ui-preview] healthy — seeding deploys…');
// healthz answers before the startup run settles; a push mid-run would erase the next bump's delta.
for (const n of [...stacks, ...failureStacks]) await settled(n, 1);


// Each push shows a different image-delta case. nextcloud: a single-service tag bump.
writeFileSync(
  join(origin, 'nextcloud', 'docker-compose.yml'),
  composeYaml([
    ['app', `${regHost}/nextcloud:30.0.2`],
    ['db', 'postgres:16'],
    ['redis', 'redis:7.2'],
  ]),
);
git(origin, 'commit', '-am', 'feat(nextcloud): bump app to 30.0.2');
moveRunning('nextcloud', { app: `${regHost}/nextcloud:30.0.2` });
await webhook();
await settled('nextcloud', 2);
// immich: two commits in one deploy, four services → three chips + "+1 more".
writeFileSync(
  join(origin, 'immich', 'docker-compose.yml'),
  composeYaml([
    ['immich-server', 'ghcr.io/immich-app/immich-server:v1.119.0'],
    ['machine-learning', 'ghcr.io/immich-app/immich-machine-learning:v1.118.0'],
    ['redis', 'redis:7.2'],
    ['database', 'ghcr.io/tensorchord/pgvecto-rs:pg16-v0.3.0'],
  ]),
);
git(origin, 'commit', '-am', 'feat(immich): bump server to v1.119.0');
writeFileSync(
  join(origin, 'immich', 'docker-compose.yml'),
  composeYaml([
    ['immich-server', 'ghcr.io/immich-app/immich-server:v1.119.0'],
    ['machine-learning', 'ghcr.io/immich-app/immich-machine-learning:v1.119.0'],
    ['redis', 'redis:7.4'],
    ['database', 'ghcr.io/tensorchord/pgvecto-rs:pg16-v0.4.0'],
  ]),
);
git(origin, 'commit', '-am', 'chore(immich): bump ml, redis, database');
moveRunning('immich', {
  'immich-server': 'ghcr.io/immich-app/immich-server:v1.119.0',
  'machine-learning': 'ghcr.io/immich-app/immich-machine-learning:v1.119.0',
  redis: 'redis:7.4',
  database: 'ghcr.io/tensorchord/pgvecto-rs:pg16-v0.4.0',
});
await webhook();
await settled('immich', 2);
// paperless: a same-tag rebuild, only the digest moves.
const PAPERLESS_DIGEST_NEW = 'sha256:2222222222222222222222222222222222222222222222222222222222222222';
writeFileSync(
  join(origin, 'paperless', 'docker-compose.yml'),
  composeYaml([
    ['webserver', `ghcr.io/paperless-ngx/paperless-ngx:2.13.0@${PAPERLESS_DIGEST_NEW}`],
    ['broker', 'redis:7.2'],
    ['db', 'postgres:16'],
  ]),
);
git(origin, 'commit', '-am', 'chore(paperless): rebuild webserver (digest bump, same tag)');
moveRunning('paperless', { webserver: `ghcr.io/paperless-ngx/paperless-ngx:2.13.0@${PAPERLESS_DIGEST_NEW}` });
await webhook();
await settled('paperless', 2);

// nextcloud again: no new image, so the Changes column names the container the change reached.
writeFileSync(
  join(origin, 'nextcloud', 'docker-compose.yml'),
  composeYaml([
    ['app', `${regHost}/nextcloud:30.0.2`],
    ['db', 'postgres:16'],
    ['redis', 'redis:7.2'],
  ]).replace(
    '  db:\n    image: postgres:16\n',
    '  db:\n    image: postgres:16\n    environment:\n      - POSTGRES_MAX_CONNECTIONS=200\n      - POSTGRES_SHARED_BUFFERS=512MB\n',
  ),
);
git(origin, 'commit', '-am', 'feat(nextcloud): tune postgres connections and buffers');
await webhook();
await settled('nextcloud', 3);

// gitea: a run of plain converges for the deploy-history fold (auditRowsHTML).
const GITEA_ROUTINE_CONVERGES = 6;
for (let i = 1; i <= GITEA_ROUTINE_CONVERGES; i++) {
  writeFileSync(
    join(origin, 'gitea', 'docker-compose.yml'),
    composeYaml([[`server`, `${regHost}/gitea/gitea:1.22.3`], ['db', 'postgres:16']]) +
      `# routine converge ${i}\n`,
  );
  git(origin, 'commit', '-am', `chore(gitea): routine converge ${i}`);
  await webhook();
  await settled('gitea', 1 + i);
}

// legacy-cache leaves the set → a `removed` row (ADR-0036). Must run before the failure
// block, whose outcomes any later push would overwrite.
mkdirSync(join(origin, 'legacy-cache'), { recursive: true });
writeFileSync(
  join(origin, 'legacy-cache', 'docker-compose.yml'),
  composeYaml([
    ['redis', 'redis:7'],
    ['worker', 'redis:7'],
  ]),
);
git(origin, 'add', '.');
git(origin, 'commit', '-m', 'feat(legacy-cache): add the cache stack');
await webhook();
await settled('legacy-cache', 1);
rmSync(join(origin, 'legacy-cache'), { recursive: true, force: true });
git(origin, 'add', '-A', 'legacy-cache');
git(origin, 'commit', '-m', 'chore(legacy-cache): retire the cache stack');
await webhook();
await settled('legacy-cache', 2);

// Failure states come from one run, because a later run would redeploy a rolled-back stack successfully:
//   vaultwarden → rolled_back, wiki → failed ×N, backup → blocked, monitoring (paused) → queued.
await fetch(`http://127.0.0.1:${PORT}/api/autosync`, {
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ scope: 'stack', stack: 'monitoring', enabled: false }),
});
// wiki first and alone: three pushes give a counted repeat (ADR-0056) without redeploying vaultwarden.
writeFileSync(join(failDir, 'wiki'), 'always');
for (let i = 1; i <= 3; i++) {
  writeFileSync(
    join(origin, 'wiki', 'docker-compose.yml'),
    composeYaml([['app', 'wiki:1.1.0']]) + `# retry ${i}\n`,
  );
  git(origin, 'commit', '-am', `chore(wiki): retry the failing deploy (${i})`);
  await webhook();
  if (i === 1) await settled('wiki', 2);
  else await repeated('wiki', i);
}

writeFileSync(join(failDir, 'vaultwarden'), 'once');
for (const n of ['vaultwarden', 'wiki', 'backup', 'monitoring']) {
  writeFileSync(join(origin, n, 'docker-compose.yml'), composeYaml([['app', `${n}:1.1.0`]]));
}
git(origin, 'commit', '-am', 'chore: bump the vaultwarden, wiki, backup and monitoring images');
await webhook();
await settled('vaultwarden', 2);
await repeated('wiki', 4);

// A heal is reported only once healthy again (ADR-0029): wait for the heal's up, then recover.
for (let i = 0; i < 300; i++) {
  let ups = 0;
  try {
    ups = readFileSync(join(failDir, '..', 'ups.log'), 'utf8').split('\n').filter((l) => l === 'syncthing').length;
  } catch {}
  if (ups >= 2) break;
  await sleep(200);
}
setHealth('syncthing', [
  { Service: 'app', Name: 'syncthing-app-1', Image: 'syncthing:1.0.0', State: 'running', Health: 'healthy' },
]);
await settled('syncthing', 2);

if (SMOKE) {
  const fail = (msg) => {
    console.error(`[ui-preview] smoke: ${msg}`);
    cleanup();
    process.exit(1);
  };
  const get = async (path) => (await fetch(`http://127.0.0.1:${PORT}${path}`)).json();

  const roster = (await get('/api/v1/snapshot'))?.stacks?.roster ?? [];
  if (roster.length !== stacks.length + failureStacks.length + 1) {
    fail(`roster has ${roster.length} stacks, expected ${stacks.length + failureStacks.length + 1}`);
  }
  const outcomes = new Set(roster.map((e) => e.last_status).filter(Boolean));
  for (const want of ['success', 'rolled_back', 'failed', 'healed']) {
    if (!outcomes.has(want)) fail(`no stack ended up ${want} (got ${[...outcomes].join(', ')})`);
  }
  // One stream: the replayed history up to `synced`, then stacks states until both update markers land.
  const replayed = [];
  let updates = null;
  try {
    const stream = await fetch(`http://127.0.0.1:${PORT}/api/events`, { signal: AbortSignal.timeout(20_000) });
    let replaying = true;
    for await (const { event, data } of sseEvents(stream.body)) {
      if (event === 'synced') replaying = false;
      else if (replaying && event === 'deploy') replayed.push(JSON.parse(data));
      else if (!replaying && event === 'stacks') {
        updates = JSON.parse(data)?.updates?.stacks;
        if (updates?.gitea?.server?.latest && updates?.nextcloud?.app?.rebuilt) break;
      }
    }
  } catch (err) {
    if (err.name !== 'TimeoutError') throw err;
  }

  // An empty Changes cell is a silent failure (ADR-0053), so assert it.
  const bumped = replayed.find(
    (e) => e.stack === 'nextcloud' && e.image_changes?.some((c) => c.service === 'app' && c.new?.includes('30.0.2')),
  );
  if (!bumped) {
    const seen = replayed.filter((e) => e.stack === 'nextcloud').map((e) => e.image_changes ?? null);
    fail(`nextcloud's bump reports no app version change (nextcloud deltas: ${JSON.stringify(seen)})`);
  }

  // queued and blocked are not audit-recorded; check the pending registry.
  const reasons = ((await get('/api/queue'))?.pending ?? []).map((p) => p.reason);
  if (!reasons.some((r) => r.startsWith('blocked by'))) fail(`nothing is blocked (queue: ${reasons.join(', ')})`);
  if (!reasons.includes('stack')) fail(`nothing is paused per-stack (queue: ${reasons.join(', ')})`);

  // The registry update check (ADR-0054), read from the stream above.
  if (updates?.gitea?.server?.latest !== '1.22.6') fail(`gitea update marker missing (got ${JSON.stringify(updates?.gitea)})`);
  if (updates?.nextcloud?.app?.rebuilt !== true) fail(`nextcloud rebuilt marker missing (got ${JSON.stringify(updates?.nextcloud)})`);

  console.error(`[ui-preview] smoke OK — ${roster.length} stacks, outcomes: ${[...outcomes].sort().join(', ')}`);
  cleanup();
  process.exit(0);
}

const bar = '─'.repeat(48);
console.error(`\n[ui-preview] ${bar}`);
console.error(`[ui-preview]   UI ready:  http://127.0.0.1:${PORT}/`);
console.error(`[ui-preview]   (bound on all interfaces, so a LAN device can reach it too)`);
console.error(`[ui-preview]   Ctrl-C to stop and clean up.`);
console.error(`[ui-preview] ${bar}\n`);
