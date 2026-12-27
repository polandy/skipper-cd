# Feature Spec: Zero-Downtime Rollout (Traefik)

Status: implemented (backend + UI)
Date: 2026-07-19

## Goal

An opt-in, per-service **zero-downtime deploy strategy** for stacks fronted by a
reverse proxy that load-balances across healthy containers (Traefik is the
supported one). Instead of recreating a service in place — the current
`up -d --remove-orphans`, which stops the old container before the new one
serves — skipper starts the new version *alongside* the old, waits for it to
become healthy, lets the proxy shift traffic to it, and only then removes the
old container. There is never a moment with zero serving containers.

The motivating case: a homelab web app (e.g. a dashboard, `*arr`, Nextcloud
frontend) behind Traefik that today blinks 502 for a few seconds on every image
bump. The user wants that gap gone for the services where it matters, without
adopting an orchestrator (Kubernetes/Swarm) and without changing how deploys are
triggered (still git-driven).

Non-goals:

- **Stateful / single-instance services.** A service with an exclusive volume
  lock (Postgres, SQLite) or a published host port cannot run two replicas.
  Rollout is opt-in per service precisely so the DB in the same stack keeps its
  normal in-place recreate.
- **A proxy abstraction.** skipper does not talk to Traefik's API, write labels,
  or model routers. It relies only on Traefik's own docker-provider behaviour
  (discover healthy containers, load-balance across them, deregister on the
  container `die` event). Any proxy with that behaviour works; Traefik is what we
  document, test against, and name.
- **Atomic cutover across multiple rolled services.** Rolled services roll
  sequentially; a failure restores the earlier ones in place, with a short gap
  (see Decisions #3). Cross-service atomic cutover is ArgoCD sync-wave
  territory, out of scope.
- **Multi-replica scale management.** Rollout assumes the steady state is one
  container per rolled service (the homelab norm) and cuts over 1→canary→1. It
  is not a `deploy.replicas` autoscaler.
- **Manual/triggered rollout.** Like every other deploy, it runs only when the
  stack's tracked inputs change. No UI button (skipper stays git-driven).

## User model

```yaml
# skipper.yaml (per-stack)
stacks:
  - name: dashboard
    rollout:
      services: [web]              # only these roll; every other service recreates normally
      health_timeout_seconds: 60   # optional; per rolled service; default = deploy_health_check timeout, else the healthcheck budget
      drain_seconds: 5             # optional; wait after canary healthy before draining the old container
```

- **`rollout.services`** is an explicit allowlist of compose service names. A
  service is eligible only if it is (a) reachable purely through the proxy —
  **no published host `ports:`** (two replicas would collide on the port), and
  (b) has a compose **`healthcheck:`** (the readiness signal skipper waits on).
  Both are checked at deploy time (see Semantics); a violation fails the deploy
  with a clear message rather than letting docker error cryptically.
- Services **not** listed deploy exactly as today (in-place recreate). This is
  correct for databases and anything else that cannot run two instances.
- `health_timeout_seconds` bounds how long skipper waits for a canary to turn
  healthy before treating the rollout as failed. It falls back to the stack's
  resolved `deploy_health_check` timeout, else the compose healthcheck budget
  (ADR-0072, at least 60s). A value below the budget logs a warning.

## Semantics

Rollout replaces exactly one step of the per-stack sequence — the `up` block in
`deployStackIfChanged` (`deploy.go`, the `up -d --remove-orphans` +
`--wait`/probe leg). Everything else is unchanged, **including hooks**:

```
pre_deploy hooks                     ── unchanged; runs while the OLD version is still up (backup point)
  → pull (if images changed) → build (if a service has `build:`)
  → APPLY:                              ── rollout replaces the plain `up` here
      include: or an override adding services? → up -d --remove-orphans, wait for the rolled services, no rollout
      up -d --remove-orphans <non-rolled services>   (in-place, as today)
      for each rolled service (sequentially):
        rollOne(service)
  → HTTP probe (if deploy_health_check.url)   ── stack-level gate 2, unchanged
  → post_deploy hooks                  ── unchanged; runs against the new serving version
  → stop on-demand containers → record hashes/images → save state
```

**A changed network of the stack skips the rollout for that deploy.** Compose
replaces the network by stopping every container on it, so no old version is
left to serve beside a canary. The whole stack is recreated in place with
`up -d --remove-orphans --force-recreate`. The rolled services are then named and
waited for as in a stack that deploys in place, described below, and the usual
gates follow ([ADR-0078](adr/0078-changed-network-recreates-containers.md)).

**A stack with services skipper cannot name deploys in place.** skipper reads the
services of the stack's `docker-compose.yml` only. If that file uses `include:`,
or an override file compose loads by itself adds a service, uses `include:` or
cannot be read, the deploy logs a warning and runs `up -d --remove-orphans` for
the whole stack instead of rolling. With a `project_directory` compose loads no
override, so none is looked at. The eligibility rules below are checked first and
still fail the deploy.

**A whole-stack `up` that applies a version is followed by one that names the rolled
services** (`up -d --no-deps -- <services>`): in an in-place deploy, a whole-stack
restore, the roll-forward and the converge after a revert. Compose leaves a service
behind an inactive `profiles:` entry out of an `up` that does not name it, so its
old container would keep running and pass for the healthy new one. Any other
service already has its new container, so the second `up` recreates nothing. A service the restored version does not
declare is not named.

After those `up`s skipper waits for all rolled services together, each on its own
`healthcheck:`, for the canary's timeout once (`rollout.health_timeout_seconds`
or its default), also when the stack has no gate (`deploy_health_check: false`, or
`on_demand_containers` without an explicit one). Every container of the service
must be `healthy`:

