// skipper-cd deploys changed Docker Compose stacks on a Git push.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/git"
	"github.com/polandy/skipper-cd/internal/notify"
	"github.com/polandy/skipper-cd/internal/peers"
	"github.com/polandy/skipper-cd/internal/prettylog"
	"github.com/polandy/skipper-cd/internal/reconcile"
	"github.com/polandy/skipper-cd/internal/redact"
	"github.com/polandy/skipper-cd/internal/roster"
	"github.com/polandy/skipper-cd/internal/safego"
	"github.com/polandy/skipper-cd/internal/ui"
	"github.com/polandy/skipper-cd/internal/updatecheck"
)

// readHeaderTimeout guards against slowloris-style connections.
const readHeaderTimeout = 10 * time.Second

// readTimeout covers a whole request body; no WriteTimeout, which would cut SSE streams.
const readTimeout = 30 * time.Second

const idleTimeout = 2 * time.Minute

const shutdownTimeout = 10 * time.Second

// peerPollTimeout keeps one hung peer from stalling the fan-in poll loop.
const peerPollTimeout = 10 * time.Second

// Build identity for GET /api/version, injected via -ldflags; empty commit falls back to Go build info.
var (
	version = "dev"
	commit  = ""
	branch  = ""
)

const commitLen = 12

// resolveCommit prefers the -ldflags commit, else the VCS revision from build info ("-dirty" if uncommitted).
func resolveCommit(injected string, info *debug.BuildInfo, ok bool) string {
	if injected != "" {
		return short(injected)
	}
	if !ok || info == nil {
		return ""
	}
	var rev string
	var dirty bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return ""
	}
	rev = short(rev)
	if dirty {
		rev += "-dirty"
	}
	return rev
}

// short truncates a SHA to commitLen, keeping a trailing marker such as "-dirty".
func short(sha string) string {
	hexPart, rest, hasRest := strings.Cut(sha, "-")
	if len(hexPart) > commitLen {
		hexPart = hexPart[:commitLen]
	}
	if hasRest {
		return hexPart + "-" + rest
	}
	return hexPart
}

