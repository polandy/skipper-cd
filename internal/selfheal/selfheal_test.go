package selfheal_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/selfheal"
)

// fakeHealer records Heal calls and returns a scripted (ran, err).
type fakeHealer struct {
	calls     []string
	lastDrift []events.DriftedService
	ran       bool
	err       error
}

func (f *fakeHealer) Heal(_ context.Context, stack string, drift []events.DriftedService) (bool, error) {
	f.calls = append(f.calls, stack)
	f.lastDrift = drift
	return f.ran, f.err
}

// clock is an injectable time source.
type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func snap(stack string, st health.Status) health.Snapshot {
	return health.Snapshot{Stacks: map[string]health.StackHealth{stack: {Status: st}}}
}

// newEngine builds an Engine with all stacks enabled and the given pacing.
func newEngine(h selfheal.Healer, clk *clock, minPolls, maxAttempts int, cooldown time.Duration, onExhausted func(string)) *selfheal.Engine {
	return selfheal.New(selfheal.Config{
		Healer:            h,
		Enabled:           func(string) bool { return true },
		MinUnhealthyPolls: minPolls,
		MaxAttempts:       maxAttempts,
		Cooldown:          cooldown,
		OnExhausted:       onExhausted,
		Now:               clk.now,
	})
}

func TestEngine_DebouncesBeforeHealing(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	eng := newEngine(h, clk, 3, 3, time.Minute, nil)

	// Two degraded polls stay below the debounce.
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	if len(h.calls) != 0 {
		t.Fatalf("no heal expected before min_unhealthy_polls, got %d", len(h.calls))
	}
	// The third crosses it.
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	if len(h.calls) != 1 {
		t.Fatalf("expected one heal at the debounce threshold, got %d", len(h.calls))
	}
}

func TestEngine_PassesDegradedServicesAsDrift(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	eng := newEngine(h, clk, 1, 3, time.Minute, nil)

	sh := health.StackHealth{
		Status: health.Unhealthy,
		Services: []health.ServiceHealth{
			{Name: "api", Status: health.Unhealthy},
			{Name: "sidecar", Status: health.Healthy},
			{Name: "worker", Status: health.Stopped},
		},
	}
	eng.Observe(context.Background(), context.Background(), health.Snapshot{Stacks: map[string]health.StackHealth{"web": sh}})

	want := []events.DriftedService{
		{Name: "api", Status: "unhealthy"},
		{Name: "worker", Status: "stopped"},
	}
	if len(h.lastDrift) != len(want) {
		t.Fatalf("expected %d drifted services, got %+v", len(want), h.lastDrift)
	}
	for i, d := range want {
		if h.lastDrift[i] != d {
			t.Fatalf("drift[%d] = %+v, want %+v", i, h.lastDrift[i], d)
		}
	}
}

func TestEngine_DoesNotHealIdleOnDemandStack(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	eng := newEngine(h, clk, 1, 3, 0, nil)

	// Idle on-demand containers are intended, not drift (ADR-0029).
	sh := health.StackHealth{
		Status: health.Stopped,
		Services: []health.ServiceHealth{
			{Name: "whoami", Status: health.Stopped, OnDemand: true},
		},
	}
	for range 3 {
		eng.Observe(context.Background(), context.Background(), health.Snapshot{Stacks: map[string]health.StackHealth{"whoami": sh}})
	}
	if len(h.calls) != 0 {
		t.Fatalf("an idle on-demand stack must never be healed, got %v", h.calls)
	}
}

func TestEngine_HealsRealDriftAlongsideIdleOnDemand(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	eng := newEngine(h, clk, 1, 3, time.Minute, nil)

	sh := health.StackHealth{
		Status: health.Stopped,
		Services: []health.ServiceHealth{
			{Name: "api", Status: health.Stopped},
			{Name: "batch", Status: health.Stopped, OnDemand: true},
		},
	}
	eng.Observe(context.Background(), context.Background(), health.Snapshot{Stacks: map[string]health.StackHealth{"web": sh}})

	if len(h.calls) != 1 {
		t.Fatalf("a stack with a genuinely down service must heal, got %d", len(h.calls))
	}
	want := []events.DriftedService{{Name: "api", Status: "stopped"}}
	if len(h.lastDrift) != len(want) || h.lastDrift[0] != want[0] {
		t.Fatalf("drift should list only the real down service, got %+v", h.lastDrift)
	}
}

