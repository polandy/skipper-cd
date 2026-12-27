# Autosync & Queue

Autosync governs whether a detected change is deployed automatically. Deploys can be paused **globally** or **per stack**; changes that arrive while paused are **queued** and deploy as soon as sync resumes. Autosync is **on everywhere by default** — with no configuration, every stack deploys automatically.

## Configuration

```yaml
autosync: true            # optional, global default, default: true

stacks:
  - name: traefik         # inherits global (syncs)
  - name: gitea
    autosync: false       # this stack is paused until re-enabled
  - name: monitoring
    autosync: true        # explicit; syncs even if global is turned off
```

| Scope | Key | Default | Meaning |
|---|---|---|---|
| global | `autosync` | `true` | Default sync state for every stack that does not set its own. |
| per-stack | `stacks[].autosync` | *inherit* | Overrides the global state for this stack (in both directions). |

## Pausing from the UI

The web UI has toggles for the global switch and each stack, under **More** → **Autosync** in the header. These are **runtime overrides, in memory only** — a restart drops them and the `skipper.yml` values apply again. Toggling a stack back to the value it would inherit anyway returns it to "follow global" (there is no hidden pin). For a durable pause, set `autosync: false` in `skipper.yml`.

- **Pausing one stack** takes effect at once; a message with **Undo** shows for a few seconds. **Undo** switches the stack on again without asking, so a change that arrived meanwhile deploys.
- **Resuming one stack** asks first when a change waits for it, because **Resume and deploy** deploys it at once. Otherwise it takes effect at once.
- **A press on a stack's switch** always acts on the stack it began on: while it is held, the list stands still, and updates that arrive meanwhile show once it ends. A press that ends outside the switch does nothing; a finger may slip a little. A tap that only stops the list from scrolling does nothing either.
- **Pausing all** asks first: the dialog says what still happens, and nothing changes until **Pause all**. Stacks switched on by themselves keep deploying, and [self-heal](configuration.md#self-heal) still restores the recorded version of an opted-in stack.
- **Banner** — while global autosync is off, from the UI or from the config, every view shows a banner with **Resume…**.
- **Resuming all** (switch or banner) asks first when waiting changes would deploy: the dialog names the stacks, and **Resume and deploy** starts them. Otherwise it takes effect at once.

## The queue

- A change to a paused stack is **not deployed and not marked done** — it shows up as `queued` (in the UI, the event history, and the logs) and stays pending.
- Re-enabling sync (UI toggle, or config + restart) deploys everything pending, in the normal deploy order.
- A pause does not stop a revert from cleaning up: when a failed or interrupted deploy is reverted in Git, skipper [brings the containers back](configuration.md#held-changes) to the last deployed version even while the stack is paused.
- Multiple pushes to a paused stack collapse into **one** pending deploy of the latest state.
- The NixOS rebuild (`_nixos`) participates like a stack: independently pausable; while paused, nix changes queue and the Docker stacks still deploy.
- A **global** pause also stops the [`project_directory` fast-forward](configuration.md#keeping-the-project-directory-current) when it is enabled: running containers mount that tree, so a pause means it stops changing too. A per-stack pause does not — the checkout is shared, not per stack. Nothing queues; the next unpaused run fast-forwards it.

## API

Available when `ui_enabled: true`, behind the same edge auth as the UI:

| Endpoint | Purpose |
|---|---|
| `GET /api/autosync` | Current global/per-stack autosync state, with a `version` that advances on every change. |
| `POST /api/autosync` | Set an override: `{"scope": "global", "enabled": false}` or `{"scope": "stack", "stack": "gitea", "enabled": true}`. Enabling triggers a run that drains the queue. A `stack` that is not in the current stack set answers `404`. |
| `GET /api/queue` | The ordered pending list with changed files and queue time. |

The `/api/events` SSE stream carries `autosync` and `queue` events so open UIs update in real time. A client that reads autosync state from both the stream and its own `POST` response should ignore any snapshot whose `version` is below the last one it applied — the two channels can overtake each other. The version restarts at `0` with the process.

## Metrics

| Metric | Type | Description |
|---|---|---|
| `skipper_deploys_queued_total` | counter | Deploys deferred because autosync was paused, labelled by `stack`. |
| `skipper_autosync_enabled` | gauge | Effective per-stack autosync (`1`/`0`), labelled by `stack` (incl. `_nixos`). |
| `skipper_autosync_global` | gauge | Effective global autosync (`1`/`0`). |
| `skipper_autosync_pending` | gauge | Number of stacks currently queued. |