//nolint:funlen // R-01
func main() {
	configPath := flag.String("config", "/etc/skipper/skipper.yml", "path to the skipper.yml config file")
	validate := flag.Bool("validate", false, "validate the config file (and the discovered stack set, when the repo clone exists) and exit: 0 = valid, 1 = invalid")
	flag.Parse()

	if *validate {
		os.Exit(validateConfigFile(*configPath, os.Stdout))
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("failed to load config", "path", *configPath, "err", err)
		os.Exit(1)
	}
	secrets := redact.New()
	logRing, sink := setupLogging(cfg, os.Stderr, secrets)

	timeout := time.Duration(cfg.CommandTimeoutSeconds) * time.Second

	slog.Info("skipper-cd starting",
		"stacks", len(cfg.Stacks),
		"stack_discovery", cfg.StackDiscovery,
		"webhook_port", cfg.Port,
		"metrics_port", cfg.MetricsPort,
		"branch", cfg.Branch,
		"command_timeout", timeout,
	)

	// Discovery mode only learns the stack set after the first sync, so PostRunHook calls this again.
	var rosterOnce sync.Once
	logRosterOnce := func(stacks []config.Stack, disabled []string) {
		rosterOnce.Do(func() { logStackRoster(stacks, disabled) })
	}
	if !cfg.StackDiscovery {
		logRosterOnce(cfg.Stacks, nil)
	}

	notifyCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Ends on a signal or a server failure; stop() would also unregister the handler for the drain.
	signalCtx, endServing := context.WithCancel(notifyCtx)
	defer endServing()
	var loops bgLoops      // the signalCtx-bound loops and the notifier, joined at shutdown
	var healthLoop bgLoops // joined by the drain: its tick may be running a self-heal

	repoSync := git.NewRepoSync(cfg.RepoURL, cfg.RepoDir, cfg.Branch, timeout, sink)
	repoReader := git.NewRepoReader(repoSync.RepoDir(), timeout, sink)
	stateDir := cfg.StateDir
	// Derived from repo_url so credentials in it never reach the UI.
	repo := roster.RepoRef{Dir: repoSync.RepoDir(), WebURL: cfg.EffectiveRepoWebURL()}

	// Collaborators built before deploy.New resolve the deployer through ref at call time.
	ref := &deployerRef{}
	views := stackViews{cfg: cfg, deployer: ref}

	uiw := buildUILayer(cfg, stateDir)

	// Recorded even with the UI off so the audit trail stays complete (ADR-0033).
	auditLog := audit.NewLog(stateDir)

	// Config is validated in Load, so an error here is a programming bug.
	notifier, err := notify.New(cfg.Notifications, nil, 0, cfg.UIURL)
	if err != nil {
		slog.Error("failed to build notifier", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer: stop() is the only pending defer and merely unregisters the signal handler; nothing is serving yet
	}
	var notifierSink func(events.DeployEvent)
	if notifier.Enabled() {
		notifier.UseImageSource(notify.DockerImageSource(command.NewShellRunner(timeout)))
		notifierSink = notifier.Notify
		slog.Info("notifications enabled", "targets", len(cfg.Notifications))
	}
	stopNotifier := startNotifier(&loops, notifier)

	// Webhook, autosync, startup, reconcile and self-heal runs end on this context, cancelled when shutdown outwaits runDrainTimeout.
	runCtx, cancelRuns := context.WithCancel(context.Background())
	defer cancelRuns()

	syncAlerter, err := notify.NewSyncAlerter(cfg.Notifications, nil, 0)
	if err != nil {
		slog.Error("failed to build sync alerter", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer: as above — only stop() is pending, nothing is serving yet
	}
	if syncAlerter.Enabled() {
		loops.Go("sync-alerter", func() { syncAlerter.Run(signalCtx) })
	}

	selfHealEngine := buildSelfHeal(cfg, views, ref)

	healthWatcher, err := buildHealthWatch(signalCtx, cfg, stateDir, uiw.stateB)
	if err != nil {
		slog.Error("failed to build health alerter", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer: as above — only stop() is pending, nothing is serving yet
	}

	deviations := newDeviationTracker(cfg, stateDir, selfHealEngine != nil || healthWatcher != nil)

	tally := newRunTally()
	eventSink := buildEventFanout(
		tally.observe,
		recordThenPublish(auditLog.Record, uiw.deploySink()),
		notifierSink,
		selfHealResetSink(selfHealEngine),
		healthWatchSink(healthWatcher),
	)

	// Autosync is active regardless of the UI so config-as-code pauses apply.
	autosyncCtrl := autosync.NewController(cfg.Autosync, stackAutosyncConfig(cfg))
	autosyncQueue := autosync.NewQueue()
	// The checker and publisher reference each other, so the accessor closes over a variable set below.
	var updChecker *updatecheck.Checker
	icons := newIconResolver(cfg, views.effective)
	// Set in the literal: publishStacks is bound as a method value, which copies the publisher.
	notes := buildUpdateNotes(cfg, stateDir, timeout, views, ref)
	asPublisher := autosyncPublisher{
		notes:      notes,
		deviations: deviations,
		noIcon:     icons.noIcon,
		ctrl:       autosyncCtrl,
		queue:      autosyncQueue,
		stateB:     uiw.stateB,
		views:      views,
		deployer:   ref,
		auditLog:   auditLog,
		repo:       repo,
		updates: func() *updatecheck.Snapshot {
			if updChecker == nil {
				return nil
			}
			return updChecker.Snapshot()
		},
	}
	notes.startReader(signalCtx, &loops, asPublisher.publishStacks)
	var check *deviationCheck
	if deviations != nil {
		check = &deviationCheck{
			cfg:       cfg,
			pending:   views.discoveryPending,
			stacks:    views.effective,
			source:    func() deviationSource { return ref.get() },
			tracker:   deviations,
			statePath: filepath.Join(stateDir, deviationStateFile),
			now:       time.Now,
		}
		if uiw.enabled() {
			check.republish = asPublisher.publishStacks
		}
		alerter, err := buildDeviationAlerter(cfg)
		if err != nil {
			slog.Error("failed to build deviation alerter", "err", err)
			os.Exit(1) //nolint:gocritic // exitAfterDefer: as above — only stop() is pending, nothing is serving yet
		}
		if alerter != nil {
			check.alerter = alerter
			loops.Go("deviation-alerter", func() { alerter.Run(signalCtx) })
		}
	}
	hl := buildHealthLayer(runCtx, cfg, views, uiw.stateB, selfHealEngine, healthWatcher, check)
	updChecker, err = buildUpdateCheck(signalCtx, cfg, stateDir, timeout, views, ref, asPublisher.publishStacks, notes)
	if err != nil {
		slog.Error("failed to build update checker", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer: as above — only stop() is pending, nothing is serving yet
	}
	deployer := newDeployer(ref, deploy.Config{
		Runner:           command.NewShellRunnerWithSink(timeout, sink),
		Secrets:          secrets,
		Outputter:        command.NewShellRunner(timeout),
		CommitReader:     repoReader,
		Syncer:           repoSync,
		ProjectDirSyncer: buildProjectDirSyncer(cfg, repoSync.RepoDir(), timeout, sink),
		RepoDir:          repoSync.RepoDir(),
		StateDir:         stateDir,
		ShutdownCtx:      signalCtx,
		EventSink:        eventSink,
		StartEventID:     uiw.startEventID,
		Autosync:         autosyncCtrl,
		Queue:            autosyncQueue,
		// Read before the fanout records this success, so it names the outcome the retry supersedes.
		LastOutcome: func(stack string) (events.Status, int64, bool) {
			recs := auditLog.Stack(stack, 1)
			if len(recs) == 0 {
				return "", 0, false
			}
			id := recs[0].ID
			// An evicted event is no jump target.
			if uiw.history == nil {
				id = 0
			} else if _, ok := uiw.history.EventByID(id); !ok {
				id = 0
			}
			return recs[0].Status, id, true
		},
		PostRunHook: func() {
			logRunSummary(tally.flush())
			logRosterOnce(views.effective(), ref.get().CurrentDisabledStacks())
			asPublisher.publish()
			if hl.poller != nil {
				hl.poller.Poll() // refresh health right after a deploy run
			}
			// Re-check after a run that changed what runs, so an applied update's marker clears now (ADR-0054).
			if updChecker != nil {
				loops.Go("update-check-nudge", func() { updChecker.RunOnceIfChanged(signalCtx) })
			}
		},
		// Flushes the run's digest of successes; fires on aborted runs too.
		RunEndHook:     notifier.EndRun,
		SyncSink:       syncAlerter.Observe,
		StackSetSink:   asPublisher.publishStacks,
		RunPlanSink:    uiw.runPlanSink,
		HookRunSink:    uiw.hookRunSink,
		RolloutRunSink: uiw.rolloutRunSink,
	}, cfg, auditLog)

	// Started only now: a snapshot may trigger a self-heal through the deployer.
	if hl.poller != nil {
		healthLoop.Go("health-poller", func() { hl.poller.Run(signalCtx) })
	}
	if updChecker != nil {
		loops.Go("update-check", func() { updChecker.Run(signalCtx) })
	}
	asPublisher.publish() // initialize the gauges

	// Catch changes made while skipper-cd was not running.
	safego.Go("startup-sync", func() { deployer.SyncAndDeployAll(runCtx, cfg) })

	// Reconcile covers missed webhooks and must run headless (ADR-0028).
	if interval := *cfg.ReconcileIntervalSeconds; interval > 0 {
		loop := reconcile.New(time.Duration(interval)*time.Second, deployReconciler{deployer, cfg})
		loops.Go("reconcile", func() { loop.Run(signalCtx, runCtx) })
		slog.Info("periodic reconcile enabled", "interval_seconds", interval)
	}

	if uiw.peerRegistry != nil {
		stateB := uiw.stateB
		loop := peers.NewLoop(uiw.peerRegistry,
			time.Duration(*cfg.RuntimeHealthPollIntervalSeconds)*time.Second,
			func(s peers.State) { stateB.Publish(events.StateEvent{Name: events.StatePeers, Data: s}) })
		loops.Go("peers-fanin", func() { loop.Run(signalCtx) })
		slog.Info("multi-host fan-in enabled", "peers", len(cfg.Peers), "poll_interval_seconds", int(loop.Interval()/time.Second))
	}

	as := &autosyncDeps{
		ctrl:    autosyncCtrl,
		queue:   autosyncQueue,
		stateB:  uiw.stateB,
		order:   views.order,
		publish: asPublisher.publish,
		trigger: newRunTrigger(signalCtx, func() { deployer.SyncAndDeployAll(runCtx, cfg) }).fire,
	}

	bi, ok := debug.ReadBuildInfo()
	build := ui.BuildInfo{
		Version: version,
		Branch:  branch,
		Commit:  resolveCommit(commit, bi, ok),
	}

	// Buffered for both servers so a late failure never blocks during shutdown.
	serverFail := make(chan error, 2)
	metricsServer := startServer("metrics", cfg.MetricsAddr(), metricsMux(), serverFail)
	webhookServer := startServer("webhook", cfg.ListenAddr(), webhookHandler(webhookDeps{
		runCtx:          runCtx,
		serveCtx:        signalCtx,
		icons:           icons,
		cfg:             cfg,
		stacks:          views.effective,
		deployer:        deployer,
		healthPoller:    hl.poller,
		healthWatcher:   healthWatcher,
		orphanDetector:  hl.orphans,
		appLinkDetector: hl.appLinks,
		peerRegistry:    uiw.peerRegistry,
		broadcaster:     uiw.broadcaster,
		history:         uiw.history,
		commits:         repoReader,
		auditLog:        auditLog,
		logRing:         logRing,
		autosync:        as,
		build:           build,
		repo:            repo,
		updates:         asPublisher.updates,
		notes:           notes,
		deviations:      deviations,
	}), serverFail)

	// On a signal or a server failure, stop serving, then let an in-flight deploy finish.
	failed := false
	select {
	case <-signalCtx.Done():
		slog.Info("shutdown signal received")
	case err := <-serverFail:
		slog.Error("shutting down after a server error", "err", err)
		failed = true
	}
	endServing() // the drain joins loops that only this context stops

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := webhookServer.Shutdown(shutdownCtx); err != nil {
		slog.Warn("webhook server shutdown", "err", err)
	}

	slog.Info("waiting for in-flight deploy to finish")
	drainRuns(idleAfter(&healthLoop, deployer.WaitIdle), cancelRuns, time.After(runDrainTimeout), stopNotifier)

	// Metrics shut down last, on their own deadline, so scrapes during the drain still answer.
	metricsCtx, cancelMetrics := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelMetrics()
	if err := metricsServer.Shutdown(metricsCtx); err != nil {
		slog.Warn("metrics server shutdown", "err", err)
	}

	// Joining the loops reaps their in-flight commands so no `docker` child outlives skipper.
	loopsCtx, cancelLoops := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelLoops()
	if err := loops.Wait(loopsCtx); err != nil {
		slog.Warn("background loops did not stop in time", "err", err)
	}
	slog.Info("skipper-cd stopped")
	if failed {
		os.Exit(1)
	}
}

// newLogHandler returns the handler for log_format; the level is fixed at Info (ADR-0042).
func newLogHandler(format string, w io.Writer) slog.Handler {
	switch format {
	case config.LogFormatJSON:
		return slog.NewJSONHandler(w, nil)
	case config.LogFormatText:
		return slog.NewTextHandler(w, nil)
	default:
		return prettylog.New(w)
	}
}

// autosyncDeps bundles the autosync wiring the UI handlers need.
type autosyncDeps struct {
	ctrl    *autosync.Controller
	queue   *autosync.Queue
	stateB  *events.Broadcaster[events.StateEvent]
	order   func() []string
	publish func() // publish snapshots + refresh gauges
	trigger func() // start a deploy run (drains the queue)
}

// stackAutosyncConfig maps each configured stack to its autosync value (nil = inherit global).
func stackAutosyncConfig(cfg *config.Config) map[string]*bool {
	m := make(map[string]*bool, len(cfg.Stacks))
	for _, s := range cfg.Stacks {
		m[s.Name] = s.Autosync
	}
	return m
}

// stackProjectDir returns the compose project directory matching a running project's working_dir label.
func stackProjectDir(cfg *config.Config, s config.Stack) string {
	if s.ProjectDirectory != "" {
		return s.ProjectDirectory
	}
	return filepath.Join(cfg.StacksBaseDir, s.Name)
}

func boolToFloat(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// startServer binds synchronously and reports a listen failure on the buffered fail, never via os.Exit.
func startServer(name, addr string, h http.Handler, fail chan<- error) *http.Server {
	srv := &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		IdleTimeout:       idleTimeout,
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fail <- fmt.Errorf("%s server: %w", name, err)
		return srv
	}
	slog.Info(name+" server listening", "addr", srv.Addr)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fail <- fmt.Errorf("%s server: %w", name, err)
		}
	}()
	return srv
}

// newDeployer builds the deployer, registers it in ref and restores what stood before the restart.
func newDeployer(ref *deployerRef, wiring deploy.Config, cfg *config.Config, auditLog *audit.Log) *deploy.Deployer {
	deployer := deploy.New(wiring)
	ref.set(deployer) // first: the seed publishes a snapshot, which reads through ref
	seedStandingFailures(deployer, cfg, auditLog)
	return deployer
}

// seedStandingFailures restores a failed rebuild, which a backing-off or failed-units run would not report again (ADR-0027).
func seedStandingFailures(deployer *deploy.Deployer, cfg *config.Config, auditLog *audit.Log) {
	if !cfg.NixOSRebuild.IsEnabled() {
		return
	}
	// Every failure since the last success: failed units outlive a later plain failure.
	for _, record := range auditLog.Stack(deploy.NixosStateKey, 0) {
		if record.Status == events.StatusSuccess {
			return
		}
		if record.Status == events.StatusFailed {
			deployer.SeedNixOSFailure(record.Error)
		}
	}
}
