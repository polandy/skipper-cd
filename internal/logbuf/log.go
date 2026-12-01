// Package logbuf is a bounded in-memory log ring with live fan-out; it must never call slog (the tee would recurse).
package logbuf

import (
	"sync"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
)

// DefaultCapacity matches the UI's client-side buffer, so a reload replays the whole window.
const DefaultCapacity = 2000

// subscriberBuffer exceeds the deploy-event buffer: child output arrives in bursts.
const subscriberBuffer = 256

// pinnedCap bounds the retained outcome lines; one per deploy, so 50 outlasts the ring.
const pinnedCap = 50

// msgRunComplete needs its own pin rule since most occurrences are routine.
const msgRunComplete = "run complete"

// outcomeMessages are pinned past ring eviction; copied by hand so a drifted message only stops being pinned.
var outcomeMessages = map[string]bool{
	"deploy complete":               true,
	"deploy failed":                 true,
	"deploy failed but rolled back": true,
	"deploy failed, rollback ran but stack is still unhealthy":           true,
	"self-heal: stack restored":                                          true,
	"self-heal exhausted: stack still degraded after repeated redeploys": true,
	msgRunComplete: true,
}

// runOutcomeCounters: an all-zero summary is the per-tick no-op line and would flood the pinned set.
var runOutcomeCounters = []string{
	"deployed", string(events.StatusFailed), string(events.StatusRolledBack), string(events.StatusRolledBackUnhealthy),
}

// isPinnedOutcome reports whether a line outlives ring eviction; attrs are stringified, so nonzero is not "" or "0".
func isPinnedOutcome(msg string, attrs map[string]string) bool {
	if !outcomeMessages[msg] {
		return false
	}
	if msg != msgRunComplete {
		return true
	}
	for _, k := range runOutcomeCounters {
		if v := attrs[k]; v != "" && v != "0" {
			return true
		}
	}
	return false
}

// Entry is one captured log line.
type Entry struct {
	ID    int64             `json:"id"`
	Time  time.Time         `json:"time"`
	Level string            `json:"level"` // slog canonical: DEBUG/INFO/WARN/ERROR
	Msg   string            `json:"msg"`
	Attrs map[string]string `json:"attrs,omitempty"`
}

// Log is a ring plus broadcaster under one mutex, so subscribe-and-snapshot is atomic; outcome lines survive eviction.
type Log struct {
	mu       sync.Mutex
	capacity int
	entries  []Entry
	pinned   []Entry // outcome lines, chronological, bounded by pinnedCap
	subs     map[uint64]chan Entry
	nextSub  uint64
	nextID   int64
	redact   func(string) string // nil: entries are kept verbatim
}

// New seeds IDs from the clock so a restarted process outnumbers any Last-Event-ID a client presents.
func New(capacity int) *Log {
	return &Log{
		capacity: capacity,
		subs:     make(map[uint64]chan Entry),
		nextID:   time.Now().UnixMilli(),
	}
}

// RedactWith passes every later entry's message and attr values through redact before storing it.
func (l *Log) RedactWith(redact func(string) string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.redact = redact
}

// Append stores and publishes an entry without blocking, closing a subscriber whose buffer is full.
func (l *Log) Append(t time.Time, level, msg string, attrs map[string]string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.redact != nil {
		msg = l.redact(msg)
		redacted := make(map[string]string, len(attrs))
		for k, v := range attrs {
			redacted[k] = l.redact(v)
		}
		attrs = redacted
	}
	e := Entry{ID: l.nextID, Time: t, Level: level, Msg: msg, Attrs: attrs}
	l.nextID++

	l.entries = append(l.entries, e)
	if len(l.entries) > l.capacity {
		l.entries = l.entries[len(l.entries)-l.capacity:]
	}
	if isPinnedOutcome(msg, attrs) {
		l.pinned = append(l.pinned, e)
		if len(l.pinned) > pinnedCap {
			l.pinned = l.pinned[len(l.pinned)-pinnedCap:]
		}
	}

	for id, ch := range l.subs {
		select {
		case ch <- e:
		default:
			close(ch)
			delete(l.subs, id)
		}
	}
}

// ChildLine records one child-process output line; it implements command.LineSink.
func (l *Log) ChildLine(cmd, stream, line, stack string) {
	attrs := map[string]string{"cmd": cmd, "stream": stream}
	if stack != "" { // deploy hooks attribute output to a stack (ADR-0038); docker/git don't
		attrs["stack"] = stack
	}
	l.Append(time.Now(), "INFO", line, attrs)
}

// Entries returns the entries oldest first, evicted outcome lines merged back.
func (l *Log) Entries() []Entry {
	return l.EntriesAfter(0)
}

// EntriesAfter returns entries with ID > afterID, evicted outcome lines merged back.
func (l *Log) EntriesAfter(afterID int64) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()

	// IDs are monotonic, so "evicted" is exactly "older than the ring's oldest".
	ringStart := l.nextID // one past the newest — an empty ring keeps every pinned line
	if len(l.entries) > 0 {
		ringStart = l.entries[0].ID
	}
	var out []Entry
	for _, e := range l.pinned {
		if e.ID < ringStart && e.ID > afterID {
			out = append(out, e)
		}
	}
	for _, e := range l.entries {
		if e.ID > afterID {
			out = append(out, e)
		}
	}
	return out
}

// Subscribe returns a buffered live channel; subscribe then Entries sees each entry at least once (dedupe by ID).
func (l *Log) Subscribe() (<-chan Entry, func()) {
	ch := make(chan Entry, subscriberBuffer)
	l.mu.Lock()
	id := l.nextSub
	l.nextSub++
	l.subs[id] = ch
	l.mu.Unlock()

	return ch, func() {
		l.mu.Lock()
		delete(l.subs, id)
		l.mu.Unlock()
	}
}
