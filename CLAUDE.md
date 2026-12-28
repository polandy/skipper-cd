# skipper-cd

Lightweight Docker Compose CD tool in Go. Receives Git push webhooks (Gitea/GitHub HMAC), keeps a local clone of the deploy repo, and redeploys only stacks whose tracked files changed (SHA-256 hashes persisted in `state.yaml`). Optionally runs `nixos-rebuild` first when the host's system derivation changed.

## Commands

- Build: `go build ./...` (binary: `go build -o skipper ./cmd/skipper`)
- Test: `go test ./...` — fast, needs no docker/git; tests inject fake runners
- Verify before finishing any change:
  `go build ./... && go vet ./... && go test ./... && test -z "$(gofmt -l cmd internal scripts)"`
  (the `test -z` wrapper is required — `gofmt -l` exits 0 even when files need formatting; the paths `cmd internal scripts` keep `vendor/` out)
- Dead code: `make check-dead-code` (part of `make test`); delete what it names, or add an allow line with a reason (`docs/dev/local-ci.md`, "Dead-code check")
- Update-notes model bar: `make notes-eval URL=… MODEL=…` asks a real model, never in CI (`docs/dev/update-notes-eval.md`)
- Fast local gate: `make check` (one `ok`/`FAIL` line per step; what only CI runs is its last line)
- Lint: `golangci-lint run ./...` (config in `.golangci.yml`; locally via `nix run nixpkgs#golangci-lint -- run ./...`). CI runs it plus `go test -race`.
- Nix: `nix build` / `nix develop`. After dependency changes run `go mod tidy && go mod vendor` — the flake uses `vendorHash = null`, so `vendor/` must stay committed and in sync.

## Packages

One line per package; mechanisms, file maps and seams are in `docs/dev/architecture.md` ("Packages"). Read a package's entry there before you change it.

- `cmd/skipper`: entrypoint, wiring, HTTP routes, shutdown
- `cmd/skipper-mcp`: the MCP server binary (ADR-0075); flags only
- `cmd/skipper-noteseval`: runs the update-notes evaluation set against a real model (`make notes-eval`); flags and table only
- `internal/mcpserver`: its tools; read-only by default, two confirmed mutating tools behind `--allow-mutations`
- `internal/config`: config load and validation, one file per section with its shape, defaults and rules; must stay free of `git`
- `internal/compose`: the one `docker-compose.yml` parser
- `internal/deploy`: CORE: run orchestration, per-stack apply, rollback, holds, state, deploy events
- `internal/command`: the `Runner` interface over os/exec; tests inject fakes through it
- `internal/regularfile`: the one way to read a file a Git push controls
- `internal/fsatomic`: the one way to write a persisted file
- `internal/containerlogs`: `docker compose logs` over SSE (ADR-0037)
- `internal/git`: the local clone, plus the fast-forward-only `Checkout` of a tree skipper does not own
- `internal/repourl`: pure Git remote URL forms
- `internal/webhook`: HMAC-verified push handler
- `internal/nixos`: nixos-rebuild; must stay free of docker/state/metrics/events knowledge
- `internal/events`: deploy events, SSE broadcaster, bounded persisted history
- `internal/sse`: the bounded flush every event stream shares
- `internal/audit`: durable per-stack log of terminal outcomes (ADR-0033)
- `internal/commitstatus`: pure decision whether a commit is live (ADR-0061)
- `internal/metrics`: Prometheus metrics
- `internal/roster`: the Stacks-view inventory and the `stacks` snapshot; pure
- `internal/imageref`: image reference split, tag shape, update level; pure
- `internal/llm`: minimal client for one Ollama-compatible chat request with a JSON schema; never sends `keep_alive`, model-loading options or tools
- `internal/relnotes`: read-only client for release lists of forges, the span between two versions; never follows a link inside a note
- `internal/registry`: read-only registry client; must never pull or push
- `internal/updatecheck`: registry update check (ADR-0054); never a deploy input
- `internal/updatenotes`: what an update needs: rules for known images, the record per update and its state file, the steps a model finds in the notes and the notes prove; starts no goroutine
- `internal/updatenotes/evalset`: the public update cases, their run through production code and the bar the model must pass
- `internal/peers`: multi-host read-data fan-in (ADR-0048); read-only
- `internal/notify`: outbound notifications; never blocks the deploy path (ADR-0020)
- `internal/autosync`: effective autosync state and the paused-change queue
- `internal/reconcile`: periodic sync + deploy (ADR-0028)
- `internal/health`: read-only runtime-health poller (ADR-0027)
- `internal/deviation`: whether a stack's containers are the ones skipper last applied; display and notification only (ADR-0079)
- `internal/selfheal`: corrective redeploy of degraded opted-in stacks (ADR-0029)
- `internal/healthwatch`: health transitions, phase history, alerts (ADR-0031)
- `internal/orphans`: running compose projects outside the stack set (ADR-0036)
- `internal/applink`: Traefik hostnames per stack
- `internal/icons`: stack icon resolution and cache
- `internal/whatsnew`: the release text shown after an update; a change a person sees adds a point, see the `whatsnew` skill (`.claude/skills/whatsnew/SKILL.md`)
- `internal/logbuf`: in-memory log ring; must never call slog itself
- `internal/logmsgtest`: test-only: lists the messages the Go code logs, for tests of tables keyed on message text
- `internal/redact`: masks secrets out of published text (ADR-0070)
- `internal/prettylog`: the `pretty` console `log_format`
- `internal/safego`: goroutines that recover from a panic
- `internal/uitheme`: UI theme names and palette constants; a leaf package
- `internal/ui`: the self-contained web UI (ADR-0035): plain scripts embedded in the binary, no build step, no external dependency, strict CSP without inline script. Read `internal/ui/UI_SPEC.md` before UI changes

