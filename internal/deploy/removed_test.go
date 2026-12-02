package deploy

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

// removeStackDir deletes a discovered stack's directory, as removing it from the repo does.
func removeStackDir(t *testing.T, cfg *config.Config, name string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(cfg.StacksBaseDir, name)); err != nil {
		t.Fatalf("remove stack dir %s: %v", name, err)
	}
}

// deployedThenRemoved deploys stacks, removes the named directories and returns the second run's events over the same state dir.
func deployedThenRemoved(t *testing.T, stacks []string, remove []string, overrides []config.Stack) (*Deployer, *config.Config, *recordingRunner, *[]events.DeployEvent) {
	t.Helper()
	repoDir, cfg := discoveryRepo(t, stacks, overrides)
	stateDir := t.TempDir()
	first := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir})
	first.DeployAllStacks(context.Background(), cfg)

	for _, name := range remove {
		removeStackDir(t, cfg, name)
	}

	runner := &recordingRunner{}
	var recorded []events.DeployEvent
	second := New(Config{
		Runner:    runner,
		RepoDir:   repoDir,
		StateDir:  stateDir,
		EventSink: func(e events.DeployEvent) { recorded = append(recorded, e) },
	})
	second.DeployAllStacks(context.Background(), cfg)
	return second, cfg, runner, &recorded
}

func TestDeployAllStacks_RemovedStackEmitsRemovedEvent(t *testing.T) {
	_, _, runner, recorded := deployedThenRemoved(t, []string{"alpha", "beta"}, []string{"beta"}, nil)

	if got := eventsWithStatus(*recorded, events.StatusRemoved); len(got) != 1 || got[0] != "beta" {
		t.Errorf("removed events = %v, want [beta]", got)
	}
	// Positive signal: the remaining stack is still evaluated.
	if got := eventsWithStatus(*recorded, events.StatusSkipped); len(got) != 1 || got[0] != "alpha" {
		t.Errorf("skipped events = %v, want [alpha]", got)
	}
	// A removal is reported, never acted on (ADR-0036 discarded prune).
	assertCommandNotCalled(t, runner.calls, "down")
	assertCommandNotCalled(t, runner.calls, "up")
}

func TestDeployAllStacks_RemovedStackEmitsOnlyOnce(t *testing.T) {
	d, cfg, _, recorded := deployedThenRemoved(t, []string{"alpha", "beta"}, []string{"beta"}, nil)
	if got := eventsWithStatus(*recorded, events.StatusRemoved); len(got) != 1 {
		t.Fatalf("first run after removal: removed events = %v, want [beta]", got)
	}

	// The skipped event proves the third run reached the same decision point.
	*recorded = (*recorded)[:0]
	d.DeployAllStacks(context.Background(), cfg)

	if got := eventsWithStatus(*recorded, events.StatusRemoved); len(got) != 0 {
		t.Errorf("removal must be announced once, got a repeat for %v", got)
	}
	if got := eventsWithStatus(*recorded, events.StatusSkipped); len(got) != 1 || got[0] != "alpha" {
		t.Errorf("skipped events = %v, want [alpha] (the run must still have evaluated the set)", got)
	}
}

func TestDeployAllStacks_RemovedStackDropsHashesButKeepsProjectDir(t *testing.T) {
	d, _, _, _ := deployedThenRemoved(t, []string{"alpha", "beta"}, []string{"beta"}, nil)

	state, err := loadPersistedDeployState(d.stateDir, "")
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	if _, ok := state.Stacks["beta"]; ok {
		t.Error("a removed stack's hashes must be dropped, so a re-added stack deploys again")
	}
	if _, ok := state.Images["beta"]; ok {
		t.Error("a removed stack's images must be dropped")
	}
	// The project dir stays so orphan detection still sees the project as formerly managed (ADR-0036).
	if _, ok := state.ProjectDirs["beta"]; !ok {
		t.Error("a removed stack's project dir must be kept for orphan classification")
	}
	if _, ok := state.Stacks["alpha"]; !ok {
		t.Error("the surviving stack's hashes must be untouched")
	}
}

