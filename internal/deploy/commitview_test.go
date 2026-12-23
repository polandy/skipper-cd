package deploy

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
)

// twoStackConfig is healConfig for stack a, plus a second stack b.
func twoStackConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg := healConfig(t, "a")
	dir := filepath.Join(cfg.StacksBaseDir, "b")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "docker-compose.yml"), composeWithImage("nginx:1.25"))
	cfg.Stacks = append(cfg.Stacks, config.Stack{Name: "b"})
	return cfg
}

func assertLastRun(t *testing.T, d *Deployer, want RunResult) {
	t.Helper()
	got, ok := d.LastRun()
	if !ok || got != want {
		t.Errorf("LastRun() = %+v, %v; want %+v, true", got, ok, want)
	}
}

func assertCommitBases(t *testing.T, d *Deployer, want map[string]string) {
	t.Helper()
	if got := d.CurrentCommitBases(); !maps.Equal(got, want) {
		t.Errorf("CurrentCommitBases() = %v, want %v", got, want)
	}
}

func TestCommitBases_FailedStackKeepsItsCommitWhileOthersMove(t *testing.T) {
	r := &recordingRunner{}
	cr := &fakeCommitReader{head: "c1"}
	cfg := twoStackConfig(t)
	stateDir := t.TempDir()
	d := New(Config{Runner: r, CommitReader: cr, StateDir: stateDir})
	if got, ok := d.LastRun(); ok {
		t.Fatalf("LastRun() before the first run = %+v, true; want false", got)
	}
	d.DeployAllStacks(context.Background(), cfg)
	assertCommitBases(t, d, map[string]string{"a": "c1", "b": "c1"})

	cr.head = "c2"
	writeFile(t, filepath.Join(cfg.StacksBaseDir, "a", "docker-compose.yml"), composeWithImage("nginx:1.27"))
	r.errOnCommand = "pull"
	d.DeployAllStacks(context.Background(), cfg)

	want := map[string]string{"a": "c1", "b": "c2"}
	assertCommitBases(t, d, want)
	assertLastRun(t, d, RunResult{Head: "c2"})
	assertCommitBases(t, New(Config{Runner: r, CommitReader: cr, StateDir: stateDir}), want)
}

// A stack's base is readable while the run is still busy with the next stack.
func TestCommitBases_PublishedAfterEachStack(t *testing.T) {
	r := &recordingRunner{}
	cr := &fakeCommitReader{head: "c1"}
	cfg := twoStackConfig(t)
	d := New(Config{Runner: r, CommitReader: cr, StateDir: t.TempDir()})
	d.DeployAllStacks(context.Background(), cfg)

	cr.head = "c2"
	writeFile(t, filepath.Join(cfg.StacksBaseDir, "b", "docker-compose.yml"), composeWithImage("nginx:1.27"))
	var during map[string]string
	r.onRunStart = func(args []string) {
		if slices.Contains(args, "up") {
			during = d.CurrentCommitBases()
		}
	}
	d.DeployAllStacks(context.Background(), cfg)

	if want := map[string]string{"a": "c2", "b": "c1"}; !maps.Equal(during, want) {
		t.Errorf("bases during b's up = %v, want %v", during, want)
	}
}

func TestCommitBases_NewStackThatNeverDeployedHasNone(t *testing.T) {
	r := &recordingRunner{errOnCommand: "up"}
	d := New(Config{Runner: r, CommitReader: &fakeCommitReader{head: "c1"}, StateDir: t.TempDir()})

	d.DeployAllStacks(context.Background(), healConfig(t, "a"))

	assertLastRun(t, d, RunResult{Head: "c1"})
	assertCommitBases(t, d, map[string]string{})
}

