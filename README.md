<p align="center">
  <img src="skipper-cd-logo.png" alt="skipper-cd logo" width="200">
</p>

<h1 align="center">skipper-cd</h1>

<p align="center"><i>Simple, fast GitOps CD for Docker Compose — push to Git, redeploy only what changed</i></p>

<p align="center">📖 <b><a href="https://polandy.github.io/skipper-cd/">Documentation</a></b></p>
<br>

A lightweight CD tool that maintains a local clone of a Git repository and reconciles your Docker Compose stacks to it on a timer, redeploying only the stacks whose files actually changed — with an optional push webhook to make a change land in seconds instead of at the next tick. On NixOS it can also run `nixos-rebuild switch` when the host's system configuration changes — closing the GitOps loop for the whole host. Pair it with automated dependency updates (e.g. [Renovate](https://docs.renovatebot.com/)) — which can even automerge routine minor and patch bumps — and the loop runs itself: each merge rebuilds the NixOS host and redeploys only the stacks it changed, with no manual steps. Unchanged stacks are skipped automatically.

**Scope:** skipper-cd deploys what is in Git, corrects drift from the recorded version, never changes configuration and never deploys anything that is not in Git.

Supported webhook signatures: **Gitea** (`X-Gitea-Signature`) and **GitHub/Forgejo** (`X-Hub-Signature-256`).

