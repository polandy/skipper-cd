import { spawn, execFileSync, type ChildProcess } from "node:child_process";
import { createServer, type AddressInfo } from "node:net";
import { createServer as createHttpServer, type Server } from "node:http";
import { createHmac } from "node:crypto";
import {
  mkdirSync,
  writeFileSync,
  appendFileSync,
  rmSync,
  existsSync,
  readFileSync,
} from "node:fs";
import { join, basename, dirname } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { workspaces } from "./tempdirs";
import { retryOnFreshWorkspace } from "./launchretry";
import { killGroup } from "./procgroup";

// Node twin of the Go E2E harness (e2e/harness_test.go); the config shape must be kept in sync with it by hand.

// stubDockerScript is the fake `docker` on PATH, shared with the Go harness; its UI-only branches are gated behind STUB_DOCKER_UI, which only this harness sets.
const stubDockerScript = readFileSync(
  join(__dirname, "..", "..", "fixtures", "docker-stub.sh"),
  "utf8",
);

const defaultCompose = "services:\n  app:\n    image: nginx:1.25\n";

/** Stub docker's app-link answer files under STUB_DOCKER_PS_DIR (ADR-0041); mirrored in e2e/fixtures/docker-stub.sh, which cannot import them. */
const APPLINK_PS_FILE = "applinks-ps.txt";
const APPLINK_LABELS_PREFIX = "applink-labels-";
/** Prefix of the stub docker's per-stack container table the health poller reads; mirrored in docker-stub.sh. */
const HEALTH_TABLE_PREFIX = "health-";

/** One seeded service, in the `docker compose ps --format json` shape. */
type ServiceSeed = {
  Service: string;
  Name?: string;
  /** The image the container runs, shown as the service's live version (Maske AK); omit for none. */
  Image?: string;
  State: string;
  Health?: string;
  ExitCode?: number;
};

/** stackWorkDir is the compose working_dir label: project_directory when the base is set, else the stack's clone dir. */
function stackWorkDir(repoDir: string, projectDirBase: string, stack: string) {
  return join(projectDirBase || repoDir, stack);
}

/** writeStackHealth seeds a stack's services as both `compose ps` JSON (running-image read) and the health poller's container table. */
function writeStackHealth(
  healthDir: string,
  stack: string,
  workDir: string,
  services: ServiceSeed[],
): void {
  writeFileSync(join(healthDir, `${stack}.json`), JSON.stringify(services));
  const table = services
    .map((svc, i) =>
      [
        `${stack}-${i}`,
        workDir,
        svc.Service,
        `/${svc.Name ?? ""}`,
        svc.State,
        svc.Health ?? "",
        svc.ExitCode ?? 0,
        svc.Image ?? "",
      ].join("\t"),
    )
    .map((line) => `${line}\n`)
    .join("");
  writeFileSync(join(healthDir, `${HEALTH_TABLE_PREFIX}${stack}.tsv`), table);
}
const SECRET = "e2e-secret";

/** The forge every commit SHA in the UI links to (repo_web_url). */
export const FORGE_URL = "https://forge.e2e.test/ops/deploy";

/** repoRoot is the repository root, derived from this file's location. */
export function repoRoot(): string {
  // fixtures/harness.ts -> e2e/ui -> e2e -> <root>
  return join(__dirname, "..", "..", "..");
}

/** skipperBinPath is SKIPPER_E2E_BIN, which globalSetup points at a per-run temp dir unless the caller supplied one. */
export function skipperBinPath(): string {
  const bin = process.env.SKIPPER_E2E_BIN;
  if (!bin) throw new Error("SKIPPER_E2E_BIN is unset: globalSetup did not run");
  return bin;
}

/** buildVersion is the semver globalSetup injects via -ldflags; pinned and double-digit so releases do not churn the header snapshots, asserted by UD5. */
export const buildVersion = "10.10.10";

/** buildCommit is the short commit globalSetup injects via -ldflags; fixed so UD5's header assertion is deterministic. */
export const buildCommit = "e2ee2ee";

/** Reserve n distinct free TCP ports, holding all listeners open at once so the OS cannot hand out one twice (mirrors freePorts). */
async function freePorts(n: number): Promise<number[]> {
  const servers = [];
  const ports: number[] = [];
  for (let i = 0; i < n; i++) {
    const srv = createServer();
    await new Promise<void>((res, rej) => {
      srv.once("error", rej);
      srv.listen(0, "127.0.0.1", () => res());
    });
    ports.push((srv.address() as { port: number }).port);
    servers.push(srv);
  }
  await Promise.all(
    servers.map((s) => new Promise<void>((r) => s.close(() => r()))),
  );
  return ports;
}

/** How many launches start() tries when a reserved port is stolen; a systematic bind failure still surfaces fast. */
const MAX_LAUNCH_ATTEMPTS = 3;

/** WEBHOOK_BOUND_LOG is what skipper logs once its webhook/UI port is bound (cmd/skipper/main.go). */
const WEBHOOK_BOUND_LOG = "webhook server listening";

/** isStolenPort matches skipper's bind error and a peer stub's listen rejection. */
function isStolenPort(err: unknown): boolean {
  const msg = err instanceof Error ? err.message : String(err);
  return msg.includes("address already in use") || msg.includes("EADDRINUSE");
}

/** Identity the harness commits as; overridable via StartOptions.commitAuthor. */
export interface CommitIdentity {
  name: string;
  email: string;
}

const defaultIdentity: CommitIdentity = {
  name: "e2e",
  email: "e2e@example.com",
};

function gitAs(id: CommitIdentity, dir: string, ...args: string[]): string {
  const full = [
    "-c",
    `user.name=${id.name}`,
    "-c",
    `user.email=${id.email}`,
    ...args,
  ];
  return execFileSync("git", dir ? ["-C", dir, ...full] : full, {
    stdio: "pipe",
    encoding: "utf8",
  });
}

