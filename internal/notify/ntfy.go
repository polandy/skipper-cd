package notify

import (
	"bytes"
	"context"
	"mime"
	"net/http"
	"strings"

	"github.com/polandy/skipper-cd/internal/events"
)

// The status travels as a tag and priority, not as emoji in the text.
const (
	ntfyTagOK       = "white_check_mark"
	ntfyTagFailed   = "x"
	ntfyTagUpdate   = "arrow_up"
	ntfyTagWarning  = "warning"
	ntfyPrioLow     = "low"
	ntfyPrioHigh    = "high"
	ntfyHdrTitle    = "Title"
	ntfyHdrTags     = "Tags"
	ntfyHdrPriority = "Priority"
	ntfyHdrActions  = "Actions"
)

// Links ride view actions, not a Click header, so a tap opens the ntfy app.
const (
	ntfyActionView        = "view"
	ntfyLabelReleaseNotes = "Release notes"
	ntfyLabelOpenStack    = "Open in skipper"
	ntfyLabelSteps        = "Steps"
	ntfyActionNoClear     = "clear=false"
)

// ntfyFormatter publishes the compact deploy message to an ntfy topic URL.
type ntfyFormatter struct {
	url     string
	headers map[string]string
	prefix  string
	uiURL   string
	source  ImageSource // nil: only the ghcr.io rule links release notes
}

func (f ntfyFormatter) withImageSource(source ImageSource) Formatter {
	f.source = source
	return f
}

func (f ntfyFormatter) Format(ctx context.Context, ev events.DeployEvent) (*http.Request, error) {
	m := composeDeploy(ev)
	tag, prio := ntfyTagFailed, ntfyPrioHigh
	if m.Success {
		tag, prio = ntfyTagOK, ntfyPrioLow
	}
	return ntfyPost(ctx, f.url, f.headers, ntfyMessage{title: prefixed(f.prefix, m.Title), body: m.Body, tag: tag, priority: prio, releaseNotes: f.releaseNotes(ctx, ev, m), link: deployLink(f.uiURL, ev)})
}

type ntfyMessage struct {
	title, body, tag, priority, releaseNotes, link, steps string
}

// actions renders the Actions header, "" without a link.
func (m ntfyMessage) actions() string {
	var actions []string
	add := func(label, url string) {
		if url != "" {
			actions = append(actions, strings.Join([]string{ntfyActionView, label, url, ntfyActionNoClear}, ", "))
		}
	}
	add(ntfyLabelOpenStack, m.link)
	add(ntfyLabelReleaseNotes, m.releaseNotes)
	add(ntfyLabelSteps, m.steps)
	return strings.Join(actions, "; ")
}

// ntfyPost applies static headers last so an operator can override ours.
func ntfyPost(ctx context.Context, url string, headers map[string]string, m ntfyMessage) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader([]byte(m.body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	// RFC 2047 keeps a non-ASCII title (→) intact through any proxy; ntfy decodes it.
	req.Header.Set(ntfyHdrTitle, mime.QEncoding.Encode("utf-8", m.title))
	req.Header.Set(ntfyHdrTags, m.tag)
	req.Header.Set(ntfyHdrPriority, m.priority)
	if actions := m.actions(); actions != "" {
		req.Header.Set(ntfyHdrActions, actions)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

// prefixed labels a title with the sending host, "[<prefix>] <title>".
func prefixed(prefix, title string) string {
	if prefix == "" {
		return title
	}
	return "[" + prefix + "] " + title
}
