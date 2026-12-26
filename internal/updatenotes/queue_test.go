package updatenotes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"

	"github.com/polandy/skipper-cd/internal/llm"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/relnotes"
)

const gateNote = "Breaking: you must run the database migration manually."

var readTime = time.Date(2026, 3, 4, 14, 5, 0, 0, time.UTC)

// gate is a Chatter whose every call waits until the test answers it.
type gate struct {
	entered chan string // the user text of each call
	answer  chan modelReply
	mu      sync.Mutex
	calls   int
	busy    int
	overlap bool
}

type modelReply struct {
	content string
	err     error
}

func (g *gate) Chat(ctx context.Context, _, user string, _ json.RawMessage) (string, error) {
	g.mu.Lock()
	g.calls++
	g.busy++
	g.overlap = g.overlap || g.busy > 1
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.busy--
		g.mu.Unlock()
	}()
	g.entered <- user
	select {
	case r := <-g.answer:
		return r.content, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (g *gate) count() (calls int, overlap bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls, g.overlap
}

const migrateAnswer = `{"items":[{"kind":"before","text":"Run the migration.","quote":"you must run the database migration manually","fact":""}]}`

const emptyAnswer = `{"items":[]}`

// queueRig is a queue over a real store and a gated model.
type queueRig struct {
	t      *testing.T
	q      *Queue
	store  *Store
	model  *gate
	idle   chan struct{}
	stop   context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	states []Line // the line of db/pg at each publish
}

func newQueueRig(t *testing.T, change func(*QueueConfig)) *queueRig {
	t.Helper()
	r := &queueRig{
		t:     t,
		store: OpenStore(filepath.Join(t.TempDir(), "update-notes.yaml")),
		model: &gate{entered: make(chan string, 16), answer: make(chan modelReply, 16)},
		idle:  make(chan struct{}, 16),
		done:  make(chan struct{}),
	}
	c := QueueConfig{
		Model: r.model, ModelName: "gemma", Store: r.store, ReadAhead: true, Timeout: 90 * time.Second,
		Notes: func(_ context.Context, rec Record) ([]Note, Facts, error) {
			var notes []Note
			for _, release := range rec.Releases {
				notes = append(notes, Note{Tag: release.Tag, URL: release.URL, Text: gateNote})
			}
			return notes, Facts{}, nil
		},
		Now: func() time.Time { return readTime },
	}
	c.OnChange = func() {
		summary := Summarize(r.store.All(), "gemma").WithProgress(r.q.Progress)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.states = append(r.states, summary.Stacks["db"]["pg"])
	}
	if change != nil {
		change(&c)
	}
	r.q = NewQueue(c)
	r.q.idle = func() { r.idle <- struct{}{} }
	return r
}

// start runs the worker and waits until it has found nothing to do, unless something is queued.
func (r *queueRig) start() *queueRig {
	ctx, stop := context.WithCancel(context.Background())
	r.stop = stop
	go func() {
		defer close(r.done)
		r.q.Run(ctx)
	}()
	r.t.Cleanup(func() {
		stop()
		<-r.done
	})
	return r
}

func (r *queueRig) put(rec Record) Record {
	r.t.Helper()
	if err := r.store.Put(rec); err != nil {
		r.t.Fatal(err)
	}
	return rec
}

func (r *queueRig) get(stack, service string) Record {
	r.t.Helper()
	rec, ok := r.store.Get(stack, service)
	if !ok {
		r.t.Fatalf("no record %s/%s", stack, service)
	}
	return rec
}

func (r *queueRig) request(stack, service string) {
	r.t.Helper()
	if err := r.q.Request(stack, service); err != nil {
		r.t.Fatal(err)
	}
}

// answer waits for the next call and answers it; it returns the call's user text.
func (r *queueRig) answer(a modelReply) string {
	r.t.Helper()
	user := <-r.model.entered
	r.model.answer <- a
	return user
}

func (r *queueRig) lines() []Line {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.states)
}

