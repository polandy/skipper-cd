// Package healthwatch detects per-service health transitions of skipper's stacks, keeps their history and alerts (ADR-0031).
package healthwatch

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/metrics"
)

// Alert is a service turning unhealthy or recovering.
type Alert struct {
	Stack   string
	Service string
	From    health.Status
	To      health.Status
	// Since is when the status was first observed, not when the debounce confirmed it.
	Since time.Time
	// PrevDuration is how long From held; for a recovery, the time since the outage began.
	PrevDuration time.Duration
	// Commit is the stack's newest commit when the status began; context, not a cause.
	Commit string
	// DeployCorrelated reports whether the transition began within the attribution window.
	DeployCorrelated bool
}

// Alerter must not block: Fire runs inline on the poller's goroutine.
type Alerter interface {
	Fire(Alert)
}

// Config wires a Watcher.
type Config struct {
	// Alerter receives alert-worthy transitions; nil means log + persist only.
	Alerter   Alerter
	StatePath string
	// DebouncePolls is how many snapshots a new status must persist; below 1 means 2.
	DebouncePolls int
	// AttributionWindow is how long after a deploy a transition counts as deploy-correlated.
	AttributionWindow time.Duration
	// AlertCooldown is the minimum gap per service and direction, 0 disables; a still-diverged service gets the owed alert late.
	AlertCooldown time.Duration
	// Now overrides the clock in tests; nil uses time.Now.
	Now func() time.Time
	// Publish receives the fresh View after every accepted change, outside the lock.
	Publish func(View)
}

// Watcher turns poller snapshots into phases, journal lines and alerts; main wires Observe into OnSnapshot.
type Watcher struct {
	alerter   Alerter
	statePath string
	debounce  int
	window    time.Duration
	cooldown  time.Duration
	now       func() time.Time
	publish   func(View)

	mu      sync.Mutex
	state   *state
	pending map[string]map[string]*pendingStatus
	dirty   bool
}

// pendingStatus tracks a status change through the debounce; in memory only.
type pendingStatus struct {
	status health.Status
	count  int
	since  time.Time
}

