package main

import (
	"context"
	"time"

	"github.com/polandy/skipper-cd/internal/notify"
)

// runDrainTimeout is how long shutdown lets an in-flight deploy run on before cancelling it.
const runDrainTimeout = 10 * time.Minute

// startNotifier runs the notifier in loops until stop, not until the signal: a run in the drain still reports (ADR-0020).
func startNotifier(loops *bgLoops, n *notify.Notifier) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	if n.Enabled() {
		loops.Go("notifier", func() { n.Run(ctx) })
	}
	return cancel
}

// drainRuns waits for the deploy run to go idle, then stops the notifier; once grace fires it cancels the run and waits for it to stop.
func drainRuns(idle func(), cancel func(), grace <-chan time.Time, stopNotifier func()) {
	defer stopNotifier()
	done := make(chan struct{})
	go func() {
		idle()
		close(done)
	}()
	select {
	case <-done:
		return
	case <-grace:
	}
	cancel()
	<-done
}

// waiter is what idleAfter needs from bgLoops.
type waiter interface {
	Wait(ctx context.Context) error
}

// idleAfter waits for the loops, which may be running a self-heal, before waitIdle.
func idleAfter(loops waiter, waitIdle func()) func() {
	return func() {
		_ = loops.Wait(context.Background()) // never errs: the context has no end
		waitIdle()
	}
}
