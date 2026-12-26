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

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

// healConfig writes a stack's compose file under a temp base dir and returns its config.
func healConfig(t *testing.T, stack string) *config.Config {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, stack)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "docker-compose.yml"), composeWithImage("nginx:1.25"))
	return &config.Config{StacksBaseDir: base, Stacks: []config.Stack{{Name: stack}}}
}

// recordDeployed persists the clone's current inputs as the deployed version at commit.
func recordDeployed(t *testing.T, d *Deployer, cfg *config.Config, stack, commit string) {
	t.Helper()
	st, _ := d.effectiveStack(cfg, stack)
	prep, err := d.prepareStackRun(context.Background(), st, cfg.StacksBaseDir, cfg.VarsFile, nil)
	if err != nil {
		t.Fatal(err)
	}
	state := newEmptyState()
	state.LastDeployedCommit = commit
	state.recordStack(stack, prep.currentHashes)
	if err := saveDeployState(d.stateDir, state); err != nil {
		t.Fatal(err)
	}
}

// composeAtUp records the compose file each `up` applied, read during the call since a restored file is removed afterwards.
func composeAtUp(t *testing.T, r *recordingRunner) *[]string {
	t.Helper()
	applied := &[]string{}
	r.failFn = func(dir string, args []string) error {
		if !slices.Contains(args, "up") {
			return nil
		}
		path := filepath.Join(dir, "docker-compose.yml")
		if i := slices.Index(args, "-f"); i >= 0 {
			path = args[i+1]
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("read applied compose file: %v", err)
		}
		*applied = append(*applied, string(content))
		return nil
	}
	return applied
}

func TestHealStack_RunsCorrectiveUpWithoutClaimingRecovery(t *testing.T) {
	r := &recordingRunner{}
	var got []events.DeployEvent
	d := New(Config{Runner: r, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) { got = append(got, e) }})

	cfg := healConfig(t, "web")
	recordDeployed(t, d, cfg, "web", "v1")
	drift := []events.DriftedService{{Name: "web", Status: "unhealthy"}}
	ran, err := d.HealStack(context.Background(), cfg, "web", drift)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ran {
		t.Fatal("expected ran=true when the mutex was free")
	}

	// Exactly one corrective up, and never a --wait health gate or a rollback.
	if len(r.calls) != 1 {
		t.Fatalf("expected exactly one docker call, got %d: %+v", len(r.calls), r.calls)
	}
	want := []string{"compose", "up", "-d", "--remove-orphans"}
	if r.calls[0].name != "docker" || !slices.Equal(r.calls[0].args, want) {
		t.Fatalf("unexpected argv: %s %v", r.calls[0].name, r.calls[0].args)
	}
	assertCommandNotCalled(t, r.calls, "--wait")

	// The healed event waits for EmitHealed; the recorded up above is the positive signal that the heal ran.
	if len(got) != 0 {
		t.Fatalf("HealStack must not emit an event of its own, got %+v", got)
	}
}

// A heal up can start a newer local image, and the update check reads this record (ADR-0054).
func TestHealStack_RecordsTheImagesRunningAfterTheUp(t *testing.T) {
	for name, upFails := range map[string]bool{"up succeeds": false, "up fails part way": true} {
		t.Run(name, func(t *testing.T) {
			r := &recordingRunner{outputFn: outputComposeReads(
				`[{"Name":"web-app-1","Service":"app","Image":"nginx:1.25"}]`,
				`[{"ContainerName":"web-app-1","ID":"sha256:aaaabbbbcccc"}]`,
			)}
			if upFails {
				r.errOnCommand = "up"
			}
			d := New(Config{Runner: r, Outputter: r, StateDir: t.TempDir()})
			cfg := healConfig(t, "web")
			recordDeployed(t, d, cfg, "web", "v1")

			if _, err := d.HealStack(context.Background(), cfg, "web", nil); (err != nil) != upFails {
				t.Fatalf("HealStack error = %v, want failure %v", err, upFails)
			}

			state, err := loadPersistedDeployState(d.stateDir, d.repoDir)
			if err != nil {
				t.Fatal(err)
			}
			want := serviceImageByName{"app": "nginx:1.25@aaaabbbbcccc"}
			if got := state.RunningImages["web"]; !maps.Equal(got, want) {
				t.Errorf("running images = %v, want %v", got, want)
			}
		})
	}
}

