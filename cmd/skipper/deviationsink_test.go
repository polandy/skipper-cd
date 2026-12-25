package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/deviation"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/notify"
	"github.com/polandy/skipper-cd/internal/roster"
)

var deviationNow = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

type fakeDeviationSource struct {
	baselines map[string]deploy.Baseline
	busy      bool
}

func (f *fakeDeviationSource) CurrentBaselines() map[string]deploy.Baseline { return f.baselines }
func (f *fakeDeviationSource) RunningFor() (time.Duration, bool)            { return time.Minute, f.busy }

type sinkEnv struct {
	check     *deviationCheck
	source    *fakeDeviationSource
	stacks    []config.Stack
	published int
	pending   bool
	logs      *bytes.Buffer
	sink      func(context.Context, health.Snapshot)
}

func newSinkEnv(t *testing.T, seed map[string]deviation.Deviation, names ...string) *sinkEnv {
	t.Helper()
	env := &sinkEnv{source: &fakeDeviationSource{baselines: map[string]deploy.Baseline{}}, logs: &bytes.Buffer{}}
	for _, name := range names {
		env.stacks = append(env.stacks, config.Stack{Name: name})
		env.source.baselines[name] = deploy.Baseline{
			RecordedAt: deviationNow.Add(-time.Hour),
			Services:   map[string]deploy.ServiceBaseline{"app": {Image: "nginx:1", ImageID: "aaaa", Containers: 1}},
		}
		metrics.StackDeviation.DeleteLabelValues(name) // process-global
	}
	env.check = &deviationCheck{
		cfg:       &config.Config{},
		pending:   func() bool { return env.pending },
		stacks:    func() []config.Stack { return env.stacks },
		source:    func() deviationSource { return env.source },
		tracker:   deviation.NewTracker(seed),
		statePath: filepath.Join(t.TempDir(), "deviation.yaml"),
		republish: func() { env.published++ },
		now:       func() time.Time { return deviationNow },
	}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(env.logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return env
}

// poll builds the sink on the first call, after the test has arranged its stacks.
func (env *sinkEnv) poll(snap health.Snapshot) {
	if env.sink == nil {
		env.sink = deviationSink(env.check)
	}
	env.sink(context.Background(), snap)
}

func runningImage(name, image, id string) health.Snapshot {
	return health.Snapshot{Stacks: map[string]health.StackHealth{name: {
		Status: health.Healthy,
		Containers: []health.Container{{
			Service: "app", Name: name + "-app-1", Image: image, State: "running", Facts: health.Facts{ImageID: id},
		}},
	}}}
}

func changedSnapshot(name string) health.Snapshot { return runningImage(name, "nginx:2", "bbbb") }

func deviationGauge(t *testing.T, stack string) (float64, bool) {
	t.Helper()
	ch := make(chan prometheus.Metric, 100)
	metrics.StackDeviation.Collect(ch)
	close(ch)
	for metric := range ch {
		var m dto.Metric
		if err := metric.Write(&m); err != nil {
			t.Fatalf("read gauge: %v", err)
		}
		if m.GetLabel()[0].GetValue() == stack {
			return m.GetGauge().GetValue(), true
		}
	}
	return 0, false
}

func seeded(name string) map[string]deviation.Deviation {
	return map[string]deviation.Deviation{name: {
		Since:      deviationNow.Add(-time.Minute),
		Items:      []deviation.Item{{Service: "app", Kind: deviation.KindImage, Deployed: "nginx:1", Running: "nginx:2"}},
		RecordedAt: deviationNow.Add(-time.Hour),
	}}
}

func TestDeviationSink_PublishesOnceAfterTwoEqualPolls(t *testing.T) {
	env := newSinkEnv(t, nil, "web")

	env.poll(changedSnapshot("web"))
	if env.published != 0 {
		t.Fatalf("published after one poll: %d", env.published)
	}
	env.poll(changedSnapshot("web"))

	got := env.check.tracker.Current()["web"]
	if len(got.Items) != 1 || got.Items[0].Running != "nginx:2" || !got.Since.Equal(deviationNow) {
		t.Fatalf("deviation = %+v, want the nginx:2 image since now", got)
	}
	if v, ok := deviationGauge(t, "web"); !ok || v != 1 {
		t.Errorf("gauge = %v, %v; want 1", v, ok)
	}
	if saved := deviation.Load(env.check.statePath)["web"]; len(saved.Items) != 1 {
		t.Errorf("saved = %+v, want one item", saved)
	}
	if env.published != 1 {
		t.Errorf("published = %d, want 1", env.published)
	}
	want := `msg="stack changed on the host" stack=web differences="\"app\" runs nginx:2, skipper deployed nginx:1."`
	if !strings.Contains(env.logs.String(), "level=WARN "+want) {
		t.Errorf("logs = %s, want %s", env.logs, want)
	}

	env.logs.Reset()
	if err := deviation.Save(env.check.statePath, nil); err != nil {
		t.Fatal(err)
	}
	env.poll(changedSnapshot("web"))

	if env.published != 1 || env.logs.Len() != 0 || len(deviation.Load(env.check.statePath)) != 0 {
		t.Errorf("an unchanged poll must do nothing: published %d, logs %q", env.published, env.logs)
	}
}

func TestDeviationSink_CountsNothingWhileADeployRuns(t *testing.T) {
	env := newSinkEnv(t, nil, "web")
	env.source.busy = true
	env.poll(changedSnapshot("web"))
	env.poll(changedSnapshot("web"))
	env.source.busy = false

	env.poll(changedSnapshot("web"))
	if env.published != 0 {
		t.Fatalf("a busy poll was counted: published %d", env.published)
	}
	env.poll(changedSnapshot("web"))
	if env.published != 1 {
		t.Errorf("published = %d, want 1 after two idle polls", env.published)
	}
}

func TestDeviationSink_UnreadStackKeepsItsDeviation(t *testing.T) {
	for name, snap := range map[string]health.Snapshot{
		"unknown":             {Stacks: map[string]health.StackHealth{"web": {Status: health.Unknown}}},
		"not in the snapshot": {Stacks: map[string]health.StackHealth{}},
	} {
		t.Run(name, func(t *testing.T) {
			env := newSinkEnv(t, seeded("web"), "web")

			env.poll(snap)
			env.poll(snap)

			if _, ok := env.check.tracker.Current()["web"]; !ok || env.published != 0 {
				t.Errorf("deviation kept = %v, published = %d; want kept and 0", ok, env.published)
			}
		})
	}
}

func TestDeviationSink_ForgetsAStackThatIsNoLongerChecked(t *testing.T) {
	off := false
	for name, change := range map[string]func(*sinkEnv){
		"switched off": func(env *sinkEnv) { env.stacks[0].DeviationCheck = &off },
		"no baseline":  func(env *sinkEnv) { delete(env.source.baselines, "web") },
		"left the set": func(env *sinkEnv) { env.stacks = env.stacks[1:] },
	} {
		t.Run(name, func(t *testing.T) {
			env := newSinkEnv(t, seeded("web"), "web", "other")
			metrics.StackDeviation.WithLabelValues("web").Set(1)
			change(env)

			env.poll(health.Snapshot{})

			if _, ok := env.check.tracker.Current()["web"]; ok {
				t.Error("want web forgotten")
			}
			if _, ok := deviationGauge(t, "web"); ok {
				t.Error("want the gauge label gone")
			}
			if env.published != 1 {
				t.Errorf("published = %d, want 1", env.published)
			}
			want := `level=INFO msg="stack is no longer compared, its deviation is cleared" stack=web`
			if !strings.Contains(env.logs.String(), want) || strings.Contains(env.logs.String(), "as deployed again") {
				t.Errorf("logs = %s, want only %s", env.logs, want)
			}
		})
	}
}

func TestDeviationSink_ForgetsTheCountOfAStackThatLeftTheSet(t *testing.T) {
	env := newSinkEnv(t, nil, "web", "other")
	env.poll(changedSnapshot("web"))
	all := env.stacks
	env.stacks = all[1:]
	env.poll(health.Snapshot{})
	env.stacks = all

	env.poll(changedSnapshot("web"))

	if env.published != 0 {
		t.Errorf("published = %d, want 0: the count before it left must not survive", env.published)
	}
}

func TestDeviationSink_AnUndiscoveredStackSetForgetsNothing(t *testing.T) {
	env := newSinkEnv(t, seeded("web"))
	env.pending = true

	env.poll(health.Snapshot{})

	if _, ok := env.check.tracker.Current()["web"]; !ok || env.published != 0 {
		t.Errorf("deviation kept = %v, published = %d; want the seed kept before discovery", ok, env.published)
	}
}

func TestDeviationSink_AnEmptyStackSetForgetsEveryStack(t *testing.T) {
	env := newSinkEnv(t, seeded("web"))
	metrics.StackDeviation.WithLabelValues("web").Set(1)

	env.poll(health.Snapshot{})

	if len(env.check.tracker.Current()) != 0 || env.published != 1 {
		t.Errorf("current = %v, published = %d; want every stack parked and forgotten", env.check.tracker.Current(), env.published)
	}
	if _, ok := deviationGauge(t, "web"); ok {
		t.Error("want the gauge label gone")
	}
}

func TestStackViews_DiscoveryPendingOnlyBeforeTheFirstDiscovery(t *testing.T) {
	ref := &deployerRef{}
	ref.set(deploy.New(deploy.Config{}))

	if !(stackViews{cfg: &config.Config{StackDiscovery: true}, deployer: ref}).discoveryPending() {
		t.Error("discovery has not run: want pending")
	}
	if (stackViews{cfg: &config.Config{}, deployer: ref}).discoveryPending() {
		t.Error("a static stack list is known at once, even when empty")
	}
}

func TestDeviationSink_AFailedSaveIsLoggedAndStillPublished(t *testing.T) {
	env := newSinkEnv(t, nil, "web")
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	env.check.statePath = filepath.Join(blocker, "deviation.yaml")

	env.poll(changedSnapshot("web"))
	env.poll(changedSnapshot("web"))

	want := `level=ERROR msg="could not save the deviation state" path=` + env.check.statePath
	if !strings.Contains(env.logs.String(), want) || env.published != 1 {
		t.Errorf("published = %d, logs = %s; want %s", env.published, env.logs, want)
	}
}

func TestDeviationSink_WorksWithoutAUI(t *testing.T) {
	env := newSinkEnv(t, nil, "web")
	env.check.republish = nil

	env.poll(changedSnapshot("web"))
	env.poll(changedSnapshot("web"))

	if v, ok := deviationGauge(t, "web"); !ok || v != 1 {
		t.Errorf("gauge = %v, %v; want 1", v, ok)
	}
	if saved := deviation.Load(env.check.statePath)["web"]; len(saved.Items) != 1 {
		t.Errorf("saved = %+v, want one item", saved)
	}
}

func TestDeviationSink_ALaterApplyClears(t *testing.T) {
	env := newSinkEnv(t, seeded("web"), "web")
	baseline := env.source.baselines["web"]
	baseline.RecordedAt = deviationNow
	env.source.baselines["web"] = baseline

	env.poll(changedSnapshot("web"))

	if len(env.check.tracker.Current()) != 0 || env.published != 1 {
		t.Errorf("current = %v, published = %d; want cleared once", env.check.tracker.Current(), env.published)
	}
	want := `level=INFO msg="stack runs as deployed again" stack=web by_apply=true`
	if !strings.Contains(env.logs.String(), want) {
		t.Errorf("logs = %s, want %s", env.logs, want)
	}
}

func TestDeviationSink_LogsAClearByTheContainersMatchingAgain(t *testing.T) {
	env := newSinkEnv(t, seeded("web"), "web")

	env.poll(runningImage("web", "nginx:1", "aaaa"))
	env.poll(runningImage("web", "nginx:1", "aaaa"))

	want := `msg="stack runs as deployed again" stack=web by_apply=false`
	if !strings.Contains(env.logs.String(), want) || env.published != 1 {
		t.Errorf("published = %d, logs = %s; want %s", env.published, env.logs, want)
	}
}

func TestNewDeviationTracker_SeedsOnlyWhenAPollWillRun(t *testing.T) {
	off := false
	target := []config.NotificationTarget{{URL: "http://localhost:1"}}
	for name, tc := range map[string]struct {
		ui, alwaysPolled, want bool
		interval               int
		targets                []config.NotificationTarget
		enabled, notify        *bool
	}{
		"ui":                  {ui: true, interval: 30, want: true},
		"self-heal or watch":  {alwaysPolled: true, interval: 30, want: true},
		"notification target": {targets: target, interval: 30, want: true},
		"interval 0":          {ui: true, alwaysPolled: true, targets: target},
		"no consumer":         {interval: 30},
		"notify: false":       {interval: 30, targets: target, notify: &off},
		"enabled: false":      {ui: true, interval: 30, enabled: &off},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := deviation.Save(filepath.Join(dir, "deviation.yaml"), seeded("seeded")); err != nil {
				t.Fatal(err)
			}
			metrics.StackDeviation.DeleteLabelValues("seeded")
			cfg := uiConfig(tc.ui)
			cfg.RuntimeHealthPollIntervalSeconds = ptr(tc.interval)
			cfg.Notifications = tc.targets
			cfg.DeviationCheck = config.DeviationCheck{Enabled: tc.enabled, Notify: tc.notify}

			tracker := newDeviationTracker(cfg, dir, tc.alwaysPolled)

			if got := currentDeviations(tracker); (len(got) == 1) != tc.want {
				t.Errorf("published = %v, want one: %v", got, tc.want)
			}
			if _, ok := deviationGauge(t, "seeded"); ok != tc.want {
				t.Errorf("gauge set = %v, want %v", ok, tc.want)
			}
		})
	}
}

