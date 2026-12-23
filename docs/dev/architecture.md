# Architecture notes

## Scope

skipper-cd deploys what is in Git, corrects drift from the recorded version,
never changes configuration and never deploys anything that is not in Git.
The UI observes and reports; it is not a control panel.

## Periphery freeze (2026-12-02)

The update check, peers, prettylog and icon refresh are periphery: they get
bug fixes only, no new features. The peers fan-in no longer falls back to the
legacy `/api/audit` route; it reads `/api/v1/audit` only.

One exception: the update check may tell an applicable update from a major
version, show that level and a failed check in the UI, and take per-service
limits (`ignore`, `max`) from the host config. A result that mixes a patch with
a migration was not usable. Everything else about it stays frozen.

## When the event history is written

`events.History` keeps in-flight phase events (`deploying` and the like) in memory
only. The YAML file is rewritten, with fsync, on each terminal event, and holds
terminal events only. A crash loses at most the in-flight state, never a finished
outcome; reconnecting clients recover from the persisted terminal events.

## Rule for the next sink or event field

Deploy events currently double as the persisted format (event history, audit,
notifications). The next feature that needs a new sink or a new event field
introduces a run object and separates the persisted format from the internal
event first. No refactor is done ahead of that feature.

## Packages

- `cmd/skipper` — entrypoint; single `-config` flag (default `/etc/skipper/skipper.yml`); wires the packages (wiring.go, layers.go), registers the HTTP routes (routes.go) and joins the background loops on shutdown (bgloops.go)
- `cmd/skipper-mcp` — the MCP server binary (stdio, run behind an ssh forced command; ADR-0075), read-only unless started with `--allow-mutations`: flags only, the logic is `internal/mcpserver`
- `internal/mcpserver` — skipper-mcp's tools, glossary/template resources and the `debug-stack` prompt over skipper's HTTP API (`GET` on fixed paths, decoded into the real `roster`/`autosync`/`health`/`events`/`audit`/`logbuf` types): every free-text field passes `redact.FreeText`, repo/container-controlled text is framed `{"untrusted": …}`, answers are capped (`fit`), one audit line per call or resource read on stderr. `skipper_explain` applies fixed rules over that state and reads deploy/nixos error text back through parse helpers kept next to their renderers (`deploy.IsStillStarting`/`ParseShortfalls`/`BlockedBy`, `nixos.ParseUnitsFailed`) with round-trip tests, so rewording a message breaks a test; repo-controlled names enter its prose only when they fit a plain name pattern. A second client reads the metrics port (`--metrics`, `skipper_metrics`); a `host` argument reads a peer through the primary's peers state and its peer proxies. The two mutating tools, `skipper_retry` and `skipper_autosync`, `POST` to the endpoints the UI uses; they are registered only with `--allow-mutations`, and the user confirms every call. Tests run the real `ui` handlers behind the real host check
- `internal/config` — YAML config load and validation. Files are cut **by feature area, not by kind**: a section's shape, its defaults and the rules that make it usable live together (`stack.go`, `healthcheck.go`, `healthwatch.go`, `notifications.go`, `peers.go`, `selfheal.go`, `icons.go`; the flat top-level keys in `source.go` (repo, clone paths, sync triggers), `hostpaths.go` and `server.go` (listeners, logging, UI, health poll)), each as an `applyDefaults`/`validate` method, so adding a field, its default and its validation is one file. `Stack.applyDefaults` is the one place both `Load` and `LoadRepoStacks` fill a stack's defaults. `config.go` holds the `Config` struct, its effective-value methods and `Load`, which only sequences decode → `applyDefaults` → `validateConfig` → resolve; `validate.go` only orchestrates (`validateConfig`'s call order, `collectWarnings`). Put a new section in its own file rather than growing these two back. In stack-discovery mode `LoadRepoStacks` also validates each stack against its compose file (parse, rollout eligibility, env/watch existence) every sync
- `internal/compose` — minimal read-only `docker-compose.yml` parser (`File`/`Service` + `PublishesPorts`/`HasHealthcheck`/`HasContainerName`, `ReadinessBudget` for the health gate's derived timeout, `ReferencedFiles`, the `include:`/`extends:` files change detection also hashes, and `OwnedNetworks`, the non-external networks at any revision); shared by `deploy` (image/build/rollout) and `config` (discovery validation) so there is one parser
- `internal/deploy` — CORE, files grouped by concern:
  - run: the `Deployer` and run-level orchestration (deploy.go), stack order and `depends_on` outcomes (order.go, ordering.go), the run-plan SSE snapshot (runplan.go), the stack set in discovery mode (discovery.go), entry-level config errors as state, not events (configerrors.go, ADR-0055), stacks leaving the set (removed.go), the `project_directory` fast-forward (projectdir.go, ADR-0060), the nixos phase (nixos_rebuild.go, nixos_change.go, ADR-0065)
  - per-stack apply: the pipeline (stackrun.go), change hashing (hash.go), image/pull logic (images.go, wraps `internal/compose`), build contexts pinned to the clone (buildcontext.go), env files (envfile.go), hooks and the running-hook snapshot (hooks.go, hookrun.go), the deploy health gate (healthcheck.go), zero-downtime rollout (rollout.go), changed own networks that force a recreate and the commits a stack may run (networks.go, compose variable substitution in interpolate.go, ADR-0078), rollback (rollback.go), held changes (held.go, ADR-0062), the converge to the recorded version when a revert releases a hold (holdrelease.go, ADR-0068), self-heal's corrective up of the recorded version — never a queued or held change (heal.go, ADR-0029)
  - reporting: deploy-event emission + change context + repo-relative paths (events.go), secrets masked in every published diff (diffmask.go: env files keys only, other files the values of secret-named keys, ADR-0070), per-service change attribution for display (attribution.go, ADR-0059), version deltas from what the containers actually run (runningimages.go), the failure cause condensed from a failed command's stderr tail (failurecause.go, ADR-0063), compose `--format json` reads (composejson.go), the compose invocation container logs reuse (logs.go)
  - state persistence (state.go); runner.go aliases `command.Runner`
- `internal/command` — `Runner` interface over os/exec; tests inject fakes through it. A failed `Run` or `Output` returns `*command.ExitError` carrying the last stderr lines (`StderrTail`)
- `internal/regularfile` — the one way to read a file a Git push controls: opens only a regular file (O_NONBLOCK so a FIFO cannot block, type checked on the descriptor), optional no-follow, capped reads. Used by hashing, env files, compose parsing and repo icons
- `internal/containerlogs` — live `docker compose logs` over SSE (`/api/container-logs`, ADR-0037) for the UI, and with `?follow=false` a finite backlog for skipper-mcp (ADR-0075); own `LogStreamer` seam so the deploy path's `Runner` stays run-to-completion
- `internal/git` — local clone management (clone, reset --hard, diff, file-at-commit) plus `Checkout`, the fast-forward-only view of a working copy skipper does *not* own (the `project_directory` tree, ADR-0060); also redacts credentials from remote URLs for logs
- `internal/repourl` — pure Git remote URL *forms*: derives the forge browse URL the UI links commit SHAs through (`WebURL`); imported by `config`, which must stay free of `git`
- `internal/webhook` — HMAC-verified push handler; responds 202 immediately, deploy runs in a goroutine
- `internal/nixos` — nixos-rebuild; must stay free of docker/state/metrics/events knowledge
- `internal/events` — SSE broadcaster + bounded persisted event history. A terminal outcome that merely repeats a stack's previous one (same status, same error; failure statuses only) collapses into it rather than taking a slot, carrying `repeat_count`/`first_seen`/`supersedes_id` (ADR-0056) — the same rule `internal/audit` applies per stack, so one failure loop can never evict a stack's real history
- `internal/sse` — what every long-lived event stream shares: one bounded flush (`Flush`, `WriteTimeout`), so a client that stopped reading cannot hold a stream open
- `internal/metrics` — Prometheus metrics
- `internal/roster` — builds the Stacks-view inventory (discovered/host stack set + last audit outcome per stack) and owns the `stacks` SSE snapshot that wraps it (`State`/`BuildState`/`RepoRef` in state.go); pure (docs/dev/stack-roster-spec.md)
- `internal/imageref` — what an image reference says about its version: the reference split (name/tag/digest), the conservative same-shape tag parser (`ParseShape`/`NewerTag`/`NewerTagInMajor`) the update check matches with, and the update level between two tags or references (`TagLevel`/`Compare`: digest/patch/minor/major/unclassifiable) the `rollback: patch_only` gate decides on (ADR-0074). Pure, no I/O
- `internal/registry` — minimal read-only Registry HTTP API v2 client (tags list + manifest-digest HEAD, docker-config credentials, challenge auth); exists solely for the update check (ADR-0054) and must never pull or push
- `internal/updatecheck` — read-only registry update check (ADR-0054): compares each stack's `running_images` against its registries (conservative same-shape tag matching + moved-digest detection), keeping the newest tag inside the running major version apart from the newest beyond it, publishes a runtime-only snapshot that rides the `stacks` SSE state, and — only under the opt-in `update_check.notify: true` (default **false**, the UI is the surface) — fires one deduped notification per newly appearing update, the major version counting as its own (dedup persisted in `update-check.yaml`). Never a deploy input — not hashed, not a pull input, no trigger
- `internal/peers` — multi-host read-data fan-in (ADR-0048, docs/dev/multi-host-spec.md): the primary polls each `peers:` instance's `/api/v1/snapshot` + `/api/v1/audit` best-effort (a peer without it shows no deploy rows), tags records by host, and exposes one merged `peers` state its own UI renders. Read-only; touches no deploy/state invariant. Wired in main under `ui_enabled` (`GET /api/peers`, the peer-diff proxy `GET /api/peers/{name}/events/{id}/diffs`, and the peer container-logs SSE proxy `GET /api/peers/{name}/container-logs/{stack}`)
- `internal/audit` — durable per-stack log of terminal deploy outcomes (compact metadata, no diffs), outliving the bounded event ring (ADR-0033)
- `internal/notify` — fire-and-forget outbound notifications on terminal deploy outcomes, health transitions and updates; never blocks the deploy path (ADR-0020)
- `internal/autosync` — effective autosync state per stack (config defaults + non-persistent UI overrides) and the paused-change queue (docs/dev/autosync-spec.md)
- `internal/reconcile` — periodic sync + deploy so a lost webhook cannot leave the host drifted (ADR-0028); drives an injected `Reconciler`
- `internal/health` — read-only runtime-health poller of skipper's own stacks, publishing per-stack snapshots (ADR-0027)
- `internal/selfheal` — corrective redeploy of opted-in stacks that stay degraded, fed by the health snapshots (debounce, cooldown, max attempts; ADR-0029)
- `internal/healthwatch` — per-service health transitions, bounded phase history and failed/recovered alerts from the same snapshot feed (ADR-0031)
- `internal/orphans` — classifies running compose projects the discovered stack set no longer accounts for (ADR-0036)
- `internal/applink` — best-effort Traefik hostnames per stack from live container labels, for the Stacks-view app link (docs/dev/traefik-app-links-spec.md)
- `internal/icons` — resolves and disk-caches stack icons: repo override file, then slug override, then name match against an external icon set (docs/dev/service-icons-spec.md)
- `internal/logbuf` — bounded in-memory log ring with live fan-out behind `/api/logs`; fed by a slog tee handler, so it must never call slog itself; every entry passes through `internal/redact` before it is stored (ADR-0070)
- `internal/logmsgtest` — test-only: the messages the code logs, so the tables `prettylog` and `logbuf` key on message text cannot name one nothing logs
- `internal/redact` — masks secrets out of published text: values of secret-keyed env entries the run resolved, plus URL credentials. Applied in `Deployer.emit` (event error + diffs) and the logbuf ring; compose's env-file errors lose their file content in `command`'s line writer, the deploy failure cause and `containerlogs`' stderr; the console keeps the full text; `FreeText` is skipper-mcp's second line over free text it did not parse (token formats, auth headers, PEM, secret-keyed pairs)
- `internal/prettylog` — the `pretty` console `log_format` handler (ADR-0042)
- `internal/fsatomic` — atomic file writes (temp file + rename, file and directory fsync) for every persisted file
- `internal/safego` — goroutines that recover from a panic instead of crashing the process
- `internal/uitheme` — UI theme names and palette constants, a leaf package shared by `config` and `ui`
- `internal/ui` — the web UI is **self-contained** (ADR-0035): everything ships inside the binary and is served same-origin — no build step, no bundler, no external/CDN/npm dep, works offline. The app shell markup is the embedded file `static/index.html`; the stylesheet is `static/app.css` and the app is a set of plain-script `static/app-*.js` files, all loaded from `index.html` in the fixed order of the one `appScripts` table in `static.go` — which also drives the `<script>` tags, the service-worker shell and the routes (`ScriptHandler(name)`); a new view file is one line there; the pure, DOM-free helpers are `static/app-helpers.js` (loaded first, exposed as globals) and the pure HTML-string renderers `static/app-render.js` (loaded second) so a `node --test` unit layer can import them (`make ui-unit`, its own CI job); the app itself is cut **by view, not by kind**, sharing state through the one `App` namespace object `static/app-state.js` defines (loaded third: `App.state` holds every SSE snapshot the views read, `App.resolve` the per-host resolvers over it) — a view file (`app-chrome.js`, `app-panels.js`, `app-detail.js`, `app-hosts.js`, `app-roster.js`, `app-deploys.js`, `app-autosync.js`, `app-logs.js`, `app-clog.js`) attaches its API as `App.<view>` and never touches another file's variables, and `static/app-stream.js` (loaded last) is the SSE dispatcher that writes the store plus the bootstrap, the one ordered sequence of `init()` calls that starts the app; the same plain-script JS is formatted/linted by dev-only Prettier/ESLint devDependencies scoped to `internal/ui/static` (`make ui-fmt` / `make ui-lint`, never shipped in the binary) — `app.css` and `index.html` are excluded, keeping their hand-tuned style; fonts (`static/fonts`) and PWA icons (`static/icons`) are separate embedded files, each served by its own scoped handler. Every main-port response carries a strict CSP (`headers.go`, ADR-0067): no inline `<script>`, `on*=` handler or `eval` — the pre-paint theme script is the file `static/app-prepaint.js`; the UI routes (not `/webhook`/`/healthz`) are also behind the optional `allowed_hosts` Host check (`hostcheck.go`). Read `internal/ui/UI_SPEC.md` before UI changes
