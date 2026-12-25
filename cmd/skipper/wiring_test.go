package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/orphans"
	"github.com/polandy/skipper-cd/internal/redact"
	"github.com/polandy/skipper-cd/internal/selfheal"
)

// noopRunner accepts every command, so a deploy run completes without docker.
type noopRunner struct{}

func (noopRunner) Run(context.Context, string, []string, string, ...string) error { return nil }

type failingRunner struct{}

func (failingRunner) Run(context.Context, string, []string, string, ...string) error {
	return errors.New("compose failed")
}

func ptr[T any](v T) *T { return &v }

func TestDeployerRef_GetPanicsBeforeWiringCompletes(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected get before set to panic")
		}
	}()
	(&deployerRef{}).get()
}

func TestDeployerRef_GetReturnsTheWiredDeployer(t *testing.T) {
	ref := &deployerRef{}
	d := deploy.New(deploy.Config{})
	ref.set(d)

	if got := ref.get(); got != d {
		t.Errorf("get() = %p, want the deployer set via set() (%p)", got, d)
	}
}

func TestStackViews_EffectiveUsesHostListWithoutDiscovery(t *testing.T) {
	cfg := &config.Config{Stacks: []config.Stack{{Name: "gitea"}, {Name: "web"}}}
	// The ref is deliberately unset: static mode must never consult the deployer.
	views := stackViews{cfg: cfg, deployer: &deployerRef{}}

	got := views.effective()

	if len(got) != 2 || got[0].Name != "gitea" || got[1].Name != "web" {
		t.Errorf("effective() = %v, want the host config's stacks", got)
	}
}

func TestStackViews_EffectiveReadsDiscoveredSetUnderDiscovery(t *testing.T) {
	// In discovery mode an empty result proves the view read the deployer, not cfg.Stacks.
	cfg := &config.Config{StackDiscovery: true, Stacks: []config.Stack{{Name: "override-only"}}}
	ref := &deployerRef{}
	ref.set(deploy.New(deploy.Config{}))
	views := stackViews{cfg: cfg, deployer: ref}

	if got := views.effective(); len(got) != 0 {
		t.Errorf("effective() = %v, want the (empty) discovered set, not cfg.Stacks", got)
	}
}

func TestStackViews_ManagedMarksActiveProjectDirs(t *testing.T) {
	cfg := &config.Config{
		StacksBaseDir: "/srv/stacks",
		Stacks: []config.Stack{
			{Name: "gitea"},
			{Name: "web", ProjectDirectory: "/opt/web"},
		},
	}
	ref := &deployerRef{}
	ref.set(deploy.New(deploy.Config{}))
	views := stackViews{cfg: cfg, deployer: ref}

	m := views.managed()

	if m.BaseDir != "/srv/stacks" {
		t.Errorf("BaseDir = %q, want %q", m.BaseDir, "/srv/stacks")
	}
	for _, dir := range []string{"/srv/stacks/gitea", "/opt/web"} {
		if !m.ActiveDirs[dir] {
			t.Errorf("ActiveDirs missing %q: %v", dir, m.ActiveDirs)
		}
	}
	if len(m.ActiveDirs) != 2 {
		t.Errorf("ActiveDirs = %v, want exactly the two active stacks", m.ActiveDirs)
	}
}