/** repoOverridesToHostStacks converts the former in-repo `stacks:` map into the host config's `stacks:` list body (ADR-0043), without the `stacks:` key. */
function repoOverridesToHostStacks(repoConfig: string): string {
  return repoConfig
    .replace(/^stacks:[ \t]*\n/, "")
    .replace(/^ {2}(\S+):[ \t]*$/gm, "  - name: $1");
}

export interface StartOptions {
  stacks?: string[];
  /** Repo icon override per stack, committed as `<stack>/icon.svg`; a stack without one 404s (dead icons.source_url) and gets the monogram. */
  stackIcons?: Record<string, string>;
  /** Per-stack initial `docker-compose.yml` body, so the first deploy is already realistic (no placeholder-to-real junk rows in the docs shots). */
  initialCompose?: Record<string, string>;
  /** Extra files committed at the origin root, by repo-relative path; with `envFiles` drives the project-wide change kinds (Maske AX). */
  repoFiles?: Record<string, string>;
  /** Per-stack `env_files:` as repo-relative paths (rendered absolute in the clone); content comes from `repoFiles`. */
  envFiles?: Record<string, string[]>;
  /** Identity the harness commits as (default `e2e <e2e@example.com>`). */
  commitAuthor?: CommitIdentity;
  /** Extra env for the stub docker (e.g. STUB_DOCKER_FAIL_NTH_UP, STUB_DOCKER_ECHO=<line>). */
  stubEnv?: Record<string, string>;
  /** One more line in the stub's `compose logs` backlog. Maske T. */
  logBacklogLine?: string;
  /** Stacks with a `deploy_health_check:` (timeout_seconds: 1, no url); a failing rollback `up` then drives `rolled_back_unhealthy`. */
  healthCheck?: string[];
  /** Readiness before start() resolves: 'deployed' (default: healthy, startup deploys settled in state.yaml) or 'listening' (HTTP responds; for a failing startup deploy that keeps /healthz 503). */
  readiness?: "deployed" | "listening";
  /** Set `ui_theme_switcher: true` so the theme picker is present (default false). */
  themeSwitcher?: boolean;
  /** Stack-health poll interval in seconds; default 0 (off) keeps older masks health-free, Maske H opts in. */
  healthPoll?: number;
  /** Enable the health watch (ADR-0031); needs healthPoll > 0 and debounce_polls 1 so one scripted flip counts. Maske H. */
  healthWatch?: boolean;
  /** Per-stack on_demand_containers; an exited one classifies as stopped and is labelled on-demand (ADR-0027). Maske H. */
  onDemand?: Record<string, string[]>;
  /** Enable self-heal (ADR-0029); needs healthPoll > 0. Maske J. */
  selfHeal?: boolean;
  /** Self-heal pacing overrides; omitted keys use the backend defaults (3/3/60). */
  selfHealMinUnhealthyPolls?: number;
  selfHealMaxAttempts?: number;
  selfHealCooldownSeconds?: number;
  /** Per-stack container state written before skipper starts, so the first poll never reads an unscripted stack as `stopped` (spurious self-heal). */
  initialHealth?: Record<string, ServiceSeed[]>;
  /** Second working copy as `project_directory_base` with `project_directory_sync` on (ADR-0060); `dirtyProjectDir()` makes it refuse. Maske AY. */
  projectDirSync?: boolean;
  /** Stack discovery (ADR-0034/0043): `repoConfig` is the former in-repo override map; `disabled` names are parked, not awaited. Maske O. */
  discovery?: { repoConfig?: string; disabled?: string[] };
  /** Per-stack depends_on edges (ADR-0032); a failed dependency blocks the stack. Maske P. */
  dependsOn?: Record<string, string[]>;
  /** Configure `nixos_rebuild` with a committed configuration.nix so startup emits a `_nixos` row; systemd-run/systemctl are stubbed. Maske W. */
  nixosRebuild?: boolean;
  /** This instance's host label in the multi-host view (ADR-0048); defaults to the OS hostname. Maske V. */
  hostName?: string;
  /** Peers to fan in (ADR-0048): reachable ones get a stub HTTP server, unreachable ones a stub that drops every connection. Maske V. */
  peers?: PeerSpec[];
  /** Enable the update check (ADR-0054, Maske AO) against a local registry stub; `{{registry}}` in composes, images and repoDigests resolves to its host:port. Off by default. */
  updateCheck?: {
    /** repo → the tags the stub lists (e.g. `'gitea/gitea': ['1.22.3','1.22.6']`). */
    tags?: Record<string, string[]>;
    /** The digest every manifest HEAD advertises (the "upstream" digest). */
    digest?: string;
    /** image name (may carry `{{registry}}`) → RepoDigests the stub's `image inspect` reports; no entry reports `[]` (locally built). */
    repoDigests?: Record<string, string[]>;
  };
  /** Traefik app links (ADR-0041): stack → router hostnames, one labelled container each; needs `healthPoll`. */
  appLinks?: Record<string, string[]>;
  /** Override `repo_web_url` (default FORGE_URL); null omits it so SHAs render unlinked. Maske AL. */
  repoWebURL?: string | null;
}

/** PeerSpec is one stub peer the harness stands up for the multi-host fan-in. */
export interface PeerSpec {
  /** The peer's host label (matches a `peers[].name`). */
  name: string;
  /** The JSON served at `/api/v1/snapshot`, curated to the keys the fan-in reads. */
  snapshot?: Record<string, unknown>;
  /** The audit records the stub serves at `/api/v1/audit` (the peer's deploys). */
  audit?: Array<Record<string, unknown>>;
  /** Diffs served at `/api/events/{id}/diffs`, keyed by event id (the peer-diff proxy). */
  diffs?: Record<string, unknown>;
  /** Container-log lines streamed as SSE at `/api/container-logs/{stack}` (ADR-0048), one `data:` frame each, held open until the client disconnects. */
  logsByStack?: Record<string, string[]>;
  /** false → a stub that drops every connection (offline banner). Default true. */
  reachable?: boolean;
}

