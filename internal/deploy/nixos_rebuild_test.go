package deploy

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/nixos"
)

// --- NixOS rebuild integration tests ---

func TestDeployAllStacks_AbortsStacksWhenNixOSFails(t *testing.T) {
	baseDir := t.TempDir()

	// Create a nix file so nixos rebuild detects changes.
	writeFile(t, filepath.Join(baseDir, "flake.nix"), "{ }")

	// Create a docker stack that should NOT be deployed.
	stackDir := filepath.Join(baseDir, "modules", "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	runner := &recordingRunner{errOnCommand: "switch"}
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: t.TempDir()})

	enabled := true
	cfg := &config.Config{
		RepoURL:       "ssh://git@example.com/repo.git",
		StacksBaseDir: filepath.Join(baseDir, "modules"),
		Stacks:        []config.Stack{{Name: "gitea"}},
		NixOSRebuild:  &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles},
	}

	d.DeployAllStacks(context.Background(), cfg)

	// nixos-rebuild should have been attempted (via its transient unit).
	if !nixosRebuildCalled(runner.calls) {
		t.Error("expected nixos-rebuild to be called")
	}

	// docker compose should NOT have been called since nixos-rebuild failed.
	for _, c := range runner.calls {
		if c.name == "docker" && slices.Contains(c.args, "compose") {
			t.Error("expected docker compose NOT to be called after nixos-rebuild failure")
			break
		}
	}
}

// nixosRebuildCalled reports whether a nixos-rebuild was dispatched via systemd-run.
func nixosRebuildCalled(calls []runCall) bool {
	for _, c := range calls {
		if c.name == "systemd-run" && slices.Contains(c.args, "nixos-rebuild") {
			return true
		}
	}
	return false
}

// shutdownAwareRunner starts a rebuild unit that never ends, so only a shutdown ends the wait for it.
type shutdownAwareRunner struct {
	calls          []runCall
	rebuildStarted chan struct{}
	output         string // stdout of every read but the unit state's
}

func (r *shutdownAwareRunner) Run(_ context.Context, dir string, _ []string, name string, args ...string) error {
	r.calls = append(r.calls, runCall{dir: dir, name: name, args: args})
	if name == "systemd-run" {
		close(r.rebuildStarted)
	}
	return nil
}

func (r *shutdownAwareRunner) Output(ctx context.Context, dir string, name string, args ...string) ([]byte, error) {
	return r.OutputEnv(ctx, dir, nil, name, args...)
}

func (r *shutdownAwareRunner) OutputEnv(_ context.Context, _ string, _ []string, _ string, args ...string) ([]byte, error) {
	if slices.Contains(args, "ActiveState") {
		return []byte("ActiveState=active\nResult=success\n"), nil
	}
	return []byte(r.output), nil
}

func TestDeployAllStacks_ShutdownDuringRebuildAbortsStackDeploys(t *testing.T) {
	baseDir := t.TempDir()
	writeFile(t, filepath.Join(baseDir, "flake.nix"), "{ }")
	stackDir := filepath.Join(baseDir, "modules", "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	runner := &shutdownAwareRunner{rebuildStarted: make(chan struct{})}
	shutdownCtx, requestShutdown := context.WithCancel(context.Background())
	defer requestShutdown()
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: t.TempDir(), ShutdownCtx: shutdownCtx})

	enabled := true
	cfg := &config.Config{
		RepoURL:       "ssh://git@example.com/repo.git",
		StacksBaseDir: filepath.Join(baseDir, "modules"),
		Stacks:        []config.Stack{{Name: "gitea"}},
		NixOSRebuild:  &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles},
	}

	done := make(chan struct{})
	go func() {
		d.DeployAllStacks(context.Background(), cfg)
		close(done)
	}()

	<-runner.rebuildStarted
	requestShutdown()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("deploy run did not return after shutdown — rebuild wait was not canceled")
	}

	// The rebuild counts as failed for this run; the startup sync after the restart deploys the stacks.
	for _, c := range runner.calls {
		if c.name == "docker" {
			t.Errorf("expected no docker calls after shutdown, got %v", c.args)
		}
	}
}

