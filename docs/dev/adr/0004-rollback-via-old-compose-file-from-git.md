# ADR-0004: Rollback via the old compose file from git

Status: accepted
Date: 2026-07-09 (documents an existing decision; sentinel error added
2026-07-09)

## Context

When `docker compose up` fails mid-deploy, containers can be left in a
broken state. Alternatives: no rollback (leave broken), docker image tag
snapshots (heavy, doesn't cover config changes), or re-applying the previous
compose file.

## Decision

On a failed `up`, a failed health gate or a failed `post_deploy` hook, the
deployer fetches the compose file as of the stack's base commit
(`state.baseCommitFor`, ADR-0061) from git into a temp file and runs
`docker compose up -d --remove-orphans` with it. `--project-directory` must
then point at the original compose directory, because the temp file lives in
/tmp and project identity/.env loading must not change. `--remove-orphans`
removes the services only the failed version declared.

**The rollback applies the compose files a deploy of that version would.**
Without `project_directory` a deploy passes no `-f`, so compose auto-loads an
override file beside the compose file. A rollback has to pass `-f`, which turns
that off, so skipper looks up the override itself and passes it as a second `-f`:

- It takes the first of `compose.override.yml`, `compose.override.yaml`,
  `docker-compose.override.yml` and `docker-compose.override.yaml` that exists,
  like compose, and restores its content from the base commit into a temp file.
- An override that Git does not hold (outside the clone, or untracked in it) is
  used as it is: a deploy of the old version loaded it too.
- An override added since the base commit is not passed.
- An untracked override is looked for in the directory the base commit reaches
  the stack's files in (`CommitReader.DirAtCommit`), and only while `HEAD` still
  reaches that directory without a new link. Behind a link the failed change
  added, inside Git or out of it, the file on disk is one the old version never
  loaded; a tracked override is still restored from the base commit.
- A symlinked file or directory is followed within the commit
  (`CommitReader.FileAtCommit` and `FilesAtCommit`), for the override and every
  other file read at a commit, because Git stores a link as its target text and
  lists nothing below it. A link that leads out of the clone, or to a file Git does not
  track, makes the rollback use that file as it is.
- `CommitReader.FilesAtCommit` tells "absent" from a Git error. An error fails
  the rollback, because going on without the override would let
  `--remove-orphans` remove its services.
- With `project_directory` a deploy passes `-f` and loads no override, so the
  rollback passes none either.

Self-heal (ADR-0029) restores the recorded version through the same code.

The stack's `env_files` and the `vars_file` inside the clone are restored from
the same commit; files outside it are used as they are (ADR-0077).

A successful rollback still returns an error wrapping `deploy.ErrRolledBack`
(checked with `errors.Is`), which drives the `rolled_back` event status.

## Consequences

- A broken deploy self-heals to the previously running version; the run
  still counts as failed so the state hashes are not updated and the change
  is held until a push, a retry or a revert (ADR-0062).
- Rollback needs a previous commit; the very first deploy cannot roll back.
- A change to an env file outside the clone is not undone by a rollback.
