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
)

func filesCfg() *config.Config {
	cfg := derivationCfg()
	cfg.NixOSRebuild.ChangeDetection = config.NixOSChangeDetectionFiles
	return cfg
}

// failingPhase is a files-mode phase whose switch fails, with a fresh state.
func failingPhase(t *testing.T) (*derivationPhase, *persistedState) {
	t.Helper()
	p := newDerivationPhase(t)
	p.runner.errOnCommand = "switch"
	return p, newEmptyState()
}

func (p *derivationPhase) rebuild(state *persistedState) bool {
	p.t.Helper()
	return p.d.rebuildNixOSIfChanged(context.Background(), filesCfg(), state)
}

func TestNixOSPhase_BrokenConfigBacksOffInsteadOfRebuildingEveryTick(t *testing.T) {
	p, state := failingPhase(t)

	if p.rebuild(state) {
		t.Fatal("a failed rebuild must abort the stacks")
	}
	if p.rebuild(state) {
		t.Fatal("a backed-off rebuild must still abort the stacks: the config never applied")
	}

	if n := rebuildAttempts(p.runner.calls); n != 1 {
		t.Fatalf("rebuild attempts = %d, want 1 (the second tick is inside the backoff)", n)
	}
	if got := p.statuses(); !slices.Equal(got, []events.Status{events.StatusFailed, events.StatusHeld}) {
		t.Errorf("_nixos events = %v, want [failed held]", got)
	}
	h, ok := state.heldFor(NixosStateKey)
	if !ok || !h.backingOff() || h.Attempts != 1 {
		t.Errorf("hold = %+v, want a backoff after attempt 1", h)
	}
	if _, ok := p.d.HeldStacks()[NixosStateKey]; !ok {
		t.Error("the backoff must be published for the UI")
	}
}

func TestNixOSPhase_RetriesOnceTheBackoffIsOver(t *testing.T) {
	p, state := failingPhase(t)
	p.rebuild(state)

	p.clock.Advance(preStartBackoffBase)
	p.rebuild(state)

	if n := rebuildAttempts(p.runner.calls); n != 2 {
		t.Fatalf("rebuild attempts = %d, want 2 after the backoff", n)
	}
	if h, _ := state.heldFor(NixosStateKey); h.Attempts != 2 {
		t.Errorf("attempts = %d, want 2", h.Attempts)
	}
}

func TestNixOSPhase_ThirdFailureHoldsUntilTheConfigChanges(t *testing.T) {
	p, state := failingPhase(t)
	for range preStartHoldAfter {
		p.rebuild(state)
		p.clock.Advance(24 * preStartBackoffBase)
	}
	if h, _ := state.heldFor(NixosStateKey); h.backingOff() || h.Attempts != preStartHoldAfter {
		t.Fatalf("hold = %+v, want an ordinary hold after %d attempts", h, preStartHoldAfter)
	}

	p.rebuild(state)
	if n := rebuildAttempts(p.runner.calls); n != preStartHoldAfter {
		t.Fatalf("rebuild attempts = %d, want %d (a hold does not lift with time)", n, preStartHoldAfter)
	}

	writeFile(t, p.nixFile, "{ fixed = true; }")
	p.runner.errOnCommand = ""
	if !p.rebuild(state) {
		t.Fatal("a changed config must rebuild and succeed")
	}
	if n := rebuildAttempts(p.runner.calls); n != preStartHoldAfter+1 {
		t.Errorf("rebuild attempts = %d, want %d", n, preStartHoldAfter+1)
	}
	if _, held := state.heldFor(NixosStateKey); held {
		t.Error("a successful rebuild must release the hold")
	}
}

func TestNixOSPhase_OperatorRetryLiftsAHold(t *testing.T) {
	p, state := failingPhase(t)
	for range preStartHoldAfter {
		p.rebuild(state)
		p.clock.Advance(24 * preStartBackoffBase)
	}

	if p.d.RequestRetry(NixosStateKey) != nil {
		t.Fatal("a held _nixos must accept a retry request")
	}
	p.rebuild(state)

	if n := rebuildAttempts(p.runner.calls); n != preStartHoldAfter+1 {
		t.Errorf("rebuild attempts = %d, want %d (one retry)", n, preStartHoldAfter+1)
	}
}

func TestNixOSPhase_PausedRunDropsRetryRequest(t *testing.T) {
	off := false
	p, state := failingPhase(t)
	ctrl := autosync.NewController(nil, nil)
	p.d.autosync = ctrl
	for range preStartHoldAfter {
		p.rebuild(state)
		p.clock.Advance(24 * preStartBackoffBase)
	}
	if err := p.d.RequestRetry(NixosStateKey); err != nil {
		t.Fatal(err)
	}

	ctrl.SetStack(NixosStateKey, &off)
	p.rebuild(state)
	ctrl.SetStack(NixosStateKey, nil)
	p.rebuild(state)

	if n := rebuildAttempts(p.runner.calls); n != preStartHoldAfter {
		t.Errorf("rebuild attempts = %d, want %d (the retry died with the pause)", n, preStartHoldAfter)
	}
	if got := p.statuses(); !slices.Equal(got[len(got)-2:], []events.Status{events.StatusQueued, events.StatusHeld}) {
		t.Errorf("_nixos events = %v, want them to end queued, held", got)
	}
}

func TestNixOSPhase_RevertedConfigReleasesTheHold(t *testing.T) {
	p, state := failingPhase(t)
	p.runner.errOnCommand = ""
	p.rebuild(state) // records the good config
	good, err := os.ReadFile(p.nixFile)
	if err != nil {
		t.Fatal(err)
	}

	writeFile(t, p.nixFile, "{ broken = true; }")
	p.runner.errOnCommand = "switch"
	p.rebuild(state)
	if _, held := state.heldFor(NixosStateKey); !held {
		t.Fatal("setup: the broken config must be held")
	}

	writeFile(t, p.nixFile, string(good))
	if !p.rebuild(state) {
		t.Fatal("an unchanged system must let the stacks run")
	}
	if _, held := state.heldFor(NixosStateKey); held {
		t.Error("reverting to the applied config must release the hold")
	}
}

func TestNixOSPhase_DeletedNixFileTriggersARebuild(t *testing.T) {
	p := newDerivationPhase(t)
	gone := filepath.Join(p.repoDir, "old.nix")
	state := stateWith(p.currentHashes(), "")
	state.recordStack(NixosStateKey, stackFileHashes{p.nixFile: state.hashesFor(NixosStateKey)[p.nixFile], gone: "deadbeef"})

	if !p.rebuild(state) {
		t.Fatal("expected the rebuild to succeed")
	}

	if n := rebuildAttempts(p.runner.calls); n != 1 {
		t.Fatalf("rebuild attempts = %d, want 1 for a deleted nix file", n)
	}
	if _, kept := state.hashesFor(NixosStateKey)[gone]; kept {
		t.Error("the deleted file must leave the recorded hashes")
	}
}
