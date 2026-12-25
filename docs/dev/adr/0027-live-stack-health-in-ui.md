# ADR-0027: Live stack health in the UI

Status: accepted
Date: 2026-07-15

## Context

skipper-cd knows whether a *deploy* succeeded, and — with `deploy_health_check`
([ADR-0022](0022-health-check-gated-rollback.md)) — whether a stack was healthy
*at the moment it was deployed*. It has no view of a stack's health **afterwards**:
a container that crash-loops or turns `unhealthy` an hour after a green deploy is
invisible in the UI until the next push.

ArgoCD sets the expectation here: it continuously shows the live health of the
resources **it manages**, next to their sync status. The parallel for skipper is
to show the live health of **its own stacks** (the compose projects it deploys)
in the dashboard. That is squarely a *visualization* feature and fits skipper's
viz-only scope — it displays state, it does not trigger or reconcile anything.

This is deliberately narrower than the homelab's separate `system-monitor`
service, and the two are meant to coexist:

| | this feature (skipper) | system-monitor |
|---|---|---|
| Watch surface | **only skipper's own stacks** | **all** host containers |
| Trigger | the runtime-health poll | standalone daemon |
| Node boot/shutdown events | no | yes |
| Alerting / cooldowns | own stacks only, in `health_watch` ([ADR-0031](0031-notify-on-own-stack-health-change.md)) | yes |

So the ArgoCD analogy justifies the *display* of own-stack health; the host-wide
watchdog, OS-lifecycle events, and the alerting state machine stay in
system-monitor. See the scope boundary in the Consequences.

## Decision

Add a read-only, **UI-gated health poller** that reports the runtime health of
skipper's own stacks as a new SSE `health` snapshot, shown per stack
in the UI.

### Reading health

Docker does not push state, so health is **polled**. One poll reads every stack's
containers with one `docker ps` and one `docker inspect`, matched to a stack by
the compose `working_dir` label ([ADR-0069](0069-health-poll-batches-container-state.md));
that label carries the project directory the deploy path passes (Invariant 1), so
the poller never guesses a project name. The poller consumes a small
output-capturing interface, faked in tests per
[ADR-0003](0003-runner-abstraction-and-fake-based-tests.md).

A service's container state (`running`/`exited`/`restarting`) and health
(`healthy`/`unhealthy`/`starting`/none) are rolled up into one per-stack status:

- `healthy` — every service running, and every service with a healthcheck healthy
- `unhealthy` — any service `unhealthy`, `restarting`, or unexpectedly `exited`
- `starting` — any service still `starting` (and none unhealthy)
- `stopped` — no running containers for the project
- `unknown` — docker or its output could not be read

"Unexpectedly `exited`" excludes a stack's `on_demand_containers`. skipper stops
those itself after the deploy — often via SIGKILL, so they exit non-zero — and the
on-demand scheduler restarts them on request; an exited on-demand container
therefore classifies as `stopped` (any exit code), and the per-service panel labels
it `on-demand`. A *running* on-demand container classifies as usual, and a
`restarting`/`unhealthy` one is still a real failure.

The row shows the rollup; the per-service detail is available on demand (see UI
surface).

### UI-gated polling, unless a watcher needs it

Without self-heal or `health_watch`, the poller runs only when the UI is enabled,
and its periodic poll only while **at least one SSE subscriber** is connected, so
an unattended host does not poll docker on a timer forever. A connecting client
triggers a poll unless the last one is under five seconds old, and every deploy
run triggers one at its end, subscriber or not. Self-heal
([ADR-0029](0029-runtime-drift-self-heal.md)) and the health watch
([ADR-0031](0031-notify-on-own-stack-health-change.md)) consume the same snapshots
and must work unattended, so with either enabled the periodic poll runs headless.

The interval is `runtime_health_poll_interval_seconds` (default 30; `0` disables
the feature). There is deliberately **no separate enable/disable boolean**: the
gates and the `0` already cover "off".

### The `health` SSE snapshot

`HealthSnapshot{ Stacks map[string]StackHealth }` is published over the existing
state-event stream (alongside `autosync`/`queue`/`upcoming`), and the latest
snapshot is served as SSE initial state so a client connecting sees current health
immediately — the same pattern the run plan uses. `_nixos` is not a compose
project and carries no health.

### UI surface

The stack's one row in the Stacks view says its health in its state word and, in
the same column, as a muted `<healthy> of <all>` service count. Health colours are
a semantic tier of their own (`--h-*`), distinct from the accent and the deploy
status colours. The per-service breakdown is the Containers tab of the
stack's detail panel, tinted in the rolled-up status.

**Deploy rows carry no pill.** The deploy table is an event log, while health is one
*current* value per stack; a pill there would read as the health of that past
deploy. An unhealthy stack is instead listed on the Now page and counted on its tab,
the one place that announces it. That page is also the only announcement of what
has no stack row: a failed system phase and a stack its configuration leaves out.
The server publishes which of these stand (`failing` in the `stacks` snapshot),
since the event history cannot say it: `_config` and `_project_dir` record no
success, and a `_nixos` run with nothing left to rebuild records nothing. A
`_nixos` failure ends with a successful rebuild or with nothing left to rebuild;
failed units after an applied switch end only with a successful rebuild, because
an unchanged system says nothing about them. The list is rebuilt by the runs after
a restart, and a `_nixos` failure is restored from the audit log. The one exception is its newest
successful deploy, whose badge reads "deployed, not healthy" while the stack is
`unhealthy`: a plain `success` there would contradict what runs now.

The surface is read-only — it shows health, it does not restart or redeploy
anything. Details are in `internal/ui/UI_SPEC.md` (Stack health).

## Consequences

- The dashboard answers "is this stack still healthy?" continuously, not just at
  deploy time — the main gap versus ArgoCD's app view is closed for skipper's own
  stacks.
- The deploy path is untouched: the poller is a separate read-only consumer, so
  the change-detection, ordering, and rollback invariants are unaffected.
- Polling reuses the deploy's compose identity, so it cannot drift from what was
  actually deployed; a parse failure degrades to `unknown`, never a false
  `unhealthy`.
- **Scope boundary (the reason this ADR exists).** This feature covers *only*
  skipper's own stacks and is *display-only*. It deliberately does **not** watch
  arbitrary host containers or emit node boot/shutdown notifications — those
  remain system-monitor's job. Alerting on a health *change* of an own stack is a
  separate decision ([ADR-0031](0031-notify-on-own-stack-health-change.md)).

## Alternatives considered

- **Fold system-monitor into skipper.** Rejected: it is a host-wide watchdog with
  a different lifecycle, watch surface, Docker-API access model, and an alerting
  state machine — a whole subsystem, against "small packages, one job", and beyond
  skipper's viz scope. Only the *display of own-stack health* is the in-scope part.
- **Poll unconditionally while the UI is enabled.** Simpler, but runs
  docker reads on a timer forever even when no one has the dashboard open.
  Subscriber-gating keeps the "do no work nobody watches" property of ADR-0024 at
  the cost of a trivial `HasSubscribers` signal on the broadcaster.
- **One `docker compose ps` per stack.** Reuses the deploy path's compose
  invocation, but costs a compose process per stack and interval; the batched read
  replaced it ([ADR-0069](0069-health-poll-batches-container-state.md)).
- **Push health from a compose/Docker event stream** (`docker events`). A live
  stream avoids polling but means holding a long-lived subprocess and parsing an
  open-ended event feed through the Runner abstraction — more moving parts than a
  cheap periodic `ps` for a homelab-scale stack count. Polling is revisited only
  if the interval ever needs to be near-real-time.
