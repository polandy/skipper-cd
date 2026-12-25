# ADR-0036: Orphan detection

Status: accepted
Date: 2026-07-18

## Context

Stack discovery (ADR-0034) made the deploy repo the source of truth for stack *membership*. A stack whose directory was removed from the repo kept running and nothing surfaced it.

skipper therefore shows compose projects running on the host that its current stack set does not account for, and reports the removal itself as an event. It never tears anything down: deploys stay git-driven, and the UI visualizes rather than edits. Automatic `compose down` of a removed stack (a "prune") was considered and rejected: not worth the config surface and teardown risk for a homelab. Out of scope: volume deletion, image cleanup, any manual "delete" button.

## Decision

### Identity is the working_dir label, not the compose file path

Classification matches a running project to a stack by its
`com.docker.compose.project.working_dir` label. A rollback deploy runs with a
temp compose file in `/tmp` but keeps `--project-directory` at the original dir
(Invariant 3), so the compose-file path is unstable while the working_dir is
the durable identity. Every successful deploy records that dir in state
(`project_dirs` map), so a removed stack whose `working_dir` pointed *outside*
`stacks_base_dir` is still recognized as formerly managed.

### Enumeration: one `docker ps`, not `compose ls` + a label query

The proposal named `docker compose ls`, which does not carry the working_dir
label — it would need a second per-project query. Instead a single
`docker ps -a --filter label=com.docker.compose.project` with a tab-separated
`--format` yields, one line per container, the project name, working_dir,
config-files label, container name, service, image, state, status and ports.
That is enough to group into projects *and* populate the UI's per-orphan
container expansion (which containers an orphan owns, running or stopped, on
which ports) in one call — no JSON label-string parsing.

A second best-effort `docker volume ls --format '{{project}}\t{{name}}'` maps
compose-created named volumes to their project, so the expansion shows the data
an orphan holds — tagged "kept" because skipper never removes volumes. A failure of that query omits the note but never blocks detection.

### Classification

For every running project, matched by working_dir:

| working_dir matches …                                   | class     |
|---------------------------------------------------------|-----------|
| an active discovered stack's project dir                | managed (normal row) |
| a dir of a disabled or entry-errored stack (below)      | managed (hands-off) |
| under `stacks_base_dir`, or a dir recorded in state, with no matching stack | **orphaned** |
| anything else                                           | unmanaged |

A stack that is disabled or fails its entry checks is matched by every dir its
containers may run in: `stacks_base_dir/<name>`, its configured
`project_directory` (or `project_directory_base/<name>`) and the dir recorded in
state, which covers an override changed or dropped since the last deploy.

An active stack is matched by its project dir. When that differs from
`stacks_base_dir/<name>`, the repo dir does not count as managed: a project
there is orphaned once **another** project has containers (running or stopped)
in the stack's project dir. Without one, the containers are the stack's own:
compose does not recreate an unchanged container because the project directory
moved, so a project that keeps its name keeps the old label, and before the
first deploy from the new dir nothing else is there. Classing the repo dir
orphaned unconditionally was rejected, as it offers `down` for live containers.

The repo dir stays managed when another stack in the repo claims the project
dir too (its project dir, or its recorded one), since the other project there
may be that stack's. A project skipper does not know about in that dir cannot
be told apart from the moved stack's new one and counts as it.

A dir recorded in state does not count as managed either: containers left
outside the repo dir are orphaned. Dirs are compared in cleaned form, as compose
writes the label.

A stale state entry (recorded stack, no matching stack, nothing running) is a
state-only orphan so the stale entry is visible. The reserved `_nixos`/`_config`
state keys are never compose projects, so they never carry a `project_dir` and
never classify.

### The removal command

The UI shows `docker compose -p <project> down` as text for an orphaned project.
`-p` selects by name, not by working_dir, so detection marks the orphan
`name_shared` and no command is shown when the containers disagree on
working_dir, or a managed stack's directory yields the same project name (a
stack moved to another directory keeps its name).

### Detection wiring: piggyback on the health poll, no new timer

Detection runs on the existing health-poll cadence and is viz-only, so it is
gated on a subscribed UI client (`HasSubscribers`) — it skips the headless
`AlwaysPoll` ticks self-heal/healthwatch drive. Results ride the SSE stream as
an `orphans` snapshot; detection emits no deploy events (no history/notification
spam). A docker failure leaves the last snapshot in place rather than blanking
the group.

### The removal is an event

Detection answers *what is orphaned now*, not *when a stack left and which commit removed it*. The first run whose resolved stack set no longer contains a stack that `state.yaml` records emits a `removed` deploy event: it lands in the history, the audit log and the SSE stream, carrying the removing commit's changed files, diffs and metadata (from the recorded hashed inputs that are now gone from disk). Nothing is torn down.

- **Presence is measured against the *discovered directories*, not the deployable set.** A stack parked with `disabled: true` or excluded by an entry-level error is paused or broken, not gone. `RepoStacks` therefore carries `Discovered`, every stack directory found.
- **Dedup by forgetting the stack.** The run drops the stack's `stacks`/`images`/`running_images` entries, and their absence makes the next run silent. `project_dirs` is kept: it classifies the still running project as *orphaned* rather than *unmanaged*. A stack added back later deploys from scratch.
- **An empty discovered set announces nothing.** Zero discovered stacks is a broken or empty clone far more often than a deleted fleet, and the dedup would drop every stack's hashes and redeploy them all when the clone returns; a warning is logged instead. The guard is discovery-mode only: with `stack_discovery: false` the set is the host config's `stacks:` list, so an empty list is the operator's call and removes every stack it no longer names. The pseudo-stack keys (`_nixos`, `_config`) never count.

`removed` is notifiable but opt-in: nothing broke and nothing changed about what is running, so no target hears about it unless its `on:` names it, and the message goes out at low priority. The UI shows it as a quiet `--rollback`-tinted row, the colour the Stacks list's *Running, but not in Git* group tags these projects with, and a folded group unfolds once when a formerly-managed project appears that the page has not shown before.

## Consequences

- New `internal/orphans` package: pure `Classify` + a `Detector` behind
  `command.Runner`. State grows a `project_dirs` map; the deployer exposes
  `CurrentProjectDirs()` alongside `CurrentStacks()`/`CurrentDisabledStacks()`.
- Host-list mode (an explicit `stacks:` list) works too, but with `stacks_base_dir` often
  empty its `under-base` heuristic is inert; matching then rests on active dirs
  and recorded state. Orphan detection is most meaningful in discovery mode.
