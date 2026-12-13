# Architecture notes

## Scope

skipper-cd deploys what is in Git, corrects drift from the recorded version,
never changes configuration and never deploys anything that is not in Git.
The UI observes and reports; it is not a control panel.

## Periphery freeze (2026-12-02)

The update check, peers, prettylog and icon refresh are periphery: they get
bug fixes only, no new features. The peers fan-in no longer falls back to the
legacy `/api/audit` route; it reads `/api/v1/audit` only.

## When the event history is written

`events.History` keeps in-flight phase events (`deploying` and the like) in memory
only. The YAML file is rewritten, with fsync, on each terminal event, and holds
terminal events only. A crash loses at most the in-flight state, never a finished
outcome; reconnecting clients recover from the persisted terminal events.

## Rule for the next sink or event field

Deploy events currently double as the persisted format (event history, audit,
notifications). The next feature that needs a new sink or a new event field
introduces a run object and separates the persisted format from the internal
event first. No refactor is done ahead of that feature.
