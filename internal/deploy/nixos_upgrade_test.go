package deploy

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/events"
)

// preRecordVersion is the last state version of a skipper whose rebuild unit writes no end record.
const preRecordVersion = "version: 4\n"

// restartedFrom replaces the state with one loaded from a file that starts with the given version line.
func (e *interruptedEnv) restartedFrom(t *testing.T, version string) {
	t.Helper()
	data, err := e.state.marshal()
	if err != nil {
		t.Fatal(err)
	}
	_, body, ok := strings.Cut(string(data), "\n")
	if !ok || !strings.HasPrefix(string(data), "version: ") {
		t.Fatalf("state does not start with its version:\n%s", data)
	}
	writeFile(t, filepath.Join(e.stateDir, stateFileName), version+body)
	e.reload(t)
}

func (e *interruptedEnv) reload(t *testing.T) {
	t.Helper()
	state, err := loadPersistedDeployState(e.stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(state.NixOSRebuildInFlight) == 0 {
		t.Fatal("the loaded state has no marker")
	}
	e.state = state
}

// assertSettledAsSuccess runs the phase and wants the old skipper's rebuild reported as done, not repeated.
func (e *interruptedEnv) assertSettledAsSuccess(t *testing.T) {
	t.Helper()
	if !e.run(t) {
		t.Error("the stack deploys must run")
	}
	if want := []events.Status{events.StatusSuccess}; !slices.Equal(*e.statuses, want) {
		t.Errorf("statuses = %v, want %v", *e.statuses, want)
	}
	if nixosRebuildCalled(e.runner.calls) {
		t.Error("the finished rebuild must not run again")
	}
	if len(e.state.NixOSRebuildInFlight) != 0 {
		t.Error("the marker must be cleared")
	}
	if h, held := e.state.heldFor(NixosStateKey); held {
		t.Errorf("hold = %+v, want none", h)
	}
}

func TestRebuildNixOS_UpgradeThroughItsOwnRebuildIsASuccess(t *testing.T) {
	env := newInterruptedEnv(t, "")
	env.restartedFrom(t, preRecordVersion)

	env.assertSettledAsSuccess(t)
}

func TestRebuildNixOS_UpgradeAfterTwoFailedAttemptsIsNotHeld(t *testing.T) {
	env := newInterruptedEnv(t, "")
	clock := newTestClock()
	env.d.now = clock.Now
	fingerprint := env.state.hashesFor(NixosStateKey).fingerprint()
	for range preStartHoldAfter - 1 {
		env.state.recordPreStartFailure(NixosStateKey, fingerprint, clock.Now(), clock.Now(), "")
	}
	env.restartedFrom(t, preRecordVersion)
	if h, _ := env.state.heldFor(NixosStateKey); h.Attempts != preStartHoldAfter-1 {
		t.Fatalf("attempts = %d, want %d", h.Attempts, preStartHoldAfter-1)
	}

	env.assertSettledAsSuccess(t)
}

// Release 0.47.0 lost the record of every rebuild, so its failures say nothing about a hold (ADR-0025).
func TestRebuildNixOS_UpgradeFromAReleaseThatLostTheRecordRepeatsOnce(t *testing.T) {
	for name, attempts := range map[string]int{
		"first attempt":                 0,
		"after two failures":            preStartHoldAfter - 1,
		"operator retry of a held host": preStartHoldAfter,
	} {
		t.Run(name, func(t *testing.T) {
			env := newInterruptedEnv(t, "")
			clock := newTestClock()
			env.d.now = clock.Now
			fingerprint := env.state.hashesFor(NixosStateKey).fingerprint()
			for range attempts {
				env.state.recordPreStartFailure(NixosStateKey, fingerprint, clock.Now(), clock.Now(), "")
			}
			clock.Advance(24 * preStartBackoffBase)
			if err := saveDeployState(env.stateDir, env.state); err != nil {
				t.Fatal(err)
			}
			env.reload(t)

			if !env.run(t) {
				t.Error("the stack deploys must run")
			}
			if want := []events.Status{events.StatusFailed, events.StatusSuccess}; !slices.Equal(*env.statuses, want) {
				t.Errorf("statuses = %v, want %v", *env.statuses, want)
			}
			if h, held := env.state.heldFor(NixosStateKey); held {
				t.Errorf("hold = %+v, want none", h)
			}

			if !env.run(t) {
				t.Error("the next run must let the stacks deploy")
			}
			if got := nixosRebuilds(env.runner.calls); got != 1 {
				t.Errorf("rebuilds = %d, want one repeat", got)
			}
		})
	}
}

func TestRebuildNixOS_CutOffUnderTheCurrentVersionIsRepeated(t *testing.T) {
	env := newInterruptedEnv(t, startedRecord)
	if err := saveDeployState(env.stateDir, env.state); err != nil {
		t.Fatal(err)
	}
	env.reload(t)
	attempts := countedAttempts(t, env.runner, env.stateDir)

	if !env.run(t) {
		t.Fatal("the repeated rebuild succeeded, the run must not abort")
	}

	if want := []events.Status{events.StatusFailed, events.StatusSuccess}; !slices.Equal(*env.statuses, want) {
		t.Errorf("statuses = %v, want %v", *env.statuses, want)
	}
	if !nixosRebuildCalled(env.runner.calls) {
		t.Error("a cut-off rebuild must run again")
	}
	if *attempts != 1 {
		t.Errorf("counted attempts = %d, want the cut-off counted", *attempts)
	}
}

// A save before the marker is settled (a self-heal, say) writes the current version.
func TestRebuildNixOS_OldMarkerSurvivesASaveInTheCurrentFormat(t *testing.T) {
	env := newInterruptedEnv(t, "")
	env.restartedFrom(t, preRecordVersion)
	if err := saveDeployState(env.stateDir, env.state); err != nil {
		t.Fatal(err)
	}
	env.reload(t)

	env.assertSettledAsSuccess(t)
}

func TestRebuildNixOS_CutOffAfterTheUpgradeIsRepeated(t *testing.T) {
	env := newInterruptedEnv(t, "")
	marker := env.state.NixOSRebuildInFlight
	env.restartedFrom(t, preRecordVersion)
	env.assertSettledAsSuccess(t)

	*env.statuses = nil
	env.state.markNixOSRebuildInFlight(marker)
	if err := saveDeployState(env.stateDir, env.state); err != nil {
		t.Fatal(err)
	}
	env.reload(t)
	writeFile(t, filepath.Join(env.stateDir, rebuildResultName), startedRecord+"\n")
	attempts := countedAttempts(t, env.runner, env.stateDir)
	env.run(t)

	if want := []events.Status{events.StatusFailed, events.StatusSuccess}; !slices.Equal(*env.statuses, want) {
		t.Errorf("statuses = %v, want %v", *env.statuses, want)
	}
	if *attempts != 1 {
		t.Errorf("counted attempts = %d, want the cut-off counted", *attempts)
	}
}

// A record next to an old marker is from another rebuild: a downgrade in between leaves one.
func TestRebuildNixOS_OldMarkerIgnoresAForeignRecord(t *testing.T) {
	env := newInterruptedEnv(t, "exit-code exited 1 id")
	env.restartedFrom(t, preRecordVersion)

	env.assertSettledAsSuccess(t)
}

func TestRebuildNixOS_OldMarkerWithAFailedUnitIsAFailure(t *testing.T) {
	env := newInterruptedEnv(t, "")
	env.restartedFrom(t, preRecordVersion)
	env.d.outputter = failedUnitOutputter{env.runner}

	if env.run(t) {
		t.Fatal("a failed rebuild must abort the stack deploys")
	}

	if want := []events.Status{events.StatusFailed, events.StatusHeld}; !slices.Equal(*env.statuses, want) {
		t.Errorf("statuses = %v, want %v", *env.statuses, want)
	}
}

// failedUnitOutputter reads the rebuild unit as failed with exit status 1.
type failedUnitOutputter struct{ *recordingRunner }

func (failedUnitOutputter) Output(context.Context, string, string, ...string) ([]byte, error) {
	return []byte("ActiveState=failed\nResult=exit-code\nExecMainCode=1\nExecMainStatus=1\n"), nil
}
