package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"time"

	"github.com/polandy/skipper-cd/internal/applink"
	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/git"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/healthwatch"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/notify"
	"github.com/polandy/skipper-cd/internal/orphans"
	"github.com/polandy/skipper-cd/internal/peers"
	"github.com/polandy/skipper-cd/internal/registry"
	"github.com/polandy/skipper-cd/internal/roster"
	"github.com/polandy/skipper-cd/internal/safego"
	"github.com/polandy/skipper-cd/internal/selfheal"
	"github.com/polandy/skipper-cd/internal/updatecheck"
)

// uiLayer bundles the UI-only subsystems; the zero value (UI disabled) leaves every field nil.
type uiLayer struct {
	history        *events.History
	broadcaster    *events.Broadcaster[events.DeployEvent]
	stateB         *events.Broadcaster[events.StateEvent]
	startEventID   int64
	runPlanSink    func(deploy.RunPlan)
	hookRunSink    func(deploy.HookRun)
	rolloutRunSink func(deploy.RolloutRun)
	peerRegistry   *peers.Registry
}

// buildUILayer constructs the UI-only subsystems, resuming event IDs after the highest persisted one.
func buildUILayer(cfg *config.Config, stateDir string) uiLayer {
	if !*cfg.UIEnabled {
		return uiLayer{}
	}
	l := uiLayer{
		history:     events.NewHistory(stateDir),
		broadcaster: events.NewBroadcaster(),
		stateB:      events.NewStateBroadcaster(),
	}
	l.startEventID = l.history.MaxEventID()
	// Installing the plan sink is what enables the upfront planning pass.
	stateB := l.stateB
	l.runPlanSink = func(p deploy.RunPlan) {
		stateB.Publish(events.StateEvent{Name: events.StateUpcoming, Data: p})
	}
	l.hookRunSink = func(h deploy.HookRun) {
		stateB.Publish(events.StateEvent{Name: events.StateHookRun, Data: h})
	}
	l.rolloutRunSink = func(r deploy.RolloutRun) {
		stateB.Publish(events.StateEvent{Name: events.StateRolloutRun, Data: r})
	}
	if len(cfg.Peers) > 0 {
		l.peerRegistry = peers.New(cfg.HostName, cfg.Peers, peers.NewHTTPClient(&http.Client{Timeout: peerPollTimeout}), peerPollTimeout)
	}
	slog.Info("web UI enabled")
	return l
}

func (l uiLayer) enabled() bool { return l.broadcaster != nil }

// deploySink records into the history (minus skipped and held events) and broadcasts; nil when the UI is disabled.
func (l uiLayer) deploySink() func(events.DeployEvent) {
	if !l.enabled() {
		return nil
	}
	return func(e events.DeployEvent) {
		if e.Status != events.StatusSkipped && e.Status != events.StatusHeld {
			// Broadcast the stored form: a collapsed repeat must replace its row, not append (ADR-0056).
			e = l.history.Add(e)
		}
		l.broadcaster.Publish(e)
	}
}

// buildProjectDirSyncer wires the project_directory fast-forward (ADR-0060); nil when off or the base is inside the clone.
func buildProjectDirSyncer(cfg *config.Config, repoDir string, timeout time.Duration, sink command.LineSink) deploy.ProjectDirSyncer {
	if !cfg.ProjectDirectorySync {
		return nil
	}
	// Load rejects the key without a base, so the base is set and absolute here.
	if _, inside := deploy.RelToDir(repoDir, cfg.ProjectDirectoryBase); inside {
		slog.Info("project_directory_sync has nothing to do: project_directory_base is inside the repo clone, which every sync already resets",
			"project_directory_base", cfg.ProjectDirectoryBase, "repo_dir", repoDir)
		return nil
	}
	slog.Info("project_directory checkout is fast-forwarded before each run", "dir", cfg.ProjectDirectoryBase)
	return git.NewCheckout(cfg.ProjectDirectoryBase, timeout, sink)
}

