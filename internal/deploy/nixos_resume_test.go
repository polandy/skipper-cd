package deploy

import (
	"context"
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

// interruptedEnv is a restarted skipper that finds the marker and pre-saved hashes of an earlier rebuild.
type interruptedEnv struct {
	d        *Deployer
	cfg      *config.Config
	state    *persistedState
	runner   *recordingRunner
	stateDir string
	statuses *[]events.Status
}

// startedRecord is what a rebuild cut off under this version leaves (ADR-0025).
const startedRecord = "started"

// newInterruptedEnv builds it; an empty result leaves no record at all.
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

// countedAttempts is what the resumed run saved against _nixos, read before a repeat's success releases it.
func countedAttempts(t *testing.T, runner *recordingRunner, stateDir string) *int {
	t.Helper()
	attempts := new(int)
	runner.onRunStart = func(args []string) {
		if !slices.Contains(args, "switch") {
			return
		}
		state, err := loadPersistedDeployState(stateDir, "")
		if err != nil {
			t.Fatal(err)
		}
		h, _ := state.heldFor(NixosStateKey)
		*attempts = h.Attempts
	}
	return attempts
}

func TestRebuildNixOS_RunsACutOffRebuildAgain(t *testing.T) {
	for name, result := range map[string]string{
		"power cut":             startedRecord,
		"stopped by a shutdown": "success killed TERM id",
		"unreadable record":     "garbage",
	} {
		t.Run(name, func(t *testing.T) {
			env := newInterruptedEnv(t, result)
			attempts := countedAttempts(t, env.runner, env.stateDir)

			if !env.run(t) {
				t.Fatal("the repeated rebuild succeeded, the run must not abort")
			}

			if *attempts != 1 {
				t.Errorf("counted attempts = %d, want the cut-off counted", *attempts)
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
	env := newInterruptedEnv(t, startedRecord)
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
	if h, _ := persisted.heldFor(NixosStateKey); h.Attempts != 1 {
		t.Errorf("attempts = %d, want the cut-off counted", h.Attempts)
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
func TestRebuildNixOS_ResetsTheOldRecordBeforeTheMarker(t *testing.T) {
	env := newInterruptedEnv(t, "success exited 0 old")
	env.state = newEmptyState()
	env.runner.errOnCommand = "switch"
	path := filepath.Join(env.stateDir, rebuildResultName)

	env.run(t)

	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), "exited") {
		t.Errorf("record = %q, %v, want no word of the old rebuild's end", data, err)
	}
}

// A marker the unit state cannot settle stays for the next run.
func TestRebuildNixOS_UnreadableUnitKeepsTheMarker(t *testing.T) {
	env := newInterruptedEnv(t, "")
	env.d.outputter = nil

	if env.run(t) {
		t.Fatal("an open outcome must abort the stack deploys")
	}

	if want := []events.Status{events.StatusFailed}; !slices.Equal(*env.statuses, want) {
		t.Errorf("statuses = %v, want %v", *env.statuses, want)
	}
	if len(env.state.NixOSRebuildInFlight) == 0 {
		t.Error("the marker must stay")
	}
}

func TestRebuildNixOS_ShutdownWhileResumingKeepsTheMarker(t *testing.T) {
	env := newInterruptedEnv(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	env.d.shutdownCtx = ctx

	if env.d.rebuildNixOSIfChanged(context.Background(), env.cfg, env.state) {
		t.Fatal("shutdown must abort the stack deploys")
	}
	if len(*env.statuses) != 0 || len(env.state.NixOSRebuildInFlight) == 0 {
		t.Errorf("want no event and the marker kept, got %v, %v", *env.statuses, env.state.NixOSRebuildInFlight)
	}
}

// Units failed after an applied switch are reported, not rebuilt (ADR-0071).
func TestRebuildNixOS_ResumedSwitchWithFailedUnitsIsNotRepeated(t *testing.T) {
	env := newInterruptedEnv(t, "exit-code exited 4 id")

	if !env.run(t) {
		t.Fatal("an applied switch must not abort the run")
	}

	if want := []events.Status{events.StatusFailed}; !slices.Equal(*env.statuses, want) {
		t.Errorf("statuses = %v, want %v", *env.statuses, want)
	}
	if nixosRebuildCalled(env.runner.calls) {
		t.Error("an applied switch must not be repeated")
	}
	if got := env.d.StandingFailures(); !slices.Contains(got, NixosStateKey) {
		t.Errorf("standing failures = %v, want %s", got, NixosStateKey)
	}
}

// A repeat that fails must stay due, though the files match what was pre-saved before the cut.
func TestRebuildNixOS_FailedRepeatIsRetried(t *testing.T) {
	env := newInterruptedEnv(t, "")
	clock := newTestClock()
	env.d.now = clock.Now
	env.runner.errOnCommand = "switch"
	env.run(t)

	env.runner.errOnCommand = ""
	// The cut-off and the failed repeat are two attempts.
	clock.Advance(2 * preStartBackoffBase)
	env.runner.calls = nil

	if !env.run(t) || !nixosRebuildCalled(env.runner.calls) {
		t.Errorf("the failed repeat must be retried, statuses = %v", *env.statuses)
	}
}

func TestNixOSPhase_Derivation_RunsACutOffDrvOnlyRebuildAgain(t *testing.T) {
	p := newDerivationPhase(t)
	p.evalOut = testDrvB
	state := stateWith(p.currentHashes(), testDrvB)
	state.markNixOSRebuildInFlight([]string{nixos.SystemDrvKey})
	writeFile(t, filepath.Join(p.stateDir, rebuildResultName), startedRecord+"\n")
	attempts := countedAttempts(t, p.runner, p.stateDir)

	if ok := p.d.rebuildNixOSIfChanged(context.Background(), derivationCfg(), state); !ok {
		t.Fatal("the repeated rebuild succeeded, the run must not abort")
	}

	if want := []events.Status{events.StatusFailed, events.StatusSuccess}; !slices.Equal(p.statuses(), want) {
		t.Errorf("statuses = %v, want %v", p.statuses(), want)
	}
	if !nixosRebuildCalled(p.runner.calls) {
		t.Error("an unchanged derivation must not excuse a cut-off rebuild")
	}
	if *attempts != 1 {
		t.Errorf("counted attempts = %d, want the cut-off counted", *attempts)
	}
}

// downRunner ends every rebuild while skipper is stopping: the unit's record is all the next start finds.
type downRunner struct {
	*recordingRunner
	record string
	stop   context.CancelFunc
}

func (r downRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) error {
	if err := r.recordingRunner.Run(ctx, dir, env, name, args...); err != nil || name != "systemd-run" {
		return err
	}
	r.stop()
	if r.loseRecord {
		return nil
	}
	return writeRebuildResult(args, r.record)
}

func TestRebuildNixOS_FailingWhileSkipperIsDownIsHeld(t *testing.T) {
	for name, record := range map[string]string{
		"exit status":   "exit-code exited 1 id",
		"runtime limit": "timeout killed TERM id",
		"no record":     "",
	} {
		t.Run(name, func(t *testing.T) {
			env := newInterruptedEnv(t, "")
			if err := saveDeployState(env.stateDir, newEmptyState()); err != nil {
				t.Fatal(err)
			}
			env.runner.loseRecord = record == ""
			clock := newTestClock()
			env.d.now = clock.Now

			for range 10 {
				ctx, stop := context.WithCancel(context.Background())
				defer stop()
				env.d.shutdownCtx = ctx
				env.d.runner = downRunner{recordingRunner: env.runner, record: record, stop: stop}
				state, err := loadPersistedDeployState(env.stateDir, "")
				if err != nil {
					t.Fatal(err)
				}
				env.state = state
				env.run(t)
				clock.Advance(time.Hour)
			}

			if got := nixosRebuilds(env.runner.calls); got != preStartHoldAfter {
				t.Errorf("rebuilds = %d, want %d and then the hold", got, preStartHoldAfter)
			}
			if h, ok := env.state.heldFor(NixosStateKey); !ok || h.backingOff() {
				t.Errorf("hold = %+v (%v), want a hold without a next try", h, ok)
			}
		})
	}
}

// A real failure found after a restart waits like one seen live.
func TestRebuildNixOS_FailureFoundAfterRestartBacksOff(t *testing.T) {
	for name, record := range map[string]string{
		"exit status":   "exit-code exited 1 id",
		"runtime limit": "timeout killed TERM id",
	} {
		t.Run(name, func(t *testing.T) {
			env := newInterruptedEnv(t, record)

			if env.run(t) {
				t.Fatal("a backing-off rebuild must abort the stack deploys")
			}

			if want := []events.Status{events.StatusFailed, events.StatusHeld}; !slices.Equal(*env.statuses, want) {
				t.Errorf("statuses = %v, want %v", *env.statuses, want)
			}
			if nixosRebuildCalled(env.runner.calls) {
				t.Error("the rebuild must wait for its backoff")
			}
		})
	}
}

func TestRebuildNixOS_CutOffOnEveryAttemptIsHeld(t *testing.T) {
	env := newInterruptedEnv(t, "")
	env.state = newEmptyState()
	stop := true
	env.d.runner = stoppedUnitRunner{recordingRunner: env.runner, stop: &stop}

	for range 50 {
		env.run(t)
	}

	if got := nixosRebuilds(env.runner.calls); got != preStartHoldAfter {
		t.Errorf("rebuilds = %d, want %d and then the hold", got, preStartHoldAfter)
	}
}

// The hold a release that lost every record left behind.
func TestRebuildNixOS_AHoldAfterCutOffsIsLiftedByANewCommit(t *testing.T) {
	env := newInterruptedEnv(t, "")
	env.state = newEmptyState()
	stop := true
	env.d.runner = stoppedUnitRunner{recordingRunner: env.runner, stop: &stop}
	for range preStartHoldAfter + 1 {
		env.run(t)
	}
	if h, held := env.state.heldFor(NixosStateKey); !held || h.backingOff() {
		t.Fatalf("setup: hold = %+v (%v), want a hold without a next try", h, held)
	}
	if err := saveDeployState(env.stateDir, env.state); err != nil {
		t.Fatal(err)
	}
	state, err := loadPersistedDeployState(env.stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	env.state = state
	stop = false
	writeFile(t, filepath.Join(env.d.repoDir, "flake.nix"), "{ fixed = true; }")

	if !env.run(t) {
		t.Fatal("a new commit must rebuild and let the stacks deploy")
	}

	if got := nixosRebuilds(env.runner.calls); got != preStartHoldAfter+1 {
		t.Errorf("rebuilds = %d, want %d", got, preStartHoldAfter+1)
	}
	if h, held := env.state.heldFor(NixosStateKey); held {
		t.Errorf("hold = %+v, want none", h)
	}
}

func nixosRebuilds(calls []runCall) int {
	n := 0
	for _, c := range calls {
		if nixosRebuildCalled([]runCall{c}) {
			n++
		}
	}
	return n
}
