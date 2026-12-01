// Package prettylog is the "pretty" log_format: lifecycle messages as a narrative, the rest via a fallback (ADR-0042).
package prettylog

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"
)

// Handler renders colored, icon-led lines; color only on a terminal without NO_COLOR.
type Handler struct {
	mu    *sync.Mutex
	w     io.Writer
	color bool
	attrs []slog.Attr // bound via WithAttrs, applied before the record's own
	group string      // dotted prefix from WithGroup, applied to attr keys
}

// New returns a Handler writing to w.
func New(w io.Writer) *Handler {
	return &Handler{mu: &sync.Mutex{}, w: w, color: colorEnabled(w)}
}

func colorEnabled(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// Enabled reports whether level is at least the fixed Info threshold.
func (h *Handler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelInfo
}

// WithAttrs returns a copy with attrs bound ahead of each record's own.
func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	merged := make([]slog.Attr, 0, len(h.attrs)+len(attrs))
	merged = append(merged, h.attrs...)
	merged = append(merged, attrs...)
	return &Handler{mu: h.mu, w: h.w, color: h.color, attrs: merged, group: h.group}
}

// WithGroup returns a copy that dot-prefixes subsequent attr keys with name.
func (h *Handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	group := name
	if h.group != "" {
		group = h.group + "." + name
	}
	return &Handler{mu: h.mu, w: h.w, color: h.color, attrs: h.attrs, group: group}
}

// Handle renders one record and writes it to the destination.
func (h *Handler) Handle(_ context.Context, r slog.Record) error {
	line := render(r, collectAttrs(h.attrs, h.group, r), h.color)
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := io.WriteString(h.w, line)
	return err
}
