package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/applink"
	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/deviation"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/git"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/healthwatch"
	"github.com/polandy/skipper-cd/internal/imageref"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/notify"
	"github.com/polandy/skipper-cd/internal/orphans"
	"github.com/polandy/skipper-cd/internal/peers"
	"github.com/polandy/skipper-cd/internal/registry"
	"github.com/polandy/skipper-cd/internal/roster"
	"github.com/polandy/skipper-cd/internal/safego"
	"github.com/polandy/skipper-cd/internal/selfheal"
	"github.com/polandy/skipper-cd/internal/updatecheck"
	"github.com/polandy/skipper-cd/internal/updatenotes"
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

// buildUILayer constructs the UI-only subsystems, starting event IDs above any ID an open tab can have seen (ADR-0039).
func buildUILayer(cfg *config.Config, stateDir string) uiLayer {
	if !*cfg.UIEnabled {
		return uiLayer{}
	}
	l := uiLayer{
		history:     events.NewHistory(stateDir),
		broadcaster: events.NewBroadcaster(),
		stateB:      events.NewStateBroadcaster(),
	}
	l.startEventID = max(l.history.MaxEventID(), time.Now().UnixMilli())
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
	alerter, err := notify.NewHealthAlerter(hw.Targets, nil, 0, cfg.UIURL)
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

// buildUpdateAlerter wires the update message to the rules only, never to a record or a model.
func buildUpdateAlerter(cfg *config.Config, doer notify.Doer) (*notify.UpdateAlerter, error) {
	return notify.NewUpdateAlerter(cfg.Notifications, doer, 0, cfg.UIURL, adviseByRule)
}

// adviseByRule says what the built-in rules know about an update; image is the running reference.
func adviseByRule(stack, service, image, running, target string) (level, line string) {
	repository, _, _ := imageref.Split(image)
	advice := updatenotes.ByRule(updatenotes.Update{
		Stack: stack, Service: service, Image: repository, Running: running, Target: target,
	})
	return advice.Level, advice.Line
}

// buildUpdateCheck constructs the read-only registry update checker (ADR-0054); nil when its interval is 0.
func buildUpdateCheck(ctx context.Context, cfg *config.Config, stateDir string, timeout time.Duration, views stackViews, ref *deployerRef, onChange func(), notes *updateNotes) (*updatecheck.Checker, error) {
	interval := cfg.UpdateCheckInterval()
	if interval <= 0 {
		return nil, nil
	}

	var notifyFn func(updatecheck.Alert)
	if cfg.UpdateCheckNotify() && len(cfg.Notifications) > 0 {
		alerter, err := buildUpdateAlerter(cfg, nil)
		if err != nil {
			return nil, fmt.Errorf("build update alerter: %w", err)
		}
		safego.Go("update-alerter", func() { alerter.Run(ctx) })
		notifyFn = alerter.Fire
	}

	imageSource := notify.DockerImageSource(command.NewShellRunner(timeout))
	include := updateCheckInclude(cfg, views)
	var checker *updatecheck.Checker
	checker = updatecheck.New(updatecheck.Config{
		Interval:  interval,
		Registry:  registry.New(nil, registry.DockerConfigCredentials(registry.DockerConfigPath())),
		Outputter: command.NewShellRunner(timeout),
		Running:   func() map[string]map[string]string { return ref.get().CurrentRunningImages() },
		Pending:   views.discoveryPending,
		Include: func(name string) (bool, error) {
			notes.noteBlind()
			return include(name)
		},
		Candidates: func(stack, service string, tags []string) []string {
			return cfg.UpdateCandidates(views.effective(), stack, service, tags)
		},
		HiddenBy: func(stack, service, tag string) (rule, limit string) {
			return cfg.UpdateHiddenBy(views.effective(), stack, service, tag)
		},
		ReleaseNotes: func(ctx context.Context, runningRef, newTag string) string {
			return notify.ReleaseNotesURL(ctx, imageSource, runningRef, newTag)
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
			notes.afterCheck(ctx, checker.Snapshot(), onChange)
		},
		StatePath: filepath.Join(stateDir, "update-check.yaml"),
	})
	slog.Info("registry update check enabled",
		"interval_seconds", int(interval/time.Second),
		"notify", notifyFn != nil,
	)
	return checker, nil
}

// errStackConfig fails the update check of a stack that is in the repo but could not be read.
var errStackConfig = errors.New("the stack has a configuration error")

// updateCheckInclude decides per stack whether the update check covers it; a config error fails the check, so its records stay.
func updateCheckInclude(cfg *config.Config, views stackViews) func(name string) (bool, error) {
	return func(name string) (bool, error) {
		stacks := views.effective()
		if slices.ContainsFunc(stacks, func(s config.Stack) bool { return s.Name == name }) {
			return cfg.EffectiveUpdateCheck(stacks, name), nil
		}
		// Not deployable: removed, parked or opted out has nothing to report on.
		if !views.misconfigured(name) || !cfg.EffectiveUpdateCheck(cfg.Stacks, name) {
			return false, nil
		}
		return false, errStackConfig
	}
}

// selfHealSink heals on runCtx, while the poll's own ctx stops further heals (ADR-0029).
func selfHealSink(runCtx context.Context, engine *selfheal.Engine) func(context.Context, health.Snapshot) {
	return func(pollCtx context.Context, s health.Snapshot) { engine.Observe(pollCtx, runCtx, s) }
}

const (
	deviationStateFile = "deviation.yaml"
	// deviationHeadlessInterval is the poll pace while only the deviation notification needs it.
	deviationHeadlessInterval = 5 * time.Minute
)

// newDeviationTracker resumes the saved deviations and their gauge; nil while no poll would run the check.
func newDeviationTracker(cfg *config.Config, stateDir string, alwaysPolled bool) *deviation.Tracker {
	polled := *cfg.RuntimeHealthPollIntervalSeconds > 0 && (*cfg.UIEnabled || alwaysPolled || deviationNotified(cfg))
	if !cfg.DeviationCheckEnabled() || !polled {
		return nil
	}
	tracker := deviation.NewTracker(deviation.Load(filepath.Join(stateDir, deviationStateFile)))
	for stack := range tracker.Current() {
		metrics.StackDeviation.WithLabelValues(stack).Set(1)
	}
	return tracker
}

// currentDeviations is the tracker's published set; nil without a tracker.
func currentDeviations(t *deviation.Tracker) map[string]deviation.Deviation {
	if t == nil {
		return nil
	}
	return t.Current()
}

// deviationChecked reports per name of stacks whether it is compared: false without a tracker and for a parked stack.
func deviationChecked(cfg *config.Config, stacks []config.Stack, t *deviation.Tracker) func(string) bool {
	return func(name string) bool {
		i := slices.IndexFunc(stacks, func(s config.Stack) bool { return s.Name == name })
		return t != nil && i >= 0 && cfg.DeviationCheckFor(stacks[i])
	}
}

// deviationSource is what the check reads from the deployer.
type deviationSource interface {
	CurrentBaselines() map[string]deploy.Baseline
	RunningFor() (time.Duration, bool)
}

// deviationCheck is what the deviation sink works on.
type deviationCheck struct {
	cfg       *config.Config
	pending   func() bool // the stack set is not known yet
	stacks    func() []config.Stack
	source    func() deviationSource
	tracker   *deviation.Tracker
	statePath string
	republish func() // nil without a UI
	now       func() time.Time
	alerter   deviationAlerter // nil when nobody is to be told
}

// deviationAlerter tells the notification targets about a change.
type deviationAlerter interface {
	Fire(notify.DeviationAlert)
}

// buildDeviationAlerter returns nil when nobody is to be told about deviations.
func buildDeviationAlerter(cfg *config.Config) (*notify.DeviationAlerter, error) {
	if !deviationNotified(cfg) {
		return nil, nil
	}
	return notify.NewDeviationAlerter(cfg.Notifications, nil, 0, cfg.UIURL)
}

// deviationSink compares each poll with the baselines (ADR-0079); it runs on the poller goroutine only.
func deviationSink(d *deviationCheck) func(context.Context, health.Snapshot) {
	// known holds every stack the tracker may count, published or not.
	known := map[string]bool{}
	for name := range d.tracker.Current() {
		known[name] = true
	}
	return func(_ context.Context, s health.Snapshot) {
		// Forgetting before the first discovery would drop the saved deviations.
		if d.pending() {
			return
		}
		stacks := d.stacks()
		var changes, forgotten []deviation.Change
		keep := func(c deviation.Change, changed bool) {
			if changed {
				changes = append(changes, c)
			}
		}
		source := d.source()
		baselines := source.CurrentBaselines()
		_, busy := source.RunningFor()
		present := map[string]bool{}
		for _, stack := range stacks {
			baseline, recorded := baselines[stack.Name]
			if !d.cfg.DeviationCheckFor(stack) || !recorded {
				continue
			}
			present[stack.Name], known[stack.Name] = true, true
			polled, ok := s.Stacks[stack.Name]
			skip := busy || !ok || polled.Status == health.Unknown
			containers := deviationContainers(polled.Containers)
			if !skip && !deviation.AnyRunning(containers) {
				keep(d.tracker.ObserveStopped(stack.Name, baseline.RecordedAt))
				continue
			}
			items := deviation.Compare(deviationBaseline(baseline), containers, stack.OnDemandContainers)
			keep(d.tracker.Observe(stack.Name, baseline.RecordedAt, items, skip, d.now()))
		}
		for name := range known {
			if !present[name] {
				delete(known, name)
				if c, changed := d.tracker.Forget(name); changed {
					forgotten = append(forgotten, c)
				}
			}
		}
		if len(changes)+len(forgotten) > 0 {
			d.report(changes, forgotten)
		}
	}
}

// report logs, exports, persists and republishes; forgotten stacks were not compared.
func (d *deviationCheck) report(changes, forgotten []deviation.Change) {
	for _, c := range forgotten {
		slog.Info("stack is no longer compared, its deviation is cleared", "stack", c.Stack)
		metrics.StackDeviation.DeleteLabelValues(c.Stack)
	}
	for _, c := range changes {
		if c.Deviation == nil {
			slog.Info("stack runs as deployed again", "stack", c.Stack, "by_apply", c.ByApply)
			metrics.StackDeviation.DeleteLabelValues(c.Stack)
			// After an apply the deploy's own message is the news.
			if !c.ByApply {
				d.tell(notify.DeviationAlert{Stack: c.Stack, Cleared: true})
			}
			continue
		}
		sentences := make([]string, len(c.Deviation.Items))
		for i, item := range c.Deviation.Items {
			sentences[i] = item.Sentence()
		}
		slog.Warn("stack changed on the host", "stack", c.Stack, "differences", strings.Join(sentences, " "))
		metrics.StackDeviation.WithLabelValues(c.Stack).Set(1)
		d.tell(notify.DeviationAlert{Stack: c.Stack, Items: c.Deviation.Items})
	}
	if err := deviation.Save(d.statePath, d.tracker.Current()); err != nil {
		slog.Error("could not save the deviation state", "path", d.statePath, "err", err)
	}
	if d.republish != nil {
		d.republish()
	}
}

func (d *deviationCheck) tell(a notify.DeviationAlert) {
	if d.alerter != nil {
		d.alerter.Fire(a)
	}
}

func deviationBaseline(b deploy.Baseline) deviation.Baseline {
	services := make(map[string]deviation.Service, len(b.Services))
	for name, s := range b.Services {
		services[name] = deviation.Service{
			Image: s.Image, ImageID: s.ImageID, ConfigHash: s.ConfigHash, RestartPolicy: s.RestartPolicy,
			Containers: s.Containers, Exited: s.Exited, Memory: s.Memory, NanoCPUs: s.NanoCPUs, Networks: s.Networks,
		}
	}
	return deviation.Baseline{Partial: b.Partial, Services: services}
}

func deviationContainers(containers []health.Container) []deviation.Container {
	out := make([]deviation.Container, len(containers))
	for i, c := range containers {
		out[i] = deviation.Container{
			Service: c.Service, Name: c.Name, Image: c.Image, ImageID: c.ImageID, ConfigHash: c.ConfigHash,
			State: c.State, RestartPolicy: c.RestartPolicy, Memory: c.Memory, NanoCPUs: c.NanoCPUs, Networks: c.Networks,
		}
	}
	return out
}

// deviationNotified reports whether a target is to be told about deviations.
func deviationNotified(cfg *config.Config) bool {
	return len(cfg.Notifications) > 0 && cfg.DeviationNotify()
}

// notifiesDeviations reports whether the check must poll headless to have something to tell a target.
func notifiesDeviations(cfg *config.Config, check *deviationCheck) bool {
	return check != nil && deviationNotified(cfg)
}

// healthPollConfig wires the poller's inputs and pace; OnSnapshot is the caller's.
func healthPollConfig(cfg *config.Config, views stackViews, stateB *events.Broadcaster[events.StateEvent], alwaysPoll bool, check *deviationCheck) health.Config {
	hpCfg := health.Config{
		Outputter:  command.NewShellRunner(time.Duration(cfg.CommandTimeoutSeconds) * time.Second),
		Stacks:     func() []health.StackRef { return health.StackRefs(cfg, views.effective()) },
		Interval:   time.Duration(*cfg.RuntimeHealthPollIntervalSeconds) * time.Second,
		AlwaysPoll: alwaysPoll,
		// Without a UI nobody subscribes; a nil func would poll on every tick.
		HasSubscribers: func() bool { return false },
	}
	if stateB != nil {
		hpCfg.Publish = func(s health.Snapshot) { stateB.Publish(events.StateEvent{Name: events.StateHealth, Data: s}) }
		hpCfg.HasSubscribers = stateB.HasSubscribers
	}
	if notifiesDeviations(cfg, check) {
		hpCfg.HeadlessInterval = deviationHeadlessInterval
	}
	return hpCfg
}

// healthLayer bundles the health poller and the detectors on its cadence; detectors are nil while the UI is off.
type healthLayer struct {
	poller   *health.Poller
	orphans  *orphans.Detector
	appLinks *applink.Detector
}

// buildHealthLayer constructs the health poller: subscriber-gated for the UI, AlwaysPoll for self-heal/watchdog, headless-paced for deviations.
func buildHealthLayer(runCtx context.Context, cfg *config.Config, views stackViews, stateB *events.Broadcaster[events.StateEvent], selfHealEngine *selfheal.Engine, healthWatcher *healthwatch.Watcher, check *deviationCheck) healthLayer {
	selfHealActive := selfHealEngine != nil
	hasConsumer := *cfg.UIEnabled || selfHealActive || healthWatcher != nil || notifiesDeviations(cfg, check)
	interval := *cfg.RuntimeHealthPollIntervalSeconds
	if interval <= 0 || !hasConsumer {
		return healthLayer{}
	}
	var hl healthLayer
	healthTimeout := time.Duration(cfg.CommandTimeoutSeconds) * time.Second
	hpCfg := healthPollConfig(cfg, views, stateB, selfHealActive || healthWatcher != nil, check)
	var snapshotSinks []func(context.Context, health.Snapshot)
	if selfHealEngine != nil {
		snapshotSinks = append(snapshotSinks, selfHealSink(runCtx, selfHealEngine))
	}
	if healthWatcher != nil {
		snapshotSinks = append(snapshotSinks, func(_ context.Context, s health.Snapshot) { healthWatcher.Observe(s) })
	}
	if check != nil {
		snapshotSinks = append(snapshotSinks, deviationSink(check))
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
	slog.Info("stack health polling enabled", "interval_seconds", interval, "self_heal", selfHealActive, "health_watch", healthWatcher != nil, "deviation_check", check != nil)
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
	notes    *updateNotes                 // nil with the update check off

	deviations *deviation.Tracker // nil while the check is off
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
	p.stateB.Publish(events.StateEvent{Name: events.StateStacks, Data: roster.BuildState(stacks, d.CurrentDisabledStacks(), p.auditLog, d.CurrentTrackedFiles(), p.repo, updates, p.notes.summary()).WithFailing(d.StandingFailures()).WithHeld(rosterHeld(d.HeldStacks())).WithPending(rosterPending(d.CurrentPending())).WithIcons(p.noIcon).WithPolicies(rosterPolicies(p.views.cfg, stacks)).WithDeviationCheck(deviationChecked(p.views.cfg, stacks, p.deviations)).WithDeviations(currentDeviations(p.deviations))})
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

// rosterPending drops the diff and file lists, which would ride every stacks event.
func rosterPending(pending map[string]deploy.PendingChange) map[string]roster.PendingRef {
	out := make(map[string]roster.PendingRef, len(pending))
	for stack, p := range pending {
		out[stack] = roster.PendingRef{Kind: p.Kind, Commit: p.Commit, Since: p.Since, ImageChanges: p.ImageChanges}
	}
	return out
}