func TestStacksState_CarriesTheDeviationAndTheCheckFlag(t *testing.T) {
	off := false
	cfg := uiConfig(true)
	cfg.Stacks = []config.Stack{{Name: "web"}, {Name: "quiet", DeviationCheck: &off}}
	ref := &deployerRef{}
	ref.set(deploy.New(deploy.Config{}))
	tracker := deviation.NewTracker(seeded("web"))
	check := func(t *testing.T, data any) {
		t.Helper()
		state, ok := data.(roster.State)
		if !ok || len(state.Roster) != 2 {
			t.Fatalf("data = %#v, want a two-stack roster", data)
		}
		for _, e := range state.Roster {
			if want := e.Name == "web"; e.DeviationCheck != want || (e.Deviation != nil) != want {
				t.Errorf("%s: check %v, deviation %v; want %v", e.Name, e.DeviationCheck, e.Deviation, want)
			}
		}
	}

	t.Run("publisher", func(t *testing.T) {
		stateB := events.NewStateBroadcaster()
		p := newAutosyncPublisher(t, cfg, stateB, ref)
		p.deviations = tracker
		ch, cancel := stateB.Subscribe()
		defer cancel()

		p.publishStacks()

		check(t, (<-ch).Data)
	})
	t.Run("snapshot", func(t *testing.T) {
		p := newAutosyncPublisher(t, cfg, nil, ref)
		snap := stateSnapshot{
			cfg: cfg, stacks: func() []config.Stack { return cfg.Stacks }, deployer: ref.get(),
			autosync: &autosyncDeps{ctrl: p.ctrl, queue: p.queue, order: func() []string { return nil }},
			auditLog: p.auditLog, deviations: tracker,
		}
		for _, e := range snap.collect() {
			if e.Name == events.StateStacks {
				check(t, e.Data)
				return
			}
		}
		t.Fatal("no stacks state collected")
	})
	t.Run("no poll runs the check", func(t *testing.T) {
		p := newAutosyncPublisher(t, cfg, events.NewStateBroadcaster(), ref)
		ch, cancel := p.stateB.Subscribe()
		defer cancel()

		p.publishStacks()

		state, ok := (<-ch).Data.(roster.State)
		if !ok || len(state.Roster) != 2 {
			t.Fatalf("data = %#v, want a two-stack roster", state)
		}
		for _, e := range state.Roster {
			if e.DeviationCheck {
				t.Errorf("%s: deviation_check = true without a tracker, want false", e.Name)
			}
		}
	})
}