func TestDeployAllStacks_NixOSSuccessContinuesToDockerStacks(t *testing.T) {
	baseDir := t.TempDir()

	// Create a nix file so nixos rebuild detects changes.
	writeFile(t, filepath.Join(baseDir, "flake.nix"), "{ }")

	// Create a docker stack.
	stackDir := filepath.Join(baseDir, "modules", "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	runner := &recordingRunner{}
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: t.TempDir()})

	enabled := true
	cfg := &config.Config{
		RepoURL:       "ssh://git@example.com/repo.git",
		StacksBaseDir: filepath.Join(baseDir, "modules"),
		Stacks:        []config.Stack{{Name: "gitea"}},
		NixOSRebuild:  &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles},
	}

	d.DeployAllStacks(context.Background(), cfg)

	// Both nixos-rebuild and docker compose should have been called.
	dockerCalled := false
	for _, c := range runner.calls {
		if c.name == "docker" && slices.Contains(c.args, "compose") {
			dockerCalled = true
		}
	}
	if !nixosRebuildCalled(runner.calls) {
		t.Error("expected nixos-rebuild to be called")
	}
	if !dockerCalled {
		t.Error("expected docker compose to be called after successful nixos-rebuild")
	}
}

// A rebuild that fails while skipper lives reverts its pre-saved hashes so it retries (ADR-0015).
func TestDeployAllStacks_RetriesNixOSRebuildAfterSurvivingFailure(t *testing.T) {
	baseDir := t.TempDir()
	writeFile(t, filepath.Join(baseDir, "flake.nix"), "{ }")
	stackDir := filepath.Join(baseDir, "modules", "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	stateDir := t.TempDir()
	runner := &recordingRunner{errOnCommand: "switch"}
	clock := newTestClock()
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: stateDir, Now: clock.Now})

	enabled := true
	cfg := &config.Config{
		RepoURL:       "ssh://git@example.com/repo.git",
		StacksBaseDir: filepath.Join(baseDir, "modules"),
		Stacks:        []config.Stack{{Name: "gitea"}},
		NixOSRebuild:  &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles},
	}

	// First run: the rebuild fails while skipper is still running.
	d.DeployAllStacks(context.Background(), cfg)

	state, err := loadPersistedDeployState(stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := state.hashesFor(NixosStateKey); len(got) != 0 {
		t.Fatalf("expected _nixos hashes to be reverted after a surviving rebuild failure, got %v", got)
	}

	// Second run with unchanged nix files must attempt the rebuild again once the backoff is over.
	clock.Advance(preStartBackoffBase)
	d.DeployAllStacks(context.Background(), cfg)

	attempts := 0
	for _, c := range runner.calls {
		if c.name == "systemd-run" && slices.Contains(c.args, "nixos-rebuild") {
			attempts++
		}
	}
	if attempts != 2 {
		t.Fatalf("expected nixos-rebuild to be retried (2 attempts), got %d", attempts)
	}
}

// A rebuild abandoned on shutdown keeps its pre-saved hashes so startup does not rebuild again (ADR-0014).
func TestDeployAllStacks_KeepsNixHashesWhenRebuildAbandonedOnShutdown(t *testing.T) {
	baseDir := t.TempDir()
	writeFile(t, filepath.Join(baseDir, "flake.nix"), "{ }")
	stackDir := filepath.Join(baseDir, "modules", "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	stateDir := t.TempDir()
	runner := &shutdownAwareRunner{rebuildStarted: make(chan struct{})}
	shutdownCtx, requestShutdown := context.WithCancel(context.Background())
	defer requestShutdown()
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: stateDir, ShutdownCtx: shutdownCtx})

	enabled := true
	cfg := &config.Config{
		RepoURL:       "ssh://git@example.com/repo.git",
		StacksBaseDir: filepath.Join(baseDir, "modules"),
		Stacks:        []config.Stack{{Name: "gitea"}},
		NixOSRebuild:  &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles},
	}

	done := make(chan struct{})
	go func() {
		d.DeployAllStacks(context.Background(), cfg)
		close(done)
	}()

	<-runner.rebuildStarted
	requestShutdown()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("deploy run did not return after shutdown")
	}

	state, err := loadPersistedDeployState(stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := state.hashesFor(NixosStateKey); len(got) == 0 {
		t.Fatal("expected _nixos hashes to be kept after a shutdown-abandoned rebuild")
	}
}

// startRefusingRunner fails a systemd-run under a cancelled context, as os/exec does, and requests the shutdown just before it.
type startRefusingRunner struct {
	*recordingRunner
	requestShutdown context.CancelFunc
}

func (r *startRefusingRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) error {
	if name == "systemctl" && slices.Contains(args, "reset-failed") {
		r.requestShutdown()
		<-ctx.Done() // the shutdown reaches the rebuild's context asynchronously
	}
	if name == "systemd-run" && ctx.Err() != nil {
		return ctx.Err()
	}
	return r.recordingRunner.Run(ctx, dir, env, name, args...)
}

