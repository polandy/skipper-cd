# skipper-cd with Docker — Reference

skipper-cd can run as a Docker container instead of a [NixOS service](nixos.md). This page covers running it in Docker and how it handles locally-built images.

---

## Running as a Container

```yaml
services:
  skipper:
    image: ghcr.io/polandy/skipper-cd:latest
    restart: unless-stopped
    stop_grace_period: 15m   # let an in-flight deploy finish on shutdown
    ports:
      - "8080:8080"   # webhook
      - "9120:9120"   # metrics
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - ./skipper.yml:/etc/skipper/skipper.yml:ro
      - skipper-data:/var/lib/skipper

volumes:
  skipper-data:
```

The Docker socket mount is required — skipper-cd uses it to manage compose stacks. The `skipper-data` volume persists the cloned repository and deploy state across restarts.

!!! warning "The socket mount is root on the host"
    Anything that can talk to `/var/run/docker.sock` can start a container that mounts the host filesystem, so it is equivalent to root on the host — for skipper-cd and for anything that gets into its container. This is inherent to driving Compose from a container, not specific to skipper-cd; the non-root user and `cap_drop` below reduce the blast radius *inside* the container but do not change it. Treat the container as a privileged one: keep its config and the deploy repo's write access as tightly held as root itself.

Container notes:

- **Mount referenced paths at identical paths.** skipper-cd drives the *host's* Docker daemon through the socket, so every path the config references — [`project_directory`](configuration.md#stack-fields), `vars_file`, `env_files` — must be mounted (read-only) at the same path inside the container as on the host.
- **`nixos_rebuild` cannot run in a container** — leave it out of the config.
- **Open-UI warning:** skipper-cd logs a startup warning while `listen_address` and `allowed_hosts` are both empty. In a container, leave `listen_address` empty (loopback there is the container itself), publish the port on the host's loopback (`127.0.0.1:8080:8080`) and set `allowed_hosts` to silence it.
- **Shutdown:** skipper-cd exits gracefully on SIGTERM and waits up to 10 minutes for an in-flight deploy, then cancels it. Docker sends SIGKILL once `stop_grace_period` (default 10 s) passes, so set it above that wait (e.g. `15m`) or a deploy is killed mid-run.
- **`localhost` URLs** ([notifications](configuration.md#notifications), [health-check](configuration.md#health-check-gated-rollback) probes) resolve inside the container. Use an address reachable from the container, or `network_mode: host` (then drop `ports:`).

### Running as non-root

The image runs as a fixed non-root user (`skipper`, UID/GID 1000). This needs one addition to the compose file above, for Docker socket access:

```yaml
    group_add:
      - "999"   # host's docker group GID — `getent group docker | cut -d: -f3`
```

- **Docker socket access** is granted via `group_add`, not the container's own user — `/var/run/docker.sock` is root:docker-owned on the host, and the container process joins that GID as a supplementary group.
- **`./skipper.yml` must be readable by UID/GID 1000** (or world-readable) — it's bind-mounted read-only, so the *host* file's permissions apply inside the container. `chmod 640` plus `chown root:1000` on the host (matching the container's fixed GID) works without making it world-readable, since it holds `webhook_secret`.
- **Upgrading an existing deployment**: a `skipper-data` volume created by an image version that ran as root will have root-owned files. `docker run --rm -v skipper-data:/data alpine chown -R 1000:1000 /data` before the next start, or the container fails to write `state.yaml` and the deploy history.

Optionally lock the container down further:

```yaml
    read_only: true
    cap_drop: [ALL]
    tmpfs:
      - /tmp    # rollback writes the restored compose files here
```

### Verifying the image

Images published after release 0.32.0 are signed with [cosign](https://docs.sigstore.dev/) keyless signing and carries an SBOM and a build provenance attestation. To check that an image was built by this repository's release workflow from a release tag:

```sh
cosign verify ghcr.io/polandy/skipper-cd:<version> \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/polandy/skipper-cd/\.github/workflows/docker\.yml@refs/tags/v'
```

- Branch images are signed too; their identity ends in `@refs/heads/<branch>` instead, so the command above rejects them.
- The SBOM (SPDX) and provenance (SLSA) are attached to the image index: `docker buildx imagetools inspect ghcr.io/polandy/skipper-cd:<version> --format '{{ json .SBOM }}'` (or `.Provenance`).
- Pin the verified image by digest (`ghcr.io/polandy/skipper-cd@sha256:…`) so the running image cannot change under the same tag.

## Migrating from the NixOS module

The switch itself never redeploys anything: bind-mount the host's `/var/lib/skipper` at the same path so `state.yaml` and the deploy history carry over, and the startup run skips every unchanged stack.

1. Copy the effective `skipper.yml` and remove the `nixos_rebuild` block.
2. `systemctl stop skipper-cd` (plus any timer that would restart it).
3. Start the container with the mounts above; `network_mode: host` keeps ports and `localhost` URLs unchanged.

Going back is the reverse: remove the container, start the service again. Nix changes pushed in between are applied on the module's first sync.

## Locally Built Images

Services with a `build:` section, in the compose file or in the override file Docker Compose loads by itself, are automatically detected, whether the context is in the repo, remote (`https://…git#v1`) or an absolute path, and also with `dockerfile_inline:`. When such a stack deploys, skipper-cd runs `docker compose build --pull` for them. It excludes the ones in the compose file from `docker compose pull`. If a build service also has an `image:` field (tagging the built image), any other service referencing that same image name is also excluded from pull — since the image is produced locally, not available on a registry.

A `build:` a service only inherits through `extends:` counts the same way, from the same file or another one (`extends: {file: …}`), also over several steps. The service is excluded from pull, the image it inherits with it, and the inherited Dockerfile is a tracked input. A relative build context resolves against the directory of the file that declares it. `build: !reset` or `!override` on the service, in either file, drops the inherited section; a tag in the override file does not change what is pulled. When an `extends:` has a variable in its file or service name, skipper-cd does not follow it: it runs `docker compose build` for the stack anyway, but does not track that Dockerfile.

**Example:**

```yaml
services:
  app:
    build: "."
    image: nextcloud:34-ghostscript  # locally built, tagged with this name
  cron:
    image: nextcloud:34-ghostscript  # uses the same locally-built image
  db:
    image: postgres:16-alpine        # remote image, pulled normally
```

In this example, `docker compose pull` runs only for `db`. The `app` service is excluded because it has `build:`, and `cron` is excluded because its image name matches the locally-built `nextcloud:34-ghostscript`.
