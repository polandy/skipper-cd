package autosync

import (
	"slices"
	"sort"
	"sync"
	"time"
)

// PendingItem is one deferred deploy waiting for autosync to resume.
type PendingItem struct {
	Stack        string    `json:"stack"`
	ChangedFiles []string  `json:"changed_files"`
	Reason       string    `json:"reason"`
	Since        time.Time `json:"since"`
}

// Queue is the in-memory, never-persisted registry of deploys deferred while sync is paused.
type Queue struct {
	mu      sync.Mutex
	pending map[string]PendingItem
	now     func() time.Time
}

// NewQueue returns an empty Queue.
func NewQueue() *Queue {
	return &Queue{pending: make(map[string]PendingItem), now: time.Now}
}

// Mark records or refreshes a deferred deploy, keeping the first Since, and reports whether it is news: not pending yet, or with other files or another reason.
func (q *Queue) Mark(stack string, changed []string, reason string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	files := slices.Sorted(slices.Values(changed)) // callers collect them from a map
	since := q.now()
	prev, pending := q.pending[stack]
	if pending {
		since = prev.Since
	}
	q.pending[stack] = PendingItem{
		Stack:        stack,
		ChangedFiles: files,
		Reason:       reason,
		Since:        since,
	}
	return !pending || prev.Reason != reason || !slices.Equal(prev.ChangedFiles, files)
}

// Clear removes any pending entry for the stack. Safe when none exists.
func (q *Queue) Clear(stack string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.pending, stack)
}

// Count returns the number of pending stacks.
func (q *Queue) Count() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.pending)
}

// Has reports whether the stack has a pending entry.
func (q *Queue) Has(stack string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	_, ok := q.pending[stack]
	return ok
}

// QueuePending is a pending item plus its 1-based position in the drain order.
type QueuePending struct {
	Position int `json:"position"`
	PendingItem
}

// QueueView is the queue served at GET /api/queue.
type QueueView struct {
	Count   int            `json:"count"`
	Pending []QueuePending `json:"pending"`
}

// View returns the queue as an ordered, positioned snapshot for the API.
func (q *Queue) View(order []string) QueueView {
	items := q.Snapshot(order)
	v := QueueView{Count: len(items), Pending: make([]QueuePending, len(items))}
	for i, it := range items {
		v.Pending[i] = QueuePending{Position: i + 1, PendingItem: it}
	}
	return v
}

// Snapshot returns pending items in deploy order, then any others by name.
func (q *Queue) Snapshot(order []string) []PendingItem {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]PendingItem, 0, len(q.pending))
	seen := make(map[string]bool, len(q.pending))
	for _, name := range order {
		if it, ok := q.pending[name]; ok {
			out = append(out, it)
			seen[name] = true
		}
	}
	rest := make([]string, 0)
	for name := range q.pending {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	for _, name := range rest {
		out = append(out, q.pending[name])
	}
	return out
}