// nixosStartTried reports whether a rebuild got as far as freeing the unit name, the step before systemd-run.
func nixosStartTried(calls []runCall) bool {
	return slices.ContainsFunc(calls, func(c runCall) bool { return slices.Contains(c.args, "reset-failed") })
}

// A rebuild that never started leaves no trace, so the next process rebuilds instead of reporting a success (ADR-0025).
func TestDeployAllStacks_ShutdownBeforeTheRebuildStartsRecordsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		shutdownFirst bool // requested before the run; otherwise between the pre-save and systemd-run
		recorded      bool // an earlier rebuild is recorded
	}{
		"before the run":                          {shutdownFirst: true, recorded: true},
		"before the first run":                    {shutdownFirst: true},
		"just before systemd-run":                 {recorded: true},
		"just before systemd-run, on a first run": {},
	} {
		t.Run(name, func(t *testing.T) {
			baseDir, stateDir := t.TempDir(), t.TempDir()
			nixFile := filepath.Join(baseDir, "flake.nix")
			writeFile(t, nixFile, "{ }")
			before := newEmptyState()
			before.repoDir = baseDir
			if tc.recorded {
				before.LastDeployedCommit = "old-sha"
				before.recordStack(NixosStateKey, stackFileHashes{nixFile: "old-hash"})
			}
			if err := saveDeployState(stateDir, before); err != nil {
				t.Fatal(err)
			}
			enabled := true
			cfg := &config.Config{
				RepoURL:       "ssh://git@example.com/repo.git",
				StacksBaseDir: baseDir,
				NixOSRebuild:  &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles},
			}
			var emitted []events.Status
			record := func(e events.DeployEvent) {
				if e.Stack == NixosStateKey {
					emitted = append(emitted, e.Status)
				}
			}

			shutdownCtx, requestShutdown := context.WithCancel(context.Background())
			defer requestShutdown()
			stopping := &startRefusingRunner{recordingRunner: &recordingRunner{}, requestShutdown: requestShutdown}
			if tc.shutdownFirst {
				requestShutdown()
			}
			d := New(Config{Runner: stopping, Outputter: stopping, RepoDir: baseDir, StateDir: stateDir, ShutdownCtx: shutdownCtx, EventSink: record})
			d.DeployAllStacks(context.Background(), cfg)

			if n := rebuildAttempts(stopping.calls); n != 0 {
				t.Fatalf("rebuilds started during the shutdown = %d, want 0", n)
			}
			if tried := nixosStartTried(stopping.calls); tried == tc.shutdownFirst {
				t.Errorf("start tried = %v, want %v", tried, !tc.shutdownFirst)
			}
			if len(emitted) != 0 {
				t.Errorf("_nixos events = %v, want none for a rebuild that never started", emitted)
			}
			after, err := loadPersistedDeployState(stateDir, baseDir)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := after.hashesFor(NixosStateKey), before.hashesFor(NixosStateKey); !maps.Equal(got, want) {
				t.Errorf("_nixos hashes = %v, want the unchanged %v", got, want)
			}
			if len(after.NixOSRebuildInFlight) != 0 {
				t.Errorf("in-flight marker = %v, want none", after.NixOSRebuildInFlight)
			}
			if len(after.Held) != 0 {
				t.Errorf("held = %v, want no backoff after a shutdown", after.Held)
			}

			restarted := &recordingRunner{}
			d = New(Config{Runner: restarted, Outputter: restarted, RepoDir: baseDir, StateDir: stateDir, EventSink: record})
			d.DeployAllStacks(context.Background(), cfg)

			if n := rebuildAttempts(restarted.calls); n != 1 {
				t.Errorf("rebuilds after the restart = %d, want 1", n)
			}
			if want := []events.Status{events.StatusSuccess}; !slices.Equal(emitted, want) {
				t.Errorf("_nixos events after the restart = %v, want %v", emitted, want)
			}
		})
	}
}