- An unhealthy or crashed container, or none that becomes healthy: rolled back
  from Git and held, like any failed deploy.
- Still starting at the timeout, with no such failure in another rolled service:
  the stack's gate, if it has one, still waits for the whole stack, up to its own
  timeout. If it finds a decided failure, for example a crashed included service,
  the deploy is rolled back and held. Otherwise it is `failed` and held, not rolled
  back, even if the service became healthy during that wait. The HTTP probe and the
  `post_deploy` hooks do not run, since a slow start would fail them.

Once every rolled service is healthy, the stack's gate, if it has one, the HTTP
probe and the `post_deploy` hooks follow. A relative `include:` cannot be
restored, so a failed deploy of such a stack leaves the new containers running.

`pre_deploy` still runs first, before any container is touched — the old
container is still up, so a backup captures the running old version exactly as
with recreate (ADR-0038). Rollout keeps the old container alive *longer* (through
the canary phase), but the hook position does not move. On a canary failure
skipper returns before `post_deploy`, so post hooks correctly do not run — same
as a recreate rollback. Non-rolled services go up first (their changes apply —
brief downtime is inherent and unavoidable for a single-instance service), then
each rolled service cuts over with no gap.

### `rollOne(service)` — the cutover

1. **Snapshot** the service's current container IDs via
   `docker compose ps --format json --all <service>`. Call the running set *old*.
   Every listing of the rollout leaves out one-off containers (`docker compose run`,
   label `com.docker.compose.oneoff=True`); they are neither old nor canary.
   - If *old* is empty (first-ever deploy of this service, or all its containers
     are stopped), there is nothing to keep alive: run a plain
     `up -d --remove-orphans --no-deps <service>` and return. No canary,
     no downtime concern — it was not serving.
   - Otherwise remove the service's stopped containers (`exited`, `created`,
     `dead`) with `docker rm`. Compose would start one of them instead of creating
     the canary, and it can be the old version of a rollout that was cut off
     between `docker stop` and `docker rm`. If a removal fails, the rollout fails
     before the canary starts.