// major is an unread major update with one release; its running tag tells the calls apart.
func major(service, running string) Record {
	return Record{
		Stack: "db", Service: service, Image: "ghcr.io/o/r", Running: running, Target: "9.0.0",
		Level: "major", State: StateNotRead,
		Releases: []ReleaseRef{{Tag: "9.0.0", URL: "https://github.com/o/r/releases/tag/9.0.0"}},
	}
}

func runningIn(user string) string {
	_, rest, _ := strings.Cut(user, "Running version: ")
	running, _, _ := strings.Cut(rest, ". Target")
	return running
}

func TestQueue_OneAtATime(t *testing.T) {
	r := newQueueRig(t, nil)
	for service, running := range map[string]string{"a": "1.0.0", "b": "2.0.0", "c": "3.0.0"} {
		r.put(major(service, running))
	}
	r.q.AfterBuild(r.store.All())
	r.start()

	var order []string
	for range 3 {
		order = append(order, runningIn(r.answer(modelReply{content: emptyAnswer})))
	}
	<-r.idle

	if want := []string{"1.0.0", "2.0.0", "3.0.0"}; !slices.Equal(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
	if calls, overlap := r.model.count(); calls != 3 || overlap {
		t.Errorf("calls = %d, overlap = %t, want 3 and false", calls, overlap)
	}
}

func TestQueue_SecondRequestForTheSameUpdateIsNotQueuedTwice(t *testing.T) {
	r := newQueueRig(t, nil)
	r.put(major("a", "1.0.0"))
	r.put(major("b", "2.0.0"))
	r.put(major("c", "3.0.0"))
	r.q.AfterBuild([]Record{r.get("db", "a"), r.get("db", "b")})
	r.request("db", "c") // a person goes to the front
	r.request("db", "c")
	r.q.AfterBuild([]Record{r.get("db", "c")})
	r.start()

	first := runningIn(<-r.model.entered)
	r.request("db", "c") // it is being read
	r.model.answer <- modelReply{content: emptyAnswer}
	order := []string{first, runningIn(r.answer(modelReply{content: emptyAnswer})), runningIn(r.answer(modelReply{content: emptyAnswer}))}
	<-r.idle

	if want := []string{"3.0.0", "1.0.0", "2.0.0"}; !slices.Equal(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
	if calls, _ := r.model.count(); calls != 3 {
		t.Errorf("calls = %d, want 3", calls)
	}
}

func TestQueue_ReadAheadPicksMajorRuleAndFlagged(t *testing.T) {
	r := newQueueRig(t, nil)
	rec := func(service, level, rule string, state State, words, names []string) {
		m := major(service, service)
		m.Level, m.Rule, m.State = level, rule, state
		m.Releases[0].Words, m.Releases[0].Names = words, names
		if state == StateTodo {
			m.Steps = []Step{{ID: "r1", Origin: OriginRule, Text: "dump"}}
		}
		r.put(m)
	}
	rec("a-major", "major", "", StateNotRead, nil, nil)
	rec("b-rule", "minor", "database series", StateTodo, nil, nil)
	rec("c-words", "minor", "", StateNotRead, []string{"breaking"}, nil)
	rec("d-names", "patch", "", StateOffline, nil, []string{"DB_URL"})
	rec("e-plain", "minor", "", StateNotRead, nil, nil)
	rec("f-patch", "patch", "database patch", StateNothing, nil, nil)
	rec("g-unclear", "major", "downgrade", StateUnclear, nil, nil)
	noReleases := major("h-bare", "h-bare")
	noReleases.Releases = nil
	r.put(noReleases)
	r.q.AfterBuild(r.store.All())
	r.start()

	var read []string
	for range 4 {
		read = append(read, runningIn(r.answer(modelReply{content: emptyAnswer})))
	}
	<-r.idle

	if want := []string{"a-major", "b-rule", "c-words", "d-names"}; !slices.Equal(read, want) {
		t.Errorf("read = %v, want %v", read, want)
	}
	if calls, _ := r.model.count(); calls != 4 {
		t.Errorf("calls = %d, want 4", calls)
	}
}

func TestQueue_ReadAheadOffReadsNothingByItself(t *testing.T) {
	r := newQueueRig(t, func(c *QueueConfig) { c.ReadAhead = false })
	r.put(major("a", "1.0.0"))
	r.put(major("b", "2.0.0"))
	r.q.AfterBuild(r.store.All())
	r.request("db", "b")
	r.start()

	got := runningIn(r.answer(modelReply{content: emptyAnswer}))
	<-r.idle

	if calls, _ := r.model.count(); got != "2.0.0" || calls != 1 {
		t.Errorf("read %s in %d calls, want only the requested 2.0.0", got, calls)
	}
}

func readsCounted(t *testing.T, result string) float64 {
	t.Helper()
	var m dto.Metric
	if err := metrics.UpdateNotesReads.WithLabelValues(result).Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}

func readsTimed(t *testing.T) uint64 {
	t.Helper()
	var m dto.Metric
	if err := metrics.UpdateNotesReadSeconds.Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetHistogram().GetSampleCount()
}

func TestQueue_ResultIsStoredAndPublished(t *testing.T) {
	r := newQueueRig(t, nil).start()
	<-r.idle
	r.put(major("pg", "1.0.0"))
	counted, timed := readsCounted(t, "todo"), readsTimed(t)

	r.request("db", "pg")
	r.answer(modelReply{content: migrateAnswer})
	<-r.idle

	got := r.get("db", "pg")
	if got.State != StateTodo || got.Model != "gemma" || !got.ReadAt.Equal(readTime) || len(got.Steps) != 1 || got.Steps[0].Text != "Run the migration." {
		t.Errorf("record = %+v", got)
	}
	lines := r.lines()
	if last := lines[len(lines)-1]; last.State != StateTodo || last.Steps != 1 || !last.ByModel || last.Progress != [2]int{} {
		t.Errorf("last published = %+v", last)
	}
	if readsCounted(t, "todo") != counted+1 || readsTimed(t) != timed+1 {
		t.Errorf("reads = %v, timed = %d, want one more of each", readsCounted(t, "todo"), readsTimed(t))
	}
}

func TestQueue_ReadingStateIsPublishedWithProgress(t *testing.T) {
	r := newQueueRig(t, nil)
	rec := major("pg", "1.0.0")
	rec.Releases = append([]ReleaseRef{{Tag: "8.0.0", URL: "https://github.com/o/r/releases/tag/8.0.0"}}, rec.Releases...)
	r.put(rec)
	r.request("db", "pg")
	r.start()

	<-r.model.entered
	done, of, _, ok := r.q.Progress("db", "pg")
	first := r.lines()
	stored := r.get("db", "pg").State
	r.model.answer <- modelReply{content: emptyAnswer}
	<-r.model.entered
	second := r.lines()
	r.model.answer <- modelReply{content: emptyAnswer}
	<-r.idle

	if done != 0 || of != 2 || !ok {
		t.Errorf("Progress = %d, %d, %t, want 0, 2, true", done, of, ok)
	}
	if last := first[len(first)-1]; last.State != StateReading || last.Progress != [2]int{0, 2} {
		t.Errorf("published at the first request = %+v", last)
	}
	if last := second[len(second)-1]; last.State != StateReading || last.Progress != [2]int{1, 2} {
		t.Errorf("published at the second request = %+v", last)
	}
	if stored != StateNotRead {
		t.Errorf("stored state while reading = %s, want not_read", stored)
	}
	if _, _, _, ok := r.q.Progress("db", "pg"); ok {
		t.Error("Progress still ok after the reading")
	}
}

func TestQueue_ReadingNamesTheReleaseOfEachPartAndCountsAFailedOne(t *testing.T) {
	r := newQueueRig(t, nil)
	rec := major("pg", "1.0.0")
	rec.Releases = append([]ReleaseRef{{Tag: "8.0.0", URL: "https://github.com/o/r/releases/tag/8.0.0"}}, rec.Releases...)
	r.put(rec)
	r.request("db", "pg")
	r.start()

	r.answer(modelReply{content: "no JSON"})
	r.answer(modelReply{content: "no JSON"})
	<-r.model.entered
	lines := r.lines()
	r.model.answer <- modelReply{content: emptyAnswer}
	<-r.idle

	want := []string{"8.0.0", rec.Releases[1].Tag}
	last := lines[len(lines)-1]
	if !slices.Equal(last.Asking, want) || last.Progress != [2]int{1, 2} {
		t.Errorf("published at the second release = %v %v, want %v [1 2]", last.Asking, last.Progress, want)
	}
}

func TestQueue_OfflineSetsStateAndKeepsOldSteps(t *testing.T) {
	const tail = "). skipper tries again with the next update check."
	for _, tc := range []struct {
		err   error
		cause string
		steps []Step
		state State
	}{
		{llm.ErrOffline, "no connection", nil, StateOffline},
		{llm.ErrNoModel, "it does not know the model gemma", nil, StateOffline},
		{llm.ErrTimeout, "no answer within 90 s", []Step{{ID: "r1", Origin: OriginRule, Text: "dump"}}, StateTodo},
	} {
		r := newQueueRig(t, nil).start()
		<-r.idle
		rec := major("pg", "1.0.0")
		rec.Steps = tc.steps
		r.put(rec)
		counted := readsCounted(t, "offline")

		r.request("db", "pg")
		r.answer(modelReply{err: tc.err})
		<-r.idle

		got := r.get("db", "pg")
		want := "The model did not answer at 14:05 (" + tc.cause + tail
		if got.State != tc.state || got.Why != want || len(got.Steps) != len(tc.steps) || !got.ReadAt.IsZero() {
			t.Errorf("%v: state %s, why %q, %d steps, read at %v; want %s, %q, %d", tc.err, got.State, got.Why, len(got.Steps), got.ReadAt, tc.state, want, len(tc.steps))
		}
		if readsCounted(t, "offline") != counted+1 {
			t.Errorf("%v: offline not counted", tc.err)
		}
	}
}

func TestQueue_OfflineIsNotRetriedUntilTheNextCheck(t *testing.T) {
	r := newQueueRig(t, nil).start()
	<-r.idle
	r.put(major("pg", "1.0.0"))
	r.q.AfterBuild(r.store.All())
	r.answer(modelReply{err: llm.ErrOffline})
	<-r.idle

	if calls, _ := r.model.count(); calls != 1 {
		t.Fatalf("calls = %d after the worker is idle, want 1", calls)
	}
	r.q.AfterBuild(r.store.All())
	r.answer(modelReply{content: emptyAnswer})
	<-r.idle
	if calls, _ := r.model.count(); calls != 2 || r.get("db", "pg").State != StateNothing {
		t.Errorf("calls = %d, state = %s, want 2 and nothing", calls, r.get("db", "pg").State)
	}
}

func TestQueue_CancelStopsTheRunningRead(t *testing.T) {
	r := newQueueRig(t, nil).start()
	<-r.idle
	before := r.put(major("pg", "1.0.0"))
	counted := readsCounted(t, "cancelled")
	r.request("db", "pg")
	<-r.model.entered

	if !r.q.Cancel("db", "pg") {
		t.Error("Cancel = false for the running reading")
	}
	<-r.idle

	got := r.get("db", "pg")
	if got.State != before.State || got.Why != "" || !got.ReadAt.IsZero() {
		t.Errorf("record = %+v, want it unchanged", got)
	}
	lines := r.lines()
	if last := lines[len(lines)-1]; last.State != StateNotRead || last.Progress != [2]int{} {
		t.Errorf("last published = %+v, want the previous record", last)
	}
	if readsCounted(t, "cancelled") != counted+1 {
		t.Error("cancelled not counted")
	}
	if r.q.Cancel("db", "pg") {
		t.Error("Cancel = true with nothing running")
	}
}

func TestQueue_CancelOfAQueuedReadRemovesIt(t *testing.T) {
	r := newQueueRig(t, nil)
	r.put(major("a", "1.0.0"))
	r.put(major("b", "2.0.0"))
	r.q.AfterBuild(r.store.All())
	if !r.q.Cancel("db", "a") {
		t.Error("Cancel = false for a queued reading")
	}
	r.start()

	got := runningIn(r.answer(modelReply{content: emptyAnswer}))
	<-r.idle

	if calls, _ := r.model.count(); got != "2.0.0" || calls != 1 {
		t.Errorf("read %s in %d calls, want only 2.0.0", got, calls)
	}
}

func TestQueue_TenMinuteBudgetEndsARead(t *testing.T) {
	r := newQueueRig(t, nil)
	var budget time.Duration
	r.q.deadline = func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		budget = d
		return context.WithDeadline(ctx, time.Unix(0, 0))
	}
	r.put(major("pg", "1.0.0"))
	r.request("db", "pg")
	r.start()
	<-r.idle

	got := r.get("db", "pg")
	want := "The model did not answer at 14:05 (no answer within 600 s). skipper tries again with the next update check."
	if budget != 10*time.Minute || got.State != StateOffline || got.Why != want {
		t.Errorf("budget %v, state %s, why %q", budget, got.State, got.Why)
	}
	if calls, _ := r.model.count(); calls != 0 {
		t.Errorf("calls = %d with the budget spent, want 0", calls)
	}
}

func TestQueue_ShutdownCancelsAndJoins(t *testing.T) {
	r := newQueueRig(t, nil)
	before := r.put(major("pg", "1.0.0"))
	r.put(major("z", "2.0.0"))
	r.q.AfterBuild(r.store.All())
	r.start()
	<-r.model.entered

	r.stop()
	<-r.done

	if calls, _ := r.model.count(); calls != 1 {
		t.Errorf("calls = %d, want only the one in flight", calls)
	}
	if got := r.get("db", "pg"); got.State != before.State || got.Why != "" {
		t.Errorf("record = %+v, want it unchanged", got)
	}
}

func TestQueue_ReadResultIsReusedForTheSameSpanAndModel(t *testing.T) {
	r := newQueueRig(t, nil)
	read := major("a", "1.0.0")
	read.Model, read.ReadAt, read.Releases[0].Read = "gemma", readTime, true
	r.put(read)
	other := major("b", "2.0.0")
	other.Model, other.ReadAt = "older-model", readTime
	r.put(other)
	grown := major("c", "3.0.0")
	grown.Model, grown.ReadAt, grown.Releases[0].Unseen = "gemma", readTime, true
	r.put(grown)
	r.q.AfterBuild(r.store.All())
	r.start()

	got := []string{runningIn(r.answer(modelReply{content: emptyAnswer})), runningIn(r.answer(modelReply{content: emptyAnswer}))}
	<-r.idle

	if want := []string{"2.0.0", "3.0.0"}; !slices.Equal(got, want) {
		t.Errorf("read = %v, want %v", got, want)
	}
	if calls, _ := r.model.count(); calls != 2 {
		t.Errorf("calls = %d, want 2", calls)
	}
}

// A rebuild or a tick while the model reads must survive the reading.
func TestQueue_ResultDoesNotOverwriteWhatChangedMeanwhile(t *testing.T) {
	r := newQueueRig(t, nil).start()
	<-r.idle
	rec := major("pg", "1.0.0")
	rec.Steps = []Step{{ID: "r1", Origin: OriginRule, Text: "dump"}}
	r.put(rec)
	r.request("db", "pg")
	<-r.model.entered
	rec.Done = []string{"r1"}
	r.put(rec)
	r.model.answer <- modelReply{content: emptyAnswer}
	<-r.idle
	if got := r.get("db", "pg"); !slices.Equal(got.Done, []string{"r1"}) || got.ReadAt.IsZero() {
		t.Errorf("done = %v, read at %v, want the tick kept", got.Done, got.ReadAt)
	}

	r.request("db", "pg")
	<-r.model.entered
	newer := major("pg", "1.0.0")
	newer.Target = "10.0.0"
	r.put(newer)
	r.model.answer <- modelReply{content: migrateAnswer}
	<-r.idle
	if got := r.get("db", "pg"); got.Target != "10.0.0" || got.State != StateNotRead || len(got.Steps) != 0 {
		t.Errorf("record = %+v, want the newer update untouched", got)
	}
}

func TestQueue_RequestRefusesWhatCannotBeRead(t *testing.T) {
	r := newQueueRig(t, nil)
	bare := major("pg", "1.0.0")
	bare.Releases = nil
	r.put(bare)

	if err := r.q.Request("db", "nope"); !errors.Is(err, ErrNoRecord) || err.Error() != "no update record for db/nope" {
		t.Errorf("unknown: %v", err)
	}
	if err := r.q.Request("db", "pg"); !errors.Is(err, ErrNoReleases) || err.Error() != "no release notes to read for db/pg" {
		t.Errorf("without releases: %v", err)
	}
}

func TestQueue_FailedFetchLeavesTheRecord(t *testing.T) {
	r := newQueueRig(t, func(c *QueueConfig) {
		c.Notes = func(context.Context, Record) ([]Note, Facts, error) { return nil, Facts{}, errors.New("rate limited") }
	}).start()
	<-r.idle
	before := r.put(major("pg", "1.0.0"))
	r.request("db", "pg")
	<-r.idle

	lines := r.lines()
	if got := r.get("db", "pg"); got.State != before.State || got.Why != "" || len(lines) == 0 || lines[len(lines)-1].State != StateNotRead {
		t.Errorf("record = %+v, published %+v", got, lines)
	}
	if calls, _ := r.model.count(); calls != 0 {
		t.Errorf("calls = %d, want 0", calls)
	}
}

func texts(notes Notes, target Target) ([]Note, error) {
	return NewBuilder(notes, nil, true, time.Now).Texts(context.Background(), target)
}

func TestTexts_FetchesTheSpanOfTheRecordedUpdate(t *testing.T) {
	notes := &fakeNotes{releases: releases("v3.0.0", "v2.0.0", "v1.0.0")}
	got, err := texts(notes, app("1.0.0", "2.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	var tags []string
	for _, n := range got {
		tags = append(tags, n.Tag)
	}
	if !slices.Equal(tags, []string{"v2.0.0"}) || got[0].Text == "" || !notes.deadline {
		t.Errorf("notes = %+v, deadline %t", got, notes.deadline)
	}

	page := app("1.0.0", "2.0.0-alpine")
	page.ConfigSource = "https://example.com/r/{version}"
	if got, err = texts(notes, page); err != nil || len(got) != 1 || got[0].Tag != "2.0.0" {
		t.Errorf("page notes = %+v, %v", got, err)
	}
}

func TestTexts_FailsWithoutASourceOrAList(t *testing.T) {
	down := errors.New("down")
	if _, err := texts(&fakeNotes{err: down}, app("1.0.0", "2.0.0")); !errors.Is(err, down) {
		t.Errorf("err = %v, want %v", err, down)
	}
	_, err := texts(&fakeNotes{}, target("web", "nginx", "1.0.0", "2.0.0"))
	if err == nil || err.Error() != "no release notes source for nginx" {
		t.Errorf("err = %v", err)
	}
}

func wantLimited(t *testing.T, err error) {
	t.Helper()
	var limited relnotes.RateLimitedError
	if !errors.As(err, &limited) || limited.Host != "api.github.com" {
		t.Errorf("err = %v, want the rate limit of api.github.com", err)
	}
}

func TestTexts_LeavesARateLimitedHostAlone(t *testing.T) {
	now := readTime
	notes := &fakeNotes{releases: releases("v2.0.0"), err: relnotes.RateLimitedError{Host: "api.github.com", Until: now.Add(time.Hour)}}
	b := NewBuilder(notes, OpenStore(filepath.Join(t.TempDir(), "n.yaml")), true, func() time.Time { return now })
	_, err := b.Texts(context.Background(), app("1.0.0", "2.0.0"))
	wantLimited(t, err)
	notes.err = nil

	_, err = b.Texts(context.Background(), app("1.0.0", "2.0.0"))
	wantLimited(t, err)
	if err := b.Build(context.Background(), []Target{app("1.0.0", "2.0.0")}); err != nil {
		t.Fatal(err)
	}
	if len(notes.calls) != 1 {
		t.Fatalf("calls = %v before the named time, want one", notes.calls)
	}

	now = now.Add(2 * time.Hour)
	if _, err := b.Texts(context.Background(), app("1.0.0", "2.0.0")); err != nil || len(notes.calls) != 2 {
		t.Errorf("after the named time: %v, calls = %v", err, notes.calls)
	}
}

func TestTexts_HonoursALimitMetByABuild(t *testing.T) {
	notes := &fakeNotes{err: relnotes.RateLimitedError{Host: "api.github.com"}}
	b := NewBuilder(notes, OpenStore(filepath.Join(t.TempDir(), "n.yaml")), true, time.Now)
	if err := b.Build(context.Background(), []Target{app("1.0.0", "2.0.0")}); err != nil {
		t.Fatal(err)
	}
	notes.err = nil

	_, err := b.Texts(context.Background(), app("1.0.0", "2.0.0"))
	wantLimited(t, err)
	if len(notes.calls) != 1 {
		t.Fatalf("calls = %v, want only the build's", notes.calls)
	}
	// A wait without a time ends with the next build.
	if err := b.Build(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Texts(context.Background(), app("1.0.0", "2.0.0")); err != nil || len(notes.calls) != 2 {
		t.Errorf("after the next build: %v, calls = %v", err, notes.calls)
	}
}

// The offline sentence promises a retry, also for what read-ahead would not pick.
func TestQueue_UnansweredRequestIsRetriedWithTheNextCheck(t *testing.T) {
	r := newQueueRig(t, func(c *QueueConfig) { c.ReadAhead = false }).start()
	<-r.idle
	rec := major("pg", "1.0.0")
	rec.Level, rec.Model, rec.ReadAt, rec.State = "minor", "gemma", readTime, StateNothing
	r.put(rec)
	r.request("db", "pg")
	r.answer(modelReply{err: llm.ErrOffline})
	<-r.idle

	r.q.AfterBuild(r.store.All())
	r.answer(modelReply{content: emptyAnswer})
	<-r.idle
	r.q.AfterBuild(r.store.All()) // answered: nothing left to retry
	r.request("db", "pg")
	r.answer(modelReply{content: emptyAnswer})
	<-r.idle

	if calls, _ := r.model.count(); calls != 3 {
		t.Errorf("calls = %d, want 3", calls)
	}
}

// After a restart the stored state alone says that the model did not answer.
func TestQueue_ReadAheadRetriesAStoredOfflineRecordThatWasReadBefore(t *testing.T) {
	r := newQueueRig(t, nil)
	rec := major("pg", "1.0.0")
	rec.Model, rec.ReadAt, rec.State = "gemma", readTime, StateOffline
	r.put(rec)
	r.q.AfterBuild(r.store.All())
	r.start()
	r.answer(modelReply{content: emptyAnswer})
	<-r.idle
}

func TestQueue_RetrySurvivesAFailedFetch(t *testing.T) {
	var down error
	r := newQueueRig(t, func(c *QueueConfig) {
		fetch := c.Notes
		c.ReadAhead = false
		c.Notes = func(ctx context.Context, rec Record) ([]Note, Facts, error) {
			if down != nil {
				return nil, Facts{}, down
			}
			return fetch(ctx, rec)
		}
	}).start()
	<-r.idle
	r.put(major("pg", "1.0.0"))
	r.request("db", "pg")
	r.answer(modelReply{err: llm.ErrOffline})
	<-r.idle

	down = errors.New("rate limited")
	r.q.AfterBuild(r.store.All())
	<-r.idle
	down = nil
	r.q.AfterBuild(r.store.All())
	r.answer(modelReply{content: emptyAnswer})
	<-r.idle

	if calls, _ := r.model.count(); calls != 2 || r.get("db", "pg").State != StateNothing {
		t.Errorf("calls = %d, state = %s, want 2 and nothing", calls, r.get("db", "pg").State)
	}
}

func TestQueue_CancelDropsTheRetry(t *testing.T) {
	r := newQueueRig(t, func(c *QueueConfig) { c.ReadAhead = false }).start()
	<-r.idle
	r.put(major("pg", "1.0.0"))
	r.request("db", "pg")
	r.answer(modelReply{err: llm.ErrOffline})
	<-r.idle

	r.q.Cancel("db", "pg")
	r.q.AfterBuild(r.store.All())

	if r.q.Cancel("db", "pg") {
		t.Error("a cancelled update was queued again")
	}
}

func TestQueue_ReadingKeepsAReleaseARebuildAdded(t *testing.T) {
	for _, tc := range []struct {
		answer string
		state  State
		read   bool
	}{
		{migrateAnswer, StateTodo, true},
		{emptyAnswer, StateNotRead, false}, // no verdict about a release the model did not see
	} {
		r := newQueueRig(t, nil).start()
		<-r.idle
		rec := r.put(major("pg", "1.0.0"))
		r.request("db", "pg")
		<-r.model.entered
		rebuilt := major("pg", "1.0.0")
		rebuilt.BuiltAt = rec.BuiltAt.Add(time.Hour)
		rebuilt.Releases = append([]ReleaseRef{{Tag: "8.0.0", URL: "https://github.com/o/r/releases/tag/8.0.0"}}, rebuilt.Releases...)
		r.put(rebuilt)
		r.model.answer <- modelReply{content: tc.answer}
		<-r.idle

		got := r.get("db", "pg")
		if len(got.Releases) != 2 || got.State != tc.state || got.ReadAt.IsZero() == tc.read || !got.BuiltAt.Equal(rebuilt.BuiltAt) {
			t.Fatalf("%s: record = %+v", tc.state, got)
		}
		if tc.read && (!got.Releases[0].Unseen || got.Releases[1].Unseen || !got.Releases[1].Read || len(got.Steps) != 1) {
			t.Errorf("releases = %+v, steps = %+v", got.Releases, got.Steps)
		}
	}
}

func TestQueue_LogsAReadingWithoutTheQuote(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(previous)
	r := newQueueRig(t, nil).start()
	<-r.idle
	r.put(major("pg", "1.0.0"))

	r.request("db", "pg")
	r.answer(modelReply{content: `{"items":[` +
		`{"kind":"before","text":"Run the migration.","quote":"you must run the database migration manually","fact":""},` +
		`{"kind":"before","text":"Invented.","quote":"a passage that is nowhere in the notes","fact":""}]}`})
	<-r.idle

	const want = `level=INFO msg="update notes read" stack=db service=pg state=todo seconds=0 kept=1 dropped=1`
	if !strings.Contains(log.String(), want) {
		t.Errorf("log = %s, want %s", log.String(), want)
	}
	for _, private := range []string{"database migration", "nowhere in the notes"} {
		if strings.Contains(log.String(), private) {
			t.Errorf("log holds %q:\n%s", private, log.String())
		}
	}
}
