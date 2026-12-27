# ADR-0029: Runtime drift self-heal via corrective redeploy

Status: accepted
Date: 2026-07-16

## Context

skipper converges the host toward **git desired state** from three triggers (startup sync, the webhook [ADR-0009](0009-webhook-branch-filter.md), the periodic reconcile [ADR-0028](0028-periodic-reconcile-loop.md)). None of them looks at whether the containers are up and healthy. Since [ADR-0027](0027-live-stack-health-in-ui.md) skipper knows that (the health poller rolls each stack up to `healthy`/`unhealthy`/`starting`/`stopped`/`unknown`), but the knowledge is display-only: a stack that turns `unhealthy`, or has a container `docker stop`'d out of band, stays broken until a human pushes something.

Docker's `restart:` policy is the correct first line of defence and covers a plain crash. Self-heal earns its place only on what the policy does not cover:

1. A container removed or stopped out of band (a policy cannot recreate it); `compose up -d` does.
2. A container that exhausted its restart policy.
3. An `unhealthy` healthcheck, which does not make the container exit, so `restart:` never fires.
4. A partial stack where one service is missing; `up -d` reconciles the whole project.

The value is real but narrow and additive, which drives every scoping decision below.

## Decision

An **opt-in, per-stack self-heal**: when the health poller reports a stack degraded for a sustained window, run a corrective `docker compose up -d` for that stack to restore its **recorded** version, guarded by a debounce, a cooldown and a max-attempts circuit breaker. Off by default.

### A restore, not a deploy

The heal is a plain `up -d`, not a gated deploy and not a rollback. It adds `--force-recreate` only when a failed, not cleanly rolled back change had changed one of the stack's networks (ADR-0078). Change detection would do nothing (git has not changed), and a rollback would move the stack to an older commit than git wants. Only a git deploy changes *what* is deployed; self-heal changes *whether it is running*.

**It heals the recorded version, not the clone's HEAD.** The clone and the deployed version differ whenever a change is pending (queued behind an autosync pause, or held after a failure, [ADR-0062](0062-held-changes.md)); applying the clone would bring a held, known-bad version back without approval, hooks, pull, gate or rollback. `HealStack` compares the clone's tracked inputs with the hashes recorded for the stack:

- **Equal:** heal from the clone.
- **Only the compose file or the auto-loaded override file differs:** restore them from the stack's base commit ([ADR-0061](0061-per-stack-rollback-base.md)) into temp files, as a rollback does ([ADR-0004](0004-rollback-via-old-compose-file-from-git.md)), and heal from that (the common case: a queued or held image bump). When the override differs, the restored one must match the recorded hash, or, for a state that records none, must not be the pending file itself: Git has no old version of an untracked override, so its pending change defers the heal.
- **Only these files differ, but the failed new version was left running** (`unrestored` in `state.yaml`: rollback off, an update beyond `patch_only`, or a gate that ran out while still starting): the heal is declined with `ErrHealDeferred`. Restoring the old version is what the skipped rollback prevents (ADR-0050, ADR-0074). It ends when a push, a retry or a revert settles the stack.
- **Anything else differs, or nothing is recorded:** the deployed version cannot be rebuilt from these files; the heal is declined (`ErrHealDeferred`), spends no attempt and is logged once per outage. A failure to read the base commit is a failed attempt, not a deferral.

Self-heal is independent of the autosync pause: a paused stack with `self_heal: true` is still healed, to the version it runs.

### Detection: sustained degradation

The consumer fires when a stack is `unhealthy` or unexpectedly `stopped` for `min_unhealthy_polls` consecutive polls (default 3), so skipper does not race Docker's own restart. `starting`, `unknown` and an *expected* `stopped` never trigger. Idle `on_demand_containers` are expected: the engine re-rolls the snapshot's per-service statuses (which carry the `on_demand` flag), skipping any stopped on-demand container, with the same precedence the health package uses. A stack made only of idle on-demand containers reads healthy and its drift list omits them; a genuinely down non-on-demand service still heals. A fully-down stack with no per-service detail falls back to the rolled-up status.

### Circuit breaker and recovery