func TestEngine_HealsStoppedStackWithoutServiceDetail(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	eng := newEngine(h, clk, 1, 3, 0, nil)

	eng.Observe(context.Background(), context.Background(), snap("web", health.Stopped))
	if len(h.calls) != 1 {
		t.Fatalf("a stopped stack with no service detail must still heal, got %d", len(h.calls))
	}
}

func TestEngine_HonoursCooldownBetweenAttempts(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	eng := newEngine(h, clk, 1, 5, time.Minute, nil)

	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy)) // heal #1
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy)) // within cooldown → skip
	if len(h.calls) != 1 {
		t.Fatalf("cooldown should block the second heal, got %d", len(h.calls))
	}
	clk.advance(time.Minute)
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy)) // cooldown elapsed → heal #2
	if len(h.calls) != 2 {
		t.Fatalf("expected a second heal after cooldown, got %d", len(h.calls))
	}
}

func TestEngine_GivesUpAfterMaxAttempts(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	var exhausted []string
	eng := newEngine(h, clk, 1, 2, time.Minute, func(s string) { exhausted = append(exhausted, s) })

	// Perform maxAttempts heals, advancing past the cooldown each time.
	for range 5 {
		eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
		clk.advance(time.Minute)
	}
	if len(h.calls) != 2 {
		t.Fatalf("expected exactly max_attempts=2 heals, got %d", len(h.calls))
	}
	if len(exhausted) != 1 || exhausted[0] != "web" {
		t.Fatalf("expected heal_exhausted emitted once for web, got %v", exhausted)
	}
}

func TestEngine_RecoveryResetsBreaker(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	eng := newEngine(h, clk, 1, 2, 0, nil)

	// Exhaust it.
	for range 4 {
		eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	}
	if len(h.calls) != 2 {
		t.Fatalf("expected 2 heals before recovery, got %d", len(h.calls))
	}
	// Recover, then degrade again — a fresh outage heals anew.
	eng.Observe(context.Background(), context.Background(), snap("web", health.Healthy))
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	if len(h.calls) != 3 {
		t.Fatalf("recovery should reset the breaker so a new outage heals, got %d", len(h.calls))
	}
}

func TestEngine_ResetClearsBreaker(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	eng := newEngine(h, clk, 1, 1, 0, nil)

	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy)) // heal #1, now exhausted budget
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy)) // attempts hit max
	if len(h.calls) != 1 {
		t.Fatalf("expected 1 heal, got %d", len(h.calls))
	}
	eng.Reset("web") // a real git deploy ran
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	if len(h.calls) != 2 {
		t.Fatalf("Reset should give a fresh attempt budget, got %d", len(h.calls))
	}
}

func TestEngine_IgnoresDisabledStacks(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	eng := selfheal.New(selfheal.Config{
		Healer:            h,
		Enabled:           func(s string) bool { return s == "web" },
		MinUnhealthyPolls: 1,
		MaxAttempts:       3,
		Cooldown:          0,
		Now:               clk.now,
	})
	eng.Observe(context.Background(), context.Background(), snap("db", health.Unhealthy))
	if len(h.calls) != 0 {
		t.Fatalf("a stack without self-heal must never be healed, got %v", h.calls)
	}
}

func TestEngine_IgnoresStartingAndUnknown(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	eng := newEngine(h, clk, 1, 3, 0, nil)

	eng.Observe(context.Background(), context.Background(), snap("web", health.Starting))
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unknown))
	if len(h.calls) != 0 {
		t.Fatalf("starting/unknown must never trigger a heal, got %v", h.calls)
	}
}

func unknownWith(st health.Status) health.Snapshot {
	return health.Snapshot{Stacks: map[string]health.StackHealth{"web": {
		Status: health.Unknown,
		Services: []health.ServiceHealth{
			{Name: "app", Status: st},
			{Name: "worker", Status: health.Unknown},
		},
	}}}
}