// A self-restart during the rebuild is not a failure: no _nixos failed event, an in-flight marker instead (ADR-0025).
func TestDeployAllStacks_ShutdownDuringRebuildDoesNotEmitFailure(t *testing.T) {
	baseDir := t.TempDir()
	writeFile(t, filepath.Join(baseDir, "flake.nix"), "{ }")
	stackDir := filepath.Join(baseDir, "modules", "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	stateDir := t.TempDir()
	runner := &shutdownAwareRunner{rebuildStarted: make(chan struct{})}
	// All emits happen before done closes, so reading after <-done is race-free.
	var nixStatuses []events.Status
	shutdownCtx, requestShutdown := context.WithCancel(context.Background())
	defer requestShutdown()
	d := New(Config{
		Runner:      runner,
		Outputter:   runner,
		RepoDir:     baseDir,
		StateDir:    stateDir,
		ShutdownCtx: shutdownCtx,
		EventSink: func(e events.DeployEvent) {
			if e.Stack == NixosStateKey {
				nixStatuses = append(nixStatuses, e.Status)
			}
		},
	})

	enabled := true
	cfg := &config.Config{
		RepoURL:       "ssh://git@example.com/repo.git",
		StacksBaseDir: filepath.Join(baseDir, "modules"),
		Stacks:        []config.Stack{{Name: "gitea"}},
		NixOSRebuild:  &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles},
	}

	done := make(chan struct{})
	go func() {
		d.DeployAllStacks(context.Background(), cfg)
		close(done)
	}()

	<-runner.rebuildStarted
	requestShutdown()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("deploy run did not return after shutdown")
	}

	if slices.Contains(nixStatuses, events.StatusFailed) {
		t.Errorf("shutdown-abandoned rebuild must not emit a _nixos failed event, got %v", nixStatuses)
	}

	state, err := loadPersistedDeployState(stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(state.NixOSRebuildInFlight) == 0 {
		t.Fatal("expected an in-flight marker after a shutdown-abandoned rebuild so the next startup can reconcile it")
	}
}

// recordedSuccessDir is a state_dir whose rebuild unit recorded that it ran to its end.
func recordedSuccessDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, rebuildResultName), "success exited 0 id\n")
	return dir
}

// The next startup reconciles a rebuild that ran to its end into a _nixos success without rebuilding (ADR-0025).
func TestRebuildNixOS_ReconcilesInterruptedRebuildIntoSuccess(t *testing.T) {
	baseDir := t.TempDir()
	nixFile := filepath.Join(baseDir, "flake.nix")
	writeFile(t, nixFile, "{ }")

	runner := &recordingRunner{}
	var nixStatuses []events.Status
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: recordedSuccessDir(t), EventSink: func(e events.DeployEvent) {
		if e.Stack == NixosStateKey {
			nixStatuses = append(nixStatuses, e.Status)
		}
	}})

	// Left by an interrupted rebuild: pre-saved hashes and the in-flight marker.
	currentHashes, _ := nixos.HashFiles(baseDir)
	state := newEmptyState()
	state.recordStack(NixosStateKey, currentHashes)
	state.markNixOSRebuildInFlight([]string{nixFile})

	enabled := true
	cfg := &config.Config{NixOSRebuild: &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles}}

	if ok := d.rebuildNixOSIfChanged(context.Background(), cfg, state); !ok {
		t.Fatal("reconciliation must not abort the run")
	}

	if !slices.Contains(nixStatuses, events.StatusSuccess) {
		t.Errorf("expected a reconciled _nixos success event, got %v", nixStatuses)
	}
	if len(state.NixOSRebuildInFlight) != 0 {
		t.Error("expected the in-flight marker to be cleared after reconciliation")
	}
	if nixosRebuildCalled(runner.calls) {
		t.Error("reconciliation must not trigger another nixos-rebuild when nothing changed")
	}
}

// The reconciled success carries diffs: the interrupted run never advanced LastDeployedCommit, so it is still the right baseline (ADR-0025).
func TestRebuildNixOS_ReconciledSuccessCarriesDiffs(t *testing.T) {
	baseDir := t.TempDir()
	nixFile := filepath.Join(baseDir, "flake.nix")
	writeFile(t, nixFile, "{ }")

	runner := &recordingRunner{}
	reader := &fakeCommitReader{diffs: map[string]string{
		nixFile: "diff --git a/flake.nix b/flake.nix\n+changed",
	}}
	var reconciled events.DeployEvent
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: recordedSuccessDir(t), CommitReader: reader, EventSink: func(e events.DeployEvent) {
		if e.Stack == NixosStateKey && e.Status == events.StatusSuccess {
			reconciled = e
		}
	}})

	// Left by an interrupted rebuild: pre-saved hashes, the marker, and LastDeployedCommit at the pre-change commit.
	currentHashes, _ := nixos.HashFiles(baseDir)
	state := newEmptyState()
	state.recordStack(NixosStateKey, currentHashes)
	state.markNixOSRebuildInFlight([]string{nixFile})
	state.LastDeployedCommit = "prev-sha"

	enabled := true
	cfg := &config.Config{NixOSRebuild: &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles}}

	if ok := d.rebuildNixOSIfChanged(context.Background(), cfg, state); !ok {
		t.Fatal("reconciliation must not abort the run")
	}

	if reconciled.Status != events.StatusSuccess {
		t.Fatalf("expected a reconciled _nixos success event, got %q", reconciled.Status)
	}
	if got := reconciled.Diffs["flake.nix"]; got == "" {
		t.Errorf("reconciled success must carry the diff for flake.nix, got diffs=%v", reconciled.Diffs)
	}
}

