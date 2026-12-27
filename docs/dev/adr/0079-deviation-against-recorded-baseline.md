# ADR-0079: a deviation is measured against the recorded baseline

Status: accepted
Date: 2026-12-23

## Context

A healthy container that was changed by hand on the host is not noticed: the
repo has not changed, so no deploy runs, and the health watch sees a healthy
container.

## Decision

A stack differs when its containers are not the ones skipper last applied. The
comparison is against a baseline recorded after each successful apply
(`baselines` in `state.yaml`), read in the existing health poll. The result is
used for display and notification only; it never triggers or blocks a deploy.
Neither side counts `docker compose run` one-off containers.

- `internal/deviation` compares (`Compare`), debounces (`Tracker`) and persists
  (`Load`, `Save`). It imports neither `deploy` nor `health` and runs no command;
  the caller converts.
- A changed set of `service:kind` pairs counts after two equal polls. An apply
  clears a published deviation at once, and the poll that first sees it is not
  counted. New values under the same pairs keep the published items. The
  baseline's `recorded_at` is persisted with each published deviation, so an
  apply before the first poll after a restart clears it too.
- A stack without a baseline is compared by image only, with `running_images`,
  unless it is in `unrestored` or `possibly_running`: `running_images` then
  still names the version before the failed one, and what skipper left running
  is no deviation. Every deploy whose `up` did not end in a success leaves
  such an entry (ADR-0078). The next successful deploy ends it, and so does a
  revert, by converging the stack (ADR-0068).
- The items and their kinds are listed in the
  [stack roster spec](../stack-roster-spec.md). An unset restart policy equals
  `no`.

Every health poll runs the comparison; `deviation_check` switches it, globally
or per stack. Without a UI client, self-heal or health watch, the poll runs
every five minutes, and only when a notification target exists and `notify` is
on.

A published change is notified once: a stack starts to differ, its set of pairs
changes, or it matches again without an apply. An apply or a stack that is no
longer compared sends nothing.

A poll with no running container is no proof either way: it keeps a published
deviation and sends no all clear. Only an apply clears it then. There is no file of sent messages: the published
set is persisted, so a restart sees no change.

## Alternatives rejected

- **Compare with the clone's HEAD.** A change that waits (autosync off, a held
  change) would be a deviation.
- **Recompute compose's config hash from the file.** The hash changes between
  compose versions, so an upgrade would mark every stack.
- **A second poll.** The health poll already lists the containers.

## Consequences

- Differences changed in place (limits, networks) stay until the container is
  recreated, since the next deploy may leave it running.
- A change that was never recorded as applied is not seen: a stack with neither
  a baseline nor usable `running_images` has no deviation.
- The word in the code is "deviation" because "drift" already means degraded in
  self-heal.
