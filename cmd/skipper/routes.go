package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/polandy/skipper-cd/internal/applink"
	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/commitstatus"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/containerlogs"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/deviation"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/healthwatch"
	"github.com/polandy/skipper-cd/internal/icons"
	"github.com/polandy/skipper-cd/internal/logbuf"
	"github.com/polandy/skipper-cd/internal/orphans"
	"github.com/polandy/skipper-cd/internal/peers"
	"github.com/polandy/skipper-cd/internal/roster"
	"github.com/polandy/skipper-cd/internal/ui"
	"github.com/polandy/skipper-cd/internal/updatecheck"
	"github.com/polandy/skipper-cd/internal/webhook"
	"github.com/polandy/skipper-cd/internal/whatsnew"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func metricsMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	return mux
}

// webhookDeps bundles everything the webhook + UI mux wires together.
type webhookDeps struct {
	icons           *iconResolver
	runCtx          context.Context
	serveCtx        context.Context // ends when the servers stop serving
	cfg             *config.Config
	stacks          func() []config.Stack
	deployer        *deploy.Deployer
	healthPoller    *health.Poller
	healthWatcher   *healthwatch.Watcher
	orphanDetector  *orphans.Detector
	appLinkDetector *applink.Detector
	peerRegistry    *peers.Registry
	broadcaster     *events.Broadcaster[events.DeployEvent]
	history         *events.History
	commits         commitGraph
	auditLog        *audit.Log
	logRing         *logbuf.Log
	autosync        *autosyncDeps
	build           ui.BuildInfo
	repo            roster.RepoRef
	updates         func() *updatecheck.Snapshot
	deviations      *deviation.Tracker
	notes           *updateNotes // nil with the update check off
}

// deployReconciler adapts the deployer to reconcile.Reconciler, keeping that package free of deploy/config.
type deployReconciler struct {
	deployer *deploy.Deployer
	cfg      *config.Config
}

func (r deployReconciler) Reconcile(ctx context.Context) bool {
	return r.deployer.TrySyncAndDeployAll(ctx, r.cfg)
}

// containerLogResolver adapts the deployer (compose invocation) and health poller (service names) to containerlogs.Resolver.
type containerLogResolver struct {
	cfg      *config.Config
	deployer *deploy.Deployer
	health   *health.Poller
}

func (r containerLogResolver) Resolve(stack string) (containerlogs.Invocation, []string, bool, error) {
	dir, env, args, ok, err := r.deployer.LogComposeInvocation(r.cfg, stack)
	if err != nil || !ok {
		return containerlogs.Invocation{}, nil, ok, err
	}
	return containerlogs.Invocation{Dir: dir, Env: env, Args: args}, servicesOf(r.health.Current(), stack), true, nil
}

// servicesOf returns the services the health snapshot reports for a stack, or nil.
func servicesOf(snap health.Snapshot, stack string) []string {
	sh, ok := snap.Stacks[stack]
	if !ok {
		return nil
	}
	names := make([]string, 0, len(sh.Services))
	for _, s := range sh.Services {
		names = append(names, s.Name)
	}
	return names
}

// healerFunc adapts a plain function to selfheal.Healer.
type healerFunc func(ctx context.Context, stack string, drift []events.DriftedService) (bool, error)

func (f healerFunc) Heal(ctx context.Context, stack string, drift []events.DriftedService) (bool, error) {
	return f(ctx, stack, drift)
}

// webhookHandler builds the main-port handler: the core endpoints always, the UI routes when enabled.
func webhookHandler(d webhookDeps) http.Handler {
	core := http.NewServeMux()
	registerCoreRoutes(d.runCtx, core, d.cfg, d.deployer)

	var mux *http.ServeMux
	if d.broadcaster != nil {
		mux = http.NewServeMux()
		snap := stateSnapshot{
			cfg:             d.cfg,
			stacks:          d.stacks,
			deployer:        d.deployer,
			healthPoller:    d.healthPoller,
			healthWatcher:   d.healthWatcher,
			orphanDetector:  d.orphanDetector,
			appLinkDetector: d.appLinkDetector,
			peers:           d.peerRegistry,
			auditLog:        d.auditLog,
			autosync:        d.autosync,
			repo:            d.repo,
			noIcon:          d.icons.noIcon,
			updates:         d.updates,
			notes:           d.notes,
			deviations:      d.deviations,
		}
		registerAppRoutes(mux, d.cfg, d.build)
		registerEventRoutes(mux, d.broadcaster, d.history, d.auditLog, d.logRing, snap)
		registerUpdateNotesRoute(mux, d.notes)
		registerIconRoutes(mux, d.icons)
		registerAutosyncRoutes(mux, d.autosync)
		registerRetryRoute(mux, d.deployer, d.autosync.trigger)
		registerContainerLogRoutes(d.serveCtx, mux, d.cfg, d.deployer, d.healthPoller)
		registerCommitRoute(mux, d.commitStatus().lookup)
	}
	return mainHandler(core, mux, d.cfg.AllowedHosts)
}

