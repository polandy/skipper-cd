// Package selfheal decides when to redeploy a drifted stack and when to give up (ADR-0029); the redeploy is behind Healer.
package selfheal

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
)

// Healer redeploys one stack at its current version; ran=false (with err when declined) spends no attempt.
type Healer interface {
	Heal(ctx context.Context, stack string, drift []events.DriftedService) (ran bool, err error)
}

// Config wires an Engine.
type Config struct {
	// Healer performs the corrective redeploy.
	Healer Healer
	// Enabled reports whether self-heal is effective for a stack.
	Enabled func(stack string) bool
	// MinUnhealthyPolls debounces the first heal; as many healthy polls end an outage, so flapping keeps one budget.
	MinUnhealthyPolls int
	// MaxAttempts caps corrective redeploys per outage before giving up.
	MaxAttempts int
	// Cooldown is the minimum gap between corrective redeploys of one stack.
	Cooldown time.Duration
	// OnExhausted is called once when a stack's attempts are exhausted. Optional.
	OnExhausted func(stack string)
	// OnHealed is called once when a healed stack is observed healthy, timed from the first redeploy. Optional.
	OnHealed func(stack string, after time.Duration, drift []events.DriftedService)
	// Now overrides the clock in tests; nil uses time.Now.
	Now func() time.Time
}

// Engine applies the self-heal policy across successive health snapshots.
type Engine struct {
	healer      Healer
	enabled     func(stack string) bool
	minPolls    int
	maxAttempts int
	cooldown    time.Duration
	onExhausted func(stack string)
	onHealed    func(stack string, after time.Duration, drift []events.DriftedService)
	now         func() time.Time

	mu     sync.Mutex
	states map[string]*stackState
}

// stackState is one stack's self-heal bookkeeping across polls.
type stackState struct {
	degraded    int                     // consecutive degraded polls
	healthy     int                     // consecutive healthy polls since the last degraded one
	declined    bool                    // the healer declined this outage; logged once
	attempts    int                     // corrective redeploys performed this outage
	lastTry     time.Time               // when the last redeploy ran, for the cooldown
	exhausted   bool                    // gave up; heal_exhausted already emitted
	firstTry    time.Time               // when this outage's first redeploy ran
	recoveredAt time.Time               // the first of the current healthy polls
	drift       []events.DriftedService // what that first redeploy reacted to
}

// New builds an Engine from cfg.
func New(cfg Config) *Engine {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Engine{
		healer:      cfg.Healer,
		enabled:     cfg.Enabled,
		minPolls:    cfg.MinUnhealthyPolls,
		maxAttempts: cfg.MaxAttempts,
		cooldown:    cfg.Cooldown,
		onExhausted: cfg.OnExhausted,
		onHealed:    cfg.OnHealed,
		now:         now,
		states:      map[string]*stackState{},
	}
}

// Observe heals opted-in stacks past the debounce, within cooldown and attempt cap.
// No stack is started once ctx is done; a heal runs on passCtx, so stopping does not cut it (ADR-0029).
func (e *Engine) Observe(ctx, passCtx context.Context, snap health.Snapshot) {
	e.prune(snap)
	for name, sh := range snap.Stacks {
		if ctx.Err() != nil {
			return
		}
		if !e.isEnabled(name) {
			continue
		}
		e.evaluate(passCtx, name, sh)
	}
}

func (e *Engine) isEnabled(stack string) bool {
	return e.enabled == nil || e.enabled(stack)
}

// prune forgets stacks snap does not name or that are no longer opted in.
func (e *Engine) prune(snap health.Snapshot) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for stack := range e.states {
		if _, probed := snap.Stacks[stack]; !probed || !e.isEnabled(stack) {
			delete(e.states, stack)
		}
	}
}

// onDemandIdle reports a stopped on-demand container, its intended state, not drift (ADR-0029).
func onDemandIdle(svc health.ServiceHealth) bool {
	return svc.OnDemand && svc.Status == health.Stopped
}

// driftedServices lists the degraded services in poller order, skipping idle on-demand ones.
func driftedServices(sh health.StackHealth) []events.DriftedService {
	var drift []events.DriftedService
	for _, svc := range sh.Services {
		if onDemandIdle(svc) {
			continue
		}
		if classify(svc.Status) == degradedCat {
			drift = append(drift, events.DriftedService{Name: svc.Name, Status: string(svc.Status)})
		}
	}
	return drift
}