// Unhashable nix files fail the phase: skipping would mark a never-run rebuild as done (ADR-0015).
func TestDeployAllStacks_UnhashableNixFilesFailsInsteadOfSkipping(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "modules", "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	var emitted []events.DeployEvent
	runner := &recordingRunner{}
	// RepoDir points at a path that does not exist, so the hash walk fails.
	d := New(Config{
		Runner:    runner,
		RepoDir:   filepath.Join(baseDir, "gone"),
		StateDir:  t.TempDir(),
		EventSink: func(e events.DeployEvent) { emitted = append(emitted, e) },
	})

	enabled := true
	cfg := &config.Config{
		RepoURL:       "ssh://git@example.com/repo.git",
		StacksBaseDir: filepath.Join(baseDir, "modules"),
		Stacks:        []config.Stack{{Name: "gitea"}},
		NixOSRebuild:  &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles},
	}

	d.DeployAllStacks(context.Background(), cfg)

	// Positive signal: exactly one _nixos event, a failure naming the hash error.
	var nixEvents []events.DeployEvent
	for _, e := range emitted {
		if e.Stack == NixosStateKey {
			nixEvents = append(nixEvents, e)
		}
	}
	if len(nixEvents) != 1 {
		t.Fatalf("expected exactly one %s event, got %d: %+v", NixosStateKey, len(nixEvents), nixEvents)
	}
	if nixEvents[0].Status != events.StatusFailed {
		t.Errorf("%s status = %q, want %q", NixosStateKey, nixEvents[0].Status, events.StatusFailed)
	}
	if !strings.Contains(nixEvents[0].Error, "hash") {
		t.Errorf("event error %q should name the hash failure", nixEvents[0].Error)
	}

	// Invariant 4: the stacks must not deploy when the nixos phase did not.
	for _, c := range runner.calls {
		if c.name == "docker" && slices.Contains(c.args, "compose") {
			t.Errorf("stacks must not deploy when the nix files could not be hashed; got %v", c.args)
			break
		}
	}
	if nixosRebuildCalled(runner.calls) {
		t.Error("no rebuild must be dispatched when the nix files could not be hashed")
	}
}

func TestDeployAllStacks_PassesNixOSRebuildTimeoutToTheUnit(t *testing.T) {
	baseDir := t.TempDir()
	writeFile(t, filepath.Join(baseDir, "flake.nix"), "{ }")

	runner := &recordingRunner{}
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: t.TempDir()})
	enabled := true
	cfg := &config.Config{
		RepoURL:       "ssh://git@example.com/repo.git",
		StacksBaseDir: filepath.Join(baseDir, "modules"),
		NixOSRebuild: &config.NixOSRebuild{
			Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles, TimeoutSeconds: 1200,
		},
	}

	d.DeployAllStacks(context.Background(), cfg)

	for _, c := range runner.calls {
		if c.name == "systemd-run" && slices.Contains(c.args, "nixos-rebuild") {
			if !slices.Contains(c.args, "--property=RuntimeMaxSec=1200") {
				t.Errorf("expected the configured timeout as RuntimeMaxSec, got %v", c.args)
			}
			return
		}
	}
	t.Fatalf("expected a nixos-rebuild unit to start, got calls=%v", runner.calls)
}

// failedUnitRunner models a rebuild unit that ended failed with mainStatus.
type failedUnitRunner struct {
	recordingRunner
	mainStatus string
}

