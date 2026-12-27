# Local mirror of the CI pipeline; run inside `nix develop`. Each target maps 1:1 to a CI job.
.PHONY: ci build lint-workflows vet fmt test vendor-check ui-unit ui-fmt ui-lint e2e e2e-ui lint govulncheck docs docker-build ui-preview ui-preview-smoke docs-screenshots check-host-colors check-playwright-pin check-baselines check-no-sleeps check-action-pins check-backup-hook check-e2e-trace check-pr e2e-ui-lint ui-icons ui-tokens check-ci-reuse check-test-first check-dead-code check check-gate check-doc-links check-ci-ui check-docs-sync check-whatsnew notes-eval

# Everything CI runs that needs no docker daemon.
ci: test vendor-check check-action-pins check-backup-hook lint-workflows ui-fmt ui-lint ui-unit check-host-colors check-playwright-pin check-ci-ui check-no-sleeps check-e2e-trace check-ci-reuse ui-tokens check-pr e2e-ui-lint lint govulncheck e2e docs e2e-ui ui-preview-smoke

## --- check (not a CI job) --------------------------------------------------
# Every fast check, one ok/FAIL line each. See docs/dev/local-ci.md.
check:
	@scripts/check.sh

## --- test job -------------------------------------------------------------
# `./...` would also pick up stray .go files in npm's node_modules and skew coverage.
GO_PKGS = $$(go list ./... | grep -v /node_modules/)

build:
	go build $(GO_PKGS)

vet:
	go vet $(GO_PKGS)

fmt:
	test -z "$$(gofmt -l cmd internal scripts)"

test: build vet fmt check-doc-links check-docs-sync check-test-first check-ci-ui check-gate check-dead-code
	go test $(GO_PKGS) -race -coverprofile=coverage.out
	go tool cover -func=coverage.out | tail -1

# vendorHash = null needs vendor/ in sync; the scoped diff tolerates unrelated uncommitted edits.
vendor-check:
	go mod tidy
	go mod vendor
	git diff --exit-code -- go.mod go.sum vendor/

# Part of `test`; CI's test job calls it on its own.
check-doc-links:
	@node --test scripts/check-doc-links.test.mjs
	@node scripts/check-doc-links.mjs

## --- check-dead-code (part of the test job) -------------------------------
# Go and UI names only tests still use; the Go checker's own tests run with `go test`.
check-dead-code:
	@node --test scripts/check-dead-js.test.mjs
	@node scripts/check-dead-js.mjs
	@go run ./scripts/deadcode

# Part of `test`; CI's test job calls it on its own.
check-docs-sync:
	@node --test scripts/check-docs-sync.test.mjs
	@node scripts/check-docs-sync.mjs

## --- check-whatsnew (part of the test job) --------------------------------
# The release text rules, with released sections frozen against origin/main. CI's `go test ./...` runs all but that.
check-whatsnew:
	go test -count=1 ./internal/whatsnew -args -base=origin/main

## --- check-gate (part of the test job) ------------------------------------
# The self-test and tests of scripts/check.sh.
check-gate:
	@scripts/check.sh --self-test
	@node --test scripts/check.test.mjs scripts/ui-changed.test.mjs

## --- ui-unit job ----------------------------------------------------------
# Coverage floors sit just under the measured totals; raise them as coverage grows.
UI_UNIT_TESTS := internal/ui/static/app-helpers.test.js internal/ui/static/app-render.test.js internal/ui/static/app-contrast.test.js e2e/ui/fixtures/tempdirs.test.ts e2e/ui/fixtures/procgroup.test.ts e2e/ui/fixtures/launchretry.test.ts
UI_COVERAGE_FLOORS := --test-coverage-lines=98 --test-coverage-branches=92 --test-coverage-functions=99
ui-unit:
	node --test --experimental-test-coverage --test-coverage-exclude='**/*.test.*' $(UI_COVERAGE_FLOORS) $(UI_UNIT_TESTS)

