# ADR-0005: NixOS hashes are persisted before the rebuild runs

Status: accepted
Date: 2026-07-09 (documents an existing decision)

## Context

skipper-cd can run `nixos-rebuild switch` when nix files change. The rebuild
may restart the skipper-cd service itself — killing the process in the
middle of its own deploy run.

## Decision

The new nix file hashes are written to `state.yaml` (reserved stack key
`_nixos`) *before* `nixos-rebuild` starts. NixOS rebuild runs before any
stack deploys; if it fails, all stack deploys abort.

## Consequences

- After a rebuild-induced restart, the startup deploy run sees unchanged nix
  hashes and does not rebuild again (no rebuild loop).
- If the rebuild fails, the already-persisted hashes mean it is *not*
  retried on the next unchanged push; a fixing commit (or state removal)
  triggers the retry. This trade-off is accepted to avoid rebuild loops.
  (Refined by [ADR-0015](0015-revert-nix-hashes-on-surviving-rebuild-failure.md):
  a rebuild that fails while skipper stays alive now reverts the pre-saved
  hashes so the next sync retries. After a restart they are kept only if the
  rebuild applied, [ADR-0025](0025-reconcile-self-restart-interrupted-nixos-rebuild.md).)
- Stack deploys interrupted by the restart are caught up on startup, because
  their hashes were not yet persisted.
