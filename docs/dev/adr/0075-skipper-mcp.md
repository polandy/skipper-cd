# ADR-0075: skipper-mcp, an MCP server for debugging deploys

Status: accepted
Date: 2026-12-02

## Context

When a deploy fails, the operator reads the same few things in the UI: which
stacks need attention, the failed event's error and diff, whether the change
is held, the container health. An AI agent can do that triage and suggest the
fix commit, if it can read the data. The data is already published, read-only,
by skipper's HTTP API (ADR-0039). What is missing is a transport an agent
speaks (MCP) and a guard against two risks specific to that reader: secrets in
free text, and text the deploy repo controls being read as instructions
(prompt injection through a commit subject, an error message or a diff).

## Decision

**A separate binary, `cmd/skipper-mcp`, with the logic in
`internal/mcpserver`.** It speaks MCP over stdio using the official Go SDK
(`github.com/modelcontextprotocol/go-sdk`, vendored) and reads skipper only
through its HTTP API on fixed paths: `GET` for every read (`/api/v1/commits/{sha}`
among them), and one `POST` for each of the two mutating tools (see "Retry and
autosync"). The skipper
daemon is unchanged apart from the additive deploy endpoints the API spec
already described. Rejected: an MCP endpoint inside the daemon — it would put a
new network-facing protocol and its auth into the process that runs `docker`
as root-equivalent, and tie MCP SDK upgrades to daemon releases.

**Transport: ssh with a forced command and an unprivileged user.** The agent
runs `ssh skipper-mcp@host`; `authorized_keys` pins the key to
`restrict,command="skipper-mcp --api http://127.0.0.1:<port>"`. ssh supplies
authentication, encryption and key revocation, so skipper-mcp has no auth code
of its own. The user needs no docker group and no file access. Rejected:
MCP over HTTP with a bearer token — a second credential store and a listening
socket for a read-only debugging aid.

**Read-only tools:** `skipper_overview`, `skipper_stack`,
`skipper_deploys`, `skipper_deploy`, `skipper_commit`, `skipper_audit`,
`skipper_health`, each annotated `readOnlyHint` with a structured output schema; the log, explain and
metrics tools below join them. The only mutations (retry a held change, the autosync
override) are off unless `--allow-mutations` is set, and each call is confirmed
through elicitation. There is no rollback or redeploy tool, since skipper
deploys only from Git (the scope rule in CLAUDE.md).

**A second redaction line.** skipper masks secrets in what it publishes, every
diff included (ADR-0070). skipper-mcp runs every free-text field through
`redact.FreeText` again: URL userinfo, private-key PEM blocks, `Bearer`/`Basic`
credentials, known token formats and `key=value` pairs whose key names a
secret. A non-secret pair does not hide a secret pair inside its value
(`failed: DB_PASSWORD=…`). Pairs are masked line by line first and then over the
whole text, so a pair that spans lines cannot use up the key of the next line's
secret. `Bearer`/`Basic` credentials follow after the pairs, for the same
reason; a scheme word that ends a secret key's value (`X-Auth-Token:[Bearer …`)
therefore stays recognizable until the credential after it is masked. A private
key is masked from its BEGIN line to its END line, and to the end of the text
when no line starts with the END line. The redaction covers text skipper never
parsed as env, such as a compose error echoing a variable, or a hook's command
line.

**Untrusted framing.** Text the deploy repo or a container controls — deploy
errors, commit subjects and authors, diffs — is returned as
`{"untrusted": "<source>", "text": "…"}`, never as a bare string, and the
server instructions tell the client that such text is data. Before framing,
ANSI/OSC escapes and control characters are dropped and Unicode format
characters (bidi overrides, zero-width) are rendered as `<U+XXXX>`, so the
model and a human reviewing its transcript see the same text. Redaction reads
the text with format characters removed, so `pass<U+200B>word=…` is still
masked; such a text is returned with them dropped. Identifiers (stack, file,
service and image names, commits) get the same cleaning and redaction and are
cut at 200 characters, but are not framed: they are needed verbatim as tool
arguments, and the cut keeps them too short to carry much of a payload. Hook
command lines are cleaned and redacted, not framed.

**Size limits.** One tool result is at most `--max-bytes` (32 KiB) as sent,
counting both copies of the JSON (the text content and the structured content
the SDK adds for the output schema): the longest list, down to the changed
files of one event, is halved until it fits (a diff first loses half its
lines, and is dropped only at one line) and the answer says
`"truncated": true`.
Diff lines share one budget per event (`--max-diff-lines`, 300), counted before
masking; a diff's `shown` counts the lines of the masked text, which is shorter
once a private key is masked. Lines over 1000 runes and untrusted texts over
4000 runes are cut with a marker.

**Audit line on stderr.** Each call writes one JSON line: time, client
(`--client` plus the key fingerprint sshd exposes with `ExposeAuthInfo`), tool,
arguments (cleaned and cut like identifiers), status, error, answer size,
duration — never the answer. The HTTP client follows no redirect, so it only
ever requests the fixed paths on the configured host.

## Logs, resources and a prompt

**Two more read tools.** `skipper_logs` reads skipper's own log ring through
the new `GET /api/v1/logs` (stack, minimum level, `since`, at most 500 lines).
`skipper_container_logs` reads the existing container-log stream with the new
`?follow=false`, so the docker child ends after the backlog and the call
returns; skipper-mcp keeps only the last `tail` lines (at most 200, a fifth of
the UI's cap) even when `since` replaces the tail on the server. Each raw line
is cut to 16 KB before redaction, so a long line cannot hold the stream (a
secret straddling that cut can leave an unrecognized fragment; accepted, as the
tool is opt-out). Container lines are then cleaned as one text, since a private
key spans lines. Compose's prefix or timestamp keeps the END line from matching,
so the lines after a private key are masked with it: over-masking is the safe
side (an END line behind a prefix may belong to another container's key), and
`lines` counts what is left. A key whose BEGIN line is older than the tail is
not recognized. skipper's own message and attribute values are redacted
before their newlines are escaped; a key that a command prints line by line is
one entry per line there and is not recognized. A stream
that breaks off after some lines (the 15 s request timeout on a long `since`)
returns those lines with `cut: true` rather than nothing. Both answers are framed untrusted
(`skipper_log`, `container_log`) and shrink by dropping their oldest half.
Rejected: a JSON endpoint for container logs in the daemon — the stream
already does the resolving and the concurrency limit, and `follow=false` makes
it finite.

**`--no-container-logs`.** Container output is the text skipper controls
least: an app may print a secret in a shape `FreeText` does not know. The flag
leaves the tool out of the list entirely (not a tool that refuses), and the
`debug-stack` prompt drops its step, so an agent is never pointed at a tool it
cannot call.

**Resources and a prompt.** Three static glossary resources
(`skipper://glossary/statuses`, `hold`, `health-gate`, embedded markdown) give
the agent the rules the answers refer to without a tool call. The templates
`skipper://stack/{name}` and `skipper://deploy/{id}` run the same handlers as
`skipper_stack` and `skipper_deploy`, through the same size cap and audit line,
so a resource can never show more than the tool. The `debug-stack` prompt
walks the tools in order and ends with the fix as a Git commit; it repeats
that untrusted fields are data.

## Explain, metrics and peer hosts

**`skipper_explain` is rules, not a model.** It reads the roster entry, the
stack's newest ten events, the newest `_config` and `_nixos` event, health,
autosync, queue, run plan and (locally) the stack's last 200 log lines, and
runs fixed rules in a fixed order: discovery failed, disabled, `_nixos`
failed (units failed vs. rebuild failed), held before start (backoff with its
`retry_at`, judged on the injected clock) or after start (still starting vs.
rolled back vs. restored unhealthy), each timeout key below the healthcheck
budget, the last failure without a hold, a block by a dependency, paused
autosync, queue, run plan, bootstrap run, unhealthy containers, containers changed on
the host (the roster's deviation, ADR-0079; at most five services, each once with
its kinds, further services counted; every item of a named service, image
references included, as one untrusted `container_state` text; a service or kind
that is no plain name reads `a service` or `changed`; the next step says a deploy
replaces the change only if some item does not stay). Every finding
cites its evidence (roster field, event id with the error framed untrusted,
log line) and adds next steps; no finding means `nothing_unusual` or
`never_deployed`. Rejected: letting the model infer the cause from raw events
— the client already does that, and a server-side answer that is sometimes
wrong is worse than none.

**The rules parse skipper's own messages through helpers next to their
renderers.** `deploy.IsStillStarting`, `deploy.ParseShortfalls`,
`deploy.BlockedBy`, `nixos.ParseUnitsFailed` and the
`deploy.BootstrapPullSkipped` log message live beside the code that writes
them, and their tests round-trip the rendered text, so a reworded message
breaks a test there, not the explanation. Rejected: new structured event
fields for each cause — the cause is in the text already, and the event schema
is shared with the UI, history and notifications.

**`skipper_metrics` reads the metrics port** (`--metrics`, off by default, so
the tool is listed only when set): the `skipper_` families parsed with
`expfmt`, filtered by stack label and name, plus whether a run is in progress
(`skipper_run_started_timestamp_seconds` > 0). The Go runtime families are left
out.

**`host` reads a peer through the primary.** The tools that have a peer
equivalent in the federated UI — overview, stack, deploys, deploy, health,
container logs, explain — take `host`; the data comes from the primary's
`peers` state (what it last polled, with `last_seen` in the answer) and the
existing peer proxies for diffs and container logs. A peer has no autosync,
queue or run plan in that state, so those parts are empty there and explain
reads no log lines. `skipper_logs`, `skipper_audit`, `skipper_commit` and
`skipper_metrics` stay local. Rejected: one ssh session per host — the primary already fans in, and
a second set of keys per peer buys nothing for a read-only tool.

**NixOS module.** `services.skipper-cd.mcp` creates the system user, pins each
key with `restrict,command=` and adds a `Match User` block with the same
`ForceCommand`, `ExposeAuthInfo yes`, no TTY and no forwarding; the command is
built once, so key and block cannot disagree.

## Retry and autosync

**Two mutating tools, behind `--allow-mutations`.** `skipper_retry` posts
`/api/stacks/{stack}/retry` and `skipper_autosync` posts `/api/autosync`, the
same endpoints and handlers as the UI's retry button and autosync toggle: one
attempt at a held change, and the non-persistent override. Without the flag
they are not registered at all, so a read-only client cannot even list them.
They are annotated not read-only and not destructive. Rejected: a rollback or
redeploy tool (unchanged from the decision above), and registering the tools
always with a per-call refusal — an unlisted tool cannot be tricked into a
call.

**Every call is confirmed by the user through elicitation.** The tool reads the
snapshot first, refuses what cannot apply (no held change, a retry while
autosync is paused, a bad scope, an unknown stack) without asking, then asks a
question built only from skipper's own state: the stack name only when it fits
the plain-name pattern, the held commit likewise, never repo text. A client without elicitation gets an error;
decline and cancel send nothing. Rejected: relying on the client's tool
permission prompt alone — it is the agent's allowlist that decides that, and
the docs tell the operator never to allowlist these two, but the server cannot
see that setting.

**On protocol 2026-07-28 the question travels as an input request (SEP-2322).**
The SDK refuses a server-initiated `elicitation/create` there; the call instead
returns `input_required` with the question and a `requestState`, and the
client calls again with the answer. The state is an HMAC (per-process random
key) over the tool, its arguments, the question and a 10-minute expiry, so an
answer counts only for the question this server asked about this exact call:
a forged `accept`, one for other arguments, or one after the state changed
(another question) just asks again. Each state counts once: the server keeps
the answered states in memory until they expire, so a replayed answer asks
again too. Older protocol versions keep the server request.

**The audit line records the outcome**: `asked`, `applied`, `not_confirmed`,
`refused`, or `failed` for a confirmed write skipper did not take, beside the
existing status.

## Consequences

- The agent sees exactly what the API publishes; the roster carries no
  deploy-shaping config (`deploy_health_check`, `depends_on`), so
  `skipper_explain` sees a timeout shortfall or a dependency only through the
  messages that name it.
- A secret shape `FreeText` does not know still passes; the redaction is a
  second line, not a guarantee. Keep secrets in env files, which skipper masks
  at the source.
- Tests run the real API handlers (`ui.SnapshotHandler`, `ui.DeploysHandler`,
  `ui.AuditHandler`, `ui.CommitHandler`, the `allowed_hosts` check) over fixtures built from
  skipper's own types, so a renamed JSON field breaks the build or a test
  rather than the agent.