func TestEmitHealed_CarriesDriftAndDuration(t *testing.T) {
	var got []events.DeployEvent
	d := New(Config{Runner: &recordingRunner{}, EventSink: func(e events.DeployEvent) { got = append(got, e) }})

	drift := []events.DriftedService{{Name: "web", Status: "unhealthy"}}
	d.EmitHealed("web", 90*time.Second, drift)

	if len(got) != 1 || got[0].Status != events.StatusHealed || got[0].Stack != "web" {
		t.Fatalf("expected one healed event for web, got %+v", got)
	}
	if !slices.Equal(got[0].HealDrift, drift) {
		t.Fatalf("expected healed event to carry drift %+v, got %+v", drift, got[0].HealDrift)
	}
	if got[0].DurationMs != 90000 {
		t.Errorf("duration = %dms, want the time to recovery (90000)", got[0].DurationMs)
	}
	if got[0].ChangedFiles != nil || got[0].Diffs != nil {
		t.Fatalf("a heal carries no changed files or diffs, got files=%v diffs=%v", got[0].ChangedFiles, got[0].Diffs)
	}
}

func TestHealStack_SkipsWhenDeployInProgress(t *testing.T) {
	r := &recordingRunner{}
	d := newDeployerWithRunner(r)
	cfg := healConfig(t, "web")

	// Simulate a deploy already holding the lock.
	d.mu.Lock()
	defer d.mu.Unlock()

	ran, err := d.HealStack(context.Background(), cfg, "web", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ran {
		t.Fatal("expected ran=false while a deploy holds the mutex")
	}
	if len(r.calls) != 0 {
		t.Fatalf("no docker call expected when skipped, got %+v", r.calls)
	}
}

func TestHealStack_ReturnsErrorWithoutHealedEventOnUpFailure(t *testing.T) {
	r := &recordingRunner{errOnCommand: "up"}
	var got []events.DeployEvent
	d := New(Config{Runner: r, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) { got = append(got, e) }})

	cfg := healConfig(t, "web")
	recordDeployed(t, d, cfg, "web", "v1")
	ran, err := d.HealStack(context.Background(), cfg, "web", nil)
	if !ran {
		t.Fatal("expected ran=true: the up was attempted")
	}
	if err == nil || !strings.Contains(err.Error(), `self-heal up "web": simulated error for command: up`) {
		t.Fatalf("err = %v, want it to contain %q", err, `self-heal up "web": simulated error for command: up`)
	}
	// A failed up emits nothing: the engine counts attempts and only heal_exhausted is terminal.
	for _, e := range got {
		if e.Status == events.StatusHealed {
			t.Fatalf("no healed event expected on a failed up, got %+v", got)
		}
	}
}

func TestHealStack_UnknownStack(t *testing.T) {
	r := &recordingRunner{}
	d := newDeployerWithRunner(r)
	cfg := healConfig(t, "web")

	ran, err := d.HealStack(context.Background(), cfg, "nope", nil)
	if !ran || err == nil {
		t.Fatalf("expected ran=true and an error for an unknown stack, got ran=%v err=%v", ran, err)
	}
	if len(r.calls) != 0 {
		t.Fatalf("no docker call expected for an unknown stack, got %+v", r.calls)
	}
}