// buildSelfHeal constructs the self-heal engine (ADR-0029); nil when self-heal is effective for no stack.
func buildSelfHeal(cfg *config.Config, views stackViews, ref *deployerRef) *selfheal.Engine {
	if !cfg.SelfHealActive() {
		return nil
	}
	engine := selfheal.New(selfheal.Config{
		Healer: healerFunc(func(ctx context.Context, stack string, drift []events.DriftedService) (bool, error) {
			return ref.get().HealStack(ctx, cfg, stack, drift)
		}),
		Enabled:           func(name string) bool { return cfg.EffectiveSelfHeal(views.effective(), name) },
		MinUnhealthyPolls: cfg.SelfHealMinUnhealthyPolls,
		MaxAttempts:       cfg.SelfHealMaxAttempts,
		Cooldown:          time.Duration(*cfg.SelfHealCooldownSeconds) * time.Second,
		OnExhausted:       func(stack string) { ref.get().EmitHealExhausted(stack) },
		OnHealed: func(stack string, after time.Duration, drift []events.DriftedService) {
			ref.get().EmitHealed(stack, after, drift)
		},
	})
	slog.Info("self-heal enabled", "min_unhealthy_polls", cfg.SelfHealMinUnhealthyPolls, "max_attempts", cfg.SelfHealMaxAttempts, "cooldown_seconds", *cfg.SelfHealCooldownSeconds)
	return engine
}

// buildHealthWatch constructs the health watchdog (ADR-0031); nil when health_watch is not configured.
func buildHealthWatch(ctx context.Context, cfg *config.Config, stateDir string, stateB *events.Broadcaster[events.StateEvent]) (*healthwatch.Watcher, error) {
	hw := cfg.HealthWatch
	if hw == nil {
		return nil, nil
	}
	alerter, err := notify.NewHealthAlerter(hw.Targets, nil, 0)
	if err != nil {
		return nil, fmt.Errorf("build health alerter: %w", err)
	}
	var alertSink healthwatch.Alerter
	if alerter.Enabled() {
		safego.Go("health-alerter", func() { alerter.Run(ctx) })
		alertSink = alerter
	}
	hwCfg := healthwatch.Config{
		Alerter:           alertSink,
		StatePath:         filepath.Join(stateDir, "healthwatch.yaml"),
		DebouncePolls:     hw.DebouncePolls,
		AttributionWindow: time.Duration(hw.AttributionWindowSeconds) * time.Second,
		AlertCooldown:     time.Duration(*hw.AlertCooldownSeconds) * time.Second,
	}
	if stateB != nil {
		hwCfg.Publish = func(v healthwatch.View) { stateB.Publish(events.StateEvent{Name: events.StateHealthWatch, Data: v}) }
	}
	watcher := healthwatch.New(hwCfg)
	slog.Info("health watch enabled",
		"debounce_polls", hw.DebouncePolls,
		"alert_cooldown_seconds", *hw.AlertCooldownSeconds,
		"targets", len(hw.Targets),
	)
	return watcher, nil
}

