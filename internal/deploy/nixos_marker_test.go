package deploy

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/events"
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
	if failures[1] != failures[3] {
		t.Errorf("errors differ between runs, so the history cannot collapse them: %q / %q", failures[1], failures[3])
	}

	restore()
	env.reload(t)
	env.run(t)
	if got := nixosRebuilds(env.runner.calls); got != 1 {
		t.Errorf("rebuilds once state saves again = %d, want 1", got)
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
