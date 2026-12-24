#!/bin/sh
# pre_deploy hook: back up a database or a volume before an update; a non-zero exit stops the update.
#   pre-deploy-backup.sh postgres <container> <db-user> <database> <backup-dir>
#   pre-deploy-backup.sh volume <volume> <backup-dir>
# BACKUP_TIMEOUT (seconds, default 240) bounds the dump inside the container,
# BACKUP_MIN_BYTES (default 1024) is the smallest dump accepted as real.
set -eu
umask 077

fail() {
	echo "backup: $*" >&2
	exit 1
}

# Set but empty: this deploy changes no image.
if [ -z "${SKIPPER_UPDATE_LEVEL-unknown}" ]; then
	echo "backup: no image change, skipped"
	exit 0
fi

kind=${1:-}
limit=${BACKUP_TIMEOUT:-240}
case "$kind:$#" in
postgres:5)
	source=$2 user=$3 database=$4 dir=$5 ext=sql item=$2-$4
	found=$(docker ps -aq --filter "name=^/$source\$")
	;;
volume:3)
	source=$2 dir=$3 ext=tar item=$2
	found=$(docker volume ls -q --filter "name=^$source\$")
	;;
*) fail "usage: pre-deploy-backup.sh postgres <container> <db-user> <database> <backup-dir> | volume <volume> <backup-dir>" ;;
esac

# The hook runs in the stack's project directory; -ef also matches it through a symlink.
deployed() {
	dirs=$(docker ps -a --format '{{.Label "com.docker.compose.project.working_dir"}}') || fail "listing containers failed"
	while IFS= read -r project; do
		[ "$project" -ef . ] && return 0
	done <<EOF
$dirs
EOF
	return 1
}

if [ -z "$found" ]; then
	! deployed || fail "$kind $source not found although this stack has containers; give its full name"
	echo "backup: $kind $source does not exist yet, nothing to back up"
	exit 0
fi

# The timeout runs inside the container: killing the docker client does not stop a process in there.
dump() {
	case "$kind" in
	postgres) docker exec "$source" timeout "$limit" pg_dump -U "$user" -d "$database" ;;
	volume) docker run --rm --init -v "$source:/data:ro" alpine:3 timeout "$limit" tar -C /data -cf - . ;;
	esac
}

target=$dir/${SKIPPER_STACK:?}-$item-$(date +%Y%m%d-%H%M%S).$ext
# A fixed name: what a killed run leaves behind is overwritten by the next one.
partial=$dir/.$SKIPPER_STACK-$item.$ext.partial
trap 'rm -f "$partial" "$partial.gz"' EXIT

dump >"$partial" || fail "dumping $kind $source failed"
size=$(wc -c <"$partial")
[ "$size" -ge "${BACKUP_MIN_BYTES:-1024}" ] || fail "the dump of $source has only $((size)) bytes"
gzip -f "$partial"
mv "$partial.gz" "$target.gz"
echo "backup: wrote $target.gz"