// buildUpdateCheck constructs the read-only registry update checker (ADR-0054); nil when its interval is 0.
func buildUpdateCheck(ctx context.Context, cfg *config.Config, stateDir string, timeout time.Duration, views stackViews, ref *deployerRef, onChange func()) (*updatecheck.Checker, error) {
	interval := cfg.UpdateCheckInterval()
	if interval <= 0 {
		return nil, nil
	}

	var notifyFn func(updatecheck.Alert)
	if cfg.UpdateCheckNotify() && len(cfg.Notifications) > 0 {
		alerter, err := notify.NewUpdateAlerter(cfg.Notifications, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("build update alerter: %w", err)
		}
		safego.Go("update-alerter", func() { alerter.Run(ctx) })
		notifyFn = alerter.Fire
	}

	var checker *updatecheck.Checker
	checker = updatecheck.New(updatecheck.Config{
		Interval:  interval,
		Registry:  registry.New(nil, registry.DockerConfigCredentials(registry.DockerConfigPath())),
		Outputter: command.NewShellRunner(timeout),
		Running:   func() map[string]map[string]string { return ref.get().CurrentRunningImages() },
		Include: func(name string) bool {
			stacks := views.effective()
			for _, s := range stacks {
				if s.Name == name {
					return cfg.EffectiveUpdateCheck(stacks, name)
				}
			}
			// Not in the effective set: removed or parked — nothing to report on.
			return false
		},
		Notify: notifyFn,
		OnChange: func() {
			if snap := checker.Snapshot(); snap != nil {
				n := 0
				for _, services := range snap.Stacks {
					n += len(services)
				}
				metrics.UpdatesAvailable.Set(float64(n))
			}
			onChange()
		},
		StatePath: filepath.Join(stateDir, "update-check.yaml"),
	})
	slog.Info("registry update check enabled",
		"interval_seconds", int(interval/time.Second),
		"notify", notifyFn != nil,
	)
	return checker, nil
}

// selfHealSink heals on runCtx, while the poll's own ctx stops further heals (ADR-0029).
func selfHealSink(runCtx context.Context, engine *selfheal.Engine) func(context.Context, health.Snapshot) {
	return func(pollCtx context.Context, s health.Snapshot) { engine.Observe(pollCtx, runCtx, s) }
}

// healthLayer bundles the health poller and the detectors on its cadence; detectors are nil while the UI is off.
type healthLayer struct {
	poller   *health.Poller
	orphans  *orphans.Detector
	appLinks *applink.Detector
}

// buildHealthLayer constructs the health poller: subscriber-gated for the UI, AlwaysPoll for self-heal/watchdog (ADR-0027).
func buildHealthLayer(runCtx context.Context, cfg *config.Config, views stackViews, stateB *events.Broadcaster[events.StateEvent], selfHealEngine *selfheal.Engine, healthWatcher *healthwatch.Watcher) healthLayer {
	selfHealActive := selfHealEngine != nil
	hasConsumer := *cfg.UIEnabled || selfHealActive || healthWatcher != nil
	interval := *cfg.RuntimeHealthPollIntervalSeconds
	if interval <= 0 || !hasConsumer {
		return healthLayer{}
	}
	var hl healthLayer
	healthTimeout := time.Duration(cfg.CommandTimeoutSeconds) * time.Second
	hpCfg := health.Config{
		Outputter:  command.NewShellRunner(healthTimeout),
		Stacks:     func() []health.StackRef { return health.StackRefs(cfg, views.effective()) },
		Interval:   time.Duration(interval) * time.Second,
		AlwaysPoll: selfHealActive || healthWatcher != nil,
	}
	if stateB != nil {
		hpCfg.Publish = func(s health.Snapshot) { stateB.Publish(events.StateEvent{Name: events.StateHealth, Data: s}) }
		hpCfg.HasSubscribers = stateB.HasSubscribers
	}
	var snapshotSinks []func(context.Context, health.Snapshot)
	if selfHealEngine != nil {
		snapshotSinks = append(snapshotSinks, selfHealSink(runCtx, selfHealEngine))
	}
	if healthWatcher != nil {
		snapshotSinks = append(snapshotSinks, func(_ context.Context, s health.Snapshot) { healthWatcher.Observe(s) })
	}
	// UI-gated: HasSubscribers skips the headless AlwaysPoll ticks.
	if stateB != nil {
		hl.orphans = orphans.New(orphans.Config{
			Outputter: command.NewShellRunner(healthTimeout),
			Managed:   views.managed,
			Publish:   func(s orphans.Snapshot) { stateB.Publish(events.StateEvent{Name: events.StateOrphans, Data: s}) },
		})
		orphanDetector := hl.orphans
		snapshotSinks = append(snapshotSinks, func(ctx context.Context, _ health.Snapshot) {
			if stateB.HasSubscribers() {
				orphanDetector.Detect(ctx)
			}
		})
		hl.appLinks = applink.New(applink.Config{
			Outputter: command.NewShellRunner(healthTimeout),
			Managed:   views.appLinkDirs,
			Publish:   func(s applink.Snapshot) { stateB.Publish(events.StateEvent{Name: events.StateAppLinks, Data: s}) },
		})
		appLinkDetector := hl.appLinks
		snapshotSinks = append(snapshotSinks, func(ctx context.Context, _ health.Snapshot) {
			if stateB.HasSubscribers() {
				appLinkDetector.Detect(ctx)
			}
		})
	}
	if len(snapshotSinks) > 0 {
		hpCfg.OnSnapshot = func(ctx context.Context, s health.Snapshot) {
			for _, sink := range snapshotSinks {
				sink(ctx, s)
			}
		}
	}
	hl.poller = health.New(hpCfg)
	slog.Info("stack health polling enabled", "interval_seconds", interval, "self_heal", selfHealActive, "health_watch", healthWatcher != nil)
	return hl
}

