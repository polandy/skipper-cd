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

## What `make ci` covers

Every CI job **except** `docker-build`, which needs a running Docker daemon
(out of the dev shell's scope). Run it separately once `dockerd` is up:

```sh
make docker-build
```

## PR title and body check

`make check-pr` (the `pr-meta` workflow in CI, re-run when the PR is edited) reads the branch's open PR through `gh` and fails unless:

- the title is a Conventional Commit (`feat`, `fix`, `docs`, `chore`, `refactor`, `test`, `ci`);
- the body says what the PR does (at least 20 characters outside HTML comments);
- a `!` title has a `BREAKING CHANGE: …` line in the body;
- a change to a shipped UI source (`internal/ui/static/*.css|html|js`, not tests) shows an image in the PR body;
- docs duty: a changed code path listed in `docs/dev/docs-duty.json` (tests excluded) comes with a change to one of its mapped documents, or the PR body has a `Docs-Unchanged: <reason>` line. Add a rule there when a new document starts describing a code area.

Bot PRs (Dependabot, release-please) are exempt. With no PR yet the local target passes; the rules have unit tests in `scripts/check-pr.test.mjs`.

## Workflow lint

`make lint-workflows` (the `lint-workflows` CI job) runs `actionlint` and `zizmor` (medium severity and up) over `.github/`. Both ship in the dev shell; actions stay pinned by commit SHA (`make check-action-pins`). A finding that is intended is silenced inline with `# zizmor: ignore[<rule>] <reason>`.

## Dependency updates

Dependabot (`.github/dependabot.yml`) watches Go modules, Actions, the Dockerfile and the three npm/pip trees weekly, with a 7-day cooldown. Patch and minor updates arrive as one grouped PR per ecosystem and auto-merge on green CI; a major update is its own PR and stays open for review. `@playwright/test` is excluded because it is pinned together with the browser image (`make check-playwright-pin`).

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
