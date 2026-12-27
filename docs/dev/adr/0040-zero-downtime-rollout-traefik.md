# ADR-0040: Zero-downtime rollout (Traefik), opt-in per service

Status: accepted (implemented, with the UI deploying sub-label)
Date: 2026-07-19

## Context

Every deploy today recreates a stack's containers in place:
`docker compose up -d --remove-orphans` (optionally followed by a readiness wait
and an HTTP probe, ADR-0022, ADR-0072). For a single-replica service that means the old container stops
before the new one serves — a few seconds of 502 on every image bump. For a
homelab web app behind Traefik that is the one visible rough edge of an
otherwise hands-off CD flow.

True zero-downtime needs three things, independent of the tool: overlap (old and
new run briefly together), a proxy that health-checks and drains, and an app
that tolerates two versions running for a moment. Kubernetes and Docker Swarm
both provide this, but adopting an orchestrator contradicts skipper-cd's premise
(a thin, single-host, compose-driven CD tool). The lightweight prior art is the
`docker-rollout` CLI plugin: scale a service up, wait for the new container's
healthcheck, let the reverse proxy shift traffic, then remove the old one — all
with plain `docker compose` and a proxy that load-balances across healthy
containers. skipper can implement the same dance itself.

The hard constraint is physical, not a design choice: two containers of one
service cannot share a published host port, and a service with an exclusive
volume lock (Postgres) cannot run twice. So zero-downtime applies only to
stateless services reachable purely through the proxy — never the whole stack.
This is why it must be **opt-in per service**, not a stack-wide mode.