func TestStackViews_ManagedCountsDiscoveredButInactiveDirsAsManaged(t *testing.T) {
	repoDir := t.TempDir()
	stacksDir := filepath.Join(repoDir, "stacks")
	for _, name := range []string{"alpha", "broken"} {
		if err := os.MkdirAll(filepath.Join(stacksDir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(stacksDir, "alpha", "docker-compose.yml"), []byte("services:\n  a:\n    image: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stacksDir, "broken", "docker-compose.yml"), []byte("services: [unterminated"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{StackDiscovery: true, RepoDir: repoDir, StacksBaseDir: stacksDir, StateDir: t.TempDir()}
	d := deploy.New(deploy.Config{StateDir: cfg.StateDir, Runner: noopRunner{}, RepoDir: repoDir})
	d.DeployAllStacks(context.Background(), cfg)
	ref := &deployerRef{}
	ref.set(d)

	m := stackViews{cfg: cfg, deployer: ref}.managed()

	if !m.DisabledDirs[filepath.Join(stacksDir, "broken")] {
		t.Errorf("a discovered stack that fails its checks must stay managed, not become an orphan: %v", m.DisabledDirs)
	}
}

func TestStackViews_ManagedReportsContainersLeftInTheRepoDirAsOrphaned(t *testing.T) {
	for _, tc := range []struct {
		name string
		// projectDir and base build the config from the media stack's repo dir and a dir outside the repo.
		projectDir func(repo, other string) string
		base       func(other string) string
		disabled   bool
		// failingMove deploys without the override first, then fails the deploy that applies it.
		failingMove bool
		// inRepoDir and elsewhere say which projects run: "media" in the repo dir, "jellyfin" in the other dir.
		inRepoDir, elsewhere bool
		wantOrphaned         bool
		// neighbour adds a second stack, "other", whose project_directory is the other dir.
		neighbour *config.Stack
		// neighbourLeaving records the neighbour in the other dir, then fails its move away from it.
		neighbourLeaving bool
		// atOther runs "media" in the other dir.
		atOther bool
	}{
		{name: "moved by project_directory", projectDir: func(_, other string) string { return other }, inRepoDir: true, elsewhere: true, wantOrphaned: true},
		{name: "moved by project_directory_base", base: filepath.Dir, inRepoDir: true, elsewhere: true, wantOrphaned: true},
		{name: "same project keeps its old label", projectDir: func(_, other string) string { return other }, inRepoDir: true},
		{name: "move not deployed yet", projectDir: func(_, other string) string { return other }, failingMove: true, inRepoDir: true},
		{name: "move not deployed yet and nothing running", projectDir: func(_, other string) string { return other }, failingMove: true},
		{name: "project dir shared with another stack", projectDir: func(_, other string) string { return other }, neighbour: &config.Stack{Name: "other"}, inRepoDir: true, elsewhere: true},
		{name: "project dir shared with a disabled stack", projectDir: func(_, other string) string { return other }, neighbour: &config.Stack{Name: "other", Disabled: true}, inRepoDir: true, elsewhere: true},
		{name: "project dir another stack has not left yet", projectDir: func(_, other string) string { return other }, neighbour: &config.Stack{Name: "other"}, neighbourLeaving: true, inRepoDir: true, elsewhere: true},
		{name: "unclean outside project_directory", projectDir: func(_, other string) string { return other + "/" }, atOther: true},
		{name: "unclean project_directory of a disabled stack", projectDir: func(_, other string) string { return other + "/" }, disabled: true, atOther: true},
		{name: "no override", inRepoDir: true},
		{name: "project_directory is the repo dir", projectDir: func(repo, _ string) string { return repo }, inRepoDir: true},
		{name: "project_directory is the repo dir with a trailing slash", projectDir: func(repo, _ string) string { return repo + "/" }, inRepoDir: true},
		{name: "disabled stack with project_directory", projectDir: func(_, other string) string { return other }, disabled: true, inRepoDir: true, elsewhere: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoDir := t.TempDir()
			stacksDir := filepath.Join(repoDir, "stacks")
			mediaDir := filepath.Join(stacksDir, "media")
			other := filepath.Join(t.TempDir(), "media")
			if err := os.MkdirAll(mediaDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(mediaDir, "docker-compose.yml"), []byte("services:\n  a:\n    image: x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			entry := config.Stack{Name: "media", Disabled: tc.disabled}
			if tc.projectDir != nil {
				entry.ProjectDirectory = tc.projectDir(mediaDir, other)
			}
			cfg := &config.Config{StackDiscovery: true, RepoDir: repoDir, StacksBaseDir: stacksDir, StateDir: t.TempDir(), Stacks: []config.Stack{entry}}
			if tc.base != nil {
				cfg.ProjectDirectoryBase = tc.base(other)
			}
			if tc.neighbour != nil {
				neighbour := *tc.neighbour
				neighbour.ProjectDirectory = other
				cfg.Stacks = append(cfg.Stacks, neighbour)
				dir := filepath.Join(stacksDir, neighbour.Name)
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte("services:\n  a:\n    image: x\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var runner command.Runner = noopRunner{}
			if tc.failingMove {
				before := *cfg
				before.Stacks = []config.Stack{{Name: "media"}}
				deploy.New(deploy.Config{StateDir: cfg.StateDir, Runner: noopRunner{}, RepoDir: repoDir}).DeployAllStacks(context.Background(), &before)
				runner = failingRunner{}
			}
			if tc.neighbourLeaving {
				deploy.New(deploy.Config{StateDir: cfg.StateDir, Runner: noopRunner{}, RepoDir: repoDir}).DeployAllStacks(context.Background(), cfg)
				cfg.Stacks[1].ProjectDirectory = filepath.Join(t.TempDir(), "other")
				runner = failingRunner{}
			}
			d := deploy.New(deploy.Config{StateDir: cfg.StateDir, Runner: runner, RepoDir: repoDir})
			d.DeployAllStacks(context.Background(), cfg)
			ref := &deployerRef{}
			ref.set(d)

			m := stackViews{cfg: cfg, deployer: ref}.managed()
			if tc.failingMove && m.StateDirs["media"] != mediaDir {
				t.Fatalf("recorded dir = %q, want the repo dir still recorded", m.StateDirs["media"])
			}
			var projects []orphans.Project
			if tc.inRepoDir {
				projects = append(projects, orphans.Project{Name: "media", WorkingDir: mediaDir})
			}
			if tc.elsewhere {
				projects = append(projects, orphans.Project{Name: "jellyfin", WorkingDir: other})
			}

			if tc.atOther {
				projects = append(projects, orphans.Project{Name: "media", WorkingDir: other})
			}

			var got []string
			for _, o := range orphans.Classify(projects, m).Orphans {
				got = append(got, fmt.Sprintf("%s %s %s", o.Class, o.Project, o.WorkingDir))
			}
			var want []string
			if tc.wantOrphaned {
				want = []string{fmt.Sprintf("%s media %s", orphans.Orphaned, mediaDir)}
			}
			if !slices.Equal(got, want) {
				t.Errorf("orphans = %q, want %q (managed: %+v)", got, want, m)
			}
		})
	}
}

func TestStackViews_AppLinkDirsMapsStackToProjectDir(t *testing.T) {
	cfg := &config.Config{
		StacksBaseDir: "/srv/stacks",
		Stacks: []config.Stack{
			{Name: "gitea"},
			{Name: "web", ProjectDirectory: "/opt/web"},
		},
	}
	views := stackViews{cfg: cfg, deployer: &deployerRef{}}

	got := views.appLinkDirs()

	want := map[string]string{"gitea": "/srv/stacks/gitea", "web": "/opt/web"}
	if len(got) != len(want) {
		t.Fatalf("appLinkDirs() = %v, want %v", got, want)
	}
	for name, dir := range want {
		if got[name] != dir {
			t.Errorf("appLinkDirs()[%q] = %q, want %q", name, got[name], dir)
		}
	}
}

func TestStackViews_OrderPrependsNixosWhenRebuildEnabled(t *testing.T) {
	cfg := &config.Config{
		NixOSRebuild: &config.NixOSRebuild{Enabled: ptr(true)},
		Stacks:       []config.Stack{{Name: "gitea"}, {Name: "web"}},
	}
	views := stackViews{cfg: cfg, deployer: &deployerRef{}}

	got := views.order()

	want := []string{deploy.NixosStateKey, "gitea", "web"}
	if !slices.Equal(got, want) {
		t.Errorf("order() = %v, want %v", got, want)
	}
}

func TestBuildEventFanout_FansOutInOrderSkippingAbsentConsumers(t *testing.T) {
	var calls []string
	record := func(name string) func(events.DeployEvent) {
		return func(events.DeployEvent) { calls = append(calls, name) }
	}

	sink := buildEventFanout(record("tally"), nil, record("audit"), nil, record("notify"))
	if sink == nil {
		t.Fatal("expected a composed sink, got nil")
	}
	sink(events.DeployEvent{})

	want := []string{"tally", "audit", "notify"}
	if !slices.Equal(calls, want) {
		t.Errorf("fan-out order = %v, want %v", calls, want)
	}
}

func TestBuildEventFanout_NilWhenNoConsumerIsConfigured(t *testing.T) {
	if sink := buildEventFanout(nil, nil); sink != nil {
		t.Error("expected nil sink when every consumer is absent")
	}
}

func TestSetupLogging_UIDisabledYieldsNoRingAndNilSink(t *testing.T) {
	t.Cleanup(func(l *slog.Logger) func() { return func() { slog.SetDefault(l) } }(slog.Default()))
	cfg := &config.Config{UIEnabled: ptr(false)}

	ring, sink := setupLogging(cfg, &bytes.Buffer{}, redact.New())

	if ring != nil {
		t.Error("expected no log ring with the UI disabled")
	}
	if sink != nil {
		t.Errorf("expected a nil sink interface, got %T", sink)
	}
}

func TestSetupLogging_UIEnabledTeesSlogIntoTheRing(t *testing.T) {
	t.Cleanup(func(l *slog.Logger) func() { return func() { slog.SetDefault(l) } }(slog.Default()))
	var out bytes.Buffer
	cfg := &config.Config{UIEnabled: ptr(true), LogFormat: config.LogFormatText}

	ring, sink := setupLogging(cfg, &out, redact.New())

	if ring == nil || sink == nil {
		t.Fatal("expected a log ring and a child-output sink with the UI enabled")
	}
	slog.Info("hello from setup")
	if !bytes.Contains(out.Bytes(), []byte("hello from setup")) {
		t.Errorf("expected the message on the primary writer, got %q", out.String())
	}
	entries := ring.Entries()
	if len(entries) == 0 || entries[len(entries)-1].Msg != "hello from setup" {
		t.Errorf("expected the message teed into the ring, got %v", entries)
	}
}

func TestSetupLogging_RingMasksSecretsTheConsoleKeeps(t *testing.T) {
	t.Cleanup(func(l *slog.Logger) func() { return func() { slog.SetDefault(l) } }(slog.Default()))
	var out bytes.Buffer
	cfg := &config.Config{UIEnabled: ptr(true), LogFormat: config.LogFormatText}
	secrets := redact.New()
	secrets.AddEnv([]string{"API_TOKEN=tok-123456"})

	ring, sink := setupLogging(cfg, &out, secrets)
	slog.Error("deploy failed", "err", "rejected tok-123456")
	sink.ChildLine("git", "stderr", "fatal: https://tok-abc@git.example/r.git not found", "")

	entries := ring.Entries()
	slogEntry, child := entries[len(entries)-2], entries[len(entries)-1]
	if slogEntry.Attrs["err"] != "rejected ***" {
		t.Errorf("slog attr in the ring = %q, want the token masked", slogEntry.Attrs["err"])
	}
	if child.Msg != "fatal: https://xxxxx@git.example/r.git not found" {
		t.Errorf("child line in the ring = %q, want the URL credential masked", child.Msg)
	}
	if !bytes.Contains(out.Bytes(), []byte("tok-123456")) {
		t.Errorf("expected the console to keep the full text, got %q", out.String())
	}
}

func TestSetupLogging_LogsConfigWarningsFirst(t *testing.T) {
	t.Cleanup(func(l *slog.Logger) func() { return func() { slog.SetDefault(l) } }(slog.Default()))
	var out bytes.Buffer
	cfg := &config.Config{
		UIEnabled: ptr(false),
		LogFormat: config.LogFormatText,
		Warnings:  []string{"suspicious but valid setup"},
	}

	setupLogging(cfg, &out, redact.New())

	if !bytes.Contains(out.Bytes(), []byte("suspicious but valid setup")) {
		t.Errorf("expected the config warning logged, got %q", out.String())
	}
}

// countingHealer is a selfheal.Healer that counts corrective redeploys.
type countingHealer struct{ calls int }

func (h *countingHealer) Heal(context.Context, string, []events.DriftedService) (bool, error) {
	h.calls++
	return true, nil
}

func TestSelfHealResetSink_NilWhenSelfHealIsOff(t *testing.T) {
	if selfHealResetSink(nil) != nil {
		t.Fatal("a nil engine must yield a nil sink so the fanout skips it")
	}
}

// A terminal status must not re-arm the breaker, only a deploy starting.
func TestSelfHealResetSink_DeployingGrantsFreshHealBudget(t *testing.T) {
	healer := &countingHealer{}
	engine := selfheal.New(selfheal.Config{
		Healer:            healer,
		Enabled:           func(string) bool { return true },
		MinUnhealthyPolls: 1,
		MaxAttempts:       1,
	})
	degraded := health.Snapshot{Stacks: map[string]health.StackHealth{"web": {Status: health.Unhealthy}}}
	ctx := context.Background()

	engine.Observe(ctx, ctx, degraded) // heals once
	engine.Observe(ctx, ctx, degraded) // still degraded: budget exhausted
	engine.Observe(ctx, ctx, degraded) // exhausted: no further heals
	if healer.calls != 1 {
		t.Fatalf("heal calls before reset = %d, want 1 (budget exhausted)", healer.calls)
	}

	sink := selfHealResetSink(engine)

	// A terminal status must not reset the breaker.
	sink(events.DeployEvent{Stack: "web", Status: events.StatusSuccess})
	engine.Observe(ctx, ctx, degraded)
	if healer.calls != 1 {
		t.Fatalf("a success event must not grant a fresh budget, heal calls = %d", healer.calls)
	}

	// A real deploy starting does: the next degraded poll heals again.
	sink(events.DeployEvent{Stack: "web", Status: events.StatusDeploying})
	engine.Observe(ctx, ctx, degraded)
	if healer.calls != 2 {
		t.Fatalf("heal calls after deploying reset = %d, want 2 (fresh budget)", healer.calls)
	}
}

func TestRecordThenPublish_StoresTheOutcomeBeforeItsRowIsVisible(t *testing.T) {
	auditLog := audit.NewLog("")
	storedAtPublish := -1

	sink := recordThenPublish(auditLog.Record, func(e events.DeployEvent) {
		storedAtPublish = len(auditLog.Stack(e.Stack, 0))
	})
	sink(events.DeployEvent{Stack: "web", Status: events.StatusHealed})

	if storedAtPublish != 1 {
		t.Errorf("records stored when the event was published = %d, want 1", storedAtPublish)
	}
}

// managedFor discovers one stack dir "media" per config in turn, sharing one state dir, and returns the last expected set.
func managedFor(t *testing.T, base config.Config, runner command.Runner, runs ...[]config.Stack) orphans.Managed {
	t.Helper()
	dir := filepath.Join(base.StacksBaseDir, "media")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte("services:\n  a:\n    image: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := deploy.New(deploy.Config{StateDir: base.StateDir, Runner: runner, RepoDir: base.RepoDir})
	cfg := base
	for _, stacks := range runs {
		cfg.Stacks = stacks
		d.DeployAllStacks(context.Background(), &cfg)
	}
	ref := &deployerRef{}
	ref.set(d)
	return stackViews{cfg: &cfg, deployer: ref}.managed()
}

func discoveryConfig(t *testing.T) config.Config {
	t.Helper()
	repoDir := t.TempDir()
	return config.Config{StackDiscovery: true, RepoDir: repoDir, StacksBaseDir: filepath.Join(repoDir, "stacks"), StateDir: t.TempDir()}
}

func runningIn(dir string) []orphans.Project {
	return []orphans.Project{{Name: filepath.Base(dir), WorkingDir: dir}}
}

func TestStackViews_ManagedCountsAnInactiveStacksProjectDirsAsManaged(t *testing.T) {
	withBase := func(cfg *config.Config) { cfg.ProjectDirectoryBase = "/opt/base" }
	override := []config.Stack{{Name: "media", ProjectDirectory: "/opt/jellyfin"}}
	for _, tc := range []struct {
		name  string
		setup func(*config.Config)
		runs  [][]config.Stack
		dir   string
	}{
		{name: "disabled with an override", dir: "/opt/jellyfin",
			runs: [][]config.Stack{{{Name: "media", ProjectDirectory: "/opt/jellyfin", Disabled: true}}}},
		{name: "disabled under project_directory_base", setup: withBase, dir: "/opt/base/media",
			runs: [][]config.Stack{{{Name: "media", Disabled: true}}}},
		{name: "disabled after the override was dropped", dir: "/opt/jellyfin",
			runs: [][]config.Stack{override, {{Name: "media", Disabled: true}}}},
		{name: "entry error with an override", dir: "/opt/jellyfin",
			runs: [][]config.Stack{{{Name: "media", ProjectDirectory: "/opt/jellyfin", DependsOn: []string{"nope"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := discoveryConfig(t)
			if tc.setup != nil {
				tc.setup(&cfg)
			}
			m := managedFor(t, cfg, noopRunner{}, tc.runs...)

			for _, running := range [][]orphans.Project{runningIn(tc.dir), nil} {
				if got := orphans.Classify(running, m).Orphans; len(got) != 0 {
					t.Errorf("Classify(%v) = %+v, want no orphan", running, got)
				}
			}
		})
	}
}

// failAfterFirstUp lets one `compose up` succeed and fails every later one, so the first project dir stays recorded.
type failAfterFirstUp struct{ ups int }

func (r *failAfterFirstUp) Run(_ context.Context, _ string, _ []string, _ string, args ...string) error {
	if slices.Contains(args, "up") {
		if r.ups++; r.ups > 1 {
			return errors.New("up failed")
		}
	}
	return nil
}

func TestStackViews_ManagedLeavesAnActiveStacksFormerDirOrphaned(t *testing.T) {
	m := managedFor(t, discoveryConfig(t), &failAfterFirstUp{},
		[]config.Stack{{Name: "media", ProjectDirectory: "/opt/jellyfin"}},
		[]config.Stack{{Name: "media", ProjectDirectory: "/opt/moved"}})
	if m.StateDirs["media"] != "/opt/jellyfin" {
		t.Fatalf("StateDirs = %v, want the first deploy's dir still recorded", m.StateDirs)
	}

	got := orphans.Classify(runningIn("/opt/jellyfin"), m).Orphans

	if len(got) != 1 || got[0].Class != orphans.Orphaned {
		t.Errorf("Classify() = %+v, want the former dir orphaned", got)
	}
}
