# ADR-0039: Read-only HTTP JSON API (snapshot + stream)

Status: accepted
Date: 2026-07-19

## Context

Everything skipper knows about the stacks it manages (roster, deploy history, health, orphans, autosync and queue state) is reachable over HTTP as the SSE stream at `GET /api/events`, with per-topic state snapshots multiplexed onto it. A script, a cron check or a second dashboard needs a plain-JSON read of the current state, and the multi-host fan-in ([ADR-0048](0048-multi-host-federated-ui.md)) and skipper-mcp ([ADR-0075](0075-skipper-mcp.md)) are such consumers: different processes, possibly different versions.

The surface must not turn skipper into a control panel. Deploys are git-driven; the API adds no way to force a sync, redeploy or edit.

## Decision

### A versioned, read-only surface under `/api/v1/`

Plain-JSON GET endpoints for the state read models: `snapshot` (all state blocks in one document), `deploys` and `deploys/{id}`, `audit`, `logs`, `commits/{sha}`. `commits/{sha}` is computed per request from the clone's history and the published run state, so it is the one endpoint that runs git; concurrent lookups are capped. Endpoints, schemas and status codes are in [`http-api-spec.md`](../http-api-spec.md). `/metrics` and `/healthz` stay unversioned.

The `/api/v1/` prefix is a stability promise: additive changes only; a breaking shape change goes to `/api/v2/`. The UI's own routes (`/api/events`, `/api/audit`, …) are unversioned and not part of that promise.

### One read model, two transports

The REST body and the SSE state event for a topic are the same serialized value: both come from one collector (`stateSnapshot.collect`), so a field added to a model appears in both and the two cannot drift.

### Snapshot + stream, subscribe first

`GET /api/v1/…` answers "what is true now"; the SSE stream carries "what changed". The stream subscribes **first** and then writes the baseline from the collector, so reading the state and listening are one ordered operation and a change racing a connect is delivered right after the baseline. The deploy history follows the same rule: the handler subscribes to the deploy broadcaster before reading the history snapshot and drops live events whose monotonic ID the replay (or a `Last-Event-ID` resume) already covered. IDs stay monotonic across a restart: the counter starts at the highest saved ID or the clock in milliseconds, whichever is higher, because `skipped` and `held` events use up IDs without being saved and an open tab may resume after one of them. The UI connects through the stream; `/api/v1/snapshot` is the read surface for external consumers.

### The audit log is part of /v1

The fan-in polls the audit log of another skipper, so its shape must be inside the contract: `GET /api/v1/audit` serves the same handler as the UI's `/api/audit` (optional `?stack`, `?limit`). Folding the records into the snapshot was rejected: every consumer, including the SSE baseline, would carry a full audit page per call, and the snapshot has no place for `?limit`/`?stack`. A peer without the versioned route shows no deploy rows.

### A lagging subscriber is closed, never handed a gap

The broadcasters (deploy and state events, the `/api/logs` buffer) close and remove a subscriber whose channel buffer is full, after its buffered values, and the SSE handler ends the response, so EventSource reconnects: deploy and log streams resume through `Last-Event-ID`, the state stream gets a fresh baseline. Dropping a value would leave a hole the ID dedup hides; blocking the publisher would let one stuck browser stall a deploy run; a larger buffer only moves the threshold.

### `/api/v1/` is read-only; three unversioned POSTs exist for the UI

`POST` exists only for the non-persistent autosync override (it gates whether a git-driven deploy may run, [ADR-0016](0016-autosync-and-queue-via-leave-dirty.md)), the retry of a held change (one more attempt at what Git already says, [ADR-0062](0062-held-changes.md)) and the icon-cache refresh. There is no redeploy, force-sync or config write.

### Auth is not part of the API

The API has the same front-door auth as the UI (a reverse proxy with SSO). Token auth is a separate decision that has not been needed.

## Consequences

- A stable JSON contract to maintain; the `/v1/` prefix, the additive-only rule and `http-api-spec.md` are the guard.
- No new persistence, poll or deploy path: every endpoint reads models that already exist.
- Until token auth exists the API is exactly as exposed as the UI.
