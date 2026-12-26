# ADR-0032: Stack deploy ordering via depends_on

Status: accepted
Date: 2026-07-17

## Context

`DeployAllStacks` deploys stacks strictly in the order they appear in the
config's `stacks:` list. That order is deterministic but carries no meaning: it
expresses nothing about *why* one stack should go first, and nothing reacts to
it. Two gaps follow:

1. **No intent.** "The app needs the database" lives only in the operator's
   head. Whoever edits the config must know that `postgres` has to stay above
   `app` in the list — and nothing complains when a reorder breaks that.
2. **No failure edge.** When the database deploy fails (or rolls back), the app
   deploys anyway — potentially against a schema its new version no longer
   understands. Every stack's outcome is independent today; a run is just a
   fold over the list.

This is the docker-compose analogue of ArgoCD's sync waves / `depends-on`
annotations: an ordering guarantee *between* units of deployment, where compose's
own `depends_on` only orders services *within* one stack.

The feature stays inside skipper's scope (visualization, not trigger): it adds
no trigger surface and no manual action — it only constrains the order and
gating of deploys that git already demanded.

## Decision

Add an optional per-stack **`depends_on`** list naming other stacks:

```yaml
stacks:
  - name: postgres
  - name: app
    depends_on: [postgres]
  - name: monitoring   # independent
```

### Ordering

- Stacks deploy in **topological order** of the dependency graph. Among stacks
  not ordered relative to each other, **config-list order is preserved** (a
  stable topological sort seeded by list order).
- A dependency outside the run's stack set, because it is `disabled` or has a
  configuration error, does not constrain the order; the edges between the
  remaining stacks still hold. Whether its dependents may deploy is the failure
  edge's decision: a disabled dependency is satisfied, a broken one blocks.
- A config with no `depends_on` anywhere therefore behaves **exactly as today**
  — zero behaviour change for existing setups.
- The NixOS rebuild (`_nixos`) keeps running before all stack deploys
  (Invariant 4); it is not part of the graph and cannot be depended on
  explicitly — it is implicitly first for everyone.
- Deploys remain **sequential** (one at a time under the deploy mutex,
  Invariant 7). This feature fixes the *sequence*; it does not introduce
  parallelism.

### Validation (config load)

`depends_on` entries must name stacks that exist; self-references and cycles are
rejected with an error naming the offending stacks. With `stack_discovery: false`
that happens at load time and skipper does not start. With discovery on (the
default, [ADR-0034](0034-stack-discovery-from-repo.md)) the edges are checked
against the discovered set on every sync: only the stacks with a broken edge are
excluded and reported as a configuration error
([ADR-0055](0055-standing-config-errors-are-reported-once.md)).

### The failure edge: block and stay dirty

Within one deploy run, each stack's outcome is tracked. A stack with pending
changes does **not** deploy when any of its dependencies (transitively) ended
this run as `failed`, `rolled_back` or `rolled_back_unhealthy`, is held
([ADR-0062](0062-held-changes.md)) or has a configuration error. Instead it:

- emits a new event status **`blocked`**, carrying the same changed files /
  diffs / commits context a failed deploy would, so the UI shows *what* is
  being held back and *why* (the failed dependency's name in the error text);
- does **not** record its hashes — the stack stays dirty and is retried
  automatically on the next sync: the next webhook push or reconcile tick
  ([ADR-0028](0028-periodic-reconcile-loop.md)) re-detects the change, and once
  the dependency deploys cleanly the dependent follows in the same run. This is
  the same leave-dirty pattern autosync uses
  ([ADR-0016](0016-autosync-and-queue-via-leave-dirty.md)); no new retry
  machinery exists;
- **marks the pending registry** (reason `blocked by <name>`), exactly like a
  queued stack, so the queue drawer shows it. The stack's own base commit
  ([ADR-0061](0061-per-stack-rollback-base.md)) moves only once the stack
  settles, so the eventual deploy still shows the full diff and rolls back to
  the version that runs;
- is **not** a notification status: `blocked` stays out of the notifier's
  terminal-status whitelist (like `queued`). The operator is already paged by
  the dependency's own `failed`/`rolled_back` notification, and a blocked
  event recurs on every reconcile tick while the dependency stays broken —
  paging per dependent per tick would be pure noise. The UI event history and
  the pending registry carry the visibility instead.

A dependency that was **skipped** (no changes) satisfies the edge: it is
already at its desired state. Ordering gates on *this run's deploy outcomes*
only — it does not consult runtime health of an unchanged dependency; watching
and correcting runtime state is self-heal's job
([ADR-0029](0029-runtime-drift-self-heal.md)).

### The queue edge: order holds across the queue

When a dependency's change is **queued** (autosync paused,
[ADR-0016](0016-autosync-and-queue-via-leave-dirty.md)), a changed dependent
does not overtake it: it is queued as well (`queued` event, pending-registry
entry with reason `waiting for dependency <name>`), even though its own
autosync is on. Otherwise the app could deploy against a database version whose
update is being deliberately held back — exactly the situation `depends_on`
exists to prevent. When the dependency's change eventually deploys (autosync
resumed), the dependent deploys in the same run, in order, with no further
action.

Note the asymmetry with skipped dependencies: a *skipped* dependency has no
pending change (git and runtime agree), so the dependent proceeds; a *queued*
dependency has a known, undeployed change, so the dependent waits.