func TestLastRun_NamesWhatAbortedTheRun(t *testing.T) {
	d := New(Config{Runner: &recordingRunner{}, CommitReader: &fakeCommitReader{head: "c1"}, StateDir: t.TempDir()})
	cfg := healConfig(t, "a")

	cfg.VarsFile = filepath.Join(t.TempDir(), "missing.env")
	d.DeployAllStacks(context.Background(), cfg)
	assertLastRun(t, d, RunResult{Head: "c1", AbortedBy: AbortedByVarsFile})

	cfg.VarsFile = ""
	cfg.StackDiscovery = true
	cfg.StacksBaseDir = filepath.Join(t.TempDir(), "missing")
	d.DeployAllStacks(context.Background(), cfg)
	assertLastRun(t, d, RunResult{Head: "c1", AbortedBy: ConfigStateKey})
}

func TestLastRun_CancelledRunIsNotReported(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &recordingRunner{}
	d := New(Config{Runner: r, CommitReader: &fakeCommitReader{head: "c1"}, StateDir: t.TempDir()})
	cfg := healConfig(t, "a")
	// Not a bootstrap run, which returns before the run's end when cancelled.
	recordDeployed(t, d, cfg, "a", "c0")
	writeFile(t, filepath.Join(cfg.StacksBaseDir, "a", "docker-compose.yml"), composeWithImage("nginx:1.27"))
	r.failFn = func(string, []string) error {
		cancel()
		return context.Canceled
	}

	d.DeployAllStacks(ctx, cfg)

	if len(r.calls) == 0 {
		t.Fatal("no command ran; the run did not start")
	}
	if got, ok := d.LastRun(); ok {
		t.Errorf("LastRun() = %+v, true; want false for a cancelled run", got)
	}
}

func TestIsBlockedReason(t *testing.T) {
	for reason, want := range map[string]bool{
		pendingBlockedPrefix + "db": true,
		"waiting for dependency db": false,
		"":                          false,
	} {
		if got := IsBlockedReason(reason); got != want {
			t.Errorf("IsBlockedReason(%q) = %v, want %v", reason, got, want)
		}
	}
}

func TestLastRun_NewerStateFileIsAConfigAbort(t *testing.T) {
	stateDir := t.TempDir()
	writeRawState(t, stateDir, "version: 99\n")
	d := New(Config{Runner: &recordingRunner{}, CommitReader: &fakeCommitReader{head: "c1"}, StateDir: stateDir})

	d.DeployAllStacks(context.Background(), healConfig(t, "a"))

	assertLastRun(t, d, RunResult{Head: "c1", AbortedBy: ConfigStateKey})
}

func TestLastRun_NixOSPhase(t *testing.T) {
	for _, tc := range []struct {
		name            string
		fails, shutdown bool
		want            RunResult
		reported        bool
		bases           map[string]string
	}{
		{name: "rebuilt, no base for _nixos", want: RunResult{Head: "c1"}, reported: true, bases: map[string]string{"a": "c1"}},
		{name: "failed", fails: true, want: RunResult{Head: "c1", AbortedBy: NixosStateKey}, reported: true},
		{name: "shutdown during the rebuild", fails: true, shutdown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shutdownCtx, requestShutdown := context.WithCancel(context.Background())
			defer requestShutdown()
			cfg := healConfig(t, "a")
			writeFile(t, filepath.Join(cfg.StacksBaseDir, "flake.nix"), "{ }")
			enabled := true
			cfg.NixOSRebuild = &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles}
			r := &recordingRunner{}
			r.failFn = func(_ string, args []string) error {
				if tc.shutdown {
					requestShutdown()
				}
				if tc.fails && !slices.Contains(args, "compose") {
					return errors.New("rebuild failed")
				}
				return nil
			}
			d := New(Config{Runner: r, Outputter: r, CommitReader: &fakeCommitReader{head: "c1"}, RepoDir: cfg.StacksBaseDir, StateDir: t.TempDir(), ShutdownCtx: shutdownCtx})

			d.DeployAllStacks(context.Background(), cfg)

			if len(r.calls) == 0 {
				t.Fatal("no command ran; the rebuild did not start")
			}
			if got, ok := d.LastRun(); ok != tc.reported || got != tc.want {
				t.Errorf("LastRun() = %+v, %v; want %+v, %v", got, ok, tc.want, tc.reported)
			}
			assertCommitBases(t, d, tc.bases)
		})
	}
}
