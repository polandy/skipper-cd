# HTTP JSON API spec

Status: implemented (ADR-0039), living reference — kept in sync with the API.

A read-only, versioned HTTP surface for scripts, status pages and second
dashboards. Design rationale and the scope constraints are in
[ADR-0039](adr/0039-read-only-http-json-api.md). This file is the endpoint and
schema reference.

**Scope reminder:** read-only. skipper is a visualization tool; deploys are
git-driven. There is no trigger/redeploy/force-sync/config-write endpoint — the
only `POST`s are the two pre-existing runtime toggles below, neither of which
bypasses git. The push webhook remains the sole deploy trigger.

## Principles

- **Versioned.** Everything is under `/api/v1/`. Within v1 only additive changes
  (new fields, new endpoints); a breaking shape change goes to `/api/v2/`.
- **One read model, two transports.** Each JSON body is the *same serialized
  value* the SSE stream publishes under its state-event name. REST handlers and
  the SSE snapshot (`stateSnapshot.collect`) call the same builders, so the two
  can never drift (ADR-0039).
- **Snapshot + stream.** `GET /api/v1/…` answers "what is true now"; the SSE
  stream `GET /api/events` carries "what changed." Live push stays SSE.
- **JSON only.** `Content-Type: application/json`, UTF-8. Errors use standard
  HTTP status codes with a `{"error": "..."}` body.
- **Writes are same-origin only.** The two `POST`s carry no token of their own,
  so a request a browser makes from *another site* is refused with `403`
  (`Sec-Fetch-Site`, falling back to `Origin`). Without this, any page a viewer
  opens could pause autosync globally — a change whose effect (nothing deploys
  any more) stays invisible until someone notices. Non-browser clients send
  neither header and are unaffected, so the documented `curl` calls keep
  working. Reads are never gated.

## Endpoint summary

| Method | Path | Purpose |
|--------|------|---------|
| GET | `/api/v1/snapshot` | All state blocks in one document |
| GET | `/api/v1/deploys` | Deploy-event history (paginated) |
| GET | `/api/v1/deploys/{id}` | One deploy event, including diffs |
| GET | `/api/v1/audit` | Deploy audit records, filterable per stack |
| GET | `/api/v1/logs` | skipper's own captured log lines, filterable |

Not part of the v1 contract (own consumers, own stability):
`GET /api/events` (SSE), `GET /api/version`, `GET /api/autosync`, `POST /api/autosync`, `POST /api/icons/refresh`, `GET /healthz`, `GET /metrics`, `GET /api/icons/{stack}`,
`POST /api/stacks/{stack}/retry` (retry a held change, ADR-0062; same-origin
guarded like the other writes), and `GET /api/container-logs/{stack}` (the
container-log SSE stream, ADR-0037; `?follow=false` ends it after the
`?tail`/`?since` backlog, which is how skipper-mcp reads it, ADR-0075).

## Endpoints

### `GET /api/v1/snapshot`

The whole current picture in one call — the REST equivalent of the baseline the
SSE stream sends on connect, built from the same collector. Optional subsystems
are present only when enabled.

```json
{
  "stacks":     [ /* Entry; roster.Entry list */ ],
  "deploys":    [ /* recent DeployEvent, newest first, capped */ ],
  "health":     { /* health.Snapshot */ },
  "orphans":    { /* orphans.Snapshot */ },
  "autosync":   { /* see /autosync */ },
  "queue":      { "count": 0, "pending": [] },
  "upcoming":   { /* run plan, ADR-0024 */ },
  "healthwatch":{ /* see below */ },
  "version":    { /* build info */ }
}
```

`health`, `orphans` and `healthwatch` are omitted when their subsystem is
disabled — a consumer must treat missing keys as "feature off," not "empty."

### `GET /api/v1/deploys`

Deploy-event history as paginated JSON. Query params:

| Param | Meaning | Default |
|-------|---------|---------|
| `stack` | filter to one stack | all |
| `status` | filter to one event status (`failed`, `held`, …) | all |
| `limit` | max events, 1–500 | 100 |
| `before` | return events with `id <` this (page backwards) | newest |

Body is a `DeployEvent` array, newest first. `diffs` and `commits` are stripped
here (as in the SSE payload); fetch them per-event. `file_changes` attributes
each changed file to the services it reached (`services` absent with
`"wide": true` means it reaches every service; absent without it means no
service definition changed).

```json
[
  {
    "id": 812,
    "timestamp": "2026-07-19T09:12:44Z",
    "stack": "traefik",
    "status": "deployed",
    "duration_ms": 4213,
    "changed_files": ["traefik/docker-compose.yml"],
    "file_changes": [
      { "file": "traefik/docker-compose.yml", "kind": "compose", "services": ["traefik-restic"] }
    ],
    "has_diffs": true
  }
]
```

### `GET /api/v1/deploys/{id}`

One deploy event **including** `diffs` and `commits` (the on-demand detail the UI
loads via `/api/events/{id}/diffs`). `404` if the id is unknown or aged out of
history; `400` for an id that is not a positive integer.

skipper-mcp reads both deploy endpoints (ADR-0075).

### `GET /api/v1/audit`

Durable deploy audit records (append-only NDJSON, ADR-0033)
as a JSON array, newest first. `?stack={name}` filters to one stack's history
(omit for recent records across all stacks); `?limit={n}` caps the count. An
empty history returns `[]`. Same handler as the pre-existing `/api/audit`
(which stays for the UI), so the two cannot diverge; the multi-host fan-in
(ADR-0048) polls this versioned route only; a peer without it shows no deploy rows.

### `GET /api/v1/logs`

skipper's own log lines from the in-memory ring the UI's log panel streams
(`/api/logs`), as a JSON array of `{id, time, level, msg, attrs}`, **oldest
first**. Filters: `?stack={name}` (the line's `stack` attr), `?level=` minimum
level (`debug`, `info`, `warn`, `error`, case-insensitive), `?since=` an
RFC3339 time (inclusive), `?limit=` the newest *n* matches (default 100,
clamped to 500). An empty result is `[]`; a malformed parameter is a `400`
naming the accepted form. Only what the ring still holds is returned.

## Auth

v1 ships behind the same front door as the UI (Authelia in the homelab); the SSE
stream already depends on that cookie SSO. There is no bearer-token mode. Do not expose the API to the internet without it.

## Errors

| Status | When |
|--------|------|
| `400` | malformed query/body |
| `404` | unknown deploy id |

Body on error: `{"error": "human-readable reason"}`.