func TestEngine_IgnoresAnUnknownStackWhateverItsServicesSay(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	eng := newEngine(h, clk, 1, 3, 0, nil)

	eng.Observe(context.Background(), context.Background(), unknownWith(health.Unhealthy))
	if len(h.calls) != 0 {
		t.Fatalf("a partly unread stack must never trigger a heal, got %v", h.calls)
	}
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	if len(h.calls) != 1 {
		t.Fatalf("expected the fully read unhealthy stack to heal, got %v", h.calls)
	}
}

func TestEngine_UnknownStackIsNoRecovery(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	eng := newEngine(h, clk, 1, 1, 0, nil)

	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	eng.Observe(context.Background(), context.Background(), unknownWith(health.Healthy))
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	if len(h.calls) != 1 {
		t.Fatalf("an unknown read must not reset the exhausted breaker, got %d heals", len(h.calls))
	}
}

func TestEngine_SkippedHealDoesNotConsumeBudget(t *testing.T) {
	h := &fakeHealer{ran: false} // deploy already in progress → skipped
	clk := &clock{t: time.Unix(1000, 0)}
	eng := newEngine(h, clk, 1, 1, time.Minute, nil)

	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy)) // attempted but skipped
	if len(h.calls) != 1 {
		t.Fatalf("expected one heal attempt, got %d", len(h.calls))
	}
	// A skipped heal set no cooldown and spent no attempt: the next poll retries.
	h.ran = true
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	if len(h.calls) != 2 {
		t.Fatalf("a skipped heal must not consume the budget or set cooldown, got %d", len(h.calls))
	}
}

// healedRecorder records OnHealed calls.
type healedRecorder struct {
	stacks []string
	after  []time.Duration
	drift  [][]events.DriftedService
}

func (r *healedRecorder) record(stack string, after time.Duration, drift []events.DriftedService) {
	r.stacks = append(r.stacks, stack)
	r.after = append(r.after, after)
	r.drift = append(r.drift, drift)
}

func newEngineWithHealed(h selfheal.Healer, clk *clock, maxAttempts int, cooldown time.Duration, rec *healedRecorder, onExhausted func(string)) *selfheal.Engine {
	return selfheal.New(selfheal.Config{
		Healer:            h,
		Enabled:           func(string) bool { return true },
		MinUnhealthyPolls: 1,
		MaxAttempts:       maxAttempts,
		Cooldown:          cooldown,
		OnExhausted:       onExhausted,
		OnHealed:          rec.record,
		Now:               clk.now,
	})
}

func unhealthyAPI(stack string) health.Snapshot {
	return health.Snapshot{Stacks: map[string]health.StackHealth{stack: {
		Status:   health.Unhealthy,
		Services: []health.ServiceHealth{{Name: "api", Status: health.Unhealthy}},
	}}}
}

// The two recorded redeploys prove the silent attempts were attempts, not skipped polls.
func TestEngine_ReportsHealedOnlyOnObservedRecovery(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	rec := &healedRecorder{}
	eng := newEngineWithHealed(h, clk, 3, time.Minute, rec, nil)
	ctx := context.Background()

	eng.Observe(ctx, ctx, unhealthyAPI("web")) // redeploy #1
	clk.advance(time.Minute)
	eng.Observe(ctx, ctx, unhealthyAPI("web")) // still down → redeploy #2
	if len(h.calls) != 2 {
		t.Fatalf("expected two redeploys, got %d", len(h.calls))
	}
	if len(rec.stacks) != 0 {
		t.Fatalf("no healed report while the stack stays degraded, got %v", rec.stacks)
	}

	clk.advance(30 * time.Second)
	eng.Observe(ctx, ctx, snap("web", health.Healthy))
	eng.Observe(ctx, ctx, snap("web", health.Healthy)) // a second healthy poll reports nothing more

	if len(rec.stacks) != 1 || rec.stacks[0] != "web" {
		t.Fatalf("expected exactly one healed report for web, got %v", rec.stacks)
	}
	if rec.after[0] != 90*time.Second {
		t.Errorf("after = %v, want the time from the first redeploy (90s)", rec.after[0])
	}
	if len(rec.drift[0]) != 1 || rec.drift[0][0].Name != "api" {
		t.Errorf("drift = %+v, want the first redeploy's drift", rec.drift[0])
	}
}

