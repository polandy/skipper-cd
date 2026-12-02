#!/usr/bin/env sh
# Fail if a fixed wait creeps back into the Playwright suite. The fix is a signal to assert on (see data-announce-ready).
set -eu

cd "$(dirname "$0")/.."

# Playwright's own type declarations mention waitForTimeout.
hits=$(grep -rn 'waitForTimeout' e2e/ui --include='*.ts' --exclude-dir=node_modules || true)
if [ -n "$hits" ]; then
	echo 'ERROR: fixed waits found in the e2e suite:'
	echo "$hits" | sed 's/^/  /'
	echo
	echo 'Assert on a condition instead. If nothing observable exists to await,'
	echo 'publish it from the UI (e.g. a data- attribute reflecting the state)'
	echo 'and assert on that — a timeout only hides the missing signal.'
	exit 1
fi

echo 'OK: no fixed waits in the e2e suite.'
