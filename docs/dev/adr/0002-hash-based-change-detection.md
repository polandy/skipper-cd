# ADR-0002: Hash-based change detection with persisted state

Status: accepted
Date: 2026-07-09 (documents a decision made at project start)

## Context

On every push webhook skipper-cd must decide which Docker Compose stacks to
redeploy. Alternatives considered: git diff between commits (fragile across
force-pushes, misses local file changes such as env files outside the repo),
timestamps (unreliable across clones/resets), or always redeploying
everything (slow, causes restarts of unchanged services).

## Decision

Each stack's tracked inputs — compose file, `env_files`, global `vars_file`,
`watch_dirs` contents, Dockerfiles of `build:` services, `include:`/`extends:`
files, and without `project_directory` the override file compose loads by
itself — are hashed with SHA-256. Hashes are persisted per stack in
`state.yaml`. A stack redeploys iff any hash differs, or an input was added or
is gone. Change detection always reads from the repo clone
(`stacks_base_dir/<name>/docker-compose.yml`), never from `working_dir`.

**The override file** is the first of the four names compose looks for
([ADR-0004](0004-rollback-via-old-compose-file-from-git.md)); its own
`include:`/`extends:` files and the Dockerfiles of its `build:` sections, merged
into the compose file's as compose does, are inputs too. The compose file's own
Dockerfiles stay inputs beside the merged ones: an override may name one with a
variable, which skipper does not resolve. A `build:` a service inherits through
`extends:` counts as its own, in either file; an `extends:` with a variable is
not followed, but the stack still runs `compose build`. With
`project_directory` compose gets `-f` and loads no override, so none is hashed.

**An input that is gone is a change**: a deleted watched file or override, or a
file the stack no longer uses. State does not say what such a file was, so its
change kind is `watch`, and its diff is masked like an env file's
([ADR-0070](0070-secret-redaction-in-published-text.md)) unless it has an
override's name.

**Whether to build is not read from the hashes.** `docker compose build` runs
whenever a service, override included, has a `build:` section. A remote context
or a `dockerfile_inline:` has no Dockerfile to hash; its change shows in the
compose file. A Dockerfile in an absolute context is hashed where it is.

A missing or corrupt `state.yaml` means **all stacks redeploy**. This is by
design: redeploying an unchanged stack is idempotent and safe, whereas
skipping a changed one is not.

## Consequences

- Deploys are independent of git history; force-pushes and out-of-repo env
  files are handled correctly.
- State loss degrades to a slow-but-correct full redeploy.
- A stack whose recorded hashes lack an input skipper now tracks (an override
  file, a Dockerfile in an absolute context), or name a file deleted earlier,
  redeploys once after the upgrade. A held change stays held
  ([ADR-0062](0062-held-changes.md)).
- Anything that influences a deployment must be added to the hashed input
  set (CLAUDE.md invariant 2), otherwise changes go unnoticed.