func TestBuildHealthLayer_HeadlessIntervalOnlyWithATarget(t *testing.T) {
	off := false
	target := []config.NotificationTarget{{URL: "http://localhost:1"}}
	for name, tc := range map[string]struct {
		targets []config.NotificationTarget
		notify  *bool
		want    time.Duration // zero: no poller
	}{
		"one target":    {targets: target, want: 5 * time.Minute},
		"no target":     {},
		"notify: false": {targets: target, notify: &off},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := uiConfig(false)
			cfg.RuntimeHealthPollIntervalSeconds = ptr(30)
			cfg.Notifications = tc.targets
			cfg.DeviationCheck.Notify = tc.notify
			views := stackViews{cfg: cfg, deployer: &deployerRef{}}
			check := &deviationCheck{cfg: cfg, tracker: deviation.NewTracker(nil)}

			hl := buildHealthLayer(context.Background(), cfg, views, nil, nil, nil, check)
			hpCfg := healthPollConfig(cfg, views, nil, false, check)

			if (hl.poller != nil) != (tc.want != 0) {
				t.Errorf("poller = %v, want one: %v", hl.poller, tc.want != 0)
			}
			if hpCfg.HeadlessInterval != tc.want {
				t.Errorf("HeadlessInterval = %v, want %v", hpCfg.HeadlessInterval, tc.want)
			}
			// Without a UI nobody subscribes, or the poller would run at full pace.
			if tc.want != 0 && (hpCfg.AlwaysPoll || hpCfg.HasSubscribers == nil || hpCfg.HasSubscribers()) {
				t.Error("want the poll idle between headless intervals")
			}
		})
	}
}