// A paused stack heals back to the version it runs, never forward to the queued one (S2, ADR-0029).
func TestHealStack_PausedStackWithQueuedChangeRestoresDeployedVersion(t *testing.T) {
	d, r, q, _ := pausedDeployer(t)
	d.stateDir = t.TempDir()
	cfg := healConfig(t, "web")
	composePath := filepath.Join(cfg.StacksBaseDir, "web", "docker-compose.yml")
	d.commitReader = &fakeCommitReader{files: map[string][]byte{"v1:" + composePath: []byte(composeWithImage("nginx:1.25"))}}
	recordDeployed(t, d, cfg, "web", "v1")

	// A merge lands while paused: the change is queued, not deployed.
	writeFile(t, composePath, composeWithImage("nginx:1.27"))
	state, err := loadPersistedDeployState(d.stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.deployStackIfChanged(context.Background(), cfg.Stacks[0], cfg.StacksBaseDir, "", nil, state); err != nil {
		t.Fatal(err)
	}
	if !q.Has("web") {
		t.Fatal("precondition: expected the change to be queued")
	}

	applied := composeAtUp(t, r)
	ran, err := d.HealStack(context.Background(), cfg, "web", nil)
	if !ran || err != nil {
		t.Fatalf("expected the heal to run, got ran=%v err=%v", ran, err)
	}
	if want := []string{composeWithImage("nginx:1.25")}; !slices.Equal(*applied, want) {
		t.Fatalf("heal applied %q, want the deployed version %q", *applied, want)
	}
}

// A held change (ADR-0062) is not re-applied by a heal; the rolled-back version is restored (S2).
func TestHealStack_HeldStackRestoresDeployedVersion(t *testing.T) {
	r := &recordingRunner{}
	cfg := healConfig(t, "web")
	composePath := filepath.Join(cfg.StacksBaseDir, "web", "docker-compose.yml")
	cr := &fakeCommitReader{files: map[string][]byte{"v1:" + composePath: []byte(composeWithImage("nginx:1.25"))}}
	d := New(Config{Runner: r, CommitReader: cr, StateDir: t.TempDir()})
	recordDeployed(t, d, cfg, "web", "v1")

	// The new version fails its up and is rolled back, which holds it.
	writeFile(t, composePath, composeWithImage("nginx:broken"))
	r.failFn = func(dir string, args []string) error {
		if slices.Contains(args, "up") && !slices.Contains(args, "-f") {
			return errors.New("container exited")
		}
		return nil
	}
	state, err := loadPersistedDeployState(d.stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.deployStackIfChanged(context.Background(), cfg.Stacks[0], cfg.StacksBaseDir, "", nil, state); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("precondition: expected a rollback, got %v", err)
	}
	if _, held := state.heldFor("web"); !held {
		t.Fatal("precondition: expected the failed change to be held")
	}
	if err := saveDeployState(d.stateDir, state); err != nil {
		t.Fatal(err)
	}

	applied := composeAtUp(t, r)
	ran, err := d.HealStack(context.Background(), cfg, "web", nil)
	if !ran || err != nil {
		t.Fatalf("expected the heal to run, got ran=%v err=%v", ran, err)
	}
	if want := []string{composeWithImage("nginx:1.25")}; !slices.Equal(*applied, want) {
		t.Fatalf("heal applied %q, want the rolled-back version %q", *applied, want)
	}
}

// A pending change outside the compose file defers the heal: ran=false, no docker call.
func TestHealStack_DefersWhenAnotherInputHasAPendingChange(t *testing.T) {
	r := &recordingRunner{}
	cfg := healConfig(t, "web")
	envFile := filepath.Join(cfg.StacksBaseDir, "web", "app.env")
	writeFile(t, envFile, "TAG=1\n")
	cfg.Stacks[0].EnvFiles = []string{envFile}
	d := New(Config{Runner: r, CommitReader: &fakeCommitReader{}, StateDir: t.TempDir()})
	recordDeployed(t, d, cfg, "web", "v1")

	writeFile(t, envFile, "TAG=2\n")
	ran, err := d.HealStack(context.Background(), cfg, "web", nil)
	if ran || !errors.Is(err, ErrHealDeferred) {
		t.Fatalf("expected a deferred heal (ran=false, ErrHealDeferred), got ran=%v err=%v", ran, err)
	}
	if !strings.Contains(err.Error(), "app.env") {
		t.Errorf("expected the deferral to name the pending file, got %v", err)
	}
	if len(r.calls) != 0 {
		t.Fatalf("no docker call expected for a deferred heal, got %+v", r.calls)
	}
}

// The deferral cases that leave nothing to restore from.
func TestHealStack_DefersWithoutADeployedVersionToRestore(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, d *Deployer, cfg *config.Config)
	}{
		{"nothing recorded", func(*testing.T, *Deployer, *config.Config) {}},
		{"compose changed, no base commit", func(t *testing.T, d *Deployer, cfg *config.Config) {
			recordDeployed(t, d, cfg, "web", "")
			writeFile(t, filepath.Join(cfg.StacksBaseDir, "web", "docker-compose.yml"), composeWithImage("nginx:1.27"))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &recordingRunner{}
			cfg := healConfig(t, "web")
			d := New(Config{Runner: r, CommitReader: &fakeCommitReader{}, StateDir: t.TempDir()})
			tc.setup(t, d, cfg)

			ran, err := d.HealStack(context.Background(), cfg, "web", nil)
			if ran || !errors.Is(err, ErrHealDeferred) {
				t.Fatalf("expected a deferred heal, got ran=%v err=%v", ran, err)
			}
			if len(r.calls) != 0 {
				t.Fatalf("no docker call expected for a deferred heal, got %+v", r.calls)
			}
		})
	}
}

