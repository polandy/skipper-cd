// Package reconcile re-runs sync + deploy on a timer so a lost webhook cannot leave the host drifted (ADR-0028).
package reconcile

import (
	"context"
	"log/slog"
	"time"
)

// Reconciler runs one sync + deploy pass and returns false when a deploy was already in progress.
type Reconciler interface {
	Reconcile(ctx context.Context) bool
}

// Loop drives a Reconciler on a fixed interval until its context is cancelled.
type Loop struct {
	interval   time.Duration
	reconciler Reconciler
}

// New builds a Loop that calls r every interval; a non-positive interval disables it.
func New(interval time.Duration, r Reconciler) *Loop {
	return &Loop{interval: interval, reconciler: r}
}

// Run runs a pass every interval until ctx is cancelled; it returns at once for a non-positive interval.
// Each pass runs on passCtx, so stopping the loop does not cut a deploy it started (ADR-0014).
func (l *Loop) Run(ctx, passCtx context.Context) {
	if l.interval <= 0 {
		return
	}
	t := time.NewTicker(l.interval)
	defer t.Stop()
	l.run(ctx, passCtx, t.C)
}

// run takes the ticks as a parameter so tests can drive it without a real clock.
func (l *Loop) run(ctx, passCtx context.Context, ticks <-chan time.Time) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			// select picks at random when both are ready; no deploy may start once the loop is stopped.
			if ctx.Err() != nil {
				return
			}
			if !l.reconciler.Reconcile(passCtx) {
				slog.Debug("reconcile tick skipped: deploy already in progress")
			}
		}
	}
}