// A version 3 state file has no baselines, so the running images stand in for them.
func TestDeviationSink_FirstStartReportsNoFailedVersionLeftRunning(t *testing.T) {
	stateDir := t.TempDir()
	state := `version: 3
unrestored:
  web: true
possibly_running:
  web: [new-sha]
  shop: [old-sha, new-sha]
stacks: {}
running_images:
  web: {app: nginx:1@0123456789ab}
  shop: {app: nginx:1@0123456789ab}
  other: {app: nginx:1@0123456789ab}
`
	if err := os.WriteFile(filepath.Join(stateDir, "state.yaml"), []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}
	env := newSinkEnv(t, nil, "web", "shop", "other")
	d := deploy.New(deploy.Config{StateDir: stateDir})
	env.check.source = func() deviationSource { return d }
	snap := changedSnapshot("other")
	for _, name := range []string{"web", "shop"} {
		snap.Stacks[name] = changedSnapshot(name).Stacks[name]
	}

	env.poll(snap)
	env.poll(snap)

	if v, ok := deviationGauge(t, "other"); !ok || v != 1 {
		t.Errorf("gauge of other = %v, %v; want 1: its containers really changed", v, ok)
	}
	for _, name := range []string{"web", "shop"} {
		if v, ok := deviationGauge(t, name); ok {
			t.Errorf("gauge of %s = %v, want none: skipper left the new version running", name, v)
		}
	}
	const changed = `msg="stack changed on the host"`
	if logs := env.logs.String(); strings.Count(logs, changed) != 1 || !strings.Contains(logs, changed+" stack=other") {
		t.Errorf("logs = %s, want one change, of other", logs)
	}
}

