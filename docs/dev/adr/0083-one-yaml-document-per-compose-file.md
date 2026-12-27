# ADR-0083: a new version with several YAML documents in a compose file is refused

Status: accepted
Date: 2026-12-27

## Context

Docker Compose merges the YAML documents of a compose file. skipper reads the
first one only, so an image, a `build:`, an `include:` or a healthcheck in a
later document is deployed but not seen: not hashed, not pulled, not gated and
not judged by the update level.

## Decision

A new version of a stack is refused when a compose file skipper reads holds
more than one YAML document: the compose file, the override compose loads by
itself, and the files `include:` and `extends:` lead to
(`deploy.ComposeRefusal`). The check runs once a change is found and before
hooks, build, pull and `up`. It counts like any failure before a container
started (ADR-0064): the same inputs back off and are then held. No deployed
version is recorded, and every file the check reads is a hashed input, so the
fixed file deploys on the next run. A paused stack queues the change and is
refused when it deploys. In discovery mode with a clone present,
`-validate` reports the same refusal.

Only the first document may hold anything: a later one that is empty,
comment-only or `null` counts as nothing, a later one that does not parse counts.

The running version is read as before, from the first document: skip, self-heal,
rollback, revert and the network comparison do not change.

## Alternatives rejected

- **Merge the documents in skipper.** It has to copy Compose's merge rules,
  `!reset`, `!override`, anchors and alias limits, and every reader of a running
  version then needs a second rule for files the merge cannot handle.
- **Read every document without merging.** A later document replaces or removes
  what an earlier one says, so skipper would act on values Compose does not use.

## Consequences

- A stack that was deployed from several documents keeps running. Its next
  change of any tracked input fails until the file is one document.
- After a lost `state.yaml` such a stack is not redeployed.
- A file skipper does not read (a URL or a variable in an `include:` path, or
  one beyond the 64 it follows) is not checked.
