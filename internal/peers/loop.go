package peers

import (
	"context"
	"time"
)

// DefaultPollInterval applies when the health poll the fan-in normally rides is disabled.
const DefaultPollInterval = 30 * time.Second

// Poller is one refresh pass over every peer plus the merged state.
type Poller interface {
	Poll(ctx context.Context)
	State() State
}

// Loop refreshes a Poller on an interval and publishes after every pass.
type Loop struct {
	poller   Poller
	interval time.Duration
	publish  func(State)
}

// NewLoop falls back to DefaultPollInterval: with peers configured the fan-in must keep refreshing.
func NewLoop(p Poller, interval time.Duration, publish func(State)) *Loop {
	if interval <= 0 {
		interval = DefaultPollInterval
	}
	return &Loop{poller: p, interval: interval, publish: publish}
}

// Interval reports the effective cadence after the fallback.
func (l *Loop) Interval() time.Duration { return l.interval }

// Run polls immediately, then every tick, publishing after each pass until ctx ends.
func (l *Loop) Run(ctx context.Context) {
	t := time.NewTicker(l.interval)
	defer t.Stop()
	for {
		l.poller.Poll(ctx)
		l.publish(l.poller.State())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