type recordingAlerter struct{ alerts []notify.DeviationAlert }

func (r *recordingAlerter) Fire(a notify.DeviationAlert) { r.alerts = append(r.alerts, a) }

func newAlertingSinkEnv(t *testing.T, seed map[string]deviation.Deviation) (*sinkEnv, *recordingAlerter) {
	t.Helper()
	env := newSinkEnv(t, seed, "web")
	alerter := &recordingAlerter{}
	env.check.alerter = alerter
	return env, alerter
}

func TestDeviationSink_FiresOncePerChangedSet(t *testing.T) {
	env, alerter := newAlertingSinkEnv(t, nil)

	env.poll(changedSnapshot("web"))
	env.poll(changedSnapshot("web"))
	if len(env.check.tracker.Current()["web"].Items) != 1 || len(alerter.alerts) != 1 {
		t.Fatalf("current = %v, alerts = %+v; want one of each", env.check.tracker.Current(), alerter.alerts)
	}
	got := alerter.alerts[0]
	if got.Stack != "web" || got.Cleared || len(got.Items) != 1 || got.Items[0].Running != "nginx:2" {
		t.Errorf("alert = %+v, want the nginx:2 image of web", got)
	}

	for range 10 {
		env.poll(changedSnapshot("web"))
	}
	if len(env.check.tracker.Current()["web"].Items) != 1 || len(alerter.alerts) != 1 {
		t.Fatalf("alerts after ten equal polls = %d, want 1", len(alerter.alerts))
	}

	more := changedSnapshot("web")
	web := more.Stacks["web"]
	web.Containers = append(web.Containers, health.Container{Service: "extra", Name: "web-extra-1", Image: "redis:7", State: "running"})
	more.Stacks["web"] = web
	env.poll(more)
	env.poll(more)

	if len(alerter.alerts) != 2 || len(alerter.alerts[1].Items) != 2 || alerter.alerts[1].Cleared {
		t.Errorf("alerts = %+v, want a second one with both differences", alerter.alerts)
	}
}

func TestDeviationSink_FiresClearedWhenTheContainersMatchAgain(t *testing.T) {
	env, alerter := newAlertingSinkEnv(t, seeded("web"))

	env.poll(runningImage("web", "nginx:1", "aaaa"))
	env.poll(runningImage("web", "nginx:1", "aaaa"))

	if len(alerter.alerts) != 1 || !alerter.alerts[0].Cleared || alerter.alerts[0].Stack != "web" {
		t.Errorf("alerts = %+v, want web cleared once", alerter.alerts)
	}
}

