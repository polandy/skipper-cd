#!/usr/bin/env bash
# The fast local gate: one ok/FAIL line per step (docs/dev/local-ci.md, "The fast local gate").
set -euo pipefail

cd "$(dirname "$0")/.."

tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
failed=0

# step <name> <command…>: run it quietly; print its output only when it fails.
step() {
	local name=$1
	shift
	if "$@" >"$tmp" 2>&1; then
		printf 'ok   %s\n' "$name"
	else
		printf 'FAIL %s\n' "$name"
		cat "$tmp"
		failed=1
	fi
}

# gofmt -l exits 0 on unformatted files, so the list itself is the result.
gofmt_clean() {
	local files
	files=$(gofmt -l cmd internal scripts e2e) || return
	[[ -z $files ]] || {
		printf 'not formatted, run gofmt -w on:\n%s\n' "$files"
		return 1
	}
}

# `./...` would also pick up .go files in npm's node_modules (GO_PKGS in the Makefile).
go_pkgs() {
	local list pkgs
	list=$(go list ./...) || return
	mapfile -t pkgs < <(grep -v /node_modules/ <<<"$list")
	go "$1" "${pkgs[@]}"
}

ui_changed() {
	local paths answer
	paths=$(git diff --name-only --no-renames origin/main...HEAD && git status --porcelain) || {
		echo "$0: cannot list changed files; run git fetch origin" >&2
		exit 1
	}
	answer=$(node scripts/ui-changed.mjs match <<<"$paths") && [[ $answer == @(ui|none) ]] || {
		echo "$0: cannot tell whether a UI file changed; run node scripts/ui-changed.mjs match" >&2
		exit 1
	}
	[[ $answer == ui ]]
}

run_checks() {
	local target
	step gofmt gofmt_clean
	step build go_pkgs build
	step vet go_pkgs vet
	step no-sleeps make -s check-no-sleeps
	step e2e-trace make -s check-e2e-trace
	step action-pins make -s check-action-pins
	step backup-hook make -s check-backup-hook
	step host-colors make -s check-host-colors
	step playwright-pin make -s check-playwright-pin
	step ci-ui make -s check-ci-ui
	step ci-reuse make -s check-ci-reuse
	step check-gate make -s check-gate
	step ui-tokens make -s ui-tokens
	step doc-links make -s check-doc-links
	step docs-sync make -s check-docs-sync
	step whatsnew make -s check-whatsnew
	step test-first make -s check-test-first
	step dead-code make -s check-dead-code
	step test go_pkgs test
	if ui_changed; then
		for target in ui-fmt ui-lint ui-unit e2e-ui-lint; do
			step "$target" make -s "$target"
		done
	else
		echo 'skip ui (no UI file changed)'
	fi
	echo 'CI only: golangci-lint, govulncheck, CodeQL (Analyze), go test -race, vendor-check, lint-workflows, nix flake check, e2e, e2e-ui, pixel compare, check-baselines, ui-preview-smoke, docker-build, docs, check-pr'
	return "$failed"
}

self_test() {
	local want got
	out=$(mktemp) # global: the EXIT trap reads it
	trap 'rm -f "$tmp" "$out"' EXIT
	# Not a command substitution: a subshell would lose `failed`.
	{
		step a true
		step b sh -c 'echo boom; exit 3'
	} >"$out"
	want=$'ok   a\nFAIL b\nboom'
	got=$(cat "$out")
	if [[ $got != "$want" || $failed != 1 ]]; then
		printf 'self-test: step is broken, fix it in %s\nexpected (failed=1):\n%s\ngot (failed=%s):\n%s\n' \
			"$0" "$want" "$failed" "$got"
		exit 1
	fi
	echo 'check self-test: OK'
}

case ${1-} in
--self-test) self_test ;;
'') run_checks ;;
*)
	echo "usage: $0 [--self-test]" >&2
	exit 2
	;;
esac