func TestDeployAllStacks_RemovedStackCarriesChangeContext(t *testing.T) {
	repoDir, cfg := discoveryRepo(t, []string{"alpha", "beta"}, nil)
	stateDir := t.TempDir()
	composePath := filepath.Join(cfg.StacksBaseDir, "beta", "docker-compose.yml")
	reader := &fakeCommitReader{
		diffs:   map[string]string{composePath: "--- a/stacks/beta/docker-compose.yml\n+++ /dev/null\n"},
		commits: map[string][]events.CommitInfo{composePath: {{SHA: "dead123", Subject: "drop beta"}}},
	}
	first := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir, CommitReader: reader})
	first.DeployAllStacks(context.Background(), cfg)

	removeStackDir(t, cfg, "beta")

	var recorded []events.DeployEvent
	second := New(Config{
		Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir, CommitReader: reader,
		EventSink: func(e events.DeployEvent) { recorded = append(recorded, e) },
	})
	second.DeployAllStacks(context.Background(), cfg)

	var removed *events.DeployEvent
	for i, e := range recorded {
		if e.Status == events.StatusRemoved {
			removed = &recorded[i]
		}
	}
	if removed == nil {
		t.Fatalf("no removed event, got %v", recorded)
	}
	wantFile := filepath.Join("stacks", "beta", "docker-compose.yml")
	if len(removed.ChangedFiles) != 1 || removed.ChangedFiles[0] != wantFile {
		t.Errorf("ChangedFiles = %v, want [%s]", removed.ChangedFiles, wantFile)
	}
	if len(removed.Commits) != 1 || removed.Commits[0].SHA != "dead123" {
		t.Errorf("Commits = %v, want the commit that deleted the stack", removed.Commits)
	}
	if len(removed.Diffs) != 1 || removed.Diffs[wantFile] == "" {
		t.Errorf("Diffs = %v, want the deletion diff under %s", removed.Diffs, wantFile)
	}
}

// The removed stack's config is gone, so every deleted file but the compose file is masked.
func TestDeployAllStacks_RemovedStackMasksNonComposeDiffs(t *testing.T) {
	repoDir, cfg := discoveryRepo(t, []string{"alpha", "beta"}, nil)
	envFile := filepath.Join(cfg.StacksBaseDir, "beta", "app.env")
	writeFile(t, envFile, "TOKEN=secret\n")
	cfg.Stacks = []config.Stack{{Name: "beta", EnvFiles: []string{envFile}}}
	stateDir := t.TempDir()
	composePath := filepath.Join(cfg.StacksBaseDir, "beta", "docker-compose.yml")
	reader := &fakeCommitReader{diffs: map[string]string{
		composePath: "-image: nginx:1.25\n",
		envFile:     "-TOKEN=secret\n",
	}}
	first := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir, CommitReader: reader})
	first.DeployAllStacks(context.Background(), cfg)

	removeStackDir(t, cfg, "beta")
	cfg.Stacks = nil

	var removed *events.DeployEvent
	second := New(Config{
		Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir, CommitReader: reader,
		EventSink: func(e events.DeployEvent) {
			if e.Status == events.StatusRemoved {
				removed = &e
			}
		},
	})
	second.DeployAllStacks(context.Background(), cfg)

	if removed == nil {
		t.Fatal("no removed event")
	}
	want := map[string]string{
		filepath.Join("stacks", "beta", "docker-compose.yml"): "-image: nginx:1.25\n",
		filepath.Join("stacks", "beta", "app.env"):            "-TOKEN=***\n",
	}
	for file, diff := range want {
		if got := removed.Diffs[file]; got != diff {
			t.Errorf("Diffs[%s] = %q, want %q", file, got, diff)
		}
	}
}

func TestDeployAllStacks_DisabledStackEmitsNoRemovedEvent(t *testing.T) {
	// A disabled stack's directory is still in the repo, so it was not removed.
	repoDir, cfg := discoveryRepo(t, []string{"alpha", "wip"}, nil)
	stateDir := t.TempDir()
	first := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir})
	first.DeployAllStacks(context.Background(), cfg)

	parked := &config.Config{
		StacksBaseDir:  cfg.StacksBaseDir,
		StackDiscovery: true,
		Stacks:         []config.Stack{{Name: "wip", Disabled: true}},
	}
	var recorded []events.DeployEvent
	second := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir,
		EventSink: func(e events.DeployEvent) { recorded = append(recorded, e) }})
	second.DeployAllStacks(context.Background(), parked)

	if got := eventsWithStatus(recorded, events.StatusRemoved); len(got) != 0 {
		t.Errorf("a disabled stack must not read as removed, got %v", got)
	}
	if got := eventsWithStatus(recorded, events.StatusSkipped); len(got) != 1 || got[0] != "alpha" {
		t.Errorf("skipped events = %v, want [alpha] (the run must still have evaluated the set)", got)
	}
}

