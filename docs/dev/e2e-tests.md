# End-to-End Test Specification

Status: living reference — kept in sync with the suite as masks land.

Authoritative spec for skipper-cd's end-to-end (E2E) tests. Read this before
adding or changing E2E coverage. Pure logic lives in unit tests (see below) —
E2E owns only the **wiring and the through-line journeys** the unit tests
cannot see.

**Primary goal: quality-assure the Web UI requirements.** The UI is a
self-contained app shell (`internal/ui/static/index.html` plus same-origin
embedded assets — fonts and the extracted `app-helpers.js`, ADR-0035) whose
contract is
[`internal/ui/UI_SPEC.md`](https://github.com/polandy/skipper-cd/blob/main/internal/ui/UI_SPEC.md).
The pure, DOM-free helpers in `app-helpers.js` have their own fast unit layer —
`node --test` (`make ui-unit`, its own CI job, which also reports its line,
branch and function coverage and fails below the floors set in the `Makefile`)
— so E2E need not re-verify formatting/classification edge cases. A dependency/version bump
or an edit to that file can silently break a control, an SSE→DOM render, a
badge, or the drawer. The UI E2E layer exercises the **real rendered UI against
the real backend** so those breaks fail CI. Coverage spans all four UI masks,
asserting **behaviour + visual snapshots**.

> Status: **Go layer landed; Playwright UI project scaffolded, UA1 green.** The Go
> pipeline harness and P1–P55 (§4.1) exist under `e2e/` behind the `e2e` build tag,
> with a dedicated `e2e` CI job (§7). The UI product-code prerequisites are done and
> recorded in `UI_SPEC.md`: the `data-testid` set (§3) and the embedded self-hosted
> fonts (§5). The Playwright project (`e2e/ui/`) is scaffolded — a Node twin of the
> Go harness drives the real binary — with **UA1** (row lifecycle), **UA2** (all
> six rendered status badges), **UA3** (skipped deploys never render a row), **UA4** (time-mode
> toggle + persistence), **UA5** (stack icon + monogram fallback), **UA7** (row click toggles the deploy detail),
> **UA8** (diff fetch + colouring in the deploy detail), **UA9** (a failed
> row's deploy detail: verdict before facts, the error in the Output tab), **UA10** (empty-state placeholder for a
> stack-free, event-free instance), **UD5** (header version label from
> `/api/version`), **UB1** (deploys↔logs view toggle + persistence), **UB2**
> (log lines + INFO/WARN/ERROR level badges), **UB3** (sort toggle
> newest↔oldest + persistence), **UB5** (stack-prefix on deploy lines + `[docker]`
> cmd-prefix on captured child output), **UB6** (diff pill on `deploy
> complete` lines expanding the diff panel below the line), and **UB7** (log
> stream recovers from a fatal error via the page's own backoff retry) passing, plus **UC1**
> (header autosync control mirrors global state live from the `autosync` SSE
> event) and **UC2** (pending pill). Mask C is now complete — **UC3**
> (drawer open/close), **UC4** (global switch → POST + live header mirror),
> **UC5** (per-stack switch → POST, reflected on reopen), **UC6** (queued list in
> deploy order with position/reason/count/wait), **UC8** (enable drains the queue, disable runs no deploy),
> **UC9** (queued row + `autosync paused` cause line, superseded on resume), the
> override-collapse cases **UC10**/**UC11**, **UC13** (a late
> snapshot never overwrites a newer one), **UC14** (the drawer is inert until it
> has server state) and **UC15** (a re-render keeps the switch nodes).
> Mask D (global chrome) is
> likewise complete — **UD1** (theme toggle + persistence + no-flash), the
> theme-picker cases **UD6**/**UD6b** (per-browser override + auto-hiding
> mismatch notice, switcher on) and **UD7** (switcher off by default: picker
> hidden, saved override ignored), **UD2** (connection indicator
> connected→reconnecting→connected, driven by a kill/relaunch of the binary on
> the same port), **UD10** (recovery from a *fatal* stream error the browser
> won't retry), **UD3** (the deploy line names the active stack while held),
> **UD4** (responsive ≤700px), **UD5** (build identity label), **UD8** (More popover), **UD9** (theme glyph), **UD11** (tap-tip opt-in on non-header controls), **UD13** (OS colour scheme) and **UD14** (light/dark on a phone). All four masks' behaviour is landed, **and the visual-snapshot
> baselines (§5) too**: a lean set of six baselines (deploys table, diff panel,
> autosync drawer, both themes, mobile layout) generated and compared in
> Playwright's pinned container, gated by `RUN_SNAPSHOTS`. The `e2e-ui` CI job runs
> the suite inside that container. A later **Mask E** (§4.6) adds the PWA update-banner
> journey — **UE1** (accept → reload onto the new build) and **UE2** (dismiss
> keeps the current version) — driven by relaunching onto a second binary whose
> service worker carries a new version. A later **Mask F** (§4.7) covers the
> upcoming-deploys look-ahead — **UF2** (run panel), **UF4** (the deploy line), **UF5**
> (no deploy, no line), **UF6** (one height) — driven by a multi-stack run held on its first stack. **Mask
> G** (§4.8) covers the deploys stack search — **UG1** (type-to-search + filter +
> Esc), **UG2** (no-match note), **UG4**–**UG9**
> (commit id on the row, search by commit, unknown commit, narrow placeholder,
> peer commit, chip-only count) — a
> client-side filter over the deploy rows. **Mask H** (§4.9) covers the
> stack-health pill — **UH1** (pill per stack), **UH2** (the Containers tab lists
> every service), **UH3** (deploy rows carry no health pill), **UH4** (health-watch status history:
> age + phase timeline + deploy-correlated commit chip, ADR-0031), **UH5**
> (an exited on-demand container reads stopped + labelled, ADR-0027),
> **UH7** (routine restart folds into `up in Xs` + strip + raw-list toggle),
> **UH8**–**UH12** (the newest success of an unhealthy stack reads deployed,
> not healthy) —
> driven by a health poller scripted through the stub docker's `ps` output. **Mask I** (§4.10) covers the diff panel's commit
> metadata in the deploy detail — **UI1** (Commit fact), **UI2** (row/panel
> binding), **UI3** (Commits tab for a multi-commit range), **UI4** (focus while the diff loads) — driven by webhook image bumps. **Mask
> J** (§4.11) covers the rolled-back deploy detail — **UJ1** (opens on click for
> its row), **UJ2** (diff carried on the rolled-back event, the
> rollback verdict before it) — driven by a failing `up` that rolls back. **Mask K**
> (§4.12) covers self-heal — **UK1** (a degraded stack is restored, `healed`
> row), **UK2** (a stack that stays unhealthy exhausts into `heal_exhausted`),
> **UK3** (the Stacks row of a twice-healed stack says so) —
> driving the real self-heal loop off the scripted health poller. **Mask L**
> (§4.13) covers the one-open-detail-per-table rule — **UL2** (a panel on another
> row closes the open one). **Mask M**
> (§4.14) covers the per-stack deploy-history panel (audit log, ADR-0033) —
> **UM1** (the Stacks detail's History tab lists the stack's terminal outcomes
> from `/api/audit`) — driven by real
> deploys (startup + a webhook bump). **Mask N** (§4.15) covers the self-heal row
> detail (ADR-0029) — **UN1** (a `healed` row has an empty Change cell;
> clicking it opens the deploy detail on its Drift tab, which lists the drifted
> service but not the healthy one) — driving the
> real self-heal loop with a mixed healthy/unhealthy service snapshot.

## 1. Scope & boundaries

**Layered coverage.** Each layer owns what only it can prove; no layer
re-tests a lower layer's logic.

| Layer | Owns | Where |
| --- | --- | --- |
| Unit | Pure logic, exact docker/git argv via injected `Runner` fakes | `internal/**/*_test.go` |
| Integration | Real `git` against a local repo; real `os/exec` boundary | `internal/git/integration_test.go`, `internal/command/runner_test.go` |
| E2E (pipeline) | The real compiled binary wiring: config → servers → webhook → git sync → change detection → docker invocation → `state.yaml` → SSE/metrics/healthz | `e2e/` |
| **E2E (UI)** — *primary* | The embedded Web UI rendering live SSE state in a real browser: every mask's behaviour + visual baseline | `e2e/ui/` (Playwright) |

**In scope**
- The real `skipper` binary as a subprocess, real `git` from a local origin,
  a **scriptable stub `docker`** on `PATH` (see §3) — the backend that the UI
  is driven against.
- Every UI mask (Deploys, Logs, Autosync drawer, global chrome), asserted at
  two levels: **behaviour** (DOM state, persisted `localStorage`, server state
  via `/api/*`) and **visual snapshots** (per-mask baseline images).
- Deterministic generation of every deploy status the UI renders
  (`deploying`/`success`/`failed`/`rolled_back`/`skipped`/`queued`) via the
  scriptable stub docker + git commits (recipes in §3).

**Out of scope (owned elsewhere or excluded)**
- Re-asserting exact docker/git argv permutations — unit tests own this.
- A real Docker daemon / real containers — replaced by the stub docker.
- `nixos-rebuild` — needs a NixOS host + transient systemd unit; unit-tested
  only (`internal/nixos`); **n/a** for E2E.
- Real webhook providers — payloads are crafted and HMAC-signed directly.

## 2. Tool choice & rationale

**Backend driver: a Go test that runs the real binary as a subprocess.**
No new Go dependency; matches the repo's "real commands are the deliberate
exception" stance. Running the compiled binary (not an in-process mux) exercises
`main.go` flag parsing, config load, startup sync, and graceful shutdown. It
serves double duty: it is both the pipeline E2E suite (§4 P-cases) and the
backend the Playwright UI suite drives.

- **Stub `docker` on `PATH`, real `git`.** A generated `docker` script records
  argv and exits with a scriptable outcome (§3), keeping E2E hermetic and fast.
  `git` runs for real against a local origin repo. The exact argv is already
  unit-covered; E2E's value is the wiring and the UI it feeds.

**UI: Playwright + visual snapshots.** The UI's whole job is rendering live SSE
state and interactive, `localStorage`-persisted controls — genuinely
browser-shaped and unassertable at the HTTP layer. Playwright drives it against
the real binary. Snapshots additionally guard pure CSS/theme regressions a
behaviour assertion would miss. Snapshot flakiness is controlled per §5.

## 3. Test environment & fixtures

Shared harness (Go `e2e` package + a Playwright project pointed at the same
binary):

- **Origin repo** (`t.TempDir()`): `git init -b main`, one or more stack dirs
  each with a `docker-compose.yml`, committed. Tests advance it with new commits
  to simulate pushes. (Mirrors `makeOriginRepo` in `git/integration_test.go`.)
- **Scriptable stub `docker`** on a temp dir prepended to `PATH`. It lives in
  **one file, `e2e/fixtures/docker-stub.sh`**, that both harnesses install — the
  Go one embeds it, the Playwright one reads it — so a change reaches both
  suites instead of one copy quietly drifting from the other. Behaviour via env
  vars, so one stub drives every UI status:
  - always appends `"$@"` to `$DOCKER_LOG` (one line per invocation);
  - `STUB_DOCKER_UI=1` → enable the branches only the UI suite needs (orphan
    listings, container logs, per-stack health `ps`, the app-link detector's
    labelled `ps` + label `inspect`). The Playwright harness sets it; the Go
    harness does not, and without it the stub behaves exactly as that suite's
    own copy did;
  - `STUB_DOCKER_FAIL_ON=<subcmd>` → exit non-zero when args contain that
    subcommand (e.g. `up`);
  - `STUB_DOCKER_FAIL_NTH_UP=<n>[,<n>…]` → fail on the listed `compose … up`
    invocations (one value lets a rollback `up` succeed while the deploy `up`
    fails → `rolled_back`; a list also fails a health-gated rollback `up` →
    `rolled_back_unhealthy`);
  - `STUB_DOCKER_HOLD_UP=<path>` → block on `up` until the file appears, so the
    `deploying` state can be observed, then released.
  - `STUB_DOCKER_ECHO=<line>` → print `<line>` to stdout on `up`, so the
    captured child-process output reaches the log ring (drives the `cmd-prefix`).
  - `STUB_DOCKER_ROLLOUT_FILE=<path>` → a rollout service's container table,
    answered to `compose ps --format json`: the first plain `up` starts `old`, a
    `--scale` up adds a `canary` (healthy, or `STUB_DOCKER_CANARY_HEALTH`), `rm -- <id>` drops one (P24, P25, P36). An
    `up` of `worker` alone gives it a new container (P52).
  - `STUB_DOCKER_READINESS_FILE=<path>` → once the file exists, answers the
    readiness wait's `compose ps --all` with its JSON lines; absent, the read is
    empty and counts as ready (P26).
  - `STUB_DOCKER_HEALTHCHECK=<json>` → the healthcheck `docker inspect` reports
    for a running container without a health value; default none (P42).
- **Stored log filter.** A fresh browser opens the Logs view on `Problems`, so
  the Playwright fixture seeds the stored filter "everything" (`logQuickFilters`,
  only when the key is missing) and every mask sees every line. The option
  `seedLogFilters: false` switches it off.
- **Folded Stacks group.** `Parked or not deployed yet` starts folded, so a mask
  that looks at parked rows sets `seedParkedOpen: true` (stores `rosterUnfolded`,
  only when the key is missing).
- **Start view.** A fresh browser opens on Now, so the fixture seeds
  `localStorage.activeView` with the option `startView` (default `deploys`),
  only when the key is missing; `startView: null` seeds nothing.
- **Activity mode.** Activity opens on Pushes, so the fixture seeds
  `localStorage.activityMode` with the option `activityMode` (default `deploys`,
  the list of rows), only when the key is missing; `activityMode: null` seeds
  nothing.
- **Failure attachments.** A failed test attaches the instance's stdout/stderr
  (`skipper-output`) *and* the UI's own diagnostics (`ui-notes`, read from
  `window.__uiNotes`). Both are collected **after** the test finishes, never
  subscribed to while it runs: attaching a console or network listener is itself
  enough to change the timing of a race, which is how the UC11 investigation
  repeatedly lost its own flake (T8).
- **Teardown kills every process group skipper started.** Each skipper starts as
  the leader of its own process group, and each command it runs leads another.
  `stop()` stops skipper's group and the groups of its descendants, SIGKILLs
  them all and waits until no member is left running (`fixtures/procgroup.ts`).
  Killing only skipper orphaned a stub `docker` or hook that kept writing into
  the temp tree while it was removed (`ENOTEMPTY` in the leak check). A command
  whose skipper already died has no parent link left and is not found. Zombies
  don't count: a container whose PID 1 does not reap keeps them forever.
- **No retries.** `retries` is 0 everywhere, CI included: a test that fails
  only sometimes is missing a deterministic seam, and a re-run would hide it.
  A failed test keeps its trace (`retain-on-failure`).
- **Stolen ports retry the launch.** The harness reserves ports by binding
  port 0 and releasing again, so between the release and skipper's (or a peer
  stub's) own bind another process can take the port — they come from the same
  ephemeral range every outbound connection draws from, and parallel workers
  make that a real, ~once-per-thousand event. `Skipper.start` detects the theft
  deterministically (skipper exits with its bind error — `waitFor` fails fast
  on a dead process instead of spinning out its deadline — or a stub's listen
  rejects with `EADDRINUSE`) and relaunches on fresh ports, up to three
  attempts; any other failure propagates immediately. Each attempt also gets a
  freshly scaffolded workspace (`retryOnFreshWorkspace`): skipper runs its
  startup deploy before it binds the port, so a reused state dir would make
  the relaunched instance skip every stack as unchanged. `relaunch()` deliberately
  keeps its ports (the browser's origin must survive), so it carries the
  residual risk.
- **Fonts settle before interaction.** The `page` fixture awaits
  `document.fonts.ready` after every navigation (`goto` and `reload`): the
  web fonts' `font-display: swap`
  is the page's one late reflow, and a swap between Playwright computing a click
  point and dispatching it moves the target out from under the click (the UC11
  root cause — the queue empty-note wraps to a second line when JetBrains Mono
  lands). Interacting with the autosync or Hosts drawer additionally waits for its
  `data-settled` attribute (the open transition's end, see `UI_SPEC.md`).
- **Lint** (`make e2e-ui-lint`): type-aware ESLint over the suite. The rule that
  earns it is `no-floating-promises` — a forgotten `await` on an assertion makes
  a test pass without checking anything, and a vacuously green test is worse
  than none. Deliberately no Prettier: like `app.css`, the suite keeps its
  hand-written style.
- **Config file** (`e2e.yml`, temp dir): `repo_url` → local origin,
  `repo_dir`/`stacks_base_dir` → temp dirs, `ui_enabled: true`, free
  `port`/`metrics_port`, known `webhook_secret`, small
  `command_timeout_seconds`. State dir is `state_dir`, defaulting to `filepath.Dir(repo_dir)`.
- **Binary**: built once (`go build -o` a temp path), launched with
  `-config e2e.yml`; readiness gated by polling `/healthz`; torn down with
  SIGTERM + wait.
- **Signed-webhook helper**: HMAC-SHA256 hex over the JSON body →
  `X-Gitea-Signature`.

**Deterministic status recipes** (how each UI status is produced through the
real backend):

| Status | Recipe |
| --- | --- |
| `success` | commit a stack change → signed webhook → stub `up` exits 0 |
| `skipped` | webhook again with no new commit |
| `deploying` | `STUB_DOCKER_HOLD_UP` set → row stays `deploying` until released |
| `failed` | first deploy of a stack, `STUB_DOCKER_FAIL_ON=up` (no prior commit → rollback unavailable → `failed`) |
| `rolled_back` | one successful deploy first (sets `LastDeployedCommit`), then a change with `STUB_DOCKER_FAIL_NTH_UP=1` (initial `up` fails, rollback `up` succeeds) |
| `rolled_back_unhealthy` | like `rolled_back`, but the stack has a `deploy_health_check:` section and `STUB_DOCKER_FAIL_NTH_UP` lists the deploy, rollback **and** roll-forward `up` (e.g. `2,3,4` counting the startup deploy) — the health-gated rollback `up` fails, and so does the one roll-forward |
| `queued` | pause autosync (config-as-code or `POST /api/autosync`), then commit + webhook |

**Selector prerequisite (`data-testid`).** The UI has stable `id`s but no
`data-testid`, and rows are keyed by dynamic `event_id`. Add a refactor-proof
`data-testid` set and record it in `UI_SPEC.md`. Playwright selects only on
these, never on text/CSS. Minimum set:

- Deploys: `deploy-row` (+ `data-stack`, `data-status`), `status-badge`,
  `cause-line`, `change-more`, `row-sha`, `detail-panel`, `files-panel`, `diff-panel`, `empty-state`,
  `stack-icon`, and a `time-cell`/`duration-cell` marker for snapshot masking.
- Logs: `logs-panel`, `logs-live`, `logs-stat`, `log-line` (+ `data-level`),
  `level-badge`, `stack-prefix`, `cmd-prefix`, `diff-pill`, `log-search`,
  `log-wrap`, `log-fs`.
- Autosync: `autosync-btn`, `pending-pill`, `autosync-drawer`, `global-switch`,
  `stack-switch` (+ `data-stack`), `queue-item` (+ `wait-cell` for masking).
- Chrome: `view-toggle`, `more-btn`, `view-options` (the More popover, +
  `autosync-btn`, `theme-toggle`, `time-mode`, `manual-link`),
  `conn-indicator` (+ `data-state`), `deploy-indicator`.

### Temp dirs never outlive the run

Anything a test, script or CI helper creates under the OS temp dir is removed on
success, failure and interrupt — a leak exhausts `/tmp`'s inodes for every other
job on the host.

- Go tests use `t.TempDir()`; `e2e`'s `TestMain` builds the binary into a dir its
  deferred removal clears on every exit path.
- Playwright: `fixtures/tempdirs.ts` (`TempDirs`) records every dir it creates.
  The `skipper` fixture calls `dispose()` in a `finally` and then fails the test
  if `workspaces.leaked()` is non-empty; `globalSetup` builds the binary into a
  per-run dir that its returned teardown removes; `ue-pwa` removes its updated
  binary in `afterAll`. `fixtures/tempdirs.test.ts` (run by `make ui-unit`)
  proves removal after a success and after a forced failure.
- `scripts/ui-preview.mjs` removes its tree on `exit` and on SIGINT/SIGTERM/SIGHUP;
  `make ui-preview-smoke` runs it with a fresh `TMPDIR` and fails if anything is left.

## 4. Test cases (Given/When/Then)

### 4.1 Pipeline (Go, `//go:build e2e`)

Backend wiring, independent of the browser. These also validate the harness the
UI suite reuses.

- **P1 — Smoke: webhook triggers a real deploy** *(harness proof)*. Given the
  binary runs against a local origin with one changed stack. When a signed
  `POST /webhook` for `main` arrives. Then `202`; stub docker log shows
  `compose … up -d` for the stack; `state.yaml` records its hashes.
- **P2 — Unchanged stack skipped.** After P1, an identical webhook → no new
  `up -d`; SSE event `skipped`.
- **P3 — Startup sync.** A pending change present at boot deploys on startup
  without any webhook.
- **P4 — Invalid signature → 401.** `skipper_webhooks_rejected_total{reason="signature"}`
  rises and `skipper_webhooks_received_total` does not; a valid push afterwards
  deploys exactly once.
- **P5 — Wrong branch → 200 ignored.** The ignored push moves neither the stub
  docker log nor the deploy counters; a following valid push emits a second
  `success` (not `skipped`), proving the ignored one deployed nothing.
- **Include/extends hashing and the later-canary rollout restore** have no pipeline case on purpose: the stub docker cannot run `include:` resolution or a multi-service canary, so both are covered at the unit layer (`TestHashStackInputs_TracksIncludedAndExtendedComposeFiles`, `TestRollout_SecondCanaryFailureRestoresAlreadySwitchedServices`) against the exact argv. So are the in-place deploy of a rollout stack with an `include:` (`TestRollout_RollsOnlyWhenEveryServiceIsKnown`), the removal of a service deleted from Git (`TestRollout_RemovesADeletedServiceWhenAllOthersAreRolled`), the removal of a stopped container before the canary (`TestRollout_RemovesAStoppedContainerBeforeTheCanary`), the drain after a cancelled run (`TestRollService_CancelledDrainStillRemovesTheOldContainer`) and one-off containers (`TestRollout_AOneOffContainerIsNoReplica`): the stub does not model orphans, stopped or one-off containers, nor a shutdown during the drain.
- **P6 — `/healthz`** 200 on good sync, 503 with the error on a failing sync.
- **P7 — `/metrics`** exposes `skipper_webhooks_received_total` and a
  deploy-triggered counter for the stack.
- **P8 — Rollback** (`STUB_DOCKER_FAIL_NTH_UP=1`): stub log shows the rollback
  `up -d` against the previous compose; SSE event `rolled_back`.
- **P9 — Autosync-paused → queued**: a push changing two stacks gives their
  events one `run` and the pushed commit as `head`, deployed and paused alike.
  Paused: SSE `queued`, no `up -d`, `state.yaml` unchanged for the stack,
  `/api/queue` lists it. A second webhook leaves one `queued` event per stack in
  `/api/v1/deploys`, with `supersedes_id` and the first `run` and `head`.
  `GET /api/v1/stacks/{stack}/pending` answers the record with its diff, and the
  snapshot's roster entry carries `pending_change` without one.
- **P13 — Held change waits for a retry** (ADR-0062, `STUB_DOCKER_FAIL_NTH_UP=2`):
  after a `rolled_back`, a webhook for the same commit reports SSE `held` with
  no new `up -d` and `skipper_stack_held{stack}` = 1; while autosync is paused a
  retry answers `409`, and resuming reports `held` again with no `up -d`; `POST
  /api/stacks/<name>/retry` → `202`, the change deploys (`success`), the gauge
  is deleted, and a further retry answers `409`.
- **P14 — A failed build names its cause** (ADR-0063, `STUB_DOCKER_FAIL_BUILDS=2`):
  a pushed Dockerfile whose `RUN` step fails emits a `failed` event whose error
  carries the apt error line and BuildKit's verdict, not only `exit status 1`;
  a second attempt (a retry, since the failure backs off — ADR-0064), whose stub
  output differs only in the elapsed stamp, emits the identical text.
- **P15 — A failure before start backs off, then holds** (ADR-0064,
  `STUB_DOCKER_FAIL_BUILDS=3`): after the first failed build a webhook for the
  same commit reports SSE `held` with no new `build` and no
  `skipper_stack_held`; two retries are the second and third failures, after
  which the gauge is `1` and a webhook again builds nothing; a push that fixes
  the Dockerfile deploys (`success`) and the gauge is deleted.
- **P16 — A failing health probe rolls back unhealthy** (ADR-0022, ADR-0072): a
  stack with `deploy_health_check: {url, timeout_seconds: 1}` deploys while a
  local probe server answers 2xx; once it answers `503`, a pushed change fails
  the gate, the rollback reruns it and fails too, and so does the one
  roll-forward → SSE `rolled_back_unhealthy` (never `rolled_back`), with exactly
  four `up -d` (startup, deploy, rollback, roll-forward).
- **P17 — The deploy gate is inferred from a compose `healthcheck:`** (ADR-0046,
  ADR-0072): with no `deploy_health_check`, a pushed compose that gains a
  `healthcheck:` is followed by skipper's own readiness read (`compose ps
  --all`; the startup deploy has none), while a sibling stack without one is
  never read; no `up` carries compose's `--wait`.
- **P18 — `deploy_health_check: false` suppresses the inferred gate** (ADR-0049):
  with that key on a stack, a pushed compose that gains a `healthcheck:` still
  deploys with a plain `up -d` and no readiness read, unlike P17.
- **P19 — `rollback: false` leaves the failure held** (ADR-0050,
  `STUB_DOCKER_FAIL_NTH_UP=2`): with that key on a stack, a pushed change whose
  `up` fails emits SSE `failed` (never `rolled_back`), runs exactly two `up -d`
  (startup, deploy) and no `down`, and `skipper_stack_held{stack}` = 1.
- **P20 — The bootstrap run skips `pull` and `build --pull`** (ADR-0051): with an
  empty state, a fresh instance with an image stack and a `build:` stack starts
  with no `pull` and a `build` that carries no `--pull`; a pushed image bump and
  a pushed base-image change then deploy with `pull` and `build --pull`.
- **P21 — A revert releases a held change** (ADR-0068, `STUB_DOCKER_FAIL_NTH_UP=2`):
  after a rollback holds the change, a pushed revert converges `web` with exactly
  one more `up -d --remove-orphans` and `skipper_stack_held{stack}` is deleted.
- **P22 — A failed converge keeps the hold** (ADR-0068,
  `STUB_DOCKER_FAIL_NTH_UP=2,4`): the revert's converge `up` fails, SSE `failed`
  is emitted and `skipper_stack_held{stack}` stays 1.
- **P23 — A failing `post_deploy` hook holds the change** (ADR-0062): with every
  `up` succeeding, a pushed change whose `post_deploy` hook fails emits SSE
  `rolled_back` and raises `skipper_stack_held{stack}` = 1 with exactly three
  `up -d` (startup, deploy, rollback); a second webhook for the same commit
  emits `held` and runs no further `up`.
- **P24 — A rollout cuts over without a gap** (ADR-0040,
  `STUB_DOCKER_ROLLOUT_FILE`): a stack with `rollout: {services: [app]}` whose
  service is routed by Traefik labels (no host port, a `healthcheck:`) starts
  with a plain `up`; a pushed image bump then runs exactly `up --remove-orphans
  --no-deps --no-recreate --scale app=2`, `stop -- old` and `rm -- old`, in that order, and reports
  `success` (never `rolled_back`).
- **P25 — An unhealthy canary keeps the old container** (ADR-0040,
  `STUB_DOCKER_CANARY_HEALTH=unhealthy`): the same stack with
  `health_timeout_seconds: 1` runs the same scale-up as P24, then
  `stop -- canary` and `rm -- canary` and nothing else — the old container is
  never stopped, no git-restore `up` — emits `rolled_back`, and the container
  table holds only `old`.
- **P26 — A still-starting container is held, not rolled back** (ADR-0072,
  `STUB_DOCKER_READINESS_FILE`): with `deploy_health_check.timeout_seconds: 1`
  and the container scripted `starting`, a pushed bump emits `failed` whose
  error says `still starting`, `not rolled back` and names
  `POST /api/stacks/web/retry`; no rollback or roll-forward `up` runs and
  `skipper_stack_held{web}` is 1. Once the container reads `healthy`, a retry
  deploys it (`success`).
- **P27 — A success is notified** (ADR-0020): with a `generic` notification
  target at a local recorder, the startup deploy and a pushed image bump each
  POST a `success` payload for `web`.
- **P28 — A failure is notified** (ADR-0020, `STUB_DOCKER_FAIL_NTH_UP=2`): with
  `rollback: false`, the failed deploy POSTs one `failed` payload carrying the
  error and no `rolled_back`.
- **P29 — A rollback is notified** (ADR-0020, `STUB_DOCKER_FAIL_NTH_UP=2`): the
  failed deploy POSTs one `rolled_back` payload, no `failed`, and no second
  `success` beyond the startup one.
- **P30 — A newer tag is notified** (ADR-0054): `web` runs `<loopback
  registry>/app:1.0` and the local registry lists `1.1`; with
  `update_check.notify: true` one `"type": "update"` payload (`latest: 1.1`) is
  POSTed to the generic target.
- **P31 — Updates do not notify by default** (ADR-0054): same setup without
  `notify`; the gauge `skipper_updates_available` reaches 1 (the check ran) and
  nothing is POSTed.
- **P46 — A major version is notified beside the update** (ADR-0054): P30's
  setup with `2.0` listed too; two `"type": "update"` payloads are POSTed,
  `latest: 1.1` and then `latest: 2.0`.
- **P50 — An ignored tag is not announced** (ADR-0054): P30's setup with `1.2`
  listed too and under `update_check.ignore` of `web`/`app`; the `update`
  payload says `latest: 1.1` and the `stacks` state event names `1.2` under
  `updates.hidden`.
- **P54 — What an update needs is served**: P31's setup; the `stacks` state
  event carries `update_notes` for `web`/`app` (`1.1`, `no_notes`) and
  `GET /api/v1/update-notes/web/app` returns the record.
- **P47 — A lasting sync outage is notified once, and its end** (ADR-0020): with
  a generic target, the origin is moved away and three webhook runs fail to
  sync; one `"type": "sync"`, `failed: true`, `failures: 3` payload is POSTed.
  With the origin restored the next run POSTs one `failed: false` payload.
- **P51 — A notification links to the stack**: with `ui_url` and `ntfy`
  targets for deploys and `health_watch`, the startup deploy message (a digest
  of one success) and the unhealthy alert for `web` each carry the
  `Open in skipper` view action to `<ui_url>/#stacks/web`.
- **P32 — `allowed_hosts` guards the UI, not the core routes** (ADR-0067): with
  `allowed_hosts: [skipper.example]`, `GET /` and `GET /api/audit` answer 200
  for that Host and 421 for `evil.example`, while `/healthz` stays 200 and an
  unsigned `POST /webhook` gets 401 (the handler, not the Host guard) under the
  foreign Host.
- **P33 — An unknown config key fails startup** (ADR-0043): a `skipper.yml`
  with `no_such_setting: true` makes the binary exit 1 and name the key in its
  output.
- **P34 — A run's successes are one digest** (notification-digest-spec): with
  a `generic` target and stacks `api` and `web`, the startup run POSTs one
  `"kind": "run_digest"` payload listing `[api web]` with both events, and no
  single `success` payload.
- **P35 — `rollback: patch_only` gates by the update level** (ADR-0074,
  `STUB_DOCKER_FAIL_NTH_UP=2`): with that key on a stack, a failed patch bump
  (`1.25.1 -> 1.25.2`) is `rolled_back` with three `up -d`, while a failed minor
  bump (`1.25 -> 1.26`) emits `failed` naming `app 1.25 -> 1.26 is a minor
  update`, runs exactly two `up -d`, and `skipper_stack_held{stack}` = 1.
- **P36 — A still-starting canary is kept and held** (ADR-0072,
  `STUB_DOCKER_CANARY_HEALTH=starting`): the P25 stack with
  `health_timeout_seconds: 1` emits `failed` (never `rolled_back`) whose error
  says `still starting`, that the canary keeps running, `not rolled back`, the
  retry endpoint and the timeout's shortfall against the healthcheck budget; no
  `stop`/`rm` runs, the container table holds `old` and `canary`, and
  `skipper_stack_held{web}` = 1.
- **P37 — skipper-mcp explains a held change** (ADR-0075): the built
  `skipper-mcp` runs over stdio against the P-harness skipper after a
  still-starting deploy is held; `skipper_overview` lists `web` under
  attention, `skipper_explain` leads with `held_after_start` saying `not rolled
  back` and names `POST /api/stacks/web/retry` in its next steps, and
  `skipper_metrics` reads `skipper_stack_held{web}` = 1 from the metrics port.
  The `host` argument and explain's other rules are covered by unit tests over fakes only.
  The mutating tools (`skipper_retry`, `skipper_autosync`) stay at the unit layer:
  their confirmation needs an elicitation-capable client, and the in-process
  tests already drive the real SDK client against skipper's own handlers.
- **P10 — Health watch journey** (ADR-0031, `STUB_DOCKER_HEALTH_FILE`): with a
  `health_watch` block and a local generic target, the baseline observation
  never alerts; flipping the stub's health table to `unhealthy` POSTs a
  `"type": "health"` alert (deploy-correlated via the startup deploy), flipping
  back POSTs the recovery, and `healthwatch.yaml` records the phases. This is
  the config→wiring→watcher→alerter through-line the unit tests cannot see.
- **P11 — Health watch alert cooldown** (ADR-0031): with
  `alert_cooldown_seconds: 3600`, the first unhealthy alert and its recovery are
  both POSTed; a repeat failure inside the cooldown is persisted in
  `healthwatch.yaml` as `suppressed: true` while the recorder still counts
  exactly two alerts.
- **P12 — Dependency ordering** (ADR-0032): with `app` depending on `db`, a push
  changing both fails `db`'s `up` (`STUB_DOCKER_FAIL_NTH_UP=3`); `app` gets a
  `blocked` event and no `up`, `/api/queue` lists it, and
  `skipper_deploys_blocked_total{stack="app"}` is at least 1.

- **P38 — A refused state file deploys nothing** (ADR-0076): after a run, the
  `version` in `state.yaml` is raised to 99 and skipper restarted; a `_config`
  `failed` event names version 99, `web` gets no further `up`, and the file is
  byte-identical afterwards.
- **P39 — A moved `repo_dir` redeploys nothing** (ADR-0076): restarted with
  `repo_dir` pointing at a new path and an explicit `state_dir`, skipper clones
  afresh, `web` is `skipped` and no further `up` runs.
- **P40 — Shutdown drains a reconcile-started deploy** (ADR-0014): with
  `reconcile_interval_seconds: 1`, a push without webhook and the stub's `up`
  held, SIGINT arrives; once skipper waits for the deploy the `up` is released,
  skipper exits cleanly and `state.yaml` records the new compose hash.
- **P41 — A changed network recreates the containers** (ADR-0078): a push that
  only changes the `subnet` of the stack's own network runs `up` with
  `--force-recreate` and ends in `success`; the image bump pushed after it runs
  a plain `up`.
- **P42 — A crash loop with a healthcheck is no success** (ADR-0072): the
  readiness read lists the container as `running` without a health value while
  the container has a healthcheck (`STUB_DOCKER_HEALTHCHECK`); after the 1s
  budget the deploy is `failed` (`still starting`) and held, with no `success`.
- **P43 — Shutdown drains a self-heal** (ADR-0029): with two degraded
  `self_heal` stacks and SIGINT while the first heal `up` is held, that `up`
  finishes and the second stack is not healed.
- **P44 — A server failure exits** (ADR-0029): with the webhook port taken,
  skipper stops its loops and exits with status 1.
- **P45 — Shutdown kills an open log stream** (ADR-0037): with a container-log
  stream open and the stub `docker` holding a plugin-like child
  (`STUB_DOCKER_LOGS_PLUGIN_FIFO`), SIGINT ends skipper and that child with it.
- **P48 — A pushed commit is reported applied** (ADR-0039): after a webhook,
  `GET /api/v1/commits/{sha}` for the pushed commit answers `applied` and lists
  `web` as `applied`.
- **P49 — The health poll reports a host change** (ADR-0079): with the health
  watch keeping the poll running, a second container added by hand sets
  `skipper_stack_deviation` for `web`, and removing it deletes the series. A
  notification target receives the difference message and then the all clear.

- **P52 — A failed canary restores the other services** (ADR-0040): P25's
  stack with a `worker` beside the rolled `app`; a pushed bump ups `worker`,
  removes the unhealthy canary and ups `worker` alone from the restored compose
  file. It reports `rolled_back`, and the `old` container of `app` still runs.
- **P53 — A rollback passes the override file** (ADR-0004,
  `STUB_DOCKER_FAIL_NTH_UP=2`): a push deletes `docker-compose.override.yml` and
  bumps the image; the failing deploy passes no `-f`, the rollback passes the
  restored compose file and the restored override.
- **P55 — Override, deletion and remote build deploy** (ADR-0002): with
  `watch_dirs` on `web`, four pushes each deploy once: one adds
  `docker-compose.override.yml` with a remote `build:`, one moves that build to
  another ref (both also run `build`), one deletes the override and one deletes
  a watched file.

### 4.2 UI — Maske A: Deploys-View (Playwright)

- **UA1 — Row lifecycle.** Given the UI is open. When a stack deploys
  (`deploying` held, then released to `success`). Then a `deploy-row` for the
  stack appears newest-first, shows `deploying`, then mutates in-place to
  `success` (same row, not a duplicate). *Snapshot: table after success.*
- **UA2 — Status badges.** Drive each rendered status via §3 recipes. Then each
  `deploy-row` carries the correct `data-status` + `status-badge`
  (`success`/`failed`/`rolled_back`/`rolled_back_unhealthy`/`queued`/`deploying`).
  (No snapshot — the six statuses need separate instances; the badges are
  behaviour-asserted here and the table's dark/light rendering is snapshotted by
  UA1/UD1.)
- **UA3 — Skipped deploys never render.** An unchanged stack emits a `skipped`
  event, but no `deploy-row` is created for it (proven by ordering against a
  later real deploy); there is no skip-filter control.
- **UA4 — Time mode.** Toggle switches Time cells relative↔absolute and persists
  across reload (`localStorage timeMode`).
- **UA5 — Stack icon + monogram fallback.** A resolvable icon renders in
  `stack-icon`; a stack whose icon 404s falls back to the monogram chip (no
  broken image).
- **UA7 — Row detail.** For an event with `changed_files`, clicking the row
  opens its deploy detail (`detail-panel`, in the side column at the suite's
  1280 px) on its
  Changes tab with the `files-panel`; clicking again closes it.
- **UA8 — Diff panel.** For a `has_diffs` event, clicking the row fetches
  `/api/events/{id}/diffs` and renders `diff-panel` inside the deploy detail with
  additions/deletions/hunk colouring. *Snapshot pending the owner's look at the
  new panel.*
- **UA9 — Failed deploy detail.** Clicking a `failed` row opens its deploy
  detail: `detail-verdict` (`Failed at docker compose up`) comes before
  `detail-facts`, and the Output tab's `deploy-output` carries the error.
- **UA10 — Empty state.** A fresh UI with no events shows `empty-state`.
- **UA11 — Queued row replaced on resume.** With autosync paused globally, a
  pushed image bump leaves a `queued` row beside the startup success; resuming
  drains the queue and the stack deploys, so `web` shows two `success` rows and
  no `queued` one — the stale row is replaced, not left standing.
- **UA12 — Queued row diff.** The paused stack's `queued` row is flagged
  `data-has-diffs`; clicking it fetches `/api/events/{id}/diffs` and opens the
  `diff-panel` (not the plain `files-panel`) with `nginx:1.25` as the deleted
  and `nginx:1.26` as the added line.
- **UA13 — Deploy detail tabs by keyboard.** A failed row's deploy detail
  follows the ARIA tabs pattern like UBC9: End selects and focuses the last tab
  and the `tabpanel` is `aria-labelledby` it; ArrowRight wraps to the first.
  Verified to fail without the deploy panel's keydown handler.
- **UA14 — Deploy row by keyboard.** A failed row's `.row-toggle` (its stack
  name, `role=button`) opens the deploy detail on Enter and flips
  `aria-expanded`; Escape from a detail tab closes it, resets `aria-expanded`
  and returns the focus to the toggle; reopened, Escape on the toggle itself
  closes it too.

### 4.3 UI — Maske B: Logs-View

- **UB1 — View toggle.** `deploys`↔`logs` switches the visible view and persists
  (`localStorage activeView`).
- **UB2 — Log lines + level badges.** Log SSE lines render as `log-line` with the
  correct `data-level` / `level-badge`. Driven end-to-end against the real
  backend: a failing startup deploy yields INFO + ERROR lines and a bad-signature
  webhook adds a WARN. DEBUG is out of scope — the default slog handler filters
  below INFO and skipper has no log-level toggle, so it can never reach the ring.
  (No snapshot — real log output is nondeterministic; see §5.)
- **UB5 — Prefixes.** A structured deploy line with a `stack` attr renders the
  accent `stack-prefix` next to its level badge; a child-process line
  (`cmd`+`stream`) renders the muted `cmd-prefix` and no level badge. Both come
  from one failing startup deploy against the real backend: `STUB_DOCKER_ECHO`
  makes the stub `docker` print a line on `up` (captured as a `[docker]` child
  line, `data-level="cmd"`), while the same failing `up` emits the `[web]`
  stack-tagged ERROR line — the two prefix shapes are asserted end-to-end.
- **UB6 — Diff pill in logs.** A `deploy complete` line carries the deploy event's
  `event_id`, rendered as a `diff-pill`; clicking it fetches
  `/api/events/{id}/diffs` and inserts the same `diff-panel` directly below the log
  line, and clicking again collapses it — the log-view twin of UA8. Driven against
  the real backend: a second deploy (webhook bumping the compose image) is the first
  with a prior commit to diff against, so its `deploy complete` line — the newest,
  hence topmost in the fixed newest-first order — is the one whose pill expands a
  populated panel (`nginx:1.26`), not the plain "No diff recorded" note.
- **UB7 — Fatal-stream recovery.** The `/api/logs` stream has no connection
  indicator, so a fatal error must recover silently. A `page.route` fulfils
  `/api/logs` with a 503 so the reconnect closes `EventSource` for good; after a
  kill/relaunch the pane resumes only if the page's own capped-backoff retry
  re-opens the stream. Proven by the rejected-webhook WARN-line count *growing* past the pre-drop
  line (the persisted old line alone would pass a mere presence check). Fails
  without the manual retry — the browser never comes back from CLOSED. The events
  twin is UD10.
- **UB8 — Panel controls, no popover.** The view is styled as a page-sized
  `clog-panel` (same header chrome as the Stacks/Deploys container-log popup —
  see §4.21), so `log-search` / `log-wrap` / `log-fs` sit directly in its own
  header and are visible without opening anything (`view-options` stays
  hidden). Search reveals `log-filter-wrap` via type-to-search or by clicking
  the tool; clicking the tool again closes it and clears the query (no separate
  clear button, unlike `deploy-filter`). Wrap/fullscreen light their own `.on`
  state on the tool itself; `Esc` exits fullscreen.
- **UB9 — Live/pause pill.** `logs-live` freezes the pane without dropping
  anything — unlike the container-log panel's pause, which drops lines
  outright. Two lines are streamed in (real backend, bad-signature webhooks)
  while paused and proven absent from the DOM (`log-line` count unchanged);
  going live again catches both up in one render, as one folded line. `logs-stat` tracks
  live/paused text in the panel footer.
- **UB10 — Live/pause pill, keyboard.** `logs-live` is a `role="button"` span
  (tabindex 0), so it must activate on Enter and Space, not only a mouse click.
  The pill is focused, `Enter` pauses it (`paused` class + `logs-stat` text) and
  `Space` resumes it — proving both activation keys are wired.
- **UB11 — Identical lines fold.** Rejected webhooks (at most five per case, the
  server throttles from the sixth) produce identical warnings. "Identical lines
  fold into one with a count": three give one line with `data-count="3"` and the
  `log-fold` note; a fourth grows that row while a search keeps its mark and hit
  count. "A different line in between ends the fold": two, an info line (push to
  another branch), one more give counts 2, 1 and 1. "A filter that hides the line
  in between folds across it": the `Problems` chip turns the same four into one
  line with count 3, and `Everything` splits it again.
- **UB12 — Filtering while paused.** A quick-filter change renders the window
  again but shows nothing that arrived during the pause (arrival is counted on
  the `EventSource` first); going live shows the folded count.
- **UB13 — Stack prefix focus.** Filtering by `Enter` on a `[stack]` prefix, and
  removing the filter again, keeps the focus on that prefix although the window
  is rendered again.
- **UB14 — A folded line fits.** At 360×800, 390×844 and 1194×834 the fold note
  is wholly in view, the document does not scroll sideways and no element of the
  Logs view ends past the viewport (only an inline diff scrolls, in its block).
- **UB15 — Live arrivals into a fold.** With the `Problems` chip on, a repeat folds
  across the hidden info line and the grown row moves behind it; scrolled to the
  top, the new-lines pill counts folded arrivals.
- **UB16 — Diff panel across a re-render.** An open diff panel survives a filter
  change, and `Retry` on a failed diff load still opens it after one.
- **UB17 — Loading older lines.** With a stubbed stream of 600 lines, scrolling
  to the top adds the older 100 above and keeps the rendered line elements.
- **UB18 — A fresh browser opens on Problems.** Without a stored filter the
  `Problems` chip is active, a rejected webhook's warning is shown, the count's
  total exceeds what is shown, no info line is visible and nothing is stored.
- **UB19 — An empty result.** `Errors` without an error shows `No line matches.`,
  also after a warning arrives; `Show everything` reveals the lines, clears the
  kind chip, the stack chip and the search and is remembered after a reload. A search without a
  hit shows the same state until it is cleared.
- **UB20 — A stored choice wins.** `Errors` is still active after a reload.
- **UB21 — Hook log on a fresh browser.** The Logs view's filters do not hide
  the lines of the inline hook log.
- **UB22 — An old problem stays.** With a stubbed stream of one warning and 599
  info lines, the warning is on screen, also after a filter change. With 600 info
  lines and 500 warnings behind it, scrolling to the top loads the old warning.
- **UB23 — The empty result fits.** At 360×800, 390×844 and 1194×834 the
  `Show everything` button is wholly in view and nothing scrolls sideways.
- **UB24 — An empty buffer.** With an empty stream, a filter and a search keep
  the loading state and never show `No line matches.`.
- **UB25 — No follow switch.** The filter row's tools are search, wrap and full
  screen, nothing else.
- **UB26 — At the end, the log follows.** With an overflowing pane, a deploy's
  newest line is in view and no new-lines pill shows. (UB4, the follow switch, is
  retired.)
- **UB27 — Further up, the view stays.** Scrolled to the top, a deploy's lines
  are counted in the pill and `scrollTop` does not change.
- **UB28 — Back to the end.** The pill jumps to the end and following resumes;
  scrolling to the end by hand hides the pill.
- **UB29 — The end survives a layout change.** A reader at the end stays there
  through a search; leaving full screen starts at the end; a filter change further
  up does not move the view, and one that empties the pane hides the pill.
- **UB30 — A resized window.** A reader at the end stays there through a shorter
  window, a phone size and its rotation, and the next line is followed; one
  further up stays put and the line is counted. A line that arrives in the same
  task as a resize, before or after it, is followed.
- **UB31 — Wrap at the end.** With a stubbed stream of lines whose attributes
  hold line breaks, turning wrap on keeps the newest line in view.

### 4.4 UI — Maske C: Autosync-Drawer

- **UC1 — State on the row.** More's `autosync-btn` row carries global autosync
  on/off, exposed as `data-global` ("true"/"false") — the machine-readable twin of
  its amber "paused" styling. Driven against the real backend: global sync is
  flipped via `POST /api/autosync` from a separate client, so the browser learns of
  it only through the server's broadcast `autosync` SSE event; the row mirrors it
  live and again after a reload, proving it reflects server state, never
  `localStorage`.
- **UC2 — Pending pill.** The amber `pending-pill` is hidden when nothing is
  queued. Pausing autosync and then pushing a change defers the paused stack, so
  the server registers it as pending and broadcasts a `queue` event; the pill
  appears carrying the live queue count. Resuming autosync drains the queue and
  the pill hides again — it tracks server queue depth over SSE, not a client
  guess.
- **UC3 — Drawer open/close.** Clicking the control opens `autosync-drawer`;
  `Esc` and outside-click close it.
- **UC4 — Global switch.** Toggling `global-switch` (turning it off after the
  confirm dialog) posts `POST /api/autosync {scope:"global"}`; the header mirrors the new state live.
- **UC5 — Per-stack switch.** Toggling a `stack-switch` posts
  `{scope:"stack",stack}`; state reflected on reopen.
- **UC6 — Queued list.** Paused + change → `queue-item`s appear in deploy order
  (`_nixos` first) with position, name, reason chip (`global`/`stack`), file
  count, and wait time. *Snapshot: drawer with queued items (wait cell masked).*
- **UC7 — retired.** It tested the drawer's filter field, which is gone.
- **UC8 — Enable drains, disable does not.** Enabling (global or stack) triggers
  a deploy run that drains the queue (stub `up` runs, pending→0); disabling only
  updates state (no `up`).
- **UC9 — Queued row + cause.** A `queued` event yields a `deploy-row` with the
  `queued` badge and an `autosync paused for every stack` cause line; a later real deploy supersedes it.
- **UC10 — Re-enable does not pin (override collapse).** Global on. Pausing a
  stack via its `stack-switch` and then resuming it must leave **no** sticky
  override: a subsequent global-off pauses that stack along with the rest,
  proving the resume collapsed the override back to inherit rather than pinning
  an explicit `true`. Driven entirely through the rendered switches.
- **UC11 — UI pause does not survive a global off→on cycle.** A stack paused only
  via the UI (`stack-switch`) resumes after the global switch is turned off and
  back on: turning global off makes its baseline `off`, the override collapses,
  and global-on resumes it. The chosen master-switch semantic
  ([ADR-0019](adr/0019-autosync-ui-overrides-collapse-to-inherit.md)) — a UI
  pause is an exception to the current global baseline, not an independent latch.
- **UC12 — retired.** It toggled stacks through the drawer's filter field; the
  collapse itself stays in UC10 and UC11.
- **UC13 — A late snapshot never overwrites a newer one.** Autosync state reaches
  the UI over two channels (the toggle's `POST` response and the `autosync` SSE
  event), which can overtake each other. The reversal is *forced*, not awaited:
  `page.route` lets the first `POST` through to the server but holds its response
  until the DOM shows a newer state (applied over SSE from a second client).
  Releasing the stale response must not move the switch — the UI keys on the
  snapshot's `version`, not on arrival order
  ([autosync-spec.md](autosync-spec.md#snapshot-ordering)).
  **"The switch did not move" is an absence**, and asserting it right after the
  response is delivered passes *before* the page has handled the payload — green
  with or without the guard (verified: the first draft of this test passed against
  a build without the fix, and so did its inverse). The test therefore waits for
  the **drop announcement** the UI emits on the console, which is issued in the
  same synchronous step in which the switch would otherwise have been repainted;
  only then are the DOM assertions safe. Reach for the same shape whenever a test
  must observe that something *did not* happen.
- **UC14 — The drawer waits for server state.** Between page load and the first
  `autosync` snapshot the drawer has only the markup's optimistic defaults, so
  `autosync-drawer` carries `data-ready="false"` and `global-switch` is
  `aria-disabled` and does not accept a click (`pointer-events: none`). The test
  stalls `/api/events` with `page.route` to hold that window open, clicks the
  switch while it is inert, then releases the stream: the click must have *waited*
  and then opened the confirm dialog, which the test accepts, and landed (switch `false`, header `data-global="false"`), not been
  swallowed. Every other drawer case opens through the `openDrawer` helper, which
  waits for `data-ready="true"` — the deterministic seam that replaces hoping the
  snapshot won the race.
- **UC15 — A re-render keeps the switch nodes.** Every `autosync`/`queue` event
  repaints the drawer's lists; rebuilding them wholesale replaced the switch
  nodes, and a switch replaced between mousedown and mouseup takes the `click`
  with it (the browser fires it on the common ancestor, where the delegated
  handler finds no switch). With two stacks, an `elementHandle` is taken for
  `web`'s switch, a *different* stack is paused from a second client, and — once
  `api`'s switch has visibly flipped, proving the repaint ran — `web`'s node must
  still be `isConnected` and still toggle. This is what makes UC5/UC10/UC11's
  clicks land under load.
- **UC16 — The drawer opens at its top.** In the Logs view on a 744×620
  viewport with ten stacks and the open transition slowed to 3s, opening the
  drawer lands focus on `global-switch` with the drawer's `scrollTop` still 0;
  once `data-settled`, the global row lies inside the drawer, not clipped above
  its edge.
- **UC17 — Restart note and pause origin.** The drawer's `autosync-drawer-note`
  reads "Changes here last until skipper restarts. Set autosync in the config to
  keep them.". A stack whose config sets `autosync: false` shows the chip
  `paused in config`; pausing another from the drawer shows `paused here`.
- **UC18 — Pausing asks first.** Turning `global-switch` off opens the confirm
  dialog with its texts; cancelling returns focus to More and leaves the
  switch on; confirming writes. The recorded `/api/autosync` requests then hold
  exactly one POST, and `pause-banner` shows.
- **UC19 — The banner is on every view.** A pause from a second client shows the
  banner on Deploys, Stacks and Logs, and again after a reload.
- **UC20 — Resume without a waiting change.** The banner button writes at once,
  no dialog, and the banner goes.
- **UC21 — Resume with a waiting change.** A change pushed while paused makes the
  banner button ask and name the stack; nothing is written before the confirm,
  which drains the queue and removes the banner. Cancelling first
  returns focus to the banner button.
- **UC22 — The banner fits narrow screens.** At 320×640, 360×800, 390×844 and
  1194×834 no view scrolls sideways and nothing outside the log pane reaches past
  the viewport; up to 700 px `Resume…` is at least 44 px high.
- **UC23 — A stack paused by itself stays out.** With `web` paused by its config
  and a change waiting, pausing and resuming all asks nothing on the way back and
  `web` stays queued.
- **UC24 — A collapsed stack pause is named.** `web` paused from the drawer with a
  change waiting loses its override under pause all, so the resume dialog names it
  although the queue still says `stack`.
- **UC25 — Peers name the host.** With a peer, the banner after a load and the
  pause dialog say `on host-a`.
- **UC26 — The banner stands beside a bar notice.** The theme notice and the pause
  banner show at the same time.
- **UC27 — Pausing a stack can be undone.** The stack switch off writes at once
  and shows the toast with `Undo`, which switches it on again and leaves the
  drawer open; Dismiss returns focus to the switch.
- **UC28 — Resuming a stack with a waiting change asks.** Cancel writes nothing
  and the change stays queued; confirm deploys it.
- **UC29 — Resuming without a waiting change is immediate.** No dialog, a toast
  without an action.
- **UC30 — A failed stack write says so.** A 503 and an aborted request each show
  the failure toast and leave the switch on.
- **UC31 — The toast fits narrow screens.** At 320×640, 360×800, 390×844 and
  1194×834 nothing of the toast reaches past the viewport and the page does not
  scroll sideways.
- **UC32 — The toast closes by itself.** It is still there just before 8 s and
  gone at 8 s; a toast that replaces it starts the 8 s again (the page's clock is
  faked).
- **UC33 — Undo deploys what arrived meanwhile.** Pause, push a change, `Undo`:
  no dialog, and the change deploys.
- **UC34 — The whole list.** With five stacks the drawer lists all five and holds
  no input besides its switches.
- **UC35 — The roster ahead of the queue.** With a change only the `stacks` state
  names, the banner and the switch still ask and send nothing.
- **UC36 — Before the queue.** With `queue` and `stacks` held back, the banner and
  the switch send nothing; once released they ask, or resume when nothing waits.
- **UC37 — Reduced motion.** With no transition to run, the drawer carries
  `data-settled="true"` once open and `"false"` once closed.
- **UC38 — A redraw during a held press.** The page applies a snapshot that
  reorders the stacks (and queues one) between the start and the end of a press on
  `web`'s switch. By mouse, touch (a finger held through CDP) and keyboard exactly
  one write goes out, for `web`; a finger that wobbles off the small switch still
  acts. A press that ends outside or on another switch, is cancelled, meets the
  context menu or a second finger, turns into a scroll, loses the window or never
  ends writes nothing, and the held redraw then lands. Meanwhile the global row and
  the summary stand still and the pause banner does not. With the clock held, a tap
  that stops a scroll writes nothing and the next one acts. A later press on `api` is the signal that no other write was
  sent. A rebuilt row keeps the focus on its stack; a stack that left the queue
  passes it to its row in the whole list, a stack that is gone to `global-switch`,
  which a key still held does not press.

### 4.5 UI — Maske D: Global chrome

- **UD1 — Theme toggle + no-flash.** `theme-toggle` switches the configured
  palette's dark↔light variant and persists (`localStorage colorScheme`); after
  reload the root `light` class is applied before first paint (no flash). Runs
  with the default config (theme switcher off), so the snapshots capture the
  fixed-theme header. *Snapshots: dark + light.*
- **UD6 — Theme picker + per-browser override.** With `ui_theme_switcher`
  enabled, a `theme-option-<id>` in More switches the active palette instantly (a plain
  `data-theme` attribute change, no reload) and persists a non-default choice as
  a local `themeOverride`; the choice survives a reload, `data-server-theme`
  (the configured value) is never touched, and picking the configured theme
  again clears the override. While an override is active a dismissible
  `theme-notice` names the mismatch. Started with `themeSwitcher: true`.
- **UD6b — Mismatch notice auto-hide.** Playwright's virtual clock
  (`page.clock`) fast-forwards past the notice's 6s timer to assert it hides
  itself, deterministically and without a real wait. Switcher enabled.
- **UD7 — Theme switcher off (default).** With `ui_theme_switcher` unset
  the `theme-menu` is hidden and a `themeOverride` seeded in `localStorage` stays
  dormant: after a reload `data-theme` remains on the configured theme and no
  notice appears, so a locked-down deployment keeps its at-a-glance colour.
- **UD2 — Connection indicator.** `conn-indicator` shows `connecting`→
  `connected`; killing/restarting the binary drives `reconnecting`→`connected`.
- **UD10 — Fatal-stream recovery.** Where UD2 exercises the browser's built-in
  retry after a transient drop, this covers a *fatal* stream error: a
  `page.route` fulfils `/api/events` with a 503 so the reconnect closes
  `EventSource` for good (the browser stops retrying). The indicator holds
  `reconnecting`; lifting the route and relaunching the binary must let the
  page's own capped-backoff retry re-open the stream → `connected`. Fails
  without the manual retry (the browser never comes back from CLOSED).
- **UD3 — Deploy line.** Names the deploying stack while a deploy is held; hidden
  with `data-state="idle"` otherwise.
- **UD4 — Responsive ≤700px.** At a 390px viewport the **compact header**
  (UI_SPEC §Responsive) does not overflow the viewport width
  (`documentElement.scrollWidth ≤ clientWidth`) and the `brand-name` wordmark is
  hidden; the **table** collapses to its two-line layout (name/time over
  change/result), the When cell's duration hides, and tapping a row with
  changed files opens its deploy detail as the phone sheet (Maske BF). The 1280px control asserts
  the wordmark is visible with likewise no sideways scroll. *Snapshot: mobile
  layout.*
- **UD16 — Nothing scrolls sideways at 320 px.** A phone (`isMobile`, touch) with
  two peers (one unreachable), the theme switcher and an unhealthy stack: with the
  Now tab's count shown, Now, Activity, Stacks and Log have no sideways scroll
  and nothing in the header, the tabs or `main` past the right edge at 320×640,
  360×800, 390×844, 1000×800 and 1194×834 (no allowlist). The case then lights every header control
  (pending count, running deploy with one more stack queued, Updates count) and
  repeats the check at 1000×800 and 320×640.
- **UD17 — The detail can be closed at 320 px.** A 40-character stack's sheet has
  its close button inside the screen and nothing past the edge, and no other
  head action (it has no logs, hooks or links); a click closes it and the row is
  visible again. A stack with an update then opens with nothing past the edge,
  and its head actions sit below the title, clear of the close button.
- **UD18 — Five named tabs at 1440 px.** `view-toggle` is the `nav` "Views"
  inside the header, its buttons read "Now", "Stacks", "Activity", "Updates", "Log" with
  every word visible; the active one alone has `aria-current="page"`, and the
  hidden view title says the same word.
- **UD19 — The tabs move with the width.** At 999 px the one `nav` sits at the
  end of `body` before the scripts, at 1000 px in the header; there is never a
  second copy and a focused tab keeps focus across the move. At 360 px, tabs
  still in the header (the moment before the move) push nothing past the edge.
- **UD20 — Bottom bar at 390 px.** The bar spans the width and touches the
  bottom edge, with five equal items at least 60 px high, the icon above the
  word; an open stack sheet lies over it.
- **UD21 — The bar covers nothing.** With 12 stacks at 390×844 the last row
  scrolled to the end, the log panel and a toast all end above the bar.
- **UD22 — The Now tab counts.** With one unhealthy stack the `tab-need` pill
  reads "1" and the tab is named "Now, 1 need you"; healthy again, the headline
  changes, the pill is gone and no tab word has moved. It comes back while the
  Stacks view is up.
- **UD23 — Five items at 320 px.** No sideways scroll; every word is visible
  inside its item and every item inside the screen.
- **UD24 — Loading and offline.** Before the first snapshot the five tabs stand
  with no pill; with the pill up and the stream lost, the tabs, the pill and the
  tab name keep the last known number.
- **UD25 — Hosts, Find and More.** At 1440 px the header's right side holds
  exactly those three, each with its word and the word as `aria-label`.
- **UD34 — Without a peer.** The right side holds Find and More.
- **UD26 — What More lists.** On every view: Autosync, appearance, Exact times,
  What's new, Manual, each row at least 44 px high, with its state text;
  What's new shows the build; the manual link opens the docs site in a new tab.
- **UD36 — No tour.** A fresh browser shows the header with More and no
  `header-tour` element.
- **UD27 — Autosync from More.** A held change puts the pill on More without
  moving it; the row reads `On · 1 waiting`, opens the drawer and gets the focus
  back on More when the drawer closes; with the global switch off it reads
  `Paused · 1 waiting`.
- **UD28 — Appearance row.** A tap switches the scheme, the row names the other
  one, and More stays open.
- **UD29 — Exact times.** The switch changes the Stacks and Activity times and
  the row shows the newest deploy as its example.
- **UD30 — Bottom sheet.** At 390x844, 360x800 and 320x640 the words are gone,
  More spans the width at the bottom with all six palettes, every row and palette
  is at least 44 px high, nothing passes the
  viewport or is clipped, and a tap above it closes it.
- **UD35 — A run over long names.** At 701, 744, 1001 and 1280 px, with a peer
  and a held deploy, nothing scrolls sideways, More stays fully on screen and the
  wordmark and version are not clipped.
- **UD31 — One pop-out.** More closes the Hosts drawer and the drawer closes More.
- **UD32 — Before the first snapshot.** With the event stream unanswered, the
  Autosync row has no state and Exact times reads just `Off` / `On`.
- **UD33 — Tablet.** At 1194x834 More stays on screen and nothing scrolls
  sideways.

Every case that opens the Autosync drawer goes through `openAutosync(page)`
(`e2e/ui/fixtures/more.ts`): More, then its Autosync row. It returns once the
drawer carries `data-settled="true"`: while it still grows, a click can miss its
switch.

- **UD8 — Settings live in More.** `time-mode`, shared by Activity and Stacks,
  is a row of the `view-options` popover opened from `more-btn`, not from the
  active view tab. It stays hidden until the popover opens, the switch works
  from inside it, and Esc / outside-click dismiss it.
- **UD9 — Theme glyph.** In More, the `theme-toggle` row's `.tg-moon` /
  `.tg-sun` glyphs reflect the mode (moon in dark, sun in light) and flip on a tap.
- **UD13 — OS colour scheme.** Run under an emulated light OS (the suite
  itself emulates dark, which the baselines show): with no saved choice the
  page opens light, follows an `emulateMedia` flip to dark live, and once the
  toggle saves a choice that choice wins over the OS, across a reload too.
- **UD14 — Light/dark on a phone.** At 390 px More carries the `theme-toggle`
  row; tapping it switches to light and saves `colorScheme`.
- **UD15 — Connection state.** The connection text stays in lower case beside
  the worded header controls.
- **UD5 — Version label.** The header `brand-version` shows the deployed version
  as `v<semver>`. `globalSetup` injects the version via `-ldflags` from
  `.release-please-manifest.json` (the same source as the Docker/Nix builds), so
  the case asserts the ldflags → `GET /api/version` → header render through-line
  against the exact shipped version (release-proof: both sides read the manifest).
- **UD11 — Tap-tip opt-in on non-header controls.** A leaf-level `data-taptip`
  control (a service's `clog-btn` in the Stacks detail's Containers tab) flashes `.tap-tip` on a synthetic touch
  `pointerdown` and auto-hides after its 1600ms timer (`page.clock`); the same
  dispatch with `pointerType: 'mouse'` shows nothing.
- **UD12 — State published while the stream connects is not lost.** The stream
  carries its own baseline, so there is no window between "read the baseline"
  and "start listening". Forced, not awaited: the `/api/events` request is held
  before it reaches the server, a deploy is queued while nothing is subscribed,
  and only then is it released — the pending pill must still appear. Fails
  against a build that fetches the baseline separately, where the queued deploy
  reached nobody and was never re-sent (that gap is what made **UC8** flaky).

### 4.6 UI — Maske E: PWA update banner

The installable PWA prompts to reload when a newer version has been deployed
(ADR-0023). Driving this end-to-end needs a *second* build: the banner fires only
when the browser installs a service worker whose bytes differ, and the build
identity is baked into the `sw.js` cache name. So `beforeAll` builds an updated
binary (`-ldflags` version/commit differing from `globalSetup`'s) with `go`, and
the cases relaunch onto it on the same origin/ports. They carry no snapshots. All
start stack-free (`stacks: []`): the PWA surface needs no deploys.

- **UE1 — Accept + reload.** Open the app on the shipped build: a service worker
  takes control, no `update-banner` shows, and `brand-version` reads the shipped
  `v<ver> · <commit>`. Relaunch onto the updated build and call
  `registration.update()` (the same check the app polls on load / visibility
  regain). Then the `update-banner` appears with its "A new version…" text;
  clicking `update-banner-reload` posts `SKIP_WAITING`, and the resulting
  `controllerchange` reloads the page **once** onto the new build — asserted by
  `brand-version` flipping to the updated identity and the banner clearing.
- **UE2 — Dismiss.** Same journey to the visible banner; clicking
  `update-banner-close` hides it and, crucially, leaves `brand-version` on the
  **old** identity — no `SKIP_WAITING`, so the worker stays waiting and the page
  never reloads.
- **UE3 — Update outranks theme.** With the theme switcher on, the same journey
  to the visible update notice, then a non-server palette is picked, so the
  theme notice is due as well: `body[data-notice-active]` stays `update`, the
  update notice shows and the theme notice stays hidden. Dismissing the update
  notice and reading the bar in the same task shows the theme notice
  (`data-notice-active="theme"`); its auto-hide timer only starts once it
  shows, so it cannot expire unseen.

### 4.7 UI — Maske F: Upcoming-deploys look-ahead

The [deploy line](../../internal/ui/UI_SPEC.md) names the stacks that will deploy
*next in the current run* (ADR-0024) and opens a read-only run panel. Driving
this needs a **multi-stack run held mid-flight**: the three stacks (`web`,
`api`, `db`) are all changed and pushed together, then the stub docker's `up` is
held (`hold()`), so the run blocks on the first stack (`web`) with the rest
still to come. The `upcoming` snapshot is emitted by the real backend, so
nothing is faked. Behaviour-only (no snapshot), like Maske E.

- **UF2 — Run panel.** **See the run** opens `run-drawer` listing the run in
  deploy order — the active `web` row carries `.active` and "deploying now",
  `api`/`db` follow. Ending the run (release) closes the panel and moves the
  focus to the active tab.
- **UF4 — The line.** The held run shows the line with `web` and `Next: api, db`;
  **See the run** toggles the panel, `aria-expanded` follows it, and `Esc`
  returns the focus to the button.
- **UF5 — No deploy, no line.** Asserted after the first Stacks row rendered.
- **UF6 — One height.** At 1194 and 390 px a very long text leaves the line's
  height as it was and widens nothing.
- **UF7 — Between two stacks.** A routed stream that sends `upcoming` alone, the
  moment a real run cannot hold: the line is up and reads
  `skipper is deploying. Next: db.`

### 4.8 UI — Maske G: Deploys stack search

A client-side type-to-search filter over the deploy rows by stack name or commit id. Three
stacks (`web`, `api`, `db`) deploy on startup, giving three success rows to
filter; nothing is faked. Behaviour-only (no snapshot). The bar is always shown;
its query state is read from `deploy-filter-wrap`.

- **UG1 — Desktop type-to-search.** The field is shown and not focused. Typing
  `api` focuses `deploy-filter` with the seeded query and leaves only the `api`
  row visible (`web`/`db` hidden). First `Esc` clears the field (all rows back),
  a second `Esc` leaves it; the bar stays.
- **UG2 — No match.** Typing `zzz` hides every row and shows the
  `deploy-filter-empty` note echoing the query; clearing the field restores the
  rows and hides the note.
- **UG4 — Commit id on the row.** `web` and `api` each get a push of their own (a
  startup deploy records no commit). Both new rows show a 7-character commit id
  without being opened, the replay after a reload shows the same one as a link to
  `<forge>/commit/<full id>`, and at
  360x800, 390x844 and 1194x834 nothing in the table reaches past the viewport.
- **UG5 — Search by commit.** Typing the first 7 characters of `web`'s commit
  leaves exactly that row; the field's placeholder is `Search stack or commit id`.
- **UG6 — Unknown commit.** A commit id no row has shows the
  `deploy-filter-empty` note naming it.
- **UG7 — Narrow phone.** At 320, 360 and 390px the empty field shows its whole
  placeholder.
- **UG8 — Peer commit.** Typing the first 7 characters of a peer record's
  `commit_sha` leaves exactly that peer's row.
- **UG9 — Chip-only count.** At 360px with an answer chip chosen and an empty
  field, the pixels of the field's content box equal those of a field without a
  placeholder.

### 4.9 UI — Maske H: Stack health (ADR-0027)

The live per-stack health pill. The poller is enabled with `healthPoll: 1` and
each stack's container state is scripted through the stub docker
(`skipper.setStackHealth` writes the health table the batched `docker ps` +
`docker inspect` read, ADR-0069), so it is deterministic and offline — no
real docker, no real containers. Behaviour-only (no snapshot).

- **UH1 — Health pill per stack.** Three stacks (`web`, `db`, `cache`) get
  scripted `ps` output — running/healthy, running/unhealthy, exited(0) — and each
  stack's Stacks `roster-row` shows a `health-pill` whose `data-health` is the rolled-up
  status (`healthy` / `unhealthy` / `stopped`).
- **UH2 — Per-service panel.** A stack with a healthy and an unhealthy service
  rolls up to `unhealthy`; the Containers tab of the stack's Stacks detail shows
  the `health-panel` listing every `health-service`, and closing the detail
  removes it.
- **UH3 — Deploy rows carry no health pill.** Health is a current value and a
  deploy row is history: a pushed change that prepends a second deploy row
  leaves no `health-pill` on either, while the Stacks row keeps its pill.
- **UH4 — Status history (ADR-0031).** With the health watch on (`healthWatch:
  true`, debounce 1, riding `healthPoll: 1`): a service with only its baseline
  phase shows the inline age but **no** `health-history`; after a webhook deploy
  (records the commit context) and a `ps` flip to unhealthy, reopening the panel
  shows the timeline — two `health-phase` rows newest-first (`unhealthy`,
  `healthy`) with a 7-hex `health-phase-commit` chip on the deploy-correlated
  unhealthy phase only (the commit-less baseline carries none).
- **UH5 — On-demand container (ADR-0027).** A stack with
  `on_demand_containers` (`onDemand` start option) whose scripted `ps` shows the
  on-demand container `exited` with code 137 next to a healthy sibling: the
  pill stays `healthy` (the intended idle never degrades the rollup), and the
  panel shows the service as `stopped` with `exited · on-demand` in its state
  cell while the sibling's state stays plain. Covers the
  config→StackRef→probe→snapshot→label through-line the unit tests cannot see.
- **UH6 — retired.** The pill is no longer a control (the roster row opens the
  detail), so there is no keyboard path of its own to pin.
- **UH7 — Folded timeline.** A routine restart cycle (`ps` flips healthy →
  starting → healthy, each accepted phase awaited via the pill) does **not**
  grow a `starting` line: the timeline folds it into the current healthy line
  as `· up in Xs` (two `health-phase` rows, not three), the `health-strip`
  renders one segment per phase, and the `health-fold-toggle` (`all 3 phases`)
  swaps the folded view for the verbatim `.hp-raw` list — starting in the
  middle — and back (UI_SPEC "Status history").
- **UH8 — Deployed, not healthy.** A deploy succeeds, then the stack is scripted
  unhealthy: the newest row's `status-badge` reads `deployed, not healthy` (same
  accessible name, `data-status="success"`, `data-health="unhealthy"`), and so
  does the Stacks row's last-deploy badge. Neither view scrolls sideways or has
  an element past the viewport at 360x800, 390x844 and 1194x834.
- **UH9 — Older deploys stay plain.** With the newest row marked, the older
  successful row of the same stack reads `success` without `data-health`.
- **UH10 — Recovery.** Scripting the stack healthy again returns both badges to
  `success` without a reload, and the badge's layout width is the same marked and
  plain (±1px).
- **UH11 — Peer rows.** A peer whose snapshot reports a stack unhealthy has its
  deploy row and Stacks row marked, while this host's row stays plain.
- **UH12 — A newer deploy takes the marking over.** A stack is unhealthy from the
  start; once its row is marked the page ignores further `health` events, so only the
  deploy event can move the marking, and a webhook deploys. The new row reads `deployed, not healthy`, the older one `success`
  without `data-health`.

### 4.10 UI — Maske I: Diff-panel commit metadata + row binding

The deploy detail's commit metadata and its binding to the deploy row. A
webhook that bumps a stack's image commits against the startup commit, so the
deploy carries a real diff **and** commit metadata; the harness commits as author
`e2e` with message `bump <stack> to <tag>`, making the facts deterministic.
Behaviour-only (no snapshot).

- **UI1 — Commit fact.** After a bump deploy, the deploy detail's head names
  `web` with a `success` badge, and its Commit fact shows the 7-char short SHA
  and the subject (`bump web to 1.26`), loaded lazily with the diff.
- **UI2 — Row binding.** Opening the detail marks the row `audit-open`, the panel
  carries `data-status="success"` and sits in the side column; the head's
  `detail-close` closes it and clears the row.
- **UI3 — Multi-commit range.** Two commits before a single deploy put the
  newest (`bump web to 1.27`) in the Commit fact and add a Commits tab counting
  `2`, whose `diff-commit-list` lists both commits. Enter on the Commits tab and Space on the Changes
  tab keep the focus on the pressed tab.
- **UI4 — Focus while the diff loads.** The first diff request is held, then
  fails: the focused Changes tab keeps the focus when the answer redraws the
  panel. Enter on Retry loads the diff and leaves the focus on the panel.

### 4.11 UI — Maske J: rolled-back deploy detail

The rolled-back deploy detail: the rollback verdict first, then the diff now
carried on the terminal event. Startup up#1 succeeds (sets `LastDeployedCommit`); the deploy's
up#2 fails and the rollback up#3 succeeds → `rolled_back` (`STUB_DOCKER_FAIL_NTH_UP=2`).
Behaviour-only (no snapshot).

- **UJ1 — Opens on click.** No error box rides the list: the rolled-back row
  stays closed until clicked, then its deploy detail (`data-status="rolled_back"`)
  sits in the side column and the row is `audit-open`.
- **UJ2 — Verdict before diff.** The rolled-back event reports its diff, so the
  row is `data-has-diffs="1"`; clicking it opens one deploy detail whose
  verdict (`Rolled back to app 1.25`, naming `docker compose up`) precedes the
  `diff-panel` in document order.

### 4.12 UI — Maske K: Self-heal (ADR-0029)

The real self-heal loop, driven end-to-end through the running binary. The health
poller (`healthPoll: 1`) reports a stack degraded via the stub docker's scripted
`ps` output, and self-heal (`selfHeal: true`) restores it with a corrective `up`.
`initialHealth` seeds each stack healthy *before* boot so the first poll does not
read the freshly-deployed-but-unscripted stack as `stopped` and heal it
spuriously; `self_heal_min_unhealthy_polls` / `_cooldown_seconds` are lowered so
the loop resolves in a couple of polls. Behaviour-only (no snapshot — UA2 already
snapshots badge colouring, and the two new badges are covered there in spirit).

- **UK1 — Restore.** A stack seeded healthy turns unhealthy; within a poll
  self-heal runs a corrective `up` (a real extra `docker … up`, asserted via
  `dockerUps`); once the stack reports healthy again, exactly one `healed` row
  appears (a heal is reported on recovery, ADR-0029). `max_attempts:
  5` so it never exhausts.
- **UK2 — Give up.** A stack that stays unhealthy after its one allowed heal
  (`max_attempts: 1`) trips the circuit breaker: a single `heal_exhausted` row
  whose deploy detail reads `Self-heal gave up` with the give-up error in its
  Output tab, emitted once (not per poll), and
  no `healed` row — the redeploy that did not restore it is no heal.
- **UK3 — Keeps healing.** A stack is degraded and restored twice. After the
  first heal its Stacks row has the `healed` badge and no `heal-count` tag;
  after the second it reads `healed 2× in 7 d`. The page is reloaded for the
  view, because a heal republishes no `stacks` snapshot.

### 4.13 UI — Maske L: one open detail per deploy table

A deploy row opens exactly one panel, its deploy detail (the health panel moved
to the Stacks detail), and a detail opened on another row closes the open one
(UI_SPEC "Expandable panels", detail selection), so the variant-A row binding is
never split across two panels. Behaviour-only (no snapshot).

- **UL1 — retired.** It pinned the health panel against the deploy detail on one
  row; deploy rows no longer carry a health pill.
- **UL2 — Across rows.** With two stacks bumped in one run, opening `api`'s row
  while `web`'s deploy detail is open closes it: `web` loses
  `audit-open`, one deploy detail remains, and it is `api`'s, in the side column.

### 4.14 UI — Maske M: per-stack deploy history (ADR-0033)

The History tab of a stack's Stacks detail lists the stack's durable terminal
deploy outcomes, fetched from `/api/audit`, one button per deploy
(`history-entry`) that opens in place. The harness runs the real backend, so
the records come from real deploys. Behaviour-only (no snapshot).

- **UM1 — History tab content.** The History tab of `web`'s Stacks detail shows
  the hint line and two closed `history-entry` buttons, newest first, each
  `data-status="success"`, with the 7 character commit, `1 file` and at least
  44 px high; closing the detail removes the panel.
- **UM2–UM4 — retired.** They pinned the deploy-row `history-btn` (newest row
  only, exclusion with the deploy detail, a queued row's orphaned panel); the
  history lives only in the Stacks detail now.
- **UM5 — Routine outcomes fold.** Five deploys of `web` (startup plus four
  image bumps, awaited through `/api/audit`): the panel shows the newest record
  as one `history-entry` and the four older ones as a single `audit-fold` line
  (`4 more successful deploys, folded because nothing went wrong`). The
  `audit-fold-toggle` (`all 5 deploys` ⇄ `fold routine outcomes`) swaps in the
  verbatim `.ap-raw` list of five entries, flips `aria-expanded`, and its
  `aria-controls` target is visible; clicking again folds back.
- **UM6 — Nothing to fold, no control.** With only two records the panel renders
  both as entries and carries neither an `audit-fold` line nor the toggle — the
  fold must not appear on stacks where it collapsed nothing.
- **UM7 — A repeated failure is one counted record, split by cause.** With
  `STUB_DOCKER_FAIL_ON: up` every deploy fails, so the failing startup deploy
  plus three failing bumps give four *attempts*. Since ADR-0056 the repeats
  collapse where the records are stored, so the panel holds **two** entries: the
  startup failure (no previous commit to restore, so it fails with its own
  message — a different cause is a separate incident) and the run of three,
  whose entry reads `tried 3×`. No `audit-fold` appears: there is nothing left
  for the display-time fold to do. The loop settles on **occurrences**, not
  record count — once repeats collapse the record count stops growing, so
  counting records would let the next push land mid-run and be coalesced away
  (Invariant 7).
- **UM8 — An entry opens and shows what changed.** Opening the newest entry
  shows `What changed · 1 file` with the added `nginx:1.26` line and no
  `Output`; closing and reopening it makes no second diff request.
- **UM9 — A failed deploy shows its output.** With every `up` failing, the
  opened entry's `history-output` names `docker compose up`.
- **UM10 — One entry open at a time.** Opening a second entry closes the first.
- **UM11 — Folded successes unfold.** A tap on the fold line shows the whole
  list, focuses the newest entry of the run, and that entry opens with its diff.
- **UM12 — No jump to the deploy list.** A rendered Stacks detail head has no
  `jump-btn`.
- **UM13 — The opened entry survives a refresh.** A further deploy rebuilds the
  tab with three entries; the one that was open is still open with its diff.
- **UM14 — Diff load states.** A 500 reads `Could not load what changed.` with
  `Try again`; a 404 on the retry reads `The diff of this deploy is no longer
  kept. The commit is on the forge.`
- **UM15 — Fits narrow screens.** At 360x800, 390x844 and 1194x834 an opened
  entry causes no sideways scroll and nothing in the panel reaches past the
  viewport; the diff's code lines are exempt, they scroll inside their block.
- **UM16 — A peer's entry.** Opening it asks the primary's peer proxy, once, and
  shows the peer's diff and commit.
- **UM17 — A diff of two files.** Each file opens and closes on its header, and
  stays as it was when the entry is closed and reopened.
- **UM18 — A kept event without a diff.** The startup deploy's entry reads `No
  diff recorded.`
- **UM19 — The same on a peer.** A peer answering without diffs reads `No diff
  recorded.`
- **UM20 — A heal says why.** The healed entry lists the drifted service and its
  state under `Why skipper stepped in`.

### 4.15 UI — Maske N: self-heal row detail (ADR-0029)

A `healed` row is not a git deploy, so it has no changed files and no diff: its
Change cell stays empty, and clicking the row opens a deploy detail explaining the corrective redeploy and listing the services that had
drifted when it ran (from the `heal_drift` carried on the event). Builds on the
real self-heal loop of Maske K: `initialHealth` seeds two services healthy before
boot, then one service (`app`) is turned unhealthy while the other (`db`) stays
healthy — the rollup goes unhealthy so self-heal fires, but only the degraded
service is listed. Once the corrective `up` is seen in `dockerUps`, the stack is
turned healthy again — the healed row appears only on that recovery (ADR-0029). Behaviour-only (no snapshot).

- **UN1 — Drift detail.** The healed row's Change cell is empty; clicking the
  row opens the deploy detail on its Drift tab, whose verdict notes there is no
  diff and whose `heal-drift` lists the drifted service `app` (`unhealthy`) but
  not the healthy `db`. A second click toggles it closed.
- **UN2 — retired.** It pinned the health panel against the deploy detail on
  the healed row; deploy rows no longer carry a health pill.

### 4.16 UI — Maske O: stack discovery surface (ADR-0034)

The harness boots in discovery mode (`discovery` start option): the origin's
stack dirs are the stack set (`stack_discovery: true`), and the per-stack
overrides go into the host config's `stacks:` list (ADR-0043; the option's
`repoConfig` map shape is folded into it). Behaviour-only (no snapshot).

- **UO1 — Parked stack.** With `wip` parked via `disabled: true`, the deploys
  view shows no `wip` row; in the Stacks view the group `Parked or not deployed
  yet` is folded, unfolding it shows the `wip` row with the word `parked`, and no
  `disabled-stacks` element exists.
- **UO2 — Leftover repo config.** Pushing a leftover in-repo `skipper.yaml`
  (`setRepoConfig`) — no longer read as of ADR-0043 — produces a `failed` row
  for the reserved `_config` stack whose deploy detail explains the file is no
  longer read, so un-migrated config never silently reverts to defaults.

### 4.17 UI — Maske P: blocked rows + hostile-name escaping (ADR-0032)

The first UI coverage of the `blocked` status, doubling as the escaping guard
for repo-controlled stack names (in stack-discovery mode a stack name comes
from the deploy repo, so it must never be interpreted as markup). `app` depends
on a stack literally named `dep<img>x` (`dependsOn` start option, the Node twin
of the Go harness's `startSkipperOrdered`); `STUB_DOCKER_FAIL_NTH_UP: '3'`
fails the dependency's redeploy after the two startup deploys. Behaviour-only
(no snapshot).

- **UP1 — Blocked row renders the reason as text.** A webhook run that changes
  both stacks fails the dependency and blocks `app`: the blocked row's
  `cause-line` (text and `title`) reads the literal `blocked by dep<img>x` and
  contains no injected `<img>` element, and the dependency's own row shows the
  hostile name verbatim in its stack cell.
- **UP2 — The cause sits under the stack name.** The cause is its own line below
  the name rather than a tag beside it, so at 1400, 900 and 390px the name stays
  whole (`.stack-name` is not clipped) and the cause stays visible beneath it,
  ellipsising inside its own line.

### 4.18 UI — Maske Q: orphan detection (ADR-0036)

The UI coverage of the orphans group. The instance boots in discovery mode
(`web` + `api` are the stack set) with the health poll on, since detection rides
that cadence and is UI-gated (`HasSubscribers`). The stub's `docker ps -a` /
`docker volume ls` listing is scripted with the new `setOrphans`/`setVolumes`
harness helpers, keyed off `skipper.stacksBaseDir` so the working_dir
classification is deterministic: the two active stacks (managed), a removed
stack still running under `stacks_base_dir` (orphaned, two containers), and a
hand-started project outside it (unmanaged). Behaviour-only (no snapshot).

- **UQ1 — Detection lists orphaned + unmanaged, expandable.** The group appears
  with a count of 2 — the managed `web`/`api` are matched by working_dir and
  excluded. It is unfolded with the count toned (an `orphaned` project is
  present), and the heading folds and unfolds it; the two entries carry the right
  `data-class`; expanding the orphaned one reveals its two containers and the
  data-safety facts (compose path, named volumes tagged `never removed`).
- **UQ2 — The stack search scans orphans.** A term only an orphan *container*
  carries (the redis image) unfolds a folded group, auto-expands the matching
  orphan and hides the non-matching one; the count shows `1`, the line counts
  stack rows only (`Showing 0 of 2 stacks`) and no empty state shows. Switching
  the query to the unmanaged project's name flips the match; a term nothing
  matches hides the group and shows the empty state.
- **UQ3 — Expansion survives a refresh.** A manually expanded orphan is not
  re-collapsed when fresh orphan data lands: the group re-renders every poll,
  but the expansion is tracked client-side (`orphansOpen`), so a scripted status
  change re-renders the entry and it stays open.
- **UQ4 — Orphans are Stacks-view inventory.** The group is hidden in the
  Deploys view and shown in the Stacks view (UQ1–UQ3 run there). An orphan under
  the repo clone shows its path relative to it (`legacy-cache`); one outside it
  keeps its absolute path (`/opt/portainer`).
- **UQ5 — An orphaned project names its removal command.** Expanding the orphaned
  entry shows `docker compose -p legacy-cache down` as text, without a button or
  link; the expanded unmanaged project shows its container and no command.
  Nothing in the Stacks view scrolls sideways at 320x640, 360x800, 390x844 or
  1194x834, and no orphan directory is cut off.
- **UQ6 — The empty note follows orphan hits.** While a text finds only an
  orphan, removing that orphan brings `No stack matches.`, and its return takes
  the note away.
- **UQ7 — Orphans are the last group.** In the grouping modes state, host and
  nothing, the heading `Running, but not in Git` with its note and count stands
  below the last stack row.
- **UQ8 — The fold is stored.** The group folds, stays folded after a reload and
  under another grouping.
- **UQ9 — An orphaned project explains the removal.** The opened entry says that
  skipper never removes it, names this host (a peer is configured, which is how
  the UI learns the name) and shows the command.
- **UQ10 — An unmanaged project shows no command.** Its sentence says it is only
  shown; without a host name the orphaned one says `the host`.
- **UQ11 — A new orphan unfolds the group.** A project turning orphaned while the
  group is folded unfolds it, the stored fold stays, and folding it again holds
  over the next snapshot.
- **UQ12 — This host's selection.** With a peer configured, deselecting this host
  in the Hosts drawer hides the group and selecting it brings the group back.
- **UQ13 — Not detected yet.** A list sent before the first detection is not the
  starting set, on load and after a restart: the projects in the next one leave a
  folded group folded, and a later new orphan unfolds it.

### 4.19 UI — Maske R: Stacks roster view (stack-roster-spec)

The third top-level view: an inventory of the full stack set skipper owns (stack
discovery, ADR-0034) with each stack's last outcome — as opposed to the deploy
table's event log — rendered as an aligned table that reuses the deploy table's
row/column/expand language (`docs/dev/ui-design-concept.md`). Boots in discovery
mode with `stacks: ['api', 'web', 'wip']`, a host-config override parking
`wip` (`disabled: true`), and `healthPoll` + `initialHealth` for api/web so the
containers panel is populated. Behaviour-only (no new snapshot; the default
deploy view is unchanged, so the full-page `ud-chrome` baselines still hold).
The `never deployed` state is unit-tested (`internal/roster`) — in discovery mode
the first sync deploys every stack, so it is not deterministically seedable in
e2e — and reads as a state word like the disabled row.

- **UR1 — Aligned inventory table.** The stacks view shows an aligned column
  header (`Stack · State · Health · Version · Update · Last deploy` on one host, no count/title line) and one
  row per declared stack (api, web deployed → success badge; wip parked →
  `.disabled` row with the word `parked` and no badge), enabled sorted before
  disabled; the deploy table is hidden and restored on switching back.
- **UR2 — Click a row for its detail panel.** Clicking a row opens its
  `detail-panel` on the Containers tab (`health-panel` with a `health-service`,
  from the health snapshot); the History tab swaps in the deploy-history panel
  (`data-audit-for` = stack) in place of the containers. Clicking the row again
  closes the panel, and opening another row moves it there (one stack at a
  time). The panel itself is Maske BC (§4.56).
- **UR3 — Search.** A printable key focuses the field and seeds it; a substring
  match narrows the rows with a `Showing 1 of 3 stacks` line; a no-match query
  shows the empty note; first `Esc` clears, second leaves the field.
- **UR5 — Shared time mode.** More's `Exact times` switch (the
  shared `timeMode`) switches the roster's relative times to absolute.
- **UR6 — An open panel survives a republish.** A `stacks` snapshot lands after
  every run and rebuilds the roster. With a row's panel open on its Setup tab,
  the panel comes back on the same row and tab carrying the **new** snapshot —
  asserted end to end: the
  change-detection lead reads `Unchanged since the last deploy.` before a push
  and `Unchanged since <sha>.` after the pushed change deployed, with no click
  in between. Without the re-open the panel is simply gone (the assertion fails
  on a missing element), which is what made UAJ1b flaky.
- **UR7 — Arrow keys move between rows.** With three rows on Deploys and on
  Stacks, `ArrowDown`/`ArrowUp` step the focus to the neighbouring row control,
  `Home`/`End` jump to the first/last, and the ends do not wrap.
- **UR8 — Chips count and hide.** With one unhealthy and one parked stack the
  chips read `All 3`, `Needs you 1`, `Healthy 1`, `Not deployed 1`; chips at zero are absent.
- **UR9 — Needs you.** The chip leaves the unhealthy stack, the line reads
  `Showing 1 of 3 stacks`, the orphan block is hidden, and a reload shows `All`.
- **UR10 — No match.** A chip plus a text outside it shows `No stack matches.`;
  **Show all stacks** chooses `All` and clears the text.
- **UR11 — Keyboard.** One tab stop; arrows, `Home` and `End` move the choice
  and the focus, and `Esc` chooses `All` while the field is not focused.
- **UR12 — An open row stays.** A paused stack resumed while its detail is open
  under `Waiting` stays until the detail closes, then the empty state says
  `No stack is in this state right now.` and the focus is on the chosen chip.
- **UR13 — Fit.** At 360x800, 390x844 and 1194x834 on a touch screen the view
  does not scroll sideways, nothing reaches past the viewport and every chip is
  at least 44px high.
- **UR14 — The field is there.** Without any action the search field is visible
  with its placeholder.
- **UR15 — Image tag.** Typing a running image's tag leaves its stack only.
- **UR16 — Sort by Name.** With the unhealthy stack leading by default and
  `Group by` on `Nothing`, `Name` orders the rows, keeps the open detail and survives a reload.
- **UR17 — Bar fit.** At 320x640, 360x800, 390x844 and 1194x834 nothing in the
  view reaches past the viewport; up to 700 px field and both selects are at
  least 40px high. At 744x1133 the field has its own line above the selects.
- **UR18 — Sort per host.** With a peer and `Group by` on `Host`, `Name` orders
  the rows inside each host's block and keeps the hosts in place.
- **UR19 — Empty roster.** No stacks: the empty state shows, no search bar.
- **UR20 — Touch size.** On a touch screen at 360x800, 390x844, 744x1133 and
  1194x834 the field, its clear button and both selects are at least 44px
  high and nothing scrolls sideways.
- **UR21 — Peer search.** A peer's image tag, known from the peer's health,
  leaves its row only.
- **UR22 — Unknown stored sort.** The select shows `Trouble first`.
- **UR23 — Steady field.** At 390, 701 and 1194 px typing changes neither the
  field's width nor the select's position.
- **UR24 — Running deploy.** While a stack's `up` is held, the chips count it
  under `Waiting`; after it ends, under `Healthy` again.
- **UR25 — Focus across a rebuild.** A run rebuilds the roster rows; keyboard
  focus stays on the same stack's row.
- **UR26 — One word and a count.** A healthy row reads `healthy` and `1 of 1`
  and has no sentence; the parked row reads `parked` without a count.
- **UR27 — Trouble in one sentence.** With one container unhealthy the word is
  `not healthy`, the sentence names it and the count is `0 of 1`.
- **UR28 — Live word.** The word follows the health to `not healthy` and back.
- **UR29 — One tap target.** A row holds no link or button; a click on its
  commit id opens the detail and the page stays.
- **UR30 — Autosync.** Pausing a stack turns its word to `paused` with a
  sentence.
- **UR31 — Lost peer.** A peer's row reads `last known`, without a mark, once
  the peer is unreachable.
- **UR32 — Mark without height.** A row that differs from Git carries `≠ Git`,
  no second line, and is as tall as the same row without it.
- **UR33 — Long sentence.** At 320, 360, 390 and 1194 px a long sentence wraps;
  nothing scrolls sideways or leaves the viewport.
- **UR34 — Touch height.** On a touch screen every row is at least 56 px high.
- **UR35 — Running deploy words.** A held run reads `deploying` on the running
  stack and `waiting` on the one queued behind it, then both settle.
- **UR36 — Seven columns.** At 1440 px with two peers the header names Stack,
  Host, State, Health, Version, Update and Last deploy, and each cell starts
  where its header does.
- **UR37 — One selected host.** Deselecting the peers in the Hosts drawer takes
  the Host column and its header away.
- **UR38 — One line.** At 1440 px on one host a healthy row is 38–44 px high and
  there is no Host column.
- **UR39 — Phone list.** At 390 px there is no header; the state word stands
  right of the name on line one, health and time on line two, no badge and no
  commit.
- **UR45 — Unchanged cells stay.** A health poll that changes `web` leaves
  `api`'s health pill the same element.
- **UR46 — Refocused state chip.** With a chip focused and the page scrolled
  down, a health poll rewrites the counts; the scroll position and the focus
  stay.
- **UR49 — Unchanged version stays.** A health poll that changes `web` leaves
  `api`'s version chip in place; a new version still replaces it.
- **UR40 — Narrowest phone.** At 320 and 412 px a 40-character stack name and a
  long image tag leave nothing scrolling sideways or past the viewport.
- **UR41 — Update in a word.** The registry stub's newer tag reads `minor 1.5.0`
  with `data-level`, and the version chip carries no marker.
- **UR42 — Beside an open detail.** At 1440 px an open row turns the list into
  two lines without a header; closing brings the table back.
- **UR43 — Full Last deploy.** At 1000 px a `rolled back` row with the absolute
  time shows badge, time and commit uncut; at 999 px the header is gone.
- **UR44 — Running hook uncut.** At 1000 px the running hook's phase stays
  inside the Last deploy cell.
- **UR47 — Changed on host.** The chip counts the one stack that differs, shows
  only it, and the search word `changed` finds it; no sideways scroll at
  360x800, 390x844 and 1194x834.
- **UR48 — Nothing differs.** With `All` shown, the chip is absent.

### 4.20 UI — Maske S: cross-view stack jump

The compass jump button in the head of a deploy detail (§4.56) switches to the
Stacks view and lands on that stack's row there
(`internal/ui/UI_SPEC.md#cross-view-stack-jump`), on the default two-stack boot
(`api`, `web`). Behaviour-only (no snapshot).

- **US1 — Deploys → Stacks.** Clicking the jump button in a deploy row's detail
  switches to the Stacks view; the (sole) roster row for that stack is visible,
  briefly carries `.jump-target`, which clears again on its own, and has its
  detail open.
- **US2 — Now → Activity.** A failure entry on Now lands on the stack's newest
  deploy row, not an older one, and clears a leftover deploy filter.
- **US3 — The jump leaves the panel open.** The deploy detail it started from is
  still open on return to Activity.
- **US4 — retired.** It started from the jump in the Stacks detail head, which
  is gone.
- **US5 — A leftover filter doesn't hide the landing row.** The roster is
  filtered to a *different* stack and left that way; jumping from a deploy row
  clears the stale filter, so the landing row is visible, not `.filtered-out`.

### 4.21 UI — Maske T: Container logs (ADR-0037)

A live `docker compose logs` panel opened from a logs icon, per stack (merged)
and per container. Boots with `healthPoll: 1` and `setStackHealth` so the
per-container icons appear on the Containers tab's service lines and the `?services=`
selection validates; the stub `docker` answers `compose … logs` with a fixed
backlog (a single service drops the compose prefix, the whole stack and a
multi-service subset keep `<stack>-1  | `). Behaviour-only (no snapshot).

- **UT1 — Per-stack panel.** The Logs action (`clog-btn`) in the head of the
  newest row's deploy detail opens a `clog-panel` that streams the backlog (the
  merged view keeps the `web-1` service prefix) and shows the `clog-live` pill;
  clicking the action again closes it.
- **UT2 — Per-container panel.** On the Containers tab of the stack's Stacks
  detail, clicking a `health-service` line's `clog-btn` switches to the Logs tab
  with that one service's log (scope `web / app`, no compose prefix).
- **UT3 — Single log open.** Opening a second log (another stack's detail
  action) closes the first — at most one `clog-panel` exists at a time.
- **UT4 — In-log type-to-search.** With a log open, typing routes into its search
  (the `deploy-filter` is *not* revealed): the matching line highlights
  (`.clog-hit`), the rest hide, and the hit count shows.
  (UT5/UT6, the Logs view's own search/wrap/fullscreen/live controls, moved to
  §4.3 as UB8/UB9 once the view became a page-sized `clog-panel` with those
  controls inline in its own header instead of a popover.)
- **UT7 — Per-service filter.** On a two-service stack, the funnel tool reveals
  the `clog-svcs` chip row (`all` + one per service). Selecting one service names
  the scope (`web / app`) and drops the compose prefix; adding a second gives a
  subset scope (`web / app + db`) with the prefix back; `all` returns to the
  merged stream. A single-service stack shows no filter tool (UT1 asserts its
  absence).

- **UT8 — A refused stream reads as closed.** The container-log request is
  intercepted in the browser and answered `429` (the stream cap's refusal), so
  the terminal case is staged without a server seam and without waiting on the
  clock. The footer must say `stream closed`, never `reconnecting` — `EventSource`
  does not retry a non-2xx — and the live/pause pill must follow it: `.dead`,
  labelled `closed`, and inert, so a click cannot put `live · streaming` back on
  a stream that is gone.
- **UT9 — A log opens wrapped.** At desktop size the wrap button starts pressed
  and a 400-character backlog line (start option `logBacklogLine`) makes neither
  the body nor the detail panel scroll sideways. The panel stays inline. The
  button then unpresses and the line drops to a smaller height.
- **UT10 — On a phone the log opens full screen.** At 390×844 the panel covers
  the viewport with the focus on its full-screen button, which reads
  `Close full screen`, shows a `×` and has no pressed state. The button, or one `Esc`, closes the panel, leaves the
  stack detail open and focuses the Logs action; still so after turning the
  device. With a search open the first `Esc` closes only the search. The head
  does not move while the body scrolls, and with the stream paused the last line
  ends above the foot.
- **UT11 — Controls are at least 44 px on touch.** With `hasTouch` at 390×844
  each of the nine head controls of a two-service stack measures 44×44 or more.
- **UT12 — The open log does not widen the page.** A long stack name and a long
  line at 320×640, 360×800, 390×844 and 1194×834: no page scroll sideways and no
  element of the panel past the viewport.
- **UT13 — The hook log on a phone.** At 390×844 a running hook's log opens
  full screen and wrapped; its full-screen button closes it and focuses the
  hook's logs icon again.
- **UT14 — The inline log on a touch tablet.** With `hasTouch` at 1194×834 the
  panel stays inline and neither the page nor any element of it passes the
  viewport.

### 4.22 UI — Maske U: Deploy hooks (ADR-0038)

The hooks UI surface: the hook commands on the **Setup tab**, the hook
output attributed in the log, and the **running-hook phase** + inline hook log.
Boots in **discovery mode** with a host-config override that declares hooks for
`web` — harmless `echo`s (they succeed and their stdout is attributed to the
stack), plus a hook that blocks on the harness's hook-hold file for the
running-hook cases, so the phase stays observable until the test calls
`releaseHook()` — the same file-gate idiom as `hold()`/`release()` on `up`
(§4.7), just for a hook command instead of `compose up`. The running-hook
masks use `readiness: 'listening'` so the page loads while the deploy is
parked in the held hook. No real docker — hooks run via real `sh -c`.
Behaviour-only: the visual-snapshot masks configure no hooks, so the phase
never appears in a baseline (and the status cell only stacks `:has(.hook-phase)`),
so no baseline shifts and no new snapshot is added.

- **UU1 — Hooks in Setup.** `web`'s Setup tab lists the two `pre_deploy` and the
  one `post_deploy` command verbatim; `api` (no hooks) reads that nothing runs
  before or after a deploy.
- **UU2 — Log attribution.** In the Logs view, filtering to `web` shows the
  hook's `echo` output as a `log-line` with a `[web]` `stack-prefix` — the
  attribution that lets the hook log filter by stack.
- **UU3 — Running phase + inline log.** With the held hook in flight, the
  deploying `web` row shows the `hook-phase` (`pre_deploy hook …`) and carries no
  hooks control (the pulse rides the Stacks detail, UU4). The phase's logs icon opens the
  container-logs panel **in skipper mode** inline (the `deploys-table` stays
  visible — no page jump), streaming the stack-filtered `/api/logs` (the
  `clog-body` shows the hook output). The test calls `releaseHook()` once done
  so the deploy settles before teardown.
- **UU4 — Phase in the roster.** The same running-hook phase renders on the
  Stacks `roster-row` for `web`, identical to the Deploys view. Once its detail
  panel opens, the **Setup** tab carries the pulse (`data-hook-active`) at once —
  a panel opened mid-hook must not wait for the next hookrun frame — and on it
  the **Before a deploy** row pulses and shows the phase with its logs icon.
- **UU5 — Rollout in Setup.** A stack with a `rollout` block: its Setup row reads
  `On for` the rolled services.
- **UU6 — The hook log opened from Setup.** Choosing the Logs tab replaces it
  with the container log, also with the tab already selected; closing the detail
  or opening another closes it; after the run rebuilds the list it still follows
  its panel.

### 4.23 UI — Maske V: Multi-host federated UI (ADR-0048)

The read-data fan-in: the primary (`host_name: host-a`) merges each peer's
deploys, stacks and health into one UI. The harness stands up a **reachable stub
peer** (`host-b`) — a small HTTP server serving its `/api/v1/snapshot` (curated
to `stacks`/`health`/`app_links`) and `/api/audit` — plus an **unreachable
peer** (`host-c`, a stub that drops every connection), via the `peers` / `hostName` start options. No
real second skipper; the stub is enough to exercise the merge, filter and
offline paths. Behaviour-only: the multi-host surface only appears when peers are
configured, so no existing snapshot shifts, and the colour assignment is
unit-tested (`app-helpers.test.js`).

- **UV1 — Merged feed + host chips.** The `hosts-btn` is enabled and reports
  `3/3`; the feed interleaves local (`host-a`) and peer (`host-b`) rows, each
  tagged with a `.host-chip` chip. The two hosts' dots render distinct palette slots
  (`data-host-color`) and distinct computed colours (the merged view's point;
  the per-theme adjacent-slot distinctness is unit-tested in `app-helpers.test.js`).
- **UV2 — Chip = click-to-filter toggle.** Clicking a `host-b` chip isolates the
  feed to `host-b` (local rows hidden, `deploys-table` gains `host-filter-active`,
  the badge reads `1/3`); clicking a dot again clears back to `3/3` and all rows.
- **UV3 — Hosts drawer multi-select.** The drawer lists one `host-row` per host
  (self + 2 peers); deselecting `host-b` drops its rows while local rows stay;
  `hosts-all-btn` ("Select all") restores every host.
- **UV4 — Offline peer flagged, not blanked.** The unreachable `host-c` gives the
  control the `has-offline` state and shows the `host-stale-banner` naming it; in
  the drawer `host-c`'s reachability dot reads `down` beside the visible
  `host-reach` label `unreachable` (also in the row's `aria-label`) and `host-b`'s
  dot reads `up` with no label, a
  peer carries an "open its own UI" `host-link` and `self` does not.
- **UV5 — Merged roster.** The Stacks view lists local and peer stacks together,
  host-tagged; a peer `roster-row` shows its status badge and host tag but no
  `jump-btn` / `clog-btn`, and deselecting a host in the Hosts drawer hides its
  rows.

- **UV6 — Peer row never dead-ends.** A peer row is a read-only mirror, but
  clicking it opens the same deploy detail as a local row (`data-host` = the
  peer; Commit and Files facts from the audit record) and loads the peer's diff
  into its Changes tab through the
  primary's proxy (`GET /api/peers/{name}/events/{id}/diffs`, stub-served by the
  harness `diffs`), rendered as a normal `diff-panel`. This is the case behind
  the "clicking the peer `_nixos` row does nothing" report.
- **UV7 — Filter persists across a reload.** Narrowing to `host-b` via the
  drawer, then reloading, restores the same narrowed view once the peers
  snapshot re-arrives (`host-a` rows stay hidden, badge reads `1/3`);
  clicking "Select all" and reloading again restores the unfiltered `3/3`
  view, proving the cleared filter (`localStorage` key removed) also
  survives a reload rather than resurrecting a stale narrow filter.
- **UV8 — Chips follow the Hosts drawer.** Deselecting the peer under
  `Needs you` recounts the chips and the count line and shows the empty state;
  **Select all** restores them.
- **UV9 — A lost host raises no alarm.** A peer that stops answering keeps its
  rows, but they leave the state chips, `Has update` and the Updates count.
- **UV10 — Focus survives a peers refresh.** A focused peer row keeps keyboard
  focus when the peers snapshot rebuilds it.
- **UV11 — Own rows keep their host tag.** After each peers snapshot an own
  Stacks row has exactly one host tag and no host button.
- **UV12 — A click spanning a deploy event.** A deploy event that re-renders the
  Hosts drawer between press and release of a host row still toggles that host.
- **UV13 — Reduced motion.** With no transition to run, the Hosts drawer carries
  `data-settled="true"` once open.

### 4.24 UI — Maske W: `_nixos` rebuild row (ADR-0025)

The NixOS-rebuild pseudo-stack's deploy row. The harness (`nixosRebuild`) commits
a `configuration.nix` and stubs `systemd-run` / `systemctl` to a fast success, so
the startup sync runs a (fake) `nixos-rebuild` and emits a real `_nixos` row;
`setNixConfig` + a webhook then pushes a second rebuild carrying a real git diff.
No real switch. Behaviour-only.

- **UW1 — Affordances.** The `_nixos` row's deploy detail has a close button but
  **no** `jump-btn` (it is not in the Stacks roster) and **no** container-logs
  `clog-btn` (it is not a compose project).
- **UW2 — Click never dead-ends.** A diff-bearing `_nixos` row (`data-has-diffs=1`)
  opens its diff/files panel on a row-body click. (A row with
  nothing hashed falls back to the history panel — the general never-dead-end
  rule, unit-covered by the click handler; here the realistic diff case is
  asserted.)

### 4.25 UI — Maske X: Peer health parity (ADR-0048)

The fan-in curates each peer's `health` / `healthwatch` / `app_links` (not just
its roster + deploys), so a peer's rows reach the same at-a-glance detail as a
local stack. The harness stub peer (`host-b`) serves those states in its
snapshot; local health is enabled with `healthPoll` so the parity shows on both
sides. Behaviour-only (peer rows appear only when peers are configured, so no
snapshot shifts).

- **UX1 — retired.** It pinned the health pill on peer deploy rows; deploy rows
  no longer carry one, so the fanned-in health shows on the roster (UX2).
- **UX2 — Inline pill on peer roster rows, app-link in the panel.** In the
  Stacks view a peer `roster-row` shows the `health-pill` inline and no
  `detail-open-app`; the link rides the head of its `detail-panel.peer-panel`. Local
  roster rows carry the pill too (the roster surfaced no live health for anyone
  before).
- **UX3 — Peer deploy → containers.** A peer row's deploy detail carries **Show
  in Stacks** (`jump-btn`), which lands on the peer stack's Stacks
  `detail-panel` (`data-host="host-b"`) with its `health-panel` (`health-service`
  lines from the fanned-in health), each carrying a per-service `clog-btn` (its
  streaming behaviour is Maske Y).
- **UX4 — Healthwatch timeline.** **Show in Stacks** from the failed peer
  `postgres` row's deploy detail opens the peer stack's Stacks detail (never the
  primary's own local health panel); its Containers tab renders the fanned-in
  `healthwatch` as the `health-history` / `health-phase` status timeline.
- **UX5 — Peer alarm.** With only the peer's `postgres` unhealthy, the Now tab
  reads `1` and the Now entry carries the `host-b` tag. At 360, 390 and 1194 px
  nothing on the Now page scrolls sideways, and a tap on the entry flashes the
  `host-b` `postgres` roster row.
- **UX8 — Peer alarm under a host filter.** The own host also has an unhealthy
  `postgres`. Filtering to one host keeps the count of `2`; a tap on the hidden
  host's Now entry flashes that host's roster row and shows all hosts again, in
  both directions.
- **UX9 — A peer jump keeps the filter.** Filtered to `host-b`, with own stacks
  of the same names, the `jump-btn` of a `host-b` deploy detail flashes the
  `host-b` roster row, and the own row stays hidden.
- **UX10 — The flash survives a peers refresh.** A jump to a `host-b` row,
  followed by the refresh that rebuilds the peer rows, leaves the new row
  flashing, in Deploys and in Stacks.
- **UX11 — A click survives a peers poll.** A poll that only moves `last_seen`,
  delivered to the page's stream between mouse down and mouse up, leaves a click
  on a peer deploy row, on its **Show in Stacks** and on a peer roster row
  intact; a poll that changes a health status reaches the row.
- **UX12 — Peer ages advance.** With unchanged polls and a hand-jumped browser
  clock, a peer row's time and incident tag, its open Stacks detail (last
  deploy, health phase, history) and its open deploy detail age in place: the
  elements stay the same.
- **UX13 — An expanded history survives the tick.** A peer panel's expanded
  health timeline and History list keep their toggle label, `aria-expanded` and
  full list after a hand-jumped tick, and the health strip's widths move on.
- **UX14 — A lost peer's heading ages.** Grouped by host, the "last known" note
  of an unreachable peer advances on the tick without replacing the heading.
- **UX6 — Unhealthy first per host.** In the Stacks view, grouped by host, the
  own rows stay on top, and the unhealthy `host-b` `postgres` row leads its host's group ahead of
  `gitea`. Nothing scrolls sideways at 360x800, 390x844 or 1194x834.
- **UX7 — Order holds under an open panel.** Grouped by host, with the peer
  `gitea` panel open, a
  peers refresh that swaps the two healths leaves the rows where they are, and
  an unhealthy stack new in that refresh lands at the end of the group.

### 4.26 UI — Maske Y: Peer container logs (ADR-0048)

The last local-only affordance closed. The browser can't reach a peer
cross-origin, so the primary proxies the peer's container-logs SSE stream at `GET
/api/peers/{name}/container-logs/{stack}` (service selection rides `?services=`;
the streaming sibling of the diff proxy). The peer's containers panel now carries
the same per-service log button local stacks have. The harness stub peer
(`host-b`) streams canned SSE frames for `gitea` so the proxy has something to
forward. Behaviour-only.

- **UY1 — Peer container log streams through the proxy.** Opening a peer row's
  containers (**Show in Stacks** from its deploy detail) and clicking a container's `clog-btn` opens the live `clog-panel`; its `clog-body`
  fills with the peer's log lines, forwarded frame-by-frame through the proxy.
- **UY2 — Leaving closes.** Leaving the Logs tab closes the peer log, like a
  local one.
- **UY3 — Survives the peers poll.** A peers poll that changes a health status
  rebuilds the open peer panel; the open `clog-panel` moves into the rebuilt panel, still streaming,
  instead of vanishing with the old one.

### 4.27 UI — Maske Z: Unhealthy-stack visibility (ADR-0027 extension)

A currently-`unhealthy` stack is announced on the Now tab and the Now page, and
its Stacks row is marked. The harness enables the poller (`healthPoll`) and
scripts each stack's container state.

- **UZ2 — A Now entry jumps to the stack.** A tap on the unhealthy stack's entry
  under `Needs you` opens that stack in Stacks.
- **UZ3 — Cross-view presence + recovery.** The tab count survives a switch to
  the Stacks view and goes when the last unhealthy stack recovers.
- **UZ4 — Stacks floats + marks unhealthy first.** The unhealthy roster row sorts
  to the top (a stable sort keeps the healthy remainder alphabetical) and wears a
  `data-health="unhealthy"` marker (driving the severity bar + tint) a healthy row
  lacks; a tap on its Now entry opens it in Stacks and flashes that `roster-row`.
- **UZ5 — The first health snapshot sorts once.** After a reload the roster
  arrives before health; the first snapshot moves the unhealthy stack to the top
  without a view switch, and the view does not scroll sideways at 360, 390 and
  1194 px.
- **UZ6 — An open panel keeps the rows.** Loaded on a stack's deep link, the
  health marker arrives while the panel is open and no row moves.
- **UZ7 — A stale replay does not use up the sort.** On a scripted stream a
  health snapshot marked `stale` precedes the fresh one; the rows end up in the
  fresh snapshot's order.
- **UZ11 — The Now tab and page announce.** With one unhealthy stack the tab
  count reads `1`, the header holds no badge for it, and `Needs you` lists it.
- **UZ12 — A peer is announced the same way.** The same for an unhealthy stack of
  a peer, listed with that host.
- **UZ13 — No band above the list.** With the first deploy row and the tab count
  visible, the Deploys view holds no attention element.
- **UZ14 — A failed rebuild needs you.** A failing `nixos-rebuild` puts `_nixos`
  under `Needs you` with the tab count `1` and the headline `1 thing needs you`;
  at 360, 390 and 1194 px nothing scrolls sideways; a tap flashes its Activity
  row. A later successful rebuild removes it.
- **UZ15 — A stack left out needs you.** An override without a stack directory is
  listed and counted; adding the directory removes it.
- **UZ16 — A peer's failed phase.** A peer publishing `_config` as failing is
  counted and listed under its host.

### 4.28 UI — Maske AA: Accessibility sweep (Tier 2)

The keyboard/AT-facing guarantees the a11y sweep added (see UI_SPEC.md
"Accessibility"). Behaviour-only — the contrast retune (T2.5) and the
transparent touch-target overlays (T2.9) have no behavioural surface, so they
carry no assertion here (contrast is verified by construction against WCAG, the
overlays leave the rendered pixels unchanged); the 44px touch-screen targets do
(UAA7).

- **UAA1 — Keyboard focus ring.** The first keyboard `Tab` lands on a header
  control that must show a non-`none` outline with a positive width — the
  `:focus-visible` ring that was absent on the glyph-only controls before.
- **UAA2 — Drawer focus management.** Opening the autosync drawer from the
  keyboard pulls focus onto its first control (`global-switch`); `Escape` closes
  it and returns focus to `more-btn`. The drawer is `aria-modal`.
- **UAA3 — Live region.** The `a11y-announce` region is empty at boot (the
  startup deploy is history), then a live webhook deploy fills it with the spoken
  outcome (`web deployed successfully`) — proving live outcomes announce and the
  history replay stays silent. Between the two, the test waits for the region's
  `data-announce-ready` to reach `1` rather than sleeping past the post-connect
  gate: the gate publishes its own state precisely so this stays an assertion.
  The suite contains no `waitForTimeout`, and `make check-no-sleeps` keeps it
  that way — if a wait seems unavoidable, the missing piece is a signal in the
  UI, not a longer timeout.
- **UAA4 — Host-row checkbox (multi-host).** Each drawer `host-row` is
  `role="checkbox"` with `aria-checked` = in-view; `Space` on the focused row
  toggles it (narrowing the merged feed, `host-filter-active`) and focus is
  restored onto the same host's rebuilt row.
- **UAA5 — Host-mono chip keyboard (multi-host).** The per-row identity chip is a
  `role="button"` quick filter; `Enter` on a focused chip isolates the view to
  that host, like a click.
- **UAA6 — Drawer close button.** The autosync drawer's `drawer-close` is named
  `Close`; opening still focuses `global-switch` (not the close button), and
  `Enter` on the close button closes the drawer and returns focus to `more-btn`.
- **UAA7 — Touch targets.** Under `hasTouch` (so `pointer: coarse` matches — the
  test asserts it), every head action (`.dp-actions .btn`) and `.dp-tab` of an open deploy detail and the
  drawer close button measure at least 44px.
- **UAA8 — Head action names.** In an open deploy detail every icon-only head
  action (`.dp-head .btn`) carries a non-empty `aria-label`, and the
  `jump-btn` label starts with `Show in `.

### 4.29 UI — Maske AB: retired

UAB1–UAB4 tested the header search button that revealed a view's filter. The
button opens the Find dialog (§4.65); type-to-search stays in UG1.

### 4.30 UI — Maske AC: View-toggle active-bar + options caret (T3.12)

The cues on the view bar. A **top bar** (an intentional `::before`
rectangle) marks the active view on every view, Logs included. More opens from
its own `more-btn`, whose `aria-expanded` follows it; the tabs carry no popover
cue. Behaviour + computed-style only (no snapshot).

- **UAC1 — Bar on the active view only.** The active button shows the bar
  (`::before`, 3px); inactive ones none; tabs carry no `aria-haspopup`.
- **UAC2 — Logs.** Logs and Stacks both show the bar and More.
- **UAC3 — `aria-expanded`.** More's `aria-expanded` follows the popover; a tap
  on the active tab does not open it.
- **UAC4 — Honest `aria-expanded`.** Switching views closes the popover and
  resets it to `false`.
- **UAC5 — Hidden view title.** One `h1[data-testid="view-title"]` exists and
  reads Activity, then Stacks, Log and Activity again as the tabs are clicked.

### 4.31 UI — Maske AD: deploy-row ⋯ overflow menu (retired)

UAD1–UAD5 covered the `⋯` menu (`more-btn`) that collapsed the newest deploy
row's history, container-logs and hooks actions. Deploy rows no longer carry
controls: history and hooks live in the Stacks detail, the Logs and Show in
Stacks actions in the head of the deploy detail. The mask is retired with the
menu and its IDs are not reused.

### 4.32 UI — Maske AE: the Stacks row's identity cell

UAE1–UAE6 covered the roster row's inline action cluster (jump, app link,
logs, hooks). The row no longer carries controls — they are the head of the
stack's detail panel, Maske BC (§4.56) — so those cases are retired with it
and their IDs are not reused. What remains is the row's identity on a narrow phone.
Behaviour-only.

- **UAE7 — An over-long name clips instead of moving.** At 320 px a
  29-character stack name stays on the icon's line, ellipsised, beside the state
  word, with the full name in the element's `title`.

### 4.33 UI — Maske AF: Status-badge icons + solid worst states (T3.14)

Every status badge (§3, [Status badges](../../internal/ui/UI_SPEC.md)) leads with an
icon (`svg.badge-ico`) from the pure `statusIcon` helper, and the two worst
terminal states — `rolled_back_unhealthy` / `heal_exhausted` — render as a solid
danger chip instead of the smallest 9px two-line text, correcting the inverted
hierarchy where the most attention-critical states were the quietest (T3.14). The
spec drives the real self-heal loop (like §4.12) so `success`, `healed` and
`heal_exhausted` badges all surface in one run. Behaviour-only; the solid look is
also captured by the regenerated §5 snapshots.

- **UAF1 — Success carries an icon.** The startup `success` badge contains one
  `svg.badge-ico`; its text stays exactly `success` (the icon adds no text node,
  so the existing text assertions across masks are unaffected).
- **UAF2 — Healed carries an icon.** After the stack turns unhealthy, is
  redeployed and recovers, the `healed` badge also leads with a `badge-ico`. A
  second outage the one allowed redeploy cannot fix then yields the
  `heal_exhausted` badge below.
- **UAF3 — Worst state is a solid two-line chip.** The `heal_exhausted` badge
  carries the warning `badge-ico`, still shows both stacked label lines
  (`self-heal` / `failed` inside `.badge-lbl`), and reads its wording.
- **UAF4 — Solid vs dim.** The `heal_exhausted` badge's settled
  `background-color` is opaque (alpha ≈ 1) while a dim badge (`success`) is
  translucent (alpha < 0.9) — a deterministic computed-style read, no timing.

### 4.34 UI — Maske AG: First-run header tour (retired)

UAG1–UAG5 covered a one-time notice that told a fresh browser where the settings
are. The header names its controls in words, so the tour is gone. The mask is
retired with it and its IDs are not reused.

### 4.35 UI — Maske AH: Feedback & error states (T4.16 / T4.17)

Two feedback gaps, both driven deterministically (route control, no timers) — see
[Loading vs. empty](../../internal/ui/UI_SPEC.md#event-lifecycle-sse) and
[Failed detail fetches](../../internal/ui/UI_SPEC.md#failed-detail-fetches). For T4.17,
holding `/api/events` holds the `synced` marker, so the loading skeleton stays
up until the test releases the gate; that marker is what then reveals the empty
state or the rows. For
T4.16, a route that answers the first hit with an error status then continues
exercises both the failure line and the Retry recovery in one flow.

- **UAH1 — Skeleton → genuine-empty.** A stack-free instance: while the stream
  is held, `loading-state` is visible and both the table and `empty-state` are
  suppressed; on release the empty (`synced`) history flips it to `No deployments
  yet`, table still hidden.
- **UAH2 — Skeleton → table.** With a deploy present, the released history paints
  the row and shows the table — the empty state never flashes.
- **UAH3 — Audit history load-error + retry.** A `500` on `/api/audit` shows the
  amber `load-error` (`Couldn't load deploy history`, not `No recorded deploys`);
  Retry re-fetches and lists the record.
- **UAH4 — Diff load-error + retry.** A `500` on `/api/events/*/diffs` shows the
  `load-error` inside the deploy detail's Changes tab (its facts stay visible)
  instead of a silent drop to the file list; Retry loads the real diff panel.
- **UAH5 — Peer-diff load-error + retry.** A `502` on the peer-diff proxy keeps
  the peer deploy detail's facts and shows `Couldn't reach <host> for the
  diff.` in its Changes tab; Retry loads the peer diff there.
- **UAH6 — Non-404 audit failure.** A `403` on `/api/audit` is a `load-error`,
  never "No recorded deploys"; only a `404` reads as empty.
- **UAH7 — Blocked storage.** With `window.localStorage` throwing on every access
  the app still paints its deploy rows (preferences live in memory for the session).
- **UAH8 — No icon request for a known-iconless stack.** With a cached icon-set
  miss seeded for `web` the `stacks` snapshot flags it `no_icon`; its row shows the
  monogram and the browser never requests `/api/icons/web`, while the unflagged
  `db` still does (the control that proves the listener sees icon requests).

Behaviour-only (no snapshot): the states are structural (`data-testid` + text),
and the skeleton shimmer / spinner are animations a visual baseline would have to
freeze anyway.

### 4.36 UI — Maske AI: Per-service image delta

A deploy carries `image_changes` (service, old, new) on its SSE payload; the row
surfaces which service updated — and to what — in its **Change column** (its own
line on a phone), without opening the diff. See
[Image delta](../../internal/ui/UI_SPEC.md#image-delta). Each case rewrites a stack's
compose (`setStackImage` / `setStackServices`) and fires a signed webhook, so the
deploy runs for real against stub docker and the delta renders from the actual
image change — no hand-fed events.

- **UAI1 — Tag bump.** A one-service `nginx:1.25 → 1.26` bump shows the service
  name (`app`) with the old tag struck through and the new tag in the add colour,
  in the Change column — right of the Stack cell and flush with its header (the
  alignment that makes a column worth it) — plus the `aria-label`
  (`app updated from 1.25 to 1.26`) and the full-reference `title`.
- **UAI2 — Service always labelled.** A lone service named after its own stack
  (`worker` in stack `worker`) still shows its service label — the chip names
  which service moved, not the stack — rendering `worker 2.0 → 2.1`.
- **UAI3 — One chip plus a count.** Four changed services render one chip (`app`)
  and a muted `change-more` `+3`, like the Stacks Version column; the row's
  deploy detail lists all four in its Change fact.
- **UAI4 — Digest-only rebuild.** A same-tag digest change (`nginx:1.25@sha256:…`)
  shows the shared tag `1.25` plus a `↻` rebuilt marker (no raw digest pair); the
  full digest is on the chip's `title`.
- **UAI5 — Responsive.** On a 390 px viewport the row is two lines: name and time
  on the first, the Change cell below the name and the result to its right on
  the second (asserted by bounding box, all boxes read in **one** measurement
  pass so a prepended row cannot have two reads describe different rows). The
  duration and SHA are hidden; the name still renders in full (no ellipsis).
- **UAI7 — Tablet.** On a 744 px viewport (iPad-mini portrait) the four columns
  stay on one line in column order — name · result · change · time — with
  `+1` beside the chip; the When cell drops its duration so the name keeps its
  floor rather than being squeezed away.
- **UAI6 — retired.** It switched the Changes column off; the column is always
  shown.
- **UAI8 — No column setting.** A deploy with an image change shows its chip in a
  fresh browser, and More has no switch for the column.

### 4.37 UI — Maske AK: Service versions in the Stacks view

The health poll reports the image each container runs, which rides the `health`
snapshot: a roster row's **Version** cell names the service the stack is named
after plus its running version, and the expanded containers panel carries every
service's version — the same chip the Deploys Version column renders (Maske AI).
See [Service versions](../../internal/ui/UI_SPEC.md#service-versions). Health is
seeded per stack (`initialHealth` / `setStackHealth` now carry `Image`), so the
versions render from a real snapshot.

- **UAK1 — Lead version on the row.** A three-service `immich` shows one chip:
  `immich-server v1.119.0` (the shorter of the two name matches, never the
  alphabetically-first `database`) plus `+2`, with the `aria-label`
  (`immich-server running v1.119.0`), the full-reference `title`, and no `→`
  (a running version is a fact, not a change). Its own column between Stack and
  Status, asserted by bounding box.
- **UAK2 — No arbitrary lead.** A role-named stack (`monitoring` over
  prometheus/grafana) gets no chip at all — the cell reads `2 services` and defers
  to the panel.
- **UAK3 — Every version in the panel.** Expanding lists all three versions
  (`data-testid="health-version"`) beside the state/status the panel already
  showed, the panel carrying `has-versions`; the chip drops its service label
  there, since the line already names it.
- **UAK4 — Degrades to nothing.** A snapshot without `Image` (an older skipper, or
  a peer of one) leaves the cell empty and the panel without the version column —
  never an empty chip or an empty track.
- **UAK5 — Patched in place.** A later poll carrying a new image updates the cell
  (`v1.120.0`, count gone) while the row's open panel survives — the versions
  arrive with health, not with the roster snapshot.
- **UAK6 — Tablet.** On an 820 px viewport there is no header and no SHA, and
  the version stands on the line below the name.

Behaviour-only (no snapshot): the cell is structural, and the lead-service and
token logic are covered by the `app-helpers` unit layer (`rosterVersion` /
`imageRepoName` / `shortImageTag`).

### 4.38 UI — Maske AJ: Roster change detection

skipper redeploys a stack only when one of its hashed inputs changes
(Invariant 2), so the most common operator question is not "what happened" but
**"why did nothing happen"**. The Setup tab of a roster row's detail panel
(§4.56) answers it in place: which inputs are watched, and the commit nothing has changed since. See
[Change detection](../../internal/ui/UI_SPEC.md#change-detection). Data rides the
`stacks` snapshot, so there is no fetch and no loading state.

- **UAJ1 — Watched inputs + since-commit.** Opening a cleanly deployed stack
  with no health data opens its panel on the Setup tab (`data-tab=setup`,
  no `audit-panel` beside it — one tab at a time); `watched-panel` leads with
  `Unchanged since <7-char sha>.`,
  and lists the stack's compose file **repo-relative** (the path the operator
  edits and commits, not the clone's absolute location). Closing the row removes
  it with the panel. The stack's hashed *config* renders as its own
  non-path entry (`watched-config`), never as a file. The lead's reference point
  is the deploy itself on a stack's *first* deploy (no prior commit to diff
  against).
- **UAJ1b — Since-commit after a real change.** A pushed compose bump deploys
  for real, and the lead then names the short SHA the stack is at — the actual
  answer to "I pushed, why is this stack quiet". Gated on **row counts**, not on
  a wait: the stack's success rows must reach 1 (the startup deploy settled)
  *before* the push, and 2 afterwards (the pushed change got its own run). Only
  a push-driven deploy records a commit, so a change pushed into the run already
  in flight leaves the lead at `the last deploy` — the flake this replaced.
- **UAJ2 — Parked stack.** A stack with `disabled: true` reports that skipper
  neither watches nor deploys it, and lists no files — rather than showing
  whatever its last deploy happened to record.
- **UAJ3 — Filter parity.** The panel hides and reappears with its row under the
  roster search filter, like every other trailing panel.

Behaviour-only (no snapshot): the panel is structural text, and the lead-line
phrasing across every deploy status (a `failed`/`queued`/`blocked` stack has a
change *pending* and must never claim "unchanged") is exhaustively covered by
the `app-helpers` unit layer (`watchedSummary`).

### 4.39 UI — Maske AL: Commit SHAs link to the forge

A SHA on its own is a dead end — it names a commit the operator then has to go
find. Every SHA the UI prints is therefore a link to that commit on the forge
(`repo_web_url`, or one derived from `repo_url`). See
[Commit links](../../internal/ui/UI_SPEC.md#commit-links). The harness clones from a
local path, which no forge URL can be derived from, so it sets `repo_web_url`
explicitly (`FORGE_URL`); the degradation case opts back out with
`repoWebURL: null`.

The roster cases run at the default desktop viewport on purpose: below the
table breakpoint the row's SHA is dropped (Maske AK, UAK6), so there is no
cell to link there.

- **UAL1 — The roster detail links.** The last-deploy fact's `<a>` points at
  `<forge>/commit/<full sha>` — the **full** 40-char SHA, though it prints the
  7-char form (a short SHA is a display convention some forges will not
  resolve). It opens in a new tab (`target="_blank"`, `rel` carrying `noopener`),
  since the UI is a live SSE stream that navigating away would cost.
- **UAL2 — The row's SHA is text.** It is a `<span>`, and clicking it opens the
  row's detail like any other click on the row.
- **UAL3 — Panels, prose and the diff header too.** An opened deploy-history
  entry's `Commit on the forge` link (History tab), the diff panel's commit header (`commit-sha`) and the
  change-detection lead's (Setup tab) `Unchanged since <sha>` link the same way: one helper
  renders every SHA, so they either all link or none do. The lead is prose, so
  the assertion also pins the sentence around the link.
- **UAL4 — A peer links to its own forge.** A peer stack's detail uses the
  `repo_web_url` from *that peer's* fanned-in snapshot, not the primary's —
  each host tracks its own deploy repo, so the primary's forge never had those
  commits.
- **UAL5 — Degrades to plain text.** With no forge configured (and none
  derivable), the SHA renders as the inert `<span>` it was before links existed
  — never a dead link.

Behaviour-only (no snapshot): the link is an attribute change, and the URL
building itself (trailing slashes, a missing base or SHA, a non-http(s) base
that must never reach an `href`) is covered by the `app-helpers` unit layer
(`commitURL`) and, server-side, by `repourl.WebURL`.

### 4.40 UI — Maske AM: A refused autosync write is announced

A failed toggle is invisible in the interface: the switch simply does not move,
which looks exactly like a click that never landed. That ambiguity cost real
time chasing a UC11 flake, so the write path now reports its failure on the
console — the same treatment a dropped stale snapshot gets (UC13). See
[Autosync](../../internal/ui/UI_SPEC.md#autosync).

- **UAM1 — A refusing server.** The `POST /api/autosync` is fulfilled with 503.
  The console announcement names the scope and the status; the switch keeps
  showing *server* state, because the write did not happen and rendering it as
  though it had would be the worse lie.
- **UAM2 — A request that never arrives.** The same POST is aborted
  (`connectionfailed`), covering the transport failure rather than the refusal.

Both wait on the announcement rather than on the DOM: it is emitted in the same
step the switch would otherwise have been repainted in, so "the switch did not
move" cannot pass early. Counter-probed against the pre-fix build, where both
cases fail.

### 4.41 UI — Maske AN: the web-font swap causes no layout shift

The self-hosted webfonts use `font-display: swap`, so on a slow connection the
page first renders in a local fallback font. Historically that render occupied
*different* space — the container's Ubuntu Mono (0.5em advance) kept the queue
empty-note on one line where JetBrains Mono (0.6em) wraps it to two — so the
swap dropped everything below it ~19px: the UC11 flake for the suite, a
one-time CLS for real users. `app.css` now declares metric-compatible local
fallback faces (`size-adjust` + `ascent/descent/line-gap-override`, computed
from the real font metrics) for the common Ubuntu/DejaVu/Liberation candidates,
so the pre-swap render already occupies the loaded face's exact space. See
[Fonts](../../internal/ui/UI_SPEC.md).

- **UAN1 — Blocked vs loaded geometry.** The autosync drawer is rendered twice:
  once with every `/fonts/**` request aborted (the slow-connection render — the
  spec asserts via `document.fonts.check` that the webfont really is absent,
  the positive signal that the fallback was measured), once normally. The
  empty-note's box and the first stack switch's height must match within 1px;
  the regression it guards was a ~19px hop. Counter-probed against the pre-fix
  CSS, where the note's height differs by a full line.

Deterministic by construction: both measurements happen after
`document.fonts.ready` (the fixture's navigation wrapper) and the drawer's
`data-settled` — settled states, no waiting on a swap to *probably* have
happened.

### 4.42 UI — Maske AO: registry update check

The read-only update check (ADR-0054) annotates the Stacks view's version
chips with what upstream offers. The harness stands up a **local registry
stub** (tags/list + manifest HEAD; the `{{registry}}` token in composes and
health images resolves to its host:port) and the shared docker stub answers
`image inspect` from seeded `rd-*.json` files — so the real pipeline runs:
running images recorded at deploy → checker → `stacks` snapshot → chips. The
harness config disables the check for **every other mask**
(`interval_seconds: 0`), so no test phones a real registry for its fake images
or renders unexpected markers; this mask opts in via `updateCheck`.

- **UAO1 — Newer tag.** The row's Update cell reads `patch 1.22.6`, its `title`
  names the service; the version chip carries no marker.
- **UAO2 — Panel.** The containers panel marks the affected service's chip and
  its head shows `⇡ 1 update · checked … ago`.
- **UAO3 — Rebuilt.** Nothing newer in the tag list, but the upstream digest
  differs from the local RepoDigests: the Update cell reads `rebuilt`.
- **UAO4 — Unmarked control.** A stack whose tag list has nothing newer and
  whose digest matches shows no marker and no head summary. Asserted only after
  UAO1's marker is visible — the check publishes one snapshot for all stacks,
  so the marked stack is the positive signal that the absence is a result, not
  a not-yet-checked false green.
- **UAO5 — Minor and major.** A row's Update cell names the minor update and
  keeps the major in its `title`; the panel shows both. A row whose only update
  is a major names it.
- **UAO6 — Failed check.** A stack whose registry check fails says `check failed,
  no result yet` in the panel head, without sideways scroll at phone and tablet widths.

The Updates view cases count five updates: `gitea`, `proxy` and `db` under
`Small updates`, `db` and `mq` under `Major: read first`.

- **UAO7 — The fifth tab.** With one newer patch tag the tabs read Now, Stacks,
  Activity, Updates, Log, the `tab-updates` pill reads `1`, the tab is named
  `Updates, 1 available`, and the view, without Activity's `Show` select,
  survives a reload.
- **UAO8 — Small update.** An entry opens in place with `How to apply` (service
  and tag), `Before it deploys` and `If the new version fails`; opening another
  closes it and the focus follows.
- **UAO9 — Major update.** The entry under `Major: read first` adds `Good to
  know`.
- **UAO10 — Copy new tag.** The tag reaches the clipboard with the toast
  `Copied: 1.22.6`; a refusing or missing clipboard toasts `Could not copy. The
  tag is 1.22.6.`.
- **UAO11 — Open stack.** It opens that stack's page.
- **UAO12 — Up to date.** After a check ran, `Everything is up to date`, no pill,
  the tab named `Updates`.
- **UAO13 — Failed check.** The image is listed under `Not known` and the warn
  notice says so.
- **UAO14 — No header badge.** The header has no `update-badge`.
- **UAO15 — Narrow widths.** Five tabs and an open entry at 320×700, 360×800,
  390×844 and 1194×834: every tab word fits its tab and nothing reaches past the
  viewport (no allowlist).
- **UAO16 — From the stack page.** `See updates` in the containers panel opens
  the stack's first entry; the panel with the button does not reach past
  360×800, 390×844 or 1194×834.
- **UAO17 — Lost host.** The host is named under the groups, the open entry stays
  open, and a long tag wraps at 320 px.
- **UAO18 — Times advance.** On an open view `checked …` moves on with the clock
  (`page.clock`), with no new snapshot.
- **UAO19 — Loading.** Before the first snapshot the view reads `Loading the
  state of your stacks…`.
- **UAO20 — Load error.** A failing first connection leaves the view empty under
  the load error.
- **UAO21 — Hosts filter.** Deselecting a peer leaves its entry and the tab's
  count.
- **UAO22 — Peer: Open stack.** It opens the peer's stack page.
- **UAO23 — Peer: See updates.** From the peer's stack page it opens that host's
  entry.
- **UAO24 — Focus.** A focused entry keeps the focus when its version changes.

The markers arrive via the post-deploy nudge (the check re-runs when a deploy
changed what runs), an SSE republish after startup — every case awaits the
marker itself, never a wall-clock delay.

### 4.43 UI — Maske AP: an unreachable deploy stream

The loading skeleton deliberately does not settle on a failed connection, so a
transient outage never reads as "no deployments" (Maske AH). Left alone that
turns into promising forever: a page with no route to the server — an installed
PWA opened off the network, which the service worker still paints from its
cached shell — sat on `Connecting to deployment stream…` with the indicator on
`reconnecting` and no way out, reloading included. This mask pins the honest
end of it.

`/api/events` is answered `503` rather than aborted: a non-2xx is **fatal** to
`EventSource` (it closes for good instead of retrying itself), so the page is
driven purely by its own retry — the path under test. Flipping the stub back to
`continue()` stands in for a server that came back.

- **UAP1 — It says so.** After the failures cross the threshold the skeleton
  gives way to the amber load-error line reading `skipper did not answer`, and `conn-indicator` reads `reconnecting`. Asserts the
  skeleton is *gone* — it means "rows are on their way" — that the genuine-empty
  state stayed hidden, and that the line sits outside any `aria-hidden` subtree:
  the skeleton is decoration the connection indicator speaks for, so a focusable
  Retry inside it would be tabbable but invisible to assistive tech.
- **UAP2 — Retry recovers in place.** With the server back, the notice's Retry
  connects, the table appears and the notice retracts. A marker set on `window`
  before the click is asserted afterwards: if Retry ever became a reload it would
  not survive, so the test fails instead of passing on a fresh document.
- **UAP3 — Counter-check.** A reachable server shows no notice. Without it UAP1
  would still pass if the line were rendered unconditionally — a worse bug than
  the one fixed.
- **UAP4 — Lost connection.** With data on screen, `stop()` shows
  `offline-banner` with the text and an `HH:MM` time; `relaunch()` hides it.
- **UAP5 — Retry once offline.** On a held stack with skipper stopped, the
  button only shows the toast, above the banner: no confirm dialog, and the
  recorded request list holds no POST.
- **UAP6 — First load fails.** The notice reads `skipper did not answer` with
  its sub line and **Try again**, and no banner.
- **UAP7 / UAP8 — A status line moves nothing** at 744×1133 and 390×844: the
  tops of the header, the first Stacks row and the pause banner and the page's
  `scrollHeight` are equal before, with the offline banner and with the deploy
  line. The pause is set again after the relaunch, which drops the override.
- **UAP9 — Switches offline.** Resume, the global switch and a stack switch only
  show the toast; no POST is recorded.
- **UAP10 — Both lines.** Offline during a held deploy, on every view at
  320×640, 360×800, 390×844 and 1194×834: banner above the line, nothing past the
  viewport, no sideways scroll, and `main`'s bottom padding holds both lines.
- **UAP11 — Toast over a drawer** at 375×667: with the autosync drawer open, no
  sampled point of the offline toast is covered and the offline line is out of
  sight until the toast goes. The clock is paused, so the toast cannot expire.
- **UAP12 — Toast over More.** The same hit test with the More sheet open.
- **UAP13 — Toast over the phone sheet** in Stacks: the offline answer to
  **Retry once** is not covered.
- **UAP14 — The same in Activity**, over the deploy detail sheet.
- **UAP15 — Retry lost behind the dialog.** Confirmed after the stream dropped:
  the toast, and no POST.
- **UAP16 — Pause all** confirmed offline: the toast, and no POST.
- **UAP17 — Resume all** confirmed offline: the toast, and no POST.
- **UAP19 — Stack resume** confirmed offline: the toast, and no POST.
- **UAP18 — Waiting change offline.** Switching its stack on opens no dialog.
- **UAP20 — Banner filled after it appears.** A `MutationObserver` records the
  text at the moment `hidden` goes: empty on a first and a second loss, filled
  afterwards.
- **UAP21 — Toast over a fullscreen log.** The toast is not covered and the
  offline line is out of sight.

Each case awaits the notice or the table itself, never a wall-clock delay: the
notice is rendered on the failure that crosses the threshold, so the assertion
cannot land early.

**Not covered here:** the wake-up wiring (`visibilitychange` / `online`
reconnecting a page that returns to the foreground). Observing it needs a
connection attempt to be attributed to the event rather than to the retry timer
already armed, which means either racing that timer or subscribing to network
events mid-test — and the fixture warns that such a listener changes the timing
of the very race it observes (T8). It is covered deterministically at the unit
layer instead (`makeReconnector` `resume`, injected timer).

### 4.44 UI — Maske AQ: after-the-fact rollback visibility

The 2026-08-05 incident: a rollback was recorded everywhere — event ring,
audit log, notification — and visible nowhere five minutes later, because the
successful retry became every surface's newest word on the stack. The mask
drives that exact sequence against one instance (`STUB_DOCKER_FAIL_NTH_UP=2`:
startup `up` succeeds, the deploy's `up` fails, the rollback `up` succeeds →
`rolled_back`; a second push then retries successfully) and asserts each
surface keeps the rollback readable
([UI_SPEC](../../internal/ui/UI_SPEC.md#rollback-linkage)):

- **UAQ1 — Retry verdict.** The retry's success detail opens with the
  `after_rollback` verdict line; its Open rollback action (`rollback-link`)
  carries the rollback's event id and flashes the rollback's own row
  (`.jump-target`). The pairing reads in both directions instead of the
  success papering over the rollback.
- **UAQ2 — Answer filter.** The Deploys filter bar's answer chips carry
  counts, one is chosen at a time, `Problems` narrows the log to the rollback
  (`1/3` count), the arrow keys move the choice, and Escape selects `All`
  again, also when the chip click lands from a focused input.
- **UAQ4 — Detail panel.** The Last deploy fact of the stack's detail panel
  (`detail-facts`) shows the outcome strip (oldest → newest: success,
  rolled_back, success) and the last-incident line naming the rollback the
  retry papered over.
- **UAQ5 — Logs.** The severity chips are thresholds and narrated outcome
  lines classify by outcome: the WARN-level `rolled back` outcome line stays
  visible under the `Errors` chip (hiding it there is the incident's exact
  failure mode), while an ordinary INFO line is narrowed away.

Behaviour-only, no snapshot. The pinning exemption (no-op run summaries are
not pinned) is covered at the unit layer on both sides (`internal/logbuf`,
`app-helpers`), where eviction can be driven precisely.
- **UAQ7 — A live deploy keeps the open panel whole.** With the stack's detail
  panel open and the next `up` held, a push turns the roster row `deploying`
  through the per-row live refresh (no `stacks` snapshot rebuilds it while the
  deploy is in flight); the panel stays open with its outcome strip and
  last-incident line. The refresh rewrites only the row's status cell.
- **UAQ8 — Problems.** With one failed and one successful deploy, `Problems`
  counts 1 and leaves only the failed row.
- **UAQ9 — Filter without match.** A chosen chip with a query that matches no
  row shows `Nothing in this filter`; `Show all` selects `All` and clears the
  search.
- **UAQ10 — Empty chips.** Only the chips that count a row show, `All` first.
- **UAQ11 — No sideways scrolling.** At 320, 360, 390 and 1194 px neither the
  chips with rows nor the no-match state scroll the page or reach past the
  viewport; no element is allowed to.
- **UAQ12 — Refocus.** With a chip focused and the page scrolled down, a deploy
  event rewrites the counts; the scroll position and the focus stay.
- **UAQ13 — Drained queued row.** With `Waiting` chosen, reverting the queued
  change drains its row: `Waiting` counts 0, `All` loses the row and the list
  reads `Nothing in this filter`.

### 4.45 UI — Maske AR: the Logs view fits the display

The 2026-08-05 report from a tablet: the log panel hung off the right edge of
the screen. The cause was layout, not content — `main`'s auto side margins
suppress the flex stretch in the Logs view's column, leaving it shrink-to-fit,
i.e. no narrower than its min-content, and one pre-formatted diff line inside
the pane is wider than a tablet. The mask pushes a change whose diff carries a
deliberately long image reference, then asserts the column stays inside the
viewport and the wide line scrolls where it belongs. It also pins the chrome the
same report reshaped ([UI_SPEC](../../internal/ui/UI_SPEC.md#log-view)):

- **UAR1 — Tablet (744x1133).** `main` and the panel both end at or before the
  viewport's right edge, and the diff block scrolls horizontally by itself — a
  positive signal that the wide content is really rendered, not absent.
- **UAR2 — Phone (390x844).** The same guarantee where the chrome row wraps,
  with the header's Find and the panel's own `log-search` tool both shown.
- **UAR3 — One chrome row.** The panel has no `clog-head`; the live pill and the
  wrap/fullscreen tools sit in the filter row, and pausing from
  there still reports paused in the footer. `log-search` is among the tools.
- **UAR4 — Fullscreen covers the header.** With fullscreen on, the element
  painted at the top-centre of the viewport is the panel (not the header), its
  box is the whole viewport, and the panel's own search tool stays in reach; `Esc` gives the header back. Second case:
  fullscreen on, `Esc`, switch to Deploys — the panel is hidden, its
  `clog-fullscreen` class cleared and the deploy table visible. It used to stay
  on top of whichever view followed.
- **UAR5 — The header never scrolls sideways.** `scrollWidth <= clientWidth` on
  a 375 px phone with the view switch still reachable. It
  runs against a deliberately loaded instance (fanned-in peer, unhealthy stack,
  theme picker), because an empty header fits anywhere and would assert nothing.

Behaviour-only, no snapshot.

### 4.46 UI — Maske AS: the rows line up on a phone

The 2026-08-10 report from a phone: the Stacks rows looked untidy. The cause was
the status column — an `auto` track whose contents were left-aligned, so the
widest element of each row set that row's width. The last-incident line
(`↺ rolled back · unhealthy · 8d21h ago`, nowrap) is by far the widest thing the
cell can hold: measured at 448 px it grew the track from 92 px to 231 px, which
left the version cell 0 px and cut the version chip off mid-glyph. The mask
drives a real rollback-then-retry — the sequence that leaves a papered-over
incident behind — at Pixel-9-Pro width and asserts the row's geometry
([UI_SPEC](../../internal/ui/UI_SPEC.md#responsive--700-px)). The incident line
has since moved into the detail panel (§4.56), so the row is two lines — name
and state word, then health, version and the time of the last deploy — and
UAS1/UAS2 assert that shape:

- **UAS1 — One right edge.** The state word (first line) and the last deploy's
  time (second line) end at the same x (±1 px).
- **UAS2 — The version keeps its width.** The version cell sits on the second
  line beside the time (the time's centre falls inside it, the cell ends before
  it), inside the row's box, with a real width — it was 0 when the incident line
  sized the status column. The row's badge and SHA are hidden.
- **UAS3 — A long chip keeps its change whole.** In the Deploys Change column
  (the narrow one) a long service name plus long tags at the same width: the
  label is really clipped (`scrollWidth > clientWidth` — a positive signal, so
  the assertion cannot hold trivially), the chip stays one line, and the change
  tokens end inside it. Split or cut, `1.5 → 1.6` reads as two versions.

- **UAS4 — The Deploys row shares the edge.** The same assertion on a deploy
  row, whose time sits on the first line and status cell (badge plus any note)
  on the second: the two views are one look, so repairing the roster alone would have left
  the sibling view ragged in exactly the way the report was about. It reads the
  edges only once the row has no `new-row` class: the entrance scales the row,
  so two reads during it land on different frames (the 1.7 px flake).
- **UAS5 — A live row's entrance plays once.** After the rollback-then-retry and
  a round trip through the Stacks view, no Deploys row carries `new-row` or a
  running animation. The class used to stay on, so every return to the view slid
  all live rows in again — the cause of UAS4's flake.

UAS1–UAS4 fail against the unfixed layout (three on geometry, UAS3 on the
missing token group); UAS5 against the build that never dropped `new-row`.
Behaviour-only, no snapshot.

### 4.47 UI — Maske AT: a stack removed from the repo (ADR-0036)

Detection answers *what is orphaned now*; this mask covers the other half — the
Deploys view recording *when* a stack left, against the commit that removed it.
The instance boots in discovery mode (`web` + `blog`) with the health poll on,
since the orphan half rides that cadence. The new `removeStack` harness helper
deletes the stack's directory in the origin repo and commits it; the containers
it leaves behind are scripted with `setOrphans`. Behaviour-only (no snapshot).

- **UAT1 — The removal is its own row, and what it left behind is not hidden.**
  Before the push nothing is orphaned, so the group is not shown. After
  deleting `blog` and pushing, a `data-status="removed"` row for `blog` carries
  the `removed` badge, and the still-running project surfaces as `orphaned` in
  the unfolded group — the surviving `web` stays managed and out of it.
- **UAT2 — Announced once, not per sync.** Every later sync re-reads a repo that
  still lacks the stack, so a naive comparison would post a row per reconcile
  tick. A second push that bumps `web` gives the positive signal that the run
  really happened and re-evaluated the set (its new success row — two now, with
  the startup deploy's), while the removed row count stays at 1.

### 4.48 UI — Maske AU: a standing failure does not flood the history (ADR-0056)

The shape this covers was measured on a live host: one stale override made every
five-minute reconcile fail identically for 16½ hours, which filled that stack's
whole 200-record audit window (one real deploy survived) and took 91 of the 100
slots in the global event ring. The instance boots one stack with
`STUB_DOCKER_FAIL_ON: 'up'` and `readiness: 'listening'`, so every deploy
produces the same `failed` outcome. Each webhook carries a new image tag: a
change that failed after it started is held rather than retried (ADR-0062), so
what repeats here is a new change failing the same way. Behaviour-only
(no snapshot).

- **UAU1 — The repeats become a count, not more rows.** The startup failure
  carries no marker (one occurrence). Each further webhook is settled through the
  count before the next is sent — deploys serialize on one mutex, so a burst
  would not produce one run each (Invariant 7) — and the row goes `×2`, `×3`
  while its count stays 1. The count is the positive signal the "no second row"
  assertion rests on: without the collapse it never appears while rows pile up.
  The marker's `title` names the run and its span.
- **UAU2 — It survives a reload.** The collapse lives in the stores, not in the
  rendering, so a reload rebuilds from the persisted history with the same single
  counted row.
- **UAU3 — The stack's durable history reads the same.** The deploy-history panel
  — the store the flood used to empty — holds one record for the run, carrying
  the count as `tried 2×`, rather than one row per attempt.

### 4.49 UI — Maske AV: the Stacks view's updates filter (ADR-0054)

Maske AO covers the per-chip `⇡` marker and the Updates view. This one covers
the `Has update` chip of the Stacks chip row. The instance reuses AO's registry
stub, with one deliberate addition: `monitoring` (over prometheus + grafana)
updates **grafana**, a non-lead service, which once left a counted row without a
visible marker. Every case starts from the chip's final count, the positive
signal that the check has run. Behaviour-only (no snapshot).

- **UAV4 — The count is countable off the list.** Every row the filter leaves
  standing names its update in the Update cell. `gitea` keeps its lead service (`server`,
  the one updating); `monitoring` steps off the lead to `grafana` with a `+1`
  pointer. Run against the pre-fix build this fails on the `monitoring`
  cell, which reads `2 services` — the regression guard for the 3-against-2 the
  feature was reported over.
- **UAV5 — Chip and query narrow independently.** A query narrows within the
  updated set; a query no updated stack matches empties the list with
  `No stack matches.`. `Esc` clears both, then leaves the field.

### 4.50 UI — Maske AW: one open header pop-out at a time

The header carries four pop-out surfaces — the autosync, hosts and run drawers
and the More popover — and they all park under the header at the same anchor, so
two open at once is never a layout the UI means to show. Maske L pins the same
rule one level down, on a deploy row's two panels. Behaviour-only (no snapshot).

Every surface registers with the chrome, which both dismisses it on an outside
click and closes it when another one opens.

- **UAW3 — The two header drawers replace each other, both orders.** Hosts then
  autosync, then hosts again: the one opening second is open, the first is
  closed, and its button reports it. Neither drawer named the other before the
  registry, so this is the pair the refactor must keep working.

### 4.51 UI — Maske AX: which containers a change reached (ADR-0059)

A deploy that moves no image still redeploys the whole stack, and the row could
say only how many files changed. The event now carries `file_changes` — per
changed file its kind and the services it reached — and the Changes column
renders a chip per kind. Behaviour-only (no snapshot; the column's own baseline
belongs to UA1).

Every case pushes for real: the harness commits the change and posts a webhook,
so the attribution comes out of the backend's comparison of the deployed
revision against the pushed one, not a fixture. The fixture stacks are a `web`
with an `app` service and a `web-restic` sidecar, plus a shared `shared.env`
both stacks list under `env_files`.

- **UAX1 — The row names the container the change reached.** The sidecar gains
  two environment variables and nothing else: the row shows one `compose
  web-restic` chip, in the Changes column aligned with its header, and does not
  name `app`. One change gives one chip, so no `change-more` count rides beside
  it.
- **UAX2 — A project-wide input reads stack-wide.** A change to the shared env
  file compose passes for the whole project renders `env stack-wide` with no
  service name and the matching screen-reader phrasing: naming two of the
  services would be a guess.
- **UAX3 — An image bump grows no second chip.** The compose file changed, but
  the version chip already names that service, so the row must look exactly as
  it did before this feature: the `app 1.25 → 1.26` chip is the cell's only one
  and no kind chip sits beside it. The version chip is the positive signal —
  without asserting it, "no kind chip" would also pass on an empty column.
  Verified to fail against the unfixed build (suppression removed).
- **UAX4 — The panel attributes each file.** Opening the row's diff panel, the
  `docker-compose.yml` file header carries the same `web-restic` note plus the
  title spelling out the kind, so a reader in the diff does not have to carry
  the row's chip in their head.

### 4.52 UI — Maske AY: the project_directory checkout is kept current (ADR-0060)

Compose serves a stack's relative bind mounts out of `--project-directory`, not
out of the clone the compose file was read from, so a project-directory checkout
nobody advances mounts stale content behind a green deploy.
`project_directory_sync` makes skipper fast-forward that checkout once per run,
before the stack phase — and refuse when the tree is dirty, which is the state
the operator who edits that tree leaves it in. Behaviour-only (no snapshot).

The fixture (`projectDirSync: true`) gives the instance a second clone of the
origin as `project_directory_base`; `dirtyProjectDir()` edits a tracked file in
it and `projectDirHead()` reads the commit it sits on.

- **UAY1 — A working fast-forward reports nothing.** A pushed compose change
  deploys and leaves no `_project_dir` row: the phase is plumbing, like the
  clone sync at the top of every run. The stack's own second row is the
  positive signal that the run really ran.
- **UAY2 — A dirty checkout is reported without blocking the deploys.** The
  refusal renders as a `failed` `_project_dir` row whose deploy detail names the
  uncommitted changes, the stack still deploys in the same run, and
  `projectDirHead()` proves the checkout did not move.
- **UAY3 — A standing refusal is reported once.** Two more pushes over a
  still-dirty tree add two stack rows and no second phase row (ADR-0055). The
  climbing stack-row count is the positive signal that the extra runs happened.
- **UAY4 — The phase row detail carries no container-logs or jump action.**
  `_project_dir` names a run phase, not a Compose project, so its deploy detail
  has neither `clog-btn` nor `jump-btn` — the same treatment `_nixos` and
  `_config` get (`isPseudoStack`). The stack row's detail, which does carry a
  `jump-btn`, is the positive signal that the omissions are omissions.

### 4.53 UI — Maske AZ: a held change and its retry (ADR-0062)

A change whose new version failed after it started is held: it waits for a new
commit or an operator retry instead of failing again every reconcile tick. The
instance boots `web` with `STUB_DOCKER_FAIL_NTH_UP: '2'`, so the first pushed
change rolls back (up#2 fails, up#3 restores) and the retry's up#4 succeeds.
Behaviour-only (no snapshot).

- **UAZ1 — The chip explains the hold, retry releases it.** After the rollback
  the Stacks row carries `held-chip`. Its `title` names the failure and says a
  new commit releases it. Opening the row puts an enabled `retry-btn` in its
  detail panel's verdict line. A click and the confirm deploy the change once more. The next
  roster snapshot drops both, the badge reads `success`, and the Deploys view
  gains a second success row.
- **UAZ2 — A refused retry shows why and hands the button back.** With the
  POST intercepted as `409`, the click is announced (`retry: refused for web …
  409`). That console line is the positive signal the assertions rest on: the
  button is enabled again and reads `Retry once…`, the line's `retry-msg`
  (`role="status"`) reads the server's reason, and the chip stays. The intent note
  `retry: requesting web` proves the click reached the handler.
- **UAZ3 — A pushed revert releases the hold.** After the rollback, a revert
  commit and webhook converge the stack (up#4); the chip and the retry button
  disappear without a retry click.
- **UAZ4 — A failed converge keeps the hold.** With `STUB_DOCKER_FAIL_NTH_UP:
  '2,4'` the revert's converge fails: the Deploys view shows a `failed` row (the
  positive signal) and the Stacks row keeps `held-chip`.
- **UAZ5 — A failing `post_deploy` hook holds the change.** Every `up` succeeds;
  the stack's `post_deploy` hook (`[ ! -f "$SKIPPER_E2E_HOOK_HOLD" ]`) passes at
  startup and fails once the test creates the hook-hold file. The pushed change
  rolls back and the Stacks row carries `held-chip`, with the retry button in
  its detail panel.
- **UAZ6 — The deploy detail offers the retry too.** In the Deploys view the
  `rolled_back` row's detail verdict ends in "one retry releases it" and carries
  an enabled `retry-btn`. A click and the confirm release the hold: the button disappears and
  the verdict drops the sentence but keeps "The previous version is running".
- **UAZ7 — An old hold stays on the Now page.** With the browser clock moved 25 h
  on, the tab count still reads `1`, `Needs you` lists the held stack, and a tap
  on the entry jumps to the roster row.
- **UAZ8 — The dialog names the commit and the policy.** `retry-btn` opens
  `confirm-dialog`: title, lead with the 7 character commit, and the three points
  (no `pre_deploy` hook, rollback `always`, revert in Git). Focus is on Cancel.
- **UAZ9 — Cancel sends nothing.** Every request to `/api/stacks/` is recorded.
  Cancel and a tap on the backdrop close the dialog, keep the chip and return
  focus to the button; after the confirm the list holds exactly one POST.
- **UAZ10 — Escape stays in the dialog.** Opened with Enter, closed with
  Escape: the detail stays open and focus returns to the button.
- **UAZ11 — The Deploys detail asks too.** Its `retry-btn` opens the same
  dialog, and Cancel leaves the button enabled.
- **UAZ12 — A bottom sheet on a phone.** At 390 px the dialog spans the width at
  the bottom edge, with both buttons side by side and at least 44 px high. At
  360, 390 and 1194 px nothing scrolls sideways or passes the viewport.
- **UAZ13 — The retry follows a rebuilt button.** A health change rebuilds the
  panel behind the dialog: Escape focuses the new button, and after the confirm
  the new button is busy at unchanged width, then shows the refusal.
- **UAZ14 — The host is named.** With a peer configured the lead says
  `on host-a`.
- **UAZ15 — An unchanged snapshot ends the busy retry.** With the retry answered
  `202` and no run behind it, an autosync write that changes nothing republishes
  the snapshots, and the button reads `Retry once…` again.

### 4.54 UI — Maske BA: a change that failed before it started backs off, then is held (ADR-0064)

A change that fails before any container is touched (`pre_deploy`, `pull`,
`build`) is retried after a growing wait and held after its third failure.
The instance boots `web` with `STUB_DOCKER_FAIL_BUILDS: '3'`; the test pushes a
Dockerfile, so the first three builds fail the way BuildKit reports a failed
`RUN` step. Each confirmed retry is one attempt, which keeps the test off the
clock. Behaviour-only (no snapshot).

- **UBA1 — The tag reads `next try`, then `held`.** After the first failure the
  Stacks row's `held-chip` reads `next try HH:MM`; its `title` says the change
  failed before it started (`1 attempt so far`), when the next attempt is due,
  and that it is held if it keeps failing. A retry click (in the row's detail
  panel) is the second failure (`2 attempts so far`); a second click is the
  third, and the tag reads `held` with a `title` counting the 3 failures and the
  usual release text.

### 4.55 UI — Maske BB: the app runs under its strict CSP (ADR-0067)

Every main-port response carries a `Content-Security-Policy` with
`script-src 'self'`, so a stray inline script or handler would silently break
the page. A `securitypolicyviolation` listener is installed before any page
script. Behaviour-only (no snapshot).

- **UBB1 — Headers are set and no view trips the policy.** The shell response
  carries the CSP (`script-src 'self'`, `frame-ancestors 'none'`),
  `X-Frame-Options: DENY`, `nosniff` and `Referrer-Policy: same-origin`; a
  saved light scheme is applied (the external pre-paint script ran). After a
  deploy, its diff panel, the Stacks, Logs and Deploys views, no violation is
  recorded. The test then injects one inline script: exactly one
  `script-src-elem` violation is recorded and the script does not run, which
  proves the recorder works.

### 4.56 UI — Maske BC: the Stacks detail panel

A roster row carries no controls: clicking it opens one `detail-panel` in the
side column — head (name and actions), verdict, facts, and one tab of Containers · History ·
Logs · Setup ([UI_SPEC](../../internal/ui/UI_SPEC.md#stack-detail-panel)). The main
instance boots discovery mode with a hooks-declaring `web` (with an app link),
a plain `api` (both with seeded health) and a parked `wip`; the held, phone and
peer cases take their own. Behaviour-only (no snapshot).

- **UBC1 — The default tab answers the state.** A healthy stack opens on
  Containers (`aria-selected`, `health-panel`), a parked one on Setup
  (`watched-panel`, the verdict `data-state=parked`). Verified to fail with
  `stackDefaultTab` returning History for a healthy stack.
- **UBC2 — A held stack opens on History.** After a rollback holds `web`
  (`STUB_DOCKER_FAIL_NTH_UP: '2'`), its panel opens on History with the
  `audit-panel`, and the verdict (`rolled back`, tone `warn`) carries
  `Retry once…`.
- **UBC3 — One order for the head.** `web`'s actions read Open app · Pause ·
  Close, in DOM order, once the app-link poll has landed (the positive signal
  the comparison waits on); `api`'s read Pause · Close — an action that does not
  apply is absent.
- **UBC5 — Tabs, verdict and facts.** A healthy `api` reads the `ok` verdict
  (`Healthy. It runs what Git asks for.`) and the facts `Git and running ·
  Health · Last deploy` with `1 of 1 healthy`. History and Setup each replace
  the one pane.
- **UBC6 — Close, and one at a time.** Opening a second row replaces the open
  panel (one `detail-panel`); `detail-close` removes it and the row's
  `audit-open`.
- **UBC7 — Phone.** At 448 px Git and running spans the row and Health and
  Last deploy share the next one (bounding boxes), the head actions keep their
  words, and every action and fact stays inside the viewport.
- **UBC8 — A peer's panel is read-only.** A held peer stack's
  `detail-panel.peer-panel` shows the `rolled back` verdict (the positive signal) with
  no `retry-btn` and no `jump-btn`, and keeps its close button.
- **UBC9 — The ARIA tabs pattern.** Each tab names the pane it controls
  (`aria-controls`) and the pane is labelled by the selected tab
  (`aria-labelledby`); only the selected tab has `tabindex=0`. ArrowRight,
  End, ArrowLeft and Home move both selection and focus, wrapping at the ends,
  and the pane follows. Verified to fail without the panel's keydown handler.
- **UBC72 — Enter and Space keep the tab focus.** Pressing either on the
  selected tab, or on another tab (as a screen reader does), redraws the tab
  strip with the focus on that tab; on a phone ArrowRight onto Logs leaves the
  focus in the full-screen log. Verified to fail without the focus restore.
- **UBC73 — An unchanged snapshot rebuilds nothing.** Pausing republishes the
  `stacks` snapshot as it was; the open panel and the row stay the same nodes.
  Verified to fail without the skip.
- **UBC74 — A links redraw is enough.** After new app links redraw the head, the
  next refresh leaves the panel alone.
- **UBC75 — Pause and Resume regroup the row.** With `web`'s panel open, Pause
  moves its row under Waiting and Resume back under Healthy; the panel stays
  the same node. Verified to fail without the regroup.
- **UBC11 — A row by keyboard.** Space on `api`'s `.row-toggle` opens its
  panel and sets `aria-expanded=true`; Escape from a tab closes it, resets
  `aria-expanded` and focuses the toggle; Enter reopens it and the close button
  (pressed by keyboard) hands the focus back to the toggle as well.
- **UBC12 — The hash follows the detail.** Opening `api` writes
  `#stacks/api`, choosing History adds `?tab=history`; the Deploys view clears
  the hash and coming back restores it with the kept panel; closing clears it.
- **UBC13 — A link opens its stack.** Loading `/#stacks/api?tab=history` lands
  on the Stacks view with `api`'s panel on History; editing the hash to
  `#stacks/wip?tab=nope` opens `wip` on its default Setup tab and the hash
  drops the unknown tab. Verified to fail without the bootstrap's
  `followDeepLink` and without the `replaceState` write.
- **UBC14 — A peer link waits for its row.** Loading `/#stacks/host-b/cache`
  opens the peer panel (its `held` verdict the positive signal) once the peer
  poll brings the row; UBC8 checks a click on it writes that hash.
- **UBC15 — Safe areas.** The viewport meta carries `viewport-fit=cover`. At
  448 px, with `--safe-top: 59px` and `--safe-bottom: 34px` set on the document
  element (Chromium reports no insets), neither the view toggle nor the panel
  name lies in the top 59 px, and the page's bottom padding is 34 px. At
  360×800, 390×844 and 1194×834 neither the open detail nor the Stacks, Deploys
  and Logs views scroll sideways, and no header or page element reaches past
  the viewport.
- **UBC16 — Safe areas on every side.** At 844×390 with all four `--safe-*`
  tokens set and autosync paused, the header's ends and the pause
  banner's icon and Resume button lie inside the side insets, the page and the
  Logs view pad by them and by the bottom inset, the autosync drawer sits below
  the top inset and left of the right one, and full-screen logs pad by all
  four. At 1280×900 the side column sticks below the top inset, ends above the
  bottom one and stays left of the right one.
- **UBC17 — Healthy.** An `api` with seeded health says `Healthy. It runs what
  Git asks for.`, without headings or button.
- **UBC18 — Unhealthy.** Three headings and one button; **Open the logs**
  switches to the Logs tab, which holds the `clog-panel`. No sideways scroll at 360×800, 390×844 and 1194×834 (tab
  strips and tab panes scroll on their own).
- **UBC19 — Held.** The one button is `Retry once…` and Git and running says
  `waiting`; the same no-sideways-scroll check.
- **UBC20 — Three facts at 390 px.** Git and running is as wide as the facts
  grid.
- **UBC21 — One box.** Git and running has the same width and height for a
  healthy, a paused and a held stack.
- **UBC22 — Resume.** With health polling off, pausing `web` turns the open
  panel `paused`; **Resume** in the verdict resumes it without a dialog.
- **UBC23 — Resume with a change.** **Resume…** opens the confirm dialog;
  confirming deploys the waiting change.
- **UBC24 — Lost host.** A dropped peer's open panel gains the `stack-lost`
  notice with the time of its last answer.
- **UBC25 — Upcoming.** With `api` open and `web`'s `up` held, a run over both
  turns the panel `waiting` (`Next in the deploy that is running now.`).
- **UBC27 — Focus.** A health change that rewrites the verdict keeps the focus
  on **Open the logs**.
- **UBC28 — Git is ahead.** With a pending change on the roster entry and a
  mocked `pending` answer, **See the difference** opens the view: the sentence
  starts `Git is ahead.`, the two files and the compared commit show, the env
  file shows a key only, nothing passes the viewport at 360×800, 390×844 and
  1194×834, and **Close** closes it.
- **UBC29 — Running is off.** With a deviation, the verdict's button opens the
  view: `Running is off.`, the deployed and the running image, no In Git part.
- **UBC30 — Both.** Both parts show under `Both.`, with the same no-overflow
  check.
- **UBC31 — Escape.** It closes the view and the focus is back on the verdict's
  **See the difference**.
- **UBC32 — One box.** Git and running has the same box for `same`, `waiting`
  and `different`, at 412×915 and 1280×900.
- **UBC33 — A peer.** The view lists the image change and names the peer; the
  recorded requests hold no `/pending`.
- **UBC34 — Load states.** A failing answer shows the load error, **Try again**
  loads the diff, **×** returns the focus to the button, and a 404 reads
  `The change is no longer waiting.`
- **UBC35 — The link.** `#stacks/web?diff=1` opens the view; closing it drops
  `diff=1` from the hash.
- **UBC76 — One step.** Escape, **Close**, **×** and the backdrop close the view
  and drop `diff=1` before their own event has been handled to the end.
- **UBC36 — A late answer.** The view is closed and opened again while the
  first answer is held: it stays on loading when that one arrives.
- **UBC37 — Nothing differs.** `#stacks/web?diff=1` opens the stack, no view,
  and `diff=1` leaves the hash.
- **UBC38 — Changes that stay.** With one difference a deploy puts back and one
  that stays, the verdict says some changes stay until their container is
  recreated, and neither it nor the panel scrolls sideways at 360×800, 390×844
  and 1194×834.

UBC28 also toggles a file by keyboard and measures the full-width sheet at
690 px; UBC34 checks the gone state has no sentence and the backdrop closes.

The cases UBC28–UBC37 lay `pending_change` and `deviation` over the roster entry
in the page (the fixture's `rosterPatch`).

- **UBC55 — A page with Back.** At 1000 px a tapped row opens a page covering
  the viewport and the header, which takes the focus; it has **Back** (at least
  44 px high) and no Close. Back closes it, focuses the row's toggle and leaves
  the URL without a hash.
- **UBC46 — Resume asks.** With a change waiting for `web`, Resume opens the
  `Resume web?` dialog; Cancel leaves it paused with the focus back on the
  button, confirming resumes it.
- **UBC47 — Jump leaves no entry.** At 390 px **Show in Stacks** from a deploy
  page takes that page's history entry with it; one browser Back closes the
  stack page it opens.
- **UBC48 — Modal page.** At 390 px the column is an `aria-modal` dialog and
  Shift+Tab and Tab stay in it; at 1280 px it is neither.
- **UBC49 — The log stays.** An open container log stays through Pause and
  Resume, each rendered by the POST response alone (the write is answered in the
  browser, so no event follows), and through a queue change.
- **UBC50 — Resume keeps its focus.** The head re-renders while the `Resume
  web?` dialog is open; Cancel focuses the new button.
- **UBC51 — Focus across a rebuild.** A `stacks` snapshot rebuilds the list and
  the panel; the focus stays on Pause.
- **UBC52 — Focus across a links redraw.** A late app-address snapshot redraws
  the head; the focus stays on Pause.
- **UBC53 — Focus across a rebuild of the page.** At 390 px a list rebuild
  reopens the page; the focus stays on Pause, not on the page itself.
- **UBC54 — Back under the difference view.** At 390 px, with the view open,
  `goBack()` closes the view with the page, and the focus is on the row.
- **UBC39 — Beside the list.** At 1440 px the panel sits right of the row with
  **Close** and no Back; editing the hash in place still swaps the open stack.
- **UBC40 — Pause in the head.** Pause shows the paused toast with Undo; the
  button reads Resume, keeps its width and the focus; Undo turns it back.
- **UBC41 — Several addresses.** **Open app** opens a list headed `This stack
  answers under more than one address.` with one new-tab link per address.
- **UBC42 — Browser Back.** At 390 px `goBack()` closes the page, the Stacks
  list shows and the URL is the app without a hash; `goForward()` reopens it and
  Escape closes it again.
- **UBC43 — Back after a deep link.** At 390 px `#stacks/web` opens with no
  history state; Back closes the page, shows the list and clears the hash.
- **UBC44 — 320 px.** With the address list open, neither the page nor the
  panel scrolls sideways and no part of the head reaches past the viewport;
  Escape closes it.
- **UBC45 — A peer's notice.** A peer's page reads `Seen through host-a. …`
  with a new-tab `Open host-b` link and has no Pause.
- **UBC56 — Setup in words.** `web` declares a `pre_deploy` hook and
  `depends_on: [db]`, self-heal is on: the rows name the command, `Nothing runs
  after a deploy.`, the rollback and self-heal sentences, `Off: containers are
  replaced in place.`, `db`, and the footer says the settings live in Git.
- **UBC57 — Autosync from Setup.** The switch reads on; a click pauses the stack
  (`aria-checked=false`, `Paused: pushes wait`, the verdict `paused`), a second
  click resumes it.
- **UBC58 — The Logs tab.** It shows `web · all services` with the backlog and
  writes `?tab=logs`; choosing History removes the panel and closes its
  `EventSource` (`readyState` 2, the positive signal), and so does closing the
  detail.
- **UBC59 — A container's Logs button** on the Containers tab switches to the
  Logs tab with that one service selected.
- **UBC60 — Old links.** `#stacks/web?tab=rollout` opens the Setup tab.
- **UBC61 — 320 px.** Selecting Setup moves no tab, no tab label is clipped and
  nothing scrolls sideways or reaches past the viewport.
- **UBC62 — No containers.** The Logs tab of `db` reads `No container to read a
  log from.` and no `clog-panel` exists.
- **UBC63 — Phone.** At 390 px the Logs tab opens its log full screen; closing
  it returns to the Containers tab, which holds the focus.
- **UBC64 — `Esc` on the embedded log.** With the focus on a log tool, `Esc`
  leaves the Logs tab's log open.
- **UBC65 — Before the first health poll** the Logs tab reads `Container state
  not known.`
- **UBC66 — Four tabs.** `web` (with containers) and `db` (without) both read
  Containers · History · Logs · Setup, in that order.
- **UBC67 — The Setup switch keeps its focus.** The panel re-renders while the
  switch's `Resume web?` dialog is open; Cancel focuses the new switch, still off.
- **UBC68 — What differs.** The Containers tab puts one badge per item under the
  service, one line after its last replica, and gives a missing service its own row without a button; no sideways
  scroll at 360x800, 390x844 and 1194x834.
- **UBC69 — Compared.** Setup says the comparison is on.
- **UBC70 — No container.** A stack without any container still gets the row for
  its missing service.
- **UBC71 — Focus stays.** A live refresh of the open page leaves the focus on the
  page, not on its Containers tab.

### 4.64 UI — Maske BK: the Now view

`ubk-now.spec.ts` sets `startView: null`, so every case starts from the app's own default.

- **UBK1 — A fresh browser opens on Now.** Given no stored view and one healthy stack, the Now view is active, titled `Now`, and reads `Your stack is healthy` with its sub line; no group, no deploy table.
- **UBK2 — A stored view wins over the default.** A stored `stacks` opens Stacks; a stored value that is no view id opens Now.
- **UBK3 — A stack deep link opens Stacks.** `#stacks/web` in a fresh browser opens Stacks with that detail.
- **UBK4 — Loading before the first snapshot.** With the stream unanswered the page reads `Loading the state of your stacks…` and has no headline.
- **UBK5 — A failing first connection shows the load error.** With the stream aborted the load error is visible and the Now view is empty.
- **UBK6 — A lost connection dates the page.** After skipper stops the headline stays and the sub line ends `as of <HH:MM>`.
- **UBK7 — No DOM writes while another view is up.** A health change seen in Stacks leaves the hidden headline as it was; switching to Now renders it.
- **UBK8 — An orphan entry leads to the unfolded group.** An orphaned project is under Worth a look; a tap shows Stacks with the folded orphan group unfolded and in view.
- **UBK9 — An unhealthy stack is under Needs you.** Headline `1 stack needs you`, one entry with the word `not healthy` and its sentence.
- **UBK10 — A tap on an entry opens that stack.** Stacks is active, that detail is open and the hash names it.
- **UBK11 — Focus survives a re-render.** A focused entry stays focused when another stack turns unhealthy.
- **UBK12 — The headline follows live.** The stack turns healthy: `All 2 stacks are healthy`, no group.
- **UBK13 — A paused stack with a waiting change is under Waiting.** Headline `Nothing is broken, 1 stack waits`; the entry reads `paused`.
- **UBK14 — A running deploy is in the headline.** While `up` is held: `Nothing is broken, a deploy is running`.
- **UBK15 — A differing healthy stack is Worth a look.** With `deviation` set on the roster entry in the page it is listed there, and the Now tab shows no count.
- **UBK16 — The hosts card names every host.** Three hosts, one never reached (`not reachable`); **Open the full list** switches to Stacks.
- **UBK17 — A tap on a peer's entry opens that host's stack.** The hash names host and stack and the detail is open.
- **UBK18 — The Hosts drawer does not filter the page.** With a peer deselected its entry and all host lines stay.
- **UBK19 — No stack: the empty state.** `skipper runs, but it has no stack yet`, no headline, no hosts card.
- **UBK20 — Nothing scrolls sideways.** At 320x700, 360x800, 390x844 and 1194x834 with a 40 character stack name no element of the header or the page passes the viewport, also once the sub line carries a date.
- **UBK21 — A tap opens a stack the Hosts drawer hides.** The host filter lifts and the detail opens.
- **UBK22 — The light theme toggle stays in reach on a phone.** At 390 px More on Now holds the toggle.
- **UBK23 — The lit header fits.** With every header control lit, from 320 to 1194 px nothing scrolls sideways and no control covers the logo.
- **UBK24 — More is the same on Now.** With `ui_theme_switcher` on, More on Now shows the palette and the same five rows as on every view.
- **UBK25 — An entry is at least 56 px high.** At 1440 px an entry whose text fits one line keeps that height.
- **UBK26 — A time from another day carries its date.** After skipper stops and a day passes the sub line ends `as of 23 Dec <HH:MM>`.
- **UBK27 — The wordmark is not clipped.** With every header control lit it is shown unclipped at 1001, 1079,
  1080, 1101 and 1200 px.
- **UBK28 — A queued stack without a deploy record.** Next in a held deploy, with no `last_status` (dropped from the roster entry in the page) and unhealthy containers, it reads `waiting` and is under Needs you, not under Waiting.
- **UBK29 — Latest push.** Now shows the newest push with its answer and stacks; a tap opens its page on Activity.
- **UBK30 — No push.** With stacks but no push of a reachable host, Now has a headline and no card.

### 4.65 UI — Maske BL: Find

One header control opens a dialog that finds a stack or a commit and leads there.

- **UBL1 — Find is in the header on every view.** On Now, Stacks, Activity and Log
  the button is shown and opens the dialog with its field focused.
- **UBL2 — A stack name.** Typing lists the stack; a tap opens it in Stacks.
- **UBL3 — A commit id.** Typing lists the deploy; a tap shows Activity filtered to it.
- **UBL4 — No match.** The hint names the typed text.
- **UBL5 — Escape and close button.** Either closes the dialog and Find has focus.
- **UBL6 — Keys.** Arrow down and `Enter` open the first result.
- **UBL7 — 320 px.** The dialog fills the screen; at 320, 360x800, 390x844 and
  1194x834 nothing scrolls sideways and no element passes the viewport. The result
  area scrolls vertically only.
- **UBL8 — A peer's stack.** Its result opens the stack of that host, not of this one.
- **UBL9 — All matches.** More than 8 matches offer "All n matches in Stacks"; it
  shows all n, resetting a chosen chip and a host filter that hides them.
- **UBL10 — Host names in the Stacks search.** With a peer, a host name leaves only
  that host's rows.
- **UBL11 — A hidden deploy.** Its result drops the answer chip and the host
  filter that hide it.
- **UBL12 — Backdrop.** A click beside the dialog closes it and Find has focus.
- **UBL13 — `Enter` in the field.** Opens the first result.
- **UBL14 — A new deploy.** The open dialog lists it on its `deploy` event, with no
  snapshot in between.
- **UBL15 — A commit skipper is asked about.** A deployed commit offers the button
  below its loaded match, nothing is requested before the tap, the answer reads
  `Yes. It is live.` with the host line, and Back to results keeps the text.
- **UBL16 — An unknown commit.** Forty zeros, `Enter`: skipper does not know it,
  with what to do.
- **UBL17 — A failing answer.** A 503 offers Try again, which shows the answer.
- **UBL18 — A stack of the answer.** A tap opens that stack and closes the dialog.
- **UBL19 — A dropped request.** Typing again or closing aborts it.
- **UBL20 — Offline.** The offer gives way to `No connection to skipper.`

### 4.66 UI — Maske BM: one chip row and a Filter sheet below 1000 px

The Stacks and Activity lists on a small screen, at 412x915 unless said.

- **UBM1 — The row.** Stacks shows All, Needs you, Waiting and Filter in one row
  40 px high; the selects are not on the page.
- **UBM2 — The sheet.** It holds every chip the 1280x900 bar lists, Group by and
  Sort by, as a sheet at the bottom edge; Done, `Esc` and the backdrop close it.
- **UBM3 — A chip the row hides.** Choosing Has update filters the list behind the
  open sheet; the button reads "Filter: Has update".
- **UBM4 — Extras.** A grouping and a sorting each add to the button's count; the
  chip is not stored.
- **UBM5 — Height.** The button's label changes neither the bar's nor the row's height.
- **UBM6 — Show everything.** Chip, grouping and sorting reset, also in storage;
  the search text stays.
- **UBM7 — Activity.** The row shows All, Problems, Waiting and Filter; the sheet
  holds every answer chip and no select.
- **UBM8 — 1280x900.** No Filter button; every chip and both selects are in the bar.
- **UBM9 — Fit.** At 360x800, 320x640, 390x844, 744x1133 and 1194x834 nothing
  scrolls sideways, no element passes the viewport and no chip is cut, on Stacks,
  Activity and the open sheet.
- **UBM10 — Crossing 1000 px.** The open sheet closes and the selects are back in
  the bar.
- **UBM11 — A count update.** The sheet and the row both follow it.
- **UBM12 — Keys.** With a chosen chip the row hides, All holds the row's tab stop
  and the arrow keys move among the shown chips.
- **UBM13 — Two-digit counts.** At 320 px the Filter button stays inside the row,
  at least 64 px wide.
- **UBM14 — Touch.** On a coarse pointer the row and the Filter button are 44 px high.
- **UBM15 — Keys.** A letter and `Esc` typed in the sheet leave the chosen chip and
  the search text as they are.
- **UBM16 — Tablet.** At 744x1133 the sheet spans the width at the bottom edge.
- **UBM17 — Crossing with focus.** The focus goes from the closing sheet to the
  chosen chip, and from a hidden chip or a moved select to the row's tab stop.

### 4.68 UI — Maske BO: what each update needs

`ubo-update-needs.spec.ts`, behaviour only. The test sets `update_notes` and the
peers state in the page and answers the record route itself; UBO10 runs against
the real server.

- **UBO1 — The word.** Each of the seven states has its word in a slot of one
  width.
- **UBO2 — The part.** It is first in an opened entry; at 390 and 1194 px no state
  change moves "How to apply" or the next entry, the part's height stays, its
  action row is 44 px and nothing scrolls sideways.
- **UBO3 — The dialog.** Heading focused, address set, nothing past the viewport at
  360x800, 390x844 and 1194x834; Escape gives the focus back and clears the
  address.
- **UBO4 — A link.** The address opens the view, also after a reload; the
  backdrop closes it.
- **UBO5 — Arrival.** While the request is held the verdict line and
  `Loading the steps…` show; the answer moves neither and the boxes can be
  ticked.
- **UBO6 — Failure.** The message and **Try again**.
- **UBO7 — Re-fetch.** Only for a new target, state, step count or tick; scroll,
  height and an open fold stay.
- **UBO8 — Copy.** The clipboard holds the text, the button reads `Copied` and
  returns; a refusal says so.
- **UBO9 — No notes.** The rows render and there is no `[data-needs]` element.
- **UBO10 — Real server.** `no notes`, the served record, **Open stack**.
- **UBO11 — Peer.** The sentence, the link to that host, no run or copy button.
- **UBO12 — Read and Stop.** The two routes, a refusal, and the focus stays on the
  button.
- **UBO13 — Two entries.** Of a small and a major entry only the one with the
  record's target has a word and the part.
- **UBO14 — Announced.** A changed sentence of the opened entry reaches the
  announcer.
- **UBO15 — Required stop.** Its path stands under the verdict.
- **UBO16 — A peer's address.** Loaded anew, it shows the peer's sentence and
  **Open `<host>`**, also when this host's line looks the same.
- **UBO17 — Stack page.** The service's line has the word, target and source,
  nothing is past the viewport at 360x800, 390x844 and 1194x834; its button opens
  the steps and Escape gives the focus back on the same address.
- **UBO18 — Stack page, new state.** Word and icon change, the line keeps its
  height and the button its focus.
- **UBO19 — Stack page, which record.** No line without a record or for another
  target; one for the near and the major target.
- **UBO20 — Stack page, peer.** The line comes from the peer's state, starts with
  the name of a service without a container at all three sizes and leads to that
  host.
- **UBO21 — Stack page, differing and gone.** A service with a difference row and
  a line is named once.
- **UBO22 — A tick is kept.** Against the real server: the box keeps the focus
  through the re-render, the step is struck through at the same height, and a
  reload shows the tick and, after unticking, its absence.
- **UBO23 — A failed tick.** At 360x800, 390x844 and 1194x834 the box goes back,
  keeps the focus and the reason stands in a row that moves nothing and is a
  live region inside the dialog; nothing scrolls sideways; the next tick clears it. The request carries the step and
  `done`.
- **UBO24 — Remembered.** The fold's three sentences; a peer's view says where to
  tick, and not without steps.
- **UBO25 — Quick ticks.** One box's requests go one after another; a failure
  followed by another request changes nothing, the last failure restores the
  saved value.
- **UBO26 — Failed after closing.** The reason is a toast.
- **UBO27 — Read while saving.** A record fetched with a tick on its way keeps the
  box as set.
- **UBO28 — One step.** When Escape's `cancel` event has been handled, the view
  is closed and the address is gone.

### 4.69 UI — Maske BP: reading the notes with a model

`ubp-update-reading.spec.ts`, behaviour only. The test sets `update_notes` in the
page and answers the record and read routes itself; UBP5 and UBP6 hold or queue a
real change.

- **UBP1 — Read and Stop.** The pressed button is `aria-disabled` and focused and
  a second press sends nothing; the reading sentence and **Stop**; nothing past
  the viewport at the three sizes.
- **UBP2 — Refused.** A 500 shows the notice; a 409 replaces the button by
  `No model is set up.` until a state names a model.
- **UBP3 — Nothing moves.** At the three sizes, verdict, status row, rule step and
  releases fold keep their top before, during (release 2 of 3) and after a
  reading; the status row, the release lines and the result.
- **UBP4 — Nothing to do.** The sentence that it is no promise, and **Read
  again**.
- **UBP5 — Retry once.** The line, **See the steps** opens the steps view, no
  retry is sent and the focus returns.
- **UBP6 — Resume.** The line, and none for a record of another target.
- **UBP7 — Focus on a link.** A release link keeps the focus across new progress,
  the end of a reading and a re-read, also beside a second link to the same
  address.

### 4.70 UI — Maske BQ: what's new after an update

`ubq-whats-new.spec.ts`, behaviour only. Two builds, 10.9.0 and 10.10.1, carry
`fixtures/whatsnew.md` in place of the shipped text (`go build -overlay`), so an
update and a rollback are a swap of the binary on the same origin, and no case
depends on a release. `html[data-whatsnew-ready]` is the positive signal for
"nothing is shown". The service worker is blocked except in UBQ9.

- **UBQ1 — First use.** No line; the running version is stored.
- **UBQ2 — Update.** The line and its sentence, no window; drawn twice it is still
  not seen; `×` stores the version, moves the focus to More, and a reload shows
  nothing.
- **UBQ3 — Skipped versions.** From 9.10.0: 10.10.0, 10.9.0 and 9.12.0, three points
  at most each, with their place; opening the list stores the version; no axe
  violation; focus on the title and back to More.
- **UBQ4 — Rollback.** Nothing on the older version, also after reading its full
  list, and nothing after the update that follows; the seen version stays.
- **UBQ5 — Nothing visible.** A release without points shows nothing and moves
  the seen version.
- **UBQ6 — The full list.** From **Show everything** and from the More row with the
  version: every version and point; the release notes link; the backdrop closes.
- **UBQ7 — Escape.** Closes More first, does nothing from a text field, then closes
  the line, from inside it and from the page.
- **UBQ8 — No jump, one voice.** With the app scripts held back the line already
  stands where it stays; no animation under reduced motion; the announcer says
  the sentence once.
- **UBQ9 — Update notice first.** It outranks the line; Escape stores nothing
  meanwhile; after **Reload** the line shows.
- **UBQ10 — Failed list.** The notice with **Try again**; the line stays and nothing
  is stored until the list was shown.
- **UBQ11 — Blocked storage.** No line.
- **UBQ12 — Fit.** With the pause banner below it, line and list at 320x640, 360x800,
  390x844 and 1194x834: nothing scrolls sideways or passes the viewport.
- **UBQ13 — Under a phone page.** Escape does not close the line while a stack page
  covers it.
- **UBQ14 — Closing a detail.** At 1280x900 with the line in view, the Escape that
  closes the stack detail leaves the line and stores nothing; the next one closes it.
- **UBQ15 — Closing a push page.** The same with the focus on the page itself.
- **UBQ16 — Closing an embedded log.** The same for the log in a deploy's detail,
  which stays open.
- **UBQ17 — Closing the app addresses.** The same with the focus on the page itself;
  the stack detail stays open.
- **UBQ18 — Dropped app addresses.** An open address list that a re-render removed does
  not hold Escape back from the line.

## 5. Visual snapshot strategy

Snapshots are Playwright `toHaveScreenshot` baselines, deliberately scoped to a
lean set of high-value per-mask anchors, not every case.

They are tracked with **Git LFS** ([ADR-0052](adr/0052-binary-assets-out-of-git-history.md)):
a UI tweak regenerates up to six full PNGs and a PNG never delta-compresses, so
history keeps a pointer and the bytes live in LFS.

`git-lfs` on PATH (`nix develop` provides it) is needed in exactly two situations:
**regenerating** a baseline — `git add` fails without it — and running with
`RUN_SNAPSHOTS=1`, which compares against the real PNGs. A plain local
`make e2e-ui` leaves the compares off (below), so pointer files are harmless
there. To get the real files: `git lfs install && git lfs pull`. CI fetches them
in a small `baselines` job, only when pixel compares run, and hands them to
`e2e-ui` as an artifact (§7).

The landed baselines:

| Baseline | Anchor case | Target | Masked |
| --- | --- | --- | --- |
| `deploys-table.png` | UA1 | `deploys-table` | `time-cell`, `duration-cell`, `deploy-day`, `row-sha` |
| `autosync-drawer.png` | UC6 | `autosync-drawer` | `wait-cell` |
| `theme-dark.png` / `theme-light.png` | UD1 | full page | `time-cell`, `duration-cell` |
| `mobile-layout.png` | UD4 | full page (390px) | `time-cell` (the duration is hidden at this width) |

The **Logs pane (UB2) is deliberately not snapshotted**: real deploy log output
is nondeterministic (line count, tmp paths, commit SHAs), so even with the text
masked the pane's layout diffs run-to-run. UB2's value — the level-badge mapping
— is fully covered by its behaviour assertions.

- **Determinism controls:** CSS animations/transitions are disabled globally
  (`toHaveScreenshot: { animations: 'disabled' }` in `playwright.config.ts`),
  viewports are pinned, and dynamic regions (`time-cell`, `duration-cell`, queue
  `wait-cell`) are covered with Playwright's `mask` option so relative times /
  durations never diff. (The old header `LIVE` pulse was removed, so it no longer
  needs masking.)
- **Opt-in via `RUN_SNAPSHOTS`.** The pixel compare only runs when
  `RUN_SNAPSHOTS` is set — the `e2e-ui` CI job sets it on main, tags and dispatch, and on a PR
  that changes a UI file or carries the `snapshots` label
  ([which files](local-ci.md#which-pull-requests-compare-pixels); the `baselines` job
  is skipped otherwise, so another PR runs the behaviour assertions only); the
  baseline-generation run sets it too. A local host run (`PW_CHROMIUM_EXECUTABLE` pointing at a system
  Chromium) leaves it unset, so the behaviour assertions still run but the
  screenshot is skipped: local runs compare behaviour, CI compares pixels. The
  gate lives in `e2e/ui/fixtures/snapshot.ts` (`visualSnapshot`).
- **Fonts** are **embedded and self-hosted** (`woff2` files under `static/fonts`,
  served same-origin from `/fonts/` and preloaded — ADR-0035), so there is no
  external request and no font load-timing / offline nondeterminism.
  Even so, baselines are generated and compared **in Playwright's pinned Docker
  container** (pinned in `scripts/ci-ui.sh`, matching `@playwright/test` in the
  lockfile) to fix OS-level font rasterisation.
- **Baselines** live under `e2e/ui/__screenshots__/` (via `snapshotPathTemplate`)
  and are reviewed like code; updates are explicit, never automatic.
- **Regenerating baselines** (after an intentional UI change) — run the suite in
  the same pinned container so pixels match CI:

  ```sh
  scripts/ci-ui.sh load /tmp/playwright-image.tar
  CI=1 RUN_SNAPSHOTS=1 scripts/ci-ui.sh run e2e/ui sh -c "npm ci && npx playwright test --update-snapshots"
  ```

  Then review the changed PNGs before committing.

### 4.67 UI — Maske BN: Activity lists pushes

`ubn-pushes.spec.ts` sets `activityMode: 'pushes'`. Behaviour-only (no snapshot). The store, search and chip rules are unit-tested in `app-helpers.test.js`.

- **UBN1 — One push, one entry.** Two stacks changed by one webhook make one new entry naming both and the head, answered `Live`, under the line `One entry per push, newest first.`, with the limit note below.
- **UBN2 — A failed stack.** A failing `up` makes the push `Not live`.
- **UBN3 — A running push.** While `up` is held the entry reads `Deploying`; released it reads `Live`.
- **UBN4 — Problems.** The chip counts the failed push and leaves it alone.
- **UBN5 — Phones.** An entry with five stacks: at 320, 360, 390 and 1194 px nothing scrolls sideways and nothing passes the viewport.
- **UBN6 — Filter without match.** `Nothing in this filter`; **Show all** clears the search and selects `All`.
- **UBN8 — A waiting push.** A paused stack's push reads `Not live yet`; resumed, the same focused entry reads `Live`.
- **UBN9 — The mode is stored.** `Single deploys` survives a reload.
- **UBN10 — Health.** An unhealthy stack turns its push to `Deployed, not healthy` and back.
- **UBN11 — No push.** With no stack the page reads `No push yet` and its sub line; `Single deploys` reads `No deploys yet.`.
- **UBN12 — Search by head.** The head's 7 characters leave that push, counted `1/2`.
- **UBN13 — Nothing to deploy.** A push that changes no stack opens its page, which says `Nothing to deploy.`; its chip resets to `All` in `Single deploys`.
- **UBN15 — Jump from Now.** A failed phase on Now lands on its row in `Single deploys`.
- **UBN16 — Removal.** A removal's entry leads to Stacks with the folded orphan group unfolded and in view.
- **UBN17 — Self-heal.** A heal's entry opens that stack.
- **UBN18 — Two hosts.** A peer's push is listed with its host tag, leaves with the host selection (as this host's does) and opens its page; a failing peer proxy reads `Could not load what changed.` with `Try again`.
- **UBN19 — Focus leaves with its entry.** A focused entry that drops out of the chosen chip hands the focus to the chip.
- **UBN20 — Find.** A deploy picked in Find while Activity is on `Pushes` shows its row in `Single deploys`, the commit in the search.
- **UBN21 — Push page.** A live push opens a page reading `Is it live?` / `Yes. It is live.`, with the head and one block per stack it touched.
- **UBN22 — Failed push page.** It says `No.`, shows the failing stack's output, and that block is open with its diff.
- **UBN23 — What changed.** No diff is asked for until a block is opened; then its diff and `Commits in this push` show, and the focus stays on the line.
- **UBN24 — Deep link.** A reload on `#activity/push/<id>` opens the page again; an unknown id reads that the push is no longer in the list.
- **UBN25 — Back.** At 390 px both the head's Back and browser Back return to the list, the focus on the entry and the hash cleared.
- **UBN26 — Follow.** An open page of a running push reads the new sentence when it ends, in place.
- **UBN27 — Widths.** The open page with a diff never scrolls sideways from 320 to 1280 px; only a diff line scrolls inside its own box.
- **UBN28 — Escape.** Escape closes the page with the focus on its entry, which keeps it, and after a deep link.
- **UBN29 — Second tap.** A tap on the open entry closes its page.
- **UBN30 — Stack name.** The stack name on the page opens that stack in Stacks.
- **UBN31 — Deselected host.** With this host deselected, the Now card and the page it opens still show its push.
- **UBN32 — Filtered-out entry.** Closing the page of an entry the search hides hands the focus to the chosen answer chip.

### 4.57 UI — Maske BD: day separators and the fold of routine deploys

The Deploys list stays flat; a day separator opens each local day and three or
more consecutive routine deploys of one stack fold behind one line
([UI_SPEC](../../internal/ui/UI_SPEC.md#day-separators-and-folding)). Every
webhook carries a new image tag, so each deploy is a `success` with an image
change. The pure rules (threshold, breaks, filter-before-fold, midnight) are
unit-tested in `app-helpers.test.js`. Behaviour-only (no snapshot); the
separator is masked in the full-page baselines, since its word depends on the
clock.

- **UBD1 — Fold and unfold.** Six deploys show the newest row plus the
  `deploy-fold` line (`↻ N more successful deploys of web`, `aria-expanded`
  false) with the older rows hidden; a click shows them, a second click folds
  them again.
- **UBD2 — Day separator.** The rows sit under a `deploy-day` line reading
  Today (Yesterday only if the run crosses midnight).
- **UBD3 — Filter before fold.** A name filter that matches nothing leaves no
  fold line on screen; the empty note is the positive signal that the filter ran.

### 4.58 UI — Maske BE: the rolling sub-label of a zero-downtime rollout (ADR-0040)

While a rollout cuts a service over, the `deploying` row carries a
`rollout-phase` sub-label (`rolling app`), identically in the Deploys view and
the Stacks roster ([UI_SPEC](../../internal/ui/UI_SPEC.md#rolling-service-live)).
The stack is routed by Traefik labels with a `rollout:` override; the stub's
container table (`STUB_DOCKER_ROLLOUT_FILE`) scripts the canary. A canary that
reads `starting` parks the cutover in its health wait until the test rewrites
the table, so the label stays observable with no wall-clock race. Behaviour-only
(no snapshot).

- **UBE1 — The label names the rolled service in both views.** A pushed bump
  with a `starting` canary shows `rolling app` on the deploy row and, after a
  switch to Stacks, on the roster row and on the open stack's Setup row; once the canary reads `healthy` the
  label is gone and the deploy settles as `success`.
- **UBE2 — A failed cutover leaves no label.** A canary that stays `unhealthy`
  (`health_timeout_seconds: 1`) ends as a `rolled_back` row with no
  `rollout-phase` anywhere (the rolled_back row is the positive signal; the Go
  path is P25).

### 4.59 UI — Maske BF: the detail beside the list and the page (ADR-0073)

At a viewport of 1200 px or wider an open detail sits in its view's side
column (`detail-side`), right of a list narrowed to the rows' identity and
status; below that the same column is a full page over the list
([UI_SPEC](../../internal/ui/UI_SPEC.md#detail-placement)). The suite's
default 1280 px viewport is in side mode, so the masks that check a detail's
binding assert it there (`detailHome` in `fixtures/stack-detail.ts`). A resize
fires the breakpoint's `matchMedia` change before the assertion reads the
result. Behaviour-only (no snapshot). UBF9 is retired: UBF4 covers the resize.

- **UBF1 — Deploys, wide.** At 1280 px the deploy detail opens in the side
  column, to the right of its row; the row keeps its status and hides its When
  cell, which returns once the head's Close button closes the detail.
- **UBF2 — Deploys, narrower.** At 1100 px the detail is a page covering the
  viewport with Back and no Close; Back closes it and focuses the row's toggle.
- **UBF3 — Stacks, wide.** The roster detail opens in the Stacks side column;
  the list turns into two lines without a header: time shown, badge hidden.
- **UBF4 — Resize.** An open detail turns from column into page (taking the
  focus) and back as the viewport crosses 1200 px, staying open on its row; at
  360, 390 and 1194 px the deploy page's head does not reach past the viewport.
- **UBF5 — Controls from the side.** Escape inside the side panel closes it and
  focuses the row's toggle; the head's Jump action lands on the Stacks detail,
  again in the side column.
- **UBF6 — A filtered-out detail crosses the breakpoint.** At 1280 px a roster
  filter hides the open row and its panel; narrowed to 1100 px it stays hidden
  and the list usable; clearing the filter shows the page.
- **UBF7 — Stacks, phone page.** At 390 px with 14 stacks the roster is
  scrolled to a low row, which opens its detail as a page covering the
  viewport and the header; wheeling over it leaves the page's `scrollY`
  alone, and Back returns to the same `scrollY` with the row in view.
- **UBF8 — Deploys, phone page.** The deploy detail takes the same page and
  the focus moves onto the panel; Escape closes it and focuses the row's
  toggle.

### 4.60 UI — Maske BG: an open detail follows the live state

An open detail re-renders in place on a live update
([UI_SPEC](../../internal/ui/UI_SPEC.md#expandable-panels)). The health poller
runs every second over the stub's scripted container state
(`setStackHealth`); each test tags the open panel element, so an in-place
re-render is told apart from a closed and reopened panel. Behaviour-only (no
snapshot).

- **UBG1 — Stacks, Containers tab.** A detail open on Containers for a healthy
  one-service stack shows the stack unhealthy with two services once the
  health changes, on the same panel and tab.
- **UBG2 — Deploys, Logs action.** A stack seeded with no containers opens its
  deploy detail without Logs, after a second stack's health marker proves a
  snapshot landed; once the stack reports a container the same panel gains
  Logs.
- **UBG3 — Focus.** A focused Containers tab stays focused across the
  re-render a health change triggers.
- **UBG4 — Container log.** A service's log opened from the Containers tab
  is still open, once, inside the panel after a health change re-renders it.
- **UBG5 — Page focus, Stacks.** At 390x844 the focused stack page keeps the
  focus itself across the re-render a health change triggers; it does not move
  to the selected tab.
- **UBG6 — Page focus, Deploys.** The same for the deploy detail's page.
- **UBG7 — Late diff.** The diff request is held while a log opens in the deploy
  detail. Its answer redraws the detail: the log is still inside, with the focus on
  its wrap button, and Escape closes only the log.
- **UBG8 — Focus in the log.** The wrap button of the log in the Logs tab keeps the
  focus across the re-render a health change triggers.
- **UBG9 — Focus in the log, list rebuild.** The same when a `stacks` snapshot
  rebuilds the rows and the detail.

### 4.61 UI — Maske BH: a reopened stream does not repeat deploy rows

A browser that reopens `/api/events` itself after a proxy `502` sends no
`Last-Event-ID`, so the server replays the whole history. The page keeps the
newest id it saw and sends it as `?lastEventId=` when it opens a stream, and the
server treats the parameter like the header; the row ingest also skips an event
whose id is already on screen, which is what covers the browser's own retry.

A pass-through proxy in the test fronts skipper. It destroys the stream's
sockets and serves every later stream request without the resume header and
query, which is the replay the real outage causes. (UAP2 reconnects from an
empty page and cannot see the repeat.)

- **UBH1 — One row per deploy.** Three stacks give three rows; after the cut and
  the replay the indicator is `connected` again and there are still three rows.
- **UBH2 — The page's own retry resumes.** The proxy answers the next stream
  request `502` (fatal to `EventSource`), so the page reopens the stream itself;
  the request it makes carries `?lastEventId=<n>` and the rows stay at three.

### 4.62 UI — Maske BI: light-theme contrast, the 820 px version chip, the type scale, the button and the notice

`ubi-contrast-tablet.spec.ts`. The light theme took orange and green text from
the same tones it uses as surfaces, and at 820 px a long image tag pushed the
roster's `+n` counter out of its cell.

- **UBI1 — No colour-contrast violation, per theme.** For the dark and the
  light scheme, an axe `color-contrast` run on the Deploys view and on the
  Stacks view (with a disabled stack and an unreachable peer, so the disabled
  chip and host badge are in the page) reports nothing.
- **UBI2 — The long version stays readable at 820 px.** A service with a very
  long tag: the tag is not cut on line two, the chip ends before the `+n`
  counter, the counter sits whole inside the cell, the cell ends before the
  time, and the row matches the `tablet-version-chip.png` baseline.
- **UBI3 — Every visible text is on the type scale.** With a deploy detail open
  and then on the Stacks view, every visible element carrying its own text
  computes a font size from the `--fs-*` scale (10, 11, 12, 13, 15, 18px) and a
  weight of 400, 500 or 600; more than twenty elements are checked per view, so
  an empty page cannot pass.

UBI4–UBI6 run on a held change (startup up succeeds, the next up fails and rolls
back, so the deploy detail offers Retry), with reduced motion so no entry animation scales a measured box.

- **UBI4 — Every visible button is a `.btn`.** On the open deploy detail, with
  the Autosync drawer open and on the Logs view, every visible `<button>` is a
  `.btn` or one of the named other components (header controls, tabs, chips,
  pills, switches, menu and list items); at least 4 / 5 / 3 `.btn` are checked
  per surface, so an empty page cannot pass. The drawer's close is the `×` with
  `aria-label="Close"`.
- **UBI5 — Touch sizes.** Under `pointer: coarse` (`hasTouch`) every visible
  free-standing `.btn` measures at least 44×44px, and every dense
  `.btn[data-size="sm"]` (the Logs tools) has an `::after` hit area of at least
  24×24px.
- **UBI6 — One focus ring.** Keyboard-visible focus on Retry and on More
  draws a solid outline in the resolved `--accent` (Retry used to draw
  its own amber ring).

- **UBI7 — One notice anatomy, three notice regions.** With an unreachable peer
  (the stale-host notice) and a history fetch answered 503 (the load-error
  notice), the stale-host and the load-error notices are each visible,
  and each is `.notice` with a `data-tone` of info/warn/ok/danger, no `role`,
  a `.notice-ico` first, a `.notice-text` second and only `.btn`s after. The
  notices found are named, so an empty page cannot pass. The only `role="status"`
  / `aria-live` elements are the announcer, Find's
  own announcer (in the closed dialog), the notice bar, the (here hidden)
  offline line and pause banner, the (hidden) toast, and the steps view’s status
  row and (empty) failed-tick row; only the what's new line may be `aria-live="off"`; the bar is empty (`data-notice-active="none"`).
- **UBI8 — A due theme notice.** With the theme switcher on and a saved palette
  override, the bar shows the theme notice, which has the same anatomy, and
  `body[data-notice-active]` reads `theme`. After its dismiss it reads `none`
  with nothing visible. The clock is paused, so the notice's auto-hide never
  runs.

UBI9–UBI10 run on the multi-host seed.

- **UBI9 — One eyebrow.** With the Hosts drawer and a stack's detail panel
  open, every visible `.eyebrow` (drawer title, facts keys, at least three)
  computes 10px, weight 500, letter-spacing 0.6px and `uppercase`.
- **UBI10 — One host chip, one icon grammar.** The Hosts drawer's
  `.host-chip[data-size="tag"]` and the row's `.host-chip[data-size="inline"]`
  of the same colour slot compute the same text and background colour (one
  mix for both sizes). Every visible `svg.badge-ico` is on `0 0 24 24` with
  `stroke-width="2"` and `aria-hidden="true"`; the list is non-empty.

UBI11 runs on UBI2's seed.

- **UBI11 — Group headings are whole pixels tall.** At 390, 820 and 1194 px, by
  state and by host, every Stacks group heading is 27 px tall. With a note that
  wraps its height is still a whole number, from 18 px note lines, so the rows
  below stay on the pixel grid.

### 4.63 UI — Maske BJ: grouping in the Stacks view

Own host `host-a` with a healthy `api` and an unhealthy `web`, a peer `host-b`
with a deployed stack and a peer `host-c` with a parked one. UBJ7, UBJ20 and
UBJ25 run without peers, whose poll regroups on its own.

A folded group's rows are not in the page.

- **UBJ1 — By state.** The default is `State`; the headings read `Needs you 1`,
  `Healthy 2`, `Parked or not deployed yet 1`.
- **UBJ2 — By host.** One heading per host, `1 needs you` on `host-a` and no
  note on the two peers without known health; no Host column.
- **UBJ3 — Filtered.** The `Needs you` chip leaves only that heading; `All`
  brings the others back.
- **UBJ4 — Nothing.** No headings, one list in the sort, `web` first.
- **UBJ5 — Remembered.** The choice survives a reload.
- **UBJ6 — Fit.** At 320, 360, 390, 744 and 1194 px, by state and by host,
  nothing reaches past the viewport; on a phone the two selects share a line at
  equal width.
- **UBJ7 — A health poll moves nothing.** The row's word changes, its group does
  not; the next sort choice regroups.
- **UBJ8 — Held under an open panel.** A peers refresh with a failed peer stack
  and its panel open leaves every row in its group.
- **UBJ9 — Unselected host.** Its rows and heading go, and return.
- **UBJ10 — Held under an own panel.** With an own stack's panel open and that
  stack turned unhealthy, a peers refresh leaves every row in its group.
- **UBJ11 — Fold remembered.** A folded `Healthy` keeps focus on its heading,
  stays folded after a reload and opens again.
- **UBJ12 — Parked starts folded.** Opened by the reader, it stays open after a
  reload.
- **UBJ13 — Deep link.** It unfolds the target's group; without the link the
  group is folded again after the next load.
- **UBJ14 — Narrowed.** A chip or a search shows every group unfolded and the
  headings do nothing; cleared, the folds are back.
- **UBJ15 — Folded counts.** A folded group's heading and the chips still count
  its rows.
- **UBJ16 — Last known.** The chip is absent at 0; a lost peer's row shows it
  and the chip leaves only that row.
- **UBJ17 — Fold over the detail.** Folding the open detail's group closes it.
- **UBJ18 — Jump.** `Show in Stacks` unfolds the target's group.
- **UBJ19 — Heading focus.** A focused heading keeps it across a peers and a
  `stacks` snapshot.
- **UBJ20 — Row moved into a fold.** A snapshot moves the focused row into a
  folded group; its heading gets the focus.
- **UBJ21 — Row folded by Escape.** Clearing a chip folds the focused row away;
  its heading gets the focus.
- **UBJ22 — Update chip.** The `Has update` chip counts a folded row.
- **UBJ23 — Jump past the host filter.** A Now entry's jump to a deselected host
  lifts the filter and still unfolds the target's group.
- **UBJ24 — Hook log.** Folding a group closes the hook log opened from its row.
- **UBJ25 — Group gone.** A snapshot empties the focused heading's group; the
  chosen chip gets the focus, and the page keeps its scroll position (390x240).

### 5.1 Docs screenshots — rendered, never committed

The two images the docs landing page embeds
(`docs/user/assets/screenshots/{deploys,stacks}.png`) are **not** in git. A screenshot
of the UI is derived from the UI, and a PNG never delta-compresses — committing
one on every UI change would grow the repo without bound. They are rendered from
a seeded instance instead, by `screenshots/docs-shots.spec.ts` under its own
config (`screenshots/shots.config.ts`, kept out of the suite's `testDir`):

```sh
make docs-screenshots     # builds the binary, renders into docs/user/assets/screenshots/
```

`.github/workflows/docs.yml` runs the same renderer in Playwright's pinned
container, hands the PNGs to the `build` job as an artifact, and only then runs
`mkdocs build --strict` — so a missing or broken render fails the docs gate. The
workflow's path filter therefore covers `internal/ui/**` and `e2e/ui/**` too: a UI
change must refresh the published images.

It is a **renderer, not a test** — it asserts only enough to know the page is
ready to photograph. What it stages, and why:

- Six stacks named after real self-hosted apps, whose logos it fetches from the
  icon set skipper auto-matches against (a fetch failure is not fatal — the rows
  fall back to monogram chips rather than breaking the docs build).
- `initialCompose` gives each stack a realistic multi-service compose from the
  start, so the first deploy is already the real thing rather than a
  placeholder-to-real migration.
- `commitAuthor` makes the pushes Renovate-authored, since the diff panel names
  the author and a bot-driven bump is the loop skipper exists for.
- Three staged pushes: a version bump whose row's diff is the focal point, a
  second push **held** at `compose up` so the top row stays `deploying`, then the
  remaining stacks bumped so every roster row carries a commit — with each bumped
  stack's `setStackHealth` updated to match, so the Stacks view's versions agree
  with its commits.

Because the images are gitignored, a local `mkdocs build --strict` fails on the
missing files until `make docs-screenshots` has run once.

## 6. Traceability

Rebuilt from the suite, not from UI_SPEC: every case ID that appears in a test
title under `e2e/ui/tests/` or in a Go test's doc comment under `e2e/` has one
row, naming the file that runs it. §4 holds the Given/When/Then for each.

### 6.1 Pipeline (Go)

| Case | Test | File |
| --- | --- | --- |
| **P1** | `TestE2E_WebhookTriggersDeploy` | `pipeline_test.go` |
| **P2** | `TestE2E_UnchangedStackSkipped` | `pipeline_test.go` |
| **P3** | `TestE2E_StartupSyncDeploys` | `pipeline_test.go` |
| **P4** | `TestE2E_InvalidSignatureRejected` | `pipeline_test.go` |
| **P5** | `TestE2E_WrongBranchIgnored` | `pipeline_test.go` |
| **P6** | `TestE2E_HealthzReflectsSync` | `pipeline_test.go` |
| **P7** | `TestE2E_MetricsExposeCounters` | `pipeline_test.go` |
| **P8** | `TestE2E_RollbackOnFailedUp` | `pipeline_test.go` |
| **P9** | `TestE2E_PausedStackQueued` | `pipeline_test.go` |
| **P10** | `TestP10_HealthWatchAlertsOnUnhealthyAndRecovery` | `healthwatch_test.go` |
| **P11** | `TestP11_HealthWatchCooldownSuppressesRepeatFlap` | `healthwatch_test.go` |
| **P12** | `TestE2E_DependencyOrdering` | `pipeline_test.go` |
| **P13** | `TestE2E_HeldChangeWaitsForRetry` | `pipeline_test.go` |
| **P14** | `TestE2E_FailedBuildNamesItsCause` | `pipeline_test.go` |
| **P15** | `TestE2E_FailedBuildBacksOffThenHolds` | `pipeline_test.go` |
| **P19** | `TestE2E_RollbackDisabledLeavesFailureHeld` | `pipeline_test.go` |
| **P20** | `TestE2E_BootstrapRunSkipsPull` | `pipeline_test.go` |
| **P21** | `TestE2E_RevertReleasesHeldChange` | `pipeline_test.go` |
| **P22** | `TestE2E_RevertKeepsHoldWhenConvergeFails` | `pipeline_test.go` |
| **P23** | `TestE2E_FailedPostDeployHookHoldsChange` | `pipeline_test.go` |
| **P24** | `TestE2E_RolloutCutoverDrainsOldAfterCanary` | `pipeline_test.go` |
| **P25** | `TestE2E_RolloutUnhealthyCanaryKeepsOldContainer` | `pipeline_test.go` |
| **P26** | `TestE2E_StillStartingHoldsWithoutRollback` | `pipeline_test.go` |
| **P27** | `TestE2E_NotifiesSuccessToGenericTarget` | `notifications_test.go` |
| **P28** | `TestE2E_NotifiesFailureToGenericTarget` | `notifications_test.go` |
| **P29** | `TestE2E_NotifiesRollbackToGenericTarget` | `notifications_test.go` |
| **P30** | `TestE2E_UpdateCheckNotifiesNewerTag` | `updatecheck_test.go` |
| **P31** | `TestE2E_UpdateCheckDoesNotNotifyByDefault` | `updatecheck_test.go` |
| **P32** | `TestE2E_AllowedHostsGuardUIButNotWebhookOrHealthz` | `config_test.go` |
| **P33** | `TestE2E_UnknownConfigKeyFailsStartup` | `config_test.go` |
| **P34** | `TestE2E_NotifiesRunSuccessesAsOneDigest` | `notifications_test.go` |
| **P35** | `TestE2E_RollbackPatchOnlyGatesByUpdateLevel` | `pipeline_test.go` |
| **P36** | `TestE2E_RolloutStillStartingCanaryIsKeptAndHeld` | `pipeline_test.go` |
| **P37** | `TestE2E_MCPExplainsAHeldChange` | `mcp_test.go` |
| **P38** | `TestE2E_RefusedStateFileDeploysNothing` | `pipeline_test.go` |
| **P39** | `TestE2E_MovedRepoDirDoesNotRedeploy` | `pipeline_test.go` |
| **P40** | `TestE2E_ShutdownDrainsReconcileDeploy` | `pipeline_test.go` |
| **P43** | `TestE2E_ShutdownDrainsSelfHeal` | `pipeline_test.go` |
| **P44** | `TestE2E_ServerFailureExits` | `pipeline_test.go` |
| **P45** | `TestE2E_ShutdownKillsLogStreamGroup` | `pipeline_test.go` |
| **P46** | `TestE2E_UpdateCheckNotifiesUpdateAndMajorSeparately` | `updatecheck_test.go` |
| **P47** | `TestE2E_NotifiesSyncOutageAndRecovery` | `notifications_test.go` |
| **P48** | `TestE2E_CommitStatusReportsAPushedCommitApplied` | `commits_test.go` |
| **P49** | `TestP49_HealthPollReportsAContainerAddedOnTheHost` | `deviation_test.go` |
| **P50** | `TestE2E_UpdateCheckIgnoresTag` | `updatecheck_test.go` |
| **P51** | `TestE2E_NotificationsLinkToTheStack` | `notificationlinks_test.go` |
| **P52** | `TestE2E_RolloutUnhealthyCanaryRestoresTheOtherServices` | `pipeline_test.go` |
| **P53** | `TestE2E_RollbackPassesTheOverrideFile` | `pipeline_test.go` |
| **P54** | `TestE2E_UpdateCheckServesUpdateNotes` | `updatecheck_test.go` |
| **P55** | `TestE2E_DeploysOverrideDeletionAndRemoteBuild` | `pipeline_test.go` |

### 6.2 UI (Playwright)

The title is the case's test or `describe` title; the spec files sit in
`e2e/ui/tests/`.

| Case | Title | Spec |
| --- | --- | --- |
| **UA1** | deploy row transitions deploying → success in place | `ua-deploys.spec.ts` |
| **UA2** | status badges | `ua-deploys.spec.ts` |
| **UA3** | skipped deploys never render a row | `ua-deploys.spec.ts` |
| **UA4** | time mode | `ua-deploys.spec.ts` |
| **UA5** | stack icon + monogram fallback | `ua-deploys.spec.ts` |
| **UA7** | row detail | `ua-deploys.spec.ts` |
| **UA8** | diff panel | `ua-deploys.spec.ts` |
| **UA9** | error detail | `ua-deploys.spec.ts` |
| **UA10** | empty state | `ua-deploys.spec.ts` |
| **UA11** | the queued row is replaced when autosync resumes | `ua-deploys.spec.ts` |
| **UA12** | queued row diff | `ua-deploys.spec.ts` |
| **UA13** | deploy detail tabs by keyboard | `ua-deploys.spec.ts` |
| **UA14** | deploy row detail by keyboard | `ua-deploys.spec.ts` |
| **UB1** | view toggle | `ub-logs.spec.ts` |
| **UB2** | log lines + level badges | `ub-logs.spec.ts` |
| **UB5** | log-line prefixes | `ub-logs.spec.ts` |
| **UB6** | diff pill in logs | `ub-logs.spec.ts` |
| **UB7** | log stream reconnects after a fatal error and resumes live lines | `ub-logs.spec.ts` |
| **UB8** | Logs view panel controls (no popover) | `ub-logs.spec.ts` |
| **UB9** | Logs view live/pause pill | `ub-logs.spec.ts` |
| **UB10** | Logs view live/pause pill — keyboard | `ub-logs.spec.ts` |
| **UB11** | identical log lines fold into one with a count | `ub-logs.spec.ts` |
| **UB12** | filtering while paused keeps the pane frozen | `ub-logs.spec.ts` |
| **UB13** | stack prefix keeps focus across a filter change | `ub-logs.spec.ts` |
| **UB14** | a folded line fits phone and tablet | `ub-logs.spec.ts` |
| **UB15** | live repeats fold across hidden lines and count as new | `ub-logs.spec.ts` |
| **UB16** | diff panel survives a re-render, also via Retry | `ub-logs.spec.ts` |
| **UB17** | loading older lines keeps the rendered ones | `ub-logs.spec.ts` |
| **UB18** | a fresh browser opens the log view on Problems | `ub-logs.spec.ts` |
| **UB19** | empty log result, Show everything, remembered after a reload | `ub-logs.spec.ts` |
| **UB20** | a stored log filter wins | `ub-logs.spec.ts` |
| **UB21** | the view filter does not hide the hook log | `ub-logs.spec.ts` |
| **UB22** | an old warning stays behind a burst of routine lines | `ub-logs.spec.ts` |
| **UB23** | the empty log result fits phone and tablet | `ub-logs.spec.ts` |
| **UB24** | an empty log buffer keeps the loading state | `ub-logs.spec.ts` |
| **UB25** | there is no follow switch | `ub-logs.spec.ts` |
| **UB26** | a live log at the end follows new lines | `ub-logs.spec.ts` |
| **UB27** | scrolled up, new lines do not move the view and the pill counts them | `ub-logs.spec.ts` |
| **UB28** | the pill jumps to the end and following resumes | `ub-logs.spec.ts` |
| **UB29** | the end survives search, filters and leaving full screen | `ub-logs.spec.ts` |
| **UB30** | a resized window keeps a reader where they were | `ub-logs.spec.ts` |
| **UB31** | turning wrap on keeps a reader at the end there | `ub-logs.spec.ts` |
| **UC1** | header state | `uc-autosync.spec.ts` |
| **UC2** | pending pill | `uc-autosync.spec.ts` |
| **UC3** | drawer open/close | `uc-autosync.spec.ts` |
| **UC4** | global switch | `uc-autosync.spec.ts` |
| **UC5** | per-stack switch | `uc-autosync.spec.ts` |
| **UC6** | queued list | `uc-autosync.spec.ts` |
| **UC8** | enable drains, disable does not | `uc-autosync.spec.ts` |
| **UC9** | queued row + cause | `uc-autosync.spec.ts` |
| **UC10** | re-enable does not pin | `uc-autosync.spec.ts` |
| **UC11** | UI pause does not survive a global cycle | `uc-autosync.spec.ts` |
| **UC13** | a late snapshot never overwrites a newer one | `uc-autosync.spec.ts` |
| **UC14** | the drawer waits for server state | `uc-autosync.spec.ts` |
| **UC15** | a re-render keeps the switch nodes | `uc-autosync.spec.ts` |
| **UC17** | the restart note and the paused in config vs paused here chips | `uc-autosync.spec.ts` |
| **UC16** | the drawer opens at its top | `uc-autosync.spec.ts` |
| **UC18** | pausing asks first: cancel writes nothing, confirm writes once | `uc-autosync.spec.ts` |
| **UC19** | the pause banner is on every view and survives a reload | `uc-autosync.spec.ts` |
| **UC20** | resume without a waiting change is immediate | `uc-autosync.spec.ts` |
| **UC21** | resume with a waiting change asks and names the stack | `uc-autosync.spec.ts` |
| **UC22** | the banner does not widen the page on narrow screens | `uc-autosync.spec.ts` |
| **UC23** | a stack paused by itself is not named when all resume | `uc-autosync.spec.ts` |
| **UC24** | a collapsed stack pause is named by resume all | `uc-autosync.spec.ts` |
| **UC25** | with a peer the banner and dialog name this host | `uc-autosync.spec.ts` |
| **UC26** | the pause banner shows beside a bar notice | `uc-autosync.spec.ts` |
| **UC27** | pausing a stack shows Undo, Undo resumes it | `uc-autosync.spec.ts` |
| **UC28** | resuming a stack with a waiting change asks | `uc-autosync.spec.ts` |
| **UC29** | resuming without a waiting change is immediate | `uc-autosync.spec.ts` |
| **UC30** | a refused write says so | `uc-autosync.spec.ts` |
| **UC31** | the toast fits narrow screens | `uc-autosync.spec.ts` |
| **UC32** | a toast goes after 8 s, a replacement starts them again | `uc-autosync.spec.ts` |
| **UC33** | Undo deploys a change that arrived meanwhile without asking | `uc-autosync.spec.ts` |
| **UC34** | the autosync list has no filter and lists every stack | `uc-autosync.spec.ts` |
| **UC35** | resume asks while only the roster names the waiting change | `uc-autosync.spec.ts` |
| **UC36** | a resume pressed before the queue loaded waits for it | `uc-autosync.spec.ts` |
| **UC37** | the autosync drawer says it has settled under reduced motion | `uc-autosync.spec.ts` |
| **UC38** | a redraw during a held press neither loses, doubles nor redirects it | `uc-autosync.spec.ts` |
| **UD1** | theme toggle switches dark<->light, persists, and applies before paint | `ud-chrome.spec.ts` |
| **UD2** | connection indicator tracks connected→reconnecting→connected | `ud-chrome.spec.ts` |
| **UD3** | the deploy line names the active stack while held, idle otherwise | `ud-chrome.spec.ts` |
| **UD4** | responsive ≤700px | `ud-chrome.spec.ts` |
| **UD5** | header shows the deployed build identity | `ud-chrome.spec.ts` |
| **UD6** | theme picker switches live, persists a local override, and surfaces a mismatch notice | `ud-chrome.spec.ts` |
| **UD6b** | theme mismatch notice auto-hides a few seconds after it appears | `ud-chrome.spec.ts` |
| **UD7** | with the switcher off, the picker is hidden and a saved override is ignored | `ud-chrome.spec.ts` |
| **UD8** | settings live in More, opened from its own button, not the tab | `ud-chrome.spec.ts` |
| **UD9** | the theme toggle glyph shows a moon in dark and a sun in light | `ud-chrome.spec.ts` |
| **UD10** | indicator recovers after a fatal (non-200) stream error the browser will not retry | `ud-chrome.spec.ts` |
| **UD11** | tap-tip opt-in on non-header controls | `ud-chrome.spec.ts` |
| **UD12** | a state change published while the stream connects still reaches the UI | `ud-chrome.spec.ts` |
| **UD13** | light/dark follows the OS until a choice is saved | `ud-chrome.spec.ts` |
| **UD14** | on mobile More carries the light/dark row | `ud-chrome.spec.ts` |
| **UD15** | header controls are named "Autosync" and "Light" | `ud-chrome.spec.ts` |
| **UD16** | nothing scrolls sideways at 320 px | `ud-chrome.spec.ts` |
| **UD17** | the detail can be closed at 320 px | `ud-chrome.spec.ts` |
| **UD18** | five named tabs in the header at 1440 px | `ud-chrome.spec.ts` |
| **UD19** | the tabs move to the bottom when the window narrows and back | `ud-chrome.spec.ts` |
| **UD20** | a bottom bar at 390 px | `ud-chrome.spec.ts` |
| **UD21** | the bar covers no last row, log line or toast | `ud-chrome.spec.ts` |
| **UD22** | the Now tab counts stacks that need you | `ud-chrome.spec.ts` |
| **UD23** | at 320 px the five items fit | `ud-chrome.spec.ts` |
| **UD24** | loading and a lost connection leave the tabs alone | `ud-chrome.spec.ts` |
| **UD25** | the header's right side holds Hosts, Find and More | `ud-chrome.spec.ts` |
| **UD26** | More lists autosync, appearance, exact times, what's new and the manual | `ud-chrome.spec.ts` |
| **UD27** | Autosync in More opens the drawer and shows the waiting count | `ud-chrome.spec.ts` |
| **UD28** | the appearance row switches the scheme and its text | `ud-chrome.spec.ts` |
| **UD29** | Exact times switches every time on the page | `ud-chrome.spec.ts` |
| **UD30** | More is a bottom sheet at 390 px and fits at 320 px | `ud-chrome.spec.ts` |
| **UD31** | More and the other pop-outs replace each other | `ud-chrome.spec.ts` |
| **UD32** | before the first snapshot the rows carry no state they do not know | `ud-chrome.spec.ts` |
| **UD33** | at 1194x834 More stays on screen | `ud-chrome.spec.ts` |
| **UD34** | without a peer the header's right side holds Find and More | `ud-chrome.spec.ts` |
| **UD35** | during a run no header control leaves the screen | `ud-chrome.spec.ts` |
| **UD36** | a fresh browser sees no tour | `ud-chrome.spec.ts` |
| **UE1** | the update banner reloads onto the new version | `ue-pwa.spec.ts` |
| **UE2** | dismissing the banner keeps the current version | `ue-pwa.spec.ts` |
| **UE3** | the update notice outranks a due theme notice | `ue-pwa.spec.ts` |
| **UF2** | See the run opens the panel with the ordered run | `uf-upcoming.spec.ts` |
| **UF4** | a running deploy shows the line with the stack and what is next, and See the run opens the panel | `uf-upcoming.spec.ts` |
| **UF5** | no deploy, no line | `uf-upcoming.spec.ts` |
| **UF6** | a long text does not change the line's height | `uf-upcoming.spec.ts` |
| **UF7** | the line stays up while only upcoming stacks are left | `uf-upcoming.spec.ts` |
| **UG1** | typing lands in the filter, narrows the rows, and Esc leaves the field | `ug-search.spec.ts` |
| **UG2** | a non-matching query shows the empty note | `ug-search.spec.ts` |
| **UG4** | a deploy row shows its commit id without being opened | `ug-search.spec.ts` |
| **UG5** | typing the first 7 characters of a commit leaves exactly that deploy | `ug-search.spec.ts` |
| **UG6** | an unknown commit id shows the no-match state | `ug-search.spec.ts` |
| **UG7** | the search placeholder is not clipped on a narrow phone | `ug-search.spec.ts` |
| **UG8** | a commit id finds the deploy of a peer | `ug-search.spec.ts` |
| **UG9** | beside a chip-only count the narrow placeholder is not drawn | `ug-search.spec.ts` |
| **UH1** | health pill per stack | `uh-health.spec.ts` |
| **UH2** | per-service panel | `uh-health.spec.ts` |
| **UH3** | deploy rows carry no health pill | `uh-health.spec.ts` |
| **UH4** | status history (health watch) | `uh-health.spec.ts` |
| **UH5** | on-demand container reads stopped, not unhealthy | `uh-health.spec.ts` |
| **UH7** | routine start folds away, raw list behind the toggle | `uh-health.spec.ts` |
| **UH8** | unhealthy stack's success reads deployed, not healthy | `uh-health.spec.ts` |
| **UH9** | older deploy of the same stack stays plain | `uh-health.spec.ts` |
| **UH10** | marking goes when the stack is healthy again | `uh-health.spec.ts` |
| **UH11** | peer rows marked from the peer health | `uh-health.spec.ts` |
| **UH12** | a newer deploy takes the marking over | `uh-health.spec.ts` |
| **UI1** | commit facts | `ui-diff-commit.spec.ts` |
| **UI2** | row binding | `ui-diff-commit.spec.ts` |
| **UI3** | multi-commit range | `ui-diff-commit.spec.ts` |
| **UI4** | focus while the diff loads | `ui-diff-commit.spec.ts` |
| **UJ1** | the detail opens on click for its row | `uj-rollback-error.spec.ts` |
| **UJ2** | the rollback verdict comes before the diff, in one panel | `uj-rollback-error.spec.ts` |
| **UK1** | self-heal restores a degraded stack | `uk-selfheal.spec.ts` |
| **UK2** | self-heal gives up after repeated failures | `uk-selfheal.spec.ts` |
| **UK3** | a twice-healed stack says so in the Stacks view | `uk-selfheal.spec.ts` |
| **UL2** | a panel on another row closes the open one | `ul-panel-exclusive.spec.ts` |
| **UM1** | per-stack deploy history | `um-audit.spec.ts` |
| **UM5** | routine outcomes fold, verbatim list behind the toggle | `um-audit.spec.ts` |
| **UM6** | a short history keeps every row and offers no toggle | `um-audit.spec.ts` |
| **UM7** | a repeated failure is one counted record, split by cause | `um-audit.spec.ts` |
| **UM8** | an entry opens and shows what changed | `um-audit.spec.ts` |
| **UM9** | a failed deploy shows its output | `um-audit.spec.ts` |
| **UM10** | only one entry is open at a time | `um-audit.spec.ts` |
| **UM11** | folded successes unfold | `um-audit.spec.ts` |
| **UM12** | the stack head has no jump to the deploy list | `um-audit.spec.ts` |
| **UM13** | an opened entry stays open across a refresh | `um-audit.spec.ts` |
| **UM14** | the diff says when it failed to load or is gone | `um-audit.spec.ts` |
| **UM15** | an opened entry fits narrow screens | `um-audit.spec.ts` |
| **UM16** | a peer entry opens with the diff of its host | `um-audit.spec.ts` |
| **UM17** | a diff of two files expands per file | `um-audit.spec.ts` |
| **UM18** | a kept event without a diff says so | `um-audit.spec.ts` |
| **UM19** | a peer event without a diff says so | `um-audit.spec.ts` |
| **UM20** | a healed entry says why skipper stepped in | `um-audit.spec.ts` |
| **UN1** | a healed row opens the drift detail | `un-heal-detail.spec.ts` |
| **UO1** | parked stacks are rows of the folded group | `uo-discovery.spec.ts` |
| **UO2** | leftover repo config | `uo-discovery.spec.ts` |
| **UP1** | blocked row renders the dependency reason as text | `up-blocked.spec.ts` |
| **UP2** | the cause line sits under the stack name | `up-blocked.spec.ts` |
| **UQ1** | lists orphaned + unmanaged projects, expandable to containers and data-safety facts | `uq-orphans.spec.ts` |
| **UQ2** | the stack search scans orphans — matches auto-expand, non-matches hide, counts follow | `uq-orphans.spec.ts` |
| **UQ3** | a manually expanded orphan stays open across an orphan-data refresh | `uq-orphans.spec.ts` |
| **UQ4** | orphans live in the Stacks view only, the path relative to the repo | `uq-orphans.spec.ts` |
| **UQ5** | an orphaned project shows the command that removes it, an unmanaged one none | `uq-orphans.spec.ts` |
| **UQ6** | the empty note follows orphan hits that go and come | `uq-orphans.spec.ts` |
| **UQ7** | orphans are the last group with the heading and note | `uq-orphans.spec.ts` |
| **UQ8** | the group folds and stays folded after a reload | `uq-orphans.spec.ts` |
| **UQ9** | an orphaned project explains the removal and names the host | `uq-orphans.spec.ts` |
| **UQ10** | an unmanaged project shows no command | `uq-orphans.spec.ts` |
| **UQ11** | a new orphaned project unfolds the folded group | `uq-orphans.spec.ts` |
| **UQ12** | the group follows this host's selection | `uq-orphans.spec.ts` |
| **UQ13** | a not yet detected list leaves a folded group folded | `uq-orphans.spec.ts` |
| **UR1** | lists the full set as an aligned table and replaces the deploy table | `ur-roster.spec.ts` |
| **UR2** | clicking a row shows the stack containers and deploy history | `ur-roster.spec.ts` |
| **UR3** | typing filters the roster and shows the empty note on no match | `ur-roster.spec.ts` |
| **UR5** | the time-mode toggle switches roster times to absolute | `ur-roster.spec.ts` |
| **UR6** | an open panel survives a roster republish and carries the new data | `ur-roster.spec.ts` |
| **UR7** | arrow keys, Home and End move focus between rows on both views | `ur-roster.spec.ts` |
| **UR8** | chips show counts and hide empty ones | `ur-roster.spec.ts` |
| **UR9** | Needs you leaves the unhealthy stack | `ur-roster.spec.ts` |
| **UR10** | a chip without match offers Show all stacks | `ur-roster.spec.ts` |
| **UR11** | arrow keys, Home and End move the chip choice | `ur-roster.spec.ts` |
| **UR12** | an open row leaves the chip filter only when its detail closes | `ur-roster.spec.ts` |
| **UR13** | the chips fit every viewport without sideways scrolling | `ur-roster.spec.ts` |
| **UR14** | the search field is visible without any action | `ur-roster.spec.ts` |
| **UR15** | the search finds a stack by its image tag | `ur-roster.spec.ts` |
| **UR16** | Sort by Name orders the rows and survives a reload | `ur-roster.spec.ts` |
| **UR17** | at 320 px the bar does not widen the page | `ur-roster.spec.ts` |
| **UR18** | sorting stays inside each host block | `ur-roster.spec.ts` |
| **UR19** | an empty roster shows the empty state and no search bar | `ur-roster.spec.ts` |
| **UR20** | the search field, clear button and selects are 44px high | `ur-roster.spec.ts` |
| **UR21** | the search finds a peer stack by its image tag | `ur-roster.spec.ts` |
| **UR22** | an unknown stored sort value falls back to Trouble first | `ur-roster.spec.ts` |
| **UR23** | typing changes neither the field width nor the select position | `ur-roster.spec.ts` |
| **UR24** | a running deploy moves its stack to Waiting and back | `ur-roster.spec.ts` |
| **UR25** | keyboard focus stays on its row when the roster is rebuilt | `ur-roster.spec.ts` |
| **UR26** | a healthy row shows one word and a count | `ur-roster.spec.ts` |
| **UR27** | an unhealthy row shows a sentence | `ur-roster.spec.ts` |
| **UR28** | the word follows the health live | `ur-roster.spec.ts` |
| **UR29** | a tap on the commit id opens the detail and leaves the page | `ur-roster.spec.ts` |
| **UR30** | pausing a stack turns its word to paused | `ur-roster.spec.ts` |
| **UR31** | a peer that is not reachable reads last known | `ur-roster.spec.ts` |
| **UR32** | a row that differs from Git carries a mark and keeps its height | `ur-roster.spec.ts` |
| **UR33** | a long sentence wraps and nothing scrolls sideways | `ur-roster.spec.ts` |
| **UR34** | a row is at least 56px high on a touch screen | `ur-roster.spec.ts` |
| **UR35** | the state words follow a running deploy | `ur-roster.spec.ts` |
| **UR36** | seven named columns at 1440 px | `ur-roster.spec.ts` |
| **UR37** | the Host column goes when one host is selected | `ur-roster.spec.ts` |
| **UR38** | a healthy row is one line of 40 px, without a Host column | `ur-roster.spec.ts` |
| **UR39** | two lines and no header at 390 px | `ur-roster.spec.ts` |
| **UR40** | nothing scrolls sideways at 320 px with long names | `ur-roster.spec.ts` |
| **UR41** | an update shows its size in a word | `ur-roster.spec.ts` |
| **UR42** | the list beside an open detail has two lines and no header | `ur-roster.spec.ts` |
| **UR43** | badge, absolute time and commit are uncut at 1000 px | `ur-roster.spec.ts` |
| **UR44** | the running hook phase stays in its cell at 1000 px | `ur-roster.spec.ts` |
| **UR45** | a health poll leaves an unchanged health pill in place | `ur-roster.spec.ts` |
| **UR46** | a health poll leaves the scroll position with a state chip focused | `ur-roster.spec.ts` |
| **UR47** | the chip Changed on host shows the stacks that differ and its count | `ur-roster.spec.ts` |
| **UR48** | the chip is hidden when no stack differs | `ur-roster.spec.ts` |
| **UR49** | a health poll leaves an unchanged version chip in place | `ur-roster.spec.ts` |
| **US1** | Deploys -> Stacks jump lands on and flashes the roster row | `us-jump.spec.ts` |
| **US2** | Now -> Activity lands on the newest row and clears a leftover filter | `us-jump.spec.ts` |
| **US3** | the jump leaves the panel it sits in open | `us-jump.spec.ts` |
| **US5** | a leftover filter does not hide the landing row | `us-jump.spec.ts` |
| **UT1** | per-stack log panel | `ut-container-logs.spec.ts` |
| **UT2** | per-container log panel | `ut-container-logs.spec.ts` |
| **UT3** | single log open | `ut-container-logs.spec.ts` |
| **UT4** | in-log type-to-search | `ut-container-logs.spec.ts` |
| **UT7** | per-service filter | `ut-container-logs.spec.ts` |
| **UT8** | a refused stream | `ut-container-logs.spec.ts` |
| **UT9** | a log opens wrapped | `ut-container-logs.spec.ts` |
| **UT10** | on a phone the log opens full screen | `ut-container-logs.spec.ts` |
| **UT11** | 44 px controls on touch | `ut-container-logs.spec.ts` |
| **UT12** | the open log does not widen the page | `ut-container-logs.spec.ts` |
| **UT13** | the hook log on a phone | `ut-container-logs.spec.ts` |
| **UT14** | the inline log on a touch tablet | `ut-container-logs.spec.ts` |
| **UU1** | hook commands on the Setup tab | `uu-hooks.spec.ts` |
| **UU2** | hook output attributed in the log | `uu-hooks.spec.ts` |
| **UU3** | running-hook phase + inline log | `uu-hooks.spec.ts` |
| **UU4** | running phase in the Stacks roster | `uu-hooks.spec.ts` |
| **UU5** | rolled services on the Setup tab | `uu-hooks.spec.ts` |
| **UU6** | the hook log opened from Setup: Logs tab, closing, rebuild | `uu-hooks.spec.ts` |
| **UV1** | merged deploy feed shows peer rows with host dots | `uv-multi-host.spec.ts` |
| **UV2** | clicking a host dot filters to that host and toggles back | `uv-multi-host.spec.ts` |
| **UV3** | the Hosts drawer multi-select filters the feed | `uv-multi-host.spec.ts` |
| **UV4** | an unreachable peer shows the offline banner and a down dot | `uv-multi-host.spec.ts` |
| **UV5** | the merged roster shows peer stacks, read-only | `uv-multi-host.spec.ts` |
| **UV6** | clicking a peer row opens a read-only detail with the peer diff inline | `uv-multi-host.spec.ts` |
| **UV7** | the host filter persists across a reload | `uv-multi-host.spec.ts` |
| **UV8** | a Hosts drawer choice updates the Stacks chips and count line | `uv-multi-host.spec.ts` |
| **UV9** | a lost host leaves the state chips and the Updates count | `uv-multi-host.spec.ts` |
| **UV10** | keyboard focus stays on a peer row when the peers snapshot rebuilds it | `uv-multi-host.spec.ts` |
| **UV11** | an own Stacks row keeps one host tag and no host button across peers snapshots | `uv-multi-host.spec.ts` |
| **UV12** | a host row click spanning a deploy event still toggles the host | `uv-multi-host.spec.ts` |
| **UV13** | the Hosts drawer says it has settled under reduced motion | `uv-multi-host.spec.ts` |
| **UW1** | the _nixos detail has no jump or container-logs action | `uw-nixos.spec.ts` |
| **UW2** | clicking the _nixos row opens a panel, never nothing | `uw-nixos.spec.ts` |
| **UX2** | peer roster rows show an inline health pill; the panel carries the app-link | `ux-peer-health.spec.ts` |
| **UX3** | a peer deploy detail shows its containers in Stacks | `ux-peer-health.spec.ts` |
| **UX4** | peer containers show the healthwatch timeline | `ux-peer-health.spec.ts` |
| **UX5** | the Now page lists a peer stack with its host | `ux-peer-health.spec.ts` |
| **UX6** | an unhealthy peer stack leads its host group | `ux-peer-health.spec.ts` |
| **UX7** | an open peer panel keeps the peer rows where they are | `ux-peer-health.spec.ts` |
| **UX8** | a Now entry lands on the row of its host, lifting a filter that hides it | `ux-peer-health.spec.ts` |
| **UX9** | a peer detail jumps to Stacks without touching the host filter | `ux-peer-health.spec.ts` |
| **UX10** | a peers refresh keeps the flash on the rebuilt peer row | `ux-peer-health.spec.ts` |
| **UX11** | a peers poll between mouse down and up does not lose the click | `ux-peer-health.spec.ts` |
| **UX12** | peer ages advance without a peer change, in place | `ux-peer-health.spec.ts` |
| **UX13** | an expanded peer history keeps its label and list across the tick | `ux-peer-health.spec.ts` |
| **UX14** | a lost peer's group heading keeps ageing | `ux-peer-health.spec.ts` |
| **UY1** | a peer container log button streams the peer log through the proxy | `uy-peer-logs.spec.ts` |
| **UY2** | leaving the Logs tab closes the peer log | `uy-peer-logs.spec.ts` |
| **UY3** | the peer log panel survives the peers poll rebuilding its row | `uy-peer-logs.spec.ts` |
| **UZ2** | a Now entry jumps to the stack | `uz-unhealthy-visibility.spec.ts` |
| **UZ3** | cross-view presence and recovery | `uz-unhealthy-visibility.spec.ts` |
| **UZ4** | Stacks roster floats unhealthy first | `uz-unhealthy-visibility.spec.ts` |
| **UZ5** | the first health snapshot sorts the roster once | `uz-unhealthy-visibility.spec.ts` |
| **UZ6** | an open panel keeps the rows where they are | `uz-unhealthy-visibility.spec.ts` |
| **UZ7** | a stale replayed health snapshot does not use up the sort | `uz-unhealthy-visibility.spec.ts` |
| **UZ11** | an unhealthy stack is announced by the Now tab and the Now page only | `uz-unhealthy-visibility.spec.ts` |
| **UZ12** | an unhealthy stack of a peer is announced the same way | `uz-unhealthy-visibility.spec.ts` |
| **UZ13** | the Deploys view has no band above the list | `uz-unhealthy-visibility.spec.ts` |
| **UZ14** | a failed NixOS rebuild needs you until a rebuild succeeds | `uz-unhealthy-visibility.spec.ts` |
| **UZ15** | a stack left out by its configuration needs you until it loads | `uz-unhealthy-visibility.spec.ts` |
| **UZ16** | a peer's failed system phase is listed under its host | `uz-unhealthy-visibility.spec.ts` |
| **UAA1** | keyboard focus paints a visible ring on the focused control | `uaa-a11y.spec.ts` |
| **UAA2** | opening a drawer moves focus in and Escape returns it to the opener | `uaa-a11y.spec.ts` |
| **UAA3** | terminal deploy outcomes are announced live, not from history | `uaa-a11y.spec.ts` |
| **UAA4** | host rows are keyboard-operable checkboxes with aria-checked | `uaa-a11y.spec.ts` |
| **UAA5** | the host chip filters from the keyboard | `uaa-a11y.spec.ts` |
| **UAA6** | a drawer closes from its close button and returns focus | `uaa-a11y.spec.ts` |
| **UAA7** | touch targets | `uaa-a11y.spec.ts` |
| **UAA8** | detail head actions carry an aria-label | `uaa-a11y.spec.ts` |
| **UAC1** | the active view shows the bar; tabs carry no popover cue | `uac-view-caret.spec.ts` |
| **UAC2** | Logs and Stacks both show the bar and More | `uac-view-caret.spec.ts` |
| **UAC3** | More's aria-expanded follows the popover | `uac-view-caret.spec.ts` |
| **UAC4** | switching views leaves no button stuck aria-expanded | `uac-view-caret.spec.ts` |
| **UAC5** | the hidden view title follows the active view | `uac-view-caret.spec.ts` |
| **UAE7** | phone — an over-long name ellipsises instead of taking a line | `uae-roster-identity.spec.ts` |
| **UAF1** | success badge carries an icon | `uaf-status-icons.spec.ts` |
| **UAF2** | healed badge carries an icon | `uaf-status-icons.spec.ts` |
| **UAF3** | heal_exhausted is a two-line chip with a warning icon | `uaf-status-icons.spec.ts` |
| **UAF4** | heal_exhausted is opaque, a dim badge translucent | `uaf-status-icons.spec.ts` |
| **UAH1** | loading skeleton yields to the empty state | `uah-feedback-states.spec.ts` |
| **UAH2** | loading skeleton yields to the deploy table | `uah-feedback-states.spec.ts` |
| **UAH3** | audit history load-error + retry | `uah-feedback-states.spec.ts` |
| **UAH4** | diff load-error + retry | `uah-feedback-states.spec.ts` |
| **UAH5** | peer-diff load-error + retry | `uah-feedback-states.spec.ts` |
| **UAH6** | non-404 audit failure is a load-error | `uah-feedback-states.spec.ts` |
| **UAH7** | blocked localStorage still renders the app | `uah-feedback-states.spec.ts` |
| **UAH8** | `no_icon` stack draws the monogram with no icon request | `uah-feedback-states.spec.ts` |
| **UAI1** | tag bump | `uai-changed-services.spec.ts` |
| **UAI2** | service always labelled | `uai-changed-services.spec.ts` |
| **UAI3** | one chip plus a count | `uai-changed-services.spec.ts` |
| **UAI4** | digest-only rebuild | `uai-changed-services.spec.ts` |
| **UAI5** | responsive | `uai-changed-services.spec.ts` |
| **UAI7** | tablet | `uai-changed-services.spec.ts` |
| **UAI8** | the Changes column shows without any setting | `uai-changed-services.spec.ts` |
| **UAJ1** | a deployed stack shows what is watched and since which commit | `uaj-change-detection.spec.ts` |
| **UAJ1b** | after a deployed change the lead names the commit | `uaj-change-detection.spec.ts` |
| **UAJ2** | a parked stack reports that nothing is watched | `uaj-change-detection.spec.ts` |
| **UAJ3** | the panel hides with its row under an active filter | `uaj-change-detection.spec.ts` |
| **UAK1** | a roster row shows its lead service version and a count for the rest | `uak-service-versions.spec.ts` |
| **UAK2** | a stack with no lead service shows only its service count | `uak-service-versions.spec.ts` |
| **UAK3** | the containers panel shows every service version | `uak-service-versions.spec.ts` |
| **UAK4** | a snapshot carrying no images shows no version at all | `uak-service-versions.spec.ts` |
| **UAK5** | a new image on the next poll updates the cell without dropping a panel | `uak-service-versions.spec.ts` |
| **UAK6** | the version takes line two under the name | `uak-service-versions.spec.ts` |
| **UAL1** | the roster detail links to the commit on the forge | `ual-commit-links.spec.ts` |
| **UAL2** | the commit in a roster row is text and opens the detail | `ual-commit-links.spec.ts` |
| **UAL3** | deploy-history and deploy-detail SHAs link to the same forge | `ual-commit-links.spec.ts` |
| **UAL4** | a peer stack links its commit to the peer own forge | `ual-commit-links.spec.ts` |
| **UAL5** | without a forge the SHA stays plain text | `ual-commit-links.spec.ts` |
| **UAM1** | a refusing server is announced, switch keeps server state | `uam-autosync-write-failure.spec.ts` |
| **UAM2** | a request that never arrives is announced | `uam-autosync-write-failure.spec.ts` |
| **UAN1** | font-swap layout stability | `uan-font-fallback.spec.ts` |
| **UAO1** | a roster row names a newer tag in its Update cell | `uao-update-check.spec.ts` |
| **UAO2** | the containers panel carries per-service markers and the head summary | `uao-update-check.spec.ts` |
| **UAO3** | a republished tag reads as rebuilt | `uao-update-check.spec.ts` |
| **UAO4** | an up-to-date stack shows no marker and no head summary | `uao-update-check.spec.ts` |
| **UAO5** | a minor update leads and the major version is a second, dimmed fact | `uao-update-check.spec.ts` |
| **UAO6** | a failed check is named in the panel head | `uao-update-check.spec.ts` |
| **UAO7** | Updates is the fifth tab and counts the updates | `uao-update-check.spec.ts` |
| **UAO8** | a patch update is under Small updates and says how to apply it | `uao-update-check.spec.ts` |
| **UAO9** | a major update is under Major: read first with Good to know | `uao-update-check.spec.ts` |
| **UAO10** | Copy new tag copies and says so | `uao-update-check.spec.ts` |
| **UAO11** | Open stack opens that stack's page | `uao-update-check.spec.ts` |
| **UAO12** | everything up to date shows the empty state | `uao-update-check.spec.ts` |
| **UAO13** | a failed check is under Not known and raises the notice | `uao-update-check.spec.ts` |
| **UAO14** | the header has no update badge | `uao-update-check.spec.ts` |
| **UAO15** | five tabs fit at 320 px | `uao-update-check.spec.ts` |
| **UAO16** | See updates on the stack page opens the first entry of that stack | `uao-update-check.spec.ts` |
| **UAO17** | an unreachable host is named and the open entry stays open | `uao-update-check.spec.ts` |
| **UAO18** | the time of the last check advances on an open view | `uao-update-check.spec.ts` |
| **UAO19** | before the first snapshot the view is loading | `uao-update-check.spec.ts` |
| **UAO20** | the load error replaces the loading state | `uao-update-check.spec.ts` |
| **UAO21** | deselecting a host leaves its updates and the count | `uao-update-check.spec.ts` |
| **UAO22** | Open stack opens a peer stack's page | `uao-update-check.spec.ts` |
| **UAO23** | See updates on a peer stack opens its entry | `uao-update-check.spec.ts` |
| **UAO24** | a focused entry keeps the focus when its version changes | `uao-update-check.spec.ts` |
| **UAP1** | stops promising a connection and offers a retry | `uap-stream-offline.spec.ts` |
| **UAP2** | the retry reconnects in place, with no reload | `uap-stream-offline.spec.ts` |
| **UAP3** | a reachable server never shows the notice | `uap-stream-offline.spec.ts` |
| **UAP4** | a lost connection shows the banner with the time and hides it on reconnect | `uap-stream-offline.spec.ts` |
| **UAP5** | Retry once does nothing while offline and says so | `uap-stream-offline.spec.ts` |
| **UAP6** | a failed first load says skipper did not answer | `uap-stream-offline.spec.ts` |
| **UAP7** | a status line moves nothing at 744 px | `uap-stream-offline.spec.ts` |
| **UAP8** | a status line moves nothing at 390 px | `uap-stream-offline.spec.ts` |
| **UAP9** | the autosync switches and Resume do nothing while offline and say so | `uap-stream-offline.spec.ts` |
| **UAP10** | offline and deploying show both lines, inside the page | `uap-stream-offline.spec.ts` |
| **UAP11** | the offline toast lies over the open autosync drawer | `uap-stream-offline.spec.ts` |
| **UAP12** | a toast lies over the More sheet | `uap-stream-offline.spec.ts` |
| **UAP13** | the offline toast lies over the phone detail sheet in stacks | `uap-stream-offline.spec.ts` |
| **UAP14** | the offline toast lies over the phone detail sheet in deploys | `uap-stream-offline.spec.ts` |
| **UAP15** | a retry confirmed after the connection dropped sends nothing | `uap-stream-offline.spec.ts` |
| **UAP16** | Pause all confirmed after the connection dropped sends nothing | `uap-stream-offline.spec.ts` |
| **UAP17** | Resume all confirmed after the connection dropped sends nothing | `uap-stream-offline.spec.ts` |
| **UAP18** | resuming a stack with a waiting change asks nothing while offline | `uap-stream-offline.spec.ts` |
| **UAP19** | a stack resume confirmed after the connection dropped sends nothing | `uap-stream-offline.spec.ts` |
| **UAP20** | the banner appears empty and is filled afterwards, on every loss | `uap-stream-offline.spec.ts` |
| **UAP21** | a toast over a fullscreen log leaves the lines underneath | `uap-stream-offline.spec.ts` |
| **UAQ1** | the retry's detail pairs the success with its rollback | `uaq-rollback-visibility.spec.ts` |
| **UAQ2** | answer chips narrow the deploy log and Esc selects All again | `uaq-rollback-visibility.spec.ts` |
| **UAQ4** | outcome strip and last-incident line in the detail panel | `uaq-rollback-visibility.spec.ts` |
| **UAQ5** | the `Errors` chip keeps the rollback outcome line | `uaq-rollback-visibility.spec.ts` |
| **UAQ7** | a deploying stack keeps its open panel and outcome strip | `uaq-rollback-visibility.spec.ts` |
| **UAQ8** | Problems leaves the failed deploy and counts it | `uaq-rollback-visibility.spec.ts` |
| **UAQ9** | a filter without match offers Show all | `uaq-rollback-visibility.spec.ts` |
| **UAQ10** | a chip with count 0 is hidden | `uaq-rollback-visibility.spec.ts` |
| **UAQ11** | at phone and tablet widths the answer chips keep the page from scrolling sideways | `uaq-rollback-visibility.spec.ts` |
| **UAQ12** | a deploy event leaves the scroll position with a chip focused | `uaq-rollback-visibility.spec.ts` |
| **UAQ13** | a drained queued row leaves the Waiting chip and its note | `uaq-rollback-visibility.spec.ts` |
| **UAR1** | tablet | `uar-logs-fit.spec.ts` |
| **UAR2** | phone | `uar-logs-fit.spec.ts` |
| **UAR3** | one chrome row | `uar-logs-fit.spec.ts` |
| **UAR4** | fullscreen covers the header | `uar-logs-fit.spec.ts` |
| **UAR5** | the header never scrolls sideways | `uar-logs-fit.spec.ts` |
| **UAS1** | state word and last deploy share the row right edge | `uas-roster-phone-align.spec.ts` |
| **UAS2** | the version cell keeps its width beside the last deploy | `uas-roster-phone-align.spec.ts` |
| **UAS3** | the label gives way and the change tokens stay on one line | `uas-roster-phone-align.spec.ts` |
| **UAS4** | the deploy row status cell shares the same right edge | `uas-roster-phone-align.spec.ts` |
| **UAS5** | returning to the Deploys view does not replay a row's entrance | `uas-roster-phone-align.spec.ts` |
| **UAT1** | a removed stack lands in the deploy history and shows in the Stacks orphans group | `uat-removed-stack.spec.ts` |
| **UAT2** | the removal is recorded once, not on every later sync | `uat-removed-stack.spec.ts` |
| **UAU1** | a repeated failure collapses into one row that counts it | `uau-repeated-failure.spec.ts` |
| **UAU2** | the collapsed count survives a reload | `uau-repeated-failure.spec.ts` |
| **UAU3** | the deploy-history panel marks the repeat too | `uau-repeated-failure.spec.ts` |
| **UAV4** | every row the filter leaves standing carries a visible update marker | `uav-updates-filter.spec.ts` |
| **UAV5** | the chip combines with the name query, and Esc clears both | `uav-updates-filter.spec.ts` |
| **UAW3** | the hosts and autosync drawers never sit open together | `uaw-surface-exclusive.spec.ts` |
| **UAX1** | a change with no new image | `uax-change-attribution.spec.ts` |
| **UAX2** | a project-wide input | `uax-change-attribution.spec.ts` |
| **UAX3** | an image bump grows no second chip | `uax-change-attribution.spec.ts` |
| **UAX4** | the panel attributes each file | `uax-change-attribution.spec.ts` |
| **UAY1** | a working fast-forward reports nothing | `uay-project-dir-sync.spec.ts` |
| **UAY2** | a dirty checkout is reported without blocking the deploys | `uay-project-dir-sync.spec.ts` |
| **UAY3** | a standing refusal is reported once | `uay-project-dir-sync.spec.ts` |
| **UAY4** | the phase row detail carries no container-logs or jump action | `uay-project-dir-sync.spec.ts` |
| **UAZ1** | the held chip names the failure and retry releases it | `uaz-held-change.spec.ts` |
| **UAZ2** | a refused retry shows why and re-enables the button | `uaz-held-change.spec.ts` |
| **UAZ3** | a pushed revert releases the held chip | `uaz-held-change.spec.ts` |
| **UAZ4** | a failed converge keeps the held chip | `uaz-held-change.spec.ts` |
| **UAZ5** | a failing post_deploy hook holds the change | `uaz-held-change.spec.ts` |
| **UAZ6** | the deploy detail offers the retry and drops the sentence once released | `uaz-held-change.spec.ts` |
| **UAZ7** | a hold older than a day stays on the Now page | `uaz-held-change.spec.ts` |
| **UAZ8** | the dialog names the commit and the policy | `uaz-held-change.spec.ts` |
| **UAZ9** | Cancel sends nothing | `uaz-held-change.spec.ts` |
| **UAZ10** | Escape closes the dialog, the detail stays open and focus returns to the button | `uaz-held-change.spec.ts` |
| **UAZ11** | the retry in the Deploys detail asks too | `uaz-held-change.spec.ts` |
| **UAZ12** | at 390 px the dialog is a bottom sheet inside the screen | `uaz-held-change.spec.ts` |
| **UAZ13** | the retry follows the button a snapshot rebuilt | `uaz-held-change.spec.ts` |
| **UAZ14** | the dialog names the host on a multi-host instance | `uaz-held-change.spec.ts` |
| **UAZ15** | an unchanged stacks snapshot ends the busy retry | `uaz-held-change.spec.ts` |
| **UBA1** | backoff names the attempts and the next try, then turns into held | `uba-backoff-change.spec.ts` |
| **UBB1** | headers are set and no view trips the policy | `ubb-csp.spec.ts` |
| **UBC1** | a healthy stack opens on Containers, a parked one on Setup | `ubc-stack-detail.spec.ts` |
| **UBC2** | a held stack opens on History with its retry | `ubc-stack-detail.spec.ts` |
| **UBC3** | the head actions keep their order, absent when they do not apply | `ubc-stack-detail.spec.ts` |
| **UBC5** | the tabs switch the pane; verdict and facts read the stack | `ubc-stack-detail.spec.ts` |
| **UBC6** | the close button closes; one panel at a time | `ubc-stack-detail.spec.ts` |
| **UBC7** | the facts sit under Git and running and the actions keep their words | `ubc-stack-detail.spec.ts` |
| **UBC8** | a peer panel shows the hold without retry or jump | `ubc-stack-detail.spec.ts` |
| **UBC9** | the arrow keys switch tabs and the pane names its tab | `ubc-stack-detail.spec.ts` |
| **UBC11** | a row opens by keyboard and Escape closes it | `ubc-stack-detail.spec.ts` |
| **UBC12** | the hash follows the open detail and its tab | `ubc-stack-detail.spec.ts` |
| **UBC13** | loading a link opens the stack it names | `ubc-stack-detail.spec.ts` |
| **UBC14** | a peer link opens once the peer row arrives | `ubc-stack-detail.spec.ts` |
| **UBC15** | header and sheet keep clear of the safe areas | `ubc-stack-detail.spec.ts` |
| **UBC16** | every surface keeps clear of the left, right, top and bottom insets | `ubc-stack-detail.spec.ts` |
| **UBC17** | a healthy stack says Healthy. It runs what Git asks for. | `ubc-stack-detail.spec.ts` |
| **UBC18** | an unhealthy stack shows the three headings and Open the logs opens its log | `ubc-stack-detail.spec.ts` |
| **UBC19** | a held stack offers Retry once… and Git and running says waiting | `ubc-stack-detail.spec.ts` |
| **UBC20** | the facts are three and Git and running spans the row at 390 px | `ubc-stack-detail.spec.ts` |
| **UBC21** | Git and running has the same box for a healthy, a held and a paused stack | `ubc-stack-detail.spec.ts` |
| **UBC22** | Resume in the verdict resumes a paused stack with nothing waiting | `ubc-stack-detail.spec.ts` |
| **UBC23** | Resume… asks first when a change waits, then deploys it | `ubc-stack-detail.spec.ts` |
| **UBC24** | a peer panel says since when its host has not been reachable | `ubc-stack-detail.spec.ts` |
| **UBC25** | the open panel follows the upcoming list of a running deploy | `ubc-stack-detail.spec.ts` |
| **UBC27** | the focus stays on the verdict’s button when the panel is rebuilt | `ubc-stack-detail.spec.ts` |
| **UBC28** | See the difference opens the view and its first words are Git is ahead. | `ubc-stack-detail.spec.ts` |
| **UBC29** | a stack changed on the host says Running is off. and lists both images | `ubc-stack-detail.spec.ts` |
| **UBC30** | both cases show both parts | `ubc-stack-detail.spec.ts` |
| **UBC31** | Escape closes the view and the focus is back on See the difference | `ubc-stack-detail.spec.ts` |
| **UBC32** | the fact Git and running has the same box in the states same, waiting and different | `ubc-stack-detail.spec.ts` |
| **UBC33** | a peer’s stack lists the image change and fetches nothing | `ubc-stack-detail.spec.ts` |
| **UBC34** | a failed load offers Try again, and a change that is gone says so | `ubc-stack-detail.spec.ts` |
| **UBC35** | the link of an open view opens it again and drops diff=1 on close | `ubc-stack-detail.spec.ts` |
| **UBC36** | a late answer for a closed view is dropped | `ubc-stack-detail.spec.ts` |
| **UBC37** | a link with diff=1 opens no view when nothing differs | `ubc-stack-detail.spec.ts` |
| **UBC38** | the verdict does not promise that a deploy puts every difference back | `ubc-stack-detail.spec.ts` |
| **UBC39** | at 1440 px it opens beside the list with Close | `ubc-stack-detail.spec.ts` |
| **UBC40** | Pause in the head pauses the stack and offers Undo | `ubc-stack-detail.spec.ts` |
| **UBC41** | Open app lists several addresses | `ubc-stack-detail.spec.ts` |
| **UBC42** | browser Back closes the page | `ubc-stack-detail.spec.ts` |
| **UBC43** | Back after a deep link shows the list | `ubc-stack-detail.spec.ts` |
| **UBC44** | at 320 px the head fits and Back is reachable | `ubc-stack-detail.spec.ts` |
| **UBC45** | a peer’s stack shows the notice and no Pause | `ubc-stack-detail.spec.ts` |
| **UBC46** | Resume in the head asks when a change waits | `ubc-stack-detail.spec.ts` |
| **UBC47** | Show in Stacks leaves no history entry behind | `ubc-stack-detail.spec.ts` |
| **UBC48** | the page is modal and Tab stays in it | `ubc-stack-detail.spec.ts` |
| **UBC49** | an open log stays through Pause, Resume and a queue change | `ubc-stack-detail.spec.ts` |
| **UBC50** | Cancel returns to Resume after the head re-rendered | `ubc-stack-detail.spec.ts` |
| **UBC51** | a list rebuild keeps the focus on the head action | `ubc-stack-detail.spec.ts` |
| **UBC52** | a late links snapshot keeps the focus on Pause | `ubc-stack-detail.spec.ts` |
| **UBC53** | a late roster snapshot keeps the focus on Pause on the page | `ubc-stack-detail.spec.ts` |
| **UBC54** | browser Back takes the difference view with the page | `ubc-stack-detail.spec.ts` |
| **UBC55** | at 1000 px a stack opens as a full page with Back | `ubc-stack-detail.spec.ts` |
| **UBC56** | Setup states hooks, rollback and self-heal in words | `ubc-stack-detail.spec.ts` |
| **UBC57** | the Autosync switch in Setup pauses the stack | `ubc-stack-detail.spec.ts` |
| **UBC58** | the Logs tab shows the stack’s log and leaving it stops the stream | `ubc-stack-detail.spec.ts` |
| **UBC59** | a container’s Logs button opens the Logs tab with that service selected | `ubc-stack-detail.spec.ts` |
| **UBC60** | an old link with ?tab=rollout opens Setup | `ubc-stack-detail.spec.ts` |
| **UBC61** | Setup fits at 320 px | `ubc-stack-detail.spec.ts` |
| **UBC62** | a stack without containers has no log to read | `ubc-stack-detail.spec.ts` |
| **UBC63** | on a phone closing the log returns to Containers | `ubc-stack-detail.spec.ts` |
| **UBC64** | Escape leaves the embedded log open | `ubc-stack-detail.spec.ts` |
| **UBC65** | the Logs tab does not claim there is no container | `ubc-stack-detail.spec.ts` |
| **UBC66** | four tabs in order | `ubc-stack-detail.spec.ts` |
| **UBC67** | Cancel returns to the Setup switch after a re-render | `ubc-stack-detail.spec.ts` |
| **UBC68** | Containers marks the service that differs | `ubc-stack-detail.spec.ts` |
| **UBC69** | Setup says the comparison is on | `ubc-stack-detail.spec.ts` |
| **UBC70** | a missing service shows without any container | `ubc-stack-detail.spec.ts` |
| **UBC71** | a live refresh leaves the focus on the page | `ubc-stack-detail.spec.ts` |
| **UBC72** | Enter and Space on a detail tab keep the focus on it | `ubc-stack-detail.spec.ts` |
| **UBC73** | an unchanged stacks snapshot rebuilds nothing | `ubc-stack-detail.spec.ts` |
| **UBC74** | a refresh after a links redraw leaves the panel alone | `ubc-stack-detail.spec.ts` |
| **UBC75** | Pause and Resume move the row to its group under the open panel | `ubc-stack-detail.spec.ts` |
| **UBC76** | every way out closes the view and drops diff=1 in one step | `ubc-stack-detail.spec.ts` |
| **UBD1** | six routine deploys fold into the newest row plus a fold line | `ubd-deploy-fold.spec.ts` |
| **UBD2** | rows sit under a Today separator | `ubd-deploy-fold.spec.ts` |
| **UBD3** | a name filter that hides the rows takes the fold line with them | `ubd-deploy-fold.spec.ts` |
| **UBE1** | the rolling sub-label names the rolled service in both views and clears | `ube-rollout-phase.spec.ts` |
| **UBE2** | a failed cutover settles as rolled_back with no label | `ube-rollout-phase.spec.ts` |
| **UBF1** | at 1280 px the deploy detail opens beside the list | `ubf-side-panel.spec.ts` |
| **UBF2** | at 1100 px the deploy detail opens as a page with Back | `ubf-side-panel.spec.ts` |
| **UBF3** | at 1280 px the Stacks detail opens beside the roster | `ubf-side-panel.spec.ts` |
| **UBF4** | a resize moves the open detail between column and page | `ubf-side-panel.spec.ts` |
| **UBF5** | Jump and Escape work from the side panel | `ubf-side-panel.spec.ts` |
| **UBF6** | a filtered-out detail stays hidden on the page width until the filter clears | `ubf-side-panel.spec.ts` |
| **UBF7** | on a phone the Stacks detail is a sheet and close keeps the scroll | `ubf-side-panel.spec.ts` |
| **UBF8** | on a phone the deploy sheet takes the focus and closes on Escape | `ubf-side-panel.spec.ts` |
| **UBG1** | the open Containers tab shows a health change | `ubg-detail-live.spec.ts` |
| **UBG2** | the open deploy detail picks up a health change | `ubg-detail-live.spec.ts` |
| **UBG3** | a live re-render keeps the focused tab focused | `ubg-detail-live.spec.ts` |
| **UBG4** | a live re-render keeps the open container log | `ubg-detail-live.spec.ts` |
| **UBG5** | a live re-render keeps the focused page panel focused | `ubg-detail-live.spec.ts` |
| **UBG6** | a live re-render keeps the focused deploy page focused | `ubg-detail-live.spec.ts` |
| **UBG7** | a late diff answer keeps the open log and the focus in it | `ubg-detail-live.spec.ts` |
| **UBG8** | a live re-render keeps the focus in the log | `ubg-detail-live.spec.ts` |
| **UBG9** | a list rebuild keeps the focus in the log | `ubg-detail-live.spec.ts` |
| **UBH1** | a stream reopened with a full replay keeps one row per deploy | `ubh-reconnect-rows.spec.ts` |
| **UBH2** | a stream the page reopens itself resumes after the newest id it saw | `ubh-reconnect-rows.spec.ts` |
| **UBI1** | no colour-contrast violation per theme | `ubi-contrast-tablet.spec.ts` |
| **UBI2** | the long version stays readable on line two at 820 px | `ubi-contrast-tablet.spec.ts` |
| **UBI3** | every visible text uses a type-scale size and weight | `ubi-contrast-tablet.spec.ts` |
| **UBI4** | every visible button is a .btn or a named other component | `ubi-contrast-tablet.spec.ts` |
| **UBI5** | free-standing buttons are 44px and dense ones keep a 24px hit area on touch | `ubi-contrast-tablet.spec.ts` |
| **UBI6** | Retry and More take the global accent focus ring | `ubi-contrast-tablet.spec.ts` |
| **UBI7** | every visible notice has one anatomy and only the bar, the pause banner and the offline line are live | `ubi-contrast-tablet.spec.ts` |
| **UBI8** | a due theme notice shows alone and its dismiss empties the bar | `ubi-contrast-tablet.spec.ts` |
| **UBI9** | every visible eyebrow has the one computed style | `ubi-contrast-tablet.spec.ts` |
| **UBI10** | one host chip mix in both sizes, and registry icons | `ubi-contrast-tablet.spec.ts` |
| **UBI11** | a Stacks group heading is 27 px tall, and whole pixels when its note wraps | `ubi-contrast-tablet.spec.ts` |
| **UBJ1** | groups by state by default, trouble first | `ubj-stack-groups.spec.ts` |
| **UBJ2** | group by host shows one heading per host and no Host column | `ubj-stack-groups.spec.ts` |
| **UBJ3** | a chip filter removes empty groups | `ubj-stack-groups.spec.ts` |
| **UBJ4** | Nothing gives one flat list | `ubj-stack-groups.spec.ts` |
| **UBJ5** | the choice survives a reload | `ubj-stack-groups.spec.ts` |
| **UBJ6** | at 320 px headings and selects fit | `ubj-stack-groups.spec.ts` |
| **UBJ7** | a health poll changes the word but not the group | `ubj-stack-groups.spec.ts` |
| **UBJ8** | a peers refresh under an open panel keeps the groups | `ubj-stack-groups.spec.ts` |
| **UBJ9** | an unselected host contributes no rows and no heading | `ubj-stack-groups.spec.ts` |
| **UBJ10** | a peers refresh under an open own panel keeps the groups | `ubj-stack-groups.spec.ts` |
| **UBJ11** | a folded group stays folded after a reload | `ubj-stack-groups.spec.ts` |
| **UBJ12** | Parked or not deployed yet starts folded | `ubj-stack-groups.spec.ts` |
| **UBJ13** | a deep link unfolds the group of its stack for the visit only | `ubj-stack-groups.spec.ts` |
| **UBJ14** | a chip or a search shows every group unfolded | `ubj-stack-groups.spec.ts` |
| **UBJ15** | a folded group still counts its rows | `ubj-stack-groups.spec.ts` |
| **UBJ16** | Last known is hidden at count 0 | `ubj-stack-groups.spec.ts` |
| **UBJ17** | folding the group of the open detail closes it | `ubj-stack-groups.spec.ts` |
| **UBJ18** | Show in Stacks unfolds the group of its target | `ubj-stack-groups.spec.ts` |
| **UBJ19** | a focused heading keeps the focus across peers and stacks snapshots | `ubj-stack-groups.spec.ts` |
| **UBJ20** | a focused row that a snapshot moves into a folded group leaves the focus on its heading | `ubj-stack-groups.spec.ts` |
| **UBJ21** | Escape that folds the focused row away leaves the focus on its heading | `ubj-stack-groups.spec.ts` |
| **UBJ22** | the Has update chip counts a folded row | `ubj-stack-groups.spec.ts` |
| **UBJ23** | a jump that lifts the host filter unfolds the group of its target | `ubj-stack-groups.spec.ts` |
| **UBJ24** | folding a group closes the hook log opened from its row | `ubj-stack-groups.spec.ts` |
| **UBJ25** | a focused heading whose group empties hands the focus to the chosen chip without scrolling | `ubj-stack-groups.spec.ts` |
| **UBK1** | a fresh browser opens on Now | `ubk-now.spec.ts` |
| **UBK2** | a stored view wins over the default | `ubk-now.spec.ts` |
| **UBK3** | a stack deep link opens Stacks | `ubk-now.spec.ts` |
| **UBK4** | loading before the first snapshot | `ubk-now.spec.ts` |
| **UBK5** | a failing first connection shows the load error | `ubk-now.spec.ts` |
| **UBK6** | a lost connection dates the page | `ubk-now.spec.ts` |
| **UBK7** | no DOM writes while another view is up | `ubk-now.spec.ts` |
| **UBK8** | an orphan entry leads to the unfolded group | `ubk-now.spec.ts` |
| **UBK9** | an unhealthy stack is under Needs you | `ubk-now.spec.ts` |
| **UBK10** | a tap on an entry opens that stack | `ubk-now.spec.ts` |
| **UBK11** | focus survives a re-render | `ubk-now.spec.ts` |
| **UBK12** | the headline follows live | `ubk-now.spec.ts` |
| **UBK13** | a paused stack with a waiting change is under Waiting | `ubk-now.spec.ts` |
| **UBK14** | a running deploy is in the headline | `ubk-now.spec.ts` |
| **UBK15** | a differing healthy stack is Worth a look | `ubk-now.spec.ts` |
| **UBK16** | the hosts card names every host | `ubk-now.spec.ts` |
| **UBK17** | a tap on a peer's entry opens that host's stack | `ubk-now.spec.ts` |
| **UBK18** | the Hosts drawer does not filter the page | `ubk-now.spec.ts` |
| **UBK19** | no stack: the empty state | `ubk-now.spec.ts` |
| **UBK20** | nothing scrolls sideways | `ubk-now.spec.ts` |
| **UBK21** | a tap opens a stack the Hosts drawer hides | `ubk-now.spec.ts` |
| **UBK22** | the light theme toggle stays in reach on a phone | `ubk-now.spec.ts` |
| **UBK23** | the lit header fits at every width | `ubk-now.spec.ts` |
| **UBK24** | More on Now is the same as on every view, palette included | `ubk-now.spec.ts` |
| **UBK25** | an entry is at least 56px high | `ubk-now.spec.ts` |
| **UBK26** | a time from another day carries its date | `ubk-now.spec.ts` |
| **UBK27** | the lit header clips no wordmark | `ubk-now.spec.ts` |
| **UBK29** | the latest push is on Now and opens its page | `ubk-now.spec.ts` |
| **UBK30** | no push, no card | `ubk-now.spec.ts` |
| **UBL1** | Find is in the header on every view | `ubl-find.spec.ts` |
| **UBL2** | typing a name lists the stack and a tap opens it | `ubl-find.spec.ts` |
| **UBL3** | typing a commit id lists the deploy and a tap shows Activity filtered to it | `ubl-find.spec.ts` |
| **UBL4** | no match shows the hint with the typed text | `ubl-find.spec.ts` |
| **UBL5** | Escape and the close button close it and return focus | `ubl-find.spec.ts` |
| **UBL6** | arrow down and Enter open the first result | `ubl-find.spec.ts` |
| **UBL7** | at 320 px the dialog fills the screen and nothing scrolls sideways | `ubl-find.spec.ts` |
| **UBL8** | a peer's stack result opens the stack of that host | `ubl-find.spec.ts` |
| **UBL9** | All matches shows every one in Stacks, hidden hosts included | `ubl-find.spec.ts` |
| **UBL10** | the Stacks search matches a host name | `ubl-find.spec.ts` |
| **UBL11** | a deploy result drops the answer chip and the host filter hiding it | `ubl-find.spec.ts` |
| **UBL12** | a click on the backdrop closes it and returns focus | `ubl-find.spec.ts` |
| **UBL13** | Enter in the field opens the first result | `ubl-find.spec.ts` |
| **UBL14** | an open dialog lists a deploy when its event arrives | `ubl-find.spec.ts` |
| **UBL15** | a deployed commit that is not in the list gets Yes. It is live. | `ubl-find.spec.ts` |
| **UBL16** | an unknown commit id says skipper does not know this commit | `ubl-find.spec.ts` |
| **UBL17** | a failing answer offers Try again | `ubl-find.spec.ts` |
| **UBL18** | a stack in the answer opens that stack | `ubl-find.spec.ts` |
| **UBL19** | typing again or closing drops a running request | `ubl-find.spec.ts` |
| **UBL20** | without a connection the offer gives way to a line | `ubl-find.spec.ts` |
| **UBM1** | Stacks shows All, Needs you, Waiting and Filter in one row 40 px high | `ubm-filter-sheet.spec.ts` |
| **UBM2** | the sheet holds every chip of the view, Group by and Sort by | `ubm-filter-sheet.spec.ts` |
| **UBM3** | choosing Has update filters the list and the button reads Filter: Has update | `ubm-filter-sheet.spec.ts` |
| **UBM4** | a changed grouping adds +1 | `ubm-filter-sheet.spec.ts` |
| **UBM5** | the bar has the same height before and after | `ubm-filter-sheet.spec.ts` |
| **UBM6** | Show everything resets chip, grouping and sorting and keeps the search text | `ubm-filter-sheet.spec.ts` |
| **UBM7** | Activity shows All, Problems, Waiting and Filter, and the sheet holds the other answers | `ubm-filter-sheet.spec.ts` |
| **UBM8** | at 1280x900 there is no Filter button and every chip is in the bar | `ubm-filter-sheet.spec.ts` |
| **UBM9** | at 360x800 no chip is cut and the page does not scroll sideways | `ubm-filter-sheet.spec.ts` |
| **UBM10** | resizing from 412 to 1280 with the sheet open closes it and the selects are back in the bar | `ubm-filter-sheet.spec.ts` |
| **UBM11** | the sheet and the row follow a count update | `ubm-filter-sheet.spec.ts` |
| **UBM12** | with a chosen chip the row hides, the arrow keys stay on the shown ones | `ubm-filter-sheet.spec.ts` |
| **UBM13** | at 320 px two-digit counts leave the Filter button inside the row | `ubm-filter-sheet.spec.ts` |
| **UBM14** | on a touch screen the row and the Filter button are 44 px high | `ubm-filter-sheet.spec.ts` |
| **UBM15** | keys typed in the sheet change neither the chip nor the search text | `ubm-filter-sheet.spec.ts` |
| **UBM16** | at 744x1133 the sheet spans the width at the bottom edge | `ubm-filter-sheet.spec.ts` |
| **UBM17** | crossing 1000 px keeps the focus and moves the tab stop | `ubm-filter-sheet.spec.ts` |
| **UBN1** | one push to two stacks is one entry reading Live | `ubn-pushes.spec.ts` |
| **UBN2** | a failed stack makes the push Not live | `ubn-pushes.spec.ts` |
| **UBN3** | a running push reads Deploying and settles | `ubn-pushes.spec.ts` |
| **UBN4** | Problems leaves the failed push and counts it | `ubn-pushes.spec.ts` |
| **UBN5** | an entry with five stacks fits | `ubn-pushes.spec.ts` |
| **UBN6** | a filter without match offers Show all | `ubn-pushes.spec.ts` |
| **UBN8** | a resumed stack turns its push to Live | `ubn-pushes.spec.ts` |
| **UBN9** | the mode survives a reload | `ubn-pushes.spec.ts` |
| **UBN10** | an unhealthy stack turns its push | `ubn-pushes.spec.ts` |
| **UBN11** | no push: the empty state | `ubn-pushes.spec.ts` |
| **UBN12** | the search finds a push by its head | `ubn-pushes.spec.ts` |
| **UBN13** | a push that changes no stack opens its page | `ubn-pushes.spec.ts` |
| **UBN15** | a Now failure lands on its row | `ubn-pushes.spec.ts` |
| **UBN16** | a removal leads to the group of what still runs | `ubn-pushes.spec.ts` |
| **UBN17** | a tap on a heal opens that stack | `ubn-pushes.spec.ts` |
| **UBN18** | a peer’s push is listed, filtered and opens its page | `ubn-pushes.spec.ts` |
| **UBN19** | a focused entry leaving the chip hands it the focus | `ubn-pushes.spec.ts` |
| **UBN20** | a Find deploy result shows its row | `ubn-pushes.spec.ts` |
| **UBN21** | a push page says Yes. It is live | `ubn-pushes.spec.ts` |
| **UBN22** | a failed push says No. and shows the output | `ubn-pushes.spec.ts` |
| **UBN23** | What changed shows the diff of a stack | `ubn-pushes.spec.ts` |
| **UBN24** | the push link opens the page after a reload | `ubn-pushes.spec.ts` |
| **UBN25** | Back returns to the list at 390 px | `ubn-pushes.spec.ts` |
| **UBN26** | the page follows a running push to its end | `ubn-pushes.spec.ts` |
| **UBN27** | the push page fits the phone and tablet widths | `ubn-pushes.spec.ts` |
| **UBN28** | Escape closes the push page | `ubn-pushes.spec.ts` |
| **UBN29** | a second tap closes the push page | `ubn-pushes.spec.ts` |
| **UBN30** | a stack name on the page opens the stack | `ubn-pushes.spec.ts` |
| **UBN31** | a deselected host’s push still shows | `ubn-pushes.spec.ts` |
| **UBN32** | a filtered-out entry hands the focus to the chip | `ubn-pushes.spec.ts` |
| **UBO1** | each state has its word in a slot of one width | `ubo-update-needs.spec.ts` |
| **UBO2** | the part is first and moves nothing when the state changes | `ubo-update-needs.spec.ts` |
| **UBO3** | the steps view takes the focus, has an address and gives the focus back | `ubo-update-needs.spec.ts` |
| **UBO4** | a link and a reload open the steps view | `ubo-update-needs.spec.ts` |
| **UBO5** | the record arrives without moving what is read | `ubo-update-needs.spec.ts` |
| **UBO6** | a failed request says why and Try again loads | `ubo-update-needs.spec.ts` |
| **UBO7** | the record is fetched again only for a new target, state, step count or tick | `ubo-update-needs.spec.ts` |
| **UBO8** | Copy as text copies and says so | `ubo-update-needs.spec.ts` |
| **UBO9** | without update_notes the rows say nothing | `ubo-update-needs.spec.ts` |
| **UBO10** | the real server serves the record and Open stack leads on | `ubo-update-needs.spec.ts` |
| **UBO11** | a peer's update shows the sentence and leads to that host | `ubo-update-needs.spec.ts` |
| **UBO12** | Read the notes and Stop call their routes | `ubo-update-needs.spec.ts` |
| **UBO13** | only the entry with the record’s target shows a word | `ubo-update-needs.spec.ts` |
| **UBO14** | a changed sentence of the opened entry is announced | `ubo-update-needs.spec.ts` |
| **UBO15** | a required stop’s path stands under the verdict | `ubo-update-needs.spec.ts` |
| **UBO16** | a peer's address shows that peer's sentence after a load | `ubo-update-needs.spec.ts` |
| **UBO17** | the stack page says what a service update needs and opens the steps | `ubo-update-needs.spec.ts` |
| **UBO18** | a new state changes the line's word and icon and moves nothing | `ubo-update-needs.spec.ts` |
| **UBO19** | the line is only there for the update its record describes | `ubo-update-needs.spec.ts` |
| **UBO20** | a peer's stack page shows its line and leads to its steps | `ubo-update-needs.spec.ts` |
| **UBO21** | a differing service without a container is named once | `ubo-update-needs.spec.ts` |
| **UBO22** | a tick is kept on the server and survives a reload | `ubo-update-needs.spec.ts` |
| **UBO23** | a failed tick goes back and says why without moving anything | `ubo-update-needs.spec.ts` |
| **UBO24** | the fold says where ticks are kept, a peer where to tick | `ubo-update-needs.spec.ts` |
| **UBO25** | quick ticks of one box are sent in order, only the last failure counts | `ubo-update-needs.spec.ts` |
| **UBO26** | a tick that fails after closing is said in a toast | `ubo-update-needs.spec.ts` |
| **UBO27** | a record read while a tick is on its way keeps the box | `ubo-update-needs.spec.ts` |
| **UBO28** | Escape closes the view and clears its address in one step | `ubo-update-needs.spec.ts` |
| **UBP1** | Read the notes waits for the next state, then Stop | `ubp-update-reading.spec.ts` |
| **UBP2** | a refused read says why | `ubp-update-reading.spec.ts` |
| **UBP3** | a reading moves nothing above the model block | `ubp-update-reading.spec.ts` |
| **UBP4** | nothing to do by a model is no promise | `ubp-update-reading.spec.ts` |
| **UBP5** | Retry once names the notes and leads to the steps | `ubp-update-reading.spec.ts` |
| **UBP6** | Resume adds the line only for the right target | `ubp-update-reading.spec.ts` |
| **UBP7** | a focused release link keeps the focus across a repaint | `ubp-update-reading.spec.ts` |
| **UBQ1** | the first use shows nothing and stores the running version | `ubq-whats-new.spec.ts` |
| **UBQ2** | an update shows one line, × closes it for good | `ubq-whats-new.spec.ts` |
| **UBQ3** | skipped versions show newest first, at most three, and opening them counts as seen | `ubq-whats-new.spec.ts` |
| **UBQ4** | a rollback and the update after it show nothing | `ubq-whats-new.spec.ts` |
| **UBQ5** | a release with nothing visible shows nothing and moves the seen version | `ubq-whats-new.spec.ts` |
| **UBQ6** | the full list opens from the version in More and from the notice | `ubq-whats-new.spec.ts` |
| **UBQ7** | Escape closes the line only when nothing lies over it | `ubq-whats-new.spec.ts` |
| **UBQ8** | the line stands before the app runs, moves nothing and is voiced once | `ubq-whats-new.spec.ts` |
| **UBQ9** | the update notice comes first, the line follows on the new version | `ubq-whats-new.spec.ts` |
| **UBQ10** | a list that does not load is not seen | `ubq-whats-new.spec.ts` |
| **UBQ11** | blocked storage stays quiet | `ubq-whats-new.spec.ts` |
| **UBQ12** | the line hides neither the pause banner nor the page and never scrolls sideways | `ubq-whats-new.spec.ts` |
| **UBQ13** | on a phone Escape never closes the line under a stack page | `ubq-whats-new.spec.ts` |
| **UBQ14** | the Escape that closes a detail leaves the line | `ubq-whats-new.spec.ts` |
| **UBQ15** | the Escape that closes a push page leaves the line | `ubq-whats-new.spec.ts` |
| **UBQ16** | the Escape that closes an embedded log leaves the line | `ubq-whats-new.spec.ts` |
| **UBQ17** | the Escape that closes the app addresses leaves the line | `ubq-whats-new.spec.ts` |
| **UBQ18** | app addresses gone with their detail do not hold Escape back | `ubq-whats-new.spec.ts` |

### 6.3 Known gaps

- **In the suite, not in §4:** none.
- **In §4, not in the suite:** UH6, UL1, UM2–UM4, UN2, UX1, UC7, UC12, UAI6 (retired, noted in §4)
  and UT5, UT6 (moved to UB8–UB10). UB3 (sort toggle) is also gone from the
  suite although §4 and the Logs-view intro still name it.
- **Not e2e, by decision:**

| Requirement | Where it is covered |
| --- | --- |
| Stacks roster: never-deployed synthetic state | Unit `roster` — not e2e-seedable |
| Diff API 404 / truncation limits | Unit `ui`/`deploy` |
| Log windowing (500 +500), buffer trim | n/a in v1 (fiddly; low bump-risk) |
| Favicon `prefers-color-scheme` | n/a (browser chrome, not page DOM) |

## 7. CI

Two opt-in jobs added to `.github/workflows/ci.yml`, pinned the way the repo
already pins actions:

- **e2e**: `go test -tags e2e ./e2e` on `ubuntu-latest` (stub docker on PATH, git
  preinstalled). Uploads the stub docker log + skipper stderr on failure.
- **e2e-ui**: runs the UI project inside Playwright's pinned container, which
  ships Node + the browsers — with only the runner's Go mounted on top for the
  binary builds ([the container](#the-playwright-container)).
  `RUN_SNAPSHOTS=1` turns on the pixel compares against the committed baselines
  (§5). Uploads the Playwright HTML report + `test-results/` (traces and snapshot
  diffs) on failure.
  Chromium starts with `--disable-gpu` (`playwright.config.ts`). Without it, the
  headless shell's GPU process once crashed the whole browser with a SIGSEGV
  after `SharedImageManager::ProduceMemory … non-existent mailbox` errors. The
  worker's next test then failed in `browser.newContext` before its body ran.
  The baselines render identically with the flag; they are software-rasterised
  either way.
  The flag does not remove the GPU process (the headless shell still starts one
  for software compositing), and the browser process itself has crashed with a
  SIGSEGV (null dereference) after about 60 contexts in one worker, between two
  tests; the next test failed in `browser.newContext`. It did not reproduce in
  twelve full container runs, and the stack is unsymbolised, so the cause is a
  Chromium bug. The suite therefore never shares a browser: the `context`
  fixture (`fixtures/test.ts`) launches one Chromium per test and closes it
  with the test, so a dead browser fails at most the test that was running.

- **baselines**: fetches the LFS-tracked visual baselines on a runner that has
  git-lfs and uploads them as an artifact, which `e2e-ui` unpacks over the pointer
  files its checkout wrote (ADR-0052).

`make check-e2e-trace` (the `ui-unit` job) fails when a test-title ID (`UA1:` in
Playwright, `TestP1_` in Go) has no `- **ID — …` case in this document or is used
by two tests.

A third job lives in `.github/workflows/docs.yml`, not here:

- **screenshots**: renders the docs landing-page images (§5.1) in the same pinned
  container and hands them to the docs build as an artifact. It asserts nothing
  about the product — it exists so those PNGs never have to be committed.

### The Playwright container

`e2e-ui` and `screenshots` run on the runner and start the container themselves
through `scripts/ci-ui.sh`: a job-level `container:` is pulled from the registry
before any step, so every registry outage turned the job red.

- `image` prints the pinned reference, the only place it is written down.
- `load <archive>` loads the image from the archive; without one it pulls the
  image once and saves the archive.
- `run <dir> <command...>` runs the command in the image with the checkout at
  `/work` and the caller's Go toolchain, as the caller's user, passing `CI`,
  `RUN_SNAPSHOTS` and `SKIPPER_E2E_BIN` through. It never pulls. The image has
  no Go, and the specs build skipper themselves, so the script fails without a
  toolchain to mount.

The archive is kept in the GitHub Actions cache under the image reference. Only
runs on `main` write it, so pull requests read it and the registry is contacted
only while the pinned version is not cached. A broken archive fails `load`
instead of being replaced by a pull; delete its entry with
`gh cache delete <image reference>`, and the next run pulls again. `make check-ci-ui` tests the script
against a stub docker.