func (r *failedUnitRunner) Output(ctx context.Context, dir string, name string, args ...string) ([]byte, error) {
	if name == "systemctl" && slices.Contains(args, "ActiveState") {
		return []byte("ActiveState=failed\nResult=exit-code\n"), nil
	}
	switch name {
	case "systemctl":
		r.outputCalls = append(r.outputCalls, runCall{dir: dir, name: name, args: args})
		return []byte("ExecMainCode=1\nExecMainStatus=" + r.mainStatus + "\nInvocationID=0f3e\n"), nil
	case "journalctl":
		r.outputCalls = append(r.outputCalls, runCall{dir: dir, name: name, args: args})
		return []byte("warning: the following units failed: nextcloud-oidc-provider.service\n"), nil
	}
	return r.recordingRunner.Output(ctx, dir, name, args...)
}

// Exit status 4 (applied, units failed) keeps the hashes and deploys the stacks (ADR-0071); any other status reverts and aborts.
func TestDeployAllStacks_RebuildWithFailedUnitsKeepsHashesAndDeploysStacks(t *testing.T) {
	for _, tc := range []struct {
		name         string
		mainStatus   string
		wantApplied  bool
		wantInFailed string
	}{
		{name: "units failed after activation", mainStatus: "4", wantApplied: true, wantInFailed: "nextcloud-oidc-provider.service"},
		{name: "switch did not apply", mainStatus: "1", wantApplied: false, wantInFailed: "nixos-rebuild switch failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseDir := t.TempDir()
			writeFile(t, filepath.Join(baseDir, "flake.nix"), "{ }")
			stackDir := filepath.Join(baseDir, "modules", "gitea")
			if err := os.MkdirAll(stackDir, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

			stateDir := t.TempDir()
			runner := &failedUnitRunner{mainStatus: tc.mainStatus}
			var nixEvents []events.DeployEvent
			clock := newTestClock()
			d := New(Config{
				Runner:    runner,
				Outputter: runner,
				RepoDir:   baseDir,
				StateDir:  stateDir,
				Now:       clock.Now,
				EventSink: func(e events.DeployEvent) {
					if e.Stack == NixosStateKey {
						nixEvents = append(nixEvents, e)
					}
				},
			})
			enabled := true
			cfg := &config.Config{
				RepoURL:       "ssh://git@example.com/repo.git",
				StacksBaseDir: filepath.Join(baseDir, "modules"),
				Stacks:        []config.Stack{{Name: "gitea"}},
				NixOSRebuild:  &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles},
			}

			d.DeployAllStacks(context.Background(), cfg)

			if len(nixEvents) != 1 || nixEvents[0].Status != events.StatusFailed || !strings.Contains(nixEvents[0].Error, tc.wantInFailed) {
				t.Fatalf("expected one _nixos failed event naming %q, got %+v", tc.wantInFailed, nixEvents)
			}
			state, err := loadPersistedDeployState(stateDir, "")
			if err != nil {
				t.Fatal(err)
			}
			if kept := len(state.hashesFor(NixosStateKey)) > 0; kept != tc.wantApplied {
				t.Errorf("_nixos hashes kept = %v, want %v", kept, tc.wantApplied)
			}
			if len(state.NixOSRebuildInFlight) != 0 {
				t.Errorf("expected the in-flight marker cleared, got %v", state.NixOSRebuildInFlight)
			}
			if deployed := slices.ContainsFunc(runner.calls, func(c runCall) bool {
				return c.name == "docker" && slices.Contains(c.args, "up")
			}); deployed != tc.wantApplied {
				t.Errorf("stack phase reached = %v, want %v; calls=%v", deployed, tc.wantApplied, runner.calls)
			}

			// The next sync rebuilds again only when the switch did not apply, once the backoff is over.
			clock.Advance(preStartBackoffBase)
			d.DeployAllStacks(context.Background(), cfg)
			attempts := 0
			for _, c := range runner.calls {
				if c.name == "systemd-run" && slices.Contains(c.args, "nixos-rebuild") {
					attempts++
				}
			}
			if wantAttempts := map[bool]int{true: 1, false: 2}[tc.wantApplied]; attempts != wantAttempts {
				t.Errorf("rebuild attempts over two syncs = %d, want %d", attempts, wantAttempts)
			}
		})
	}
}