// selfHealStatus re-rolls the stack's status without idle on-demand containers; without per-service detail it keeps the rollup.
func selfHealStatus(sh health.StackHealth) health.Status {
	if len(sh.Services) == 0 || sh.Status == health.Unknown {
		return sh.Status
	}
	var anyStarting, anyHealthy, anyStopped, anyRelevant bool
	for _, svc := range sh.Services {
		if onDemandIdle(svc) {
			continue
		}
		anyRelevant = true
		switch svc.Status {
		case health.Unhealthy:
			return health.Unhealthy
		case health.Starting:
			anyStarting = true
		case health.Healthy:
			anyHealthy = true
		case health.Stopped:
			anyStopped = true
		}
	}
	switch {
	case !anyRelevant:
		return health.Healthy // every service is an idle on-demand container
	case anyStarting:
		return health.Starting
	case anyHealthy:
		return health.Healthy
	case anyStopped:
		return health.Stopped
	default:
		return health.Healthy
	}
}

// Reset gives a stack a fresh budget after a real git deploy, which may have fixed the fault (ADR-0029).
func (e *Engine) Reset(stack string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.states, stack)
}

//nolint:funlen // R-12
func (e *Engine) evaluate(ctx context.Context, stack string, sh health.StackHealth) {
	cat := classify(selfHealStatus(sh))
	e.mu.Lock()
	s := e.states[stack]
	if s == nil {
		if cat != degradedCat {
			e.mu.Unlock() // no outage to track
			return
		}
		s = &stackState{}
		e.states[stack] = s
	}

	switch cat {
	case recovered:
		// The outage ends only after minPolls healthy polls; a redeploy exiting 0 proves no recovery, and a recovery after giving up is not a heal.
		s.degraded = 0
		s.healthy++
		if s.healthy == 1 {
			s.recoveredAt = e.now()
		}
		if s.healthy < e.minPolls {
			e.mu.Unlock()
			return
		}
		healed := s.attempts > 0 && !s.exhausted
		after, drift := s.recoveredAt.Sub(s.firstTry), s.drift
		delete(e.states, stack)
		e.mu.Unlock()
		if healed && e.onHealed != nil {
			e.onHealed(stack, after, drift)
		}
		return
	case ignore:
		// starting/unknown: neither degraded nor recovered — wait, keep state.
		e.mu.Unlock()
		return
	}

	// Degraded from here on.
	s.healthy = 0
	if s.exhausted {
		e.mu.Unlock()
		return
	}
	s.degraded++
	if s.degraded < e.minPolls {
		e.mu.Unlock()
		return
	}
	if s.attempts >= e.maxAttempts {
		s.exhausted = true
		e.mu.Unlock()
		slog.Warn("self-heal exhausted: stack still degraded after repeated redeploys", "stack", stack, "attempts", e.maxAttempts)
		if e.onExhausted != nil {
			e.onExhausted(stack)
		}
		return
	}
	if !s.lastTry.IsZero() && e.now().Sub(s.lastTry) < e.cooldown {
		e.mu.Unlock()
		return
	}
	e.mu.Unlock()

	// Outside the lock: the redeploy takes the deploy mutex and can block.
	drift := driftedServices(sh)
	ran, err := e.healer.Heal(ctx, stack, drift)
	if !ran {
		e.logSkipped(stack, err)
		return
	}
	if err != nil && ctx.Err() != nil {
		slog.Info("self-heal corrective redeploy cancelled by shutdown", "stack", stack, "err", err)
		return
	}
	if err != nil {
		slog.Warn("self-heal corrective redeploy errored", "stack", stack, "err", err)
	}

	e.mu.Lock()
	if s = e.states[stack]; s != nil {
		if s.attempts == 0 {
			s.firstTry, s.drift = e.now(), drift
		}
		s.attempts++
		s.lastTry = e.now()
	}
	e.mu.Unlock()
}

// logSkipped logs a declined heal once per outage: its cause usually persists.
func (e *Engine) logSkipped(stack string, err error) {
	if err == nil {
		slog.Debug("self-heal skipped: deploy already in progress", "stack", stack)
		return
	}
	e.mu.Lock()
	s := e.states[stack]
	first := s != nil && !s.declined
	if first {
		s.declined = true
	}
	e.mu.Unlock()
	if first {
		slog.Info("self-heal not run for this stack while it stays degraded", "stack", stack, "reason", err)
	}
}

// category is how self-heal classifies a stack's health status.
type category int

const (
	degradedCat category = iota // needs restoring
	recovered                   // healthy again
	ignore                      // starting/unknown — neither
)

// classify ignores Unknown so a failed health read never triggers a redeploy (ADR-0027).
func classify(s health.Status) category {
	switch s {
	case health.Healthy:
		return recovered
	case health.Unhealthy, health.Stopped:
		return degradedCat
	default: // Starting, Unknown
		return ignore
	}
}
