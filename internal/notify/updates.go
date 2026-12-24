package notify

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/imageref"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/updatecheck"
)

// UpdateFormatter builds the provider request for an image-update notification.
type UpdateFormatter interface {
	Format(ctx context.Context, m updateMessage) (*http.Request, error)
}

type updateTarget struct {
	format    string // config format name, used as a metric label
	formatter UpdateFormatter
}

// UpdateAlerter delivers image-update notifications (ADR-0054) to every target (on: filters only deploy statuses); dedup is the checker's job.
type UpdateAlerter struct {
	*transport[updatecheck.Alert]
	targets []updateTarget
	uiURL   string       // "": no steps link
	advise  UpdateAdvice // nil: no advice
}

// UpdateAdvice says how big an update is and what a rule says about it, "" for none.
type UpdateAdvice func(stack, service, image, running, target string) (level, line string)

// needsLink is the UI address of one update's steps, "" without a base.
func needsLink(base, stack, service string) string {
	if base == "" {
		return ""
	}
	escape := func(part string) string { return headerSeparators.Replace(url.PathEscape(part)) }
	return base + "/#updates/" + escape(stack) + "/" + escape(service) + "/needs"
}

// NewUpdateAlerter builds an alerter from notification targets; with none, Fire is a no-op.
func NewUpdateAlerter(cfgTargets []config.NotificationTarget, doer Doer, timeout time.Duration, uiURL string, advise UpdateAdvice) (*UpdateAlerter, error) {
	targets := make([]updateTarget, 0, len(cfgTargets))
	for i, ct := range cfgTargets {
		f, err := updateFormatterFor(ct)
		if err != nil {
			return nil, fmt.Errorf("notifications[%d]: %w", i, err)
		}
		targets = append(targets, updateTarget{format: ct.Format, formatter: f})
	}
	return &UpdateAlerter{
		transport: newTransport[updatecheck.Alert](doer, timeout, "update notification dropped: buffer full"),
		targets:   targets,
		uiURL:     uiURL,
		advise:    advise,
	}, nil
}

// Enabled reports whether any target is configured.
func (a *UpdateAlerter) Enabled() bool { return a != nil && len(a.targets) > 0 }

// Fire enqueues without blocking; a full buffer drops the alert (the UI still shows it).
func (a *UpdateAlerter) Fire(al updatecheck.Alert) {
	if !a.Enabled() {
		return
	}
	a.push(al, "stack", al.Stack, "service", al.Service)
}

// Run delivers queued alerts until ctx is cancelled, then drains what is left.
func (a *UpdateAlerter) Run(ctx context.Context) { a.run(ctx, a.handle) }

// handle delivers to every target; a failing one never aborts the others.
func (a *UpdateAlerter) handle(ctx context.Context, al updatecheck.Alert) {
	m := a.message(al)
	for _, t := range a.targets {
		deliverOne(ctx, a.doer, a.timeout,
			func(ctx context.Context) (*http.Request, error) { return t.formatter.Format(ctx, m) },
			metrics.UpdateAlertsSent, t.format, "update notification", "stack", al.Stack, "service", al.Service)
	}
}

// updateMessage is an alert with what the message adds to it.
type updateMessage struct {
	updatecheck.Alert
	advice string // "": nothing to say
	steps  string // "": no link
}

// digestLevel is imageref's word for a rebuilt tag, which is no step in size.
var digestLevel = imageref.LevelDigest.String()

func (a *UpdateAlerter) message(al updatecheck.Alert) updateMessage {
	return updateMessage{Alert: al, advice: a.adviceText(al), steps: needsLink(a.uiURL, al.Stack, al.Service)}
}