/** OrphanContainer is one line of the stub's `docker ps -a` listing; several sharing a `project` group into one orphan. */
export interface OrphanContainer {
  project: string;
  workingDir: string;
  /** Defaults to `<workingDir>/docker-compose.yml`. */
  configFile?: string;
  name: string;
  service?: string;
  image?: string;
  /** docker State: running | exited | restarting | dead | created (default running). */
  state?: string;
  status?: string;
  ports?: string;
}

/** OrphanVolume maps a compose-created named volume to its owning project. */
export interface OrphanVolume {
  project: string;
  volume: string;
}

/** orphansListing renders specs into the stub's tab-separated `docker ps -a` form (orphans/detect.go psColumns). */
function orphansListing(rows: OrphanContainer[]): string {
  return (
    rows
      .map((r) =>
        [
          r.project,
          r.workingDir,
          r.configFile ?? join(r.workingDir, "docker-compose.yml"),
          r.name,
          r.service ?? "",
          r.image ?? "",
          r.state ?? "running",
          r.status ?? "",
          r.ports ?? "",
        ].join("\t"),
      )
      .join("\n") + "\n"
  );
}

/** volumesListing renders volume specs into `project<TAB>volume` lines. */
function volumesListing(vols: OrphanVolume[]): string {
  return vols.map((v) => `${v.project}\t${v.volume}`).join("\n") + "\n";
}

/** Workspace is the on-disk layout one instance runs against; built once, then only read. */
interface Workspace {
  readonly base: string;
  readonly origin: string;
  readonly repoDir: string;
  /** A second checkout of the origin for projectDirSync; "" otherwise. */
  readonly projectDirBase: string;
  readonly stateDir: string;
  readonly dockerLog: string;
  readonly holdFile: string;
  readonly hookHoldFile: string;
  readonly stubDir: string;
  readonly healthDir: string;
  readonly orphansDir: string;
  readonly stacks: string[];
  readonly author: CommitIdentity;
  /** The update-check registry stub, when the mask opts in (close at stop). */
  readonly registryServer: Server | null;
}