// New builds a Watcher and loads its persisted state.
func New(cfg Config) *Watcher {
	debounce := cfg.DebouncePolls
	if debounce < 1 {
		debounce = 2
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Watcher{
		alerter:   cfg.Alerter,
		statePath: cfg.StatePath,
		debounce:  debounce,
		window:    cfg.AttributionWindow,
		cooldown:  cfg.AlertCooldown,
		now:       now,
		publish:   cfg.Publish,
		state:     loadState(cfg.StatePath),
		pending:   map[string]map[string]*pendingStatus{},
	}
}

// ObserveDeploy records a stack's last successful deploy from the event feed; the watcher never reads deploy state.
func (w *Watcher) ObserveDeploy(e events.DeployEvent) {
	if e.Status != events.StatusSuccess {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	rec := &deployRecord{At: normalizeTime(e.Timestamp)}
	if len(e.Commits) > 0 {
		rec.Commit = e.Commits[0].SHA // newest first: the last commit touching the stack
	}
	w.state.ensure(e.Stack).LastDeploy = rec
	w.dirty = true
}

// Observe feeds one snapshot through the detector, saving and publishing on change; runs on the poller goroutine.
func (w *Watcher) Observe(snap health.Snapshot) {
	w.mu.Lock()
	now := normalizeTime(w.now())
	for name, sh := range snap.Stacks {
		if sh.Status == health.Unknown {
			// A failed probe holds the last known state: never a false unhealthy.
			slog.Debug("healthwatch probe unknown, holding state", "stack", name)
			continue
		}
		seen := make(map[string]bool, len(sh.Services))
		for _, svc := range sh.Services {
			seen[svc.Name] = true
			w.observe(name, svc.Name, svc.Status, now)
		}
		// A known service missing from ps has no container: observe it as stopped.
		if ss := w.state.stacks[name]; ss != nil {
			for svcName := range ss.Services {
				if !seen[svcName] {
					w.observe(name, svcName, health.Stopped, now)
				}
			}
		}
		w.catchUpStack(name, now)
	}
	changed := w.dirty
	var view View
	if changed {
		if err := w.state.save(w.statePath); err != nil {
			slog.Error("healthwatch state save failed", "path", w.statePath, "err", err)
		}
		w.dirty = false
		if w.publish != nil {
			view = w.view()
		}
	}
	w.mu.Unlock()
	if changed && w.publish != nil {
		w.publish(view)
	}
}

// observe debounces one service's status and records, logs and alerts on an accepted change; callers hold w.mu.
func (w *Watcher) observe(stack, svc string, status health.Status, now time.Time) {
	ss := w.state.ensure(stack)
	hist := ss.Services[svc]

	// First sight establishes a silent baseline, never a transition.
	if len(hist) == 0 {
		ss.Services[svc] = []Phase{{Status: status, Since: now, Commit: w.commitFor(ss)}}
		w.dirty = true
		slog.Debug("healthwatch baseline", "stack", stack, "service", svc, "status", status)
		return
	}

	cur := hist[0].Status
	if status == cur {
		delete(w.pending[stack], svc) // a pending change healed before acceptance
		return
	}

	pd := w.pending[stack][svc]
	if pd == nil || pd.status != status {
		pd = &pendingStatus{status: status, since: now}
		if w.pending[stack] == nil {
			w.pending[stack] = map[string]*pendingStatus{}
		}
		w.pending[stack][svc] = pd
	}
	pd.count++
	if pd.count < w.debounce {
		return
	}
	delete(w.pending[stack], svc)

	// Accepted: since is the first snapshot of the phase, not the confirming one.
	phase := Phase{Status: status, Since: pd.since, Commit: w.commitFor(ss)}
	hist = append([]Phase{phase}, hist...)
	if len(hist) > maxPhases {
		hist = hist[:maxPhases]
	}
	ss.Services[svc] = hist
	w.dirty = true

	correlated := w.deployCorrelated(ss, pd.since)
	metrics.HealthTransitions.WithLabelValues(string(status)).Inc()
	level := slog.LevelInfo
	if status == health.Unhealthy {
		level = slog.LevelWarn
	}
	slog.Log(context.Background(), level, "stack health transition",
		"stack", stack, "service", svc, "from", cur, "to", status,
		"since", pd.since.Format(time.RFC3339), "commit", phase.Commit,
		"deploy_correlated", correlated)

	// Only failures and recoveries page; an intentional stop must not.
	alertWorthy := status == health.Unhealthy ||
		(status == health.Healthy && (cur == health.Unhealthy || w.lastAlertedUnhealthy(ss, svc, hist[1:])))
	if w.alerter == nil || !alertWorthy {
		return
	}
	if w.inCooldown(ss, svc, status, now) {
		ss.ensureAlert(svc).Suppressed = true
		metrics.HealthAlertsSuppressed.WithLabelValues(string(status)).Inc()
		slog.Info("health alert suppressed by cooldown",
			"stack", stack, "service", svc, "to", status)
		return
	}
	from := alertedFrom(hist)
	w.deliver(svc, ss, Alert{
		Stack:            stack,
		Service:          svc,
		From:             from.Status,
		To:               status,
		Since:            pd.since,
		PrevDuration:     pd.since.Sub(from.Since),
		Commit:           phase.Commit,
		DeployCorrelated: correlated,
	}, now)
}

// lastAlertedUnhealthy reports whether the last alert said unhealthy: by its record, else by the newest earlier phase that alerts; callers hold w.mu.
func (w *Watcher) lastAlertedUnhealthy(ss *stackState, svc string, earlier []Phase) bool {
	if rec := ss.Alerts[svc]; w.cooldown > 0 && rec != nil {
		return rec.UnhealthyAt.After(rec.RecoveredAt)
	}
	for _, p := range earlier {
		if p.Status != health.Starting && p.Status != health.Stopped {
			return p.Status == health.Unhealthy
		}
	}
	return false
}

// alertedFrom is the phase the newest one is reported against: the outage a recovery ends, else the phase before.
func alertedFrom(hist []Phase) Phase {
	if hist[0].Status == health.Healthy {
		for _, p := range hist[1:] {
			if p.Status == health.Unhealthy {
				return p
			}
		}
	}
	return hist[1]
}

// inCooldown reports whether alerting toward status would break the per-direction cooldown; callers hold w.mu.
func (w *Watcher) inCooldown(ss *stackState, svc string, to health.Status, now time.Time) bool {
	if w.cooldown <= 0 {
		return false
	}
	rec := ss.Alerts[svc]
	if rec == nil {
		return false
	}
	last := rec.UnhealthyAt
	if to == health.Healthy {
		last = rec.RecoveredAt
	}
	return !last.IsZero() && now.Sub(last) < w.cooldown
}

// deliver fires an alert and records it for the cooldown; callers hold w.mu.
func (w *Watcher) deliver(svc string, ss *stackState, a Alert, now time.Time) {
	if w.cooldown > 0 {
		rec := ss.ensureAlert(svc)
		if a.To == health.Unhealthy {
			rec.UnhealthyAt = now
		} else {
			rec.RecoveredAt = now
		}
		rec.Suppressed = false
		w.dirty = true
	}
	w.alerter.Fire(a)
}

// catchUpStack delivers an alert owed after the cooldown, so a flap never stays silently down; callers hold w.mu.
func (w *Watcher) catchUpStack(stack string, now time.Time) {
	if w.cooldown <= 0 || w.alerter == nil {
		return
	}
	ss := w.state.stacks[stack]
	if ss == nil {
		return
	}
	for svc, rec := range ss.Alerts {
		if rec == nil || !rec.Suppressed {
			continue
		}
		hist := ss.Services[svc]
		if len(hist) < 2 {
			continue
		}
		cur := hist[0].Status
		// Only a service diverged from its last delivered alert owes a catch-up.
		alertedUnhealthy := w.lastAlertedUnhealthy(ss, svc, hist[1:])
		owesUnhealthy := cur == health.Unhealthy && !alertedUnhealthy
		owesRecovered := cur == health.Healthy && alertedUnhealthy
		if !owesUnhealthy && !owesRecovered {
			rec.Suppressed = false
			w.dirty = true
			continue
		}
		if w.inCooldown(ss, svc, cur, now) {
			continue // still cooling; retried on the next snapshot
		}
		from := alertedFrom(hist)
		a := Alert{
			Stack:            stack,
			Service:          svc,
			From:             from.Status,
			To:               cur,
			Since:            hist[0].Since,
			PrevDuration:     hist[0].Since.Sub(from.Since),
			Commit:           hist[0].Commit,
			DeployCorrelated: w.deployCorrelated(ss, hist[0].Since),
		}
		slog.Info("health alert delivered after cooldown",
			"stack", stack, "service", svc, "to", cur,
			"since", a.Since.Format(time.RFC3339))
		w.deliver(svc, ss, a, now)
	}
}

// commitFor is the last deploy's newest commit, empty before any deploy.
func (w *Watcher) commitFor(ss *stackState) string {
	if ss.LastDeploy == nil {
		return ""
	}
	return ss.LastDeploy.Commit
}

// deployCorrelated reports whether since falls in the attribution window after the last deploy.
func (w *Watcher) deployCorrelated(ss *stackState, since time.Time) bool {
	if ss.LastDeploy == nil {
		return false
	}
	d := since.Sub(ss.LastDeploy.At)
	return d >= 0 && d <= w.window
}