## Invariants — do not break these

Each is a summary; the mechanism is in the linked doc (ADRs in `docs/dev/adr/`, user reference in `docs/user/`).

1. **Clone is the source of truth.** Change detection and the compose file come from the repo clone (`<stacks_base_dir>/<name>/docker-compose.yml`); `stacks_base_dir` is relative to `repo_dir` and resolved once in `Load`. `project_directory` only sets `--project-directory` (project identity, `.env`) — never conflate the two; relative `build:` contexts are pinned to the clone by a generated override carried by every compose call of an apply (the rollback drops it). See ADR-0045, ADR-0057, ADR-0060.
2. **Hashed inputs.** Per stack: compose file, `env_files`, `vars_file`, `watch_dirs`, Dockerfiles of `build:` services, `include:`/`extends:` files, the override file compose auto-loads without `project_directory`, and in discovery mode the deploy-shaping config (never `icon`/`self_heal`/`depends_on`/`hooks`/`rollout`/`rollback`). An input that is gone is a change too. A missing or unparseable `state.yaml` redeploys everything but skips `pull` (bootstrap run); a newer or structurally unknown file is refused (`ErrStateIncompatible`). See ADR-0002, ADR-0051, ADR-0076, `docs/user/state.md`.
3. **Rollback and the deploy gate.** Rollback restores the compose file, the override file compose auto-loads without `project_directory`, and the in-clone `env_files`/`vars_file` (private temp copies; host files outside the clone are used as is) from the stack's own base commit (`state.baseCommitFor`) with `--project-directory` at the original compose dir, and returns an error wrapping `deploy.ErrRolledBack`. The optional or inferred `deploy_health_check` gates a plain `up` through skipper's own readiness wait (`awaitReady`): only a *decided* failure rolls back (then rolls forward once; a failed gated rollback is `rolled_back_unhealthy`), a still-starting budget expiry is `failed` and held. `rollback: false` or `patch_only` (resolved by `Config.RollbackPolicyFor`/`EffectiveRollback`, not hashed) skips the restore and holds the change. See ADR-0004, ADR-0022, ADR-0040, ADR-0046, ADR-0049, ADR-0050, ADR-0072, ADR-0074, ADR-0077.
4. **NixOS first.** The rebuild runs before the stack deploys and aborts them on failure (except an activated switch with failed units, ADR-0071); hashes are saved before the rebuild and reverted through the held backoff if it fails while skipper lives. It runs in a transient systemd unit, never as a child; a self-restarting switch is not a failure. After a restart only the unit's own completion record reads as success (except for a marker from a state file below version 5, which the unit's state alone settles); a cut-off rebuild runs again, and every attempt that did not apply counts towards the hold. See ADR-0005, ADR-0014, ADR-0015, ADR-0025, ADR-0065, `docs/user/nixos.md`.
5. **Pull only on a changed image.** `compose pull` is skipped when no `image:` reference changed (and on a bootstrap run), and excludes `build:` services. It reads `state.Images` only; `state.RunningImages` exists to report a version change and is never an input. See ADR-0051, ADR-0053.
6. **Env precedence** (highest wins): `env_files` > `vars_file` > `os.Environ()`.
7. **One deploy at a time.** All deploys serialize on one mutex (`SyncAndDeployAll`); concurrent triggers wait, they don't queue duplicates. Runs share one context that shutdown cancels after a 10-minute drain, and `/healthz` answers 503 for a run past `deployHangLimit`. See ADR-0007, ADR-0010, ADR-0014.
8. **Discovery and config errors.** With `stack_discovery` (default true) the stack set comes from the repo per sync and overrides from the host config's `stacks:` list; the host config decodes with `KnownFields(true)`, retired keys are named in `internal/config/keys.go`. Entry-level errors fail only the affected stacks and are reported once as a state (`skipper_stack_config_error`), not as repeating events. A stack leaving the set is a `removed` event; a run discovering zero stacks drops nothing. See ADR-0034, ADR-0036, ADR-0043, ADR-0055.
9. **Held changes.** A change whose new version failed after it started (every such path tags `ErrNewVersionFailed`) is held while its inputs are unchanged; a revert converges the recorded version (also without a hold, after a shutdown cut the deploy short), an operator retry releases it. A failure before any container started backs off 5 min, 10 min, then holds; a failure caused by shutdown stores no hold. Any new path applying the new version must carry the mark. See ADR-0062, ADR-0064, ADR-0068.

