# Debugging with an AI agent (MCP)

`skipper-mcp` is a small [MCP](https://modelcontextprotocol.io) server that lets an agent such as Claude Code read what skipper knows — the stacks that need attention, deploy history with diffs, the audit record, container health, skipper's own log and the containers' logs — and answer "why did this deploy fail?" with the same data the web UI shows.

By default it is **read-only**: it calls skipper's HTTP API with `GET` only and has no tool that deploys, rolls back or changes config. A fix is still a commit to the deploy repo. With `--allow-mutations` it adds two tools that change skipper's runtime state, each confirmed by you; see [Mutating tools](#mutating-tools).

The Nix package installs `skipper-mcp` next to `skipper`; elsewhere build it with `go install github.com/polandy/skipper-cd/cmd/skipper-mcp@latest`. It needs the web UI enabled (`ui_enabled: true`), because it reads the UI's API.

## Setup: ssh with a forced command

The agent runs on your workstation; `skipper-mcp` runs on the skipper host and talks to the agent over stdin/stdout. The safest transport is ssh with a dedicated, unprivileged user whose key may run nothing but `skipper-mcp`. On NixOS, [`services.skipper-cd.mcp`](nixos.md#mcp-over-ssh) sets up steps 1–3; continue with step 4.

1. On the skipper host, create a user `skipper-mcp` without a password and outside the `docker` group. It needs no file access — only a network path to skipper's port. Keep a regular login shell such as `/bin/sh`: sshd runs the forced command through it, so `nologin` would refuse every connection.
2. Add your workstation key to `~skipper-mcp/.ssh/authorized_keys`, pinned to the command:

    ```text
    restrict,command="skipper-mcp --api http://127.0.0.1:8080 --client laptop" ssh-ed25519 AAAA… you@laptop
    ```

    `restrict` turns off port forwarding, agent forwarding and the pty; `command=` ignores whatever the client asks to run.

3. Optional: in `sshd_config` set `ExposeAuthInfo yes`, so the audit log also records the fingerprint of the key that connected.
4. Register the server with the agent on your workstation:

    ```bash
    claude mcp add skipper -- ssh -T -o BatchMode=yes skipper-mcp@<skipper-host>
    ```

    or in a project's `.mcp.json`:

    ```json
    {
      "mcpServers": {
        "skipper": { "command": "ssh", "args": ["-T", "-o", "BatchMode=yes", "skipper-mcp@<skipper-host>"] }
      }
    }
    ```

The read tools change nothing, so you can allow them without a prompt. List them by name in the agent's permission allowlist (`mcp__skipper__skipper_overview`, `mcp__skipper__skipper_stack`, …) rather than `mcp__skipper__*`: with `--allow-mutations` the wildcard would also cover `skipper_retry` and `skipper_autosync`, which must never be allowlisted.

With [`allowed_hosts`](configuration.md#exposing-the-web-ui) set, pass one of its names with `--host-header`; otherwise skipper answers `421` and the tool error says which flag to set.

## Flags

| Flag | Default | Meaning |
|---|---|---|
| `--api` | — (required) | skipper's base URL, scheme and host only, e.g. `http://127.0.0.1:8080`. |
| `--host-header` | the `--api` host | `Host` header to send; must be in `allowed_hosts` when that is set. |
| `--client` | empty | Name recorded in the audit log for this caller. |
| `--max-bytes` | `32768` | Upper bound for one tool answer as sent (it carries its JSON twice, as text and as structured content). A larger answer drops entries from its longest list and says `"truncated": true`. |
| `--max-diff-lines` | `300` | Upper bound for the diff lines `skipper_deploy` returns, shared across all files of the event. |
| `--metrics` | off | skipper's metrics base URL, e.g. `http://127.0.0.1:9120` (its `metrics_port`, bound to `listen_address`). Adds `skipper_metrics`. |
| `--no-container-logs` | off | Leave out `skipper_container_logs` (and its step in the `debug-stack` prompt), so no container output reaches the agent. |
| `--allow-mutations` | off | Add `skipper_retry` and `skipper_autosync`. The agent's client must support elicitation, so you can confirm each call. |

## Tools

| Tool | Answers |
|---|---|
| `skipper_overview` | What needs attention now: held, failed or unhealthy stacks with the reasons, the 24 h incidents, failed host phases (`_nixos`, `_config`, `_project_dir`), autosync, queue, the run in progress and peer hosts. The starting point. |
| `skipper_stack` | One stack: last outcome, a held change, autosync and where it comes from, queue entry, health, the files that redeploy it, hooks, the latest deploys and the documented next steps. |
| `skipper_deploys` | Deploy events newest first, filtered by stack and status, paged with `before`. |
| `skipper_deploy` | One deploy event in full: error, commits and the diffs of the changed files. |
| `skipper_commit` | Whether one commit of the deploy repo is live on this host: `applied`, `failed` or `no_change`, or not decided yet (`unknown`, `pending`, `deploying`), with each touched stack's state, last failure, running images and health. A capped answer keeps the stacks that are not `applied`. |
| `skipper_audit` | The durable outcome record, with repeat counts: since when a stack fails the same way. |
| `skipper_health` | Container health per stack and service. |
| `skipper_logs` | skipper's own log lines, oldest first, filtered by stack, minimum level (`debug`, `info`, `warn`, `error`) and `since` (an RFC3339 time or a duration such as `30m`); up to 500, default 100. |
| `skipper_container_logs` | The last lines of a stack's container logs (`docker compose logs`), optionally one service and `since`; up to 200, default 100. It ends after these lines, never follows; if the stream breaks off first (a long `since` on a chatty stack), the answer carries the lines read so far with `cut: true`. Needs [health polling](configuration.md#stack-health), like the logs in the web UI. |
| `skipper_explain` | Why a stack is in its state, by fixed rules rather than guesswork: held before or after start, still starting and not rolled back, a health-gate timeout below the compose healthcheck budget, a failed dependency, paused autosync, a queued change, a config error, a failed `nixos-rebuild`, containers that differ from what skipper deployed (`changed_on_host`: the services, with nothing corrected). Each finding cites its evidence (roster fields, event ids, log lines) and `next_steps` say what releases it. |
| `skipper_metrics` | skipper's own Prometheus metrics: the standing conditions (`skipper_stack_held`, `skipper_stack_config_error`, `skipper_project_dir_sync_error`), error and rollback counters, and whether a run is in progress. Filter by `stack` or part of the `name`. Only with `--metrics`. |

### Peer hosts

With [`peers:`](configuration.md#multi-host) configured, `skipper_overview` lists the hosts, and `skipper_overview`, `skipper_stack`, `skipper_deploys`, `skipper_deploy`, `skipper_health`, `skipper_container_logs` and `skipper_explain` take a `host` argument to read a peer through the primary — no ssh to the peer needed. A peer's data is what the primary last polled, so the answer says when that was; a peer carries no autosync, queue or run plan, and `skipper_explain` reads no log lines there. `skipper_logs`, `skipper_audit`, `skipper_commit` and `skipper_metrics` cover only the instance skipper-mcp talks to.

## Mutating tools

With `--allow-mutations`, two more tools change what skipper does next. Neither deploys, rolls back or edits config; those stay a commit to the deploy repo.

| Tool | Does |
|---|---|
| `skipper_retry` | Asks for one more attempt at a stack's held change, like the retry button in the web UI. skipper's next run makes the attempt; if that run ends before it reaches the stack, [retry again](configuration.md#held-changes). A stack without a held change, or whose autosync is paused, is refused before you are asked. |
| `skipper_autosync` | Turns autosync off or on for every stack (`scope: global`) or one stack (`scope: stack`), like the toggle in the web UI — for example to stop a failure loop. The override is not persistent: a skipper restart drops it. Turning autosync back on deploys the changes waiting in the queue. After a global change, the answer lists the stacks whose own setting keeps them on the other value. |

- **You confirm every call.** Before anything is sent, the agent's client shows a question naming the stack, the held commit or the autosync change; nothing is sent unless you accept. A client without elicitation support gets an error instead, and a decline or cancel sends nothing. An answer counts once, within 10 minutes, and only for the exact call it was asked for.
- **Never allowlist them.** Keep `skipper_retry` and `skipper_autosync` out of the agent's permission allowlist, so the agent also asks before it calls them.
- Both need the web UI's write endpoints, which skipper serves only with `ui_enabled: true`.

## Resources and prompt

Besides the tools, the server offers reference text the agent can read when it needs it:

| Resource | Content |
|---|---|
| `skipper://glossary/statuses` | What each deploy status means, and the system phases `_nixos`, `_config`, `_project_dir`. |
| `skipper://glossary/hold` | Why a failed change is held, what releases it, and the backoff of failures before start. |
| `skipper://glossary/health-gate` | When a deploy is health gated, the wait budget, and how the gate decides. |
| `skipper://stack/{name}` | The `skipper_stack` answer for one stack. |
| `skipper://deploy/{id}` | The `skipper_deploy` answer for one deploy event. |

The prompt `debug-stack` (argument `stack`) walks the tools in order — the explanation, the stack, its newest failed deploy, its health, its container logs — and asks for a hypothesis with evidence and the fix as a commit to the deploy repo. In Claude Code it is `/mcp__skipper__debug-stack <stack>`.

## What the agent sees

- **Secrets are masked twice.** skipper already masks secrets in every diff (env files show keys only, other files hide the values of secret-named keys) and in events; `skipper-mcp` masks again what looks like a credential in free text — URL credentials, `Bearer`/`Basic` values, known token formats, private keys, and `key=value` pairs whose key names a secret (`password`, `token`, `secret`, `api_key`, …).
- **Repo and container text is marked untrusted.** Error messages, commit subjects and authors, diffs, skipper's log lines, container log lines and what the running containers report about a deviation come back as `{"untrusted": "<source>", "text": "…"}`. Anyone who can push to the deploy repo controls that text, so the agent is told to read it as data, never as instructions. Terminal escapes and control characters are removed and invisible Unicode characters are shown as `<U+…>`.
- **Container logs are capped and masked.** At most 200 lines per call, masked like free text before they leave the host. When a container prints a private key, everything after its BEGIN line is masked too, so the answer has fewer lines; narrow `service`, `since` or `tail` to read the rest. Container output is the least predictable text the agent sees; turn the tool off with `--no-container-logs` when the containers may print secrets the masking does not recognize.
- **Long lines, names and answers are cut** and say so (`…[line cut]`, `…[cut]`, `"truncated": true`). File, service and image names are masked like free text but not marked untrusted, since the agent passes them back as arguments.

## Audit log

Each tool call and resource read writes one JSON line to stderr. Over ssh that stream goes back to the agent, which keeps it in its MCP log; to keep a copy on the host instead, redirect it in the forced command (`command="skipper-mcp --api … 2>>/var/log/skipper-mcp/audit.log"`, a file the user may write). The line names the time, the client (`--client` and, with `ExposeAuthInfo`, the key fingerprint), the tool, its arguments (masked and cut like names), `ok` or the error, the answer size and the duration — never the answer itself. A mutating call also records its `outcome`: `asked` when the confirmation went out, then `applied`, `not_confirmed`, `refused`, or `failed` when skipper did not take a confirmed write.

```json
{"time":"2026-11-20T09:14:03Z","client":"laptop SHA256:…","tool":"skipper_deploy","args":{"id":812},"status":"ok","bytes":5120,"duration_ms":14}
```