// The exhausted callback proves the give-up state was reached before the recovery.
func TestEngine_DoesNotReportHealedAfterGivingUp(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	rec := &healedRecorder{}
	var exhausted []string
	eng := newEngineWithHealed(h, clk, 1, time.Minute, rec, func(s string) { exhausted = append(exhausted, s) })
	ctx := context.Background()

	eng.Observe(ctx, ctx, unhealthyAPI("web")) // redeploy #1, the only one allowed
	clk.advance(time.Minute)
	eng.Observe(ctx, ctx, unhealthyAPI("web")) // exhausted
	if len(exhausted) != 1 {
		t.Fatalf("expected self-heal to give up, got %v", exhausted)
	}

	eng.Observe(ctx, ctx, snap("web", health.Healthy))
	if len(rec.stacks) != 0 {
		t.Errorf("a recovery after giving up must not be reported healed, got %v", rec.stacks)
	}
}

// Zero redeploys are the positive signal.
func TestEngine_DoesNotReportHealedWithoutARedeploy(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	rec := &healedRecorder{}
	eng := selfheal.New(selfheal.Config{
		Healer: h, Enabled: func(string) bool { return true },
		MinUnhealthyPolls: 2, MaxAttempts: 3, Cooldown: time.Minute,
		OnHealed: rec.record, Now: clk.now,
	})
	ctx := context.Background()

	eng.Observe(ctx, ctx, unhealthyAPI("web"))
	eng.Observe(ctx, ctx, snap("web", health.Healthy))
	if len(h.calls) != 0 {
		t.Fatalf("precondition: no redeploy under the debounce, got %d", len(h.calls))
	}
	if len(rec.stacks) != 0 {
		t.Errorf("a blip without a redeploy is not a heal, got %v", rec.stacks)
	}
}

// Each heal call proves the cycle reached the trigger.
func TestEngine_FlappingStackKeepsItsAttemptBudget(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	exhausted := 0
	eng := newEngine(h, clk, 2, 2, 0, func(string) { exhausted++ })

	for range 3 {
		eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
		eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
		eng.Observe(context.Background(), context.Background(), snap("web", health.Healthy))
	}
	if len(h.calls) != 2 {
		t.Fatalf("a flapping stack must share one budget of 2 heals, got %d", len(h.calls))
	}
	if exhausted != 1 {
		t.Fatalf("expected the breaker to trip once, got %d", exhausted)
	}
}

func TestEngine_OutageEndsAfterAsManyHealthyPollsAsTheDebounce(t *testing.T) {
	h := &fakeHealer{ran: true}
	clk := &clock{t: time.Unix(1000, 0)}
	rec := &healedRecorder{}
	eng := selfheal.New(selfheal.Config{
		Healer: h, Enabled: func(string) bool { return true },
		MinUnhealthyPolls: 2, MaxAttempts: 3, OnHealed: rec.record, Now: clk.now,
	})

	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy)) // heal
	clk.advance(30 * time.Second)
	eng.Observe(context.Background(), context.Background(), snap("web", health.Healthy))
	if len(h.calls) != 1 || len(rec.stacks) != 0 {
		t.Fatalf("after one healthy poll: want 1 heal and no healed yet, got %d heals, healed %v", len(h.calls), rec.stacks)
	}
	clk.advance(30 * time.Second)
	eng.Observe(context.Background(), context.Background(), snap("web", health.Healthy))
	if len(rec.stacks) != 1 || rec.after[0] != 30*time.Second {
		t.Fatalf("want one healed after 30s, got %v %v", rec.stacks, rec.after)
	}
}

