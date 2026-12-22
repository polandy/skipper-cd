package reconcile

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// failTimeout only stops a broken test from hanging; no assertion depends on it.
const failTimeout = 5 * time.Second

// fakeReconciler counts passes exactly and signals each one best-effort.
type fakeReconciler struct {
	passes atomic.Int32
	signal chan struct{}
	ran    bool // what Reconcile reports (false = "deploy already in progress")
}

func newFakeReconciler(ran bool) *fakeReconciler {
	return &fakeReconciler{signal: make(chan struct{}, 64), ran: ran}
}

func (f *fakeReconciler) Reconcile(context.Context) bool {
	f.passes.Add(1)
	select {
	case f.signal <- struct{}{}:
	default:
	}
	return f.ran
}

// awaitPass blocks until the loop reports one completed pass.
func (f *fakeReconciler) awaitPass(t *testing.T) {
	t.Helper()
	select {
	case <-f.signal:
	case <-time.After(failTimeout):
		t.Fatal("the loop did not run a reconcile pass")
	}
}

// runLoop starts the loop and returns a stop that waits for it to return.
func runLoop(t *testing.T, start func(context.Context)) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		start(ctx)
		close(done)
	}()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(failTimeout):
			t.Fatal("the loop did not return after its context was cancelled")
		}
	}
}

// tick delivers one tick and waits for the pass it causes.
func tick(t *testing.T, ticks chan<- time.Time, r *fakeReconciler) {
	t.Helper()
	ticks <- time.Now()
	r.awaitPass(t)
}

func TestLoop_RunsOnePassPerTick(t *testing.T) {
	r := newFakeReconciler(true)
	ticks := make(chan time.Time)
	l := New(time.Hour, r)
	stop := runLoop(t, func(ctx context.Context) { l.run(ctx, ctx, ticks) })

	for range 3 {
		tick(t, ticks, r)
	}
	// Stopping settles the count, so the upper bound is read off a finished goroutine.
	stop()

	if got := r.passes.Load(); got != 3 {
		t.Errorf("three ticks must cause exactly three passes, got %d", got)
	}
}

func TestLoop_KeepsTickingWhenPassIsSkipped(t *testing.T) {
	r := newFakeReconciler(false)
	ticks := make(chan time.Time)
	l := New(time.Hour, r)
	stop := runLoop(t, func(ctx context.Context) { l.run(ctx, ctx, ticks) })

	for range 3 {
		tick(t, ticks, r)
	}
	stop()

	if got := r.passes.Load(); got != 3 {
		t.Errorf("a skipped pass must not stop the loop; want 3 passes, got %d", got)
	}
}

func TestLoop_StopsOnContextCancel(t *testing.T) {
	r := newFakeReconciler(true)
	ticks := make(chan time.Time)
	l := New(time.Hour, r)
	stop := runLoop(t, func(ctx context.Context) { l.run(ctx, ctx, ticks) })

	tick(t, ticks, r)
	stop()

	if got := r.passes.Load(); got != 1 {
		t.Errorf("no pass may run after cancel; want 1 pass, got %d", got)
	}
}

func TestLoop_RunDrivesPassesOnItsOwnTicker(t *testing.T) {
	// Run's own ticker: the interval is short, but the test blocks on the pass, not on time.
	r := newFakeReconciler(true)
	l := New(time.Millisecond, r)
	stop := runLoop(t, func(ctx context.Context) { l.Run(ctx, ctx) })

	r.awaitPass(t)
	stop()

	if got := r.passes.Load(); got < 1 {
		t.Errorf("Run must drive passes on its own ticker, got %d", got)
	}
}

func TestLoop_DisabledWhenIntervalNonPositive(t *testing.T) {
	for _, interval := range []time.Duration{0, -time.Second} {
		r := newFakeReconciler(true)
		// Synchronous: a disabled loop that started ticking would hang this test.
		New(interval, r).Run(t.Context(), t.Context())

		if got := r.passes.Load(); got != 0 {
			t.Errorf("interval %v must disable the loop, got %d passes", interval, got)
		}
	}
}

// blockingReconciler hands out its pass context and stays in the pass until released.
type blockingReconciler struct {
	entered chan context.Context
	release chan struct{}
}

func (b *blockingReconciler) Reconcile(ctx context.Context) bool {
	b.entered <- ctx
	<-b.release
	return true
}

// Shutdown stops the ticking but lets the running deploy drain (ADR-0007).
func TestLoop_PassOutlivesTheLoopContext(t *testing.T) {
	r := &blockingReconciler{entered: make(chan context.Context, 1), release: make(chan struct{})}
	loopCtx, stopLoop := context.WithCancel(context.Background())
	passCtx, cancelPass := context.WithCancel(context.Background())
	defer cancelPass()
	ticks := make(chan time.Time, 1)
	done := make(chan struct{})
	go func() {
		New(time.Hour, r).run(loopCtx, passCtx, ticks)
		close(done)
	}()

	ticks <- time.Now()
	got := <-r.entered
	stopLoop()
	if err := got.Err(); err != nil {
		t.Errorf("pass context after the loop was stopped = %v, want it still alive", err)
	}
	cancelPass()
	if got.Err() == nil {
		t.Error("cancelling passCtx must reach the running pass")
	}
	close(r.release)
	<-done
}

// A tick that is ready together with the stop must not start a deploy; repeated because select picks at random.
func TestLoop_StartsNoPassOnceStopped(t *testing.T) {
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	r := newFakeReconciler(true)
	for range 100 {
		ticks := make(chan time.Time, 1)
		ticks <- time.Now()
		New(time.Hour, r).run(stopped, context.Background(), ticks)
	}
	if got := r.passes.Load(); got != 0 {
		t.Errorf("a stopped loop started %d passes, want 0", got)
	}
}