2. **Start the canary** without touching the old container:
   `docker compose up -d --remove-orphans --no-deps --no-recreate --scale <service>=<n+1> <service>`
   (n = number of old containers, normally 1). Compose creates another container
   from the *new* definition; `--no-recreate` leaves the old one running;
   `--no-deps` avoids re-touching dependencies already brought up above;
   `--remove-orphans` removes services deleted from Git, also when no service is
   left outside the rollout.
3. **Wait for the canary to become healthy**: poll `compose ps --format json`
   for the new container ID (the one not in *old*) until its `Health` is
   `healthy`, or `health_timeout_seconds` elapses. Traefik discovers the healthy
   canary and begins load-balancing onto it during this window.
4. **Drain the old container**: `docker stop <old-id>` then `docker rm <old-id>`.
   Traefik deregisters it on the `die` event; from here only the new version
   serves. (`stop` respects the container's stop-grace so in-flight requests
   finish.) A shutdown that cancels the run ends the `drain_seconds` wait but not
   the drain: `stop` and `rm` still run, for at most 2 minutes after the cancel.

Compose scale bookkeeping is intentionally not reconciled with a trailing `up`:
the next full deploy resets container naming, and a reconcile risks re-creating a
second container from the freed name index. The service ends on one new
container.

### Failure = zero-downtime by construction

If the canary turns unhealthy or exits non-zero (step 3, decided at once), or
no canary appears within the timeout, skipper **removes the canary** (`docker stop`/`rm` the new container IDs, i.e. every
container *not* in *old*) and leaves the old container untouched — it never
stopped serving. The rolled service has **no downtime even on failure**, which is
strictly better than the recreate path's git-restore rollback (that one briefly
drops the service).

The rest of the stack may already run the new version. skipper compares the
stack's container IDs from before the rollout with those after the failure:

- **No other container changed** (a stopped container cleared away in step 1 does
  not count): nothing is restored. The deploy is
  `rolled_back`, also with rollback disabled.
- **Others changed** (services outside the rollout, or rolled services already
  switched): they are restored from the base commit with
  `up -d --remove-orphans --no-deps -- <services>`, which also removes services
  the failed version added. Rolled services whose old container still runs are left
  out, so it is not restarted. The deploy is `rolled_back`.
- **An earlier failed deploy may have left its version running** (in
  `state.yaml` the stack is `unrestored`, or `possibly_running` lists a commit
  other than its base; for example a canary kept while still starting): the whole stack is restored with `up -d --remove-orphans`, even if
  this deploy changed nothing else. It removes the kept canary.
  After a successful restore only the base commit is listed, so this does not apply.
- **Rollback is disabled, or nothing can be restored** (no base commit, or the
  old files cannot be read): the deploy is `failed`,
  and the error adds `services left on the new version: …` and, if any,
  `services the new version removed: …`, or that an earlier failed deploy may
  have left more services on its version.
- **The restoring `up` fails or the restored services are unhealthy:** with a
  health gate, which the required `healthcheck:` normally implies, the deploy is
  `rolled_back_unhealthy` and the error names no services. Without a gate a
  failing `up` is `failed` and names them as above.

