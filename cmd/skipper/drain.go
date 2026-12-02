package main

import "time"

// runDrainTimeout is how long shutdown lets an in-flight deploy run on before cancelling it.
const runDrainTimeout = 10 * time.Minute

// drainRuns waits for the deploy run to go idle; once grace fires it cancels the run and waits for it to stop.
func drainRuns(idle func(), cancel func(), grace <-chan time.Time) {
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
