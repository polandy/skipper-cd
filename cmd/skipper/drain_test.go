package main

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestDrainRuns_FinishedRunIsNotCancelled(t *testing.T) {
	cancelled := false
	drainRuns(func() {}, func() { cancelled = true }, make(chan time.Time))
	if cancelled {
		t.Error("a run that finished before the grace ran out was cancelled")
	}
}

func TestDrainRuns_CancelsARunPastTheGraceAndJoinsIt(t *testing.T) {
	stopped := make(chan struct{})
	joined := false
	idle := func() { // the run ignores shutdown until it is cancelled
		<-stopped
		joined = true
	}
	grace := make(chan time.Time, 1)
	grace <- time.Time{}

	drainRuns(idle, func() { close(stopped) }, grace)

	if !joined {
		t.Error("drainRuns returned before the cancelled run stopped")
	}
}

// recordingWaiter records when the loops were waited for.
type recordingWaiter struct{ calls *[]string }

func (w recordingWaiter) Wait(context.Context) error {
	*w.calls = append(*w.calls, "loops")
	return nil
}

func TestIdleAfter_WaitsForTheLoopsBeforeTheDeployMutex(t *testing.T) {
	var calls []string

	idleAfter(recordingWaiter{&calls}, func() { calls = append(calls, "deploy mutex") })()

	if want := []string{"loops", "deploy mutex"}; !slices.Equal(calls, want) {
		t.Errorf("waited for %v, want %v", calls, want)
	}
}
