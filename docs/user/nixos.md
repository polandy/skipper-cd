# skipper-cd on NixOS — Reference

skipper-cd is built for NixOS: it can trigger `nixos-rebuild switch` as part of a deploy, and it ships a NixOS module so the service itself is declarative. This page covers both. For the Docker-container path instead, see [Docker](docker.md).

- [NixOS Rebuild](#nixos-rebuild) — trigger `nixos-rebuild switch` when the host's configuration changes
- [NixOS Module](#nixos-module) — run skipper-cd itself as a declarative systemd service
- [Recommended Pattern: Self-Registering Stacks](#recommended-pattern-self-registering-stacks)
- [`project_directory` and Docker Compose Project Identity](#project_directory-and-docker-compose-project-identity)

---

## NixOS Rebuild

The optional `nixos_rebuild` section triggers `nixos-rebuild switch` when the host's configuration changes — by default when the host's system derivation changes (see [Change detection](#change-detection)). This closes the GitOps loop for NixOS configurations: a merged PR or Renovate automerge triggers a webhook, skipper-cd pulls the change and runs the rebuild automatically.

```yaml
nixos_rebuild:
  flake: ".#myhost"
```

| Field | Type | Required | Default | Description |
|---|---|---|---|---|
| `enabled` | bool | no | `true` | Set to `false` to temporarily disable without removing the section. When the section is present and `enabled` is omitted, it defaults to `true`. Omitting the entire `nixos_rebuild` section disables the feature. |
| `flake` | string | yes | — | Flake reference passed to `nixos-rebuild switch --flake <flake>` (e.g. `.#myhost`). Without a configuration name (`.` or `.#`) the host name is used, as `nixos-rebuild` does. |
| `change_detection` | string | no | `derivation` | What decides that a rebuild is due: `derivation` (the host's system derivation changed) or `files` (any `*.nix` file or `flake.lock` changed). See [Change detection](#change-detection). |
| `timeout_seconds` | int | no | `3600` | Maximum runtime of the rebuild. systemd stops the rebuild unit once it has run this long, also while skipper-cd itself restarts; the rebuild then counts as failed and is retried on the next sync. `command_timeout_seconds` does not apply to the rebuild. `0` means the default; negative values are rejected. |

**Important:** The skipper-cd systemd service must run as root for `nixos-rebuild` to work. The NixOS rebuild runs **before** any Docker stack deployments. If the rebuild fails, all Docker stack deploys are aborted to prevent deploying against a potentially broken system and the next sync retries it. The exception is a switch that activated the new configuration but left some units failed (exit status 4): skipper reports a `_nixos` failure naming those units, records the rebuild as done (rebuilding again cannot help) and continues with the stack deploys, so a host unit that waits on a stack can recover once the stack is up.

The rebuild runs in a transient systemd unit (`skipper-nixos-rebuild`) outside skipper's own cgroup, so a rebuild that restarts the skipper service itself keeps running. Nix hashes are saved to state *before* the rebuild because the rebuild may restart skipper; if the rebuild fails while skipper is still alive, the pre-saved hashes are reverted so the next sync retries. A rebuild that skipper could not start because it was being stopped is not recorded either: the next start runs it. If skipper cannot write the state file before a rebuild (full disk, unwritable `state_dir`), it does not start it: `_nixos` fails with the reason, the stacks stay undeployed, and the next sync tries again. A config that keeps failing is not rebuilt on every sync: the retry waits 5 minutes, then 10, and the third failed or cut-off rebuild with the same nix files holds the rebuild until a nix file changes or you retry it from the UI (the stacks stay undeployed meanwhile). Deleting a nix file counts as a change and rebuilds.

A rebuild counts as done only when its unit recorded that it ran to its end (`nixos-rebuild.result` in `state_dir`). A rebuild cut off by a host reboot, a shutdown or a stopped unit is reported as failed and run again: at once after skipper-cd restarts, or on the next sync if skipper-cd kept running (queued while autosync is paused). It does not wait, but it counts: the third attempt that did not apply holds the rebuild. The one exception is a rebuild started by an older skipper that wrote no such record, as when the rebuild upgrades skipper itself: it counts as done unless its unit reads failed (see [State File](state.md)).

Version 0.47.0 loses this record on every switch: it reports each finished rebuild as cut off, deploys no stacks and holds `_nixos` after the third attempt. To get out, push a commit that updates skipper-cd: a new commit that changes a nix file lifts the hold. The first start of the new version reports that rebuild as failed once more and runs it again; this attempt does not count towards a hold. Files named `<pid>SKIPPER_REBUILD_RESULT` in the repository clone are leftovers of 0.47.0: they have no effect and can be deleted.

### Change detection

With `change_detection: derivation` (the default), skipper-cd evaluates the derivation of the configured system for every new commit and rebuilds only when it differs from the one recorded at the last rebuild. It builds nothing for that:

```
nix eval --raw <ref>#nixosConfigurations."<name>" --apply \
  'c: (c.extendModules { modules = [ { system.configurationRevision = c.pkgs.lib.mkForce null; } ]; }).config.system.build.toplevel.drvPath'
```

- **What it compares.** Everything that goes into the system: every imported module, `flake.lock`, and the non-nix files the configuration reads. A commit that does not change the system skips the rebuild; the deploy event then reads `skipped`.
- **The revision.** `system.configurationRevision` is forced to `null` for the comparison only, so a new commit alone is not a change. The rebuild itself uses the real configuration, so a rebuilt host still records the commit it was built from. A configuration that puts the revision anywhere else — `self.rev`, `self.lastModified`, the flake source copied into the store — changes with every commit, and this mode then rebuilds on every commit. It never misses a rebuild because of it.
- **Cost.** One evaluation per new commit (the result is cached per commit, so reconcile ticks without a new commit do not evaluate again): about 10 s on x86, 24 s and 0.8 GB peak memory on a Raspberry Pi 4 class host. A host with less than about 1 GB of free memory is not a good fit for this mode. The duration of the last successful evaluation is exported as [`skipper_nixos_evaluation_seconds`](metrics.md). The evaluation runs under `command_timeout_seconds` like any other command.
- **Failure.** An evaluation that fails, or prints anything but a store derivation path, fails the NixOS phase like a failed rebuild: all stack deploys abort and nothing is recorded, so the next sync evaluates again.
- **Configuration name.** A `flake` without `#<name>` (`.` or `.#`) evaluates the configuration named after the host, the same one `nixos-rebuild` switches to.
- **Upgrading or switching modes.** The first run in `derivation` mode — including the first run after upgrading from a version without it — has no recorded derivation and rebuilds once.
- **Changed files.** The deploy event still lists the changed nix files. A rebuild caused only by a non-nix input lists none; the log line says so.

With `change_detection: files`, no evaluation runs: any change to a `*.nix` file or `flake.lock` anywhere in the repository rebuilds the host. In a repository that configures several hosts, a change to another host's module rebuilds this one too, and a change that reaches the system only through a non-nix file (a secret, an embedded config file) does not rebuild it at all. Use it on a host that cannot afford the evaluation.

NixOS rebuild state is tracked under the reserved key `_nixos` in the [state file](state.md) and appears in [Prometheus metrics](metrics.md) with the label `stack="_nixos"`. It also participates in [autosync](autosync.md) like a stack (independently pausable, queued rather than rebuilt while paused).

## NixOS Module

skipper-cd ships with a NixOS module at `nixosModules.default`.

### Flake Input

```nix
# flake.nix
inputs = {
  skipper-cd.url = "path:/path/to/skipper-cd";   # or a git+https URL
  skipper-cd.inputs.nixpkgs.follows = "nixpkgs";
};
```

Pass it through `specialArgs` so the module can access the flake:

```nix
nixosConfigurations.myhost = lib.nixosSystem {
  specialArgs = { inherit skipper-cd; };
  modules = [ ./configuration.nix ];
};
```

### Importing the Module

```nix
# configuration.nix (or any imported module)
{ skipper-cd, ... }:
{
  imports = [ skipper-cd.nixosModules.default ];

  services.skipper-cd = {
    enable    = true;
    package   = skipper-cd.packages.x86_64-linux.default;
    configFile = "/run/secrets/skipper.yml";  # path to the rendered skipper.yml
  };
}
```

The module creates the state directory at `/var/lib/skipper`, adds `git`, `docker`, and `docker-compose` to the service `PATH`, and runs skipper-cd as a hardened systemd service under the `root` user (Docker socket access via `SupplementaryGroups = [ "docker" ]`). The Docker parts are dropped with `docker.enable = false`.

The sandbox depends on `nixosRebuild`:

- Off (the default): read-only system (`ProtectSystem=strict`, only `stateDir` writable), no home directories, no device nodes, no kernel tunables, modules, logs or cgroup writes, no new namespaces, a `@system-service` system call filter and only Unix, IP and netlink sockets.
- On: relaxed, since nix evaluates the system as `root` against the local store, which needs a writable `/nix` and its own build namespaces. The rebuild itself runs in a transient unit outside this sandbox.

### Service Options

| Option | Type | Default | Description |
|---|---|---|---|
| `enable` | bool | `false` | Enable the skipper-cd systemd service. |
| `package` | package | — | The skipper-cd derivation to use. |
| `configFile` | path | — | Absolute path to `skipper.yml`. |
| `stateDir` | string | `/var/lib/skipper` | The directory the service may write: deploy state and the repository clone. skipper keeps its state in `state_dir` (default: the parent of `repo_dir`), so when you change it also set `state_dir: <stateDir>` (or `repo_dir: <stateDir>/repo`) in `skipper.yml`. A path under `/var/lib` becomes the unit's `StateDirectory`; any other path is created by `systemd-tmpfiles` (`0700`, `root`). |
| `docker.enable` | bool | `true` | Whether the host runs Docker Compose stacks. Set `false` on a host that only uses skipper-cd for `nixos_rebuild`: the service then neither requires `docker.service` nor joins the `docker` group, and the Docker CLI is left off its `PATH`. See [Host Without Docker](#host-without-docker). |
| `nixosRebuild` | bool | `false` | Set when `nixos_rebuild` is configured in `skipper.yml`. Relaxes the systemd sandboxing so `nixos-rebuild` can run (see above). |
| `stopTimeout` | string | `15min` | systemd `TimeoutStopSec`. On shutdown skipper-cd waits for an in-flight deploy to finish; keep this longer than a typical deploy run or systemd will kill the service mid-deploy. |
| `autoRecover` | bool | `true` | Install a timer that restarts the service whenever it is in a `failed` state, self-healing a self-update whose stop was force-killed. An intentional `systemctl stop` (unit goes `inactive`, not `failed`) is left alone. |
| `recoverInterval` | string | `2min` | How often the `autoRecover` timer checks for a failed service. Ignored when `autoRecover` is `false`. |

### MCP Over SSH

`services.skipper-cd.mcp` sets up [skipper-mcp](mcp.md) for an AI agent on your workstation: a system user `skipper-mcp` with no extra groups, each key forced to run `skipper-mcp` (`restrict,command=…`), and a `Match User skipper-mcp` block in `sshd_config` with the same `ForceCommand`, `ExposeAuthInfo yes` for the audit log, public-key authentication only, no TTY and no forwarding. It needs `services.openssh.enable = true`.

```nix
services.skipper-cd.mcp = {
  enable = true;
  authorizedKeys = [ "ssh-ed25519 AAAA… you@laptop" ];
  # hostHeader = "skipper.example.org";  # when skipper.yml sets allowed_hosts
};
```

The agent then starts it with `ssh -T skipper-mcp@<host>`.

| Option | Type | Default | Description |
|---|---|---|---|
| `mcp.enable` | bool | `false` | Create the `skipper-mcp` user and the sshd rules. |
| `mcp.authorizedKeys` | list of strings | `[ ]` | ssh public keys allowed to start skipper-mcp; at least one is required. |
| `mcp.api` | string | `http://127.0.0.1:8080` | skipper's base URL on its `port`. |
| `mcp.metrics` | string or null | `http://127.0.0.1:9120` | skipper's metrics base URL on its `metrics_port` (bound to `listen_address`, so use that address when it is set); `null` leaves out `skipper_metrics`. |
| `mcp.hostHeader` | string or null | `null` | `Host` header to send; set it to a name in `allowed_hosts` when `skipper.yml` sets that list. |
| `mcp.allowMutations` | bool | `false` | Add `skipper_retry` and `skipper_autosync` (`--allow-mutations`); you confirm every call in the agent's client. |
| `mcp.extraArgs` | list of strings | `[ ]` | Further flags, e.g. `[ "--no-container-logs" ]`. |

Keep `mcp.api` and `mcp.metrics` in step with `port` and `metrics_port` in `skipper.yml`; the module does not read that file. A host whose `sshd_config` sets `AllowUsers` or `AllowGroups` must list `skipper-mcp` there too.

The service's systemd sandboxing does not apply here: sshd starts skipper-mcp as the `skipper-mcp` user, which can reach skipper's ports and nothing it needs a group for.

### Host Without Docker

A host that has no Docker Compose stacks and only rebuilds itself through `nixos_rebuild` sets:

```nix
services.skipper-cd = {
  enable       = true;
  nixosRebuild = true;
  docker.enable = false;
  # package, configFile …
};
```

With the default `docker.enable = true`, such a host never starts the service: the unit requires `docker.service`, which does not exist, and systemd skips the start without a journal entry. The `skipper.yml` of such a host lists no stacks and sets `stack_discovery: false`. With the web UI open, the orphan and app-link detection still try `docker` and log a warning per poll; nothing else calls it.

### Recommended Pattern: Self-Registering Stacks

To avoid maintaining a manual stack list that can diverge from the services actually enabled, define a `services.skipper-cd.stacks` option in the skipper-cd wrapper module and have each service module register itself:

**`modules/skipper-cd/default.nix`** — defines the option and generates the config:

```nix
{ config, lib, skipper-cd, ... }:
let
  stackType = lib.types.submodule {
    options = {
      name                 = lib.mkOption { type = lib.types.str; };
      project_directory    = lib.mkOption { type = lib.types.str; default = ""; };
      watch_dirs           = lib.mkOption { type = lib.types.listOf lib.types.str; default = []; };
      on_demand_containers = lib.mkOption { type = lib.types.listOf lib.types.str; default = []; };
    };
  };
in {
  imports = [ skipper-cd.nixosModules.default ];

  options.services.skipper-cd.stacks = lib.mkOption {
    type        = lib.types.listOf stackType;
    default     = [];
    description = "Stacks managed by skipper-cd. Each service module appends itself here when enabled.";
  };

  config = lib.mkIf config.services.skipper-cd.enable {
    services.skipper-cd = {
      package    = skipper-cd.packages.x86_64-linux.default;
      configFile = config.sops.templates."skipper/skipper.yml".path;
    };
  };
}
```

**`modules/gitea/default.nix`** — self-registration inside the existing `mkIf` block:

```nix
config = lib.mkIf config.services.gitea-docker.enable {
  # ... existing gitea config ...

  services.skipper-cd.stacks = [{ name = "gitea"; }];
};
```

**`modules/monitoring/default.nix`** — with `watch_dirs`:

```nix
services.skipper-cd.stacks = [{
  name       = "monitoring";
  watch_dirs = [ "/var/lib/skipper/repo/modules/monitoring/grafana-data/provisioning" ];
}];
```

**`modules/monica/default.nix`** — with `on_demand_containers`:

```nix
services.skipper-cd.stacks = [{
  name                 = "monica";
  on_demand_containers = [ "monica-app" "monica-db" ];
}];
```

Note there is no `project_directory` here even though monica is also managed by a NixOS systemd service at `/etc/nixos/modules/monica` — with the top-level `project_directory_base = "/etc/nixos/modules";` set once (see below), every stack module gets the matching `project_directory` for free and only needs to declare one when its directory breaks the `<project_directory_base>/<name>` pattern.

Because the list is only populated when a service's `enable = true`, disabled services are automatically absent from `skipper.yml`. There is no risk of skipper-cd deploying a stack for a service that has been turned off.

### `project_directory` and Docker Compose Project Identity

When a NixOS systemd service manages a Docker Compose stack (via `WorkingDirectory = /etc/nixos/modules/<name>`), Docker labels containers with `com.docker.compose.project.working_dir=/etc/nixos/modules/<name>` — Docker's own compose-project-identity label, unrelated to skipper's config field name. skipper-cd always reads the compose file from its repo clone at `<stacks_base_dir>/<name>/docker-compose.yml` for change detection and deployment. When `project_directory` is set, skipper-cd passes it as `--project-directory` so Docker Compose uses the same project identity as systemd.

Setting the top-level [`project_directory_base`](configuration.md#top-level-fields) to the NixOS modules directory (e.g. `/etc/nixos/modules`) derives every stack's `project_directory` as `<project_directory_base>/<name>` automatically — the common case with the self-registering pattern above, where every stack module lives at that same predictable path. A stack module only sets its own `project_directory` when its directory doesn't follow that pattern; the explicit value always wins over the derived one.

```
docker compose \
  -f /var/lib/skipper/repo/modules/<name>/docker-compose.yml \
  --project-directory /etc/nixos/modules/<name> \
  up -d
```

When that modules directory is a checkout of its own — a second clone, or the host's live `/etc/nixos` — nothing keeps the files a stack bind-mounts from it current. Set [`project_directory_sync: true`](configuration.md#keeping-the-project-directory-current) to have skipper-cd fast-forward it once per run, before the stack deploys read it.

This ensures:
- **Change detection** uses the repo clone (merged PRs are detected immediately)
- **Compose file** is always read from the repo clone (latest version)
- **Project identity** matches the NixOS systemd path (no container name conflicts)
- **`.env` files** at `project_directory` are loaded automatically via `--project-directory`
- **Manual `docker compose` commands work.** Running `docker compose up -d` (or `logs`, `ps`, …) by hand from `/etc/nixos/modules/<name>` — for local testing or troubleshooting — resolves to the *same* project as skipper's own deploys, so it reuses the existing containers/network/volumes instead of standing up a second, conflicting project. Without `project_directory` set to that path, skipper's own deploys use the repo clone's directory as project identity instead, and a manual command run from `/etc/nixos/modules/<name>` would create a separate project.

#### Stacks that build their own image

Docker Compose resolves relative paths in the compose file against the project directory, and a `build:` context is one of them. With `project_directory` set, a `context: .` would otherwise point at the NixOS modules directory rather than at the repo clone — so the build would read a Dockerfile that skipper never checked for changes, and a base-image bump merged into the repo would produce no new image.

skipper-cd pins it: for the `docker compose build` call only, every relative build context is rewritten to its absolute path in the repo clone. A `dockerfile:` stays relative to that context and follows it. Everything else on the same call — project identity, `.env` loading, relative bind mounts — keeps resolving against `project_directory` unchanged.

There is nothing to configure. Two cases are left alone: a stack without `project_directory` (compose already resolves against the clone), and an absolute `context:`, which names its own tree. If a stack's build inputs genuinely live outside the repo — generated artifacts, for example — give it an absolute `context:`; note that skipper tracks only the Dockerfile in such a directory; list the directory in `watch_dirs` to redeploy on its other files.
