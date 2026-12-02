#!/usr/bin/env sh
# Fail if the visual-snapshot baselines are not real PNGs, i.e. the LFS artifact hand-off broke (ADR-0052).
# A pointer reads like a broken test and an empty dir passes vacuously.
set -eu

cd "$(dirname "$0")/.."

dir=e2e/ui/__screenshots__

if [ ! -d "$dir" ]; then
	echo "ERROR: $dir does not exist — the baselines were never checked out."
	exit 1
fi

count=$(find "$dir" -name '*.png' | wc -l)
if [ "$count" -eq 0 ]; then
	echo "ERROR: no baseline PNGs under $dir."
	echo 'In CI this means the ui-baselines artifact was empty or unpacked'
	echo 'elsewhere; pixel compares would silently have nothing to compare.'
	exit 1
fi

# The first line, not the size, tells a pointer from a PNG.
pointers=$(find "$dir" -name '*.png' -exec grep -l '^version https://git-lfs\.github\.com/spec/' {} + 2>/dev/null || true)
if [ -n "$pointers" ]; then
	echo 'ERROR: these baselines are still git-lfs pointer files, not PNGs:'
	echo "$pointers" | sed 's/^/  /'
	echo
	echo 'In CI: the ui-baselines artifact did not overwrite them (check the'
	echo 'baselines job and the download-artifact path).'
	echo 'Locally: git-lfs is not installed or its filter is not configured —'
	echo 'install it, then `git lfs pull`.'
	exit 1
fi

echo "OK: $count baseline PNGs, none of them pointers."
