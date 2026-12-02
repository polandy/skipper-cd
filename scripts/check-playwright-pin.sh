#!/usr/bin/env sh
# Fail if the Playwright version drifts apart across the places that pin it; drift shows only as a pixel diff.
# The flake's driver version is not a literal, so the comment next to it is what gets compared.
# Local runs compare behaviour, not pixels (docs/dev/e2e-tests.md §5), so drift matters most in CI.
set -eu

cd "$(dirname "$0")/.."

fail=0
expected=''

# report <file> <version> flags a pin that disagrees with the first one seen.
report() {
	printf '  %-40s %s\n' "$1" "$2"
	if [ -z "$expected" ]; then
		expected="$2"
	elif [ "$2" != "$expected" ]; then
		fail=1
	fi
	if [ -z "$2" ]; then
		fail=1
	fi
}

echo 'Playwright version pins:'
report .github/workflows/ci.yml \
	"$(sed -n 's|.*mcr\.microsoft\.com/playwright:v\([0-9][0-9.]*\)-.*|\1|p' .github/workflows/ci.yml | head -1)"
report .github/workflows/docs.yml \
	"$(sed -n 's|.*mcr\.microsoft\.com/playwright:v\([0-9][0-9.]*\)-.*|\1|p' .github/workflows/docs.yml | head -1)"
report e2e/ui/package.json \
	"$(sed -n 's|.*"@playwright/test": *"\([0-9][0-9.]*\)".*|\1|p' e2e/ui/package.json | head -1)"
report e2e/ui/package-lock.json \
	"$(sed -n '/"node_modules\/@playwright\/test"/,/}/s|.*"version": *"\([0-9][0-9.]*\)".*|\1|p' e2e/ui/package-lock.json | head -1)"
report flake.nix \
	"$(sed -n 's|.*@playwright/test \([0-9][0-9.]*\).*|\1|p' flake.nix | head -1)"

if [ "$fail" -ne 0 ]; then
	echo
	echo 'ERROR: the Playwright pins above are not all the same version.'
	echo 'Set every one of them to the same value — an empty column means the'
	echo 'pin was not found where this check looks, so the pattern moved too.'
	exit 1
fi

echo "OK: all pinned to ${expected}."
