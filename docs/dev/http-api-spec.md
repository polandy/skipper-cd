# HTTP JSON API spec

Status: implemented (ADR-0039), living reference — kept in sync with the API.

A read-only, versioned HTTP surface for scripts, status pages and second
dashboards. Design rationale and the scope constraints are in
[ADR-0039](adr/0039-read-only-http-json-api.md). This file is the endpoint and
schema reference.

**Scope reminder:** `/api/v1/` is read-only. skipper is a visualization tool;
deploys are git-driven. There is no redeploy, force-sync or config-write
endpoint. A deploy run starts at skipper's own start, on the periodic reconcile,
on a push webhook, and after two of the three UI `POST`s below: switching
autosync on (which deploys what waited in the queue) and retrying a held change.
Every run deploys what is in Git.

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
- **Writes are same-origin only.** The three UI `POST`s carry no token of their own,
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
| GET | `/api/v1/stacks/{stack}/pending` | The change a stack waits for, including its diff |
| GET | `/api/v1/audit` | Deploy audit records, filterable per stack |
| GET | `/api/v1/logs` | skipper's own captured log lines, filterable |
| GET | `/api/v1/commits/{sha}` | Whether one commit is live on this host |
| GET | `/api/v1/update-notes/{stack}/{service}` | What one available update needs; only with the update check on |

### Routes outside the v1 contract

Own consumers, own stability. All except the first three are served only with
`ui_enabled: true`; `/metrics` is on its own port.