// A paused _nixos queues without rebuilding or pre-saving hashes; the stacks still deploy.
func TestRebuildNixOS_PausedQueuesWithoutRebuilding(t *testing.T) {
	baseDir := t.TempDir()
	writeFile(t, filepath.Join(baseDir, "flake.nix"), "{ }")

	runner := &recordingRunner{}
	q := autosync.NewQueue()
	var nixStatuses []events.Status
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: t.TempDir(), Autosync: autosync.NewController(off(), nil), Queue: q,
		EventSink: func(e events.DeployEvent) {
			if e.Stack == NixosStateKey {
				nixStatuses = append(nixStatuses, e.Status)
			}
		}})
	state := newEmptyState()

	enabled := true
	cfg := &config.Config{NixOSRebuild: &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles}}

	if ok := d.rebuildNixOSIfChanged(context.Background(), cfg, state); !ok {
		t.Fatal("a paused _nixos must not abort the stack deploys")
	}
	if !slices.Equal(nixStatuses, []events.Status{events.StatusQueued}) {
		t.Errorf("want one queued _nixos event, got %v", nixStatuses)
	}
	if nixosRebuildCalled(runner.calls) {
		t.Error("a paused _nixos must not rebuild")
	}
	if len(state.hashesFor(NixosStateKey)) != 0 || len(state.NixOSRebuildInFlight) != 0 {
		t.Error("a paused _nixos must not pre-save hashes or mark a rebuild in flight")
	}
	if q.Count() != 1 {
		t.Errorf("queue count = %d, want 1", q.Count())
	}
}

func TestRebuildNixOS_ReconcileWithoutChangeEmitsNoSkipped(t *testing.T) {
	baseDir := t.TempDir()
	nixFile := filepath.Join(baseDir, "flake.nix")
	writeFile(t, nixFile, "{ }")

	var nixStatuses []events.Status
	d := New(Config{Runner: &recordingRunner{}, Outputter: &recordingRunner{}, RepoDir: baseDir, StateDir: recordedSuccessDir(t), EventSink: func(e events.DeployEvent) {
		if e.Stack == NixosStateKey {
			nixStatuses = append(nixStatuses, e.Status)
		}
	}})
	currentHashes, _ := nixos.HashFiles(baseDir)
	state := newEmptyState()
	state.recordStack(NixosStateKey, currentHashes)
	state.markNixOSRebuildInFlight([]string{nixFile})

	enabled := true
	cfg := &config.Config{NixOSRebuild: &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles}}

	d.rebuildNixOSIfChanged(context.Background(), cfg, state)

	if !slices.Equal(nixStatuses, []events.Status{events.StatusSuccess}) {
		t.Errorf("want only the reconciled success, got %v", nixStatuses)
	}
}

func TestRebuildNixOS_ReconcileThenRebuildsANewerChange(t *testing.T) {
	baseDir := t.TempDir()
	nixFile := filepath.Join(baseDir, "flake.nix")
	writeFile(t, nixFile, "{ }")

	runner := &recordingRunner{}
	var nixStatuses []events.Status
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: baseDir, StateDir: recordedSuccessDir(t), EventSink: func(e events.DeployEvent) {
		if e.Stack == NixosStateKey {
			nixStatuses = append(nixStatuses, e.Status)
		}
	}})
	interruptedHashes, _ := nixos.HashFiles(baseDir)
	state := newEmptyState()
	state.recordStack(NixosStateKey, interruptedHashes)
	state.markNixOSRebuildInFlight([]string{nixFile})
	writeFile(t, nixFile, "{ newer = true; }")

	enabled := true
	cfg := &config.Config{NixOSRebuild: &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles}}

	if ok := d.rebuildNixOSIfChanged(context.Background(), cfg, state); !ok {
		t.Fatal("the fresh rebuild succeeded, the run must not abort")
	}
	if !slices.Equal(nixStatuses, []events.Status{events.StatusSuccess, events.StatusSuccess}) {
		t.Errorf("want the reconciled success then the fresh rebuild's success, got %v", nixStatuses)
	}
	if !nixosRebuildCalled(runner.calls) {
		t.Error("a change after the interrupted rebuild must rebuild")
	}
	if len(state.NixOSRebuildInFlight) != 0 {
		t.Error("the completed fresh rebuild must clear the in-flight marker")
	}
}

