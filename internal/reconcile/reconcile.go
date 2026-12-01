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
func (l *Loop) Run(ctx context.Context) {
	if l.interval <= 0 {
		return
	}
	t := time.NewTicker(l.interval)
	defer t.Stop()
	l.run(ctx, t.C)
}

// run takes the ticks as a parameter so tests can drive it without a real clock.
func (l *Loop) run(ctx context.Context, ticks <-chan time.Time) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			if !l.reconciler.Reconcile(ctx) {
				slog.Debug("reconcile tick skipped: deploy already in progress")
			}
		}
	}
}
