#!/usr/bin/env bash
# The pinned Playwright container of the UI jobs, loaded from the CI cache (docs/dev/e2e-tests.md §7).
set -euo pipefail

# The one place the image is pinned (make check-playwright-pin).
IMAGE=mcr.microsoft.com/playwright:v1.65.2-noble

usage() {
	echo 'usage: scripts/ci-ui.sh image | load <archive> | run <dir> <command...>' >&2
	exit 2
}

case "${1:-}" in
image)
	echo "$IMAGE"
	;;
load)
	[ $# -eq 2 ] || usage
	archive=$2
	if [ -s "$archive" ]; then
		docker load -i "$archive"
		if docker image inspect "$IMAGE" >/dev/null 2>&1; then exit 0; fi
	fi
	docker pull "$IMAGE"
	docker save -o "$archive" "$IMAGE"
	;;
run)
	[ $# -ge 3 ] || usage
	dir=$2
	shift 2
	root=$(cd "$(dirname "$0")/.." && pwd)
	# The suite builds skipper in the container, which has no Go of its own.
	goroot=$(go env GOROOT)
	# --pull never: a missing image fails here instead of reaching the registry.
	exec docker run --rm --init --pull never --user "$(id -u):$(id -g)" \
		-e HOME=/tmp -e CI -e RUN_SNAPSHOTS -e SKIPPER_E2E_BIN \
		-v "$goroot:/usr/local/go:ro" -e "PATH=/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin" \
		-v "$root:/work" -w "/work/$dir" "$IMAGE" "$@"
	;;
*)
	usage
	;;
esac