func TestDeployAllStacks_BrokenStackEmitsNoRemovedEvent(t *testing.T) {
	// An entry-errored stack is broken, not gone: its directory is still there.
	repoDir, cfg := discoveryRepo(t, []string{"alpha", "bad"}, nil)
	stateDir := t.TempDir()
	first := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir})
	first.DeployAllStacks(context.Background(), cfg)

	broken := &config.Config{
		StacksBaseDir:  cfg.StacksBaseDir,
		StackDiscovery: true,
		Stacks:         []config.Stack{{Name: "bad", DeployHealthCheck: &config.HealthCheck{URL: "notaurl"}}},
	}
	var recorded []events.DeployEvent
	second := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir,
		EventSink: func(e events.DeployEvent) { recorded = append(recorded, e) }})
	second.DeployAllStacks(context.Background(), broken)

	if got := eventsWithStatus(recorded, events.StatusRemoved); len(got) != 0 {
		t.Errorf("a broken stack must not read as removed, got %v", got)
	}
	if got := eventsWithStatus(recorded, events.StatusFailed); len(got) != 1 || got[0] != "bad" {
		t.Errorf("failed events = %v, want [bad]", got)
	}
}

func TestDeployAllStacks_EmptyStackSetEmitsNoRemovedEvents(t *testing.T) {
	// Every directory gone at once reads like a broken clone: announce nothing and say why.
	logged := captureLogAt(t, slog.LevelWarn, func(t *testing.T) {
		_, _, _, recorded := deployedThenRemoved(t, []string{"alpha", "beta"}, []string{"alpha", "beta"}, nil)
		if got := eventsWithStatus(*recorded, events.StatusRemoved); len(got) != 0 {
			t.Errorf("an empty stack set must announce no removals, got %v", got)
		}
	})
	if !strings.Contains(logged, "no stacks discovered") {
		t.Errorf("the skipped removal check must be logged, got %q", logged)
	}
}

func TestDeployAllStacks_EmptyStackSetKeepsRecordedHashes(t *testing.T) {
	// Dropping the hashes would redeploy every stack once the clone is readable again.
	d, _, _, _ := deployedThenRemoved(t, []string{"alpha", "beta"}, []string{"alpha", "beta"}, nil)

	state, err := loadPersistedDeployState(d.stateDir, "")
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	if _, ok := state.Stacks["alpha"]; !ok {
		t.Error("hashes must survive a run that discovered nothing")
	}
}

func TestDeployAllStacks_RemovedFromHostConfigEmitsRemovedEvent(t *testing.T) {
	// Without discovery the stacks: list is the set, so dropping an entry is a removal.
	repoDir, cfg := discoveryRepo(t, []string{"alpha", "beta"}, nil)
	stateDir := t.TempDir()
	full := &config.Config{
		StacksBaseDir: cfg.StacksBaseDir,
		Stacks:        []config.Stack{{Name: "alpha"}, {Name: "beta"}},
	}
	first := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir})
	first.DeployAllStacks(context.Background(), full)

	trimmed := &config.Config{StacksBaseDir: cfg.StacksBaseDir, Stacks: []config.Stack{{Name: "alpha"}}}
	var recorded []events.DeployEvent
	second := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir,
		EventSink: func(e events.DeployEvent) { recorded = append(recorded, e) }})
	second.DeployAllStacks(context.Background(), trimmed)

	if got := eventsWithStatus(recorded, events.StatusRemoved); len(got) != 1 || got[0] != "beta" {
		t.Errorf("removed events = %v, want [beta]", got)
	}
}

