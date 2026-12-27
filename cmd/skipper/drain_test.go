package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/notify"
)

func TestDrainRuns_FinishedRunIsNotCancelled(t *testing.T) {
	cancelled := false
	drainRuns(func() {}, func() { cancelled = true }, make(chan time.Time), func() {})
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

	drainRuns(idle, func() { close(stopped) }, grace, func() {})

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

func TestDrainRuns_StopsTheNotifierOnlyAfterTheRun(t *testing.T) {
	var calls []string

	drainRuns(func() { calls = append(calls, "idle") }, func() {}, make(chan time.Time), func() { calls = append(calls, "stop") })

	if want := []string{"idle", "stop"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v, want %v", calls, want)
	}
}

func TestDrainRuns_ARollbackDuringTheDrainIsNotified(t *testing.T) {
	sent := make(chan events.DeployEvent, 8)
	target := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var e events.DeployEvent
		if err := json.NewDecoder(r.Body).Decode(&e); err != nil {
			t.Errorf("decode message: %v", err)
		}
		sent <- e
	}))
	defer target.Close()
	notifier, err := notify.New([]config.NotificationTarget{{
		Format: config.NotifyFormatGeneric, URL: target.URL, On: []string{config.NotifyOnRolledBack},
	}}, nil, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var loops bgLoops
	stop := startNotifier(&loops, notifier)
	var got []events.DeployEvent
	run := func() {
		notifier.Notify(events.DeployEvent{Stack: "web", Status: events.StatusRolledBack})
		select { // delivered while the run is still active
		case e := <-sent:
			got = append(got, e)
		case <-time.After(10 * time.Second): // only ends a broken test
			t.Error("the rollback was not sent during the drain")
		}
		notifier.EndRun()
	}

	drainRuns(run, func() {}, make(chan time.Time), stop)
	if err := loops.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}

	close(sent)
	for e := range sent {
		got = append(got, e)
	}
	if len(got) != 1 || got[0].Stack != "web" || got[0].Status != events.StatusRolledBack {
		t.Errorf("messages = %+v, want exactly the rollback of web", got)
	}
}

func TestStartNotifier_WithoutATargetNothingRuns(t *testing.T) {
	notifier, err := notify.New(nil, nil, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var loops bgLoops

	stop := startNotifier(&loops, notifier)

	// Returns before stop, so no loop was started.
	if err := loops.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	stop()
}