| Method | Path | Purpose |
|--------|------|---------|
| POST | `/webhook` | Push webhook, authenticated by its HMAC signature. A signed push to the configured branch answers 202 and deploys in the background; a push to another branch answers 200 and deploys nothing; 401 for a bad signature; 403 when `webhook_secret` is unset |
| GET | `/healthz` | 200, or 503 when the last repository sync failed or a run hangs |
| GET | `/metrics` | Prometheus metrics |
| GET | `/api/events` | SSE stream of deploy and state events |
| GET | `/api/events/{id}/diffs` | One event's diffs and commits, for the UI |
| GET | `/api/audit` | Same handler as `/api/v1/audit` |
| GET | `/api/logs` | SSE stream of skipper's own log |
| GET | `/api/version` | Build info |
| GET | `/api/whatsnew` | The release text for the UI: with `?seen=<version>` the news since that version, the version to store as seen, and the full list ([UI_SPEC](../../internal/ui/UI_SPEC.md#whats-new)) |
| GET | `/api/autosync` | Autosync state, global and per stack |
| POST | `/api/autosync` | Set the non-persistent autosync override; switching it on starts a run |
| GET | `/api/queue` | Changes waiting while autosync is paused: `{"count", "pending"}` in deploy order |
| POST | `/api/stacks/{stack}/retry` | One more attempt at a held change (ADR-0062); 202, or 409 with the reason when the stack has none or its autosync is paused |
| GET | `/api/container-logs/{stack}` | SSE stream of `docker compose logs` (ADR-0037), only while the health poll is enabled; `?follow=false` ends it after the `?tail`/`?since` backlog, which is how skipper-mcp reads it (ADR-0075) |
| GET | `/api/icons/{stack}` | A stack's icon |
| POST | `/api/icons/refresh` | Clear the icon cache; 204 |
| GET | `/api/peers` | The merged host list, `{"hosts": [...]}`; this and the next two exist only with `peers:` configured (ADR-0048) |
| GET | `/api/peers/{name}/events/{id}/diffs` | Proxy to a peer's event diffs |
| GET | `/api/peers/{name}/container-logs/{stack}` | Proxy to a peer's container-log stream |
| GET | `/{$}`, `/manifest.webmanifest`, `/sw.js`, `/app.css`, `/app-*.js`, `/icons/`, `/fonts/` | The embedded web UI |

## Endpoints

### `GET /api/v1/snapshot`

The whole current picture in one call — the REST equivalent of the baseline the
SSE stream sends on connect, built from the same collector. Optional subsystems
are present only when enabled.

```json
{
  "stacks":     { /* roster.State: the stack list is its "roster" key */ },
  "health":     { /* health.Snapshot */ },
  "orphans":    { /* orphans.Snapshot */ },
  "autosync":   { /* see /autosync */ },
  "queue":      { "count": 0, "pending": [] },
  "upcoming":   { /* run plan, ADR-0024 */ },
  "hookrun":    { /* the deploy hook running now */ },
  "rolloutrun": { /* the service a rollout is cutting over */ },
  "healthwatch":{ /* healthwatch.View */ },
  "app_links":  { /* applink.Snapshot */ },
  "peers":      { /* peers state, ADR-0048 */ }
}
```

`health`, `orphans`, `healthwatch`, `app_links` and `peers` are omitted when their subsystem is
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
here (as in the SSE payload); fetch them per-event. `commit` carries the newest
commit id of the change and is absent when the event has no commits. `file_changes` attributes
each changed file to the services it reached (`services` absent with
`"wide": true` means it reaches every service; absent without it means no
service definition changed).

`run` identifies the sync-and-deploy run that produced the event (its start in
Unix milliseconds) and `head` is the deploy repo's commit that run worked on, so
the events of one push share both. A self-heal event (`healed`,
`heal_exhausted`) has neither, and `head` alone is absent when the commit could
not be read. A repeat of the same change (same changed files and newest commit,
or the files alone when there is no commit:
a collapsed failure, or a `queued`/`blocked` that still waits) keeps the pair of
its first occurrence
([ADR-0056](adr/0056-repeated-outcomes-collapse-in-the-history.md)).

```json
[
  {
    "id": 812,
    "timestamp": "2026-07-19T09:12:44Z",
    "stack": "traefik",
    "status": "success",
    "duration_ms": 4213,
    "changed_files": ["traefik/docker-compose.yml"],
    "file_changes": [
      { "file": "traefik/docker-compose.yml", "kind": "compose", "services": ["traefik-restic"] }
    ],
    "has_diffs": true,
    "run": 1784452364000,
    "head": "4dd6b75c1f0a9e2b8d3c5a7f9012345678abcdef"
  }
]
```

### `GET /api/v1/deploys/{id}`

One deploy event **including** `diffs` and `commits` (the on-demand detail the UI
loads via `/api/events/{id}/diffs`). `404` if the id is unknown or aged out of
history; `400` for an id that is not a positive integer.

skipper-mcp reads both deploy endpoints (ADR-0075).

### `GET /api/v1/stacks/{stack}/pending`

The change that is in Git and not applied on this host
([ADR-0080](adr/0080-pending-change-record.md)):

```json
{
  "kind": "paused",
  "commit": "4f2a9c1",
  "base": "9b1e0d3",
  "since": "2026-12-24T09:30:00Z",
  "image_changes": [{"service": "app", "old": "app:1.0", "new": "app:1.1"}],
  "file_changes": [{"file": "web/docker-compose.yml", "kind": "compose", "services": ["app"]}],
  "diffs": {"web/docker-compose.yml": "-    image: app:1.0\n+    image: app:1.1\n"},
  "commits": [{"sha": "4f2a9c1", "subject": "bump app", "author": "Sam", "date": "2026-12-24T09:28:00Z"}]
}
```

| Field | Meaning |
|-------|---------|
| `kind` | why it waits: `paused` (autosync off), `blocked` (a dependency failed), `waiting` (a dependency is queued), `held` or `retrying` (backing off) |
| `commit` | newest commit of the change |
| `base` | deployed commit the change is compared with |
| `since` | when the stack began to wait for these inputs |
| `image_changes` | services whose image reference differs, `old` → `new` |
| `file_changes` | changed input files, as on a deploy event |
| `diffs` | diff per repo-relative file |
| `commits` | commits of the change |

Every field but `kind` and `since` is omitted when empty. Diffs are the same
redacted text deploy events carry; for an env file they show keys only.

`404` with `no pending change` when the stack has none, also for an unknown
stack; `405` for a method other than `GET` or `HEAD`. A peer's record is read on
that peer; its `stacks` snapshot carries the short form (`pending_change`,
[stack-roster-spec.md](stack-roster-spec.md)).

### `GET /api/v1/commits/{sha}`

Whether one commit of the deploy repo is live on this host. Read-only: it never
starts or waits for a deploy. `{sha}` is the full SHA or at least 7 characters
of it; a prefix matching several commits is a `400`.

```json
{
  "commit": "4f1c2a9e0b7d5c3a1f8e6d4c2b0a9f7e5d3c1b0a",
  "state": "failed",
  "head": "9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b",
  "stacks": [
    {
      "stack": "db",
      "state": "failed",
      "status": "rolled_back",
      "error": "compose up: exit status 1",
      "retry_at": "2026-07-19T09:22:44Z",
      "images": { "db": "postgres:17.2" },
      "health": "healthy"
    },
    { "stack": "web", "state": "applied", "images": { "app": "nginx:1.29" }, "health": "healthy" }
  ]
}
```

| Field | Meaning |
|-------|---------|
| `commit` | the resolved full SHA; the asked prefix when `unknown` |
| `state` | the commit's state, see below |
| `head` | HEAD of the synced clone the answer is about |
| `aborted_by` | what stopped the last run before it reached the stacks (`_nixos`, `_config` or `vars_file`); absent otherwise |
| `error` | that abort's last failure message, when one is recorded |
| `stacks` | the stacks the commit touched, by name; `[]` when none |
| `stacks[].stack` | stack name |
| `stacks[].state` | `applied`, `deploying`, `pending`, `failed`, `queued` or `blocked` |
| `stacks[].status`, `stacks[].error` | a failed stack's last failed outcome (`failed`, `rolled_back`, `rolled_back_unhealthy`) and its message |
| `stacks[].reason` | what a `queued` or `blocked` stack waits for, or which abort failed the stack |
| `stacks[].retry_at` | when skipper tries a failed change again on its own |
| `stacks[].images` | service to image recorded as running after the last deploy |
| `stacks[].health` | the last health poll, reported and not judged; absent with polling off |

Commit states:

| `state` | Meaning |
|---------|---------|
| `unknown` | not in the synced clone: not synced yet, or on another branch |
| `pending` | no finished run has looked at it yet, or a touched stack is queued |
| `deploying` | a touched stack is deploying |
| `applied` | every touched stack runs this commit or a later one |
| `failed` | at least one touched stack does not run it or is blocked by a dependency, or the run was aborted (see `aborted_by`) |
| `no_change` | it touches no stack input |

`applied`, `failed` and `no_change` are answers; after any other state, ask
again. A failed stack with `retry_at` is tried again on its own. A `queued` stack
keeps the commit `pending` until autosync is resumed. `_nixos` appears as a stack
for a commit changing a tracked nix file; a change that alters the system only
through other files shows as `no_change`. So does a commit changing a new nix
file that no run has recorded yet, for example while its rebuild is queued.
Dockerfiles and included files that the clone's current compose file names, and
the override file compose loads by itself with what it names, count as stack
inputs even before a deploy recorded them. A stack the commit removed is
not listed.

### `GET /api/v1/update-notes/{stack}/{service}`

The record of one available update, or 404
`{"error":"no update record for <stack>/<service>"}`. Fields and when records
exist: [update-notes-spec.md](update-notes-spec.md#api). Not served with the
update check off.

Ticking a step (`POST /api/update-notes/{stack}/{service}/steps/{id}`) is
outside this contract: [update-notes-spec.md](update-notes-spec.md#ticking-a-step).

### `GET /api/v1/audit`

Durable deploy audit records (append-only NDJSON, ADR-0033)
as a JSON array, newest first. `?stack={name}` filters to one stack's history
(omit for recent records across all stacks); `?limit={n}` caps the count. Each
record carries `run` and `head` with the meaning and omissions of the deploy
event's; a collapsed failure keeps the first pair while its commit and changed-file
count stay the same. An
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

v1 has no authentication of its own. Like the UI, it relies on a reverse proxy in
front that authenticates. There is no bearer-token mode. Do not expose the API to the internet without it.

## Errors

| Status | When |
|--------|------|
| `400` | malformed query/body, or an ambiguous commit prefix |
| `404` | unknown deploy id, or `no pending change` |
| `405` | a pending change asked for with another method than `GET` or `HEAD` |
| `429` | too many concurrent commit lookups |
| `503` | the repo clone cannot be read (for example before the first sync) |

Body on error: `{"error": "human-readable reason"}`.