// adviceText is "<level>. <rule line>", either part left out when there is none.
func (a *UpdateAlerter) adviceText(al updatecheck.Alert) string {
	if a.advise == nil {
		return ""
	}
	target := al.Latest
	if target == "" {
		target = al.Running
	}
	level, line := a.advise(al.Stack, al.Service, al.Image, al.Running, target)
	var parts []string
	if level != "" && level != digestLevel {
		parts = append(parts, level+".")
	}
	if line != "" {
		parts = append(parts, line)
	}
	return strings.Join(parts, " ")
}

// withAdvice appends the advice to text as its own line.
func withAdvice(text, advice string) string {
	if advice == "" {
		return text
	}
	return text + "\n" + advice
}

// updateFormatterFor builds the formatter for a validated notifications target.
func updateFormatterFor(t config.NotificationTarget) (UpdateFormatter, error) {
	switch t.Format {
	case config.NotifyFormatSignal:
		return signalUpdateFormatter{base: t.URL, number: t.Number, recipients: t.Recipients, prefix: t.Prefix}, nil
	case config.NotifyFormatGeneric:
		return genericUpdateFormatter{url: t.URL, headers: t.Headers}, nil
	case config.NotifyFormatNtfy:
		return ntfyUpdateFormatter{url: t.URL, headers: t.Headers, prefix: t.Prefix}, nil
	default:
		return nil, fmt.Errorf("unknown format %q", t.Format)
	}
}

type signalUpdateFormatter struct {
	base       string
	number     string
	recipients []string
	prefix     string
}

func (f signalUpdateFormatter) Format(ctx context.Context, m updateMessage) (*http.Request, error) {
	endpoint := strings.TrimRight(f.base, "/") + "/v2/send"
	body := map[string]any{
		"message":    renderUpdateText(f.prefix, m),
		"number":     f.number,
		"recipients": f.recipients,
	}
	return jsonPost(ctx, endpoint, body, nil)
}

type genericUpdateFormatter struct {
	url     string
	headers map[string]string
}

func (f genericUpdateFormatter) Format(ctx context.Context, a updateMessage) (*http.Request, error) {
	// "type":"update" lets a shared receiver tell the payload shapes apart.
	payload := map[string]any{
		"type":    "update",
		"stack":   a.Stack,
		"service": a.Service,
		"running": a.Running,
		"latest":  a.Latest,
		"rebuilt": a.Rebuilt,
		"message": renderUpdateText("", a),
	}
	return jsonPost(ctx, f.url, payload, f.headers)
}

// renderUpdateText is the first line, the advice and the link, each on its own line.
func renderUpdateText(prefix string, m updateMessage) string {
	return withLink(withAdvice(renderUpdateMessage(prefix, m.Alert), m.advice), m.steps)
}

// renderUpdateMessage renders the signal one-liner with an optional "[prefix] ".
func renderUpdateMessage(prefix string, a updatecheck.Alert) string {
	if prefix != "" {
		return "[" + prefix + "] " + renderUpdateMessage("", a)
	}
	if a.Latest != "" {
		return fmt.Sprintf("⬆️ image update: %s/%s %s available (running %s)", a.Stack, a.Service, a.Latest, a.Running)
	}
	return fmt.Sprintf("⬆️ image update: %s/%s tag %s was rebuilt upstream", a.Stack, a.Service, a.Running)
}

// ntfyUpdateFormatter publishes an update alert to an ntfy topic.
type ntfyUpdateFormatter struct {
	url     string
	headers map[string]string
	prefix  string
}

func (f ntfyUpdateFormatter) Format(ctx context.Context, a updateMessage) (*http.Request, error) {
	title := a.Stack + "/" + a.Service + ": update available"
	body := "tag " + a.Running + " was rebuilt upstream"
	if a.Latest != "" {
		body = a.Running + " → " + a.Latest
	}
	return ntfyPost(ctx, f.url, f.headers, ntfyMessage{title: prefixed(f.prefix, title), body: withAdvice(body, a.advice), tag: ntfyTagUpdate, priority: ntfyPrioLow, steps: a.steps})
}
