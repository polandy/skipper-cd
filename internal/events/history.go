package events

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/polandy/skipper-cd/internal/fsatomic"
)

const (
	maxHistorySize  = 100
	historyFileName = "deploy-history.yaml"
)

// History is a thread-safe bounded ring of deploy events, optionally persisted as YAML.
type History struct {
	mu       sync.RWMutex
	events   []DeployEvent
	filePath string
	// write persists the serialized ring; a seam so tests count writes.
	write func(path string, data []byte) error
}

// NewHistory loads history from stateDir; an empty stateDir disables persistence.
func NewHistory(stateDir string) *History {
	h := &History{write: func(path string, data []byte) error {
		return fsatomic.WriteFile(path, data, fsatomic.PrivateFileMode)
	}}
	if stateDir != "" {
		h.filePath = filepath.Join(stateDir, historyFileName)
		// A missing file is the normal first run; anything else is worth a line.
		if err := h.load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("load deploy history failed; starting empty", "path", h.filePath, "err", err)
		}
	}
	return h
}

// MaxEventID returns the highest event ID in the history, or 0 if empty.
func (h *History) MaxEventID() int64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if len(h.events) == 0 {
		return 0
	}
	var maxID int64
	for _, e := range h.events {
		if e.ID > maxID {
			maxID = e.ID
		}
	}
	return maxID
}

// Add stores an event, collapsing a repeat of the stack's last outcome (ADR-0056), and returns it as stored.
// In-flight phases live in memory only; the file is rewritten on a terminal event, so a crash loses
// at most the in-flight state, never a finished outcome (docs/dev/architecture.md).
func (h *History) Add(event DeployEvent) DeployEvent {
	h.mu.Lock()
	defer h.mu.Unlock()

	stored := h.addLocked(event)
	if !Terminal(event.Status) {
		return stored
	}
	// Never silent: the persisted history feeds SSE reconnect recovery.
	if err := h.save(); err != nil {
		slog.Warn("persist deploy history failed", "path", h.filePath, "err", err)
	}
	return stored
}

// addLocked appends, replaces or collapses one event, trims, and returns it as stored.
func (h *History) addLocked(event DeployEvent) DeployEvent {
	if i, prev, ok := h.lastForStack(event.Stack); ok && event.defersAgain(prev) {
		h.events = append(h.events[:i], h.events[i+1:]...)
		event = event.replaces(prev)
	}
	if i, prev, ok := h.lastOutcomeForStack(event.Stack); ok && event.RepeatsOf(prev) {
		// Also drop the repeating run's in-flight phases, or the ring fills at half speed.
		h.events = append(h.events[:i], h.keepOthers(i+1, event.Stack)...)
		event = event.absorb(prev)
	}
	h.events = append(h.events, event)
	if len(h.events) > maxHistorySize {
		h.events = h.events[len(h.events)-maxHistorySize:]
	}
	return event
}

// keepOthers returns the events from index from onwards that belong to other stacks.
func (h *History) keepOthers(from int, stack string) []DeployEvent {
	kept := make([]DeployEvent, 0, len(h.events)-from)
	for _, e := range h.events[from:] {
		if e.Stack != stack {
			kept = append(kept, e)
		}
	}
	return kept
}

// lastOutcomeForStack skips in-flight phases: each reconcile emits deploying before its result.
func (h *History) lastOutcomeForStack(stack string) (int, DeployEvent, bool) {
	for i := len(h.events) - 1; i >= 0; i-- {
		if h.events[i].Stack == stack && Terminal(h.events[i].Status) {
			return i, h.events[i], true
		}
	}
	return 0, DeployEvent{}, false
}

// lastForStack returns the stack's newest event of any status.
func (h *History) lastForStack(stack string) (int, DeployEvent, bool) {
	for i := len(h.events) - 1; i >= 0; i-- {
		if h.events[i].Stack == stack {
			return i, h.events[i], true
		}
	}
	return 0, DeployEvent{}, false
}

// Events returns a copy of all events in chronological order.
func (h *History) Events() []DeployEvent {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]DeployEvent, len(h.events))
	copy(out, h.events)
	return out
}

// EventByID returns the event with the given ID, or false if not found.
func (h *History) EventByID(id int64) (DeployEvent, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, e := range h.events {
		if e.ID == id {
			return e, true
		}
	}
	return DeployEvent{}, false
}

// EventsAfterID returns events with ID > afterID, for SSE reconnection.
func (h *History) EventsAfterID(afterID int64) []DeployEvent {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []DeployEvent
	for _, e := range h.events {
		if e.ID > afterID {
			out = append(out, e)
		}
	}
	return out
}

// load replays through addLocked so an older uncollapsed file is folded down on startup.
func (h *History) load() error {
	data, err := os.ReadFile(h.filePath)
	if err != nil {
		return err
	}
	var stored []DeployEvent
	if err := yaml.Unmarshal(data, &stored); err != nil {
		return err
	}
	for _, e := range stored {
		h.addLocked(e)
	}
	return nil
}

func (h *History) save() error {
	if h.filePath == "" {
		return nil
	}
	settled := make([]DeployEvent, 0, len(h.events))
	for _, e := range h.events {
		if Terminal(e.Status) {
			settled = append(settled, e)
		}
	}
	data, err := yaml.Marshal(settled)
	if err != nil {
		return fmt.Errorf("marshal history: %w", err)
	}
	return h.write(h.filePath, data)
}
