package main

import (
	"context"
	"testing"

	dto "github.com/prometheus/client_model/go"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/roster"
	"github.com/polandy/skipper-cd/internal/selfheal"
)

// uiConfig returns a minimal config with the pointer defaults config.Load would apply.
func uiConfig(ui bool) *config.Config {
	return &config.Config{
		UIEnabled:                        ptr(ui),
		RuntimeHealthPollIntervalSeconds: ptr(0),
		SelfHealCooldownSeconds:          ptr(0),
	}
}

func TestBuildUILayer_DisabledLeavesEveryFieldNil(t *testing.T) {
	l := buildUILayer(uiConfig(false), t.TempDir())

	if l.enabled() {
		t.Error("expected the zero layer to report disabled")
	}
	if l.history != nil || l.broadcaster != nil || l.stateB != nil || l.peerRegistry != nil {
		t.Errorf("expected every subsystem nil with the UI off, got %+v", l)
	}
	if l.deploySink() != nil || l.runPlanSink != nil || l.hookRunSink != nil || l.rolloutRunSink != nil {
		t.Error("expected no sinks with the UI off")
	}
}

func TestBuildUILayer_EnabledWiresHistoryBroadcastersAndStartID(t *testing.T) {
	stateDir := t.TempDir()
	events.NewHistory(stateDir).Add(events.DeployEvent{ID: 41, Stack: "gitea"})

	l := buildUILayer(uiConfig(true), stateDir)

	if !l.enabled() {
		t.Fatal("expected the layer to report enabled")
	}
	if l.history == nil || l.broadcaster == nil || l.stateB == nil {
		t.Fatal("expected history and both broadcasters wired")
	}
	if l.startEventID != 41 {
		t.Errorf("startEventID = %d, want the persisted maximum 41", l.startEventID)
	}
	if l.peerRegistry != nil {
		t.Error("expected no peer registry without peers configured")
	}
}

func TestBuildUILayer_PeerRegistryOnlyWithPeersConfigured(t *testing.T) {
	cfg := uiConfig(true)
	cfg.HostName = "primary"
	cfg.Peers = []config.Peer{{Name: "nuc", URL: "http://nuc:8000"}}

	l := buildUILayer(cfg, t.TempDir())

	if l.peerRegistry == nil {
		t.Error("expected the multi-host fan-in registry with peers configured")
	}
}

func TestUILayer_DeploySinkRecordsAndBroadcastsButSkipsSkippedFromHistory(t *testing.T) {
	l := buildUILayer(uiConfig(true), t.TempDir())
	sink := l.deploySink()
	if sink == nil {
		t.Fatal("expected a deploy sink with the UI enabled")
	}
	ch, cancel := l.broadcaster.Subscribe()
	defer cancel()

	sink(events.DeployEvent{ID: 1, Stack: "gitea", Status: events.StatusSkipped})
	sink(events.DeployEvent{ID: 2, Stack: "gitea", Status: events.StatusSuccess})

	got := l.history.Events()
	if len(got) != 1 || got[0].ID != 2 {
		t.Errorf("history = %v, want only the non-skipped event", got)
	}
	for _, wantID := range []int64{1, 2} {
		select {
		case e := <-ch:
			if e.ID != wantID {
				t.Errorf("broadcast event ID = %d, want %d", e.ID, wantID)
			}
		default:
			t.Fatalf("expected broadcast event %d buffered", wantID)
		}
	}
}

func TestUILayer_LookAheadSinksPublishStateEvents(t *testing.T) {
	l := buildUILayer(uiConfig(true), t.TempDir())
	ch, cancel := l.stateB.Subscribe()
	defer cancel()

	l.runPlanSink(deploy.RunPlan{})
	l.hookRunSink(deploy.HookRun{})
	l.rolloutRunSink(deploy.RolloutRun{})

	for _, want := range []string{events.StateUpcoming, events.StateHookRun, events.StateRolloutRun} {
		select {
		case e := <-ch:
			if e.Name != want {
				t.Errorf("state event = %q, want %q", e.Name, want)
			}
		default:
			t.Fatalf("expected state event %q buffered", want)
		}
	}
}