There is no roll-forward after an unhealthy canary. In every other roll-forward of
a stack with a rollout (ADR-0072), each rolled service must become `healthy` within
the canary's timeout before the gate runs: the gate alone takes a container that
exits 0, or that reports no health, as ready. The full rules, including an
unreadable container list, are in
[ADR-0040](adr/0040-zero-downtime-rollout-traefik.md#restoring-a-failed-rollout).

This maps onto the existing terminal semantics with **no new event status**. A
failure of the docker/compose commands themselves mid-cutover (not a health
verdict) takes the same restore, so there is always a defined recovery.

A canary still `starting` when the timeout runs out is undecided (ADR-0072): it is **kept** beside the old container, and the deploy
is `failed` and held, never `rolled_back`. A retry rolls again: the kept canary
counts as old and is drained with the original container.

### Compose-level validation

The rollout eligibility rules — for each name in `rollout.services`:

- it **exists** in the compose file → else fail (`service %q is not defined in docker-compose.yml`);
- it has **no published `ports:`** → else fail (`publishes host ports; cannot run two replicas — route it via the proxy instead`);
- it sets **no `container_name:`** → else fail (compose cannot scale a named container);
- it defines a **`healthcheck:`** → else fail (`no healthcheck; rollout needs a readiness signal`).

live in one place: `config.ValidateRolloutServices(services, *compose.File)`. It
is the single source of the rules, called from two spots:

- **deploy time** (`internal/deploy`, every mode): before any container is
  touched, so a violation fails fast with a `failed` event — same shape as a
  `pre_deploy` hook failure. In host-config mode this is the only check (the repo
  clone does not exist at config-load, so it cannot run at startup).
- **discovery time** (`config.LoadRepoStacks`, stack-discovery mode only): the
  clone is present there, so each rolled stack is validated on **every sync**. A
  violation becomes an entry-level `StackError` surfaced on the stack's row, not
  only when it next redeploys. This matters because `rollout` is excluded from
  change detection — editing it never triggers the redeploy the deploy-time check
  would ride on. Discovery also parses every stack's compose (a broken one is a
  `StackError`) and checks that relative `env_files`/`watch_dirs` exist.

Both callers parse the compose via the shared **`internal/compose`** package
(`compose.Parse` + `compose.Service` predicates), so there is one parser and one
set of eligibility rules — no duplication between `config` and `deploy`. The
deploy path wraps `compose.File` in its own `composeFile` for its image/build
helpers.

## Change detection

`rollout` is **excluded from hashing** (Invariant 2). It is not a hashed input,
and in stack-discovery mode it is **excluded from `Stack.ConfigHash`**, joining
`icon`/`self_heal`/`depends_on`/`hooks` on that list: it shapes *how* a deploy
applies, not *what* is deployed. Switching a service from recreate to rollout —
or back — must not by itself redeploy an otherwise-unchanged stack. The new
strategy takes effect on the stack's next real deploy. Invariant 2's never-hash
list gains `rollout`.

## Package layout

- `internal/config`: a `Rollout *Rollout` field on `Stack`
  (`Services []string`, `HealthTimeoutSeconds int`, `DrainSeconds int`). Load-time
  validation: non-empty `services`, no blank/whitespace names,
  `health_timeout_seconds >= 0`, `drain_seconds >= 0`.
  Mirrored in `repo.go`'s override struct for discovery mode, and **left out** of
  `stackConfigHash`'s hashed set.
- `internal/deploy/rollout.go`: `rollout(ctx, run, compose, state)` orchestrating
  "up non-rolled → rollService per rolled", and `rollService(ctx, run, service,
  timeout)` implementing the four-step cutover, plus `serviceContainers` (ps read)
  and `removeContainers` (stop+rm).
- `internal/deploy/rolloutrestore.go`: the container snapshots before and after,
  the restore limited to what changed, and the services an error names.
- **Output-capable runner.** The current `deploy.Runner` (alias of
  `command.Runner`) only has `Run` (fire-and-forget); reading container IDs needs
  `Output`. `command.ShellRunner` already has an `Output` method
  (`internal/command/runner.go`), used by `internal/health`/`orphans`/`applink`
  via their own `Outputter` interfaces. deploy adds the same consumer-side
  interface + a `Outputter` Config field, wired to a `command.ShellRunner` in
  main. Tests inject a fake. `docker compose ps --format json` is parsed by a
  small local parser (ID/Name/Service/State/Health) — deploy stays
  self-contained rather than reaching into `internal/health`'s unexported types.
- No new package: rollout is meaningless outside a deploy, like hooks.

## Testing

