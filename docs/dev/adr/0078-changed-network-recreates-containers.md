# ADR-0078: a changed network of the stack recreates its containers

Status: accepted
Date: 2026-12-22

## Context

A commit changed only the `ipam` subnet of a stack's own network. `docker
compose up -d` stopped the containers, removed and created the network, and
started the **same** containers again: their service definitions had not
changed. Compose checks a container's networks only while it is running, and it
had just stopped them. Containers restarted this way have no service alias on
the new network, so `db` no longer resolves (reproduced with Compose 5.8.1),
and every later plain `up` finds nothing to do.

## Decision

When a deploy changes the definition of a network the stack owns, its `up`
carries `--force-recreate`: `up -d --remove-orphans --force-recreate`. Without
such a change the `up` is unchanged. Volumes and external networks are not
touched.

**What is compared** (`networksChanged`): the top-level `networks:` of the
compose file and its `include:` files (`compose.OwnedNetworks`), without
`external` ones, in the clone and at the running commit. Variables are
substituted as compose does, nested defaults included, with the env of the same
revision (`env_files` and `vars_file`, ADR-0077), so a new subnet in an env file
counts and a literal moved into a variable does not. An undeclared `default` network equals
an empty one. A network present on one side only does not count: the services
attached to it change with it, and compose recreates those itself.

When a file on either side is refused for its later YAML documents, or a side
cannot be read in full (a file only a later document includes is missing), both
sides are read from the first document of every file. Reading only one side that way
would report a network written in a later document as changed, and cost a
rollout stack its cutover. A change written only in a later document is then not
seen.

**Which commit is running** (`possibly_running` in `state.yaml`): normally the
stack's base commit (ADR-0061). Around every `up`, skipper records what may run
afterwards: before it, the applied commit joins the list; after it succeeded,
that commit is the only one left. So an `up` that failed or was cancelled by a
shutdown leaves both versions, a rollback the base, and a version left running itself. An
entry is made even when the commit is the base already (a changed file outside
the clone) or unknown, since the containers may differ all the same. The list
outlives the hold: a later attempt that fails before its `up`, or a shutdown,
does not change it. It ends when a deploy or a revert reaches the recorded
version. A failed rollout that only had to remove its own canary puts the list back as
it was before (ADR-0040). A difference from any listed commit recreates. A still-starting version
that is retried once healthy (ADR-0072) is compared with itself only and is not
restarted.

The map is new in version 3 of `state.yaml` (ADR-0076). Version 2 is migrated
from the holds of changes that failed after they started.

**Every `up` of the run follows** (`stackRun.upArgs`): deploy, rollback and
roll-forward. The converge of a released hold (ADR-0068) and self-heal
(ADR-0029) make the same comparison. A heal saves the state only when the stack
has an entry.

**A rollout is skipped for that deploy** (ADR-0040): replacing the network stops
the old containers, so nothing is left to serve beside a canary. The `up` names
the stack's services (ADR-0040) and skipper waits until each rolled one is
healthy, as for any rollout stack deployed in place, because the stack's gate may
be off or take an exit 0 as ready.

**An unreadable revision counts as unchanged** and logs a warning: a healthy
stack is not restarted on a guess. An env file unreadable at the old commit
keeps today's content for the comparison; the other env files are still read
from that commit.

## Alternatives rejected

- **Always `--force-recreate`.** Restarts healthy containers on every deploy.
- **Record network hashes in `state.yaml`.** There is no baseline for the first
  change after the upgrade, which is the case that broke the stack.
- **Derive the running version from the hold.** The hold describes the change
  that waits. A follow-up that fails before its `up` replaces it, and the
  network of the version still running would be forgotten.
- **Compare network IDs before and after the `up`, then recreate.** The new
  version has then already started without name resolution; a one-shot migration
  may have failed and triggered a rollback.
- **`docker compose config` of both revisions.** Two more compose processes per
  deploy, and the old revision does not render from a temporary copy when it
  uses relative `include:` files.
- **`down` before `up`.** Longer downtime, and it also removes containers that
  the deploy might fail to bring back.

## Consequences

- Such a deploy restarts every container of the stack, also those on other
  networks.
- Not seen, without a warning: values from a `.env` file, from an `include:`
  entry's `env_file`, or from an env file outside the clone, which has no
  history; and the networks of an `include:` whose path is a URL (`://`) or
  contains a variable.
- Any other `include:` that cannot be read as a file, at either revision, logs
  the warning and the stack gets a plain `up`.
- The list is saved with the rest of the state after each stack, so a skipper
  killed during an `up` (not shut down) does not record that `up`.
- An older skipper refuses the version 3 state file after a downgrade
  (ADR-0076).