func TestBuildSelfHeal_NilWhenSelfHealIsOff(t *testing.T) {
	cfg := uiConfig(false)
	views := stackViews{cfg: cfg, deployer: &deployerRef{}}

	if engine := buildSelfHeal(cfg, views, &deployerRef{}); engine != nil {
		t.Error("expected no engine while self-heal is inactive")
	}
}

func TestBuildSelfHeal_EngineWhenActive(t *testing.T) {
	cfg := uiConfig(false)
	cfg.SelfHeal = ptr(true)
	cfg.Stacks = []config.Stack{{Name: "gitea"}}
	views := stackViews{cfg: cfg, deployer: &deployerRef{}}

	if engine := buildSelfHeal(cfg, views, &deployerRef{}); engine == nil {
		t.Error("expected an engine while self-heal is effective for a stack")
	}
}

func TestBuildHealthWatch_NilWithoutConfig(t *testing.T) {
	w, err := buildHealthWatch(t.Context(), uiConfig(false), t.TempDir(), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if w != nil {
		t.Error("expected no watcher without health_watch configured")
	}
}

func TestBuildHealthWatch_WatcherWithConfig(t *testing.T) {
	cfg := uiConfig(true)
	cfg.HealthWatch = &config.HealthWatch{AlertCooldownSeconds: ptr(0)}

	w, err := buildHealthWatch(t.Context(), cfg, t.TempDir(), events.NewStateBroadcaster())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if w == nil {
		t.Error("expected a watcher with health_watch configured")
	}
}

func TestBuildHealthLayer_NothingWhenPollingDisabled(t *testing.T) {
	cfg := uiConfig(true) // interval 0: polling explicitly off
	views := stackViews{cfg: cfg, deployer: &deployerRef{}}

	hl := buildHealthLayer(context.Background(), cfg, views, events.NewStateBroadcaster(), nil, nil, nil)

	if hl.poller != nil || hl.orphans != nil || hl.appLinks != nil {
		t.Errorf("expected an empty health layer with interval 0, got %+v", hl)
	}
}

func TestBuildHealthLayer_NothingWithoutAnyConsumer(t *testing.T) {
	cfg := uiConfig(false)
	cfg.RuntimeHealthPollIntervalSeconds = ptr(30)
	views := stackViews{cfg: cfg, deployer: &deployerRef{}}

	hl := buildHealthLayer(context.Background(), cfg, views, nil, nil, nil, nil)

	if hl.poller != nil {
		t.Error("expected no poller when neither UI, self-heal nor health-watch consumes it")
	}
}

func TestBuildHealthLayer_UIGetsPollerAndDetectors(t *testing.T) {
	cfg := uiConfig(true)
	cfg.RuntimeHealthPollIntervalSeconds = ptr(30)
	views := stackViews{cfg: cfg, deployer: &deployerRef{}}

	hl := buildHealthLayer(context.Background(), cfg, views, events.NewStateBroadcaster(), nil, nil, nil)

	if hl.poller == nil {
		t.Fatal("expected a poller with the UI on")
	}
	if hl.orphans == nil || hl.appLinks == nil {
		t.Error("expected orphan and app-link detection riding the poll cadence with the UI on")
	}
}

func TestBuildHealthLayer_HeadlessSelfHealGetsPollerWithoutDetectors(t *testing.T) {
	cfg := uiConfig(false)
	cfg.RuntimeHealthPollIntervalSeconds = ptr(30)
	views := stackViews{cfg: cfg, deployer: &deployerRef{}}
	engine := selfheal.New(selfheal.Config{})

	hl := buildHealthLayer(context.Background(), cfg, views, nil, engine, nil, nil)

	if hl.poller == nil {
		t.Fatal("expected a poller for headless self-heal (AlwaysPoll)")
	}
	if hl.orphans != nil || hl.appLinks != nil {
		t.Error("expected no UI-only detectors while the UI is off")
	}
}

// newAutosyncPublisher wires a publisher over a fresh controller/queue; a nil stateB means UI off.
func newAutosyncPublisher(t *testing.T, cfg *config.Config, stateB *events.Broadcaster[events.StateEvent], ref *deployerRef) autosyncPublisher {
	t.Helper()
	return autosyncPublisher{
		ctrl:     autosync.NewController(nil, nil),
		queue:    autosync.NewQueue(),
		stateB:   stateB,
		views:    stackViews{cfg: cfg, deployer: ref},
		deployer: ref,
		auditLog: audit.NewLog(t.TempDir()),
		repo:     roster.RepoRef{Dir: "/var/lib/skipper/repo"},
	}
}

func TestAutosyncPublisher_PublishesAutosyncQueueAndStacksOverSSE(t *testing.T) {
	stateB := events.NewStateBroadcaster()
	ref := &deployerRef{}
	ref.set(deploy.New(deploy.Config{}))
	p := newAutosyncPublisher(t, uiConfig(true), stateB, ref)
	ch, cancel := stateB.Subscribe()
	defer cancel()

	p.publish()

	for _, want := range []string{events.StateAutosync, events.StateQueue, events.StateStacks} {
		select {
		case e := <-ch:
			if e.Name != want {
				t.Errorf("state event = %q, want %q", e.Name, want)
			}
		default:
			t.Fatalf("expected state event %q buffered", want)
		}
	}
}

func TestAutosyncPublisher_HeadlessStillRefreshesGauges(t *testing.T) {
	// Unset ref: get() panics if the UI-off path ever resolves the deployer.
	p := newAutosyncPublisher(t, uiConfig(false), nil, &deployerRef{})
	p.queue.Mark("gitea", nil, "autosync paused")

	p.publish() // must not publish (no stateB) and must not touch the deployer

	var m dto.Metric
	if err := metrics.AutosyncPending.Write(&m); err != nil {
		t.Fatalf("read gauge: %v", err)
	}
	if got := m.GetGauge().GetValue(); got != 1 {
		t.Errorf("autosync pending gauge = %v, want 1", got)
	}
}

func TestAutosyncPublisher_PublishesStacksAlone(t *testing.T) {
	stateB := events.NewStateBroadcaster()
	ref := &deployerRef{}
	ref.set(deploy.New(deploy.Config{}))
	p := newAutosyncPublisher(t, uiConfig(true), stateB, ref)
	ch, cancel := stateB.Subscribe()
	defer cancel()

	p.publishStacks()

	select {
	case e := <-ch:
		if e.Name != events.StateStacks {
			t.Errorf("state event = %q, want %q", e.Name, events.StateStacks)
		}
	default:
		t.Fatal("expected a stacks state event buffered")
	}
	select {
	case e := <-ch:
		t.Errorf("publishStacks must publish only the roster, also got %q", e.Name)
	default:
	}
}

func TestAutosyncPublisher_PublishStacksHeadlessIsNoOp(t *testing.T) {
	p := newAutosyncPublisher(t, uiConfig(false), nil, &deployerRef{})
	p.publishStacks() // must not panic resolving the deployer
}

func TestBuildProjectDirSyncer_NilUnlessTheKeyOptsIn(t *testing.T) {
	cfg := &config.Config{ProjectDirectoryBase: "/etc/nixos/modules"}
	if s := buildProjectDirSyncer(cfg, "/var/lib/skipper/repo", 0, nil); s != nil {
		t.Fatalf("expected no syncer with project_directory_sync off, got %#v", s)
	}
}

func TestBuildProjectDirSyncer_WiresTheConfiguredCheckout(t *testing.T) {
	cfg := &config.Config{ProjectDirectoryBase: "/etc/nixos/modules", ProjectDirectorySync: true}
	s := buildProjectDirSyncer(cfg, "/var/lib/skipper/repo", 0, nil)
	if s == nil {
		t.Fatal("expected a syncer for a base outside the clone")
	}
	if s.Dir() != "/etc/nixos/modules" {
		t.Fatalf("expected the syncer on the configured base, got %s", s.Dir())
	}
}

func TestBuildProjectDirSyncer_NilWhenTheBaseIsInsideTheClone(t *testing.T) {
	cfg := &config.Config{ProjectDirectoryBase: "/var/lib/skipper/repo/modules", ProjectDirectorySync: true}
	if s := buildProjectDirSyncer(cfg, "/var/lib/skipper/repo", 0, nil); s != nil {
		t.Fatalf("expected no syncer for a base inside the clone, got %s", s.Dir())
	}
}

// policyConfig is a global patch_only/self-heal default with stack b overriding both off.
func policyConfig() *config.Config {
	cfg := uiConfig(true)
	cfg.Rollback = ptr(config.RollbackPatchOnly)
	cfg.SelfHeal = ptr(true)
	cfg.Stacks = []config.Stack{{Name: "a"}, {Name: "b", Rollback: ptr(config.RollbackNever), SelfHeal: ptr(false)}}
	return cfg
}

// assertPolicies checks the stacks event carries policyConfig's effective values.
func assertPolicies(t *testing.T, e events.StateEvent) {
	t.Helper()
	state, ok := e.Data.(roster.State)
	if !ok || len(state.Roster) != 2 {
		t.Fatalf("stacks data = %+v, want a two-entry roster", e.Data)
	}
	a, b := state.Roster[0], state.Roster[1]
	if a.Name != "a" || a.Rollback != "patch_only" || !a.SelfHeal {
		t.Errorf("a = %q rollback %q self_heal %v, want patch_only and true", a.Name, a.Rollback, a.SelfHeal)
	}
	if b.Name != "b" || b.Rollback != "never" || b.SelfHeal {
		t.Errorf("b = %q rollback %q self_heal %v, want never and false", b.Name, b.Rollback, b.SelfHeal)
	}
}

func TestRosterPolicies_NoSelfHealWithoutAnEngine(t *testing.T) {
	cfg := &config.Config{StackDiscovery: true}
	stacks := []config.Stack{{Name: "a", SelfHeal: ptr(true)}}

	got := rosterPolicies(cfg, stacks)("a")

	if want := (roster.Policy{Rollback: "always"}); got != want {
		t.Errorf("policy = %+v, want %+v", got, want)
	}
}

func TestAutosyncPublisher_StacksCarryPolicies(t *testing.T) {
	stateB := events.NewStateBroadcaster()
	ref := &deployerRef{}
	ref.set(deploy.New(deploy.Config{}))
	p := newAutosyncPublisher(t, policyConfig(), stateB, ref)
	ch, cancel := stateB.Subscribe()
	defer cancel()

	p.publishStacks()

	select {
	case e := <-ch:
		assertPolicies(t, e)
	default:
		t.Fatal("expected a stacks state event buffered")
	}
}

func TestAutosyncPublisher_StacksCarryPendingChange(t *testing.T) {
	stateB := events.NewStateBroadcaster()
	ref := &deployerRef{}
	ref.set(pausedDeployer(t))
	cfg := uiConfig(true)
	cfg.Stacks = []config.Stack{{Name: "web"}}
	p := newAutosyncPublisher(t, cfg, stateB, ref)
	ch, cancel := stateB.Subscribe()
	defer cancel()

	p.publishStacks()

	select {
	case e := <-ch:
		state, ok := e.Data.(roster.State)
		if !ok {
			t.Fatalf("stacks data = %+v, want a roster state", e.Data)
		}
		assertPausedRef(t, state)
	default:
		t.Fatal("expected a stacks state event buffered")
	}
}
