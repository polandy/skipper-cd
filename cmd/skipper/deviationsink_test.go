package main

import (
	"bytes"
	"context"
	"log/slog"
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
			if !strings.Contains(env.logs.String(), `msg="stack runs as deployed again" stack=web by_apply=true`) {
				t.Errorf("logs = %s, want the cleared line", env.logs)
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

func TestDeviationSink_AnEmptyStackSetForgetsNothing(t *testing.T) {
	env := newSinkEnv(t, seeded("web"))

	env.poll(health.Snapshot{})

	if _, ok := env.check.tracker.Current()["web"]; !ok || env.published != 0 {
		t.Errorf("deviation kept = %v, published = %d; want the seed kept before discovery", ok, env.published)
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

func TestNewDeviationTracker_SeedsTheGauge(t *testing.T) {
	dir := t.TempDir()
	if err := deviation.Save(filepath.Join(dir, "deviation.yaml"), seeded("seeded")); err != nil {
		t.Fatal(err)
	}
	metrics.StackDeviation.DeleteLabelValues("seeded")

	tracker := newDeviationTracker(&config.Config{}, dir)

	if _, ok := tracker.Current()["seeded"]; !ok {
		t.Error("want the saved deviation")
	}
	if v, ok := deviationGauge(t, "seeded"); !ok || v != 1 {
		t.Errorf("gauge = %v, %v; want 1", v, ok)
	}
	off := false
	if got := newDeviationTracker(&config.Config{DeviationCheck: config.DeviationCheck{Enabled: &off}}, dir); got != nil {
		t.Error("want no tracker while the check is off")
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
