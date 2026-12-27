#!/bin/sh
# Fake `docker`, first on PATH for both E2E harnesses (e2e/harness_test.go, e2e/ui/fixtures/harness.ts).
# Each call is logged as "<cwd>\t<args>" in $DOCKER_LOG; behaviour is scripted via env vars.
# STUB_DOCKER_UI gates the UI-only branches (orphans, container logs, scripted `compose ps`).
dir=$(pwd)
printf '%s\t%s\n' "$dir" "$*" >> "$DOCKER_LOG"

# Health poll (ADR-0069): `ps` and `inspect` answered from a container table (STUB_DOCKER_HEALTH_FILE, or
# health-*.tsv in STUB_DOCKER_PS_DIR). Columns: id, working_dir, service, /name, state, health, exit code, image.
health_table() {
  if [ -n "$STUB_DOCKER_HEALTH_FILE" ]; then
    cat "$STUB_DOCKER_HEALTH_FILE"
  elif [ -n "$STUB_DOCKER_PS_DIR" ]; then
    cat "$STUB_DOCKER_PS_DIR"/health-*.tsv 2>/dev/null
  fi
}
# `compose logs` as the real plugin runs: a child process holding the pipes, here also the FIFO (P45).
if [ -n "$STUB_DOCKER_LOGS_PLUGIN_FIFO" ]; then
  case " $* " in
    *" logs "*)
      sh -c 'echo "plugin $$"; exec sleep 1000' 3>"$STUB_DOCKER_LOGS_PLUGIN_FIFO" &
      wait
      exit 0
      ;;
  esac
fi

case " $* " in
  *" label=com.docker.compose.project.working_dir "*)
    health_table | awk -F'\t' -v OFS='\t' '{ n = $4; sub("^/", "", n); print $1, $8, $2, $3, n }'
    exit 0
    ;;
  *" inspect --format {{.ID}}"*)
    health_table | awk -F'\t' -v OFS='\t' '{ print $1, $2, $3, $4, $5, $6, $7, "", "", "no", 0, 0, "" }'
    exit 0
    ;;
esac

# Own healthcheck of a running container without a health value (ADR-0072): STUB_DOCKER_HEALTHCHECK for every
# inspected id, default none.
case " $* " in
  *" inspect --format {{json .Config.Healthcheck}} -- "*)
    shift 4
    for _ in "$@"; do printf '%s\n' "${STUB_DOCKER_HEALTHCHECK:-null}"; done
    exit 0
    ;;
esac

# Readiness wait (ADR-0072): STUB_DOCKER_READINESS_FILE answers `compose ps --all`; absent means empty, i.e. ready.
if [ -n "$STUB_DOCKER_READINESS_FILE" ] && [ -f "$STUB_DOCKER_READINESS_FILE" ]; then
  case " $* " in
    *" ps --all "*)
      cat "$STUB_DOCKER_READINESS_FILE"
      exit 0
      ;;
  esac
fi

# Active services, asked before a rollout (ADR-0040): every rolled stack of both harnesses uses these names.
case " $* " in
  *" config --services "*)
    printf 'app\nworker\n'
    exit 0
    ;;
esac

# Zero-downtime rollout (ADR-0040): STUB_DOCKER_ROLLOUT_FILE is the container table (`compose ps` JSON per
# line). First plain `up` starts "old", `--scale` adds a "canary" (STUB_DOCKER_CANARY_HEALTH), `rm -- <id>` drops one,
# an `up` of `worker` alone replaces its container under a new ID.
if [ -n "$STUB_DOCKER_ROLLOUT_FILE" ]; then
  table=$STUB_DOCKER_ROLLOUT_FILE
  case " $* " in
    *" ps --format json "*)
      cat "$table" 2>/dev/null
      exit 0
      ;;
    *" --scale "*)
      printf '{"ID":"canary","Service":"app","State":"running","Health":"%s"}\n' "${STUB_DOCKER_CANARY_HEALTH:-healthy}" >> "$table"
      ;;
    *" up "*" -- worker ")
      grep -v '"Service":"worker"' "$table" > "$table.tmp" 2>/dev/null
      mv "$table.tmp" "$table"
      printf '{"ID":"worker-%s","Service":"worker","State":"running"}\n' "$(wc -l < "$DOCKER_LOG" | tr -d ' ')" >> "$table"
      ;;
    *" up "*)
      grep -q '"ID":"old"' "$table" 2>/dev/null || printf '{"ID":"old","Service":"app","State":"running","Health":"healthy"}\n' >> "$table"
      ;;
    " rm -- "*)
      grep -v "\"ID\":\"$3\"" "$table" > "$table.tmp"
      mv "$table.tmp" "$table"
      ;;
  esac
fi