// standingEnv is a deployer with one stack and a nixos rebuild, recording every published set of standing failures.
func standingEnv(t *testing.T, runner *recordingRunner) (d *Deployer, cfg *config.Config, clock *testClock, repoDir string, published *[][]string) {
	t.Helper()
	repoDir = t.TempDir()
	writeFile(t, filepath.Join(repoDir, "flake.nix"), "{ }")
	stackDir := filepath.Join(repoDir, "modules", "gitea")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeWithImage("nginx:1.25"))

	clock = newTestClock()
	published = &[][]string{}
	d = New(Config{
		Runner: runner, Outputter: runner, RepoDir: repoDir, StateDir: t.TempDir(), Now: clock.Now,
		StackSetSink: func() { *published = append(*published, d.StandingFailures()) },
	})
	enabled := true
	cfg = &config.Config{
		RepoURL:       "ssh://git@example.com/repo.git",
		StacksBaseDir: filepath.Join(repoDir, "modules"),
		Stacks:        []config.Stack{{Name: "gitea"}},
		NixOSRebuild:  &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles},
	}
	return d, cfg, clock, repoDir, published
}

func TestStandingFailures_NixOSStandsThroughTheHoldUntilARebuildSucceeds(t *testing.T) {
	runner := &recordingRunner{errOnCommand: "switch"}
	d, cfg, clock, repoDir, published := standingEnv(t, runner)

	d.DeployAllStacks(context.Background(), cfg)
	// Backing off: the run reports held and the failure still stands.
	d.DeployAllStacks(context.Background(), cfg)
	if got := d.StandingFailures(); !slices.Equal(got, []string{NixosStateKey}) {
		t.Fatalf("StandingFailures = %v, want [_nixos]", got)
	}

	runner.errOnCommand = ""
	writeFile(t, filepath.Join(repoDir, "flake.nix"), "{ fixed }")
	clock.Advance(preStartBackoffBase)
	d.DeployAllStacks(context.Background(), cfg)

	if got := d.StandingFailures(); len(got) != 0 {
		t.Fatalf("StandingFailures = %v, want none after a successful rebuild", got)
	}
	if want := [][]string{{NixosStateKey}, {}}; !slices.EqualFunc(*published, want, slices.Equal[[]string]) {
		t.Errorf("published %v, want %v", *published, want)
	}
}

func TestStandingFailures_SeededNixOSFailureEndsWhenNothingIsLeftToRebuild(t *testing.T) {
	for _, tc := range []struct {
		name  string
		error string
		want  []string
	}{
		{name: "a failed rebuild", error: "nixos-rebuild switch failed", want: []string{}},
		{name: "failed units outlive an unchanged system", error: nixos.ErrActivatedUnitsFailed.Error(), want: []string{NixosStateKey}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, cfg, _, repoDir, _ := standingEnv(t, &recordingRunner{})
			d.DeployAllStacks(context.Background(), cfg)

			d.SeedNixOSFailure(tc.error)
			if got := d.StandingFailures(); !slices.Equal(got, []string{NixosStateKey}) {
				t.Fatalf("after the seed: StandingFailures = %v, want [_nixos]", got)
			}
			d.DeployAllStacks(context.Background(), cfg)

			if got := d.StandingFailures(); !slices.Equal(got, tc.want) {
				t.Errorf("after an unchanged run in %s: StandingFailures = %v, want %v", repoDir, got, tc.want)
			}
		})
	}
}

// A phase that aborts before the rebuild stands too: it failed, though nothing was switched.
func TestStandingFailures_ListsAPhaseThatCouldNotMeasureTheSystem(t *testing.T) {
	for _, tc := range []struct {
		name    string
		breakIt func(d *Deployer, cfg *config.Config, runner *recordingRunner)
	}{
		{name: "the nix files cannot be hashed", breakIt: func(d *Deployer, _ *config.Config, _ *recordingRunner) {
			d.repoDir = filepath.Join(d.repoDir, "gone")
		}},
		{name: "the system derivation cannot be evaluated", breakIt: func(_ *Deployer, cfg *config.Config, runner *recordingRunner) {
			cfg.NixOSRebuild.ChangeDetection = config.NixOSChangeDetectionDerivation
			runner.outputFn = func(int, []string) ([]byte, error) { return nil, errors.New("evaluation failed") }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &recordingRunner{}
			d, cfg, _, _, published := standingEnv(t, runner)
			tc.breakIt(d, cfg, runner)

			d.DeployAllStacks(context.Background(), cfg)

			if got := d.StandingFailures(); !slices.Equal(got, []string{NixosStateKey}) {
				t.Fatalf("StandingFailures = %v, want [_nixos]", got)
			}
			if want := [][]string{{NixosStateKey}}; !slices.EqualFunc(*published, want, slices.Equal[[]string]) {
				t.Errorf("published %v, want %v", *published, want)
			}
			if nixosRebuildCalled(runner.calls) {
				t.Error("no rebuild must be dispatched when the system could not be measured")
			}
		})
	}
}
