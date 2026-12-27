# ADR-0068: Releasing a hold by revert converges the stack to its recorded version

Date: 2026-11-08

## Status

Accepted. Part of the hold mechanism of [ADR-0062](0062-held-changes.md).

## Context

A revert releases a hold (ADR-0062): the stack's inputs match the recorded
hashes again, so the run takes the unchanged path, which makes no `up`. Removing only containers of services the compose file no longer
declares would leave a declared service alone, and that gap is not rare:

- With `rollback: false` (ADR-0050) a failed version keeps running by design.
  Reverting it released the hold over containers that still ran the failed
  version, while skipper reported the stack at the recorded one. That is the
  normal path of a supported setting, not a hand-applied corner case.
- A held version applied by hand that changed a declared service's image or
  config kept running it after the revert.
- A held Dockerfile change that reached `up` (with or without rollback) left the
  failed build under the image tag the recorded version uses, and a plain `up`
  of the recorded compose file keeps running it.

## Decision

When an unchanged run finds a hold for the stack, which means it is about to
release that hold, it converges the stack to the recorded version first. It does
the same without a hold when `possibly_running` or `unrestored` lists the stack:
a deploy cut short by a shutdown stores no hold, but its version may run.

- One `docker compose up -d --remove-orphans` of the clone, which is at the
  recorded inputs, through the same project identity, env and pinned build
  contexts as a deploy (Invariant 1). A stack with a `build:` section adds `--build`,
  without `--pull`, so the recorded version's build replaces the held one's
  and no base image moves unasked (the same reasoning as ADR-0051). A stack
  whose failed version may still run on a changed network adds
  `--force-recreate` (ADR-0078).
- Before any build of a deploy that builds rolled services by name (ADR-0040),
  `replaced_images` records the ID each of their image references names, the
  first one since the last success. A digest reference is left out. References
  come from `config` for the named service, which enables only its own
  profiles. If `ps`, `config` or `image inspect` fails for another reason than
  a missing image, nothing is built.
- `named_builds` lists the services among them that have a container: a revert
  must not start a service that never ran.
- The converge tags the recorded IDs back first, so a recorded version without
  `build:` does not run the failed build. A pruned image is no error where the
  recorded version builds it. The converge adds `--build` for the listed
  services and names them: a stack with `rollout` names every service anyway
  (ADR-0040), one without it only these.
- The recorded version is upped whatever its files look like. A recorded service
  that skipper does not find in the files it reads (`include:`, an override) is
  looked up with `docker compose config` afterwards and upped by name
  if declared; otherwise it is an orphan.
- Rejected: keeping the hold where a service cannot be named or its image was
  replaced. A revert that restores the recorded inputs must be able to finish.
- No hooks, no pull, no health gate, no rollback: the recorded version already
  deployed, so this is a restore like self-heal's (ADR-0029), not a deploy.
- `on_demand_containers` are stopped again right after the `up`, as after any
  deploy.
- The running images are read before and after (ADR-0053). If they differ, the
  run emits one `success` event whose `image_changes` list the difference: a
  service back from the held version reads `old → new`, a service only the held
  version declared reads as removed (empty `new`). No `deploying` event comes
  first, so self-heal's attempt budget is not reset. If nothing differs, or
  either read is unavailable, the run emits the usual `skipped`. The read after
  becomes the running-image baseline.
- If the `up` fails, the run emits a `failed` event and keeps the hold and the
  state entries, so the next tick tries again. A repeated failure collapses into
  one row (ADR-0056).

Any other unchanged stack is skipped, with no container read and no `up`.

## Consequences

- A revert always leaves the stack running the version skipper reports, with
  rollback on or off, whether the held version was applied by skipper or by
  hand.
- The `up` carries the full env, so no bare read of the compose file (and its `env_files` interpolation problem) decides anything.
- Every such revert costs one `up` and two running-image reads. When the
  rollback already restored the recorded version the `up` is a no-op apart from
  starting and stopping `on_demand_containers` — an on-demand container that was
  in use at that moment is stopped, as on every deploy.
- A declared service that drifted from the recorded version for any other reason
  is recreated by the release too. That is the release's purpose: it is the
  point where skipper claims the stack is at the recorded version again.
- Like self-heal, the converge ignores the autosync pause: it applies no new
  desired state, only the version that already deployed. A stack paused for a
  hand test that is reverted while held, or after a shutdown cut its deploy
  short, is converged over that test, and containers stopped by hand start again.
- A failing `up` retries every tick while the hold or the state entry stands.

## Alternatives considered

- **Remove only containers of services the compose file no longer declares.** It leaves the `rollback: false` revert
  running the failed version, which is the main case.
- **Run the full apply pipeline on release.** Hooks, pull, the health gate and a
  rollback make sense for a new version. Here they would rerun `pre_deploy`
  backups and `post_deploy` migrations for a version that already deployed, and
  a rollback has nothing older to restore.
- **Converge only holds whose new version started.** A hold recorded before
  start (ADR-0064) touched no container, but a hand apply can follow any hold;
  the `up` is cheap and idempotent, so one rule covers both.