// mainHandler serves core on any Host and app only on an allowed one (ADR-0067), all with security headers.
func mainHandler(core, app *http.ServeMux, allowedHosts []string) http.Handler {
	if app != nil {
		core.Handle("/", ui.RequireAllowedHost(allowedHosts, app))
	}
	return ui.SecurityHeaders(core)
}

// registerCoreRoutes wires the push webhook and the health probe.
func registerCoreRoutes(runCtx context.Context, mux *http.ServeMux, cfg *config.Config, deployer *deploy.Deployer) {
	mux.HandleFunc("POST /webhook", webhook.Handler(runCtx, cfg, deployer))
	mux.HandleFunc("GET /healthz", healthzHandler(deployer, deployHangLimit(cfg)))
}

// registerAppRoutes wires the static app shell, the version endpoint and the release text.
func registerAppRoutes(mux *http.ServeMux, cfg *config.Config, build ui.BuildInfo) {
	news := ui.NewWhatsNew(whatsnew.Text, build)
	mux.Handle("GET /{$}", ui.IndexHandler(cfg.UITheme, cfg.UIThemeSwitcher, news))
	mux.Handle("GET /api/whatsnew", news.Handler())
	mux.Handle("GET /manifest.webmanifest", ui.ManifestHandler(cfg.UITheme))
	mux.Handle("GET /sw.js", ui.ServiceWorkerHandler(build))
	for _, name := range append(ui.Scripts(), "app-prepaint") {
		mux.Handle("GET /"+name+".js", ui.ScriptHandler(name))
	}
	mux.Handle("GET /app.css", ui.AppCSSHandler())
	mux.Handle("GET /icons/", ui.IconsHandler())
	mux.Handle("GET /fonts/", ui.FontsHandler())
	mux.Handle("GET /api/version", ui.VersionHandler(build))
}

// maxSSEStreams caps open /api/events and /api/logs streams each.
const maxSSEStreams = 64

// registerEventRoutes wires the SSE stream plus the diff, audit and log endpoints.
func registerEventRoutes(mux *http.ServeMux, broadcaster *events.Broadcaster[events.DeployEvent], history *events.History, auditLog *audit.Log, logRing *logbuf.Log, snap stateSnapshot) {
	mux.Handle("GET /api/events", ui.LimitConcurrent(maxSSEStreams, ui.SSEHandler(broadcaster, snap.autosync.stateB, history, snap.collect)))
	mux.Handle("GET /api/v1/snapshot", ui.SnapshotHandler(snap.collect))
	mux.Handle("GET /api/events/{id}/diffs", ui.DiffHandler(history))
	mux.Handle("GET /api/v1/deploys", ui.DeploysHandler(history))
	mux.Handle("GET /api/v1/deploys/{id}", ui.DeployHandler(history))
	mux.Handle("/api/v1/stacks/{stack}/pending", ui.PendingHandler(func(stack string) (any, bool) {
		p, ok := snap.deployer.CurrentPending()[stack]
		return p, ok
	}))
	// The /v1 alias is the versioned contract the multi-host fan-in polls (ADR-0039).
	auditH := ui.AuditHandler(auditLog)
	mux.Handle("GET /api/audit", auditH)
	mux.Handle("GET /api/v1/audit", auditH)
	mux.Handle("GET /api/logs", ui.LimitConcurrent(maxSSEStreams, ui.LogsSSEHandler(logRing)))
	mux.Handle("GET /api/v1/logs", ui.LogsHandler(logRing))
	registerPeerRoutes(mux, snap.peers)
}

// registerPeerRoutes wires the multi-host fan-in proxies (ADR-0048); a no-op when reg is nil.
func registerPeerRoutes(mux *http.ServeMux, reg *peers.Registry) {
	if reg == nil {
		return
	}
	mux.Handle("GET /api/peers", ui.PeersHandler(func() any { return reg.Hosts() }))
	mux.Handle("GET /api/peers/{name}/events/{id}/diffs",
		peerDiffsHandler(reg.PeerDiffsURL))
	mux.Handle("GET /api/peers/{name}/container-logs/{stack}", peerLogsHandler(reg.PeerContainerLogsURL))
}

// peerDiffsHandler is the peer diffs proxy.
func peerDiffsHandler(resolve func(name string, id int64) (string, bool)) http.Handler {
	return ui.PeerDiffsHandler(resolve, &http.Client{Timeout: peerPollTimeout, CheckRedirect: refusePeerRedirect})
}