func TestDeviationSink_FiresNothingWhenADeployOrAForgetClears(t *testing.T) {
	for name, change := range map[string]func(*sinkEnv){
		"applied": func(env *sinkEnv) {
			baseline := env.source.baselines["web"]
			baseline.RecordedAt = deviationNow
			env.source.baselines["web"] = baseline
		},
		"forgotten": func(env *sinkEnv) { env.stacks = nil },
	} {
		t.Run(name, func(t *testing.T) {
			env, alerter := newAlertingSinkEnv(t, seeded("web"))
			change(env)

			env.poll(changedSnapshot("web"))

			if len(env.check.tracker.Current()) != 0 || env.published != 1 {
				t.Fatalf("current = %v, published = %d; want cleared once", env.check.tracker.Current(), env.published)
			}
			if len(alerter.alerts) != 0 {
				t.Errorf("alerts = %+v, want none", alerter.alerts)
			}
		})
	}
}

func TestDeviationSink_ASeededSetFiresNothing(t *testing.T) {
	env, alerter := newAlertingSinkEnv(t, seeded("web"))

	env.poll(changedSnapshot("web"))
	env.poll(changedSnapshot("web"))

	if len(env.check.tracker.Current()["web"].Items) != 1 || len(alerter.alerts) != 0 {
		t.Errorf("current = %v, alerts = %+v; want the seed kept and silent", env.check.tracker.Current(), alerter.alerts)
	}
}

func TestBuildDeviationAlerter_OnlyWhenATargetIsToBeTold(t *testing.T) {
	off := false
	target := []config.NotificationTarget{{Format: config.NotifyFormatGeneric, URL: "http://localhost:1"}}
	for name, tc := range map[string]struct {
		targets []config.NotificationTarget
		notify  *bool
		want    bool
	}{
		"one target":    {targets: target, want: true},
		"no target":     {},
		"notify: false": {targets: target, notify: &off},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := &config.Config{Notifications: tc.targets}
			cfg.DeviationCheck.Notify = tc.notify

			alerter, err := buildDeviationAlerter(cfg)

			if err != nil || (alerter != nil) != tc.want {
				t.Errorf("alerter = %v, %v; want one: %v", alerter, err, tc.want)
			}
		})
	}
}

func stoppedSnapshot(name string, containers ...health.Container) health.Snapshot {
	return health.Snapshot{Stacks: map[string]health.StackHealth{name: {Status: health.Stopped, Containers: containers}}}
}

func TestDeviationSink_AStoppedStackIsNotReportedAsDeployedAgain(t *testing.T) {
	for name, snap := range map[string]health.Snapshot{
		"stopped":    stoppedSnapshot("web", health.Container{Service: "app", Name: "web-app-1", Image: "nginx:2", State: "exited"}),
		"taken down": stoppedSnapshot("web"),
	} {
		t.Run(name, func(t *testing.T) {
			env, alerter := newAlertingSinkEnv(t, seeded("web"))

			env.poll(snap)
			env.poll(snap)

			if len(env.check.tracker.Current()["web"].Items) != 1 || env.published != 0 || len(alerter.alerts) != 0 {
				t.Fatalf("current = %v, published = %d, alerts = %+v; want the deviation kept and silent",
					env.check.tracker.Current(), env.published, alerter.alerts)
			}

			env.poll(runningImage("web", "nginx:1", "aaaa"))
			env.poll(runningImage("web", "nginx:1", "aaaa"))

			if len(alerter.alerts) != 1 || !alerter.alerts[0].Cleared {
				t.Errorf("alerts = %+v, want one all clear once it runs again", alerter.alerts)
			}
		})
	}
}

func TestDeviationSink_AnApplyClearsAStoppedStack(t *testing.T) {
	env, alerter := newAlertingSinkEnv(t, seeded("web"))
	baseline := env.source.baselines["web"]
	baseline.RecordedAt = deviationNow
	env.source.baselines["web"] = baseline

	env.poll(stoppedSnapshot("web"))

	if len(env.check.tracker.Current()) != 0 || env.published != 1 || len(alerter.alerts) != 0 {
		t.Errorf("current = %v, published = %d, alerts = %+v; want cleared once and silent",
			env.check.tracker.Current(), env.published, alerter.alerts)
	}
}