func TestDeployAllStacks_ReservedStateKeysNeverReadAsRemoved(t *testing.T) {
	// _nixos and _config are never discovered; a naive comparison would announce them removed every run.
	repoDir, cfg := discoveryRepo(t, []string{"alpha"}, nil)
	stateDir := t.TempDir()
	first := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir})
	first.DeployAllStacks(context.Background(), cfg)

	state, err := loadPersistedDeployState(stateDir, "")
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	state.recordStack(config.ReservedStackName, stackFileHashes{"/etc/nixos/configuration.nix": "abc"})
	state.recordStack(config.ReservedConfigStackName, stackFileHashes{"/repo/stacks/skipper.yaml": "def"})
	if err := saveDeployState(stateDir, state); err != nil {
		t.Fatalf("save state: %v", err)
	}

	var recorded []events.DeployEvent
	second := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir,
		EventSink: func(e events.DeployEvent) { recorded = append(recorded, e) }})
	second.DeployAllStacks(context.Background(), cfg)

	if got := eventsWithStatus(recorded, events.StatusRemoved); len(got) != 0 {
		t.Errorf("reserved state keys must never read as removed, got %v", got)
	}
}

// recordReservedKeys adds the _nixos and _config pseudo-stacks to the state in stateDir.
func recordReservedKeys(t *testing.T, stateDir string) {
	t.Helper()
	state, err := loadPersistedDeployState(stateDir, "")
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	state.recordStack(config.ReservedStackName, stackFileHashes{"/etc/nixos/configuration.nix": "abc"})
	state.recordStack(config.ReservedConfigStackName, stackFileHashes{"/repo/stacks/skipper.yaml": "def"})
	if err := saveDeployState(stateDir, state); err != nil {
		t.Fatalf("save state: %v", err)
	}
}

const (
	// runStartedLog follows the removal check: the positive signal a run got past it.
	emptySetWarning = "not reporting the recorded stacks as removed"
	runStartedLog   = "starting deploy run"
)

func TestDeployAllStacks_OnlyReservedKeysRecordedEmitsNoEmptySetWarning(t *testing.T) {
	// A NixOS-only host records only _nixos, so the guard has nothing to warn about in either mode.
	for _, discovery := range []bool{true, false} {
		t.Run(map[bool]string{true: "discovery", false: "list"}[discovery], func(t *testing.T) {
			repoDir, cfg := discoveryRepo(t, nil, nil)
			cfg.StackDiscovery = discovery
			// An empty but readable stacks dir: a failed read never reaches the check.
			if err := os.MkdirAll(cfg.StacksBaseDir, 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", cfg.StacksBaseDir, err)
			}
			stateDir := t.TempDir()
			recordReservedKeys(t, stateDir)

			var recorded []events.DeployEvent
			logged := captureLogAt(t, slog.LevelDebug, func(t *testing.T) {
				d := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir,
					EventSink: func(e events.DeployEvent) { recorded = append(recorded, e) }})
				d.DeployAllStacks(context.Background(), cfg)
			})

			if !strings.Contains(logged, runStartedLog) {
				t.Fatalf("setup: the run must reach the stack phase, log:\n%s", logged)
			}
			if strings.Contains(logged, emptySetWarning) {
				t.Errorf("only reserved keys are recorded, so nothing may be warned about, log:\n%s", logged)
			}
			if got := eventsWithStatus(recorded, events.StatusRemoved); len(got) != 0 {
				t.Errorf("reserved state keys must never read as removed, got %v", got)
			}
			state, err := loadPersistedDeployState(stateDir, "")
			if err != nil {
				t.Fatalf("load state: %v", err)
			}
			if _, ok := state.Stacks[config.ReservedStackName]; !ok {
				t.Error("the _nixos entry must survive the run")
			}
		})
	}
}

