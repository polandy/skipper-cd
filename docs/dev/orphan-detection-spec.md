# Feature Spec: Orphan Detection

Status: implemented ([ADR-0036](adr/0036-orphan-detection.md)). Assumes stack discovery
([ADR-0034](adr/0034-stack-discovery-from-repo.md), `stack-discovery-spec.md`): the discovered set is the
authoritative "managed" set.

## Goal

Show compose projects running on the host that skipper does not manage, in the UI. A stack whose
directory is removed from the repo keeps running (skipper tears nothing down); detection makes that visible.

Non-goals: removing projects, volume deletion, image cleanup, any manual "delete" button (deploys stay git-driven).

## Orphan classification

Source of truth is a single `docker ps -a --filter
label=com.docker.compose.project` with a Go-template format that emits
`project<TAB>working_dir`, one line per container. Matching uses the
**working_dir label**, not `config_files`: rollback deploys run with a temp
compose file in `/tmp` but keep `--project-directory` at the original dir
(Invariant 3), so `working_dir` is the stable identity. (The original proposal
named `docker compose ls`; that call lacks the working_dir label, so one
`docker ps` — which also yields the container count — replaced it.)

Each discovered stack's expected project dir is computable (its `project_directory`
override or `stacks_base_dir/<name>`). For every running project:

| working_dir label matches …                        | class    | shown as        |
|----------------------------------------------------|----------|-----------------|
| project dir of an active stack                     | managed  | (normal row)    |
| any dir of a disabled or entry-errored stack       | managed  | parked row      |
| repo dir of an active stack that has another project dir, shared with another stack or with no other project's containers there | managed | (normal row) |
| the same, unshared, with another project's containers there | **orphaned** | orphan group |
| a dir under `stacks_base_dir`, or a `project_dir` recorded in state, with no discovered stack | **orphaned** | orphan group |
| anything else                                      | unmanaged | orphan group, `unmanaged` tag |

The state entry's `project_dir` field (written on every successful deploy,
`persistedState.ProjectDirs`) covers the one heuristic remainder: a removed
stack whose `project_directory` override pointed outside `stacks_base_dir` is still
recognized as formerly managed.

Stale `state.yaml` entries (recorded stack, no discovered stack, nothing
running) are also surfaced as orphans ("state only").

## Detection behavior (implemented)

- Runs in the existing health-poll cycle (UI-gated, same interval) — no new
  timer. The detection sink is gated on `HasSubscribers`, so the headless
  `AlwaysPoll` ticks self-heal/healthwatch drive do not run it.
- Results are the `orphans` SSE snapshot; detection emits **no** deploy events
  (no event spam). A docker failure keeps the last snapshot (logged). The list is
  `null` before the first detection and `[]` when nothing is found.
- UI: the last group of the Stacks list, *Running, but not in Git*; one entry per
  orphan with class tag, project name, working_dir, and container count (or
  "state only"). Hidden when empty. See `internal/ui/UI_SPEC.md` "Orphans".

## Package layout

- `internal/orphans`: pure `Classify` + a `Detector` (docker query + parse +
  publish) behind `command.Runner`; `Managed` supplies the expected set.
- Wiring in `cmd/skipper/main.go`.

## Failure & edge cases

- `docker ps` failing → detection skipped this cycle, logged, last snapshot
  stays.
- Compose project name vs stack name can differ (`COMPOSE_PROJECT_NAME`,
  `-p`); matching is via the working_dir label. Names only tell a moved
  stack's leftover from its own project.
- Which dirs count for a stack, and the moved-stack rule:
  [ADR-0036](adr/0036-orphan-detection.md#classification).
