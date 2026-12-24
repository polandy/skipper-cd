# ADR-0038: Pre-/post-deploy hooks

Status: accepted
Date: 2026-07-19

## Context

The motivating need is **backup-before-update**: dump a database (or snapshot a
volume) *before* a stack's images change, while the old containers are still
running, so a bad update can be recovered from by hand. Today skipper-cd has no
place to run such a command — the only escape hatch is baking it into a compose
service, which does not fit "run exactly once, right before this stack rolls."

A secondary need is a post-`up` smoke test or one-shot migration.

This is the homelab cut of ArgoCD's sync hooks (PreSync/PostSync). Alternatives
considered and rejected: global (cross-stack) hooks (`depends_on` already orders
stacks; a per-stack backup is what people actually want); a dedicated backup
feature (skipper-cd stays a thin CD tool — a shell command the user already
knows how to write is more flexible than any backup DSL we would invent);
argv-array hook commands (kills the pipes/redirects/`$(…)` a real backup line
needs).

## Decision

An optional per-stack `hooks` section runs shell commands at two points in the
per-stack deploy sequence:

```
pre_deploy hooks
  → pull → build → up -d → readiness wait → HTTP probe
  → post_deploy hooks
  → stop on-demand containers → save state
```

```yaml
stacks:
  - name: paperless
    hooks:
      pre_deploy:
        - "sh /etc/skipper/pre-deploy-backup.sh postgres paperless-db paperless paperless /backup"
      post_deploy:
        - "curl -fsS http://localhost:8000/api/health/"
      timeout_seconds: 270   # optional; per-hook, capped by command_timeout_seconds
```

- **`pre_deploy` runs before any container is touched.** For an image bump the
  old container is still up, so `docker exec … pg_dump` captures the running
  old version — this is what makes it a valid backup point. If a `pre_deploy`
  hook fails, the deploy aborts before `up`: `failed` event, hashes not saved,
  **no rollback** (nothing changed). The change is retried after 5, then 10
  minutes and held after its third failure ([ADR-0064](0064-failures-before-start-back-off-then-hold.md)).
  *A failed backup means the update never starts.*
- **`post_deploy` runs after both health gates pass.** A failing `post_deploy`
  hook enters the **existing rollback path** (ADR-0022) — identical to an HTTP
  probe failure — **even when the stack has no `deploy_health_check`.** A post_deploy
  hook the user wrote *is* a health gate; making rollback conditional on an
  unrelated `deploy_health_check` block would give the hook two meanings and surprise
  whoever wrote a validation expecting it to matter. One mental model:
  *anything after `up` that fails, rolls back* (as far as the stack's `rollback`
  policy allows, ADR-0050). The one exception is a readiness wait that runs out
  while containers are still starting: the deploy is `failed` and held, without
  a rollback (ADR-0072). Without a health gate the restore `up` runs without a
  readiness wait.
  Post hooks are not re-run against the restored version.