/** scaffoldWorkspace lays out the temp tree, origin repo and stub dirs; binds the update-check registry stub's port here to substitute its host into the composes. */
async function scaffoldWorkspace(opts: StartOptions): Promise<Workspace> {
  const stacks = opts.stacks ?? ["web"];
  const stackIcons = opts.stackIcons ?? {};
  const initialCompose = opts.initialCompose ?? {};
  const author = opts.commitAuthor ?? defaultIdentity;
  const base = workspaces.create("skipper-ui-e2e-");
  const origin = join(base, "origin");
  const repoDir = join(base, "state", "repo");
  const stateDir = join(base, "state");
  const dockerLog = join(base, "docker.log");
  // Hold file gates the stub's `up` (present = proceed, absent = block); pre-created so the startup deploy is not held.
  const holdFile = join(base, "hold");
  // Hook-hold file (absent = block): not pre-created, so a hook blocks from boot until releaseHook(), with no wall-clock race.
  const hookHoldFile = join(base, "hook-hold");
  mkdirSync(stateDir, { recursive: true });
  writeFileSync(holdFile, "");

  // Registry stub (ADR-0054), bound to an ephemeral port now so `{{registry}}` resolves before the composes are committed.
  let registryServer: Server | null = null;
  let registryHost = "";
  if (opts.updateCheck) {
    const uc = opts.updateCheck;
    registryServer = createHttpServer((req, res) => {
      const tagsMatch = req.url?.match(/^\/v2\/(.+)\/tags\/list/);
      const manifestMatch = req.url?.match(/^\/v2\/(.+)\/manifests\//);
      if (tagsMatch && uc.tags?.[tagsMatch[1]]) {
        res.setHeader("Content-Type", "application/json");
        res.end(JSON.stringify({ tags: uc.tags[tagsMatch[1]] }));
        return;
      }
      if (manifestMatch && uc.digest) {
        res.setHeader("Docker-Content-Digest", uc.digest);
        res.statusCode = 200;
        res.end();
        return;
      }
      res.statusCode = 404;
      res.end("{}");
    });
    await new Promise<void>((resolve) =>
      registryServer!.listen(0, "127.0.0.1", resolve),
    );
    const addr = registryServer.address() as AddressInfo;
    registryHost = `127.0.0.1:${addr.port}`;
  }
  const sub = (v: string) => v.replaceAll("{{registry}}", registryHost);

  gitAs(author, "", "init", "-b", "main", origin);
  for (const name of stacks) {
    mkdirSync(join(origin, name), { recursive: true });
    writeFileSync(
      join(origin, name, "docker-compose.yml"),
      sub(initialCompose[name] ?? defaultCompose),
    );
    if (stackIcons[name] !== undefined) {
      writeFileSync(join(origin, name, "icon.svg"), stackIcons[name]);
    }
  }
  for (const [path, content] of Object.entries(opts.repoFiles ?? {})) {
    mkdirSync(dirname(join(origin, path)), { recursive: true });
    writeFileSync(join(origin, path), content);
  }
  // An empty stack set still needs a HEAD on `main` to clone (UA10 empty state).
  if (stacks.length === 0) {
    writeFileSync(join(origin, ".keep"), "");
  }
  if (opts.nixosRebuild) {
    writeFileSync(join(origin, "configuration.nix"), "{ }\n");
  }
  // ADR-0043: overrides go in the host config's stacks: list; setRepoConfig writes an in-repo skipper.yaml on purpose to exercise that guard.
  gitAs(author, origin, "add", ".");
  gitAs(author, origin, "commit", "-m", "initial");

  // Second working copy, cloned (not copied) so it has an upstream to fast-forward onto, one dir per stack for --project-directory.
  const projectDirBase = opts.projectDirSync ? join(base, "projectdir") : "";
  if (projectDirBase) {
    gitAs(author, "", "clone", "--branch", "main", origin, projectDirBase);
  }

  const stubDir = join(base, "stub-bin");
  mkdirSync(stubDir, { recursive: true });
  writeFileSync(join(stubDir, "docker"), stubDockerScript, { mode: 0o755 });
  // Stub the nixos-rebuild transition (ADR-0014) as an instant success: the unit records its end and reads inactive.
  const stubSystemdRun = `#!/bin/sh
test ! -e "${join(stubDir, "nixos-fail")}" || exit 1
for arg; do
  case "$arg" in
    --setenv=SKIPPER_REBUILD_RESULT=*) echo "success exited 0 stub" >"\${arg#*RESULT=}" ;;
  esac
done
`;
  writeFileSync(join(stubDir, "systemd-run"), stubSystemdRun, { mode: 0o755 });
  writeFileSync(
    join(stubDir, "systemctl"),
    '#!/bin/sh\ncase " $* " in\n  *" ActiveState "*) printf "ActiveState=inactive\\nResult=success\\n" ;;\nesac\nexit 0\n',
    { mode: 0o755 },
  );

  const healthDir = join(base, "health");
  mkdirSync(healthDir, { recursive: true });
  for (const [name, services] of Object.entries(opts.initialHealth ?? {})) {
    const resolved = services.map((svc) =>
      svc.Image ? { ...svc, Image: sub(svc.Image) } : svc,
    );
    writeStackHealth(
      healthDir,
      name,
      stackWorkDir(repoDir, projectDirBase, name),
      resolved,
    );
  }
  // App-link detection (ADR-0041): one labelled container per stack for the detector's `docker ps`/`inspect`; needs `healthPoll`.
  for (const [i, [stack, hosts]] of Object.entries(
    opts.appLinks ?? {},
  ).entries()) {
    const id = `applink${i}`;
    appendFileSync(
      join(healthDir, APPLINK_PS_FILE),
      `${id}\t${join(repoDir, stack)}\n`,
    );
    writeFileSync(
      join(healthDir, `${APPLINK_LABELS_PREFIX}${id}.json`),
      JSON.stringify({
        "traefik.enable": "true",
        [`traefik.http.routers.${stack}.rule`]: `Host(${hosts.map((h) => `\`${h}\``).join(",")})`,
      }),
    );
  }
  // Local RepoDigests for the stub's `image inspect`, keyed by sanitized image name (/, : → _).
  for (const [image, digests] of Object.entries(
    opts.updateCheck?.repoDigests ?? {},
  )) {
    const file = `rd-${sub(image).replace(/[/:]/g, "_")}.json`;
    writeFileSync(join(healthDir, file), JSON.stringify(digests.map(sub)));
  }

  // setOrphans/setVolumes write the stub's `docker ps -a` / `volume ls` listings here (ADR-0036).
  const orphansDir = join(base, "orphans");
  mkdirSync(orphansDir, { recursive: true });

  return {
    base,
    origin,
    repoDir,
    projectDirBase,
    stateDir,
    dockerLog,
    holdFile,
    hookHoldFile,
    stubDir,
    healthDir,
    orphansDir,
    stacks,
    author,
    registryServer,
  };
}

/** startPeerStubs serves the fan-in's peers (ADR-0048): servers to close at teardown plus the `peers:` config; an offline peer's stub drops every connection. */
async function startPeerStubs(
  peerSpecs: PeerSpec[],
  peerPorts: number[],
): Promise<{ peerServers: Server[]; peersCfg: string; peers: PeerSpec[] }> {
  const peerServers: Server[] = [];
  // Copies, so setPeerSnapshot never edits a spec that other tests share.
  const peers = peerSpecs.map((spec) => ({ ...spec }));
  let peersCfg = "";
  if (peerSpecs.length) {
    peersCfg = "peers:\n";
    for (let i = 0; i < peerSpecs.length; i++) {
      const spec = peers[i];
      const peerPort = peerPorts[i];
      peersCfg += `  - name: ${JSON.stringify(spec.name)}\n    url: ${JSON.stringify(`http://127.0.0.1:${peerPort}`)}\n`;
      // Unreachable: the stub holds the port and drops every connection; a released port could be bound by another worker's skipper.
      const server =
        spec.reachable === false
          ? createHttpServer((req) => void req.socket.destroy())
          : createHttpServer((req, res) => {
        const path = (req.url ?? "").split("?")[0];
        res.setHeader("Content-Type", "application/json");
        if (path === "/api/v1/snapshot")
          return void res.end(JSON.stringify(spec.snapshot ?? {}));
        if (path === "/api/v1/audit")
          return void res.end(JSON.stringify(spec.audit ?? []));
        const diffMatch = path.match(/^\/api\/events\/([^/]+)\/diffs$/);
        if (diffMatch) {
          const d = (spec.diffs ?? {})[diffMatch[1]];
          if (d) return void res.end(JSON.stringify(d));
          res.statusCode = 404;
          return void res.end("{}");
        }
        const logMatch = path.match(/^\/api\/container-logs\/(.+)$/);
        if (logMatch) {
          const lines = (spec.logsByStack ?? {})[
            decodeURIComponent(logMatch[1])
          ];
          if (!lines) {
            res.statusCode = 404;
            return void res.end("{}");
          }
          // SSE follow: one frame per line, then hold the stream open until the client or teardown drops it.
          res.setHeader("Content-Type", "text/event-stream");
          res.setHeader("Cache-Control", "no-cache");
          res.writeHead(200);
          for (const ln of lines) res.write(`data: ${ln}\n\n`);
          return;
        }
        res.statusCode = 404;
        res.end("{}");
      });
      // Reject on a listen error (stolen port) rather than an uncaught exception; close stubs already up so a retry leaks none.
      try {
        await new Promise<void>((res, rej) => {
          server.once("error", rej);
          server.listen(peerPort, "127.0.0.1", () => res());
        });
      } catch (err) {
        for (const started of peerServers) started.close();
        throw err;
      }
      peerServers.push(server);
    }
  }

  return { peerServers, peersCfg, peers };
}

/** buildConfig renders the host skipper.yml, so start() reads as scaffold → stubs → config → spawn. */
function buildConfig(
  opts: StartOptions,
  ws: Workspace,
  ports: { port: number; metricsPort: number },
  peersCfg: string,
): string {
  const { base, origin, repoDir, projectDirBase, stacks } = ws;
  const { port, metricsPort } = ports;
  const cfg =
    `repo_url: ${JSON.stringify(origin)}\n` +
    `repo_dir: ${JSON.stringify(repoDir)}\n` +
    // A local-path clone yields no forge URL; set one so SHAs render as links (Maske AL).
    (opts.repoWebURL === null
      ? ""
      : `repo_web_url: ${JSON.stringify(opts.repoWebURL ?? FORGE_URL)}\n`) +
    // stacks_base_dir omitted: it defaults to the repo root, which is repoDir here.
    `branch: main\n` +
    `webhook_secret: ${JSON.stringify(SECRET)}\n` +
    `port: ${port}\n` +
    `metrics_port: ${metricsPort}\n` +
    `ui_enabled: true\n` +
    (opts.themeSwitcher ? `ui_theme_switcher: true\n` : "") +
    (opts.hostName ? `host_name: ${JSON.stringify(opts.hostName)}\n` : "") +
    peersCfg +
    // Health polling off by default; Maske H opts in (ADR-0027).
    `runtime_health_poll_interval_seconds: ${opts.healthPoll ?? 0}\n` +
    // Update check (ADR-0054) off by default so no mask phones a registry; Maske AO opts in.
    `update_check:\n  interval_seconds: ${opts.updateCheck ? 21600 : 0}\n` +
    (opts.healthWatch ? `health_watch:\n  debounce_polls: 1\n` : "") +
    (opts.selfHeal ? `self_heal: true\n` : "") +
    (opts.selfHealMinUnhealthyPolls !== undefined
      ? `self_heal_min_unhealthy_polls: ${opts.selfHealMinUnhealthyPolls}\n`
      : "") +
    (opts.selfHealMaxAttempts !== undefined
      ? `self_heal_max_attempts: ${opts.selfHealMaxAttempts}\n`
      : "") +
    (opts.selfHealCooldownSeconds !== undefined
      ? `self_heal_cooldown_seconds: ${opts.selfHealCooldownSeconds}\n`
      : "") +
    `command_timeout_seconds: 30\n` +
    (projectDirBase
      ? `project_directory_base: ${JSON.stringify(projectDirBase)}\n` +
        `project_directory_sync: true\n`
      : "") +
    // files mode: the stubbed rebuild has no nix to evaluate a derivation with.
    (opts.nixosRebuild ? `nixos_rebuild:\n  flake: ".#test"\n  change_detection: files\n` : "") +
    // source_url on a closed port makes icon auto-match fail fast to the monogram, keeping the suite offline.
    `icons:\n  cache_dir: ${JSON.stringify(join(base, "icons"))}\n  source_url: "http://127.0.0.1:1"\n` +
    (opts.discovery
      ? `stack_discovery: true\n` +
        (opts.discovery.repoConfig !== undefined
          ? `stacks:\n` + repoOverridesToHostStacks(opts.discovery.repoConfig)
          : "")
      : // ADR-0043: discovery is the default, so explicit-list masks opt out.
        `stack_discovery: false\n` +
        `stacks:\n` +
        stacks
          .map(
            (n) =>
              `  - name: ${JSON.stringify(n)}\n` +
              ((opts.dependsOn?.[n] ?? []).length
                ? `    depends_on: [${(opts.dependsOn?.[n] ?? []).map((d) => JSON.stringify(d)).join(", ")}]\n`
                : "") +
              ((opts.healthCheck ?? []).includes(n)
                ? `    deploy_health_check:\n      timeout_seconds: 1\n`
                : "") +
              ((opts.envFiles?.[n] ?? []).length
                ? `    env_files:\n` +
                  (opts.envFiles?.[n] ?? [])
                    .map((f) => `      - ${JSON.stringify(join(repoDir, f))}\n`)
                    .join("")
                : "") +
              ((opts.onDemand?.[n] ?? []).length
                ? `    on_demand_containers:\n` +
                  (opts.onDemand?.[n] ?? [])
                    .map((c) => `      - ${JSON.stringify(c)}\n`)
                    .join("")
                : ""),
          )
          .join(""));
  return cfg;
}

/** Skipper is a running skipper binary under test with its origin, stub docker and derived paths. */
export class Skipper {
  readonly baseURL: string;
  readonly metricsURL: string;
  /** stacksBaseDir is the repo clone dir; stack `foo` deploys with working_dir `<stacksBaseDir>/foo`. */
  readonly stacksBaseDir: string;
  /** projectDirBase is the second checkout `project_directory_sync` fast-forwards (ADR-0060); "" unless opted in. */
  readonly projectDirBase: string;
  private readonly origin: string;
  private readonly stateDir: string;
  private readonly dockerLog: string;
  private readonly holdFile: string;
  private readonly hookHoldFile: string;
  private readonly stacks: string[];
  private readonly author: CommitIdentity;
  private readonly cfgPath: string;
  private readonly healthDir: string;
  private readonly orphansDir: string;
  private readonly spawnEnv: NodeJS.ProcessEnv;
  private readonly peerServers: Server[];
  private readonly peerNames: string[];
  private readonly peers: PeerSpec[];
  private readonly registryServer: Server | null;
  /** base is the temp tree dispose() removes. */
  readonly base: string;
  private proc: ChildProcess;
  private out = "";

  private constructor(init: {
    baseURL: string;
    metricsURL: string;
    stacksBaseDir: string;
    projectDirBase: string;
    origin: string;
    stateDir: string;
    dockerLog: string;
    holdFile: string;
    hookHoldFile: string;
    stacks: string[];
    author: CommitIdentity;
    cfgPath: string;
    healthDir: string;
    orphansDir: string;
    spawnEnv: NodeJS.ProcessEnv;
    peerServers: Server[];
    peerNames: string[];
    peers: PeerSpec[];
    registryServer: Server | null;
    base: string;
    proc: ChildProcess;
  }) {
    this.base = init.base;
    this.baseURL = init.baseURL;
    this.metricsURL = init.metricsURL;
    this.stacksBaseDir = init.stacksBaseDir;
    this.projectDirBase = init.projectDirBase;
    this.origin = init.origin;
    this.stateDir = init.stateDir;
    this.dockerLog = init.dockerLog;
    this.holdFile = init.holdFile;
    this.hookHoldFile = init.hookHoldFile;
    this.stacks = init.stacks;
    this.author = init.author;
    this.cfgPath = init.cfgPath;
    this.healthDir = init.healthDir;
    this.orphansDir = init.orphansDir;
    this.spawnEnv = init.spawnEnv;
    this.peerServers = init.peerServers;
    this.peerNames = init.peerNames;
    this.peers = init.peers;
    this.registryServer = init.registryServer;
    this.attach(init.proc);
  }

  /** attach binds a freshly spawned process and pipes its output into the buffer. */
  private attach(proc: ChildProcess): void {
    this.proc = proc;
    this.proc.stdout?.on("data", (b) => (this.out += b));
    this.proc.stderr?.on("data", (b) => (this.out += b));
  }

  /** start scaffolds, launches and waits for the startup deploys; a stolen reserved port (skipper bind error or stub EADDRINUSE) retries on fresh ports and a fresh workspace, other failures throw at once. */
  static async start(opts: StartOptions = {}): Promise<Skipper> {
    return retryOnFreshWorkspace(
      () => scaffoldWorkspace(opts),
      (ws) => Skipper.launch(opts, ws),
      (ws) => {
        ws.registryServer?.close();
        workspaces.remove(ws.base);
      },
      MAX_LAUNCH_ATTEMPTS,
      isStolenPort,
    );
  }

  /** launch runs the port-dependent phases once; a failure after spawn tears the instance down so a retry leaks nothing. */
  private static async launch(
    opts: StartOptions,
    ws: Workspace,
  ): Promise<Skipper> {
    const {
      base,
      origin,
      repoDir,
      stateDir,
      dockerLog,
      holdFile,
      hookHoldFile,
    } = ws;
    const { stubDir, healthDir, orphansDir, stacks, author } = ws;

    const peerSpecs = opts.peers ?? [];
    const ports = await freePorts(2 + peerSpecs.length);
    const [port, metricsPort] = ports;
    const peerPorts = ports.slice(2);
    const baseURL = `http://127.0.0.1:${port}`;
    const metricsURL = `http://127.0.0.1:${metricsPort}`;

    const { peerServers, peersCfg, peers } = await startPeerStubs(
      peerSpecs,
      peerPorts,
    );

    const cfg = buildConfig(opts, ws, { port, metricsPort }, peersCfg);

    const cfgPath = join(base, "skipper.yml");
    writeFileSync(cfgPath, cfg);

    const spawnEnv: NodeJS.ProcessEnv = {
      ...process.env,
      PATH: `${stubDir}:${process.env.PATH}`,
      DOCKER_LOG: dockerLog,
      STUB_DOCKER_HOLD_UP: holdFile,
      // Inherited by hook commands; a hook can wait on this path to hold the running-hook phase.
      SKIPPER_E2E_HOOK_HOLD: hookHoldFile,
      STUB_DOCKER_UI: "1", // enables the stub's orphan/logs/compose-ps branches
      STUB_DOCKER_PS_DIR: healthDir,
      STUB_DOCKER_ORPHANS_DIR: orphansDir,
      STUB_DOCKER_LOG_EXTRA: opts.logBacklogLine ?? "",
      ...opts.stubEnv,
    };
    const proc = spawn(skipperBinPath(), ["-config", cfgPath], {
      env: spawnEnv,
      stdio: ["ignore", "pipe", "pipe"],
      detached: true, // own process group, which stop() kills along with skipper's descendants
    });

    const s = new Skipper({
      baseURL,
      metricsURL,
      stacksBaseDir: repoDir,
      projectDirBase: ws.projectDirBase,
      origin,
      stateDir,
      dockerLog,
      holdFile,
      hookHoldFile,
      stacks,
      author,
      cfgPath,
      healthDir,
      orphansDir,
      spawnEnv,
      peerServers,
      peerNames: (opts.peers ?? []).map((p) => p.name),
      peers,
      registryServer: ws.registryServer,
      base,
      proc,
    });
    try {
      if ((opts.readiness ?? "deployed") === "listening") {
        await s.waitListening();
      } else {
        await s.waitHealthy();
        const parked = new Set(opts.discovery?.disabled ?? []);
        for (const name of stacks) {
          if (parked.has(name)) continue; // disabled: never deploys, never in state
          await s.waitFor(`startup deploy of ${name}`, () =>
            s.stateHasStack(name),
          );
        }
      }
    } catch (err) {
      await s.stop();
      throw err;
    }
    return s;
  }

  /** hold makes the next `compose … up` block until release(), so `deploying` is observable. */
  hold(): void {
    if (existsSync(this.holdFile)) rmSync(this.holdFile);
  }

  /** release unblocks a held `up`. */
  release(): void {
    writeFileSync(this.holdFile, "");
  }

  /** releaseHook unblocks a hook waiting on the hook-hold file, so the running-hook phase is observable without a timeout. */
  releaseHook(): void {
    writeFileSync(this.hookHoldFile, "");
  }

  /** setNixFailing makes the stubbed nixos-rebuild fail, or succeed again. */
  setNixFailing(failing: boolean): void {
    const flag = join(this.base, "stub-bin", "nixos-fail");
    if (failing) writeFileSync(flag, "");
    else rmSync(flag, { force: true });
  }

  /** setNixConfig rewrites configuration.nix and commits it, so the `_nixos` row carries a real git diff (has_diffs=true). */
  setNixConfig(content: string): void {
    writeFileSync(join(this.origin, "configuration.nix"), content);
    gitAs(
      this.author,
      this.origin,
      "commit",
      "-am",
      "update configuration.nix",
    );
  }

  /** setStackImage retags the first service's image and commits it, simulating a pushed version bump (one line in the diff). */
  setStackImage(stack: string, tag: string): void {
    const path = join(this.origin, stack, "docker-compose.yml");
    const current = readFileSync(path, "utf8");
    // Only the tag after the last ':' changes; an earlier registry `host:port` must survive.
    const bumped = current.replace(
      /^(\s+image: \S*?)(?::[^:/\s]+)?$/m,
      `$1:${tag}`,
    );
    writeFileSync(path, bumped);
    gitAs(this.author, this.origin, "commit", "-am", `bump ${stack} to ${tag}`);
  }

  /** revertLastCommit reverts the origin's newest commit, simulating a pushed revert. */
  revertLastCommit(): void {
    gitAs(this.author, this.origin, "revert", "--no-edit", "HEAD");
  }

  /** setStackServices rewrites a stack's compose to a service→image map and commits it (multi-service and digest-pinned shapes). */
  setStackServices(stack: string, services: Record<string, string>): void {
    const body = Object.entries(services)
      .map(([name, image]) => `  ${name}:\n    image: ${image}`)
      .join("\n");
    writeFileSync(
      join(this.origin, stack, "docker-compose.yml"),
      `services:\n${body}\n`,
    );
    gitAs(
      this.author,
      this.origin,
      "commit",
      "-am",
      `update ${stack} services`,
    );
  }

  /** setStackHealth scripts the stub's container state, reported on the health poller's next poll (needs `healthPoll`). */
  setStackHealth(stack: string, services: ServiceSeed[]): void {
    writeStackHealth(
      this.healthDir,
      stack,
      stackWorkDir(this.stacksBaseDir, this.projectDirBase, stack),
      services,
    );
  }

  /** setPeerSnapshot changes what a peer's stub serves from the next fan-in poll on. */
  setPeerSnapshot(name: string, snapshot: Record<string, unknown>): void {
    this.peers[this.peerNames.indexOf(name)].snapshot = snapshot;
  }

  /** dropPeer makes a peer's stub drop every connection from now on (needs `healthPoll` for the fan-in to notice). */
  dropPeer(name: string): void {
    const server = this.peerServers[this.peerNames.indexOf(name)];
    server.removeAllListeners("request");
    server.on("request", (req) => void req.socket.destroy());
    server.closeAllConnections();
  }

  /** setOrphans rewrites the stub's `docker ps -a` listing (ADR-0036); [] clears it. */
  setOrphans(rows: OrphanContainer[]): void {
    writeFileSync(join(this.orphansDir, "orphans.txt"), orphansListing(rows));
  }

  /** setVolumes rewrites the stub's `docker volume ls` listing, surfaced as an orphan's data-safety note. */
  setVolumes(vols: OrphanVolume[]): void {
    writeFileSync(join(this.orphansDir, "volumes.txt"), volumesListing(vols));
  }

  /** removeStack deletes a stack's directory and commits it (ADR-0036); its containers stay, script them with setOrphans. */
  removeStack(stack: string): void {
    rmSync(join(this.origin, stack), { recursive: true, force: true });
    gitAs(this.author, this.origin, "add", "-A", stack);
    gitAs(this.author, this.origin, "commit", "-m", `remove ${stack}`);
  }

  /** setRepoFile rewrites a repo-relative file and commits it, e.g. an env file in a stack's `env_files`. */
  setRepoFile(path: string, content: string): void {
    mkdirSync(dirname(join(this.origin, path)), { recursive: true });
    writeFileSync(join(this.origin, path), content);
    gitAs(this.author, this.origin, "add", path);
    gitAs(this.author, this.origin, "commit", "-m", `update ${path}`);
  }

  /** setStackCompose rewrites a stack's compose to a literal body and commits it (a change with no image moved). */
  setStackCompose(stack: string, body: string): void {
    writeFileSync(join(this.origin, stack, "docker-compose.yml"), body);
    gitAs(this.author, this.origin, "commit", "-am", `update ${stack} compose`);
  }

  /** setRepoConfig rewrites the repo-root skipper.yaml (ADR-0034) and commits it. */
  setRepoConfig(content: string): void {
    writeFileSync(join(this.origin, "skipper.yaml"), content);
    gitAs(this.author, this.origin, "add", "skipper.yaml");
    gitAs(this.author, this.origin, "commit", "-m", "update skipper.yaml");
  }

  /** dirtyProjectDir edits a tracked file in the project_directory checkout so the fast-forward refuses (ADR-0060); needs `projectDirSync`. */
  dirtyProjectDir(): void {
    writeFileSync(
      join(this.projectDirBase, this.stacks[0], "docker-compose.yml"),
      "# half-finished edit\n",
    );
  }

  /** cleanProjectDir discards that edit, so the next run fast-forwards again. */
  cleanProjectDir(): void {
    gitAs(this.author, this.projectDirBase, "checkout", "--", ".");
  }

  /** projectDirHead is the project_directory checkout's commit, the positive signal for "it did not move" assertions. */
  projectDirHead(): string {
    return gitAs(this.author, this.projectDirBase, "rev-parse", "HEAD").trim();
  }

  /** originHead is the origin's newest commit: the id the next deploy of a push carries. */
  originHead(): string {
    return gitAs(this.author, this.origin, "rev-parse", "HEAD").trim();
  }

  /** sendWebhook posts a correctly signed push payload for ref, returning the status. */
  async sendWebhook(ref: string): Promise<number> {
    const body = JSON.stringify({ ref });
    const sig = createHmac("sha256", SECRET).update(body).digest("hex");
    const resp = await fetch(`${this.baseURL}/webhook`, {
      method: "POST",
      headers: { "X-Gitea-Signature": sig },
      body,
    });
    return resp.status;
  }

  /** sendBadWebhook posts a push with an invalid signature (401 + WARN log), a deterministic WARN-level log line. */
  async sendBadWebhook(ref: string): Promise<number> {
    const resp = await fetch(`${this.baseURL}/webhook`, {
      method: "POST",
      headers: { "X-Gitea-Signature": "not-a-valid-signature" },
      body: JSON.stringify({ ref }),
    });
    return resp.status;
  }

  /** postAutosync sets a global (stack === '') or per-stack autosync override. */
  async postAutosync(stack: string, enabled: boolean): Promise<number> {
    const scope = stack === "" ? "global" : "stack";
    const resp = await fetch(`${this.baseURL}/api/autosync`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ scope, stack, enabled }),
    });
    return resp.status;
  }

  /** dockerUps counts recorded `compose … up` invocations for a stack, by working directory. */
  dockerUps(stack: string): number {
    let n = 0;
    for (const line of this.dockerLogLines()) {
      const tab = line.indexOf("\t");
      if (tab < 0) continue;
      const cwd = line.slice(0, tab);
      const args = line.slice(tab + 1);
      if (basename(cwd) === stack && ` ${args} `.includes(" up ")) n++;
    }
    return n;
  }

  private dockerLogLines(): string[] {
    try {
      return readFileSync(this.dockerLog, "utf8")
        .trim()
        .split("\n")
        .filter(Boolean);
    } catch {
      return [];
    }
  }

  private stateHasStack(stack: string): boolean {
    try {
      return readFileSync(join(this.stateDir, "state.yaml"), "utf8").includes(
        `${stack}:`,
      );
    } catch {
      return false;
    }
  }

  /** waitBound waits for this process's own bind log line, so /healthz cannot be answered by another worker's instance on the reserved port. */
  private async waitBound(): Promise<void> {
    await this.waitFor("webhook port bound", () =>
      this.out.includes(WEBHOOK_BOUND_LOG),
    );
  }

  private async waitHealthy(): Promise<void> {
    await this.waitBound();
    await this.waitFor("healthz 200", async () => {
      try {
        return (await fetch(`${this.baseURL}/healthz`)).status === 200;
      } catch {
        return false;
      }
    });
  }

  /** waitListening waits until the HTTP server responds with any status (startup deploy expected to fail, /healthz 503). */
  private async waitListening(): Promise<void> {
    await this.waitBound();
    await this.waitFor("server listening", async () => {
      try {
        await fetch(`${this.baseURL}/healthz`);
        return true;
      } catch {
        return false;
      }
    });
  }

  private async waitFor(
    what: string,
    cond: () => boolean | Promise<boolean>,
  ): Promise<void> {
    const deadline = Date.now() + 20_000;
    while (Date.now() < deadline) {
      if (await cond()) return;
      // An exited process can never satisfy cond (checked after it so a last-gasp effect counts): fail now with its output, not after a 20s spin.
      if (this.proc.exitCode !== null || this.proc.signalCode !== null) {
        throw new Error(
          `skipper exited while waiting for ${what}\n--- skipper output ---\n${this.out}`,
        );
      }
      await sleep(50);
    }
    throw new Error(
      `timed out waiting for ${what}\n--- skipper output ---\n${this.out}`,
    );
  }

  /** Captured stdout+stderr, for attaching to a failed test. */
  output(): string {
    return this.out;
  }

  /** stop SIGKILLs the process group and waits for exit: a graceful SIGINT blocks 10s on the open SSE connection (shutdownTimeout), and the abrupt drop suits the reconnect cases (UD2/UE). */
  async stop(): Promise<void> {
    this.registryServer?.close();
    for (const server of this.peerServers) {
      // closeAllConnections drops held-open peer sockets (SSE follow) so close() cannot hang teardown.
      server.closeAllConnections?.();
      server.close();
    }
    this.peerServers.length = 0;
    const exited =
      this.proc.exitCode !== null || this.proc.signalCode !== null
        ? Promise.resolve()
        : new Promise<void>((res) => this.proc.once("exit", () => res()));
    // Even after skipper exited: an orphaned stub docker or hook would write into the removed tree.
    await killGroup(this.proc.pid!);
    await exited;
  }

  /** dispose stops the process and removes the temp tree; stop() alone keeps it for relaunch(). */
  async dispose(): Promise<void> {
    try {
      await this.stop();
    } finally {
      workspaces.remove(this.base);
    }
  }

  /** relaunch respawns skipper on the same config and ports after stop() (UD2); `bin` swaps in another build, e.g. a new service-worker version (UE1/UE2). */
  async relaunch(bin: string = skipperBinPath()): Promise<void> {
    this.attach(
      spawn(bin, ["-config", this.cfgPath], {
        env: this.spawnEnv,
        stdio: ["ignore", "pipe", "pipe"],
        detached: true,
      }),
    );
    await this.waitHealthy();
  }
}
