# Running CI Locally

Status: living reference — recipe doc.

The whole CI pipeline (`.github/workflows/ci.yml` + `docs.yml`) can be run on
your own machine — useful on NixOS, where the tools aren't otherwise on PATH.
The flake's dev shell carries the toolchain; a `Makefile` at the repo root
mirrors each CI job so a green `make ci` predicts a green pipeline.

## Quick start

```sh
nix develop          # drop into the dev shell (Go, Node, linters, Playwright…)
make ci              # run every daemon-free CI job in order
```

Or run a single job:

```sh
make test
make vendor-check
make lint
make govulncheck
make e2e             # stub docker, no daemon
make e2e-ui
make docs
make docker-build    # NOT in `make ci` — see below
```

## The fast local gate

`make check` (`scripts/check.sh`) runs every fast check before a push. Each step prints one `ok` or `FAIL` line, a failing step also its full output, and the run goes on to the next step. It exits 1 when any step failed.

The steps, in order: `gofmt`, `build`, `vet`, `no-sleeps`, `e2e-trace`, `action-pins`, `backup-hook`, `host-colors`, `playwright-pin`, `ci-ui`, `ci-reuse`, `check-gate`, `ui-tokens`, `doc-links`, `docs-sync`, `whatsnew`, `test-first`, `dead-code`, `test`. `build`, `vet` and `test` leave out the Go files in npm's `node_modules`. A failing `gofmt` step lists the files to format. `ui-fmt`, `ui-lint`, `ui-unit` and `e2e-ui-lint` follow only when a commit since `origin/main` or an uncommitted change touches a [UI file](#which-pull-requests-compare-pixels) (a rename counts with its old and its new path); otherwise the run prints one `skip ui` line. The last line names what only CI runs.

`make check-gate` runs the script's self-test (`scripts/check.sh --self-test`) and its tests (`scripts/check.test.mjs`). It is part of `make test` and of the `test` CI job; `scripts/ci-gate-guard.test.mjs` (`make check-ci-reuse`, in the `ui-unit` job) fails if the `test` job drops it.

## Doc link check

`make check-doc-links` (`scripts/check-doc-links.mjs`, part of `make test` and of the `test` CI job) fails on a broken local link in any markdown file git does not ignore, outside `vendor/` and `node_modules/`, and names file, line and link. It runs its own tests first.

- Checked: inline links, images, reference definitions, `href`/`src` attributes, and `https://github.com/polandy/skipper-cd/blob|tree/main/…` URLs. The target must be a file or directory in the repository.
- A `#anchor` on a markdown target must match a heading or an `id`/`name` attribute: MkDocs slugs under `docs/user/` (no `{#id}`, `attr_list` is off), GitHub slugs elsewhere. A line anchor (`#L10`) passes where GitHub renders the link.
- Not checked: other URLs (no network), links in code (spans, fenced and indented blocks) and HTML comments, and the generated `docs/user/assets/screenshots/`.

## Docs sync check

`make check-docs-sync` (`scripts/check-docs-sync.mjs`, part of `make test` and of the `test` CI job) fails when the code and its documents do not name the same things. It runs its own tests first.

| Read from the code | Must be named in | Also fails when the document names one the code lacks |
|---|---|---|
| config keys (`yaml` tags in `internal/config`) | a `docs/user/` page, as a code span or a yaml key | no |
| metrics (`internal/metrics`) | `docs/user/metrics.md` | yes |
| event statuses (`internal/events`) | a `docs/user/` page, as a code span | no |
| HTTP routes under `/api/`, `/webhook`, `/healthz`, `/metrics` (`cmd/skipper`) | `docs/dev/http-api-spec.md` or a `docs/user/` page | yes, for `/api/` paths |
| MCP tools (`internal/mcpserver`) | `docs/user/mcp.md` | yes |
| packages (`cmd/`, `internal/`) | a line under "Packages" in `CLAUDE.md` and in `docs/dev/architecture.md` | yes |
| Go, JS and TS files | (no duty to name them) | yes, in the "Packages" section of `architecture.md` |

It fails too when it reads nothing of one kind from the code, so a changed code pattern cannot turn it green. It compares names only: whether a description is right stays with the review.

## What `make ci` covers

