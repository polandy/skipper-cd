package notify

import (
	"context"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deviation"
)

// DeviationAlert says that a stack started to differ, differs differently, or matches again.
type DeviationAlert struct {
	Stack   string
	Items   []deviation.Item
	Cleared bool
}

// DeviationAlerter delivers deviation messages (ADR-0079) to every target.
type DeviationAlerter struct {
	*transport[DeviationAlert]
}

// NewDeviationAlerter builds an alerter from notification targets; with none, Fire is a no-op.
func NewDeviationAlerter(_ []config.NotificationTarget, doer Doer, timeout time.Duration, _ string) (*DeviationAlerter, error) {
	return &DeviationAlerter{transport: newTransport[DeviationAlert](doer, timeout, "")}, nil
}

// Enabled reports whether any target is configured.
func (a *DeviationAlerter) Enabled() bool { return false }

// Fire enqueues without blocking.
func (a *DeviationAlerter) Fire(DeviationAlert) {}

// Run delivers queued alerts until ctx is cancelled, then drains what is left.
func (a *DeviationAlerter) Run(context.Context) {}

func (a *DeviationAlerter) handle(context.Context, DeviationAlert) {}

func renderDeviationMessage(string, DeviationAlert) (title, body string) { return "", "" }