// The second heal is the positive signal of a fresh budget.
func TestEngine_PrunesStateOfStacksNoLongerObserved(t *testing.T) {
	for _, tc := range []struct {
		name string
		gone func(eng *selfheal.Engine, enabled *bool)
	}{
		{"removed from the snapshot", func(eng *selfheal.Engine, _ *bool) {
			eng.Observe(context.Background(), context.Background(), health.Snapshot{Stacks: map[string]health.StackHealth{}})
		}},
		{"opted out", func(eng *selfheal.Engine, enabled *bool) {
			*enabled = false
			eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
			*enabled = true
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &fakeHealer{ran: true}
			enabled := true
			eng := selfheal.New(selfheal.Config{
				Healer: h, Enabled: func(string) bool { return enabled },
				MinUnhealthyPolls: 1, MaxAttempts: 1, Now: (&clock{t: time.Unix(1000, 0)}).now,
			})
			eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy)) // heal, budget spent
			eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy)) // exhausted
			tc.gone(eng, &enabled)
			eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
			if len(h.calls) != 2 {
				t.Fatalf("expected a fresh budget after the state was dropped, got %d heals", len(h.calls))
			}
		})
	}
}

func TestEngine_DeclinedHealSpendsNoBudgetAndLogsOnce(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	h := &fakeHealer{ran: false, err: errors.New("pending change")}
	eng := newEngine(h, &clock{t: time.Unix(1000, 0)}, 1, 1, 0, nil)
	for range 3 {
		eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	}
	if len(h.calls) != 3 {
		t.Fatalf("expected a heal attempt per poll, got %d", len(h.calls))
	}
	if n := strings.Count(buf.String(), "self-heal not run"); n != 1 {
		t.Fatalf("expected the deferral logged once, got %d:\n%s", n, buf.String())
	}
	if n := strings.Count(buf.String(), "\n"); n != 1 {
		t.Errorf("expected no line per declined poll at info level, got %d:\n%s", n, buf.String())
	}

	h.ran, h.err = true, nil
	eng.Observe(context.Background(), context.Background(), snap("web", health.Unhealthy))
	if len(h.calls) != 4 {
		t.Fatalf("declined heals must leave the budget intact, got %d calls", len(h.calls))
	}
}

// funcHealer adapts a function to selfheal.Healer.
type funcHealer func(ctx context.Context, stack string) (bool, error)

func (f funcHealer) Heal(ctx context.Context, stack string, _ []events.DriftedService) (bool, error) {
	return f(ctx, stack)
}

func TestEngine_StartsNoFurtherHealOnceStopped(t *testing.T) {
	entered, release := make(chan string, 2), make(chan struct{})
	h := funcHealer(func(_ context.Context, stack string) (bool, error) {
		entered <- stack
		<-release
		return true, nil
	})
	eng := newEngine(h, &clock{t: time.Unix(1000, 0)}, 1, 3, 0, nil)
	both := health.Snapshot{Stacks: map[string]health.StackHealth{
		"api": {Status: health.Unhealthy}, "web": {Status: health.Unhealthy},
	}}

	stopCtx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); eng.Observe(stopCtx, context.Background(), both) }()
	<-entered
	stop()
	close(release)
	<-done

	if n := len(entered); n != 0 {
		t.Fatalf("expected no heal to start after the stop, got %d more", n)
	}
}

func TestEngine_CancelledHealSpendsNoAttempt(t *testing.T) {
	entered := make(chan struct{}, 2)
	h := funcHealer(func(ctx context.Context, _ string) (bool, error) {
		entered <- struct{}{}
		<-ctx.Done()
		return true, ctx.Err()
	})
	var exhausted []string
	eng := newEngine(h, &clock{t: time.Unix(1000, 0)}, 1, 1, time.Minute, func(s string) { exhausted = append(exhausted, s) })

	runCtx, cancelRuns := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		eng.Observe(context.Background(), runCtx, snap("web", health.Unhealthy))
	}()
	<-entered
	cancelRuns()
	<-done

	// With the budget of one intact, the next poll heals again instead of giving up.
	eng.Observe(context.Background(), runCtx, snap("web", health.Unhealthy))
	if n := len(entered); n != 1 {
		t.Fatalf("expected a second heal attempt, got %d", n)
	}
	if len(exhausted) != 0 {
		t.Errorf("expected no heal_exhausted, got %v", exhausted)
	}
}