Every CI job **except** `docker-build`, which needs a running Docker daemon
(out of the dev shell's scope). Run it separately once `dockerd` is up:

```sh
make docker-build
```

## Which pull requests compare pixels

A `pull_request` run compares pixels when the pull request changes a UI file or carries the `snapshots` label. Every other run (push to `main` or a `fanin/` ref, tag, `workflow_call`, `workflow_dispatch`) always compares.

`scripts/ui-changed.mjs` is the one list of UI files, shared with `make check`:

- `internal/ui/`, `internal/uitheme/`
- `e2e/ui/`
- `scripts/ci-ui.sh` (the pinned browser image)

The `pixels` step of the `reuse` job, repeated in `full set`, diffs from the merge base of the tested merge commit, so files that only `main` changed do not count; a rename counts with both paths. If the changed files cannot be determined (no merge base, a git error, an empty list, a failed job), the compare runs. The step log says in one line why it runs or does not.

The label still forces the compare on a pull request that changes no UI file. When the compare is due and the `baselines` job does not succeed (a failed or timed-out download), `e2e-ui` fails in its first step: it is never skipped or run without the compare. `make check-gate` tests the script; `scripts/ci-pixels-guard.test.mjs` (`make check-ci-reuse`) fails when `ci.yml` no longer follows it. A change outside these paths that moves a pixel is found by the compare on `main`; add the label to compare on the pull request.

## The full set

`ci.yml` ends in the job `full set`. It is green only when every costly job succeeded on this commit or was not needed. The costly jobs, with their usual duration on a pull request in December 2026:

| Job | Duration |
|---|---|
| `e2e-ui` | 9 to 12 min |
| `nix-flake-check` | 2.5 to 3.5 min |
| `docker-build` | about 1 min |
| `baselines` | under 1 min; only feeds `e2e-ui` |

Every other job is quick. `test` and `e2e` take about 2 min each and stay quick, because they are the first answer to a push.

`full set` runs with `if: always()`: GitHub counts a skipped required check as success, so the job itself must turn red when a costly job did not run. It accepts a skipped job for two reasons only:

- `baselines` on a pull request that changes no UI file and has no `snapshots` label; `full set` compares the files itself;
- `docker-build` and `nix-flake-check` on a push to `main` whose tree is already proven ([below](#what-a-push-to-main-runs)).

A failed, cancelled, missing or otherwise skipped costly job makes it red.

On `fanin/full` and `fanin/train` it also needs every quick job green. GitHub reads the newest check of a name on a commit, so the checks of such a push replace those of the pull request on the same commit. The quick jobs therefore run there too, and none may be skipped, failed or missing.

### Switching the costly jobs to the merge turn

The repository variable `FULL_AT_TURN` decides which runs are light. A light run leaves out the costly jobs, and its `full set` is red. The value must match exactly:

| `FULL_AT_TURN` | Light runs |
|---|---|
| unset, or any other value | none; every run is full |
| `release` | the first attempt on the release pull request |
| `true` | every pull request except a later attempt on the release pull request; the costly jobs run on a push to `fanin/full` or `fanin/train` |

Switch it on in this order:

1. Merge the workflow. Nothing becomes light.
2. Require the check `full set` in the ruleset of `main`. An open pull request without this job gets it by merging `main`.
3. Set the variable.

With the variable set before step 2, a pull request could merge on a light run: GitHub counts the skipped costly checks as success, and nothing would require the red `full set`. That includes Dependabot updates, which merge by themselves once the required checks are green.

Always full, whatever the value: a push to `main` (apart from the [reuse](#what-a-push-to-main-runs)), to `fanin/full` and to `fanin/train`, a `workflow_dispatch`, a call from another workflow (a release tag) and a pull request from a fork, which sees no variables. A full run of a pull request still leaves out `baselines` without a UI change.

- **Merge turn.** The merge queue pushes the pull request's head to `fanin/full`, so the green `full set` lands on that very commit. `fanin/train` takes a commit that holds several pull requests. `docker.yml` builds no image for the two refs.
- **The head must contain `main`.** A push to `fanin/full` tests the head itself, not its merge into `main` as a pull request run does. The merge queue has to bring `main` into the head first; nothing here checks that. A head behind `main` is not reused, so `main` then runs in full after the merge.
- **A label or a reopen after the merge turn** starts a new light run on the same commit, whose red `full set` replaces the green one. It only blocks the merge; re-run the `fanin/full` run of that commit (`gh run rerun <run id>`), because pushing the same commit again starts nothing.
- **Release pull request**: the branch `release-please--branches--main` of this repository, opened by `polandy-release[bot]`. Every merge to `main` rewrites it, so its first attempt is light. The log of `full set` names the command for the rest, `gh run rerun <run id>`. Re-running only the failed job stays red, because the costly jobs are still skipped. A new event, such as a label, starts a new light run.
- **A call** is recognised by `github.workflow_ref`, which names the calling workflow; its event and ref are the caller's.
- **If the decision job (`reuse`) fails**, everything runs.

`scripts/ci-full.mjs` holds the rules. `scripts/ci-full.test.mjs` (`make check-ci-reuse`) plays the job conditions of `ci.yml` for each kind of run above and fails when `full set` could be green or skipped without the costly jobs, or when a new job is named neither quick nor costly.

## What a push to main runs

The `CI` workflow on main runs `reuse`, `test`, `ui-unit`, `baselines`, `e2e-ui` and `full set`, and skips the other eight jobs, when they already passed on the very same tree.

These always run:

- `reuse` decides; its step log says why.
- `test` and `ui-unit` are one real check on every main commit and refresh the Go and npm caches that pull requests read.
- `baselines` and `e2e-ui`: a pull request without UI changes and without the `snapshots` label compares no pixels, so main does.

The others are skipped only if one of two sources proves the tree (`scripts/ci-tree-reuse.mjs`, tests: `make check-ci-reuse`).

The pull request head, if all of this holds:

- exactly one merged pull request into `main` has the pushed commit as its merge commit;
- that commit and the pull request head have the same git tree;
- the pull request head contains the pushed commit's first parent, the previous `main`. A `pull_request` run tests the merge of the head into its base, not the head itself, and only then are the two the same;
- the head has a green `full set`, from one of these runs:
  - without a push of the head to `fanin/full`, the newest `pull_request` run of `ci.yml` on it is successful with every job; only `baselines` may be skipped;
  - with one, the newest such run is successful with every job, none skipped, and every quick job of the newest `pull_request` run is successful. The red `full set` of that light `pull_request` run does not count.

Otherwise the commit pushed to `fanin/train`: the newest push run there whose commit has the same tree is successful with every job, `full set` included, none skipped.

Anything unproven (a direct push whose tree has no such `fanin/train` run, a pending or red run, an API error) is a full run. Only a push to `main` reuses a result; a release tag always runs everything. The ref check for this is shell in the `reuse` job of `ci.yml`; `scripts/ci-reuse-guard.test.mjs` (also `make check-ci-reuse`) runs that step and fails if a tag ref yields `reuse=true`.

One limit: a pull request retargeted to `main` after its run is not detected. That run tested the merge into the old base; if the old base held content that the head lacks, the reused result covers a tree that was never run. Push to the branch after a retarget to get a new run.

The accepted risk: the second run on an identical tree is gone, so a test that fails only sometimes shows less often on `main`. Otherwise that run could only differ through things outside the tree (time, network, runner image, vulnerability database). A vulnerability published between the pull request run and the merge shows on the next pull request, and every release tag still scans.

Which runs share a concurrency group (`scripts/ci-concurrency.test.mjs`, `make check-ci-reuse`):

- A `pull_request` run is grouped by the PR number, so it cancels only an older run of the same pull request.
- Every other run is grouped by its ref. On `fanin/full` and `fanin/train` a newer run cancels the older one; elsewhere it does not. A release tag's run, called from `docker.yml`, has its own group.
- A label on a merged pull request (release-please sets `autorelease: tagged`) still starts a `pull_request` run, whose ref is `refs/heads/main`. It is not in the group of the push to main, so it cannot cancel that run.

No job is conditioned on the state of the pull request. A required check skipped by a condition reports success, and GitHub reads the newest one on the commit, so a label on a closed pull request could turn a red head green for another open one with the same head.

## PR title and body check

`make check-pr` (the `pr-meta` workflow in CI, re-run when the PR is edited) reads the branch's open PR through `gh` and fails unless:

- the title is a Conventional Commit (`feat`, `fix`, `docs`, `chore`, `refactor`, `test`, `ci`);
- the body says what the PR does (at least 20 characters outside HTML comments);
- a `!` title has a `BREAKING CHANGE: …` line in the body;
- a `feat` PR changes the release text (`internal/whatsnew/whatsnew.md`) or has a `Whats-New: none (<reason>)` line ([what's new](whatsnew-spec.md));
- a `fix` PR, and any PR whose title or body calls something flaky or intermittent (`flaky`, `flaked`, `flaking`, `flakiness`, `intermittent`, `intermittently`, not the Nix `flake`; code spans, fenced and indented code blocks excluded), states why it failed: a `Root cause: …` line (also bold) or a `## Root cause` heading with the cause after a colon or below it;
- a change to a shipped UI source (`internal/ui/static/*.css|html|js`, not tests) shows an image in the PR body;
- docs duty: a changed code path listed in `docs/dev/docs-duty.json` (tests excluded) comes with a change to one of its mapped documents, or the PR body has a `Docs-Unchanged: <reason>` line. Add a rule there when a new document starts describing a code area.
- decisions: every top-level list item under a `## Decisions (self)` heading shows where the decision is written down (next section).

Bot PRs (Dependabot, release-please) are exempt. With no PR yet the local target passes; the rules have unit tests in `scripts/check-pr.test.mjs`.

### Decision items

A decision the author took alone is written into a spec, ADR or other document in the same PR. Each item (with its nested lines) needs one of:

- a link or path to a markdown file the PR changes. With a `#anchor`, the text under that heading (subsections included), or the line carrying that `id`, must differ between the merge base and the head; a link to an unchanged section of a changed file fails, and so does a line anchor (`#L5`). A renamed document is compared with its old path;
- `no spec impact: <reason>` with a real reason in place of `<reason>`, outside a code span.

A section without list items must say `None.`. A body without the section passes: the check cannot know about a decision the description leaves out. It reads the linked documents through `gh` (`scripts/decision-items.mjs`).

## Dead-code check

`make check-dead-code` (part of `make test`, `make check` and the `test` CI job) fails on code that only tests, or nothing, still use. Delete it; a test-only helper belongs in a `_test.go` file.

Both checkers are the repo's own and need no dependency beyond `go` and `node`. golangci-lint's `unused` skips exported names, counts a test as a use and does not run in `make test`.

- Go (`scripts/deadcode`): every package-level function, method, type, constant and variable must be reachable from a `main` or an `init`; a `var _` assertion that calls nothing keeps nothing alive. A method whose name any interface in the build declares counts as used with its type. Struct fields are not checked.
- UI (`scripts/check-dead-js.mjs`): every function declaration and top-level binding in `app-*.js` and `sw.js` must be named by a UI script; the `module.exports` block for the unit tests does not count. A function that only names itself, or two that only name each other, count as used. Destructured bindings, later names of one `const a, b`, object members and CSS are not checked.

Code that stays on purpose, such as the pieces of a feature that is not wired up yet, gets a line with a reason: `<package>[.<symbol>] <reason>` in `scripts/deadcode.allow`, `<file>:<name> <reason>` in `scripts/dead-js.allow`. A line that no longer keeps anything fails the check, so the change that wires the code removes it.

## Test-first order check

`make check-test-first` (part of `make test` and `make check`; the `test-first` job of the `pr-meta` workflow in CI) reads the branch's own commits, oldest first, a merge from `main` listing no files. It applies when a commit subject or the PR title is a `feat` or `fix`; other types and docs-only changes pass. It fails unless a commit that changes a test file comes strictly before the first commit that changes a source file.

- **Test file**: `*_test.go`, `*.test.*`, `*.spec.*`, `*.bats`, a name starting `test_`/`test-` or ending `_test`/`-test`, anything below `testdata/`, `test/`, `tests/`, `fixtures/`, `__tests__/` or `e2e/`, and a Go package named `…test` or `…testutil` that only tests import.
- **Neither**: `*.md`, `*.txt`, `*.lock`, `*.sum`, `LICENSE`, anything below `docs/` or `vendor/`.
- **Source**: every other file.

To repair a red run, reorder the branch so the failing test is a commit of its own, and push with `git push --force-with-lease`. An owner waiver is recorded as a `Test-First-Waived: <reason>` line in a commit message of the branch. The check only reads the order; that the test fails without the source is the reviewer's part. Tests: `scripts/check-test-first.test.mjs`.

## Workflow lint

`make lint-workflows` (the `lint-workflows` CI job) runs `actionlint` and `zizmor` (medium severity and up) over `.github/`. Both ship in the dev shell; actions stay pinned by commit SHA (`make check-action-pins`). A finding that is intended is silenced inline with `# zizmor: ignore[<rule>] <reason>`.

## Nix in CI

The `lint-workflows`, `nix-flake-check` and `update-flake-lock` jobs get Nix from one composite action, `.github/actions/setup-nix`. It first waits for the binary cache (`scripts/wait-nix-cache.sh`), then installs Nix with `connect-timeout = 30` and `download-attempts = 5`.

The wait exists because Nix disables a cache for 60 seconds after one failed read of `nix-cache-info` and then builds from source. `download-attempts` repeats a download after a refused connection or a server error, but not after a timeout; against slow answers there are only the longer `connect-timeout` and the wait.

A red step saying `the Nix binary cache https://cache.nixos.org does not answer` means eight tries (at most 15 s each, 10 s apart, about 3 minutes) all failed and Nix was not started. It is an outage between the runner and the cache, not a fault of the change.

Jobs that only fetch tools run `nix shell --max-jobs 0`, which forbids local builds: a tool the cache does not deliver fails the step with `local builds are disabled (max-jobs = 0)` instead of compiling stdenv. The setting is on the command, not in the action, because `nix flake check` has to build this repository's package.

`make check-action-pins` (`scripts/check-nix-setup.mjs`, tests included) fails when a job runs Nix or a `DeterminateSystems/` action before the shared step, installs Nix with an installer action, or has a line that runs `nix shell`, `nix run` (also with options before the subcommand) or `nix-shell` without `--max-jobs 0` on that line. It reads every line under `jobs:` in `.github/workflows/` except comments and `name:` lines, so an `env:` value containing `nix ` counts too. Nix called from inside a script or make target is not seen.

## Dependency updates

Dependabot (`.github/dependabot.yml`) watches Go modules, Actions (in workflows and in the composite actions under `.github/actions/`), the Dockerfile and the three npm/pip trees weekly, with a 7-day cooldown. Patch and minor updates arrive as one grouped PR per ecosystem and auto-merge on green CI; a major update is its own PR and stays open for review. `@playwright/test` is excluded because it is pinned together with the browser image (`make check-playwright-pin`).

## How the dev shell matches CI

- **Go** is pinned to go.mod's minor, i.e. what CI's `setup-go`
  installs from `go-version-file`. This matters: a newer toolchain makes
  `govulncheck` flag stdlib CVEs that CI (on the pinned minor) does not. The
  nix *build* (`packages.default`) tracks `pkgs.go` separately and is unchanged.
- **Playwright** uses the NixOS-patched browser from `pkgs.playwright-driver`
  via `PLAYWRIGHT_BROWSERS_PATH`, version-matched to `@playwright/test` in
  `e2e/ui` (`make check-playwright-pin` checks the pins agree). So
  `make e2e-ui` runs `npm ci` but **not** `playwright install` — the JS runner
  comes from npm, the browser from nix.
- **mkdocs**: nixpkgs may track a newer Material than
  `docs/user/requirements.txt` pins. Close enough for a local strict-build
  pre-check; **CI remains the source of truth** for the published site.
- **vendor-check** scopes its `git diff` to `go.mod`, `go.sum`, and `vendor/`
  (CI runs it on a clean checkout), so it still passes with unrelated
  uncommitted edits while you work.

## How a change gets to main

How a change gets from an idea to `main`. These rules exist because several sessions may work this repo in parallel.

- **An ADR describes the current decision only.** A change is edited into its ADR, never stacked as an amendment section; git keeps the history. Docs describe the current target state, and what is no longer current is deleted.
- **Releases are bundled weekly**, not cut per merge.

- **A `feat` or `fix` commits its failing test first**, on its own ("Test-first order check" above).
- **Never commit or push to `main`.** Every change starts as a branch in **its own git worktree** (`.claude/worktrees/<name>/`) — a shared checkout gets its branch swapped underneath a concurrent session, mixing two features' uncommitted work. Push the branch, open a PR, let CI run.
- **The shell's working directory is the real hazard**, not intent: one `cd` into the main checkout persists for every later command, so a later `git commit && git push` silently lands there. Compare against main with `git -C` / `git show main:<path>` instead of `cd`, and check `git branch --show-current` immediately before any commit or push.
- **Merging is a separate, explicitly-granted step.** "Open a PR", "commit", "push" authorise the branch — never the merge. Green CI is the default stopping point: stop there and wait. Permission to merge one PR never carries to the next.
- **Merge style** (once granted): squash with a hand-written Conventional Commit `--subject`/`--body`, not the auto-generated message. Then delete the worktree and the local branch right away (`git worktree remove …` → `git branch -D …`; `-d` refuses a squash-merged branch), as part of the merge — not a later cleanup round.
- **PR title and body are checked** by the `pr-meta` workflow (`make check-pr`, rules in "PR title and body check" above): Conventional title, a real body, `BREAKING CHANGE:` for `!`, a `Root cause:` for a fix or a flaky test, the release text or `Whats-New: none (<reason>)` for a `feat`, an image when a UI source changes, the mapped document (`docs/dev/docs-duty.json`) changes with its code path or the body carries `Docs-Unchanged: <reason>`, and each `## Decisions (self)` item points at a changed doc section or says `no spec impact: <reason>`.
- **Every PR is reviewed by a fresh agent, never the author's session**: the `pr-review` skill (`.claude/skills/pr-review/`) runs in a forked context (`context: fork`) that sees `CLAUDE.md` and the PR, not the author's conversation, and hunts for real findings rather than rubber-stamping. Invoke it with the PR number; it reports findings and posts the verdict but never edits the branch — the author fixes and pushes.
- **One PR carries the whole feature**: implementation + tests + its spec/ADR + its UI surface. Don't merge a spec- or ADR-only PR ahead of the code (a decision documented on `main` with nothing running behind it drifts), and don't defer the UI to a follow-up.
- **New ADR only for a real tradeoff** — an alternative that was considered and rejected, or a non-obvious consequence a future reader needs. A purely additive, mechanical config field is a `docs/user/configuration.md` entry plus a code comment, not an ADR.
- **"Next free" identifiers are a race**: ADR numbers (`docs/dev/adr/NNNN-*.md`) and e2e mask letters (`e2e/ui/tests/uX-*.spec.ts` + its `UXn` test IDs + the `docs/dev/e2e-tests.md` section) can be claimed by two open branches at once. Pick against live state — `git fetch` plus open branches, open PRs, and sibling worktrees — and re-check after merging the base branch in, because a PR that sat open can have its number taken.
- **CI is the source of truth for the heavy layers.** Always verify the cheap ones locally (`go build/vet/test`, the Go-level `make e2e`), then push. The strict MkDocs build belongs to CI — don't run it locally. `make e2e-ui` is worth running locally on a machine with the headroom for it (an Apple-silicon laptop); on a small or shared host, skip it and let the `e2e-ui` job report. Pixel comparisons (`RUN_SNAPSHOTS=1`) still need the pinned container to match CI's rendering.

### UI changes

- Start from a **clickable mockup** built with the app's own tokens (`internal/ui/static/app.css`) when the feature is still a prose idea — the feel of an interaction can't be reviewed from a description.
- The rendered UI gets **eyeballed manually before the e2e test is finalized**, so a layout still in flux doesn't get locked into assertions and snapshots. Implement + update `UI_SPEC.md` → hand over for the manual look → then write the mask.
- **Never assert what the UI renders by reading CSS.** Specificity reasoning misses per-property cascade and pseudo-element budgets. Look at pixels: a committed snapshot PNG, or `make ui-preview`.
- A UI PR **shows its change as rendered screenshots**, not prose. Keep them cheap so the repo doesn't grow: 1x (not 2x), `pngquant`ed (~45 KB), 2–3 images cropped to what changed, hosted on a throwaway `assets/pr-<n>-*` branch that is deleted at merge.