### "Ready" means the deploy completed — health gating composes

`depends_on` guarantees the dependency's deploy **completed successfully**
before the dependent starts. By default `docker compose up -d` returns once
containers are started, not once they are ready. For *readiness* (DB accepting
connections before the app migrates) the **dependency** needs a health gate: a
compose `healthcheck:` gates it automatically
([ADR-0046](0046-automatic-health-check-from-compose-healthcheck.md)); an
explicit `deploy_health_check` is needed without one, for an HTTP probe
([ADR-0022](0022-health-check-gated-rollback.md)), or for a stack with
`on_demand_containers`
([ADR-0049](0049-explicit-deploy-health-check-opt-out.md)). A gated `up` is
followed by skipper's readiness wait
([ADR-0072](0072-skipper-owned-readiness-wait.md)), and because deploys are
sequential, the dependent only starts after the dependency proved healthy — or
is blocked when it did not. `depends_on` and the health gate together give the
health-gated wave; neither feature needs to know about the other.

### Surfaces

- **Run plan / upcoming** ([ADR-0024](0024-upcoming-deploys-look-ahead.md)):
  `computeRunPlan` lists stacks in the topologically sorted order, so the
  header's "next up" trail matches the real deploy sequence.
- **Events/UI**: new `blocked` status (row styling / pill analogous to
  `queued`; details in UI_SPEC at implementation time). Metrics gain a
  `skipper_deploys_blocked_total{stack}` counter.
- **Docs**: `docs/user/configuration.md` gains the `depends_on` stack field and a
  short "Deploy ordering" section covering the failure/queue semantics and the
  `deploy_health_check` composition.

## Consequences

- The DB-before-app ordering is expressed declaratively and survives config
  reorders; a failed dependency now *stops* dependents instead of letting them
  race ahead, and the retry is automatic via the existing dirty-state paths.
- A blocked stack is a **delayed** deploy, never a lost one: hashes stay
  unrecorded, so every future sync retries until the chain deploys cleanly.
- Failure blast radius is per-subgraph: independent stacks are unaffected by a
  failing chain (unlike the NixOS-rebuild failure, which aborts the whole run
  because every stack may depend on the host configuration).
- A long chain behind a paused dependency accumulates in the pending registry —
  the queue drawer shows the entire held-back chain with reasons, which is the
  desired visibility, not a leak. A blocked stack's own base commit stays where
  it is, so its shown diff grows until the dependency is fixed; other stacks'
  bases move on independently (ADR-0061).
- A broken dependency does not fail again on every tick: its change is held or
  backs off ([ADR-0062](0062-held-changes.md),
  [ADR-0064](0064-failures-before-start-back-off-then-hold.md)). Its changed
  dependents are `blocked` on every run while the dependency's change is held or
  backing off, without a notification.
- **Use edges sparsely.** A hub edge like "every stack depends_on traefik"
  makes one bad ingress deploy block the entire host: dozens of pending
  entries and no availability gain — a
  blocked stack just keeps running its old version, which is also what it
  would have done deploying normally. Declare an edge only where deploying
  *before* the dependency is actually wrong, not wherever a runtime arrow
  exists (reverse-proxy discovery, scraping, dashboards are runtime couplings
  and need no edge).
- With `stack_discovery: false`, a bad `depends_on` stops skipper from starting.
  `skipper -validate` checks a config before it is rolled out.
- Self-heal is unaffected: `HealStack` restores the *currently deployed*
  version of a single stack, so ordering (a property of applying *new*
  versions) does not apply.
- Slightly more state per run: the orchestration loop tracks per-stack outcomes
  to evaluate edges; the graph itself is computed once per run from config.

## Alternatives considered

- **Numeric waves (`wave: 0/1/2`, ArgoCD sync-wave style).** Rejected: an
  integer orders but does not explain — the DB-app relationship is invisible,
  every new stack forces the operator to reason about the global numbering, and
  there is no natural edge along which to propagate failure ("block everything
  in later waves" punishes unrelated stacks; "block nothing" loses the point).
- **Document config-list order as the contract, add nothing.** Rejected: the
  order is already deterministic today, so the only thing this would add is
  prose. It leaves both gaps open — no declared intent, no failure edge.
- **Deploy dependents anyway, log a warning.** Rejected: ordering without
  gating breaks the operator's natural reading of `depends_on` — the one
  scenario that motivates the feature (failed DB migration, app deploys against
  the old schema) would still happen, now with a log line.
- **Abort the whole run on any failure (NixOS-rebuild style).** Rejected: too
  coarse — independent stacks would be held hostage by an unrelated failure.
  The rebuild aborts everything because the host system underlies every stack;
  no compose stack has that blast radius by default.
- **Let dependents overtake a queued dependency.** Rejected: autosync-pausing a
  database stack is precisely the "hold this back deliberately" signal; letting
  the app's change through inverts the declared order at the moment it matters
  most.
- **Runtime-health edge (block when the dependency is currently unhealthy,
  even if unchanged).** Rejected for this ADR: it entangles ordering with the
  health poller and duplicates self-heal's territory (ADR-0029). Deploy-outcome
  edges are decidable from the run itself, with no poller dependency and no
  UI-gating questions.
