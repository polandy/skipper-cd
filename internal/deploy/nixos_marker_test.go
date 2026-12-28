package deploy

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/nixos"
)

// blockStateSave makes every save of state.yaml fail while the record file stays writable; restore brings the old file back.
func blockStateSave(t *testing.T, stateDir string) (restore func()) {
	t.Helper()
	path := filepath.Join(stateDir, stateFileName)
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// A rename cannot replace a non-empty directory, not even as root.
	if err := os.MkdirAll(filepath.Join(path, "blocker"), 0o755); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		writeFile(t, path, string(old))
	}
}

// terminatedUnitOutputter reads the rebuild unit as failed with the wrapper's exit status 143.
type terminatedUnitOutputter struct{ *recordingRunner }

func (terminatedUnitOutputter) Output(context.Context, string, string, ...string) ([]byte, error) {
	return []byte("ActiveState=failed\nResult=exit-code\nExecMainCode=1\nExecMainStatus=143\n"), nil
}

func TestRebuildNixOS_UnsavedMarkerStartsNoRebuild(t *testing.T) {
	env := newInterruptedEnv(t, "")
	env.restartedFrom(t, preRecordVersion)
	env.d.outputter = terminatedUnitOutputter{env.runner}
	var failures []string
	env.d.eventSink = func(e events.DeployEvent) {
		*env.statuses = append(*env.statuses, e.Status)
		failures = append(failures, e.Error)
	}
	restore := blockStateSave(t, env.stateDir)

	for range 2 {
		if env.run(t) {
			t.Fatal("a rebuild that cannot be marked must abort the stack deploys")
		}
		restore()
		env.reload(t)
		restore = blockStateSave(t, env.stateDir)
	}

	if nixosRebuildCalled(env.runner.calls) {
		t.Error("no rebuild may start without a saved marker")
	}
	want := []events.Status{events.StatusFailed, events.StatusFailed, events.StatusFailed, events.StatusFailed}
	if !slices.Equal(*env.statuses, want) {
		t.Fatalf("statuses = %v, want %v", *env.statuses, want)
	}
	if !strings.Contains(failures[1], "rebuild marker") || !strings.Contains(failures[1], env.stateDir) {
		t.Errorf("error = %q, want it to name the unsaved marker and state_dir", failures[1])
	}
	restore()
	env.reload(t)
	env.run(t)
	if got := nixosRebuilds(env.runner.calls); got != 1 {
		t.Errorf("rebuilds once state saves again = %d, want 1", got)
	}
}

// dueRebuildEnv has a saved state with no marker and a nix change to rebuild.
func dueRebuildEnv(t *testing.T) (interruptedEnv, *[]string) {
	t.Helper()
	env := newInterruptedEnv(t, "success exited 0 old")
	env.state = newEmptyState()
	env.state.recordStack(NixosStateKey, stackFileHashes{"flake.nix": "old"})
	if err := saveDeployState(env.stateDir, env.state); err != nil {
		t.Fatal(err)
	}
	failures := &[]string{}
	env.d.eventSink = func(e events.DeployEvent) {
		*env.statuses = append(*env.statuses, e.Status)
		*failures = append(*failures, e.Error)
	}
	return env, failures
}

func savedState(t *testing.T, stateDir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(stateDir, stateFileName))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRebuildNixOS_UnwritableStateKeepsTheRecordAndTheFile(t *testing.T) {
	env, failures := dueRebuildEnv(t)
	before := savedState(t, env.stateDir)
	record := filepath.Join(env.stateDir, rebuildResultName)
	restore := blockStateSave(t, env.stateDir)

	if env.run(t) {
		t.Fatal("a rebuild that cannot be marked must abort the stack deploys")
	}

	if want := []events.Status{events.StatusFailed}; !slices.Equal(*env.statuses, want) {
		t.Fatalf("statuses = %v (%q), want %v", *env.statuses, *failures, want)
	}
	if nixosRebuildCalled(env.runner.calls) {
		t.Error("no rebuild may start without a saved marker")
	}
	// An old marker left on disk is still judged by this record.
	if data, err := os.ReadFile(record); err != nil || string(data) != "success exited 0 old\n" {
		t.Errorf("record = %q, %v, want it untouched", data, err)
	}
	restore()
	if after := savedState(t, env.stateDir); after != before {
		t.Errorf("state = %s, want it unchanged: %s", after, before)
	}
}

