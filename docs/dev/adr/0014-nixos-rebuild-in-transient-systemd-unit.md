# ADR-0014: NixOS rebuild runs in a transient systemd unit

Status: accepted
Date: 2026-07-10

## Context

When skipper updates the very host it runs on, `nixos-rebuild switch` restarts the skipper service. Run as a direct child (or behind any client process in skipper's cgroup), this deadlocks:

1. skipper starts the rebuild and waits for it,
2. `switch-to-configuration` runs `systemctl stop skipper-cd.service`,
3. the stop cannot complete until every process in the cgroup exits, and graceful shutdown (ADR-0007) waits for the running deploy, which *is* the rebuild,
4. after `TimeoutStopSec` systemd SIGKILLs the cgroup and the half-finished switch with it.

Because nix hashes are persisted before the rebuild (ADR-0005), the killed update would also be silently recorded as done. A transient unit alone is not enough: `systemd-run --wait` keeps a *client* process in skipper's cgroup, which recreates the deadlock.

## Decision

- **Fire-and-forget.** The rebuild is `systemd-run --unit=skipper-nixos-rebuild --same-dir --setenv=PATH=… --property=RuntimeMaxSec=<timeout> nixos-rebuild switch --flake <flake>`, plus the completion record of ADR-0025, with no `--wait`, `--pipe` or `--collect`. `--same-dir` lets a relative `--flake` find the clone. `systemd-run` returns as soon as the unit starts, so no client remains in skipper's cgroup and the stop completes. `--collect` is omitted so a *failed* unit lingers for its state to be read; `systemctl reset-failed` before each run frees the fixed name.
- **skipper polls the unit to completion** (`waitForUnit` in `internal/nixos.Rebuild`) with `systemctl show -p ActiveState -p Result` through the `Outputter`: one read of the state, never the exit codes of `is-active`/`is-failed` (a probe that merely failed would read as a finished unit). An unreadable answer is never "finished"; five in a row end the wait.
- **A signal is not a clean end.** systemd counts a main process that dies from SIGTERM, SIGINT or SIGHUP as `Result=success` (systemd.service(5), `SuccessExitStatus=`), and a `nixos-rebuild` that catches the stop may even exit 0 or 4. The unit therefore runs it under a shell wrapper that traps these signals and exits 143, whatever the command answers. skipper reads 143 with service result `exit-code` as cut off; a runtime limit reads `timeout` and stays a failure. A signal that arrives before the trap is set ends the shell itself, which the unit's completion record still shows (ADR-0025). The wrapper's `$@` and `$?` are safe from the `daemon-reload` of a switch: systemd passed them to the shell when the unit started, and a reload only changes what is run later, as the completion record is. `Type=oneshot`, for which no signal is clean, was rejected: `systemd-run` then waits for the unit to finish, and `RuntimeMaxSec` does not apply to it.
- **Shutdown abandons the wait.** The deployer holds the shutdown context (`Config.ShutdownCtx`); on shutdown a rebuild that has not started is not started (ADR-0025). Once it runs, the poll stops, the detached unit finishes the switch, the run counts the rebuild as not applied, deploys no stacks and exits promptly. The restarted service's startup sync settles the in-flight marker by the unit's record (ADR-0025) and deploys the stacks; a rebuild that applied is not repeated.
- **systemd bounds the runtime.** `RuntimeMaxSec` = `nixos_rebuild.timeout_seconds` (default 3600); on expiry the unit ends `failed`, an ordinary rebuild failure (hashes reverted, `_nixos` failed, stacks aborted, retried per ADR-0015). A skipper-side deadline in the poll loop was rejected: it would end when skipper restarts mid-switch, exactly when the unit is meant to outlive skipper.
- **Runtime shutdown is bounded too.** Webhook, autosync, startup and reconcile runs share one cancellable context; the reconcile ticker itself stops on the shutdown signal. Shutdown waits up to 10 minutes for the in-flight run, then cancels it and waits for it to stop (a cancelled run stores no hold, Invariant 9). A cancelled run stops before its next stack, so stacks it did not reach report nothing, and a cancelled bootstrap run saves no state (ADR-0051). With `nixos_rebuild` enabled, the hashes that phase already saved remain; the run after it saves after each stack, and still refreshes no image of a stack not yet recorded. `/healthz` answers 503 once a single run has held the deploy lock past 2 hours (plus `nixos_rebuild.timeout_seconds` when enabled), measured on the deployer's injectable clock. A run-wide deadline in normal operation was rejected: each command has its own timeout and a legitimate long rebuild must not be cut.
- The runner sets `cmd.WaitDelay` (`internal/command`) as a general safeguard: once the context is cancelled, `Wait` waits at most that long for pipes to drain, then closes them, so a grandchild holding an output pipe cannot wedge shutdown.

## Consequences

- Self-updates cannot deadlock the service stop; the switch completes independently of skipper's lifecycle.
- The rebuild's output no longer streams into skipper's log pipeline (ADR-0013); it lives in the journal (`journalctl -u skipper-nixos-rebuild`).
- A rebuild still running when another is dispatched makes `systemd-run` fail loudly on the fixed unit name; the run aborts and the next sync retries. Runs serialize, so this only happens across an abandoned wait.
- `systemd-run` must be on the service PATH (the NixOS module adds `pkgs.systemd` when `nixosRebuild` is enabled); non-systemd hosts cannot use `nixos_rebuild`.
- A rebuild killed while skipper is down is repeated on the next startup (ADR-0025).