// autosyncPublisher refreshes the autosync gauges and, with the UI on, republishes the autosync, queue and stacks snapshots.
type autosyncPublisher struct {
	ctrl     *autosync.Controller
	queue    *autosync.Queue
	stateB   *events.Broadcaster[events.StateEvent]
	views    stackViews
	deployer *deployerRef
	auditLog *audit.Log
	repo     roster.RepoRef
	noIcon   func(name string) bool       // stacks known to have no icon; nil flags none
	updates  func() *updatecheck.Snapshot // latest update check; nil-safe (disabled)
}

func (p autosyncPublisher) publish() {
	snap := p.ctrl.Snapshot(p.views.order())
	metrics.AutosyncGlobal.Set(boolToFloat(p.ctrl.GlobalEffective()))
	for _, s := range snap.Stacks {
		metrics.AutosyncEnabled.WithLabelValues(s.Name).Set(boolToFloat(s.Effective))
	}
	metrics.AutosyncPending.Set(float64(p.queue.Count()))
	if p.stateB != nil {
		p.stateB.Publish(events.StateEvent{Name: events.StateAutosync, Data: snap})
		p.stateB.Publish(events.StateEvent{Name: events.StateQueue, Data: p.queue.View(p.views.order())})
		p.publishStacks()
	}
}

// publishStacks pushes the roster alone, so the UI has it as soon as discovery first learns the set.
func (p autosyncPublisher) publishStacks() {
	if p.stateB == nil {
		return
	}
	d := p.deployer.get()
	var updates *updatecheck.Snapshot
	if p.updates != nil {
		updates = p.updates()
	}
	stacks := p.views.effective()
	p.stateB.Publish(events.StateEvent{Name: events.StateStacks, Data: roster.BuildState(stacks, d.CurrentDisabledStacks(), p.auditLog, d.CurrentTrackedFiles(), p.repo, updates).WithHeld(rosterHeld(d.HeldStacks())).WithIcons(p.noIcon).WithPolicies(rosterPolicies(p.views.cfg, stacks))})
}

// rosterPolicies returns each stack's effective rollback policy and self-heal flag over stacks.
func rosterPolicies(cfg *config.Config, stacks []config.Stack) func(string) roster.Policy {
	return func(name string) roster.Policy {
		return roster.Policy{Rollback: string(cfg.EffectiveRollback(stacks, name)), SelfHeal: cfg.SelfHealActive() && cfg.EffectiveSelfHeal(stacks, name)}
	}
}

func rosterHeld(held map[string]deploy.HeldStack) map[string]roster.Held {
	out := make(map[string]roster.Held, len(held))
	for stack, h := range held {
		out[stack] = roster.Held{Since: h.Since, Status: h.Status, Commit: h.Commit, Attempts: h.Attempts, RetryAt: h.RetryAt}
	}
	return out
}