if [ -n "$STUB_DOCKER_UI" ]; then
  # Orphan detection (ADR-0036): answered from a shared listing. Matched before compose `ps`:
  # `ps -a` contains " ps ", `compose ps --format json --all` never does.
  case " $* " in
    *" volume "*)
      [ -n "$STUB_DOCKER_ORPHANS_DIR" ] && [ -f "$STUB_DOCKER_ORPHANS_DIR/volumes.txt" ] && cat "$STUB_DOCKER_ORPHANS_DIR/volumes.txt"
      exit 0
      ;;
    *" ps -a "*)
      [ -n "$STUB_DOCKER_ORPHANS_DIR" ] && [ -f "$STUB_DOCKER_ORPHANS_DIR/orphans.txt" ] && cat "$STUB_DOCKER_ORPHANS_DIR/orphans.txt"
      exit 0
      ;;
  esac

  # Container logs (ADR-0037): fixed backlog, periodic tail with --follow; merged output prefixes the service.
  case " $* " in
    *" logs "*)
      base=$(basename "$dir")
      pfx="$base-1  | "
      case " $* " in *" --no-log-prefix "*) pfx="" ;; esac
      printf '%s2026-01-01T00:00:00Z starting %s\n' "$pfx" "$base"
      printf '%s2026-01-01T00:00:01Z listening on :8080\n' "$pfx"
      printf '%s2026-01-01T00:00:02Z GET /health 200 ok\n' "$pfx"
      printf '%s2026-01-01T00:00:03Z ERROR upstream timeout\n' "$pfx"
      [ -n "$STUB_DOCKER_LOG_EXTRA" ] && printf '%s2026-01-01T00:00:04Z %s\n' "$pfx" "$STUB_DOCKER_LOG_EXTRA"
      case " $* " in
        *" --follow "*)
          i=0
          while :; do i=$((i + 1)); printf '%s2026-01-01T00:01:%02dZ tick %s\n' "$pfx" "$i" "$i"; sleep 1; done
          ;;
      esac
      exit 0
      ;;
  esac

  # Update check (ADR-0054): `image inspect --format {{json .RepoDigests}}` from rd-<name>.json; no file
  # means a local image. One adjacent-word glob: separate " image "/" inspect " globs share the middle space.
  case " $* " in
    *" image inspect "*)
      for last; do :; done
      f="$STUB_DOCKER_PS_DIR/rd-$(printf '%s' "$last" | tr '/:' '__').json"
      if [ -n "$STUB_DOCKER_PS_DIR" ] && [ -f "$f" ]; then cat "$f"; else echo '[]'; fi
      exit 0
      ;;
  esac

  # App-link detection (ADR-0041): answered from harness-seeded files (names mirror harness.ts APPLINK_*);
  # no seed means no links. Matched before the compose `ps` case, which would swallow the listing.
  case " $* " in
    *" label=com.docker.compose.project "*)
      f="$STUB_DOCKER_PS_DIR/applinks-ps.txt"
      [ -n "$STUB_DOCKER_PS_DIR" ] && [ -f "$f" ] && cat "$f"
      exit 0
      ;;
    *" {{json .Config.Labels}} "*)
      for a; do
        case "$a" in
          inspect | --format | *{{json*) continue ;;
        esac
        f="$STUB_DOCKER_PS_DIR/applink-labels-$a.json"
        if [ -f "$f" ]; then cat "$f"; printf '\n'; else echo 'null'; fi
      done
      exit 0
      ;;
  esac

  # Running-image read (ADR-0053): scripted `compose ps --format json` per stack (project dir basename).
  case " $* " in
    *" ps "*)
      base=$(basename "$dir")
      f="$STUB_DOCKER_PS_DIR/$base.json"
      [ -n "$STUB_DOCKER_PS_DIR" ] && [ -f "$f" ] && cat "$f"
      exit 0
      ;;
  esac
fi

if [ -n "$STUB_DOCKER_ECHO" ]; then
  case " $* " in
    *" up "*) echo "$STUB_DOCKER_ECHO" ;;
  esac
fi

case " $* " in
  *" up "*)
    if [ -n "$STUB_DOCKER_HOLD_UP" ]; then
      while [ ! -f "$STUB_DOCKER_HOLD_UP" ]; do sleep 0.05; done
    fi
    ;;
esac

# STUB_DOCKER_FAIL_BUILDS=N fails the first N `build` calls like a BuildKit failed RUN step;
# the elapsed stamp differs per call (P14).
if [ -n "$STUB_DOCKER_FAIL_BUILDS" ]; then
  case " $* " in
    *" build "*)
      c=$(cat "$DOCKER_LOG.buildcount" 2>/dev/null || echo 0)
      c=$((c + 1))
      echo "$c" > "$DOCKER_LOG.buildcount"
      if [ "$c" -le "$STUB_DOCKER_FAIL_BUILDS" ]; then
        run='/bin/sh -c apt-get install -y ghostscript=0.0-missing'
        printf '#6 [2/2] RUN %s\n' "$run" >&2
        printf '#6 %d.%03d E: Unable to correct problems, you have held broken packages.\n' "$c" "$c" >&2
        printf '#6 ERROR: process "%s" did not complete successfully: exit code: 100\n' "$run" >&2
        printf 'failed to solve: process "%s" did not complete successfully: exit code: 100\n' "$run" >&2
        exit 1
      fi
      ;;
  esac
fi

if [ -n "$STUB_DOCKER_FAIL_ON" ]; then
  case " $* " in
    *" $STUB_DOCKER_FAIL_ON "*) exit 1 ;;
  esac
fi

if [ -n "$STUB_DOCKER_FAIL_NTH_UP" ]; then
  case " $* " in
    *" up "*)
      c=$(cat "$DOCKER_LOG.upcount" 2>/dev/null || echo 0)
      c=$((c + 1))
      echo "$c" > "$DOCKER_LOG.upcount"
      case ",$STUB_DOCKER_FAIL_NTH_UP," in
        *",$c,"*) exit 1 ;;
      esac
      ;;
  esac
fi
exit 0