Alternatives considered and rejected: a stack-wide `strategy: rollout` switch
with auto-detection of rollable services (magic; a wrong guess double-runs a
stateful service or fails cryptically); adopting Swarm (`docker stack deploy`
with `order: start-first` gives real rolling updates for free, but pulls in a
second orchestrator and `deploy:` semantics skipper otherwise ignores); a
Traefik API integration (skipper would have to model routers/labels — far more
coupling than relying on Traefik's stock docker-provider behaviour).

## Decision

An optional per-stack `rollout` section names the services that deploy with a
zero-downtime cutover instead of in-place recreate:

```yaml
stacks:
  - name: dashboard
    rollout:
      services: [web]
      health_timeout_seconds: 60   # optional
```

Rollout replaces exactly the `up` step of the per-stack sequence; pull, build,
`pre_deploy`/`post_deploy` hooks, the stack-level HTTP probe, on-demand stop, and
state save are all unchanged. `pre_deploy` still runs before anything is touched
(old version up → valid backup point); `post_deploy` runs after a successful
rollout against the new serving version. Non-listed services recreate in place as
today (correct for databases); listed services cut over one at a time:

```
up -d --remove-orphans <non-rolled services>          (in place, as today)
for each rolled service (sequentially):
  snapshot old container IDs (compose ps --format json --all)
  docker rm <stopped containers of svc>                    (compose would start them as the canary)
  up -d --remove-orphans --no-deps --no-recreate --scale <svc>=<n+1> <svc>  (start canary alongside old)
  wait canary healthy (poll ps, health_timeout_seconds)    (Traefik shifts traffic)
  docker stop <old> && docker rm <old>                     (Traefik deregisters)
```

Key decisions:

- **Per-service allowlist, validated at deploy time.** Eligibility is checked
  against the compose file before any container is touched: the service must
  exist, publish **no host `ports:`** (replicas would collide), set **no
  `container_name:`** (compose cannot scale a named container), and define a
  **`healthcheck:`** (the readiness signal). A violation fails the deploy with a
  clear message and a `failed` event — no cryptic docker error. `composeService`
  parsing is extended to read `ports:`/`container_name:`/`healthcheck:`.
- **skipper stays proxy-agnostic in code.** It implements only scale-up →
  wait-healthy → drain and relies on the proxy to discover the healthy canary,
  balance onto it, and deregister the drained container on its `die` event.
  Traefik does all three via its docker provider out of the box; no
  Traefik-specific code enters skipper. Traefik is the documented, tested
  prerequisite, not an integration.
- **Failure is zero-downtime by construction.** If the canary turns unhealthy or
  exits non-zero, skipper removes the canary and leaves the old
  container serving — the stack never went down. A canary still starting at the
  timeout is kept beside the old container and the change is held (ADR-0072). Removing
  a canary reuses `ErrRolledBack` →
  the `rolled_back` event/alert (identical *outcome*: stack on the old version),
  with **no new status**. If the deploy changed no other container, canary
  cleanup is the whole rollback. Otherwise the changed services are restored from
  Git, see [Restoring a failed rollout](#restoring-a-failed-rollout). Non-health
  docker errors mid-cutover take the same restore.
- **First deploy of a service** (no running container) skips the canary dance —
  a plain `up -d --remove-orphans --no-deps <svc>`, since nothing is serving to
  keep alive.
- **A stack with services skipper cannot name deploys in place.** A rollout names
  every service it ups, and skipper reads only the services of the stack's compose
  file. With `include:`, or with an auto-loaded override file that adds a service,
  uses `include:` or cannot be read, a named `up` would miss services and still
  record the change as deployed. Such a deploy logs a warning and runs the plain
  whole-stack `up -d --remove-orphans`, then `up -d --no-deps` with the services of
  the compose file named (see below). It then waits for the rolled services
  together, each on its own `healthcheck:`, for `health_timeout_seconds`, because the
  stack may have no gate (`deploy_health_check: false`, `on_demand_containers`) and
  the old container is already gone. The stack's own gate, if any, follows,
  also when a rolled service is still starting at the timeout: a slow start must not
  hide a decided failure of another service. A
  failure is rolled back and held like that of any deploy; the
  eligibility rules are still checked first. The cost: a relative `include:` cannot
  be restored, so after a failed deploy of such a stack the new containers stay.
  Refusing the rollout instead was rejected: stack discovery would exclude stacks
  that deploy today, and the check at discovery does not read the override.
- **A rolled service built from source behind an inactive profile is refused.**
  `compose build` without service names skips it, while the `up` that names it
  starts whatever image the tag holds, so the deploy would report success on an
  old build. The refusal names the service and its profiles. The check runs when
  a change is about to deploy, before the hold check, and its refusal is a
  standing configuration error (ADR-0055): reported once per message,
  `skipper_stack_config_error` raised, checked again on every run. It stores no
  hold, backoff or pending record: a refused change changes no container, no
  image and no line of `state.yaml`, so reverting it runs no command, and a hold
  that stood before stays. Whether a rolled service is active and whether it
  builds are compose's answers (`config --services`, then `config -- <service>`
  for each one that is not active), so a `build:` from `include:` or `extends:`
  counts and a failed read refuses. Converge, rollback and self-heal are not
  checked; a hold from before still converges with `up --build` and can start a
  build that never ran.
  Rejected: building such services by name. A build moves image tags, so undoing
  a failed one needs image IDs recorded in the state and tagged back, which
  cannot be done reliably for every case.
  Rejected: booking the refusal as a failed deploy. Its hold would be released
  by a revert through an ungated `up --build`.
- **Every whole-stack `up` of a rollout stack names its services:** an in-place
  deploy, a rollback restore, a revert converge, a roll-forward and a self-heal.
  A rollout ups the non-rolled services by name, so one behind an inactive profile
  runs, and compose leaves it out of an unnamed `up`: it would keep the failed
  version. So every service of the compose file runs, whatever its `profiles:`,
  except the rolled ones a restore leaves alone. One named `up` does it, keeping
  dependency order and recreating each container once; where skipper cannot name
  every service, the two `up`s above do. Naming only the profiled services that
  have a container was rejected: a service the rollout would start must also come
  back when its container is gone.
- **The build names them too.** `compose build` without names also leaves a
  service behind an inactive profile out, so it would start on the old image. A
  deploy of a rollout stack runs one named `build`; where skipper cannot name
  every service, a plain `build` and then a named one, and both `up`s of a revert
  carry `--build`. Refusing such a stack was rejected: it deploys today. So was
  `--profile '*'`, which would also build services of included files that no `up`
  starts.
- **Services deleted from Git are removed by every `up` of the rollout**
  (`--remove-orphans`), since a stack may have no service left outside it.
- **A stopped container never becomes the canary.** Compose starts a stopped
  container before it creates one, and after a crash between `docker stop` and
  `docker rm` that container is the old version. skipper removes the stopped
  containers of the service first; if that fails, the rollout fails before the
  canary starts. With no running container left, the plain `up` replaces them.
- **A `docker compose run` container is no replica.** `ps --all` lists these
  one-off containers too, so the rollout leaves out every container labelled
  `com.docker.compose.oneoff=True`: it is not scaled, drained, cleared or judged as
  the canary, and does not count as a change after a failure.
- **A cancelled run still drains.** Once the canary is healthy, the old container
  is removed also when shutdown cancels the run, within 2 minutes of the cancel.
  Without a cancel the removal has no limit, so a long `stop_grace_period` holds.
- **`rollout` is excluded from change detection** (Invariant 2): not a hashed
  input, and excluded from `Stack.ConfigHash` in discovery mode — joining
  `icon`/`self_heal`/`depends_on`/`hooks`. Switching a service to/from rollout
  shapes *how* a deploy applies, not *what* deploys, so it must not by itself
  redeploy an unchanged stack. Invariant 2's never-hash list gains `rollout`.
- **Sequential across rolled services.** Rolled services cut over one at a time;
  if a later one fails, the earlier ones are restored in place, with the usual
  short gap. Atomic multi-service cutover is out of scope (ArgoCD sync-wave
  territory); the typical `rollout.services` is a single frontend service.

Reading container IDs needs command output, which the deploy `Runner` interface
lacks (`Run` is fire-and-forget). `command.ShellRunner` already has an `Output`
method (used by `internal/health`/`orphans`/`applink`); rollout wires the same
runner through a small consumer-side `Outputter` interface in `internal/deploy`
and parses `compose ps --format json` with a small local parser — no real docker
in tests.

## Consequences

- Zero-downtime for the services that need it, with one config block, no
  orchestrator, and no change to how deploys are triggered (still git-driven).
  A failed canary never drops its service — a genuine improvement over the
  recreate path's git-restore rollback, which briefly does.
- **Verified on real Traefik (v3.7.7, host-b, 2026-07-19).** A real cutover
  confirmed the mechanics end-to-end, and surfaced a drain-edge race: "canary
  healthy" (docker healthcheck) precedes "proxy is routing to the new container".
  An optional **`drain_seconds`** (docker-rollout's `--wait-after-healthy`) was
  added — skipper holds the old container that long after the canary is healthy
  before removing it. With `drain_seconds` + a Traefik retry middleware a cutover
  drops from ~1–2 s of `502`s (in-place recreate) to at most a single sub-second
  blip; the residual is a Traefik/Docker network-reconfiguration transient on
  backend removal, at the noise floor and not eliminable from skipper's
  proxy-agnostic side. Effectively-zero, not mathematically-zero, downtime.
- **Traefik (or an equivalent health-aware, drain-on-stop docker-provider
  proxy) is a hard prerequisite** for rolled services, documented next to the
  config reference. A rolled service with a published host port or no
  healthcheck is refused at deploy time, not silently degraded.
- Rollout runs under the deploy mutex (Invariant 7) like everything else; the
  canary wait extends a rolled stack's deploy by up to `health_timeout_seconds`.
  That is the accepted cost of overlap, bounded by the timeout.
- `compose ps` parsing and container-ID tracking add a small amount of
  runtime-state inspection to a package that has so far only *applied* compose
  files — kept isolated in `rollout.go` and validated against the same
  `--format json` output the health poller already consumes.
- The stack-level `deploy_health_check.url` probe still runs once after all cutovers.
  Rolled services should rely on their compose `healthcheck:`; `deploy_health_check.url`
  is documented as the whole-stack smoke test to avoid confusing double-gating.
- Multi-service atomic cutover, connection-draining tuning (`drain_seconds`),
  and multi-replica scale management are explicitly deferred (see spec Open
  Questions) — the homelab single-frontend case is served first.

## References

- Spec: `docs/dev/zero-downtime-rollout-spec.md`
- Prior art: the `docker-rollout` docker CLI plugin (scale-up → wait → drain).
- Builds on: ADR-0004 (rollback via old compose from git), ADR-0022
  (health-check-gated rollback), ADR-0032 (deploy ordering / `depends_on`),
  ADR-0034 (stack discovery / `ConfigHash`), ADR-0038 (hooks — the
  excluded-from-hashing precedent).

## Restoring a failed rollout

`rolled_back` promises that every service of the stack runs the previous version.
Canary cleanup alone keeps that promise only for the rolled service: the services
outside the rollout were already upped to the new version, and earlier rolled
services were already switched.

skipper therefore lists the stack's containers (`compose ps --format json --all`)
before the rollout and again when it fails, and compares the container IDs per
service (a stopped container the rollout cleared away before a canary does not count):

- **Nothing changed:** `rolled_back` without a restore, also with rollback
  disabled. The baseline stays, since the recorded containers still run, and
  `possibly_running` stays as it was before the rollout.
- **An earlier failed deploy may have left its version running** (the stack is
  `unrestored`, or `possibly_running` lists a commit other than its base; a
  successful restore leaves only the base there): the comparison proves nothing,
  since a kept canary was there before and after. The whole stack is restored,
  also when nothing changed; compose removes the kept canary first and leaves a
  container of the base version alone. Without a restore the deploy is `failed`,
  and the error adds that more services may run the earlier version.
- **Something changed:** the regular git-restore rollback (ADR-0004), limited to
  the services that need it: `up -d --remove-orphans --no-deps -- <services>` from
  the base commit. It leaves out each rolled service whose old containers all still
  run. An up of the whole stack could replace them for no reason, for example
  with a freshly built image or a moved tag, and that image just failed. Services
  only the failed version declared are removed as orphans. If no other service is
  left to name, the up runs with `--no-recreate` and only removes orphans.
- **No restore** (rollback disabled, beyond `patch_only`, no base commit, or the
  restore fails without a gate): the deploy is `failed` and the error names the
  services left on the new version and those it removed. With a gate, a failing
  restore is `rolled_back_unhealthy` and names no services.
- **A listing fails:** which containers changed is unknown, so the whole stack is
  restored, and an error names every service the deploy upped or switched.
  The whole stack is also restored when its compose files use `include:`, since
  skipper does not know the included services.

If the restored services are unhealthy after a failed canary, skipper does not
roll forward (ADR-0072): that would replace the container that still serves with
a version already seen unhealthy. The deploy is `rolled_back_unhealthy`.
When another failure does lead to a roll-forward, also after a stack deployed in
place, every rolled service must become healthy again as part of it.

A canary still starting is not a decided failure: `failed`, held, nothing
restored, and the error names the services already switched.