// An unreadable base commit is a failed attempt, not a deferral, so heal_exhausted can report it.
func TestHealStack_CountsAnUnreadableBaseCommitAsAFailedAttempt(t *testing.T) {
	r := &recordingRunner{}
	cfg := healConfig(t, "web")
	d := New(Config{Runner: r, CommitReader: &fakeCommitReader{fileErr: errors.New("object not found")}, StateDir: t.TempDir()})
	recordDeployed(t, d, cfg, "web", "v1")
	writeFile(t, filepath.Join(cfg.StacksBaseDir, "web", "docker-compose.yml"), composeWithImage("nginx:1.27"))

	ran, err := d.HealStack(context.Background(), cfg, "web", nil)
	if !ran || err == nil || errors.Is(err, ErrHealDeferred) {
		t.Fatalf("expected ran=true with a plain error, got ran=%v err=%v", ran, err)
	}
	if len(r.calls) != 0 {
		t.Fatalf("no docker call expected without a restorable compose file, got %+v", r.calls)
	}
}

// failedOverV1 records db at v1 (postgres:16), then fails postgres:17 with the given policy and container health.
func failedOverV1(t *testing.T, policy config.RollbackPolicy, health string) (*Deployer, *recordingRunner, *config.Config) {
	t.Helper()
	r := &recordingRunner{}
	cfg := healConfig(t, "db")
	cfg.Stacks[0].Rollback = &policy
	composePath := filepath.Join(cfg.StacksBaseDir, "db", "docker-compose.yml")
	v1 := composeWithHealthcheck("postgres:16")
	writeFile(t, composePath, v1)
	reader := &fakeCommitReader{head: "v1", files: map[string][]byte{"v1:" + composePath: []byte(v1)}}
	clock := newTestClock()
	current := "healthy"
	r.outputFn = func(_ int, args []string) ([]byte, error) {
		if !isReadinessRead(args) {
			return nil, nil
		}
		clock.Advance(time.Hour) // one undecided read uses up the gate
		return psArray(appContainer("running", current, 0)), nil
	}
	d := New(Config{Runner: r, Outputter: r, CommitReader: reader, StateDir: t.TempDir(), Now: clock.Now, RolloutPollInterval: time.Nanosecond})
	d.DeployAllStacks(context.Background(), cfg)

	writeFile(t, composePath, composeWithHealthcheck("postgres:17"))
	reader.head, current = "v2", health
	d.DeployAllStacks(context.Background(), cfg)
	if h, held := d.HeldStacks()["db"]; !held || h.Status != events.StatusFailed {
		t.Fatalf("setup: held = %+v (%t), want a failed hold", h, held)
	}
	return d, r, cfg
}

// Starting the old version over data the new one may have migrated is what the skipped restore prevents (ADR-0050, ADR-0074).
func TestHealStack_DefersWhenTheRestoreWasSkipped(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy config.RollbackPolicy
		health string
	}{
		{"rollback off", config.RollbackNever, "unhealthy"},
		{"major update under patch_only", config.RollbackPatchOnly, "unhealthy"},
		{"still starting", config.RollbackAlways, "starting"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, r, cfg := failedOverV1(t, tc.policy, tc.health)
			applied := composeAtUp(t, r)

			ran, err := d.HealStack(context.Background(), cfg, "db", nil)
			if ran || !errors.Is(err, ErrHealDeferred) {
				t.Errorf("ran=%v err=%v, want a deferred heal (ran=false, ErrHealDeferred)", ran, err)
			}
			if err != nil && !strings.Contains(err.Error(), "its rollback was skipped") {
				t.Errorf("err = %v, want it to name the skipped rollback", err)
			}
			if len(*applied) != 0 {
				t.Errorf("self-heal applied %q over the failed version", *applied)
			}
		})
	}
}

