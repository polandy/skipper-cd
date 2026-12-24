package notify

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/healthwatch"
	"github.com/polandy/skipper-cd/internal/metrics"
)

// HealthFormatter builds the provider request for a health alert.
type HealthFormatter interface {
	Format(ctx context.Context, a healthwatch.Alert) (*http.Request, error)
}

type healthTarget struct {
	format    string // config format name, used as a metric label
	formatter HealthFormatter
}

// HealthAlerter delivers health alerts, separate from the deploy Notifier (ADR-0031); it satisfies healthwatch.Alerter.
type HealthAlerter struct {
	*transport[healthwatch.Alert]
	targets []healthTarget
}

// NewHealthAlerter builds an alerter from health_watch targets; with none, Fire is a no-op.
func NewHealthAlerter(cfgTargets []config.NotificationTarget, doer Doer, timeout time.Duration, uiURL string) (*HealthAlerter, error) {
	targets := make([]healthTarget, 0, len(cfgTargets))
	for i, ct := range cfgTargets {
		f, err := healthFormatterFor(ct, uiURL)
		if err != nil {
			return nil, fmt.Errorf("health_watch.targets[%d]: %w", i, err)
		}
		targets = append(targets, healthTarget{format: ct.Format, formatter: f})
	}
	return &HealthAlerter{
		transport: newTransport[healthwatch.Alert](doer, timeout, "health alert dropped: buffer full"),
		targets:   targets,
	}, nil
}

// Enabled reports whether any target is configured.
func (a *HealthAlerter) Enabled() bool { return a != nil && len(a.targets) > 0 }

// Fire enqueues without blocking; a full buffer drops the alert (the watcher still journals it).
func (a *HealthAlerter) Fire(al healthwatch.Alert) {
	if !a.Enabled() {
		return
	}
	a.push(al, "stack", al.Stack, "service", al.Service)
}

// Run delivers queued alerts until ctx is cancelled, then drains what is left.
func (a *HealthAlerter) Run(ctx context.Context) { a.run(ctx, a.handle) }

// handle delivers to every target; a failing one never aborts the others.
func (a *HealthAlerter) handle(ctx context.Context, al healthwatch.Alert) {
	for _, t := range a.targets {
		a.deliver(ctx, t, al)
	}
}

func (a *HealthAlerter) deliver(ctx context.Context, t healthTarget, al healthwatch.Alert) {
	deliverOne(ctx, a.doer, a.timeout,
		func(ctx context.Context) (*http.Request, error) { return t.formatter.Format(ctx, al) },
		metrics.HealthAlertsSent, t.format, "health alert", "stack", al.Stack, "service", al.Service)
}

// healthFormatterFor builds the formatter for a validated health_watch target.
func healthFormatterFor(t config.NotificationTarget, uiURL string) (HealthFormatter, error) {
	switch t.Format {
	case config.NotifyFormatSignal:
		return signalHealthFormatter{base: t.URL, number: t.Number, recipients: t.Recipients, prefix: t.Prefix, uiURL: uiURL}, nil
	case config.NotifyFormatGeneric:
		return genericHealthFormatter{url: t.URL, headers: t.Headers}, nil
	case config.NotifyFormatNtfy:
		return ntfyHealthFormatter{url: t.URL, headers: t.Headers, prefix: t.Prefix, uiURL: uiURL}, nil
	default:
		return nil, fmt.Errorf("unknown format %q", t.Format)
	}
}

type signalHealthFormatter struct {
	base       string
	number     string
	recipients []string
	prefix     string
	uiURL      string
}

func (f signalHealthFormatter) Format(ctx context.Context, a healthwatch.Alert) (*http.Request, error) {
	url := strings.TrimRight(f.base, "/") + "/v2/send"
	body := map[string]any{
		"message":    withLink(renderHealthMessage(f.prefix, a), stackLink(f.uiURL, a.Stack)),
		"number":     f.number,
		"recipients": f.recipients,
	}
	return jsonPost(ctx, url, body, nil)
}

type genericHealthFormatter struct {
	url     string
	headers map[string]string
}

func (f genericHealthFormatter) Format(ctx context.Context, a healthwatch.Alert) (*http.Request, error) {
	// "type":"health" lets a receiver shared with deploy notifications tell the shapes apart.
	payload := map[string]any{
		"type":              "health",
		"stack":             a.Stack,
		"service":           a.Service,
		"from":              a.From,
		"to":                a.To,
		"since":             a.Since,
		"prev_duration_ms":  a.PrevDuration.Milliseconds(),
		"commit":            a.Commit,
		"deploy_correlated": a.DeployCorrelated,
	}
	return jsonPost(ctx, f.url, payload, f.headers)
}

// renderHealthMessage renders the signal one-liner with an optional "[prefix] ".
func renderHealthMessage(prefix string, a healthwatch.Alert) string {
	if prefix != "" {
		return "[" + prefix + "] " + renderHealthMessage("", a)
	}
	prev := a.PrevDuration.Round(time.Second).String()
	if a.To == health.Unhealthy {
		msg := fmt.Sprintf("🚨 stack health: %s/%s %s → %s (was %s %s)",
			a.Stack, a.Service, a.From, a.To, a.From, prev)
		if a.DeployCorrelated && a.Commit != "" {
			msg += " — after deploy of " + shortCommit(a.Commit)
		}
		return msg
	}
	return fmt.Sprintf("✅ stack health recovered: %s/%s after %s", a.Stack, a.Service, prev)
}

// shortCommit renders a SHA at git's customary 7 characters.
func shortCommit(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// ntfyHealthFormatter publishes a health alert to an ntfy topic.
type ntfyHealthFormatter struct {
	url     string
	headers map[string]string
	prefix  string
	uiURL   string
}

func (f ntfyHealthFormatter) Format(ctx context.Context, a healthwatch.Alert) (*http.Request, error) {
	prev := a.PrevDuration.Round(time.Second).String()
	m := ntfyMessage{tag: ntfyTagOK, priority: ntfyPrioLow}
	if a.To == health.Unhealthy {
		m = ntfyMessage{tag: ntfyTagFailed, priority: ntfyPrioHigh}
		m.title = a.Stack + "/" + a.Service + ": unhealthy"
		m.body = fmt.Sprintf("%s → %s (was %s %s)", a.From, a.To, a.From, prev)
		if a.DeployCorrelated && a.Commit != "" {
			m.body += ", after deploy of " + shortCommit(a.Commit)
		}
	} else {
		m.title = a.Stack + "/" + a.Service + ": recovered"
		m.body = "healthy again after " + prev
	}
	m.title = prefixed(f.prefix, m.title)
	m.link = stackLink(f.uiURL, a.Stack)
	return ntfyPost(ctx, f.url, f.headers, m)
}
