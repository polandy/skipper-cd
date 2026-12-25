// Package metrics defines the Prometheus metrics exported by skipper-cd.
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// WebhooksReceived counts every accepted incoming webhook.
	WebhooksReceived = promauto.NewCounter(prometheus.CounterOpts{
		Name: "skipper_webhooks_received_total",
		Help: "Total number of webhooks received and accepted.",
	})

	// WebhooksRejected counts webhooks rejected before a deploy, by reason ("signature", "too_large").
	WebhooksRejected = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_webhooks_rejected_total",
		Help: "Total number of webhooks rejected before deploy, by reason (signature|too_large).",
	}, []string{"reason"})

	// DeploysTriggered counts deployments that were actually executed, per stack.
	DeploysTriggered = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_deploys_triggered_total",
		Help: "Total number of deploys triggered per stack.",
	}, []string{"stack"})

	// DeploysSkipped counts deploys skipped because nothing changed, per stack.
	DeploysSkipped = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_deploys_skipped_total",
		Help: "Total number of deploys skipped (no changes detected) per stack.",
	}, []string{"stack"})

	// StackConfigError is 1 per stack (or _config) while a config error stands, deleted when it clears; the event fires only once (ADR-0055).
	StackConfigError = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "skipper_stack_config_error",
		Help: "Stacks currently excluded by a configuration error (1 = broken).",
	}, []string{"stack"})

	// StackHeld is 1 per stack while its failed change is held (ADR-0062).
	StackHeld = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "skipper_stack_held",
		Help: "Stacks whose change is held after its new version failed (1 = held).",
	}, []string{"stack"})

	// StackDeviation is 1 per stack whose containers differ from what was applied (ADR-0079).
	StackDeviation = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "skipper_stack_deviation",
		Help: "Stacks whose running containers differ from what skipper deployed (1 = differs).",
	}, []string{"stack"})

	// ProjectDirSyncError is 1 while the project_directory checkout cannot fast-forward (ADR-0060, ADR-0055).
	ProjectDirSyncError = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "skipper_project_dir_sync_error",
		Help: "The project_directory checkout could not be fast-forwarded (1 = its content may be stale).",
	})

	// NixOSEvaluationSeconds is the duration of the last successful system derivation evaluation.
	NixOSEvaluationSeconds = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "skipper_nixos_evaluation_seconds",
		Help: "Duration of the last successful evaluation of the host's system derivation, in seconds.",
	})

	// DeployErrors counts failed deployments per stack.
	DeployErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_deploy_errors_total",
		Help: "Total number of deploy errors per stack.",
	}, []string{"stack"})

	// LastDeployTimestamp is the Unix time of each stack's last successful deploy.
	LastDeployTimestamp = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "skipper_last_deploy_timestamp_seconds",
		Help: "Unix timestamp of the last successful deploy per stack.",
	}, []string{"stack"})

	// DeployRollbacks counts successful rollbacks after failed deploys per stack.
	DeployRollbacks = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_deploy_rollbacks_total",
		Help: "Total number of successful rollbacks after failed deploys per stack.",
	}, []string{"stack"})

	// DeployLockWaits counts runs that waited for an earlier run (ADR-0010).
	DeployLockWaits = promauto.NewCounter(prometheus.CounterOpts{
		Name: "skipper_deploy_lock_waits_total",
		Help: "Total number of deploy runs that waited for a running deploy to finish.",
	})

	// RunStartedTimestamp is the running deploy's start time, 0 when idle, so a hung run is alertable.
	RunStartedTimestamp = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "skipper_run_started_timestamp_seconds",
		Help: "Unix timestamp the deploy run in progress started; 0 when no run is in progress.",
	})

	// StateSaveErrors counts failed writes of state.yaml, which would otherwise go unnoticed.
	StateSaveErrors = promauto.NewCounter(prometheus.CounterOpts{
		Name: "skipper_state_save_errors_total",
		Help: "Total number of failed state.yaml writes.",
	})

	// GitSyncFailures counts runs that gave up because the repository sync failed (ADR-0058).
	GitSyncFailures = promauto.NewCounter(prometheus.CounterOpts{
		Name: "skipper_git_sync_failures_total",
		Help: "Total number of runs that ended because the git sync failed after its retries.",
	})

	// LastSyncSuccess is the Unix time of the last successful repository sync, 0 before the first.
	LastSyncSuccess = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "skipper_last_sync_success_timestamp_seconds",
		Help: "Unix timestamp of the last successful git sync; 0 before the first.",
	})

	// DeploysQueued counts deploys deferred while autosync was paused, per stack.
	DeploysQueued = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_deploys_queued_total",
		Help: "Total number of deploys deferred because autosync was paused, per stack.",
	}, []string{"stack"})

	// DeploysBlocked counts deploys held back by a failed or blocked depends_on dependency (ADR-0032).
	DeploysBlocked = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_deploys_blocked_total",
		Help: "Total number of deploys blocked by a failed depends_on dependency, per stack.",
	}, []string{"stack"})

	// AutosyncEnabled is the effective per-stack autosync state (1 on, 0 paused), _nixos included.
	AutosyncEnabled = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "skipper_autosync_enabled",
		Help: "Effective per-stack autosync state (1 = on, 0 = paused).",
	}, []string{"stack"})

	// AutosyncGlobal reports the effective global autosync state (1 = on, 0 = paused).
	AutosyncGlobal = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "skipper_autosync_global",
		Help: "Effective global autosync state (1 = on, 0 = paused).",
	})

	// AutosyncPending reports the number of stacks currently queued (queue depth).
	AutosyncPending = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "skipper_autosync_pending",
		Help: "Number of stacks currently queued waiting for autosync to resume.",
	})

	// NotificationsSent counts notification deliveries by format and outcome ("ok"/"error").
	NotificationsSent = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_notifications_sent_total",
		Help: "Total outbound notification deliveries by format and outcome (ok|error).",
	}, []string{"format", "outcome"})

	// NotificationsDropped counts events dropped on a full shared delivery buffer.
	NotificationsDropped = promauto.NewCounter(prometheus.CounterOpts{
		Name: "skipper_notifications_dropped_total",
		Help: "Total notification events dropped because the delivery buffer was full.",
	})

	// HealthTransitions counts accepted per-service health transitions by status (ADR-0031).
	HealthTransitions = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_health_transitions_total",
		Help: "Total accepted per-service health transitions by resulting status.",
	}, []string{"status"})

	// HealthAlertsSuppressed counts health alerts held back by the per-service cooldown.
	HealthAlertsSuppressed = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_health_alerts_suppressed_total",
		Help: "Total health alerts suppressed by the alert cooldown, by target status.",
	}, []string{"status"})

	// HealthAlertsSent counts health alert deliveries by format and outcome.
	HealthAlertsSent = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_health_alerts_sent_total",
		Help: "Total outbound health alert deliveries by format and outcome (ok|error).",
	}, []string{"format", "outcome"})

	// UpdateAlertsSent counts update notifications (ADR-0054) by format and outcome.
	UpdateAlertsSent = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_update_alerts_sent_total",
		Help: "Total outbound image-update notifications by format and outcome (ok|error).",
	}, []string{"format", "outcome"})

	// UpdatesAvailable is how many services have an image update as of the last check (ADR-0054).
	UpdatesAvailable = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "skipper_updates_available",
		Help: "Services with an available image update as of the last registry check.",
	})

	// UpdateNotesReads counts ended readings of release notes by result.
	UpdateNotesReads = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "skipper_update_notes_reads_total",
		Help: "Ended readings of release notes by a model, by result (todo|nothing|unclear|offline|cancelled).",
	}, []string{"result"})

	// UpdateNotesReadSeconds is how long a reading took.
	UpdateNotesReadSeconds = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "skipper_update_notes_read_seconds",
		Help:    "Duration of a reading of release notes by a model.",
		Buckets: []float64{5, 15, 30, 60, 120, 300, 600},
	})
)