// The version left running outlives its hold: a fix that fails before start must not let a heal go back either.
func TestHealStack_DefersAfterAFixFailedBeforeStart(t *testing.T) {
	d, r, cfg := failedOverV1(t, config.RollbackNever, "unhealthy")
	writeFile(t, filepath.Join(cfg.StacksBaseDir, "db", "docker-compose.yml"), composeWithHealthcheck("postgres:17.1"))
	r.errOnCommand = "pull"
	d.DeployAllStacks(context.Background(), cfg)
	if h := d.HeldStacks()["db"]; h.Attempts != 1 {
		t.Fatalf("setup: held = %+v, want a first failure before start", h)
	}
	applied := composeAtUp(t, r)

	ran, err := d.HealStack(context.Background(), cfg, "db", nil)
	if ran || !errors.Is(err, ErrHealDeferred) {
		t.Errorf("ran=%v err=%v, want a deferred heal", ran, err)
	}
	if len(*applied) != 0 {
		t.Errorf("self-heal applied %q over the failed version", *applied)
	}
}

// With the change reverted, Git asks for exactly the recorded version, so the heal runs although the failed one was left running.
func TestHealStack_RunsFromTheCloneOnceTheUnrestoredChangeIsReverted(t *testing.T) {
	d, r, cfg := failedOverV1(t, config.RollbackNever, "unhealthy")
	v1 := composeWithHealthcheck("postgres:16")
	writeFile(t, filepath.Join(cfg.StacksBaseDir, "db", "docker-compose.yml"), v1)
	state, err := loadPersistedDeployState(d.stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !state.Unrestored["db"] {
		t.Fatal("setup: the failed version must be recorded as left running")
	}
	applied := composeAtUp(t, r)

	ran, err := d.HealStack(context.Background(), cfg, "db", nil)
	if !ran || err != nil {
		t.Fatalf("ran=%v err=%v, want the heal to run", ran, err)
	}
	if want := []string{v1}; !slices.Equal(*applied, want) {
		t.Errorf("heal applied %q, want the recorded version %q", *applied, want)
	}
}

// healOverrideEnv is stack "web" deployed at v1 with the given override, "" for none, tracked in Git or not.
func healOverrideEnv(t *testing.T, override string, tracked bool) (d *Deployer, r *recordingRunner, cfg *config.Config, overridePath string) {
	t.Helper()
	r = &recordingRunner{}
	cfg = healConfig(t, "web")
	dir := filepath.Join(cfg.StacksBaseDir, "web")
	overridePath = filepath.Join(dir, overrideName)
	cr := &fakeCommitReader{files: map[string][]byte{"v1:" + filepath.Join(dir, "docker-compose.yml"): []byte(composeWithImage("nginx:1.25"))}}
	if override != "" {
		writeFile(t, overridePath, override)
		if tracked {
			cr.files["v1:"+overridePath] = []byte(override)
		}
	}
	d = New(Config{Runner: r, CommitReader: cr, RepoDir: cfg.StacksBaseDir, StateDir: t.TempDir()})
	recordDeployed(t, d, cfg, "web", "v1")
	return d, r, cfg, overridePath
}

// restoredFiles records the content of every -f file of each `up`.
func restoredFiles(t *testing.T, r *recordingRunner) *[]string {
	t.Helper()
	contents := &[]string{}
	r.failFn = func(_ string, args []string) error {
		if !slices.Contains(args, "up") {
			return nil
		}
		for i, arg := range args {
			if arg != "-f" {
				continue
			}
			content, err := os.ReadFile(args[i+1])
			if err != nil {
				t.Errorf("read applied compose file: %v", err)
			}
			*contents = append(*contents, string(content))
		}
		return nil
	}
	return contents
}

func TestHealStack_RestoresTheRecordedOverrideWhileItsChangeIsPending(t *testing.T) {
	for _, tc := range []struct {
		name     string
		recorded string
		pend     func(t *testing.T, d *Deployer, path string)
		want     []string
	}{
		{"override changed", oldOverride, func(t *testing.T, _ *Deployer, path string) { writeFile(t, path, newOverride) },
			[]string{composeWithImage("nginx:1.25"), oldOverride}},
		{"override and compose file changed", oldOverride, func(t *testing.T, _ *Deployer, path string) {
			writeFile(t, path, newOverride)
			writeFile(t, filepath.Join(filepath.Dir(path), "docker-compose.yml"), composeWithImage("nginx:1.27"))
		}, []string{composeWithImage("nginx:1.25"), oldOverride}},
		{"override deleted", oldOverride, func(t *testing.T, _ *Deployer, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}, []string{composeWithImage("nginx:1.25"), oldOverride}},
		{"override added", "", func(t *testing.T, d *Deployer, path string) {
			writeFile(t, path, newOverride)
			d.commitReader.(*fakeCommitReader).files["HEAD:"+path] = []byte(newOverride)
		}, []string{composeWithImage("nginx:1.25")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, r, cfg, path := healOverrideEnv(t, tc.recorded, true)
			tc.pend(t, d, path)

			got := restoredFiles(t, r)
			ran, err := d.HealStack(context.Background(), cfg, "web", nil)
			if !ran || err != nil {
				t.Fatalf("expected the heal to run, got ran=%v err=%v", ran, err)
			}
			if !slices.Equal(*got, tc.want) {
				t.Errorf("heal applied %q, want the recorded version %q", *got, tc.want)
			}
		})
	}
}

// State written before overrides were tracked names none, but the base commit holds it.
func TestHealStack_RestoresAnOverrideTheStateDoesNotRecordYet(t *testing.T) {
	d, r, cfg, path := healOverrideEnv(t, oldOverride, true)
	state, err := loadPersistedDeployState(d.stateDir, d.repoDir)
	if err != nil {
		t.Fatal(err)
	}
	delete(state.Stacks["web"], path)
	if err := saveDeployState(d.stateDir, state); err != nil {
		t.Fatal(err)
	}

	got := restoredFiles(t, r)
	ran, err := d.HealStack(context.Background(), cfg, "web", nil)
	if !ran || err != nil {
		t.Fatalf("expected the heal to run, got ran=%v err=%v", ran, err)
	}
	if want := []string{composeWithImage("nginx:1.25"), oldOverride}; !slices.Equal(*got, want) {
		t.Errorf("heal applied %q, want %q", *got, want)
	}
}

// Git holds no old version of an untracked override, so a heal would apply the pending one.
func TestHealStack_DefersWhenAnUntrackedOverrideHasAPendingChange(t *testing.T) {
	for _, tc := range []struct {
		name     string
		recorded string
		pend     func(t *testing.T, path string)
	}{
		{"changed", oldOverride, func(t *testing.T, path string) { writeFile(t, path, newOverride) }},
		{"added", "", func(t *testing.T, path string) { writeFile(t, path, newOverride) }},
		{"deleted", oldOverride, func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, r, cfg, path := healOverrideEnv(t, tc.recorded, false)
			tc.pend(t, path)

			ran, err := d.HealStack(context.Background(), cfg, "web", nil)
			if ran || !errors.Is(err, ErrHealDeferred) {
				t.Fatalf("expected a deferred heal, got ran=%v err=%v", ran, err)
			}
			if !strings.Contains(err.Error(), overrideName) {
				t.Errorf("expected the deferral to name the override, got %v", err)
			}
			if len(r.calls) != 0 {
				t.Fatalf("no docker call expected for a deferred heal, got %+v", r.calls)
			}
		})
	}
}

