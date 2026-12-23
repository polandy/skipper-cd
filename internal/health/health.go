// Package health polls the runtime health of skipper's own stacks for the UI; read-only (ADR-0027).
package health

import (
	"context"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"
)

// Status is a stack's rolled-up runtime health.
type Status string

// The roll-up precedence lives in rollup, not this declaration order.
const (
	Healthy   Status = "healthy"
	Unhealthy Status = "unhealthy"
	Starting  Status = "starting"
	Stopped   Status = "stopped"
	// Unknown means health could not be read; never reported as a false unhealthy.
	Unknown Status = "unknown"
)

// ServiceHealth is one service's container state and classified health (ADR-0031).
type ServiceHealth struct {
	Name string `json:"name"`
	// Image is the reference the container actually runs; empty when docker reported none.
	Image  string `json:"image,omitempty"`
	State  string `json:"state"`
	Health string `json:"health"`
	Status Status `json:"status"`
	// OnDemand marks an on_demand_containers service, so its exited state is not shown as a problem.
	OnDemand bool `json:"on_demand,omitempty"`
}

// Container is one inspected container: what it runs and how it is set up.
type Container struct {
	Service, Name, Image, State string
	Facts
}

// StackHealth is a stack's rolled-up status plus its per-service detail.
type StackHealth struct {
	Status   Status          `json:"status"`
	Services []ServiceHealth `json:"services,omitempty"`
	// Containers is in-process only; the published snapshot must not carry it.
	Containers []Container `json:"-"`
}

// Snapshot is the health of every polled stack, published to the UI.
type Snapshot struct {
	Stacks map[string]StackHealth `json:"stacks"`
	// Stale marks a replayed snapshot that a refresh will replace.
	Stale bool `json:"stale,omitempty"`
}

// StackRef mirrors how the deploy path invokes compose (Invariant 1); OnDemand containers classify as stopped.
type StackRef struct {
	Name        string
	ComposePath string
	ProjectDir  string
	OnDemand    []string
}

// Outputter runs a command and returns its captured stdout.
type Outputter interface {
	Output(ctx context.Context, dir string, name string, args ...string) ([]byte, error)
}

// Config wires a Poller; HasSubscribers (optional) idles the periodic poll while no UI client watches.
type Config struct {
	Outputter      Outputter
	Stacks         func() []StackRef
	Publish        func(Snapshot)
	Interval       time.Duration
	HasSubscribers func() bool
	// HeadlessInterval polls at this slower pace while no UI client watches and AlwaysPoll is off; zero keeps the poll idle then.
	HeadlessInterval time.Duration
	// AlwaysPoll lets self-heal poll headless; the subscriber gate then guards only Publish (ADR-0029).
	AlwaysPoll bool
	// OnSnapshot feeds self-heal on the poller goroutine, so a blocking consumer serializes ticks on purpose; ctx is the poll's.
	OnSnapshot func(ctx context.Context, snap Snapshot)
	// Now is the clock Replay measures against; nil means time.Now.
	Now func() time.Time
}

// clientPollMinInterval stops a reconnecting client from keeping docker busy.
const clientPollMinInterval = 5 * time.Second

// Poller periodically probes each stack's health and publishes snapshots.
type Poller struct {
	out              Outputter
	stacks           func() []StackRef
	publish          func(Snapshot)
	interval         time.Duration
	hasSubscribers   func() bool
	headlessInterval time.Duration
	alwaysPoll       bool
	onSnapshot       func(context.Context, Snapshot)
	now              func() time.Time

	last       atomic.Pointer[Snapshot]
	lastPolled atomic.Int64 // UnixNano of the last finished poll
	trigger    chan struct{}
}

// New builds a Poller from cfg.
func New(cfg Config) *Poller {
	p := &Poller{
		out:              cfg.Outputter,
		stacks:           cfg.Stacks,
		publish:          cfg.Publish,
		interval:         cfg.Interval,
		hasSubscribers:   cfg.HasSubscribers,
		headlessInterval: cfg.HeadlessInterval,
		alwaysPoll:       cfg.AlwaysPoll,
		onSnapshot:       cfg.OnSnapshot,
		now:              cfg.Now,
		trigger:          make(chan struct{}, 1),
	}
	if p.now == nil {
		p.now = time.Now
	}
	return p
}

// Run ticks on the interval (see tick); a Poll request always refreshes.
func (p *Poller) Run(ctx context.Context) {
	t := time.NewTicker(p.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.tick(ctx)
		case <-p.trigger:
			p.pollOnce(ctx)
		}
	}
}

// Poll requests an immediate refresh; non-blocking, coalescing.
func (p *Poller) Poll() {
	select {
	case p.trigger <- struct{}{}:
	default:
	}
}

func (p *Poller) outdated() bool {
	return p.sinceLastPoll() >= clientPollMinInterval
}

func (p *Poller) sinceLastPoll() time.Duration {
	return p.now().Sub(time.Unix(0, p.lastPolled.Load()))
}

// Replay is Current for a connecting client; an outdated one is marked Stale and its refresh requested.
func (p *Poller) Replay() Snapshot {
	stale := p.outdated() // read first: a poll finishing in between must not leave old data unmarked
	snap := p.Current()
	if stale {
		snap.Stale = true
		p.Poll()
	}
	return snap
}

// Current returns the latest snapshot; safe for concurrent use.
func (p *Poller) Current() Snapshot {
	if s := p.last.Load(); s != nil {
		return *s
	}
	return Snapshot{Stacks: map[string]StackHealth{}}
}

// tick polls when someone watches or AlwaysPoll (self-heal) is set, else only as HeadlessInterval comes due.
func (p *Poller) tick(ctx context.Context) {
	watched := p.alwaysPoll || p.hasSubscribers == nil || p.hasSubscribers()
	headlessDue := p.headlessInterval > 0 && p.sinceLastPoll() >= p.headlessInterval
	if watched || headlessDue {
		p.pollOnce(ctx)
	}
}

// pollOnce reads all stacks in one batch; a failed read reports Unknown, never a misleading Unhealthy.
func (p *Poller) pollOnce(ctx context.Context) {
	snap := Snapshot{Stacks: map[string]StackHealth{}}
	if stacks := p.stacks(); len(stacks) > 0 {
		byDir, err := p.listContainers(ctx)
		for _, s := range stacks {
			if err != nil {
				snap.Stacks[s.Name] = StackHealth{Status: Unknown}
				continue
			}
			lines := slices.Clone(byDir[s.projectDir()])
			markOnDemand(lines, s.OnDemand)
			snap.Stacks[s.Name] = StackHealth{Status: rollup(lines), Services: servicesOf(lines), Containers: containersOf(lines)}
		}
	}
	p.last.Store(&snap)
	p.lastPolled.Store(p.now().UnixNano())
	if p.publish != nil {
		p.publish(snap)
	}
	if p.onSnapshot != nil {
		p.onSnapshot(ctx, snap)
	}
}

// projectDir is the working_dir compose labels the containers with (Invariant 1).
func (s StackRef) projectDir() string {
	if s.ProjectDir != "" {
		return filepath.Clean(s.ProjectDir)
	}
	return filepath.Dir(s.ComposePath)
}

// markOnDemand flags on_demand_containers so their exited state reads as idle.
func markOnDemand(lines []psLine, onDemand []string) {
	if len(onDemand) == 0 {
		return
	}
	set := make(map[string]bool, len(onDemand))
	for _, n := range onDemand {
		set[n] = true
	}
	for i := range lines {
		if set[lines[i].Name] {
			lines[i].onDemand = true
		}
	}
}