> **Note:** Only Gitea webhooks have been tested so far. GitHub and Forgejo support should work but is untested — feedback welcome via [GitHub Issues](https://github.com/polandy/skipper-cd/issues).

## Quickstart

Point skipper-cd at your deploy repo — that's the whole config:

```yaml
# skipper.yml
repo_url: ssh://git@gitea.example.com/user/deploy.git
stacks_base_dir: modules                 # relative to the repo clone; omit for the repo root
# webhook_secret: "your-secret-here"     # optional — enables the push webhook; reconcile runs without it
```

Every `<stacks_base_dir>/<name>/docker-compose.yml` in the repo is a stack — skipper-cd discovers them automatically. A reconcile loop pulls, diffs, and redeploys only what changed on a timer, keeping every host converged to the repo. Wire up the (HMAC-signed) push webhook and a merge lands in seconds instead of at the next tick.

New here? The **[Getting Started walkthrough](https://polandy.github.io/skipper-cd/getting-started/)** covers the whole loop end to end — repo layout, running the service, and wiring up the webhook. Run it **[on NixOS](docs/user/nixos.md)** as a declarative systemd service, or **[with Docker](docs/user/docker.md)** as a container; the full configuration reference is in **[docs/user/configuration.md](docs/user/configuration.md)**.

## Features

- **Deploys only what changed** — SHA-256 hashes of each stack's compose file, env files, watched dirs, `build:` Dockerfiles, `include:`/`extends:` files and the auto-loaded override file are persisted; unchanged stacks are skipped.
- **Automatic rollback** — if `docker compose up` fails, or the containers turn unhealthy after the deploy (compose healthcheck and/or an HTTP probe), skipper-cd restores the compose file, and the env files kept in the repo, from the Git commit the stack last ran ([docs](docs/user/configuration.md#health-check-gated-rollback)).
- **NixOS rebuilds** — optionally run `nixos-rebuild switch` before stack deploys when the host's system derivation changes, so one webhook updates both the host and its containers.
- **Autosync & queue** — pause deploys globally or per stack; changes that arrive while paused are queued and applied when you resume ([docs](docs/user/autosync.md)).
- **Web UI** — a single embedded page with live deploy status, live container logs, service icons, an event log, and installable as a PWA.
- **Orphan detection** — surfaces compose projects still running on the host that your current stack set no longer covers, e.g. a stack directory removed from the repo ([docs](docs/user/state.md#orphaned-stacks)).
- **Deploy notifications** — POST a message to Signal (via `signal-cli-rest-api`) or any HTTP endpoint (ntfy, Gotify, custom) on terminal deploy outcomes ([docs](docs/user/configuration.md#notifications)).
- **Observability** — Prometheus metrics and a `/healthz` endpoint out of the box.
- **Secure webhooks** — HMAC-SHA256 signature verification for Gitea and GitHub/Forgejo.

## Why skipper-cd?

**One static binary, one YAML file — no cluster, no database, no control plane.** Push to Git and only the stacks whose files changed redeploy, with automatic rollback and drift self-heal. On NixOS it rebuilds the host, too. That minimal footprint and narrow scope are the point:

- **Docker Compose, not Kubernetes** — built for individual hosts and homelabs, not a cluster. A change to the host's NixOS configuration triggers `nixos-rebuild switch`, so one push updates the host and its containers together.
- **One host or many** — run an instance per host, each fully autonomous (its own repo clone, state, deploys, and webhook); a primary can fan the others in for a single merged, read-only view.
- **Near-zero config** — one YAML file, and stack discovery means most stacks need no per-stack entry at all.
- **Git-only, no drift** — no in-UI editing and no deploying anything the repo does not say; the repo is the only way to change what runs. SHA-256 hashing redeploys just the stacks that changed, a failed deploy rolls back and waits for the next push (or one retry of the same commit), and drift is self-healed on a reconcile loop.

skipper-cd reconciles each host to Git on a timer, with a webhook to make a push land in seconds rather than minutes.

**Scope is deliberate.** Aimed at self-hosted homelab hosts, skipper-cd leaves several concerns to purpose-built tools: **secrets** (e.g. `sops` or `agenix`) and **multi-user access, RBAC, or SSO** (put skipper behind a reverse proxy or auth gateway). It's no central control plane either — several hosts link into a read-only merged view, each still deploying itself from Git. It does one thing: keep each host's Compose stacks — and, on NixOS, the host itself — in sync with Git.

## The Bigger Picture

skipper-cd is the last automation link in a **self-driving, declarative NixOS homelab**. Keep your host configuration and your Docker Compose stacks in one Git repo, and let the machine maintain itself:

1. **[Renovate](https://docs.renovatebot.com/)** (or Dependabot) opens PRs for image tags, flake inputs, and other dependency bumps — and **automerges** the routine minor and patch ones.
2. skipper-cd picks the merge up on its next **reconcile** tick — or instantly, if a **push webhook** is wired up.
3. It pulls, runs `nixos-rebuild switch` if the host's system derivation changed, then redeploys **only** the stacks whose files changed.
4. Everything unchanged keeps running, untouched.

The payoff: your homelab stays current and fully declarative with **Git as the single source of truth** — and you only step in for the changes that genuinely need a human (major bumps, breaking notes).

> **Automerge minor and patch, not major.** skipper-cd deploys whatever lands on the branch, unattended — so scope Renovate's (or Dependabot's) automerge to **minor and patch** bumps, which respect semver's backward-compatibility promise. Leave **major** bumps for a human to merge: they can carry breaking config changes or one-way data migrations that an automatic rollback cannot undo.

## How It Works

On each reconcile tick — or on an incoming webhook or at startup — skipper-cd:

1. Checks the push payload's `ref`: only pushes to the configured `branch` trigger a deploy (payloads without a `ref`, e.g. a manual `curl`, always trigger one).
2. Pulls the latest commits from the configured repository.
3. **NixOS rebuild** (optional): evaluates the host's system derivation for each new commit; if it changed since the last rebuild, runs `nixos-rebuild switch` in a transient systemd unit (with `change_detection: files`, any changed `*.nix` file or `flake.lock` triggers it instead). If the rebuild fails, all stack deploys are aborted. See [NixOS](docs/user/nixos.md#nixos-rebuild).
4. Computes SHA-256 hashes for each stack's `docker-compose.yml`, any declared `env_files`, the global `vars_file`, watched directories, any `Dockerfile`s of `build:` services, files the compose file pulls in with `include:` or `extends: {file: …}`, and the override file Docker Compose loads by itself — then compares them against the previous deployment and **skips unchanged stacks**.
5. For changed stacks, runs `docker compose pull` for remote images only, `docker compose build --pull` when `build:` services are present, then `docker compose up -d --remove-orphans` (with `--force-recreate` when [one of the stack's own networks changed](docs/user/configuration.md#changed-networks)).
6. **Automatic rollback:** if `docker compose up` fails — or a configured [health check](docs/user/configuration.md#health-check-gated-rollback) does not pass afterwards — retrieves the previous `docker-compose.yml` and the in-repo env files from the commit the stack last ran and brings containers back up with them (marked `rolled_back`; `rolled_back_unhealthy` when even the restored version fails the health gate), otherwise `failed`.
7. Stops any `on_demand_containers` so an on-demand scheduler can take over their lifecycle, and logs the git diff of each changed file.

Concurrent webhook requests and the startup deploy are serialized by a deployment lock; if a deploy is already running, later requests wait for it to finish.

**Autosync** (steps 3 and 5) can be paused globally or per stack. While a stack is paused, a detected change is not deployed: it is marked `queued`, logged, and left pending, then deployed automatically when sync is re-enabled. Autosync is on everywhere by default. See [Autosync](docs/user/autosync.md).

## Documentation

| Topic | Description |
|---|---|
| **[Getting Started](https://polandy.github.io/skipper-cd/getting-started/)** | End-to-end walkthrough — deploy-repo layout, running the service, and wiring up the webhook. |
| **[Configuration](docs/user/configuration.md)** | Full config reference — top-level & stack fields, `vars_file`, service icons, notifications. |
| **[NixOS](docs/user/nixos.md)** | Running skipper-cd on NixOS: the `nixos_rebuild` feature, the NixOS module, and the self-registering-stacks pattern. |
| **[Docker](docs/user/docker.md)** | Running skipper-cd as a container, and how locally-built images are handled. |
| **[Autosync](docs/user/autosync.md)** | Pausing and queueing deploys, globally and per stack. |
| **[Metrics](docs/user/metrics.md)** | Prometheus metrics exposed on `/metrics`. |
| **[State File](docs/user/state.md)** | Format and semantics of `state.yaml`. |
| **[Install as App (PWA)](docs/user/pwa.md)** | Installing the web UI as a Progressive Web App. |
| **[Contributor docs](docs/dev/)** | ADRs, the E2E test spec, and feature specs — internal design records, not part of the user manual. |

## Releases

Releases are automated with [release-please](https://github.com/googleapis/release-please) based on the [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) history (see [ADR-0011](docs/dev/adr/0011-release-automation-via-conventional-commits.md)). Every push to `main` updates a release PR that collects the pending changes; merging it creates the GitHub release, the `v*` tag, the CHANGELOG entry, and triggers the Docker image build.

## AI-Assisted Development

This codebase is written **and reviewed** with AI assistance ([Claude Code](https://claude.com/claude-code)) — there is no line-by-line human review, so CI is the gate: `go vet`, `gofmt`, `go test -race`, `golangci-lint`, `govulncheck`, an end-to-end suite, and a browser-driven UI suite with pixel-compared baselines. Tests come first, and nothing merges red. The author sets the scope, checks how UI changes render, and approves every merge — bar Dependabot's patch and minor bumps, which automerge on green.
