# ADR-0076: A versioned state file that refuses what it cannot read

Status: accepted
Date: 2026-12-02

## Context

`state.yaml` held `held`, `stack_commits` and the hashes behind every change decision, but decoded leniently and treated any parse failure as "corrupt: redeploy everything" (ADR-0051). A downgrade, or a file with a field this build did not know, silently dropped those fields; hash keys were absolute paths, so moving `repo_dir` marked every stack changed.

## Decision

- The file carries `version`. A newer version, or an unknown key or type (strict decoding, like the config), is **refused**: the run deploys nothing, leaves the file untouched and reports the reason once as a `_config` failure (ADR-0055). A file that exists but cannot be read (wrong owner, an I/O error) is refused the same way, because its content may be intact. Only content that is not YAML at all still reads as empty and redeploys everything, with ADR-0051's no-refresh bootstrap.
- A file without `version` is migrated on load; the next save writes the current format.
- The current format is version 5: 1 introduced the field, 2 the `unrestored` map, 3 `possibly_running`, 4 the per-service `baselines`, 5 the `inputs2:` prefix of a hold's fingerprint. A version 4 skipper would read the prefixed fingerprint as a new push and deploy the held change. Version 5 also adds `nixos_rebuild_unrecorded`, set on load for a rebuild marker from an older file (ADR-0025). The load keeps an older hold as it is; it is converted at its stack's turn (ADR-0062).
- Hash keys inside the clone are stored relative to `repo_dir`, so a moved clone changes nothing. Files outside it keep absolute paths.
- `state_dir` names the directory explicitly; it defaults to the parent of `repo_dir`, today's location.

## Rejected

- **Redeploy on any unreadable state.** Safe for containers thanks to ADR-0051, but it discards held changes and per-stack rollback bases without a word, and a downgrade then overwrites the newer file for good.
- **Lenient decoding with a version check only.** An unknown field inside the same version (a typo, a half-applied edit) would still vanish on the next save.

## Consequences

A downgrade, a hand-edited file or one skipper cannot read stops deploys until the operator upgrades, fixes the file or moves it aside, which is the intended loud failure. Every future format change, a new meaning of an existing field included, needs a version bump and a migration step.