## Testing

Table-style tests with `t.TempDir()` and real files on disk; inject `recordingRunner` fakes (implementing `command.Runner`) and assert the exact docker/git argv — never shell out for real. Test files in `internal/deploy` mirror the source files (`hash_test.go`, `images_test.go`, …); shared fakes and helpers live in `internal/deploy/helpers_test.go`.

Five deliberate exceptions run real commands: `internal/command` tests (the process boundary — faking exec there would test nothing), `internal/git/integration_test.go` (real `git` against a local repo, catches argv mistakes the fakes cannot; skips when git is missing), `internal/containerlogs/streamer_test.go` (real `sh` through `ExecStreamer` — the same process-boundary rationale; skips when sh is missing), `internal/nixos/recordcommand_test.go` and `rebuildcommand_test.go` (the rebuild unit's completion record script and signal wrapper under a real `/bin/sh`, and the whole unit in the systemd user manager across a `daemon-reload`; skip when `/bin/sh` or the user manager is missing), and `scripts/deadcode` (the real `go` tool over a throwaway module, to prove the check fails on a breach).

**No non-deterministic timing constraints in tests** (backend and frontend alike). A test must never depend on wall-clock timing that only *probably* holds — arbitrary sleeps, waiting a fixed duration for async work, or polling for an effect that might not land. If a test can only be made to pass by waiting-and-hoping, the fault is in the production code: give it a deterministic seam — expose a settled state, signal completion, or accept an injected clock/synchronisation point — so the test asserts the outcome directly instead of racing it.

**An absence assertion needs a positive signal.** A test claiming "X did *not* happen" (no deploy, no notification, no pull) is guaranteed false-green unless the code emits something that proves the decision point was reached — a recorded call list, a settled state, a counter. Assert against that signal, and prove the test can fail: run it against the unfixed build (or temporarily revert the guard) and see it go red.

**Tests must fail for a wrong result.** Assert the specific error (`errors.Is` or the exact message), never just "an error". No assertion-free subtests, and no test that passes on an empty render or an empty result.

**Walk the degenerate states before committing.** Empty input, default values and filters, the error path, multi-digit numbering (`2.10` vs `2.2`) and ranges: cover each that applies with a test.

**Review discipline.** Apply every review suggestion or state why not — never ignore one. The first commit subject describes the whole branch (it becomes the PR title). A review says Ready only with no open finding, after checking whether the new tests could pass for a wrong result, what the change does in degenerate states, and that the PR title matches the whole diff.

## Engineering principles

Priorities for all work in this repo:

- **Test-first**: a new feature starts with tests that specify its behavior (behavior-revealing names like `TestDeployStack_SkipsWhenUnchanged`), then implement until green. Bug fixes start with a failing test reproducing the bug. That test is its own commit, before the source (`make check-test-first`).
- **Readability first**: small files, doc comments on exported symbols, names that reveal behavior. Readable beats clever.
- **Clear responsibilities & encapsulation**: each package/type owns its data — don't pass raw mutable maps/structs around when a type with methods would hide the representation. Delete dead code instead of keeping it "for later"; unused APIs are complexity.
- **Extensibility**: consumer-side interfaces (like `Runner`, `CommitReader`) instead of concrete coupling; keep packages small with one job.
- **Coverage**: every non-trivial package has tests; check `make test` (its coverage total excludes the npm trees `./...` would count) for regressions when touching a package. A package that implements a safety/correctness invariant (e.g. `internal/fsatomic`'s atomic writes) needs its failure paths tested too, not just the happy path.
- **Go conventions**: gofmt/vet clean, sentinel errors (`errors.Is`) instead of matching error strings, `any` instead of `interface{}`, atomic writes (temp file + rename) for persisted state, no magic strings/numbers (hoist a literal to a named constant once it's repeated across files or compared/switched against), never discard an error that matters with `_ = fn()` — log it at minimum, especially for state-persisting calls.
- **English only**: everything that lands in this repo or on a PR is written in English — docs, ADRs, code comments, UI-facing text, commit messages, PR titles and bodies. This holds even when a feature, decision or bug report is dictated in another language; translate it. (Chat/conversation itself can be in any language — only committed and published artifacts must be English.)
- **Comments are terse**: the non-obvious *what* plus the one *why*. Don't narrate the change, restate the code, or repeat rationale that already lives in an ADR — a `// see ADR-00xx` pointer beats a paragraph. A comment that disappears once the value or branch is extracted into a well-named variable or method should be that name instead.
- **Error messages are actionable**: name the exact key, the bad value, and what to set instead (`stacks_base_dir: "/srv/x" is absolute; give a path relative to repo_dir`), not just what went wrong.
- **Commit messages** follow [Conventional Commits 1.0.0](https://www.conventionalcommits.org/en/v1.0.0/): `<type>(<optional scope>): <description>`. The allowed types are exactly `feat`, `fix`, `docs`, `chore`, `refactor`, `test`, `ci` — nothing else (in particular never `build:`).

## Workflow

The reasons and the full wording are in `docs/dev/local-ci.md` ("How a change gets to main").

- **An ADR describes the current decision only.** A change is edited into its ADR, never stacked as an amendment section; git keeps the history. Docs describe the current target state, and what is no longer current is deleted.
- **Releases are bundled weekly**, not cut per merge.
- **Never commit or push to `main`.** Every change starts as a branch in its own git worktree (`.claude/worktrees/<name>/`).
- **Never `cd` into the main checkout.** Compare with `git -C` / `git show main:<path>`, and check `git branch --show-current` immediately before any commit or push.
- **Merging is a separate, explicitly-granted step.** "Open a PR", "commit", "push" authorise the branch, never the merge; permission for one PR never carries to the next. Stop at green CI.
- **Merge style** (once granted): squash with a hand-written Conventional Commit `--subject`/`--body`, then delete the worktree and the local branch right away.
- **PR title and body are checked** (`make check-pr`): Conventional title, a real body, `BREAKING CHANGE:` for `!`, `Root cause:` for a `fix` or flaky test, an image when a UI source changes, the document mapped in `docs/dev/docs-duty.json` or a `Docs-Unchanged: <reason>` line, and under `## Decisions (self)` each item links a doc section the PR changes or says `no spec impact: <reason>`.
- **Every PR is reviewed by a fresh agent, never the author's session**, through the `pr-review` skill with the PR number. It reports; the author fixes and pushes.
- **One PR carries the whole feature**: implementation + tests + its spec/ADR + its UI surface.
- **New ADR only for a real tradeoff**: a rejected alternative or a non-obvious consequence. A mechanical config field is a `docs/user/configuration.md` entry.
- **"Next free" identifiers are a race** (ADR numbers, e2e mask letters): pick against live state (`git fetch`, open branches, open PRs, sibling worktrees) and re-check after merging the base branch in.
- **CI is the source of truth for the heavy layers.** Locally run `go build/vet/test` and `make e2e`; leave the MkDocs build, and on a small host `make e2e-ui`, to CI.

### UI changes

- **Design system is binding** (`docs/dev/ui-design-concept.md`, sections "Tokens", "Components", "Patterns", "Wording"). Every colour, font size, spacing, radius, shadow, duration and z-index in `app.css` comes from a named token (`--fs-*`, `--sp-*`, `--r-*`, `--shadow-*`, `--dur-*`/`--ease-*`, `--z-*`, the colour bridge); a literal is a bug, not a style. A state colour used as text has a `-text` variant that passes 4.5:1 in every theme. New UI reuses a canonical component (`.btn`, `.notice`, `.empty`, `.badge[data-status]`, `.eyebrow`, `iconHTML()`) and adds a variant via `data-*`, never a parallel class. Status and health colours come only from the `[data-status]` / `[data-health]` maps. A new row-level fact answers one of the five operator questions in the design concept, or it goes into the panel. Wording: English, sentence case for sentences and control labels, lowercase mono for machine words, `…` never `...`, one verb per action (glossary). `make ui-tokens` must pass (blocking in CI); a justified exception goes into `scripts/ui-tokens.allow` with a one-line reason on the same line, at most 10 lines.
- Start from a **clickable mockup** when the feature is still a prose idea. The rendered UI gets **eyeballed manually before the e2e test is finalized**: implement and update `UI_SPEC.md`, hand over for the manual look, then write the mask.
- **Never assert what the UI renders by reading CSS.** Look at pixels: a committed snapshot PNG, or `make ui-preview`.
- A UI PR **shows its change as rendered screenshots**: 2–3 cropped 1x images, `pngquant`ed, on a throwaway `assets/pr-<n>-*` branch deleted at merge.

## Don'ts & pointers

- **Scope**: skipper-cd deploys what is in Git, corrects drift from the recorded version, never changes configuration and never deploys anything that is not in Git. The UI visualizes what happened; it is not a control panel: no manual redeploy button, no force-sync, no editing config through the UI. A feature idea that adds a trigger or an editor is out of scope, not a backlog item. The one operator trigger is the retry of a held change (`POST /api/stacks/{stack}/retry`, ADR-0062): one more attempt at what Git already says. The autosync override only gates deploys and is deliberately non-persistent. **Periphery freeze** (docs/dev/architecture.md): the update check, peers, prettylog and icon refresh get bug fixes only (one exception for the update check, named there).
- Never edit or search `vendor/` (committed on purpose; the nix flake depends on it).
- `./skipper` at the repo root is a build artifact — ignore it.
- **`docs/` has exactly two folders**: `docs/user/` (published user and admin docs) and `docs/dev/` (everything for contributors; index in `docs/dev/README.md`). When in doubt, `docs/dev/`. Placement, style and publishing rules: `docs/dev/README.md` ("Where documentation goes").
- Don't duplicate doc content. Read the matching `docs/user/` page when touching `internal/deploy` or `internal/config` and keep it in sync. User docs are terse reference prose and never link to or cite ADRs or `docs/dev/`.
- **Binary assets** (ADR-0052): Playwright baselines (`e2e/ui/__screenshots__`) are Git LFS-tracked, docs screenshots are generated and never committed. Regenerating a baseline or comparing pixels (`RUN_SNAPSHOTS=1`) needs `git-lfs`; a plain `make e2e-ui` works with pointer files. A PR that changes a UI file (`scripts/ui-changed.mjs`) compares pixels in CI by itself.
- Read `docs/dev/autosync-spec.md` and ADR-0016 before touching autosync, the per-stack deploy gate or the queue.
