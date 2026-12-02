package mcpserver

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/roster"
)

// Default limits of one tool answer; the command-line flags can change them.
const (
	DefaultMaxBytes     = 32 << 10
	DefaultMaxDiffLines = 300
)

// sized is a tool output that can shrink to fit the byte budget of one answer.
type sized interface {
	// shrink drops the less relevant half of its largest list; false when nothing is left to drop.
	shrink() bool
	markTruncated()
}

// page carries the truncated flag every tool output reports.
type page struct {
	Truncated bool `json:"truncated,omitempty"`
}

func (p *page) markTruncated() { p.Truncated = true }

// fit marshals out, shrinking it until size reports at most maxBytes for the marshaled body.
func fit(out sized, maxBytes int, size func(body []byte) (int, error)) ([]byte, int, error) {
	for {
		b, err := json.Marshal(out)
		if err != nil {
			return nil, 0, err
		}
		n, err := size(b)
		if err != nil {
			return nil, 0, err
		}
		if n <= maxBytes {
			return b, n, nil
		}
		if !out.shrink() {
			return nil, 0, fmt.Errorf("answer is %d bytes, over the %d-byte limit (--max-bytes); narrow the query", n, maxBytes)
		}
		out.markTruncated()
	}
}

// halve drops the tail half of s (a single element goes too); false when s is already empty.
func halve[T any](s *[]T) bool {
	if len(*s) == 0 {
		return false
	}
	*s = (*s)[:len(*s)/2]
	return true
}

// longest returns the index of the largest length, -1 when all are zero.
func longest(lens ...int) int {
	best, at := 0, -1
	for i, n := range lens {
		if n > best {
			best, at = n, i
		}
	}
	return at
}

// outcome is one terminal deploy outcome as the roster carries it.
type outcome struct {
	Stack  string        `json:"stack,omitempty"`
	Status events.Status `json:"status"`
	At     time.Time     `json:"at"`
	Commit string        `json:"commit,omitempty"`
}

func outcomeOf(r roster.OutcomeRef) outcome {
	return outcome{Stack: ident(r.Stack), Status: r.Status, At: r.At.UTC(), Commit: ident(r.Commit)}
}

func outcomesOf(rs []roster.OutcomeRef) []outcome {
	out := make([]outcome, 0, len(rs))
	for _, r := range rs {
		out = append(out, outcomeOf(r))
	}
	return out
}

// heldOut is a held change (ADR-0062, ADR-0064).
type heldOut struct {
	Since    time.Time     `json:"since"`
	Status   events.Status `json:"status"`
	Commit   string        `json:"commit,omitempty"`
	Attempts int           `json:"attempts,omitempty"`
	RetryAt  *time.Time    `json:"retry_at,omitempty"`
}

func heldOf(h *roster.Held) *heldOut {
	if h == nil {
		return nil
	}
	out := &heldOut{Since: h.Since.UTC(), Status: h.Status, Commit: ident(h.Commit), Attempts: h.Attempts}
	if !h.RetryAt.IsZero() {
		at := h.RetryAt.UTC()
		out.RetryAt = &at
	}
	return out
}

// deploySummary is one deploy event without diffs and commits.
type deploySummary struct {
	ID              int64                       `json:"id"`
	Timestamp       time.Time                   `json:"timestamp"`
	Stack           string                      `json:"stack"`
	Status          events.Status               `json:"status"`
	DurationMs      int64                       `json:"duration_ms,omitempty"`
	Error           *Untrusted                  `json:"error,omitempty"`
	FileChanges     []events.FileChange         `json:"file_changes,omitempty"`
	ChangedFiles    []string                    `json:"changed_files,omitempty"`
	ImageChanges    []events.ServiceImageChange `json:"image_changes,omitempty"`
	HealDrift       []events.DriftedService     `json:"heal_drift,omitempty"`
	HealthGated     bool                        `json:"health_gated,omitempty"`
	FollowsRollback bool                        `json:"follows_rollback,omitempty"`
	RollbackEventID int64                       `json:"rollback_event_id,omitempty"`
	RepeatCount     int                         `json:"repeat_count,omitempty"`
	FirstSeen       *time.Time                  `json:"first_seen,omitempty"`
	HasDiffs        bool                        `json:"has_diffs,omitempty"`
	// Commit and ChangedFileCount come from a peer's audit record, which lists no files.
	Commit           string `json:"commit,omitempty"`
	ChangedFileCount int    `json:"changed_file_count,omitempty"`
}

// shrink halves the longest of the event's lists.
func (s *deploySummary) shrink() bool {
	switch longest(len(s.FileChanges), len(s.ChangedFiles), len(s.ImageChanges), len(s.HealDrift)) {
	case 0:
		return halve(&s.FileChanges)
	case 1:
		return halve(&s.ChangedFiles)
	case 2:
		return halve(&s.ImageChanges)
	case 3:
		return halve(&s.HealDrift)
	}
	return false
}

// summaryOf projects an event; changed_files only when no per-service file_changes exist.
func summaryOf(e events.DeployEvent) deploySummary {
	s := deploySummary{
		ID: e.ID, Timestamp: e.Timestamp.UTC(), Stack: ident(e.Stack), Status: e.Status, DurationMs: e.DurationMs,
		Error:       untrusted(srcError, e.Error),
		HealthGated: e.HealthGated, FollowsRollback: e.FollowsRollback, RollbackEventID: e.RollbackEventID,
		RepeatCount: e.RepeatCount, HasDiffs: e.HasDiffs || len(e.Diffs) > 0,
	}
	for _, fc := range e.FileChanges {
		fc.File, fc.Kind, fc.Services = ident(fc.File), ident(fc.Kind), identAll(fc.Services)
		s.FileChanges = append(s.FileChanges, fc)
	}
	for _, d := range e.HealDrift {
		s.HealDrift = append(s.HealDrift, events.DriftedService{Name: ident(d.Name), Status: ident(d.Status)})
	}
	if len(s.FileChanges) == 0 {
		s.ChangedFiles = identAll(e.ChangedFiles)
	}
	for _, ic := range e.ImageChanges {
		s.ImageChanges = append(s.ImageChanges, events.ServiceImageChange{Service: ident(ic.Service), Old: ident(ic.Old), New: ident(ic.New)})
	}
	if !e.FirstSeen.IsZero() {
		fs := e.FirstSeen.UTC()
		s.FirstSeen = &fs
	}
	return s
}
