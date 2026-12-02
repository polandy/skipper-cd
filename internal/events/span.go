package events

import "time"

// Span is a collapsed run's bookkeeping, shared by the history and the audit log so neither drifts (ADR-0056).
type Span struct {
	Count     int
	FirstSeen time.Time
	Latest    time.Time
}

// AbsorbInto folds s into the run prev; order-independent since a reloaded log can be out of order.
func (s Span) AbsorbInto(prev Span) Span {
	return Span{
		Count:     prev.occurrences() + 1,
		FirstSeen: earlier(prev.start(), s.Latest),
		Latest:    later(prev.Latest, s.Latest),
	}
}

func (s Span) occurrences() int {
	if s.Count > 1 {
		return s.Count
	}
	return 1
}

func (s Span) start() time.Time {
	if !s.FirstSeen.IsZero() {
		return s.FirstSeen
	}
	return s.Latest
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
