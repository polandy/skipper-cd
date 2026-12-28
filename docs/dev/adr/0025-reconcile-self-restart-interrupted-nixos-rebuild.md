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
  temp file and rename. Its command line has the `:` prefix, so systemd leaves
  `$` to the shell. The systemd escape `$$` is no substitute: a transient unit
  is read back with it escaped once more after a `daemon-reload`, which every
  switch runs, and the shell then expands `$$` to its process ID.
- **The started record.** Before each rebuild skipper replaces the record by the
  word `started`, so an earlier one cannot vouch for it. A unit that ends
  without writing its record leaves that word, which reads as cut off.
- **The marker.** Before the rebuild skipper persists the pre-saved hashes
  ([ADR-0005](0005-nixos-hashes-saved-before-rebuild.md)) and the changed files
  in `state.NixOSRebuildInFlight`. On shutdown it emits nothing and keeps both.
- **No saved marker, no rebuild.** If state cannot be saved, `_nixos` fails with
  the reason, the stack deploys abort and the next sync tries again; it is not
  counted towards the hold. A cut-off rebuild would otherwise be judged by
  whatever the file still holds, at worst as a success. State is saved once
  before the record is reset, so a marker still on disk keeps its record, and a
  marker save that reports an error is reverted, as it may have landed. An
  operator retry that got this far stays pending for the next run.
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
| exited 0, service result `success` | applied | `_nixos` success |
| exited 4, service result `exit-code` | applied, units failed | `_nixos` failed naming the units, no repeat ([ADR-0071](0071-rebuild-with-failed-units-is-applied.md)) |
| `started`, incomplete, or stopped from outside (a signal, or the wrapper's 143 of [ADR-0014](0014-nixos-rebuild-in-transient-systemd-unit.md)) | cut off | `_nixos` failed, counted; rebuild again in the same run until the hold |
| anything else (exit status, runtime limit, crash) | failed | `_nixos` failed, counted; rebuild after the backoff |
| no file | started by release 0.47.0, which lost the record at the reload | `_nixos` failed, not counted and the count reset; rebuild again in the same run |

  A rebuild that did not apply has its pre-saved hashes blanked in state, so it
  stays due while autosync is paused and after a repeat that fails.
- **A marker without a record to expect.** A release that wrote a state file
  below version 5 started its unit without the record. Loading such a file with
  a marker sets `state.NixOSRebuildUnrecorded`, which is saved and cleared with
  the marker, so a save before the marker is settled does not lose it. The next
  run then ignores the record file and asks only the unit: it waits while the
  unit runs, a unit that reads failed is judged as above, and anything else is a
  `_nixos` success, as the old version judged it. Otherwise skipper's upgrade
  through its own rebuild would report a finished rebuild as cut off. The file
  version tells the two apart without guessing: a marker set by this version is
  never read this way.
- **A lost record is no attempt.** Release 0.47.0 wrote no `started` record and
  counted every finished rebuild as cut off. The rebuild that upgrades it leaves
  no file, whatever its count was, so counting it could hold an applied
  configuration. The repeat writes `started` first, so it counts and cannot loop.
- **Every other attempt that did not apply counts** towards the hold of
  [ADR-0064](0064-failures-before-start-back-off-then-hold.md), whether it ended
  while skipper ran or was down. A failure waits 5, then 10 minutes. A cut-off
  repeats without waiting: at once after a restart, else on the next sync. The
  third attempt with the same nix files, of either kind, holds the rebuild until
  a nix file changes or an operator retries it.
- **A unit state that cannot be read** (or a shutdown during the wait) leaves
  the outcome open: the marker stays and the stack deploys abort.
- **The same rules cover a skipper that keeps running.** A unit that reads
  failed is judged by its service result, `ExecMainCode` and `ExecMainStatus`
  as the record is: a status counts only for a process that exited, else it is
  a signal number.

## Consequences

- `_nixos` success means the switch ran to its end. The one exception is a
  rebuild started before state file version 5: one cut off or never started
  still reads as a success unless its unit reads failed. Builds of `main`
  between the record and version 5 are judged the same way; no release is one
  of them.
- A rebuild that itself takes the host down or ends its own unit runs three
  times, then is held.
- Three unrelated cut-offs of the same nix files (host reboots, say) hold it too,
  and need a retry.
- A record that the unit cannot write (full disk) reads as cut off, and the
  rebuild repeats; repeating an applied configuration changes nothing. If skipper
  cannot write `started`, it does not start the rebuild and the stack deploys
  abort.
- Release 0.47.0 left files named `<pid>SKIPPER_REBUILD_RESULT` in the clone.
  They are untracked and no hashed input, so they neither trigger nor block
  anything, and skipper does not remove them.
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
