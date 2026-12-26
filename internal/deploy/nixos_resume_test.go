package deploy

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/nixos"
)

// rebuildResultName is the unit's completion record in state_dir.
const rebuildResultName = "nixos-rebuild.result"

// interruptedEnv is a restarted skipper that finds the marker and pre-saved hashes of an earlier rebuild.
type interruptedEnv struct {
	d        *Deployer
	cfg      *config.Config
	state    *persistedState
	runner   *recordingRunner
	stateDir string
	statuses *[]events.Status
}

// newInterruptedEnv builds it; an empty result leaves no completion record.
func newInterruptedEnv(t *testing.T, result string) interruptedEnv {
	t.Helper()
	repoDir := t.TempDir()
	nixFile := filepath.Join(repoDir, "flake.nix")
	writeFile(t, nixFile, "{ }")
	stateDir := t.TempDir()
	if result != "" {
		writeFile(t, filepath.Join(stateDir, rebuildResultName), result+"\n")
	}
	runner := &recordingRunner{}
	statuses := &[]events.Status{}
	d := New(Config{Runner: runner, Outputter: runner, RepoDir: repoDir, StateDir: stateDir, EventSink: func(e events.DeployEvent) {
		if e.Stack == NixosStateKey {
			*statuses = append(*statuses, e.Status)
		}
	}})
	hashes, err := nixos.HashFiles(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	state := newEmptyState()
	state.recordStack(NixosStateKey, hashes)
	state.markNixOSRebuildInFlight([]string{nixFile})
	enabled := true
	cfg := &config.Config{NixOSRebuild: &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles}}
	return interruptedEnv{d: d, cfg: cfg, state: state, runner: runner, stateDir: stateDir, statuses: statuses}
}

func (e interruptedEnv) run(t *testing.T) bool {
	t.Helper()
	return e.d.rebuildNixOSIfChanged(context.Background(), e.cfg, e.state)
}

func TestRebuildNixOS_RunsACutOffRebuildAgain(t *testing.T) {
	for name, result := range map[string]string{
		"no record (power cut)": "",
		"stopped by a shutdown": "success killed TERM id",
		"runtime limit":         "timeout killed TERM id",
		"failed while we were":  "exit-code exited 1 id",
		"unreadable record":     "garbage",
	} {
		t.Run(name, func(t *testing.T) {
			env := newInterruptedEnv(t, result)

			if !env.run(t) {
				t.Fatal("the repeated rebuild succeeded, the run must not abort")
			}

			if want := []events.Status{events.StatusFailed, events.StatusSuccess}; !slices.Equal(*env.statuses, want) {
				t.Errorf("statuses = %v, want %v", *env.statuses, want)
			}
			if !nixosRebuildCalled(env.runner.calls) {
				t.Error("a rebuild that did not run to its end must run again")
			}
			if len(env.state.NixOSRebuildInFlight) != 0 {
				t.Error("the repeated rebuild must clear the marker")
			}
		})
	}
}

func TestRebuildNixOS_CutOffRebuildStaysDueWhilePaused(t *testing.T) {
	env := newInterruptedEnv(t, "")
	off := false
	env.d.autosync = autosync.NewController(&off, nil)

	env.run(t)

	if want := []events.Status{events.StatusFailed, events.StatusQueued}; !slices.Equal(*env.statuses, want) {
		t.Fatalf("statuses = %v, want %v", *env.statuses, want)
	}
	persisted, err := loadPersistedDeployState(env.stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	env.d.autosync = nil
	env.state = persisted
	env.run(t)
	if !nixosRebuildCalled(env.runner.calls) {
		t.Error("the persisted state must still ask for the rebuild")
	}
}

// A unit stopped while skipper lives reads inactive with Result=success.
func TestRebuildNixOS_StoppedUnitIsNotASuccess(t *testing.T) {
	env := newInterruptedEnv(t, "")
	env.state = newEmptyState()
	stop := true
	env.d.runner = stoppedUnitRunner{recordingRunner: env.runner, stop: &stop}

	if env.run(t) {
		t.Fatal("a stopped rebuild must abort the stack deploys")
	}
	if want := []events.Status{events.StatusFailed}; !slices.Equal(*env.statuses, want) {
		t.Fatalf("statuses = %v, want %v", *env.statuses, want)
	}

	stop = false
	if !env.run(t) {
		t.Fatal("the next run must rebuild at once, without a backoff")
	}
	if want := []events.Status{events.StatusFailed, events.StatusSuccess}; !slices.Equal(*env.statuses, want) {
		t.Errorf("statuses = %v, want %v", *env.statuses, want)
	}
}

// stoppedUnitRunner records that the unit was stopped by a signal.
type stoppedUnitRunner struct {
	*recordingRunner
	stop *bool
}

func (r stoppedUnitRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) error {
	if err := r.recordingRunner.Run(ctx, dir, env, name, args...); err != nil {
		return err
	}
	if name == "systemd-run" && *r.stop {
		return writeRebuildResult(args, "success killed TERM id")
	}
	return nil
}

// A record left by an earlier rebuild must not vouch for the next one.
func TestRebuildNixOS_RemovesTheOldRecordBeforeTheMarker(t *testing.T) {
	env := newInterruptedEnv(t, "success exited 0 old")
	env.state = newEmptyState()
	env.runner.errOnCommand = "switch"
	path := filepath.Join(env.stateDir, rebuildResultName)

	env.run(t)

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("old record still there (err = %v)", err)
	}
}
