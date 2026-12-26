# ADR-0025: Settle an interrupted NixOS rebuild by the record its unit wrote

Status: accepted
Date: 2026-07-15

## Context

A NixOS rebuild runs in a transient systemd unit outside skipper's cgroup so its
`switch-to-configuration` can restart `skipper-cd.service`
([ADR-0014](0014-nixos-rebuild-in-transient-systemd-unit.md)). The restarted
skipper finds a rebuild whose outcome nobody recorded. Reporting it as failed is
wrong when the switch applied; reporting it as a success is wrong when a host
reboot or shutdown cut it off.

The unit's state cannot tell the two apart: a successful transient unit is
garbage-collected, a reboot forgets every unit, and a unit stopped with
`SIGTERM` reads `inactive` with `Result=success`.

## Decision

The rebuild unit records its own end, and only that record counts as success.

- **The record.** `ExecStopPost=` writes `$SERVICE_RESULT $EXIT_CODE
  $EXIT_STATUS $INVOCATION_ID` to `<state_dir>/nixos-rebuild.result`, by
  temp file and rename. skipper removes the record before each rebuild, so an
  earlier one cannot vouch for it.
- **The marker.** Before the rebuild skipper persists the pre-saved hashes
  ([ADR-0005](0005-nixos-hashes-saved-before-rebuild.md)) and the changed files
  in `state.NixOSRebuildInFlight`. On shutdown it emits nothing and keeps both.
- **A rebuild that never started leaves no marker.** A run that finds the
  shutdown already requested returns before the pre-save and records nothing. If
  the shutdown arrives between the pre-save and the start, `systemd-run` fails
  (`nixos.ErrNotStarted`) and the hashes and the marker are reverted. Neither
  emits an event nor counts a failure; the next startup sees the change again
  and rebuilds.
- **The next run** settles a set marker before it compares anything. While the
  unit still runs it waits. Then the record decides:

| record | meaning | what happens |
|---|---|---|
| exited 0 | applied | `_nixos` success |
| exited 4 | applied, units failed | `_nixos` failed naming the units, no repeat ([ADR-0071](0071-rebuild-with-failed-units-is-applied.md)) |
| none, or stopped from outside | cut off | `_nixos` failed, rebuild again in the same run |
| anything else (exit status, runtime limit, crash) | failed | `_nixos` failed, rebuild again in the same run |

  A rebuild that did not apply has its pre-saved hashes blanked in state, so it
  stays due while autosync is paused and after a repeat that fails.
- **A unit state that cannot be read** (or a shutdown during the wait) leaves
  the outcome open: the marker stays and the stack deploys abort.
- **The same check covers a skipper that keeps running.** A rebuild unit stopped
  from outside is a `_nixos` failure without the backoff of
  [ADR-0064](0064-failures-before-start-back-off-then-hold.md): the next run repeats it.

## Consequences

- `_nixos` success means the switch ran to its end.
- A cut-off rebuild runs again at once, with no limit: a rebuild that itself
  takes the host down would repeat after each boot.
- A record that cannot be written (full disk) reads as cut off, and the rebuild
  repeats; repeating an applied configuration changes nothing.
- The files a settled rebuild lists are the marker's, so they survive the
  restart.
- A shutdown that kills `systemd-run` just after systemd accepted the unit also
  reads as not started. The next startup then rebuilds a configuration that may
  already be applied; repeating a switch is harmless, missing one is not.

## Alternatives considered

- **Treat a marker as success** (the pre-saved hashes already assert it).
  Reports a rebuild cut off by a reboot as applied and never repeats it.
- **Ask systemd for the unit's state.** Cannot distinguish the cases above.
- **Compare `/run/current-system` with the built derivation.** Only available in
  `change_detection: derivation`, and needs the store path of the target.
- **Compare the kernel's boot ID.** Misses a unit stopped without a reboot.
