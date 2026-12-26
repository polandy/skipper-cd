package updatenotes

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/polandy/skipper-cd/internal/llm"
	"github.com/polandy/skipper-cd/internal/metrics"
)

const (
	readBudget      = 10 * time.Minute
	resultOffline   = "offline"
	resultCancelled = "cancelled"
	whyUnanswered   = "The model did not answer at %s (%s). skipper tries again with the next update check."
)

// The ways a request for a reading is refused.
var (
	ErrNoRecord   = errors.New("no update record")
	ErrNoReleases = errors.New("no release notes to read")
)

// Queue reads the notes of one update at a time.
type Queue struct {
	c        QueueConfig
	wake     chan struct{}
	deadline func(context.Context, time.Duration) (context.Context, context.CancelFunc)
	idle     func() // called each time the worker runs out of work

	mu         sync.Mutex
	waiting    []ref
	running    *reading
	unanswered map[ref]bool // what the next AfterBuild retries
}

// QueueConfig is what a Queue needs.
type QueueConfig struct {
	Model     Chatter
	ModelName string
	Store     *Store
	Notes     func(ctx context.Context, rec Record) ([]Note, Facts, error) // fetches texts again for a read
	ReadAhead bool
	Timeout   time.Duration // of one request, applied by Model
	OnChange  func()        // republishes the stacks state
	Now       func() time.Time
}

type ref struct{ stack, service string }

// reading is the one in progress.
type reading struct {
	ref
	cancel    context.CancelFunc
	cancelled bool // by a person
	done, of  int
	asking    []string // the release tag of each part
}

// NewQueue returns a Queue; Run does its work.
func NewQueue(c QueueConfig) *Queue {
	return &Queue{c: c, wake: make(chan struct{}, 1), deadline: context.WithTimeout, idle: func() {}, unanswered: map[ref]bool{}}
}

// Run is the worker; it returns when ctx ends.
func (q *Queue) Run(ctx context.Context) {
	busy := true
	for ctx.Err() == nil {
		if r, readCtx := q.take(ctx); r != nil {
			busy = true
			q.read(readCtx, r)
			continue
		}
		if busy {
			busy = false
			q.idle()
		}
		select {
		case <-q.wake:
		case <-ctx.Done():
		}
	}
}

// Request asks for a reading of one update, ahead of what is read by itself.
func (q *Queue) Request(stack, service string) error {
	rec, ok := q.c.Store.Get(stack, service)
	switch {
	case !ok:
		return fmt.Errorf("%w for %s", ErrNoRecord, Key(stack, service))
	case len(rec.Releases) == 0:
		return fmt.Errorf("%w for %s", ErrNoReleases, Key(stack, service))
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	key := ref{stack, service}
	if q.running != nil && q.running.ref == key && !q.running.cancelled {
		return nil
	}
	q.unqueue(key)
	q.waiting = slices.Insert(q.waiting, 0, key)
	q.signal()
	return nil
}

// Cancel stops the running reading of an update or removes its queued one; false with neither.
func (q *Queue) Cancel(stack, service string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	key := ref{stack, service}
	found := q.unqueue(key)
	delete(q.unanswered, key)
	if r := q.running; r != nil && r.ref == key && !r.cancelled {
		r.cancelled, found = true, true
		r.cancel()
	}
	return found
}

// AfterBuild queues the records that are read ahead and those the model did not answer for.
func (q *Queue) AfterBuild(records []Record) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, rec := range records {
		key := ref{rec.Stack, rec.Service}
		wanted := q.c.ReadAhead && q.readsAhead(rec) || q.unanswered[key] && len(rec.Releases) > 0
		if wanted && !slices.Contains(q.waiting, key) && (q.running == nil || q.running.ref != key) {
			q.waiting = append(q.waiting, key)
		}
	}
	q.signal()
}

// Progress is how many parts the running reading has read, of how many, and the release of each.
func (q *Queue) Progress(stack, service string) (done, of int, asking []string, ok bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if r := q.running; r != nil && r.ref == (ref{stack, service}) {
		return r.done, r.of, r.asking[:r.of], true
	}
	return 0, 0, nil, false
}

func (q *Queue) readsAhead(rec Record) bool {
	// A reading by this model that saw every release says all there is to say.
	read := rec.State != StateOffline && !rec.ReadAt.IsZero() && rec.Model == q.c.ModelName &&
		!slices.ContainsFunc(rec.Releases, func(r ReleaseRef) bool { return r.Unseen })
	// Rule steps make an unread record "to do".
	open := rec.State == StateNotRead || rec.State == StateOffline || rec.State == StateTodo
	if read || !open || len(rec.Releases) == 0 {
		return false
	}
	return rec.Level == "major" || rec.Rule != "" && rec.Rule != ruleDatabasePatch ||
		slices.ContainsFunc(rec.Releases, func(r ReleaseRef) bool { return len(r.Words) > 0 || len(r.Names) > 0 })
}

// unqueue needs q.mu.
func (q *Queue) unqueue(key ref) bool {
	before := len(q.waiting)
	q.waiting = slices.DeleteFunc(q.waiting, func(r ref) bool { return r == key })
	return len(q.waiting) < before
}

