# ADR-0077: rollback restores env_files and vars_file from the base commit

Status: accepted
Date: 2026-12-13

## Context

A rollback (ADR-0004, ADR-0061) restored only the stack's compose file from
its base commit. The env files that feed `${VAR}` substitution (`env_files`,
`vars_file`) were read from the clone at HEAD, i.e. the failed version. A
broken env-only change therefore stayed live after a rollback, while the event
said `rolled_back`: the reported outcome claimed the old version ran when the
stack actually ran the old compose file with the new env.

## Decision

`rollbackStack` restores, besides the compose files (ADR-0004), every `env_files` entry and
the `vars_file` that lies **inside the clone** (`repo_dir`) from the same base
commit (`state.baseCommitFor`). A rollback that returns `ErrRolledBack` has
applied exactly the base commit's compose and env inputs, except to rolled
services that never left the old version (ADR-0040).

- **From where.** `CommitReader.FileAtCommit`, like the compose file. The
  content goes to a private temp directory (`0700`, files `0600`) removed when
  the rollback returns; the clone itself stays at HEAD (Invariant 1: the clone
  is the source of truth for the next change detection).
- **How it is applied.** The rollback's `stackRun` copy points its
  `stack.EnvFiles` entries at the restored files and rebuilds `baseEnv` from
  the restored `vars_file` (`BaseEnv`), so Invariant 6's precedence holds
  unchanged. `--project-directory`, the dropped build override and the health
  gate of the rollback are as before (Invariant 3).
- **Files outside the clone** (host secrets, typically `/etc/...`) have no
  history skipper could restore from. They are used as they are now. A change
  to such a file is not undone by a rollback. The same holds for an in-clone
  symlink that leads to one, or to a file Git does not track (ADR-0004).
- **A file not readable at the base commit** (added by the failed change, or
  a Git error) fails the rollback: it is reported as `rollback also failed`,
  the new version stays running and the change is held (ADR-0062). skipper
  never ups an env that is neither the base nor the new version, and it does
  not tell "absent" from "unreadable", so dropping the file could silently
  drop secrets on a transient error.
- **Roll-forward** (ADR-0072) and self-heal (ADR-0029) are unchanged: the
  roll-forward reapplies the new version with the clone's files, and self-heal
  only ever restores the compose files because it defers whenever any other
  hashed input differs from the recorded hashes.

## Secrets

Restored values never reach logs or history: logs name only the repo-relative
paths and the commit; the values enter only the compose child's environment.
That environment goes through `Deployer.resolveEnv`, which registers the
secret-keyed values with `redact.Secrets` (ADR-0070), so a restored secret
echoed in a failure cause is masked in events like any other. The temp copies
are owner-only and removed after the rollback. Nothing is persisted: `state.yaml`
keeps only hashes, and no snapshot of a host file is ever written, which is
why files outside the clone are not restorable.

## Alternatives rejected

- **Snapshot every env file at each successful deploy** into `state_dir`, so
  host files could be restored too: writes secrets to disk beyond their
  owner's control and into a long-lived history; rejected.
- **Drop an env file missing at the base commit** from the rollback env:
  indistinguishable from a Git failure at this layer, see above.
- **Restore by checking the old files out into the clone**: rewrites the
  source of truth mid-run and races the next sync.

## Consequences

- An env-only or vars-only change that fails is really rolled back, and
  `rolled_back` is truthful for everything Git holds.
- A stack whose failed change adds a new env file cannot be rolled back; it
  fails loud and is held, like a stack using relative `include:`/`extends:`.
