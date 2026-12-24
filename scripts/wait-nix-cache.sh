#!/usr/bin/env sh
# Wait until the Nix binary cache answers: Nix drops a cache after one slow read and builds from source.
set -eu

cache=https://cache.nixos.org
attempts=8
pause=10

attempt=1
until curl --fail --silent --show-error --connect-timeout 10 --max-time 15 --output /dev/null "$cache/nix-cache-info"; do
	if [ "$attempt" -ge "$attempts" ]; then
		echo "::error::the Nix binary cache $cache does not answer ($attempts attempts); Nix was not started"
		exit 1
	fi
	attempt=$((attempt + 1))
	sleep "$pause"
done
