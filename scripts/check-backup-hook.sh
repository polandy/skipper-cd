#!/usr/bin/env sh
# Runs the documented backup hook against a fake docker: a bad dump must fail and leave no archive.
set -eu

cd "$(dirname "$0")/.."

script=$PWD/docs/user/assets/pre-deploy-backup.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/bin" "$work/project" "$work/other"
ln -s "$work/project" "$work/link"
head -c 5000 /dev/zero | tr '\0' x >"$work/dump"
cat >"$work/bin/docker" <<'EOF'
#!/bin/sh
echo "$*" >>"$FAKE_LOG"
case "$1 $2" in
'ps -aq' | 'volume ls')
	[ "$FAKE_MODE" = down ] && exit 1
	case "$FAKE_MODE" in missing* | fresh | unlisted) ;; *) echo found ;; esac
	;;
'ps -a')
	# A container without the compose label prints an empty line.
	echo
	echo "$FAKE_WORK/other"
	case "$FAKE_MODE" in
	missing) echo "$FAKE_WORK/project" ;;
	missing-linked) echo "$FAKE_WORK/link" ;;
	unlisted) exit 1 ;;
	esac
	;;
'exec '* | 'run '*)
	[ "$FAKE_MODE" = small ] && { echo tiny; exit 0; }
	cat "$FAKE_WORK/dump"
	[ "$FAKE_MODE" = broken ] && exit 1
	exit 0
	;;
*) exit 64 ;;
esac
EOF
chmod +x "$work/bin/docker"

# check <name> <docker mode> <update level> <want exit> <want archive glob or ''> <want docker calls> <script args...>
check() {
	name=$1 mode=$2 level=$3 want_exit=$4 want_archive=$5 want_calls=$6
	shift 6
	rm -rf "$work/out" && mkdir "$work/out" && : >"$work/log"
	got_exit=0
	(
		cd "$work/project"
		PATH="$work/bin:$PATH" FAKE_WORK="$work" FAKE_LOG="$work/log" FAKE_MODE="$mode" \
			SKIPPER_STACK=app SKIPPER_UPDATE_LEVEL="$level" sh "$script" "$@" "$work/out"
	) >"$work/output" 2>&1 || got_exit=$?
	files=$(find "$work/out" -type f)
	calls=$(cat "$work/log")
	ok=true
	[ "$got_exit" -eq "$want_exit" ] && [ "$calls" = "$want_calls" ] || ok=false
	if [ -z "$want_archive" ]; then
		[ -z "$files" ] || ok=false
	else
		# shellcheck disable=SC2254 # the glob is meant to match
		case "$files" in "$work/out/"$want_archive) gzip -dc "$files" | cmp -s - "$work/dump" || ok=false ;; *) ok=false ;; esac
	fi
	if [ "$ok" = false ]; then
		printf 'ERROR: %s: exit %s (want %s), files: %s (want %s)\ndocker calls:\n%s\nwant:\n%s\noutput:\n' \
			"$name" "$got_exit" "$want_exit" "${files:-none}" "${want_archive:-none}" "$calls" "$want_calls"
		sed 's/^/  /' "$work/output"
		exit 1
	fi
}

find_db='ps -aq --filter name=^/db$'
find_volume='volume ls -q --filter name=^data$'
list='ps -a --format {{.Label "com.docker.compose.project.working_dir"}}'
dump_db="$find_db
exec db timeout 240 pg_dump -U user -d shop"
copy_volume="$find_volume
run --rm --init -v data:/data:ro alpine:3 timeout 240 tar -C /data -cf - ."
no_db="$find_db
$list"
no_volume="$find_volume
$list"

check 'good postgres dump' good major 0 'app-db-shop-*.sql.gz' "$dump_db" postgres db user shop
check 'good volume copy' good major 0 'app-data-*.tar.gz' "$copy_volume" volume data
BACKUP_TIMEOUT=7 check 'own time limit' good major 0 'app-db-shop-*.sql.gz' "$find_db
exec db timeout 7 pg_dump -U user -d shop" postgres db user shop
check 'failing dump' broken major 1 '' "$dump_db" postgres db user shop
check 'failing volume copy' broken major 1 '' "$copy_volume" volume data
check 'too small dump' small major 1 '' "$dump_db" postgres db user shop
check 'no image change' good '' 0 '' '' postgres db user shop
check 'first deploy, no container' fresh unclassifiable 0 '' "$no_db" postgres db user shop
check 'first deploy, no volume' fresh unclassifiable 0 '' "$no_volume" volume data
check 'wrong container name' missing major 1 '' "$no_db" postgres db user shop
check 'wrong volume name' missing major 1 '' "$no_volume" volume data
check 'wrong name, symlinked project directory' missing-linked major 1 '' "$no_db" postgres db user shop
check 'containers cannot be listed' unlisted major 1 '' "$no_db" postgres db user shop
check 'docker unreachable' down major 1 '' "$find_db" postgres db user shop
check 'database not named' good major 1 '' '' postgres db user

echo 'OK: the backup hook fails on a bad dump and leaves no archive.'
