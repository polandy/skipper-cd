# ADR-0034: Stack definitions come from the deploy repo (auto-discovery + overrides in the host config)

Status: accepted
Date: 2026-07-18

## Context

Before this decision the set of stacks — and all per-stack config
(`env_files`, `deploy_health_check`, `depends_on`, …) — lived in the host
`skipper.yml`, which in the homelab is rendered from `/etc/nixos`. The deploy
repo was the source of truth for stack *content*, but not for stack
*membership*. Consequences:

- Adding a stack took a repo push **plus** an `/etc/nixos` edit and a
  rebuild — two systems for one logical change.
- skipper could not know which running compose projects it is supposed to
  own, leaving future orphan detection to rest on heuristics instead
  of a declared set.
- ArgoCD, the model skipper mirrors for docker-compose, keeps application
  membership *and* spec in git; the cluster host holds only bootstrap config.

## Options considered

**0. Status quo** — stacks stay in the host config. Rejected: keeps the
two-system change and leaves orphan detection heuristic.

**Per-stack config files** (`stack.yml` next to each compose file,
ArgoCD-style app manifests). Rejected: configuration scattered across many
small files; no single place that describes the host.

**A. Auto-discovery + central overrides.** Every direct subdirectory of
`stacks_base_dir` containing a `docker-compose.yml` *is* a stack (name =
directory name, defaults apply). Per-stack exceptions (`depends_on`, `env_files`, `deploy_health_check`,
`disabled: true`, …) are overrides in the host config's `stacks:` list ([ADR-0043](0043-single-config-file.md)). Membership truth is the directory tree.

- Strongest argument for: the explicit-list failure mode disappears — with a
  list, pushing a new stack directory but forgetting the list entry deploys
  nothing, silently; exactly the kind of quiet drift skipper otherwise
  eliminates.
- Cost: a directory cannot exist without being deployed; WIP/parked stacks
  need an explicit opt-out (`disabled: true`).

**B. Explicit central list + undeclared-directory warning.** The repo-root
`skipper.yaml` lists every stack (source of truth); discovery runs only to
*warn* about directories not in the list. One complete file describes the
host; undeclared WIP directories are legitimate.

- Strongest argument for: explicitness — the file is the readable inventory,
  and "in the repo but not deployed" needs no marker.
- Cost: every stack costs a list entry even when it needs zero config; the
  forgotten-entry case is only a warning, not self-healing.

## Decision

**Variant A**: stacks are auto-discovered from the repo; the host config's `stacks:` list carries only per-stack overrides and the
`disabled: true` opt-out ([ADR-0043](0043-single-config-file.md); an in-repo override file was rejected there). Marking marking the exception ("in the repo but must
not run") is more honest than repeating the rule ("in the repo, should run")
for every stack, and the silent-miss failure mode of a list outweighs its
readability edge, since `ls` on `stacks_base_dir` and the UI deploy table
provide the inventory.

The host `skipper.yml` keeps host concerns only. `stack_discovery` defaults to true; `false` selects host-list mode, where `stacks:` is the whole set. Design details in `docs/dev/stack-discovery-spec.md`.

## Consequences

- One git push adds, changes, or removes a stack — no `/etc/nixos` edit, no
  rebuild. Membership and per-stack config are versioned, diffable, and
  arrive atomically with the content they describe.
- Stack-config validation moves from skipper startup (and the nix eval
  assertions) to sync time. Containment rule: a file-level error (an unreadable repo or a leftover `skipper.yaml`)
  fails the sync's stack phase loudly (reserved `_config` event key, nothing
  deploys; the nixos phase is host-config-driven and unaffected); *semantic*
  errors (unknown override entry, broken `depends_on` edge, cycle, invalid
  field) fail only the affected stacks — their dependents `block`, the rest
  deploy. Errors with a known file location carry a `>`-marked excerpt of
  the offending config lines in their message, so the failed row's
  error panel shows the config, not just its name.
- The per-stack effective config becomes a hashed input (invariant 2 grows
  one entry), keyed by the `skipper.yaml` path (at `stacks_base_dir`) so the UI
  attributes the change to that file and shows its real git diff. Only deploy-shaping
  fields are hashed (`project_directory`, `env_files`, `watch_dirs`,
  `on_demand_containers`, `deploy_health_check`) — display-only (`icon`),
  runtime-only (`self_heal`), and ordering-only (`depends_on`) fields never
  redeploy. 
- Two deliberate v1 limitations: a per-stack `autosync` override is not
  available in discovery mode (the autosync controller's config baseline is
  fixed at startup; global autosync + UI overrides work), and self-heal
  *activation* follows the global flag alone (the stack set is unknown at
  startup) — per-stack `self_heal: false` still opts out.
- Orphan detection gets its authoritative managed set: discovered = managed
  (see `docs/dev/orphan-detection-spec.md`).
- The NixOS module's per-stack options apply only in host-list mode under discovery;
  the module keeps rendering host-level config.
- skipper's trust boundary shifts: a repo push can now change health gates,
  env wiring, and ordering — acceptable for the single-admin homelab this
  targets, and no different from ArgoCD's model.

## Each stack validated against its compose file at discovery

Because discovery runs against the repo clone every sync, `LoadRepoStacks`
validates each discovered stack up front instead of leaving it to the deploy:
its `docker-compose.yml` must parse, any relative (in-repo) `env_files`/
`watch_dirs` must exist, and any `rollout` service must be present and eligible
(no host ports, no `container_name`, has a `healthcheck`). Each failure is an
entry-level `StackError` — only that stack is excluded, and it shows on the
stack's row every sync.

Motivation: these previously surfaced only when the stack next deployed. Since
`rollout` is excluded from change detection (ADR-0040), editing it never
triggers the redeploy that the deploy-time check would ride on, so a mistake
could stay latent. Validating at discovery closes that gap. The deploy-time
checks stay as defence in depth (and remain the only check in host-list mode,
where the clone does not exist at config-load). The rollout eligibility
rules live once in `config.ValidateRolloutServices`; compose parsing is shared
via `internal/compose`. Absolute `env_files`/`watch_dirs` paths are not
existence-checked — they are the documented host-secret escape hatch.
