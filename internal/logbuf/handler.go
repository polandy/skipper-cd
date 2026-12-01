package logbuf

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"strings"
)

// Handler tees every record into a Log (attrs flattened to dotted string keys) before delegating; it must never log via slog (it would recurse).
type Handler struct {
	next   slog.Handler
	log    *Log
	attrs  map[string]string // pre-bound via WithAttrs, keys already group-prefixed
	groups []string          // open groups from WithGroup
}

// NewHandler returns a Handler capturing into log and delegating to next.
func NewHandler(next slog.Handler, log *Log) *Handler {
	return &Handler{next: next, log: log}
}

// Enabled delegates so capture and output agree on level.
func (h *Handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

// Handle appends first, so a downstream write error cannot lose the entry.
func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	attrs := maps.Clone(h.attrs)
	if attrs == nil && r.NumAttrs() > 0 {
		attrs = make(map[string]string, r.NumAttrs())
	}
	prefix := ""
	if len(h.groups) > 0 {
		prefix = strings.Join(h.groups, ".") + "."
	}
	r.Attrs(func(a slog.Attr) bool {
		flattenAttr(attrs, prefix, a)
		return true
	})
	h.log.Append(r.Time, r.Level.String(), r.Message, attrs)
	return h.next.Handle(ctx, r)
}

// WithAttrs returns a copy with attrs pre-bound.
func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	merged := maps.Clone(h.attrs)
	if merged == nil {
		merged = make(map[string]string, len(attrs))
	}
	prefix := ""
	if len(h.groups) > 0 {
		prefix = strings.Join(h.groups, ".") + "."
	}
	for _, a := range attrs {
		flattenAttr(merged, prefix, a)
	}
	return &Handler{next: h.next.WithAttrs(attrs), log: h.log, attrs: merged, groups: h.groups}
}

// WithGroup returns a copy prefixing later keys with name.
func (h *Handler) WithGroup(name string) slog.Handler {
	groups := make([]string, len(h.groups), len(h.groups)+1)
	copy(groups, h.groups)
	groups = append(groups, name)
	return &Handler{next: h.next.WithGroup(name), log: h.log, attrs: h.attrs, groups: groups}
}

// Captured values are clamped (by lines, then bytes) so a payload cannot evict the ring; the wrapped handler gets it in full.
const (
	maxAttrValueLines = 40
	maxAttrValueLen   = 4096
)

// flattenAttr stringifies a into dotted keys, summarising rather than dropping oversized values.
func flattenAttr(dst map[string]string, prefix string, a slog.Attr) {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		for _, ga := range v.Group() {
			flattenAttr(dst, prefix+a.Key+".", ga)
		}
		return
	}
	dst[prefix+a.Key] = clampValue(v.String())
}

// clampValue shortens s to the budgets, saying what was left out.
func clampValue(s string) string {
	if total := strings.Count(s, "\n"); total >= maxAttrValueLines {
		kept := strings.SplitN(s, "\n", maxAttrValueLines+1)[:maxAttrValueLines]
		return strings.Join(kept, "\n") + fmt.Sprintf("\n… (%d lines omitted)", total-maxAttrValueLines)
	}
	if len(s) > maxAttrValueLen {
		return s[:maxAttrValueLen] + "… (truncated)"
	}
	return s
}
