package notify

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/metrics"
)

// syncAlertAfter consecutive failed runs make a sync outage worth a message.
const syncAlertAfter = 3

// SyncAlert is one sync outage or its end.
type SyncAlert struct {
	// Failures counts the consecutive failed runs.
	Failures int
	// Cause is the last failure, secrets masked; "" marks the recovery.
	Cause string
}

type syncTarget struct {
	format string // config format name, used as a metric label
	build  func(ctx context.Context, a SyncAlert) (*http.Request, error)
}

// SyncAlerter reports a lasting git sync outage once, and its end once (ADR-0020); the count is in memory.
type SyncAlerter struct {
	*transport[SyncAlert]
	targets []syncTarget

	mu       sync.Mutex
	failures int
}

// NewSyncAlerter builds an alerter from the notification targets that take `failed`; with none, Observe is a no-op.
func NewSyncAlerter(cfgTargets []config.NotificationTarget, doer Doer, timeout time.Duration) (*SyncAlerter, error) {
	var targets []syncTarget
	for i, ct := range cfgTargets {
		if !slices.Contains(ct.On, config.NotifyOnFailed) {
			continue
		}
		build, err := syncRequestFor(ct)
		if err != nil {
			return nil, fmt.Errorf("notifications[%d]: %w", i, err)
		}
		targets = append(targets, syncTarget{format: ct.Format, build: build})
	}
	return &SyncAlerter{
		transport: newTransport[SyncAlert](doer, timeout, "sync alert dropped: buffer full"),
		targets:   targets,
	}, nil
}

// Enabled reports whether any target is configured.
func (a *SyncAlerter) Enabled() bool { return a != nil && len(a.targets) > 0 }

// Observe takes one run's sync outcome ("" is success) and queues an alert on the third failure in a row and on the recovery after it.
func (a *SyncAlerter) Observe(failure string) {
	if !a.Enabled() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if failure == "" {
		if a.failures >= syncAlertAfter {
			a.push(SyncAlert{Failures: a.failures})
		}
		a.failures = 0
		return
	}
	a.failures++
	if a.failures == syncAlertAfter {
		a.push(SyncAlert{Failures: a.failures, Cause: failure})
	}
}

// Run delivers queued alerts until ctx is cancelled, then drains what is left.
func (a *SyncAlerter) Run(ctx context.Context) { a.run(ctx, a.handle) }

// handle delivers to every target; a failing one never aborts the others.
func (a *SyncAlerter) handle(ctx context.Context, al SyncAlert) {
	for _, t := range a.targets {
		deliverOne(ctx, a.doer, a.timeout,
			func(ctx context.Context) (*http.Request, error) { return t.build(ctx, al) },
			metrics.NotificationsSent, t.format, "sync alert")
	}
}

// syncRequestFor picks the request shape of a validated notifications target.
func syncRequestFor(t config.NotificationTarget) (func(context.Context, SyncAlert) (*http.Request, error), error) {
	switch t.Format {
	case config.NotifyFormatSignal:
		f := signalFormatter{base: t.URL, number: t.Number, recipients: t.Recipients}
		return func(ctx context.Context, a SyncAlert) (*http.Request, error) {
			title, body := syncText(a)
			icon := "🚨 "
			if a.Cause == "" {
				icon = "✅ "
			}
			return f.post(ctx, prefixed(t.Prefix, icon+title)+"\n"+body)
		}, nil
	case config.NotifyFormatGeneric:
		return func(ctx context.Context, a SyncAlert) (*http.Request, error) {
			// "type":"sync" lets a receiver shared with deploy notifications tell the shapes apart.
			payload := map[string]any{"type": "sync", "failed": a.Cause != "", "failures": a.Failures, "error": a.Cause}
			return jsonPost(ctx, t.URL, payload, t.Headers)
		}, nil
	case config.NotifyFormatNtfy:
		return func(ctx context.Context, a SyncAlert) (*http.Request, error) {
			title, body := syncText(a)
			m := ntfyMessage{title: prefixed(t.Prefix, title), body: body, tag: ntfyTagFailed, priority: ntfyPrioHigh}
			if a.Cause == "" {
				m.tag, m.priority = ntfyTagOK, ntfyPrioLow
			}
			return ntfyPost(ctx, t.URL, t.Headers, m)
		}, nil
	default:
		return nil, fmt.Errorf("unknown format %q", t.Format)
	}
}

// syncText is the title and body shared by the text formats.
func syncText(a SyncAlert) (title, body string) {
	if a.Cause == "" {
		return "git sync recovered", fmt.Sprintf("working again after %d failed runs", a.Failures)
	}
	return "git sync failing", fmt.Sprintf("%d runs in a row could not sync the deploy repository; nothing deploys until it works again: %s", a.Failures, a.Cause)
}
