package deviation

import (
	"slices"
	"strings"
	"sync"
	"time"
)

// confirmPolls is how many equal polls in a row publish a changed set.
const confirmPolls = 2

// Change is a stack's new published state; a nil Deviation removes it.
type Change struct {
	Stack     string
	Deviation *Deviation
	// ByApply marks a removal because skipper applied or forgot the stack, not because the containers match again.
	ByApply bool
}

type trackedStack struct {
	recordedAt time.Time
	seen       bool // recordedAt is known
	published  *Deviation
	candidate  string // fingerprint
	count      int
}

// Tracker debounces the polls into a stable deviation per stack; it is safe for concurrent use.
type Tracker struct {
	mu     sync.Mutex
	stacks map[string]*trackedStack
}

// NewTracker starts from the published deviations of an earlier run.
func NewTracker(seed map[string]Deviation) *Tracker {
	t := &Tracker{stacks: map[string]*trackedStack{}}
	for name, d := range seed {
		if len(d.Items) > 0 {
			d = clone(d)
			t.stacks[name] = &trackedStack{recordedAt: d.RecordedAt, seen: true, published: &d}
		}
	}
	return t
}

// Observe counts one poll of a stack against the baseline recorded at recordedAt; skip ignores the poll.
func (t *Tracker) Observe(stack string, recordedAt time.Time, items []Item, skip bool, now time.Time) (Change, bool) {
	if skip {
		return Change{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	s, applied := t.track(stack, recordedAt)
	if applied {
		// This poll may predate the apply, so it does not count.
		return s.remove(stack)
	}

	observed := fingerprint(items)
	var current []Item
	if s.published != nil {
		current = s.published.Items
	}
	if observed == fingerprint(current) {
		s.candidate, s.count = "", 0
		return Change{}, false
	}
	if s.count == 0 || observed != s.candidate {
		s.candidate, s.count = observed, 1
	} else {
		s.count++
	}
	if s.count < confirmPolls {
		return Change{}, false
	}
	s.candidate, s.count = "", 0
	if len(items) == 0 {
		s.published = nil
		return Change{Stack: stack}, true
	}
	since := now
	if s.published != nil {
		since = s.published.Since
	}
	d := clone(Deviation{Since: since, Items: items, RecordedAt: recordedAt})
	s.published = &d
	out := clone(d)
	return Change{Stack: stack, Deviation: &out}, true
}

// ObserveStopped is a poll with no running container: only an apply since the last poll changes anything.
func (t *Tracker) ObserveStopped(stack string, recordedAt time.Time) (Change, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, applied := t.track(stack, recordedAt)
	if !applied {
		return Change{}, false
	}
	return s.remove(stack)
}

// track returns the stack's entry and whether it was applied since its last poll; callers hold mu.
func (t *Tracker) track(stack string, recordedAt time.Time) (*trackedStack, bool) {
	s := t.stacks[stack]
	if s == nil {
		s = &trackedStack{}
		t.stacks[stack] = s
	}
	applied := s.seen && !s.recordedAt.Equal(recordedAt)
	s.recordedAt, s.seen = recordedAt, true
	if applied {
		s.candidate, s.count = "", 0
	}
	return s, applied
}

// Forget drops everything about a stack, reporting the removal of a published deviation like an apply does.
func (t *Tracker) Forget(stack string) (Change, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.stacks[stack]
	if s == nil {
		return Change{}, false
	}
	delete(t.stacks, stack)
	return s.remove(stack)
}

// Current returns a copy of the published deviations.
func (t *Tracker) Current() map[string]Deviation {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]Deviation{}
	for name, s := range t.stacks {
		if s.published != nil {
			out[name] = clone(*s.published)
		}
	}
	return out
}

func (s *trackedStack) remove(stack string) (Change, bool) {
	if s.published == nil {
		return Change{}, false
	}
	s.published = nil
	return Change{Stack: stack, ByApply: true}, true
}

func clone(d Deviation) Deviation {
	d.Items = slices.Clone(d.Items)
	return d
}

// fingerprint is the sorted service:kind pairs; changed values alone are no new deviation.
func fingerprint(items []Item) string {
	pairs := make([]string, len(items))
	for i, item := range items {
		pairs[i] = item.Service + ":" + string(item.Kind)
	}
	slices.Sort(pairs)
	return strings.Join(pairs, ",")
}