# Dev-only, never shipped in the binary (ADR-0035); app.css keeps its hand-tuned style.
ui-fmt:
	cd internal/ui/static && npm ci && npm run fmt:check

ui-lint:
	cd internal/ui/static && npm ci && npm run lint

## --- e2e job --------------------------------------------------------------
e2e:
	test -z "$$(gofmt -l e2e)"
	go vet -tags e2e ./e2e
	go test -tags e2e -v -count=1 ./e2e

## --- e2e-ui job -----------------------------------------------------------
# Browsers come from the dev shell (PLAYWRIGHT_BROWSERS_PATH), so no `playwright install`.
e2e-ui:
	cd e2e/ui && npm ci && npx playwright test

## --- lint job -------------------------------------------------------------
lint:
	golangci-lint run ./...

## --- govulncheck job ------------------------------------------------------
govulncheck:
	govulncheck $(GO_PKGS)

## --- docs job -------------------------------------------------------------
docs:
	mkdocs build --strict

## --- docker-build job -----------------------------------------------------
# Needs a docker daemon, so not part of `make ci`.
docker-build:
	docker build -t skipper-cd:ci .
	trivy image --scanners vuln --severity CRITICAL,HIGH --ignore-unfixed --exit-code 1 skipper-cd:ci

## --- docs screenshots (rendered, never committed) -------------------------
# Needs the Playwright browsers; set PW_CHROMIUM_EXECUTABLE where the bundled Chromium cannot run.
docs-screenshots:
	V=$$(git describe --tags --abbrev=0 2>/dev/null | sed 's/^v//'); \
	CGO_ENABLED=0 go build -buildvcs=false \
	  -ldflags "-X main.version=$${V:-0.0.0} -X main.commit=$$(git rev-parse --short HEAD)" \
	  -o e2e/ui/.docs-shot-bin ./cmd/skipper
	cd e2e/ui && SKIPPER_E2E_BIN=$(CURDIR)/e2e/ui/.docs-shot-bin \
	  npx playwright test --config screenshots/shots.config.ts

## --- ui-preview (not a CI job) --------------------------------------------
# PORT=… overrides the default 3000. See docs/dev/ui-preview.md.
ui-preview:
	node scripts/ui-preview.mjs

# A leaked temp dir in the fresh TMPDIR fails the run instead of filling /tmp.
ui-preview-smoke:
	@d=$$(mktemp -d) && trap 'rm -rf "$$d"' EXIT; \
	TMPDIR=$$d node scripts/ui-preview.mjs --smoke || exit 1; \
	test -z "$$(ls -A "$$d")" || { echo "ui-preview left temp files:"; ls -A "$$d"; exit 1; }

## --- ui-icons (not a CI job) ----------------------------------------------
# Run after redrawing the mark; needs rsvg-convert.
ICONS := internal/ui/static/icons
ui-icons:
	rsvg-convert -w 512 -h 512 internal/ui/static/pwa-icon.svg -o $(ICONS)/icon-512.png
	rsvg-convert -w 192 -h 192 internal/ui/static/pwa-icon.svg -o $(ICONS)/icon-192.png
	rsvg-convert -w 180 -h 180 internal/ui/static/pwa-icon.svg -o $(ICONS)/apple-touch-icon.png
	rsvg-convert -w 512 -h 512 internal/ui/static/pwa-icon-maskable.svg -o $(ICONS)/icon-maskable-512.png

## --- check-host-colors (part of the ui-unit job) --------------------------
# The --host-N palette in app.css is hand-pasted generator output; nothing else checks they match.
HOST_COLOR_TOKEN := --host-[0-9]+:\#[0-9a-fA-F]{6}

