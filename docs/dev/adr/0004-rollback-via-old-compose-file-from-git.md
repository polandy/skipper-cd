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