Each entry is one `sh -c` command line run **through `command.Runner`**, so
hooks get the log pipeline (ADR-0013), the per-command timeout budget, and the
recording fakes in tests. This is the one deliberate `sh -c` in the codebase.
The hook environment is the stack's deploy env (Invariant 6 precedence:
`env_files` > `vars_file` > `os.Environ()`), plus `SKIPPER_STACK`,
`SKIPPER_HOOK` (`pre_deploy`/`post_deploy`), `SKIPPER_COMMIT`,
`SKIPPER_CHANGE_KINDS`, `SKIPPER_IMAGE_CHANGES` and `SKIPPER_UPDATE_LEVEL` so a
shared backup script can branch on context. An image that can move unseen reads
as `unclassifiable`, never as empty, so a script may skip on an empty level; the
[spec](../deploy-hooks-spec.md#user-model) names the rules and the accepted
limits. The working directory is the stack's effective project directory.

**Hooks are excluded from change detection.** They are not hashed inputs
(Invariant 2 is untouched) and, in stack-discovery mode, `hooks` is excluded
from `Stack.ConfigHash` — joining `icon`/`self_heal`/`depends_on` on that list.
Editing a backup command therefore does not itself redeploy the stack; the new
command takes effect on the stack's next real deploy. A hook that invokes a
script committed under a `watch_dirs` entry is the exception — the script's
content is already hashed, so changing it redeploys.

Hooks run **only when the stack actually deploys** (changed hashes → rollout).
A skipped/unchanged stack, a self-heal `up` (ADR-0029), and the restore leg of a
rollback all run zero hooks.

## Consequences

- Backup-before-update works with one hook line and no new backup machinery; the
  user docs ship a checked example script, since a pipeline's status hides a
  failed dump; the user owns rotation/retention/destination in the command itself.
- **No automatic restore-on-rollback.** An `on_rollback` hook that e.g.
  `psql < backup.sql` was considered and deliberately dropped, not just
  deferred: auto-restoring a database right after a failed deploy clobbers live
  data before anyone has looked at what broke. A rolled-back deploy already
  emits `rolled_back`/`rolled_back_unhealthy` and fires the existing alert
  (ADR-0020/ADR-0031); the operator restores by hand from the `pre_deploy`
  dump after inspecting. That alert is the whole "you need to act" signal — no
  extra hook is needed for it.
- Hooks run under the deploy mutex (Invariant 7), so a slow backup delays that
  sync like a slow `pull` does. `hooks.timeout_seconds` bounds each hook
  *downward*: hooks run through the same runner as every docker/git command, so
  the global `command_timeout_seconds` is the hard per-command ceiling and a
  `timeout_seconds` larger than it has no extra effect (0 means "bounded only by
  the global"). A backup slower than `command_timeout_seconds` needs that global
  raised — the simplest, most consistent knob, since it already bounds `pull`
  and `up`. A no-second-runner design was chosen deliberately over letting a
  hook exceed the global ceiling. A timed-out hook counts as a failure.
  The timeout kills the hook's process group, not a process inside a container it
  reached through `docker exec`; such a command needs its own `timeout` in there.
- The `sh -c` execution means hook strings are shell-interpreted on the
  skipper-cd host — same trust boundary as the compose files and `vars_file`
  the repo already controls, so no new privilege is granted, but it is
  documented as running with skipper-cd's privileges.
- Because hooks are excluded from hashing, a config with only a hook change and
  no other tracked change will not deploy until something else in the stack
  changes — matching how `icon`/`depends_on` edits behave.

## UI surface

The initial feature (above, #139) is backend-only. A follow-up increment surfaces
hooks in the web UI, read-only, **reusing existing components rather than adding
new ones** (per `docs/dev/ui-design-concept.md`). Decided on a clickable
mockup and the live `make ui-preview` (2026-07-19):

1. A **hooks badge** on the stack cell (newest deploy row + roster row) — a
   fishing-hook glyph (distinct from the container-logs console icon) showing the
   split `pre+post` count, with a two-line tooltip and the header's touch tap-tip
   bubble. Its bound panel lists the configured commands; commands ride **inline**
   on the `stacks` roster snapshot, so it opens with no fetch and no new endpoint.
2. A **running-hook phase** sub-label shown identically on the deploying row in
   **both** the Deploys table and the Stacks roster, driven by a new lightweight
   `hookrun` SSE snapshot published by `runHooks` (UI-sink-gated, like `upcoming`).
3. **Hook log inline** — `runHooks` threads the `stack` through the command
   context so its child-process lines are attributed (`[stack]`), and the running
   phase carries the **container-logs console icon** (`clog-btn`, ADR-0037) that
   opens **the container-logs panel component in a second "skipper" mode**: inline
   on the same page, streaming `/api/logs` filtered to the stack instead of
   `docker compose logs`, reusing that panel's controls and single-log rule. (A
   first "Option A" — link/jump to the log view with a seeded filter — was built
   and rejected on the preview; jumping pages felt wrong when a per-stack log
   panel already exists.)

Full surface in `internal/ui/UI_SPEC.md` (§ Deploy hooks) and
`docs/dev/deploy-hooks-spec.md` (§ UI surface). No change to the deploy semantics
above.

## References

- Spec: `docs/dev/deploy-hooks-spec.md`
- Builds on: ADR-0004 (rollback), ADR-0013 (log pipeline), ADR-0022
  (health-check-gated rollback), ADR-0034 (stack discovery / `ConfigHash`).