func (q *Queue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// take makes the first waiting update the running one; nil without any.
func (q *Queue) take(ctx context.Context) (*reading, context.Context) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.waiting) == 0 {
		return nil, nil
	}
	readCtx, cancel := q.deadline(ctx, readBudget)
	q.running = &reading{ref: q.waiting[0], cancel: cancel}
	q.waiting = q.waiting[1:]
	return q.running, readCtx
}

func (q *Queue) finish() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.running.cancel()
	q.running = nil
}

// read runs one reading to its end and publishes what it leaves.
func (q *Queue) read(ctx context.Context, r *reading) {
	rec, ok := q.c.Store.Get(r.stack, r.service)
	if !ok || len(rec.Releases) == 0 {
		q.finish()
		return
	}
	started := q.c.Now()
	q.c.OnChange()
	out, err := q.ask(ctx, r, rec)
	result, ended := q.settle(ctx, r, rec, out, err)
	q.finish()
	q.c.OnChange()
	if !ended {
		return
	}
	seconds := q.c.Now().Sub(started).Seconds()
	metrics.UpdateNotesReads.WithLabelValues(result).Inc()
	metrics.UpdateNotesReadSeconds.Observe(seconds)
	kept, dropped := 0, 0
	if result != resultOffline && result != resultCancelled {
		for _, s := range out.Steps {
			if s.Origin == OriginNotes {
				kept++
			}
		}
		dropped = len(out.Dropped)
	}
	slog.Info("update notes read", "stack", r.stack, "service", r.service, "state", result,
		"seconds", seconds, "kept", kept, "dropped", dropped)
}

func (q *Queue) ask(ctx context.Context, r *reading, rec Record) (Record, error) {
	notes, facts, err := q.c.Notes(ctx, rec)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return rec, err
	}
	tags := releaseOfEachPart(rec, notes)
	progress := func(done, of int) {
		q.mu.Lock()
		r.done, r.of, r.asking = done, of, tags
		q.mu.Unlock()
		q.c.OnChange()
	}
	return read(ctx, q.c.Model, rec, facts, notes, progress, q.c.Now)
}

func releaseOfEachPart(rec Record, notes []Note) []string {
	out := withoutReading(rec)
	var tags []string
	for _, p := range partsToAsk(&out, notes) {
		tags = append(tags, p.note.Tag)
	}
	return tags
}

// settle stores the end of a reading of rec; ended is false when the notes could not be fetched.
func (q *Queue) settle(ctx context.Context, r *reading, rec, out Record, err error) (result string, ended bool) {
	q.mu.Lock()
	cancelled := r.cancelled
	// A failed fetch keeps the retry owed.
	if cancelled || err == nil {
		delete(q.unanswered, r.ref)
	}
	q.mu.Unlock()
	var cause string
	switch {
	case cancelled || errors.Is(ctx.Err(), context.Canceled):
		return resultCancelled, true
	case err == nil:
		out.Model = q.c.ModelName
		q.update(rec, func(current *Record) { takeReading(current, rec, out) })
		return string(out.State), true
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		cause = noAnswerWithin(readBudget)
	case errors.Is(err, llm.ErrTimeout):
		cause = noAnswerWithin(q.c.Timeout)
	case errors.Is(err, llm.ErrNoModel):
		cause = "it does not know the model " + q.c.ModelName
	case errors.Is(err, llm.ErrOffline):
		cause = "no connection"
	default:
		slog.Warn("update notes not read", "stack", r.stack, "service", r.service, "err", err)
		return "", false
	}
	q.mu.Lock()
	q.unanswered[r.ref] = true
	q.mu.Unlock()
	q.update(rec, func(current *Record) {
		current.Why = fmt.Sprintf(whyUnanswered, q.c.Now().Format("15:04"), cause)
		current.State = StateOffline
		if len(current.Steps) > 0 {
			current.State = StateTodo
		}
	})
	return resultOffline, true
}

// takeReading puts out, the reading of read, into the stored record and keeps its ticks.
func takeReading(current *Record, read, out Record) {
	next := out
	// A rebuild meanwhile may list other releases: keep its record and carry the reading into it.
	if !current.BuiltAt.Equal(read.BuiltAt) {
		next = withoutReading(*current)
		next.State, next.Why = stateOfRules(next), ""
		next.ReadAt, next.Model, next.Seconds = time.Time{}, "", 0
		carry(out, &next)
	}
	next.Done = keptTicks(slices.Clone(current.Done), next.Steps)
	*current = next
}

func noAnswerWithin(d time.Duration) string {
	return fmt.Sprintf("no answer within %d s", int(d.Seconds()))
}

// update changes the stored record unless it is about another upgrade than the one read.
func (q *Queue) update(read Record, change func(*Record)) {
	err := q.c.Store.Update(read.Stack, read.Service, func(current *Record) {
		if current.Image == read.Image && current.Running == read.Running && current.Target == read.Target {
			change(current)
		}
	})
	if err != nil {
		slog.Error("update notes not saved", "stack", read.Stack, "service", read.Service, "err", err)
	}
}