- A heal that leaves the stack degraded counts as a failed attempt; after `max_attempts` (default 3) skipper stops and emits one `heal_exhausted` event, leaving the stack reported `unhealthy`.
- `cooldown_seconds` (default 60) paces attempts.
- The counter resets when a real git deploy of the stack happens.
- **An outage ends after `min_unhealthy_polls` consecutive healthy polls**, the same count that starts one, so a stack that flaps healthy for one poll does not get a fresh budget each time.
- Per-stack state of a stack the poller no longer reports, or that is no longer opted in, is dropped on the next poll.

### `healed` means the stack came back

`HealStack` emits nothing itself: compose exiting 0 only proves the request was accepted (a crash-looping container is "up" again within milliseconds). The engine reports `healed` through `OnHealed` (wired to `Deployer.EmitHealed`) when later polls classify the stack healthy after at least one corrective redeploy and before self-heal gave up. There is one `healed` event per outage; its duration runs from the first redeploy to the first healthy poll of the recovery, and its drift is what that first redeploy reacted to. No `healed` follows a recovery after `heal_exhausted` (attributed to whoever fixed it) or a recovery without a redeploy (a blip under the debounce).

The event carries the services degraded when the heal fired (`DriftedService{name, status}`, `unhealthy`/`stopped`), taken from the snapshot the engine already consumed. It is small, so it rides the SSE payload directly. The UI row shows a self-heal badge that expands a bound panel with the explanation and the drifted-service list (`internal/ui/UI_SPEC.md`).

### Serialization and reuse

A heal takes the same deploy mutex as every deploy source (Invariant 7) and reuses the single-stack compose invocation (`runDockerCompose`) with the stack's compose path and `--project-directory`. The `healed` and `heal_exhausted` events let the timeline and notifications ([ADR-0020](0020-outbound-deploy-notifications.md)) tell a heal from a git deploy.

### Shutdown

A heal is a deploy, so shutdown treats it like one ([ADR-0014](0014-nixos-rebuild-in-transient-systemd-unit.md)):

- A heal in progress runs on the run context: it survives the signal and is cancelled only once the drain grace period is over.
- The signal, or a server failure, ends the poll context, which the engine checks before each stack: no further heal starts.
- A skipped or cancelled heal spends no attempt, emits no `heal_exhausted` and sends no notification.
- The drain waits for the health poller to return before it waits for the deploy mutex, so a heal that has not yet taken the mutex is covered too.

### The poller runs headless when self-heal is on

The poller is otherwise UI- and subscriber-gated ([ADR-0027](0027-live-stack-health-in-ui.md)), which is wrong for a correctness feature on an unattended host. It is instantiated whenever `self_heal` is on or the UI health feed is on; the subscriber gate guards only the display publish, never the heal evaluation. Cadence rides `runtime_health_poll_interval_seconds`.

### Configuration

`self_heal` is a per-stack boolean with a global default (the autosync shape, [ADR-0016](0016-autosync-and-queue-via-leave-dirty.md)), default off; the pacing constants have fixed defaults overridable globally.

## Consequences

- A stopped, removed or unhealthy own-stack recovers without a human, within `min_unhealthy_polls` intervals.
- It is the first trigger that acts on runtime state rather than git, a genuine scope extension, hence off by default.
- Bounded and non-destructive: at most `max_attempts` corrective `up`s per outage, never a version change, never a loop, never a stack that did not opt in.
- Overlap with `restart:` is accepted: Docker usually wins the race below the debounce.
- Enabling it adds one health poll per interval on headless hosts, two docker calls whatever the stack count ([ADR-0069](0069-health-poll-batches-container-state.md)).

## Alternatives considered

- **Rely on `restart:` policies alone.** Right for a plain crash; cannot cover the four cases above. Anyone content with it leaves `self_heal` off.
- **Fold it into the reconcile loop.** The two reconcile against different sources (git tip vs. container state); ADR-0028's argument is that the loop only does what a push would do, which a runtime-driven `up` on unchanged git would violate.
- **Heal through the gated deploy path with rollback.** There is no newer version to roll back from.
- **No circuit breaker.** An app-level fault `up` cannot fix would become an infinite churn-and-event-spam loop.
- **On by default.** It acts on container runtime and can surprise an operator who stopped a container on purpose.
- **Detect-and-notify only.** Reintroduces the manual step; `heal_exhausted` already provides that alert where auto-heal cannot help.
- **A `docker events` stream instead of polling.** Lower latency, but a long-lived subprocess and an open-ended feed (the trade ADR-0027 declined).
