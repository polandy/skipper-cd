package main

import (
	"log/slog"
	"sync"

	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/prettylog"
)

// runTally counts a run's per-stack outcomes for the summary line; _nixos/_config failures abort before PostRunHook (they would land on a later run) and _project_dir refusals fail no stack, so both are skipped.
type runTally struct {
	mu     sync.Mutex
	counts map[events.Status]int
}

func newRunTally() *runTally {
	return &runTally{counts: map[events.Status]int{}}
}

// observe is the deploy-event sink that feeds the tally.
func (t *runTally) observe(e events.DeployEvent) {
	if e.Stack == deploy.ConfigStateKey || e.Stack == deploy.ProjectDirStateKey {
		return
	}
	if e.Stack == deploy.NixosStateKey && e.Status == events.StatusFailed {
		return
	}
	switch e.Status {
	case events.StatusSuccess, events.StatusFailed, events.StatusSkipped,
		events.StatusRolledBack, events.StatusRolledBackUnhealthy,
		events.StatusQueued, events.StatusBlocked, events.StatusHeld, events.StatusRemoved:
		t.mu.Lock()
		t.counts[e.Status]++
		t.mu.Unlock()
	}
}

// flush returns the accumulated counts and resets the tally for the next run.
func (t *runTally) flush() map[events.Status]int {
	t.mu.Lock()
	defer t.mu.Unlock()
	counts := t.counts
	t.counts = map[events.Status]int{}
	return counts
}

// logRunSummary logs one run's tallied outcomes as a single line.
func logRunSummary(counts map[events.Status]int) {
	slog.Info(prettylog.MsgRunComplete,
		"deployed", counts[events.StatusSuccess],
		string(events.StatusRolledBack), counts[events.StatusRolledBack],
		string(events.StatusRolledBackUnhealthy), counts[events.StatusRolledBackUnhealthy],
		string(events.StatusQueued), counts[events.StatusQueued],
		string(events.StatusBlocked), counts[events.StatusBlocked],
		string(events.StatusHeld), counts[events.StatusHeld],
		string(events.StatusSkipped), counts[events.StatusSkipped],
		string(events.StatusRemoved), counts[events.StatusRemoved],
		string(events.StatusFailed), counts[events.StatusFailed],
	)
}
