# 0080 — A pending change is recorded by the run that holds it back

## Context

A change that is in Git and not applied could be read only from a live event: for a paused or blocked stack until skipper restarts, for a held or retrying one not at all, since its `held` event carries file names only. What is waiting, and its diff, should be readable at any time.

## Decision

The deployer keeps one record per stack whose change waits (`deploy.PendingChange`): the kind (`paused`, `blocked`, `waiting`, `held`, `retrying`), the newest commit, the deployed base commit, since when, the image changes, the changed files, the commits and the diff. The diff is the redacted one events publish.

- The run that holds a change back records it, from what it already collects for the event. Readers get the record (`CurrentPending`), never a git call.
- A held or retrying change emits no diff, so the run reads it from git once and reuses the record while its kind and input fingerprint are unchanged. A read cut short by shutdown is not kept.
- `Since` stays while the input fingerprint does.
- A success or a revert clears the record. So does a run that does not deploy the stack at all (removed, disabled, misconfigured); a run that discovers zero stacks drops nothing. While a stack deploys, its record stays.
- The records are persisted in `pending.yaml` in the state directory, written at the end of a run that changed them. A missing or broken file is an empty set and one warning; a failed write is logged as an error and retried by the next run.
- Image changes compare the compose file's image references with the recorded ones; no docker call is made. A compose file that does not parse yields none.

## Consequences

- A record survives a restart.
- A record can be one run old.
- A held stack costs one git read per change, not one per tick.
- The diff is on disk, masked as in events (ADR-0070), in a file only skipper's user can read.

## Alternatives

- **Compute the diff on request.** It races the sync and would need the deploy mutex inside an HTTP handler.
- **Keep only the event.** It is lost on restart, and a held change has none.