func TestDeployAllStacks_EmptyDiscoveredSetWarningCountsOnlyRealStacks(t *testing.T) {
	// The guard still holds back real stacks, and its count excludes the pseudo-stack keys.
	logged := captureLogAt(t, slog.LevelWarn, func(t *testing.T) {
		repoDir, cfg := discoveryRepo(t, []string{"alpha", "beta"}, nil)
		stateDir := t.TempDir()
		first := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir})
		first.DeployAllStacks(context.Background(), cfg)
		recordReservedKeys(t, stateDir)
		removeStackDir(t, cfg, "alpha")
		removeStackDir(t, cfg, "beta")

		var recorded []events.DeployEvent
		second := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir,
			EventSink: func(e events.DeployEvent) { recorded = append(recorded, e) }})
		second.DeployAllStacks(context.Background(), cfg)

		if got := eventsWithStatus(recorded, events.StatusRemoved); len(got) != 0 {
			t.Errorf("an empty discovered set must announce no removals, got %v", got)
		}
		state, err := loadPersistedDeployState(stateDir, "")
		if err != nil {
			t.Fatalf("load state: %v", err)
		}
		if _, ok := state.Stacks["alpha"]; !ok {
			t.Error("hashes must survive a run that discovered nothing")
		}
	})
	if !strings.Contains(logged, emptySetWarning) || !strings.Contains(logged, "recorded=2") {
		t.Errorf("the guard must warn with the two real stacks counted, got %q", logged)
	}
}

func TestDeployAllStacks_EmptyHostConfigListRemovesRecordedStacks(t *testing.T) {
	// Without discovery an empty stacks: list is the operator's decision, so its stacks are removed.
	repoDir, cfg := discoveryRepo(t, []string{"alpha", "beta"}, nil)
	stateDir := t.TempDir()
	full := &config.Config{
		StacksBaseDir: cfg.StacksBaseDir,
		Stacks:        []config.Stack{{Name: "alpha"}, {Name: "beta"}},
	}
	first := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir})
	first.DeployAllStacks(context.Background(), full)
	recordReservedKeys(t, stateDir)

	empty := &config.Config{StacksBaseDir: cfg.StacksBaseDir}
	var recorded []events.DeployEvent
	logged := captureLogAt(t, slog.LevelWarn, func(t *testing.T) {
		second := New(Config{Runner: &recordingRunner{}, RepoDir: repoDir, StateDir: stateDir,
			EventSink: func(e events.DeployEvent) { recorded = append(recorded, e) }})
		second.DeployAllStacks(context.Background(), empty)
	})

	if got := eventsWithStatus(recorded, events.StatusRemoved); len(got) != 2 || got[0] != "alpha" || got[1] != "beta" {
		t.Errorf("removed events = %v, want [alpha beta]", got)
	}
	if strings.Contains(logged, emptySetWarning) {
		t.Errorf("an empty host config list is not a broken clone, got %q", logged)
	}
	state, err := loadPersistedDeployState(stateDir, "")
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	if _, ok := state.Stacks[config.ReservedStackName]; !ok {
		t.Error("the _nixos entry must survive the removals")
	}
}

func TestDeployAllStacks_RemovedStackLeavesNothingPending(t *testing.T) {
	// A removed stack leaves the pending registry too, or the stuck entry pins last_deployed_commit for every stack.
	repoDir, cfg := discoveryRepo(t, []string{"alpha", "beta"}, nil)
	stateDir := t.TempDir()
	queue := autosync.NewQueue()
	var recorded []events.DeployEvent
	d := New(Config{
		Runner:       &recordingRunner{},
		RepoDir:      repoDir,
		StateDir:     stateDir,
		CommitReader: &fakeCommitReader{},
		Autosync:     autosync.NewController(boolPtr(false), nil),
		Queue:        queue,
		EventSink:    func(e events.DeployEvent) { recorded = append(recorded, e) },
	})
	d.DeployAllStacks(context.Background(), cfg)
	if !queue.Has("beta") {
		t.Fatalf("setup: beta should be pending behind paused autosync, queue holds %d", queue.Count())
	}

	removeStackDir(t, cfg, "beta")
	d.DeployAllStacks(context.Background(), cfg)

	if queue.Has("beta") {
		t.Error("a removed stack must not stay pending")
	}
	// A deferred change records no hashes, so the removal is recognised from the pending entry alone.
	if got := eventsWithStatus(recorded, events.StatusRemoved); len(got) != 1 || got[0] != "beta" {
		t.Errorf("removed events = %v, want [beta]", got)
	}
	// Positive signal: alpha is still queued, so only the removed stack was dropped.
	if !queue.Has("alpha") {
		t.Error("the surviving stack must keep its pending entry")
	}
}