// refusePeerRedirect keeps a proxied request on the configured peer; the handlers answer 502.
func refusePeerRedirect(*http.Request, []*http.Request) error {
	return errors.New("peer answered with a redirect")
}

// maxPeerLogStreams caps open peer container-log proxies, each holding an upstream connection.
const maxPeerLogStreams = 16

// peerLogsHandler is the peer logs proxy behind the stream cap.
func peerLogsHandler(resolve func(name, stack string) (string, bool)) http.Handler {
	// No timeout: the SSE follow is open-ended and ends with the client's request context.
	return ui.LimitConcurrent(maxPeerLogStreams, ui.PeerContainerLogsHandler(resolve, &http.Client{CheckRedirect: refusePeerRedirect}))
}

// registerIconRoutes wires per-stack icon resolution and the cache-refresh hook.
func registerIconRoutes(mux *http.ServeMux, ic *iconResolver) {
	mux.Handle("GET /api/icons/{stack}", icons.Handler(ic.svc, ic.locate))
	mux.Handle("POST /api/icons/refresh", ui.RequireSameOrigin(icons.RefreshHandler(ic.svc)))
}

// iconResolver is the one icon service the routes and the stacks snapshot share.
type iconResolver struct {
	svc    *icons.Service
	locate icons.StackLocator
}

func newIconResolver(cfg *config.Config, stacks func() []config.Stack) *iconResolver {
	iconTimeout := time.Duration(cfg.CommandTimeoutSeconds) * time.Second
	return &iconResolver{
		svc:    icons.New(cfg.Icons.CacheDir, icons.NewHTTPFetcher(cfg.Icons.SourceURL, &http.Client{Timeout: iconTimeout})),
		locate: icons.NewStackLocator(cfg, stacks),
	}
}

// noIcon reports a stack known to have no icon; unknown stacks and a nil resolver say false.
func (ic *iconResolver) noIcon(name string) bool {
	if ic == nil {
		return false
	}
	req, ok := ic.locate(name)
	return ok && ic.svc.Lacks(req)
}

// registerAutosyncRoutes wires the autosync toggle and the deploy-queue view.
func registerAutosyncRoutes(mux *http.ServeMux, as *autosyncDeps) {
	// The guard passes GET through untouched; only the POST override is gated.
	autosyncH := ui.RequireSameOrigin(ui.AutosyncHandler(as.ctrl, as.order, as.publish, as.trigger))
	mux.Handle("GET /api/autosync", autosyncH)
	mux.Handle("POST /api/autosync", autosyncH)
	mux.Handle("GET /api/queue", ui.QueueHandler(as.queue, as.order))
}

// registerRetryRoute wires the operator retry of a held change (ADR-0062).
func registerRetryRoute(mux *http.ServeMux, deployer *deploy.Deployer, trigger func()) {
	mux.Handle("POST /api/stacks/{stack}/retry", ui.RequireSameOrigin(ui.RetryHandler(deployer.RequestRetry, trigger)))
}

// maxCommitLookups caps concurrent commit lookups, each of which runs git a few times.
const maxCommitLookups = 4

// registerCommitRoute wires the "is this commit live" lookup.
func registerCommitRoute(mux *http.ServeMux, lookup func(context.Context, string) (commitstatus.Status, error)) {
	mux.Handle("GET /api/v1/commits/{sha}", ui.LimitCommitLookups(maxCommitLookups, ui.CommitHandler(lookup)))
}

// commitStatus builds the lookup's reader; each read refreshes stale health for the next one.
func (d webhookDeps) commitStatus() commitStatusReader {
	return commitStatusReader{cfg: d.cfg, stacks: d.stacks, graph: d.commits, deployer: d.deployer, queue: d.autosync.queue, auditLog: d.auditLog, history: d.history,
		health: func() health.Snapshot {
			if d.healthPoller == nil {
				return health.Snapshot{}
			}
			return d.healthPoller.Replay()
		}}
}

// endingWith also cancels each request's context when ctx ends, which Server.Shutdown alone does not.
func endingWith(ctx context.Context, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCtx, cancel := context.WithCancel(r.Context())
		defer cancel()
		defer context.AfterFunc(ctx, cancel)()
		h.ServeHTTP(w, r.WithContext(reqCtx))
	})
}

// registerContainerLogRoutes wires the live container-log stream (ADR-0037); skipped without a health poller.
func registerContainerLogRoutes(serveCtx context.Context, mux *http.ServeMux, cfg *config.Config, deployer *deploy.Deployer, hp *health.Poller) {
	if hp == nil {
		return
	}
	h := containerlogs.Handler(containerlogs.ExecStreamer{}, containerLogResolver{cfg: cfg, deployer: deployer, health: hp})
	mux.Handle("GET /api/container-logs/{stack}", endingWith(serveCtx, h))
}