// A heal ups the clone as it is, so a Dockerfile change it does not see would be built unasked.
func TestHealStack_DefersOnAPendingDockerfileUnderAnUnresolvedOverride(t *testing.T) {
	for name, key := range unresolvedBuildOverrides {
		t.Run(name, func(t *testing.T) {
			r := &recordingRunner{}
			cfg := healConfig(t, "web")
			dir := filepath.Join(cfg.StacksBaseDir, "web")
			dockerfile := filepath.Join(dir, "img", "Dockerfile")
			if err := os.MkdirAll(filepath.Dir(dockerfile), 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir, "docker-compose.yml"), imgBuild)
			writeFile(t, filepath.Join(dir, overrideName), overrideOfBuild(key))
			writeFile(t, dockerfile, "FROM alpine:3.20\n")
			d := New(Config{Runner: r, CommitReader: &fakeCommitReader{}, RepoDir: cfg.StacksBaseDir, StateDir: t.TempDir()})
			recordDeployed(t, d, cfg, "web", "v1")
			writeFile(t, dockerfile, "FROM alpine:3.21\n")

			ran, err := d.HealStack(context.Background(), cfg, "web", nil)
			if ran || !errors.Is(err, ErrHealDeferred) || !strings.Contains(err.Error(), "img/Dockerfile") {
				t.Fatalf("ran=%v err=%v, want a deferred heal naming the Dockerfile", ran, err)
			}
			if len(r.calls) != 0 {
				t.Errorf("no docker call expected, got %+v", r.calls)
			}
		})
	}
}
