package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

// formatterFor builds the Formatter for a validated config target.
func formatterFor(t config.NotificationTarget, uiURL string) (Formatter, error) {
	switch t.Format {
	case config.NotifyFormatSignal:
		return signalFormatter{base: t.URL, number: t.Number, recipients: t.Recipients, prefix: t.Prefix, uiURL: uiURL}, nil
	case config.NotifyFormatGeneric:
		return genericFormatter{url: t.URL, headers: t.Headers}, nil
	case config.NotifyFormatNtfy:
		return ntfyFormatter{url: t.URL, headers: t.Headers, prefix: t.Prefix, uiURL: uiURL}, nil
	default:
		return nil, fmt.Errorf("unknown format %q", t.Format)
	}
}

type signalFormatter struct {
	base       string
	number     string
	recipients []string
	prefix     string
	uiURL      string
}

func (f signalFormatter) Format(ctx context.Context, ev events.DeployEvent) (*http.Request, error) {
	return f.post(ctx, withLink(renderMessage(f.prefix, ev), deployLink(f.uiURL, ev)))
}

func (f signalFormatter) post(ctx context.Context, message string) (*http.Request, error) {
	url := strings.TrimRight(f.base, "/") + "/v2/send"
	body := map[string]any{
		"message":    message,
		"number":     f.number,
		"recipients": f.recipients,
	}
	return jsonPost(ctx, url, body, nil)
}

type genericFormatter struct {
	url     string
	headers map[string]string
}

func (f genericFormatter) Format(ctx context.Context, ev events.DeployEvent) (*http.Request, error) {
	// Diffs can be large; the notification carries the event metadata only.
	return jsonPost(ctx, f.url, ev.SSEPayload(), f.headers)
}

func jsonPost(ctx context.Context, url string, payload any, headers map[string]string) (*http.Request, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

// PathEscape leaves "," and ";" alone, and ntfy splits its Actions header at them.
var headerSeparators = strings.NewReplacer(",", "%2C", ";", "%3B")

// stackLink is the UI address of one stack, "" without a base or for a pseudo stack.
func stackLink(base, stack string) string {
	if base == "" || config.IsReservedStackName(stack) {
		return ""
	}
	return base + "/#stacks/" + headerSeparators.Replace(url.PathEscape(stack))
}

// deployLink is stackLink for a deploy event; a removed stack has no page.
func deployLink(base string, ev events.DeployEvent) string {
	if ev.Status == events.StatusRemoved {
		return ""
	}
	return stackLink(base, ev.Stack)
}

// withLink appends link to a signal message as its own last line.
func withLink(message, link string) string {
	if link == "" {
		return message
	}
	return message + "\n" + link
}

// renderMessage renders the signal text: "[prefix] " title, then body.
func renderMessage(prefix string, ev events.DeployEvent) string {
	return renderCompact(prefix, composeDeploy(ev))
}

// renderCompact renders a compact message as prefixed title, then body.
func renderCompact(prefix string, m compactMessage) string {
	msg := prefixed(prefix, m.Title)
	if m.Body != "" {
		msg += "\n" + m.Body
	}
	return msg
}

// imageTag returns a reference's tag, "" when none ("nginx@ab12" → "").
func imageTag(ref string) string {
	if at := strings.IndexByte(ref, '@'); at != -1 {
		ref = ref[:at]
	}
	colon := strings.LastIndexByte(ref, ':')
	if colon <= strings.LastIndexByte(ref, '/') {
		return ""
	}
	return ref[colon+1:]
}

// imageRepository drops tag and digest ("ghcr.io/acme/api:1.5@ab12" → "ghcr.io/acme/api").
func imageRepository(ref string) string {
	if at := strings.IndexByte(ref, '@'); at != -1 {
		ref = ref[:at]
	}
	if colon := strings.LastIndexByte(ref, ':'); colon > strings.LastIndexByte(ref, '/') {
		ref = ref[:colon]
	}
	return ref
}