check-host-colors:
	@gen=$$(mktemp) && com=$$(mktemp) && trap 'rm -f "$$gen" "$$com"' EXIT; \
	node scripts/gen-host-colors.mjs | grep -oE -- '$(HOST_COLOR_TOKEN)' > "$$gen"; \
	grep -oE -- '$(HOST_COLOR_TOKEN)' internal/ui/static/app.css > "$$com"; \
	diff "$$gen" "$$com"

## --- check-playwright-pin (part of the ui-unit job) ------------------------
# Container/npm drift shows up as a pixel diff rather than an error.
check-playwright-pin:
	@scripts/check-playwright-pin.sh

## --- check-ci-ui (part of the ui-unit job) ---------------------------------
# The image script and the pin check, against a stub docker.
check-ci-ui:
	@node --test scripts/ci-ui.test.mjs

## --- check-baselines (part of the e2e-ui job) -----------------------------
# Baselines must be real PNGs, not git-lfs pointers. Not in `make ci`: a local e2e-ui skips pixel compares.
check-baselines:
	@scripts/check-baselines.sh

## --- check-action-pins (part of the test job) ----------------------------
# Actions by commit SHA, Dockerfile base images by digest (a tag can be moved).
# Every job that runs Nix goes through .github/actions/setup-nix.
check-action-pins:
	@scripts/check-action-pins.sh
	@node --test scripts/check-nix-setup.test.mjs
	@node scripts/check-nix-setup.mjs

## --- check-backup-hook (part of the test job) ----------------------------
# The documented backup hook must fail on a bad dump.
check-backup-hook:
	@scripts/check-backup-hook.sh

## --- lint-workflows (own CI job) ------------------------------------------
# actionlint for syntax and shell, zizmor for workflow security (medium and up).
lint-workflows:
	actionlint
	zizmor --offline --min-severity medium .github

## --- check-no-sleeps (part of the ui-unit job) ----------------------------
# A fixed wait flakes on a loaded runner and hides that the UI publishes no state to assert on.
check-no-sleeps:
	@scripts/check-no-sleeps.sh

## --- check-e2e-trace (part of the ui-unit job) -----------------------------
# Every test ID in the suite is specified in docs/dev/e2e-tests.md and used once.
check-e2e-trace:
	@node scripts/check-e2e-trace.mjs

## --- check-ci-reuse (part of the ui-unit job) ------------------------------
# Which jobs a run may skip; a wrong skip would merge or leave unchecked code.
check-ci-reuse:
	@node --test scripts/ci-tree-reuse.test.mjs scripts/ci-reuse-guard.test.mjs scripts/ci-gate-guard.test.mjs scripts/ci-pixels-guard.test.mjs scripts/ci-concurrency.test.mjs scripts/ci-full.test.mjs

## --- check-test-first (part of the test target, the pr-meta workflow in CI) -
# Self-test first, then the commits of this branch.
check-test-first:
	@node --test scripts/check-test-first.test.mjs
	@node scripts/check-test-first.mjs

## --- ui-tokens (own CI job, blocking) -----------------------
# Self-test must pass; the report itself never fails the build yet.
ui-tokens:
	@scripts/check-ui-tokens.sh --self-test
	@scripts/check-ui-tokens.sh

## --- check-pr (the pr-meta workflow) --------------------------------------
# Unit tests of the rules, then the open PR of this branch (skipped while there is none).
check-pr:
	@node --test scripts/check-pr.test.mjs
	@node scripts/check-pr.mjs

## --- notes-eval (not a CI job) ---------------------------------------------
# Asks a real model: make notes-eval URL=http://model-host:11434 MODEL=name [ARGS="-runs 3"].
notes-eval:
	go run ./cmd/skipper-noteseval -url "$(URL)" -model "$(MODEL)" $(ARGS)

## --- e2e-ui-lint (part of the ui-unit job) ---------------------------------
# For no-floating-promises: a missing `await` on an assertion passes vacuously. Not Prettier-formatted.
e2e-ui-lint:
	cd e2e/ui && npm ci && npm run lint
