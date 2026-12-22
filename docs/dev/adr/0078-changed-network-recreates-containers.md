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
substituted with the env of the same revision (`env_files` and `vars_file`
through `envAtCommit`, ADR-0077), so a new subnet in an env file counts and a
literal moved into a variable does not. An undeclared `default` network equals
an empty one. A network present on one side only does not count: the services
attached to it change with it, and compose recreates those itself.

**Which commit is running** (`possiblyRunningCommits`): the stack's base commit
(ADR-0061). A held change that was not cleanly rolled back (`failed` after the
start, `rolled_back_unhealthy`) may still run too, so a difference from either
one recreates. The exception is the retry of a version left running on purpose:
it is compared with itself only, because a still-starting version is retried
once it is healthy (ADR-0072) and must not be restarted then.

**Every `up` of the run follows** (`stackRun.upArgs`): deploy, rollback and
roll-forward. The converge of a released hold (ADR-0068) and self-heal
(ADR-0029) make the same comparison.

**A rollout is skipped for that deploy** (ADR-0040): replacing the network stops
the old containers, so nothing is left to serve beside a canary.

**An unreadable revision counts as unchanged** and logs a warning: a healthy
stack is not restarted on a guess. An env file unreadable at the old commit is
replaced by today's for the comparison.

## Alternatives rejected

- **Always `--force-recreate`.** Restarts healthy containers on every deploy.
- **Record network hashes in `state.yaml`.** Needs a new state version, which
  an older build refuses (ADR-0076), and has no baseline for the first change
  after the upgrade.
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
- Not seen: values from a `.env` file, from an `include:` entry's `env_file`,
  or from an env file outside the clone, which has no history. A stack with an
  `include:` that is not a readable file or a URL logs the warning and gets a
  plain `up`.
- The retry of a change whose `up` failed before compose replaced the network,
  with rollback off, runs a plain `up`. The health gate reports the result.
