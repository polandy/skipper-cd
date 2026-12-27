# skipper-cd Prometheus Metrics — Reference

skipper-cd exposes the following metrics on the `/metrics` endpoint (port configured via [`metrics_port`](configuration.md#top-level-fields), default `9120`). It binds to [`listen_address`](configuration.md#top-level-fields) like the web UI, so a remote Prometheus needs `listen_address` empty (or an address it can reach).

| Metric | Type | Description |
|---|---|---|
| `skipper_webhooks_received_total` | counter | Total number of webhook requests received and accepted. |
| `skipper_webhooks_rejected_total` | counter | Webhook requests rejected before deploy, labelled by `reason` (`signature`\|`too_large`\|`disabled`). |
| `skipper_deploys_triggered_total` | counter | Total number of stack deploys triggered, labelled by `stack`. |
| `skipper_deploys_skipped_total` | counter | Total number of stack deploys skipped (no changes), labelled by `stack`. |
| `skipper_deploy_errors_total` | counter | Total number of failed deploys, labelled by `stack`. |
| `skipper_stack_config_error` | gauge | Stacks currently excluded by a configuration error, or whose change is refused by one (`1` = broken), labelled by `stack` (incl. `_config` when stack discovery itself failed). |
| `skipper_stack_held` | gauge | Stacks whose change is held — its new version failed after it started, or it failed before it started three times in a row (`1` = held), labelled by `stack`; deleted once a new push or a retry releases it. A change still waiting out its retry backoff is not counted (see [Held changes](configuration.md#held-changes)). |
| `skipper_stack_deviation` | gauge | Stacks whose running containers differ from what skipper deployed (`1` = differs), labelled by `stack`; deleted once it runs as deployed again or is no longer checked (see [Deviation check](configuration.md#deviation-check)). |
| `skipper_project_dir_sync_error` | gauge | The `project_directory` checkout could not be fast-forwarded (`1` = its content may be stale); `0` once it succeeds again. Only ever non-zero with `project_directory_sync` enabled. |
| `skipper_deploy_rollbacks_total` | counter | Total number of successful rollbacks after failed deploys, labelled by `stack`. |
| `skipper_nixos_evaluation_seconds` | gauge | Duration in seconds of the last successful system derivation evaluation (not set in [`change_detection: files`](nixos.md#change-detection) mode). |
| `skipper_last_deploy_timestamp_seconds` | gauge | Unix timestamp of the last successful deploy, labelled by `stack`. |
| `skipper_git_sync_failures_total` | counter | Runs that ended because the git sync failed after its retries. |
| `skipper_last_sync_success_timestamp_seconds` | gauge | Unix timestamp of the last successful git sync; `0` before the first. |
| `skipper_run_started_timestamp_seconds` | gauge | Unix timestamp the deploy run in progress started; `0` while no run is in progress. |
| `skipper_state_save_errors_total` | counter | Failed writes of `state.yaml` (see [State](state.md)). |
| `skipper_deploy_lock_waits_total` | counter | Deploy runs that had to wait for a running deploy to finish (queueing indicator). |
| `skipper_deploys_queued_total` | counter | Deploys deferred because autosync was paused, labelled by `stack` (see [Autosync](autosync.md)). |
| `skipper_deploys_blocked_total` | counter | Deploys held back because a `depends_on` dependency failed in the same run, labelled by `stack` (see [Deploy ordering](configuration.md#deploy-ordering)). |
| `skipper_autosync_enabled` | gauge | Effective per-stack autosync (`1`/`0`), labelled by `stack` (incl. `_nixos`). |
| `skipper_autosync_global` | gauge | Effective global autosync (`1`/`0`). |
| `skipper_autosync_pending` | gauge | Number of stacks currently queued (queue depth). |
| `skipper_notifications_sent_total` | counter | Outbound notification deliveries, labelled by `format` and `outcome` (`ok`/`error`) (see [Notifications](configuration.md#notifications)). |
| `skipper_notifications_dropped_total` | counter | Notification events dropped because the delivery buffer was full. |
| `skipper_health_transitions_total` | counter | Accepted per-service health transitions observed by the [health watch](configuration.md#health-watch), labelled by resulting `status`. |
| `skipper_health_alerts_sent_total` | counter | Outbound health alert and [deviation](configuration.md#deviation-check) message deliveries, labelled by `format` and `outcome` (`ok`/`error`). |
| `skipper_health_alerts_suppressed_total` | counter | Health alerts held back by the [alert cooldown](configuration.md#health-watch), labelled by target `status`. |
| `skipper_update_alerts_sent_total` | counter | Outbound image-update notifications (see [Update check](configuration.md#update-check)), labelled by `format` and `outcome` (`ok`/`error`). |
| `skipper_updates_available` | gauge | Services with an available image update as of the last registry [update check](configuration.md#update-check). |
| `skipper_update_notes_reads_total` | counter | Ended readings of release notes by a model (see [Update notes](configuration.md#update-notes)), labelled by `result`: `todo`, `nothing`, `unclear`, `offline` (the model did not answer) or `cancelled`. |
| `skipper_update_notes_read_seconds` | histogram | Duration of a reading of release notes. |

## Recommended Alerts

These alerts cover the failure modes that matter in practice:

- **Deploy failed** — `increase(skipper_deploy_errors_total[5m]) > 0`.
  Covers failed stack deploys and failed `nixos-rebuild` runs (counted
  under the reserved stack label `_nixos`).
- **Git sync failing** — `increase(skipper_git_sync_failures_total[30m]) > 2`.
  Nothing deploys while the repository cannot be synced, and no stack error
  is counted, because no stack is reached.
- **Stack configuration broken** — `max_over_time(skipper_stack_config_error[15m]) > 0`.
  A stack whose configuration is broken (an override without a stack
  directory, an unparseable compose file) is reported once when the error
  appears and then stays quiet, so the error counter above does not keep
  moving. This gauge stands until the configuration is fixed.
- **Project directory stale** — `max_over_time(skipper_project_dir_sync_error[30m]) > 0`.
  With [`project_directory_sync`](configuration.md#keeping-the-project-directory-current)
  on, this stands while the checkout the stacks bind-mount from cannot be
  fast-forwarded — so the content behind those mounts may be older than the
  compose files that mount it. Reported once as a row for the same reason.
- **Deploy run stuck** — `skipper_run_started_timestamp_seconds > 0 and time() - skipper_run_started_timestamp_seconds > 3600`.
  Only one run happens at a time, so a run that hangs (a `nixos-rebuild`
  stuck on a download) holds back every later push. Pick a threshold above your slowest normal run,
  `nixos-rebuild` included.
- **State not saved** — `increase(skipper_state_save_errors_total[15m]) > 0`.
  A failed save does not stop the run, but the next start redeploys every
  stack whose result was not recorded, hooks included. Usually a full disk
  or a state directory skipper-cd cannot write to.
- **skipper-cd down** — `up{job="<your skipper job>"} == 0` for a few
  minutes. Without this, a dead skipper-cd drops webhooks silently and
  deployments stall with no signal: the error counter only moves when a
  deploy *runs* and fails. Allow a grace period spanning at least two
  scrape intervals — when skipper-cd deploys a NixOS configuration that
  changes its own service, the rebuild restarts skipper-cd and the
  endpoint briefly disappears.