func TestRebuildNixOS_AMarkerThatLandedWithAnErrorIsTakenBack(t *testing.T) {
	env, _ := dueRebuildEnv(t)
	// A failed directory fsync reports an error with the new content already in place.
	env.d.saveState = func(stateDir string, state *persistedState) error {
		if err := saveDeployState(stateDir, state); err != nil {
			return err
		}
		if len(state.NixOSRebuildInFlight) > 0 {
			return &fs.PathError{Op: "sync", Path: stateDir, Err: syscall.EIO}
		}
		return nil
	}

	if env.run(t) {
		t.Fatal("a rebuild whose marker is in doubt must abort the stack deploys")
	}

	if nixosRebuildCalled(env.runner.calls) {
		t.Error("no rebuild may start without a saved marker")
	}
	persisted, err := loadPersistedDeployState(env.stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.NixOSRebuildInFlight) != 0 {
		t.Errorf("marker = %v, want none for a rebuild that never started", persisted.NixOSRebuildInFlight)
	}
	if got := persisted.hashesFor(NixosStateKey)["flake.nix"]; got != "old" {
		t.Errorf("recorded hash = %q, want the one before the rebuild", got)
	}
}

func TestRebuildNixOS_AnUnsavedMarkerKeepsTheOperatorsRetry(t *testing.T) {
	env, _ := dueRebuildEnv(t)
	hashes, err := nixos.HashFiles(env.d.repoDir)
	if err != nil {
		t.Fatal(err)
	}
	env.state.hold(NixosStateKey, heldChange{Fingerprint: stackFileHashes(hashes).fingerprint(), Status: events.StatusFailed, Attempts: preStartHoldAfter})
	if err := saveDeployState(env.stateDir, env.state); err != nil {
		t.Fatal(err)
	}
	env.d.publishHeld(env.state)
	if err := env.d.RequestRetry(NixosStateKey); err != nil {
		t.Fatal(err)
	}
	thisRun := env.d.newestRetry()
	restore := blockStateSave(t, env.stateDir)

	if env.run(t) {
		t.Fatal("a rebuild that cannot be marked must abort the stack deploys")
	}
	env.d.dropUnusedRetries(thisRun) // what the run's end does
	restore()
	if env.state, err = loadPersistedDeployState(env.stateDir, ""); err != nil {
		t.Fatal(err)
	}
	env.run(t)

	if got := nixosRebuilds(env.runner.calls); got != 1 {
		t.Errorf("rebuilds = %d, want the retried one once state saves again (statuses %v)", got, *env.statuses)
	}
}

func TestMarkerSaveError_IsTheSameForEveryTempFile(t *testing.T) {
	failedWrite := func(tmp string) error {
		return errors.Join(&fs.PathError{Op: "write", Path: tmp, Err: syscall.ENOSPC}, nil)
	}
	failedRename := func(tmp string) error {
		return &os.LinkError{Op: "rename", Old: tmp, New: "state.yaml", Err: syscall.ENOSPC}
	}
	for name, fail := range map[string]func(string) error{"write": failedWrite, "rename": failedRename} {
		t.Run(name, func(t *testing.T) {
			first := markerSaveError("/var/lib/skipper", fail("state.yaml.tmp-1"))
			second := markerSaveError("/var/lib/skipper", fail("state.yaml.tmp-2"))

			if !errors.Is(first, syscall.ENOSPC) {
				t.Errorf("error = %v, want the cause kept", first)
			}
			if first.Error() != second.Error() {
				t.Errorf("errors differ, so the history cannot collapse them: %q / %q", first, second)
			}
		})
	}
}

func TestMarkNixOSRebuildInFlight_ExpectsARecord(t *testing.T) {
	state := newEmptyState()
	state.NixOSRebuildUnrecorded = true

	state.markNixOSRebuildInFlight([]string{"flake.nix"})

	if state.NixOSRebuildUnrecorded {
		t.Error("a rebuild this version starts writes a record")
	}
}
