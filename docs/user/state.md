# skipper-cd State File — Reference

Deployment state is persisted at `state.yaml` in the [`state_dir`](configuration.md#top-level-fields) (default: the parent of `repo_dir`, `/var/lib/skipper`). It stores the per-file hashes from the last successful deployment of each stack, as well as the Git commit SHA that future deploys diff against (`last_deployed_commit`). That commit advances to `HEAD` at the end of a run — but not while a change is still queued by [paused autosync](autosync.md), so a deferred change keeps its diff base until it actually deploys, and not when a first run is cut short.

The file is also saved after each stack of a run, whenever that stack changed it. A run killed midway (OOM, host reboot) therefore resumes where it stopped: the stacks it already finished are not deployed again, and their `pre_deploy`/`post_deploy` hooks do not run a second time. The one exception is a run that starts with nothing recorded, which saves its stacks only at its end. When a [NixOS rebuild](nixos.md#nixos-rebuild) interrupted that first run, the rebuild's hashes are recorded, and the run that resumes it saves after each stack as usual. Either way a resumed first run leaves the images already on the host untouched for each stack it has not deployed yet. A save that fails (full disk, unwritable directory) does not stop the run: it is logged and counted in [`skipper_state_save_errors_total`](metrics.md). The one exception is the save before a [NixOS rebuild](nixos.md#nixos-rebuild): if it fails, the rebuild does not start.

Each stack also keeps its own base in `stack_commits`: the `HEAD` of the last run that deployed it or found it unchanged. A stack's rollback restores its compose file from that commit, and its diffs are computed against it. A stack whose deploy failed keeps its old base, so retrying a broken change rolls back to the version that last worked, never to the broken one. A stack without an entry falls back to `last_deployed_commit`.

A `held` map records each stack whose change is [held](configuration.md#held-changes) after its new version failed: a fingerprint of the exact inputs that failed, when, the failure's status and its newest commit. A run skips a held stack while its inputs still match that fingerprint; a new push, a retry or a revert releases it. A change that failed before it started is recorded there too, with `attempts` (its consecutive failures) and, until the third one, `retry_at`: the run skips it until then and attempts it again afterwards.

An `unrestored` map names each stack that still runs a failed new version because its rollback was skipped: rollback is off, the update is beyond `patch_only`, or the version was still starting when the health gate ran out. The entry ends when a deploy or a revert brings the stack to its recorded version, when a later failed change is rolled back (even if that rollback fails), or when the stack leaves the deploy set.

A `possibly_running` map lists, after a failed deploy of a stack, the commits its containers may run: the failed version when it was left running, both versions when an `up` failed or was cut short by a shutdown, or the restored one after a rollback. A failed rollout that only had to remove its own new container leaves the entry as it was. When only a file outside the clone changed (a host `env_files` entry), there is no new commit and the list names the current one. The next deploy, revert or self-heal compares the stack's [networks](configuration.md#changed-networks) with these commits. The entry ends when a deploy or a revert brings the stack to its recorded version. A run that finds the stack's inputs unchanged but the entry still there [brings the containers back](configuration.md#held-changes) to that version first.

The file carries a `version` field (currently `5`). Hash keys of files inside the repo clone are stored **relative to it**, so moving `repo_dir` does not mark every stack changed; files outside the clone (env files, `vars_file`) keep their absolute path.

- A file without `version`, or with version 1 to 4 (all written by an older skipper), is migrated on load, and the next save rewrites it in the current format. The migration itself redeploys nothing, but the newer skipper may track more files: some stacks [redeploy once](#after-an-upgrade). An older skipper from 0.37.0 on refuses a version 5 file; one before 0.37.0 does not check the version (see [Tracked inputs](#tracked-inputs)). A version 4 file differs in the fingerprints under `held` and has no `nixos_rebuild_unrecorded`. A version 3 file has no `baselines`. `possibly_running` is filled from the `held` entries of changes that failed after they started. The versions before 2 did not record whether a rollback was skipped, so each `held` entry with `status: failed` and no `attempts` is also listed under `unrestored`.
- A file with a **newer** `version`, or with a key or type this build does not know, is refused: skipper reports the reason once as a failed `_config` deploy event (and the `skipper_stack_config_error` gauge stays up), deploys nothing and leaves the file untouched, so a downgrade never silently drops `held` or `stack_commits`. Upgrade skipper, or move the file aside to redeploy every stack.
- A file that exists but **cannot be read** (wrong owner after a restore, an I/O error) is refused the same way: nothing deploys, and the file is left untouched. Make it readable for skipper's user; the next run then deploys as usual.

```yaml
version: 5
last_deployed_commit: abc123def456...
stack_commits:
  traefik: abc123def456...
  gitea: 0f1e2d3c4b5a...
stacks:
  traefik:
    modules/traefik/docker-compose.yml: 9f86d081...
  gitea:
    modules/gitea/docker-compose.yml: aabbccdd...
    /run/secrets/rendered/skipper/compose.env: 11223344...
```

With the [web UI](configuration.md) enabled you don't need to read this file to answer *"why didn't my stack redeploy?"*: expanding a stack in the **Stacks** view lists exactly these tracked inputs, and — after a clean deploy — the commit none of them has changed since.

Two image maps are kept, and they answer different questions:

- `images` — the **image references the compose file asks for**, per service. This alone decides whether a deploy needs a `docker compose pull`.
- `running_images` — the **image each service actually ran** after the last successful deploy or [self-heal](configuration.md#self-heal) redeploy: the reference the container runs, plus a short image id when that reference carries no digest (`nextcloud:34-ghostscript@40c2d6f1d8f0`; a digest-pinned `traefik:v3.7.9@sha256:…` is kept as-is). `docker compose run` one-off containers are left out. It is the baseline the next deploy's reported version change is measured against, so a floating tag that moved shows up as the version change it is. It is never a change-detection input: editing nothing but this cannot trigger a deploy.

A `baselines` map records, per stack, `recorded_at` and for each service what it ran when skipper last applied it: `image`, `image_id` (short), `config_hash`, the number of `containers` (this and every other field leaves out `docker compose run` one-off containers), `exited` (all of them stopped), `restart_policy`, the `memory` (bytes) and `nano_cpus` limits, and `networks`. It is written after a successful deploy, a revert, a rollback or a self-heal redeploy, and removed when a failed version is left running (rollback off or skipped, still starting when the health gate or a rollout ran out, or the rollback failed). A read that fails, or that misses a container, is logged and keeps the previous entry; it never fails a deploy. The [deviation check](configuration.md#deviation-check) compares the running containers with it. A stack without an entry is compared by image only, with `running_images`, and not at all while it is listed under `unrestored` or `possibly_running`.

A `project_dirs` map records each stack's compose project directory (its `project_directory`, or the compose file's own directory) from its last successful deploy. It lets skipper recognise a stack's running compose project by the `com.docker.compose.project.working_dir` label even after the stack is removed from the repo — the basis for [orphan detection](#orphaned-stacks).

When a stack leaves the deploy set — its directory is gone from the repo, or its entry from the `stacks:` list — the first run that sees it gone records a `removed` deploy event for it and drops its `stacks`, `images`, `running_images` and `baselines` entries; its `project_dirs` entry is kept, so its still-running containers stay recognisable as [orphaned](#orphaned-stacks) rather than unmanaged. Nothing is torn down. A stack added back later therefore deploys from scratch. With [stack discovery](configuration.md#stack-discovery) on, a run that discovers **no** stacks at all — usually a broken or empty clone, not a deleted fleet — reports nothing removed and drops no state; it logs a warning only if state still holds stacks it could have reported. With `stack_discovery: false` the set is the `stacks:` list itself, so emptying it removes every stack it named, like dropping a single entry. The reserved keys (`_nixos`, below) are never stacks and never count.

If the state file is absent or is not parseable YAML at all (e.g. after a fresh install or corruption), all stacks are redeployed on the next run — but that run deliberately does **not** refresh images already on the host, so no floating tag moves unattended (see [First run and state loss](configuration.md#first-run-and-state-loss)). **Back this directory up** with the rest of your host state.

NixOS rebuild state (when [configured](nixos.md#nixos-rebuild)) is tracked under the reserved stack key `_nixos`: the hashes of the nix files, and — in the default [`change_detection: derivation`](nixos.md#change-detection) — the system derivation under the reserved key `@system-drv`, which cannot collide with a file path. In `files` mode the key is ignored and dropped on the next rebuild. State is written atomically and durably (temp file, fsync, rename, directory fsync), so neither a crash nor a power loss leaves it truncated.

A transient top-level key `nixos_rebuild_in_flight` may appear while a rebuild is running: it lists the changed nix files (or only `@system-drv` when the system changed without a nix-file change) and is written just before a rebuild whose `switch-to-configuration` may restart skipper-cd. It is cleared as soon as the rebuild's outcome is recorded, so it is normally absent. After a restart, skipper-cd waits for a rebuild unit that still runs and then reads `nixos-rebuild.result`, the file in the same directory in which the unit records how it ended: a rebuild that ran to its end is a `_nixos` success (or a failure naming the units that failed); any other is a `_nixos` failure and its hashes are blanked so it stays due. The file reads `started` until the unit ends; a missing file means that version 0.47.0 lost it, and the rebuild runs again without counting as an attempt. Any other failure counts in `held` like a failed attempt: a cut-off rebuild runs again at once, a failed one after its `retry_at`, and the third attempt is held. If the unit's state cannot be read, the marker stays and the stack deploys abort until a later run can.

The key `nixos_rebuild_unrecorded: true` next to it means that a skipper which wrote a version 4 file or older started the rebuild, as when skipper is upgraded by its own rebuild. That rebuild leaves no `nixos-rebuild.result`, so only its unit counts: skipper waits while the unit runs, a unit that failed is a `_nixos` failure, and anything else is a `_nixos` success. A rebuild that was cut off or never started under the old skipper therefore also reads as a success, as it did there, unless its unit reads failed. The key is cleared with the marker.

## Tracked inputs

These files are hashed per stack. A changed, added or deleted one redeploys the stack:

- the stack's `docker-compose.yml`, and the files it names with `include:` or `extends: {file: …}`,
- without a [`project_directory`](configuration.md#stack-fields), the override file Docker Compose loads by itself (the first that exists of `compose.override.yml`, `compose.override.yaml`, `docker-compose.override.yml`, `docker-compose.override.yaml`), and the files it names the same way,
- the `env_files`, the global `vars_file` and everything under `watch_dirs`,
- the Dockerfile of each `build:` service, also one inherited through `extends:`, in the repo or in an absolute context, and the one `docker-compose.yml` names when the override names another. A path with a variable is not resolved, so a Dockerfile named only that way is not tracked. A remote context or a `dockerfile_inline:` has no file to hash: its change shows in the compose file,
- with [stack discovery](configuration.md#stack-discovery), the stack's deploy settings from `skipper.yml`.

### After an upgrade

When a skipper upgrade starts to track a file that the state does not list yet, or finds one in the state that the stack stopped using earlier, the stack redeploys once, on the first run and without a push (queued while [autosync](autosync.md) is paused). With the upgrade to state file version 5 these are stacks with an override file Docker Compose loads by itself (only without a `project_directory`), with a Dockerfile in an absolute build context or inherited through `extends:`, or with an input that was deleted or removed from the configuration earlier, if the stack has not deployed since. Such a stack whose compose file has [several YAML documents](configuration.md#one-yaml-document-per-compose-file) is refused instead; [check that before you upgrade](configuration.md#one-yaml-document-per-compose-file).

A [held](configuration.md#held-changes) change stays held across the upgrade, until a new push, a retry or a revert releases it. Only if the first run after the upgrade also brings a push that changes nothing but such a newly tracked file, that push stays held too: use **Retry once…** or push again.

### Downgrade

**Copy `state.yaml` before you upgrade**; the upgrade replaces the file in place. To go back, stop skipper, put the copy in place, install the release that wrote it and start it. Changes the copy lists as held stay held. A change held only since then is not in the copy and is deployed again: revert it in Git first. A stack deployed since then is compared with the old record and may redeploy.

If skipper's own [NixOS rebuild](nixos.md#nixos-rebuild) installs skipper, also set the older release in Git once skipper is stopped, and install it with `nixos-rebuild` by hand; otherwise its first run installs the newer one again.

Do not edit the `version` number instead: the older release does not recognize the holds in the file and deploys the held changes.

Without a copy, what happens to a held change depends on the older release:

- **0.37.0 or later** refuses the state file and deploys nothing, so a held change stays undeployed until you upgrade again. Moving the file aside instead redeploys every stack and forgets the holds: revert the held changes in Git first.
- **Before 0.37.0** skipper does not check the version. It reads the file, recognizes neither the hashes nor the holds, and redeploys every stack, held changes included. Revert the held changes in Git before you downgrade that far.

## Pending changes

`pending.yaml` in the same directory (written atomically, readable by skipper's user only) holds one record per stack whose change is in Git and not applied: why it waits (`paused`, `blocked`, `waiting`, `held` or `retrying`), its newest commit, the deployed commit it compares with, since when, the image changes, the changed files, the commits and the diff, with secrets masked. It is rewritten at the end of a run that changed it. A missing or corrupt file is harmless: skipper logs a warning and the next runs record the waiting changes again.

## Health-watch state

When the [health watch](configuration.md#health-watch) is enabled, it keeps its own file `healthwatch.yaml` in the same directory (also written atomically): per stack, the last successful deploy (`commit`, `at`) and, per service, the last 10 accepted status phases — each with the status, when it began (`since`, second-granular UTC), and the newest commit that had touched the stack at that time. This is what lets a restart resume transition detection without re-alerting known failures. A missing or corrupt `healthwatch.yaml` is a clean slate: the next poll re-baselines silently, no alerts fire.

## Update-check state

When the [update check](configuration.md#update-check) is enabled, it keeps its own file `update-check.yaml` in the same directory (also written atomically): which advertised update each service was already notified about, so a restart does not re-send messages for updates that are still standing. A missing or corrupt file is harmless — at worst, each standing update notifies once more.

## Update-notes state

With the update check on, skipper keeps one record per available update in `update-notes.yaml` in the same directory (`version: 1`, written atomically, readable by skipper's user only, secrets in texts masked): the update, what skipper's own rules say about it, the releases found for it, and the steps ticked as done. Deleting it loses only the ticks and the results of reading the notes; the rest is built again. A file that does not parse, or was written by a newer skipper, is replaced after the warning `update notes state unreadable, starting empty`; it holds nothing a deploy needs.

## Deviation state

The [deviation check](configuration.md#deviation-check) keeps its own file `deviation.yaml` in the same directory (also written atomically): per stack that differs from what was deployed, the differences, since when, and the deploy record they were compared with, so a restart keeps showing them. A missing file is a clean slate; a corrupt one too, with a warning, and the next polls find the differences again.

## Deploy audit log

Skipper always keeps a durable per-stack deploy audit log at `deploy-audit.jsonl` in the same directory — the "what happened to this stack, and when" trail behind the UI's [deploy-history panel](https://github.com/polandy/skipper-cd/blob/main/internal/ui/UI_SPEC.md). It is separate from the bounded, in-memory live event feed: one JSON record per line, appended as outcomes land, so it survives restarts and is not evicted when older events roll off the live window.

Each record holds the metadata of one **terminal** deploy outcome — `stack`, `timestamp`, `status`, `duration_ms`, `commit_sha`, `changed_files` (a count), `error`, `run` (the start of the run that produced it, in Unix milliseconds) and `head` (the commit that run worked on) — with no diffs (the commit SHA identifies the change). Only `success`, `failed`, `rolled_back`, `rolled_back_unhealthy`, `healed`, `heal_exhausted`, and `removed` are recorded; in-progress, skipped and deferred (`queued`/`blocked`) statuses are not. The log keeps the most recent 200 records **per stack** (so a busy stack never evicts a quiet one's history) and is compacted in place — atomically, temp file + rename — to stay bounded; a torn trailing line from a crash mid-append is skipped on load rather than failing the whole file.

A stack that keeps failing the same way — the same status with the same error, on every reconcile — is recorded **once**, not once per attempt. That record then also carries `repeat_count` (how many occurrences it stands for) and `first_seen` (the oldest of them), while `timestamp` is the newest; the UI shows it as `×N` on the row. It keeps the `run` and `head` of the first attempt while `commit_sha` and `changed_files` stay the same. `run` and `head` are absent on a self-heal and on a record written before these fields existed, and `head` also when the commit could not be read. Without this a single standing failure would fill the whole per-stack window in hours and push the stack's real deploys out of it. Only the failure statuses collapse this way — two successes in a row are two deploys and stay two records. Collapsing rewrites the affected record in place, so the file is no longer strictly append-only; a log written before this behaviour existed is folded down the first time it is loaded.

## Orphaned stacks

With the [web UI](configuration.md) enabled, skipper shows compose projects running on the host that its current stack set no longer accounts for — for example a stack whose directory was removed from the deploy repo but that is still running. On the health-poll cadence it lists running compose projects and matches each to a stack by its `com.docker.compose.project.working_dir` label:

- **orphaned** — a project skipper once deployed (its directory is under `stacks_base_dir`, or is recorded in `project_dirs`) that no stack now covers. Safe to remove.
- **unmanaged** — a project skipper never deployed (a manually started stack, another tool's containers). Never touched.

The projects are the last group of the list in the **Stacks** view, **Running, but not in Git**; an orphan under the repo clone shows its path relative to it. Expand a row to see its containers (name, image, state, ports) and any named volumes it holds. Disabled stacks, and stacks excluded by an entry error, are hands-off and are not flagged, whether their containers run from the stack's repo directory, its `project_directory` or the directory recorded in `project_dirs`. A stack moved to another `project_directory` can leave its old project in its repo directory: it is listed as orphaned once another project has containers, running or stopped, in the new directory. Until then, and when the project keeps its name, the containers in the repo directory count as the stack's own. They also do when another stack in the repo uses the new directory. A project started there by hand counts like the stack's new one, so check the listed containers before removing them. Containers left in another directory recorded in `project_dirs` are listed as orphaned. Detection is read-only; removing an orphan is a manual step. An expanded orphaned project with containers shows the command for it, `docker compose -p <project> down`, to run on the host; it keeps the volumes. No command is shown when it could reach more than the orphan (its containers come from different directories, or a directory counted as managed yields the same project name: an active stack's project directory, any directory of a disabled or excluded stack, or the repo directory of a moved stack whose new directory another stack uses) or when the project name is not of compose's own form.

The group is unfolded by default. A folded group unfolds once when a project becomes orphaned while the page is open, and its count is tinted while an orphaned project is present. The removal is also recorded in the **Activity** view, as a `Removed from Git` entry and, under **Single deploys**, a `removed` row against the commit that did it, so *when* a stack stopped being managed stays answerable after the containers are gone.