Table tests with the recording Runner + a fake `Output` returning canned
`compose ps --format json`, asserting exact argv sequences:

- **Happy path**: snapshot ps → `up --scale=2 --no-recreate --no-deps` →
  poll ps until healthy → `stop`+`rm` old id → done. Assert the old id is the one
  removed and the new id survives.
- **First deploy** (empty old set): plain `up -d --remove-orphans --no-deps <svc>`, no scale, no
  stop/rm.
- **Canary unhealthy** (ps returns `unhealthy`): the canary id is `stop`+`rm`'d, the old id is **never** touched, the
  event is `rolled_back` via `ErrRolledBack`, no state save. (Safety-critical
  failure path — required per the repo's coverage principle.)
- **Canary unhealthy after other services changed**: the restoring `up` runs from
  the base commit, names only the changed services and removes the added one; with
  rollback disabled the status is `failed` and the message names the services.
- **Failure beside a canary kept by an earlier deploy**: the whole stack is
  restored and the kept canary is gone; with rollback disabled the status is
  `failed`, never `rolled_back`.
- **Non-rolled + rolled mix**: non-rolled services get the plain
  `up -d --remove-orphans <names>` first; the rolled service cuts over after;
  `--no-deps` prevents re-touching the DB.
- **Unknown services**: with `include:` or an override that adds a service, the
  `up`s are the whole-stack one and the one naming the rolled services, and a
  failed one records no hashes. With the stack gate off or `on_demand_containers`, an unhealthy rolled service is rolled
  back and held, and one still starting is held. Beside one still starting, an
  unhealthy, missing or later failing rolled service and a gated included service
  that crashed are rolled back.
- **Changed network**: a rolled service, with or without an inactive profile, that
  is unhealthy, exits or has no health value is rolled back and held, and one still
  starting is held, with the stack gate on, off or `on_demand_containers`.
- **Inactive profile**: a rolled service behind one is replaced by an in-place
  deploy, a restore, a roll-forward and a revert.
- **Roll-forward**: a rolled service that exits 0 or has no health value ends it as
  `rolled_back_unhealthy`, held, with no hashes recorded, in place and when rolling.
- **Deleted service**: with only rolled services left, the deleted one is removed,
  and a canary failure brings it back.
- **Cut off while draining**: a cancelled run still stops and removes the old
  container; a stopped old container is removed before the scale-up.
- **One-off containers**: a running or exited `docker compose run` container is
  never stopped, removed, counted in the scale or taken for the canary, and does
  not make a failed canary restore anything.
- **Validation**: unknown service / published `ports:` / missing `healthcheck:`
  each fail before any container command runs, with the specified messages and a
  `failed` event.
- **ConfigHash exclusion**: flipping `rollout` on/off does not change a stack's
  `ConfigHash` (guards Invariant 2).
- **Hook interaction**: `pre_deploy` runs before the rollout (old still up);
  `post_deploy` runs after a successful rollout; a canary failure skips
  `post_deploy` and emits `rolled_back`.

## UI surface

Minimal, reusing existing surfaces (no new streaming machinery), read-only:

1. **Deploying sub-label.** While a stack rolls, the `deploying` badge shows the
   phase, e.g. `rolling web (1/2)`, driven by the same UI-sink-gated lightweight
   snapshot pattern as the hooks `hookrun` / `upcoming` run-plan snapshots
   (published only with a UI sink → costs nothing headless). Plain `deploying`
   during pull/build as today. *Built:* the `rolloutrun` snapshot and the
   `rollout-phase` sub-label (UI_SPEC.md § Zero-downtime rollout).
2. **Setup row.** The stack page's Setup tab names the rolled services. *Built:*
   the `rollout` roster-entry field and the `rollout` Setup row (UI_SPEC.md §
   Zero-downtime rollout).

Full surface + `data-testid`s go in `internal/ui/UI_SPEC.md` when the increment
is built. E2E: a new mask asserting the rolling sub-label (behaviour) — no new
visual baseline needed if the idle header is unchanged. The Setup row is covered
by the `app-render` and `app-helpers` unit layers and the roster snapshot.

## Decisions

1. **Per-service allowlist, not a stack-wide switch with auto-detection.** A
   stack mixes rollable (stateless, proxy-fronted) and non-rollable (DB,
   port-publishing) services. Auto-detecting rollability from "no ports + has
   volume?" is magic and dangerous — a wrong guess either fails cryptically or
   double-runs a stateful service. An explicit `services:` list makes the
   operator state intent; skipper then *validates* that intent against the
   compose file (ports/healthcheck) and refuses if it cannot hold.

2. **Traefik-only, and skipper stays proxy-agnostic in code.** True
   zero-downtime needs a proxy that (a) discovers healthy containers, (b)
   balances across them, (c) drains on stop. skipper implements only the
   scale-up → wait-healthy → drain dance and relies on the proxy for the rest.
   We document/test Traefik because it does all three out of the box via its
   docker provider; no Traefik-specific code enters skipper. Documented
   prerequisite, not an integration.

3. **Sequential rolled services; a failure restores the earlier ones.**
   Rolling `[web, api]` and having `api` fail restores `web` from the base commit
   in place, while `api` keeps its old container. Atomic multi-service cutover
   would require holding all canaries up simultaneously and a two-phase commit —
   real complexity for a case the homelab rarely hits (rolled lists are usually
   one app service). We accept the short gap of that restore.

4. **Reuse `rolled_back`, no new event status.** A failed rollout that is undone
   leaves the whole stack on the old version — identical *outcome* to any other
   rollback, so it reuses `ErrRolledBack` and the `rolled_back` event/alert.
   Whether canary cleanup was enough or a git restore ran is a log detail, not a
   user-facing status. Keeps the event model and the existing
   alert (ADR-0020/0031) unchanged.

## Open questions

1. **Stop grace / connection draining. — ANSWERED (real Traefik test, host-b
   2026-07-19).** A real cutover behind Traefik v3.7.7 showed a brief race, so
   `drain_seconds` was added: after the canary is healthy skipper waits
   `rollout.drain_seconds` before removing the old container (the equivalent of
   `docker-rollout`'s `--wait-after-healthy`), so the proxy can route to the new
   container while the old is still up. Measured over repeated cutovers
   (~300 req/cutover at 10 req/s):
   - in-place recreate: ~1–2 s of `502`s (many requests);
   - rollout, no proxy tuning: a `502` at the drain edge (Traefik still routed to
     the stopping old container) plus a single sub-second `000`;
   - rollout + Traefik **retry** middleware: the `502`s vanish;
   - rollout + retry + `drain_seconds` + active LB healthcheck: a single
     sub-second `000` per cutover remains (~0.3 %), a Traefik/Docker
     network-reconfiguration transient when the old backend is removed — at the
     noise floor and not eliminable from skipper's proxy-agnostic side.

   Conclusion: rollout delivers **effectively-zero** downtime (one sub-second
   blip per deploy vs. seconds of `502`s). The documented recipe is
   `drain_seconds` + a Traefik retry middleware; a `pre_stop` hook (docker-rollout
   has one) could later drain in-container for apps that need it.

2. **`compose ps` scale race.** After `--scale=2`, compose may briefly report
   the old container as recreated depending on version. Need to confirm across
   the compose versions skipper targets that `--no-recreate` reliably preserves
   the old container ID. Validate on real Traefik in the homelab before marking
   accepted.

3. **Rollout + `deploy_health_check.url` overlap.** With both a rollout (per-container
   healthcheck gate) and a stack-level `deploy_health_check.url` (external probe), the
   probe runs once after all cutovers — correct, but double-gating. Document
   that rollout services should rely on their compose `healthcheck:` and reserve
   `deploy_health_check.url` for whole-stack smoke tests.
