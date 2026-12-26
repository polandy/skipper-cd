# ADR-0082: the UI answers by state and by push; Stacks stays the inventory

Status: accepted
Date: 2026-12-26

## Context

One operator runs skipper, often reads the UI on a phone, and opens it with one of two questions: does anything need
me, and is my push live? An event table as the start page answers neither directly: the reader has to work out from
a log of single deploys what is wrong now and what became of one push. Trouble announced apart from that table, by a
header badge, a popover and a band over the views, says that something is wrong without saying what to do.

## Decision

The UI answers the first question by **state** and the second by **push**.

- **Now** is the start page and, with the count on its tab, the only place the UI announces trouble. It covers every
  host, whatever the Hosts selection shows.
- **Every stack has exactly one state word from one function** (`stackState`), with a sentence, and where the state
  calls for it what it costs and what to do (`stackStory`). Now, Stacks and the stack page read the same function, so
  they cannot disagree.
- **Stacks stays the full inventory** of every stack on every host, grouped by state by default.
- **The push is the unit of Activity**, not the single stack deploy, with one answer to "is it live?" each. A
  self-heal and a removal are entries of their own. The list of single deploys remains as a second mode.
- **Updates is a view of its own**, grouped by what an update asks of the reader. It only reports.
- **The views are named tabs** (Now, Stacks, Activity, Updates, Log), a bar at the bottom below 1000 px. Besides
  them the header keeps Hosts, Find and More.
- **An action that changes what deploys says what will happen.** Retry once, resuming a stack with a waiting change,
  resuming all when waiting changes would deploy, and pausing all ask first. Pausing one stack is immediate, with
  Undo.

Wording and rules: [`ui-design-concept.md`](../ui-design-concept.md); behaviour:
[`UI_SPEC.md`](../../../internal/ui/UI_SPEC.md). Where a detail opens: [ADR-0073](0073-side-panel-beside-the-list.md).

The scope does not change: no login, no deploy trigger beyond the retry of a held change (ADR-0062), no editing of
configuration. The six palettes stay.

## Consequences

- **A deploy's diff is one tap further away** than in an event table: it is on the push page, on the deploy's detail
  or in the stack's History.
- **A deploy outcome is no longer independent of the current health.** A successful deploy of a stack that is
  unhealthy now reads "deployed, not healthy".
- **A failure that has passed is no alarm**, even one from the last day. After a later success it is only a tag on
  the stack and an entry under "Worth a look", both for 7 days.
- **The connection state is invisible while it is fine.** Only a lost connection shows a line.
- **A host that is not reachable never raises an alarm from its last known data.** Its stacks read `last known`, so
  a failure on it goes unannounced until it answers again.
- A new kind of trouble needs a state word or a standing-failure entry on Now; a badge elsewhere is not an
  alternative.

## Alternatives considered

- **Keep the event table as the start page, with a stronger badge.** Rejected: the badge still does not say which
  stack, what it costs or what to do, and the table still does not answer for a push.
- **Merge Now into Stacks as a pinned group.** Rejected: Stacks is filtered by the host selection, and the alarm
  must not be.
- **A page per host.** Rejected: the reader would have to visit every host to learn that nothing is wrong. Hosts stay
  a dimension of one UI (ADR-0048).
- **An "apply update" button.** Out of scope: skipper deploys what is in Git, so an update is a change in Git.
