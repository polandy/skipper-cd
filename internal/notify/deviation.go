package notify

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deviation"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/redact"
)

// deviationMaxSentences bounds the differences one message lists.
const deviationMaxSentences = 5

// DeviationAlert says that a stack started to differ, differs differently, or matches again.
type DeviationAlert struct {
	Stack   string
	Items   []deviation.Item
	Cleared bool
}

// DeviationFormatter builds the provider request for a deviation message.
type DeviationFormatter interface {
	Format(ctx context.Context, a DeviationAlert) (*http.Request, error)
}

type deviationTarget struct {
	format    string // config format name, used as a metric label
	formatter DeviationFormatter
}

// DeviationAlerter delivers deviation messages (ADR-0079) to every target (on: filters only deploy statuses).
type DeviationAlerter struct {
	*transport[DeviationAlert]
	targets []deviationTarget
}

// NewDeviationAlerter builds an alerter from notification targets; with none, Fire is a no-op.
func NewDeviationAlerter(cfgTargets []config.NotificationTarget, doer Doer, timeout time.Duration, uiURL string) (*DeviationAlerter, error) {
	targets := make([]deviationTarget, 0, len(cfgTargets))
	for i, ct := range cfgTargets {
		f, err := deviationFormatterFor(ct, uiURL)
		if err != nil {
			return nil, fmt.Errorf("notifications[%d]: %w", i, err)
		}
		targets = append(targets, deviationTarget{format: ct.Format, formatter: f})
	}
	return &DeviationAlerter{
		transport: newTransport[DeviationAlert](doer, timeout, "deviation notification dropped: buffer full"),
		targets:   targets,
	}, nil
}

// Enabled reports whether any target is configured.
func (a *DeviationAlerter) Enabled() bool { return a != nil && len(a.targets) > 0 }

// Fire enqueues without blocking; a full buffer drops the alert (the log still has it).
func (a *DeviationAlerter) Fire(al DeviationAlert) {
	if !a.Enabled() {
		return
	}
	a.push(al, "stack", al.Stack)
}

// Run delivers queued alerts until ctx is cancelled, then drains what is left.
func (a *DeviationAlerter) Run(ctx context.Context) { a.run(ctx, a.handle) }

// handle delivers to every target; a failing one never aborts the others.
func (a *DeviationAlerter) handle(ctx context.Context, al DeviationAlert) {
	for _, t := range a.targets {
		deliverOne(ctx, a.doer, a.timeout,
			func(ctx context.Context) (*http.Request, error) { return t.formatter.Format(ctx, al) },
			metrics.HealthAlertsSent, t.format, "deviation notification", "stack", al.Stack)
	}
}

// deviationFormatterFor builds the formatter for a validated notifications target.
func deviationFormatterFor(t config.NotificationTarget, uiURL string) (DeviationFormatter, error) {
	switch t.Format {
	case config.NotifyFormatSignal:
		return signalDeviationFormatter{base: t.URL, number: t.Number, recipients: t.Recipients, prefix: t.Prefix, uiURL: uiURL}, nil
	case config.NotifyFormatGeneric:
		return genericDeviationFormatter{url: t.URL, headers: t.Headers}, nil
	case config.NotifyFormatNtfy:
		return ntfyDeviationFormatter{url: t.URL, headers: t.Headers, prefix: t.Prefix, uiURL: uiURL}, nil
	default:
		return nil, fmt.Errorf("unknown format %q", t.Format)
	}
}

type signalDeviationFormatter struct {
	base       string
	number     string
	recipients []string
	prefix     string
	uiURL      string
}

func (f signalDeviationFormatter) Format(ctx context.Context, a DeviationAlert) (*http.Request, error) {
	url := strings.TrimRight(f.base, "/") + "/v2/send"
	title, body := renderDeviationMessage(f.prefix, a)
	payload := map[string]any{
		"message":    withLink(title+"\n"+body, stackLink(f.uiURL, a.Stack)),
		"number":     f.number,
		"recipients": f.recipients,
	}
	return jsonPost(ctx, url, payload, nil)
}

type genericDeviationFormatter struct {
	url     string
	headers map[string]string
}

func (f genericDeviationFormatter) Format(ctx context.Context, a DeviationAlert) (*http.Request, error) {
	title, body := renderDeviationMessage("", a)
	// "type":"deviation" lets a shared receiver tell the payload shapes apart.
	payload := map[string]any{
		"type":    "deviation",
		"stack":   a.Stack,
		"cleared": a.Cleared,
		"message": title + "\n" + body,
	}
	return jsonPost(ctx, f.url, payload, f.headers)
}

type ntfyDeviationFormatter struct {
	url     string
	headers map[string]string
	prefix  string
	uiURL   string
}

func (f ntfyDeviationFormatter) Format(ctx context.Context, a DeviationAlert) (*http.Request, error) {
	title, body := renderDeviationMessage(f.prefix, a)
	m := ntfyMessage{title: title, body: body, tag: ntfyTagWarning, priority: ntfyPrioHigh, link: stackLink(f.uiURL, a.Stack)}
	if a.Cleared {
		m.tag, m.priority = ntfyTagOK, ntfyPrioLow
	}
	return ntfyPost(ctx, f.url, f.headers, m)
}

// renderDeviationMessage is the one wording of a deviation message, its title labeled with prefix.
func renderDeviationMessage(prefix string, a DeviationAlert) (title, body string) {
	if a.Cleared {
		return prefixed(prefix, a.Stack+": runs as deployed again"),
			"The running containers match what skipper deployed. skipper corrected nothing."
	}
	shown := a.Items[:min(len(a.Items), deviationMaxSentences)]
	lines := make([]string, 0, len(shown)+2)
	for _, item := range shown {
		lines = append(lines, item.Sentence())
	}
	if more := len(a.Items) - len(shown); more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more.", more))
	}
	lines = append(lines, "Nothing was corrected.")
	return prefixed(prefix, a.Stack+": changed on the host"), (*redact.Secrets)(nil).Text(strings.Join(lines, "\n"))
}