// stateSnapshot gathers the initial SSE state burst a newly connected client receives.
type stateSnapshot struct {
	cfg             *config.Config
	stacks          func() []config.Stack
	deployer        *deploy.Deployer
	healthPoller    *health.Poller
	healthWatcher   *healthwatch.Watcher
	orphanDetector  *orphans.Detector
	appLinkDetector *applink.Detector
	peers           *peers.Registry
	auditLog        *audit.Log
	autosync        *autosyncDeps
	repo            roster.RepoRef         // clone dir for repo-relative paths, forge URL for commit links
	noIcon          func(name string) bool // stacks known to have no icon; nil flags none
	// updates returns the latest update check (ADR-0054); nil means none ran or it is disabled.
	updates    func() *updatecheck.Snapshot
	deviations *deviation.Tracker
	notes      *updateNotes // nil with the update check off
}

// currentUpdates tolerates a missing accessor and a checker with no completed run.
func (s stateSnapshot) currentUpdates() *updatecheck.Snapshot {
	if s.updates == nil {
		return nil
	}
	return s.updates()
}

// healthEvent replays the cached health; refreshing a stale one also refreshes orphans and app links.
func (s stateSnapshot) healthEvent() events.StateEvent {
	return events.StateEvent{Name: events.StateHealth, Data: s.healthPoller.Replay()}
}

// collect returns the current state events, refreshing stale health data first.
func (s stateSnapshot) collect() []events.StateEvent {
	as := s.autosync
	stacks := s.stacks()
	state := []events.StateEvent{
		{Name: events.StateAutosync, Data: as.ctrl.Snapshot(as.order())},
		{Name: events.StateQueue, Data: as.queue.View(as.order())},
		{Name: events.StateUpcoming, Data: s.deployer.CurrentRunPlan()},
		{Name: events.StateHookRun, Data: s.deployer.CurrentHookRun()},
		{Name: events.StateRolloutRun, Data: s.deployer.CurrentRolloutRun()},
		{Name: events.StateStacks, Data: roster.BuildState(stacks, s.deployer.CurrentDisabledStacks(), s.auditLog, s.deployer.CurrentTrackedFiles(), s.repo, s.currentUpdates(), s.notes.summary()).WithFailing(s.deployer.StandingFailures()).WithHeld(rosterHeld(s.deployer.HeldStacks())).WithPending(rosterPending(s.deployer.CurrentPending())).WithIcons(s.noIcon).WithPolicies(rosterPolicies(s.cfg, stacks)).WithDeviationCheck(deviationChecked(s.cfg, stacks, s.deviations)).WithDeviations(currentDeviations(s.deviations))},
	}
	if s.healthPoller != nil {
		state = append(state, s.healthEvent())
	}
	if s.healthWatcher != nil {
		state = append(state, events.StateEvent{Name: events.StateHealthWatch, Data: s.healthWatcher.Current()})
	}
	if s.orphanDetector != nil {
		state = append(state, events.StateEvent{Name: events.StateOrphans, Data: s.orphanDetector.Current()})
	}
	if s.appLinkDetector != nil {
		state = append(state, events.StateEvent{Name: events.StateAppLinks, Data: s.appLinkDetector.Current()})
	}
	if s.peers != nil {
		state = append(state, events.StateEvent{Name: events.StatePeers, Data: s.peers.State()})
	}
	return state
}

// deployHangBase is how long a run may go before /healthz calls it hung; a nixos rebuild adds its own timeout on top.
const deployHangBase = 2 * time.Hour

// deployHangLimit is the run duration past which the deploy counts as hung.
func deployHangLimit(cfg *config.Config) time.Duration {
	if cfg.NixOSRebuild.IsEnabled() {
		return deployHangBase + cfg.NixOSRebuild.Timeout()
	}
	return deployHangBase
}

// healthSource is what /healthz reads from the deployer.
type healthSource interface {
	Health() error
	RunningFor() (time.Duration, bool)
}

// healthzHandler reports 200 while the last repository sync succeeded (or none ran) and no run hangs past hangLimit, 503 otherwise.
func healthzHandler(deployer healthSource, hangLimit time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if err := deployer.Health(); err != nil {
			slog.Warn("healthz: last repository sync failed", "err", err)
			http.Error(w, "last repository sync failed; see the log", http.StatusServiceUnavailable)
			return
		}
		if running, ok := deployer.RunningFor(); ok && running > hangLimit {
			http.Error(w, fmt.Sprintf("deploy running for %s, past the %s limit", running.Round(time.Second), hangLimit), http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintln(w, "ok")
	}
}
