// Package updatecheck reports available image updates, read-only: acting on one stays a git commit (ADR-0054).
package updatecheck

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/polandy/skipper-cd/internal/imageref"
	"github.com/polandy/skipper-cd/internal/registry"
)

// ServiceUpdate is one service's update: exactly one of Latest (newer tag) or Rebuilt (digest moved) is set.
type ServiceUpdate struct {
	// Running is the tag the service currently runs.
	Running string `json:"running"`
	// Latest is the newest same-shape tag upstream, when newer than Running.
	Latest string `json:"latest,omitempty"`
	// Rebuilt reports the running tag points at a different digest upstream.
	Rebuilt bool `json:"rebuilt,omitempty"`
}

// Snapshot is one completed run: per stack, only the services with an update (ADR-0054).
type Snapshot struct {
	Stacks    map[string]map[string]ServiceUpdate `json:"stacks,omitempty"`
	CheckedAt time.Time                           `json:"checked_at"`
}

// Alert is one update's first appearance, handed to Config.Notify.
type Alert struct {
	Stack   string
	Service string
	Running string
	Latest  string
	Rebuilt bool
}

// Registry answers the check's two upstream questions.
type Registry interface {
	// Tags lists the tags of the reference's repository.
	Tags(ctx context.Context, imageRef string) ([]string, error)
	// ManifestDigest resolves the digest the reference's tag points at.
	ManifestDigest(ctx context.Context, imageRef string) (string, error)
}

// Outputter returns a command's stdout, for docker image inspect.
type Outputter interface {
	Output(ctx context.Context, dir string, name string, args ...string) ([]byte, error)
}

// Config wires a Checker; Registry and Running are required.
type Config struct {
	// Interval is the check cadence for Run. RunOnce ignores it.
	Interval time.Duration
	// Registry answers tag and digest questions.
	Registry Registry
	// Outputter reads local digests; nil skips comparisons for references without their own digest.
	Outputter Outputter
	// Running returns the stack→service→image map to check.
	Running func() map[string]map[string]string
	// Include reports whether a stack takes part; nil includes all.
	Include func(stack string) bool
	// Notify receives each update's first appearance; nil disables. The Checker dedups.
	Notify func(Alert)
	// OnChange runs after every completed check; nil disables.
	OnChange func()
	// StatePath persists the dedup across restarts; "" keeps it in memory.
	StatePath string
	// Now is the clock used to stamp snapshots; nil uses time.Now.
	Now func() time.Time
}

// Checker compares running images against registries; runMu serializes the ticker and the post-deploy nudge.
type Checker struct {
	cfg      Config
	runMu    sync.Mutex
	snapshot atomic.Pointer[Snapshot]
	notified map[string]string // "stack/service" → advertised identity already alerted

	// lastRunning is what the previous check ran over, for RunOnceIfChanged.
	lastRunning map[string]map[string]string
}

// New builds a Checker and loads the persisted notification dedup, if any.
func New(cfg Config) *Checker {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Checker{cfg: cfg, notified: loadNotified(cfg.StatePath)}
}

// Snapshot returns the latest check (nil before the first); treat it as read-only.
func (c *Checker) Snapshot() *Snapshot { return c.snapshot.Load() }

// Run checks now, then every Interval until ctx ends; headless so notifications fire with no UI open.
func (c *Checker) Run(ctx context.Context) {
	c.RunOnce(ctx)
	if c.cfg.Interval <= 0 {
		return
	}
	t := time.NewTicker(c.cfg.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.RunOnce(ctx)
		}
	}
}

// RunOnceIfChanged checks only when running images moved, so an applied update clears now and no-op runs stay silent.
func (c *Checker) RunOnceIfChanged(ctx context.Context) bool {
	c.runMu.Lock()
	unchanged := c.lastRunning != nil && runningEqual(c.lastRunning, c.cfg.Running())
	c.runMu.Unlock()
	if unchanged {
		return false
	}
	c.RunOnce(ctx)
	return true
}

// RunOnce checks every included stack, then maintains dedup, publishes and calls OnChange.
func (c *Checker) RunOnce(ctx context.Context) {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	snap := &Snapshot{Stacks: map[string]map[string]ServiceUpdate{}, CheckedAt: c.cfg.Now()}
	failed := map[string]bool{} // keys whose check errored — no claim either way
	changed := false

	running := c.cfg.Running()
	// Copied so the comparison never depends on Running() sharing its map.
	c.lastRunning = make(map[string]map[string]string, len(running))
	for stack, services := range running {
		c.lastRunning[stack] = maps.Clone(services)
	}
	for _, stack := range sortedKeys(running) {
		if c.cfg.Include != nil && !c.cfg.Include(stack) {
			continue
		}
		for _, service := range sortedKeys(running[stack]) {
			ref := running[stack][service]
			key := stack + "/" + service
			upd, advertised, err := c.checkService(ctx, ref)
			if err != nil {
				// Skipped, and the dedup record survives, so an outage does not re-page on recovery.
				slog.Warn("update check failed", "stack", stack, "service", service, "image", ref, "err", err)
				failed[key] = true
				continue
			}
			if upd == nil {
				continue
			}
			if snap.Stacks[stack] == nil {
				snap.Stacks[stack] = map[string]ServiceUpdate{}
			}
			snap.Stacks[stack][service] = *upd
			if c.notified[key] != advertised {
				c.notified[key] = advertised
				changed = true
				if c.cfg.Notify != nil {
					c.cfg.Notify(Alert{Stack: stack, Service: service, Running: upd.Running, Latest: upd.Latest, Rebuilt: upd.Rebuilt})
				}
			}
		}
	}

	// A record without a standing update is done; an errored check keeps it, or every outage would re-page.
	for key := range c.notified {
		if failed[key] {
			continue
		}
		if _, stillListed := c.updateFor(snap, key); !stillListed {
			delete(c.notified, key)
			changed = true
		}
	}

	if changed {
		saveNotified(c.cfg.StatePath, c.notified)
	}
	c.snapshot.Store(snap)
	if c.cfg.OnChange != nil {
		c.cfg.OnChange()
	}
}

// updateFor resolves a "stack/service" dedup key against a snapshot.
func (c *Checker) updateFor(snap *Snapshot, key string) (ServiceUpdate, bool) {
	stack, service, ok := strings.Cut(key, "/")
	if !ok {
		return ServiceUpdate{}, false
	}
	upd, ok := snap.Stacks[stack][service]
	return upd, ok
}

// checkService tries a newer same-shape tag, else a moved digest; nil, nil means no claim possible.
func (c *Checker) checkService(ctx context.Context, ref string) (upd *ServiceUpdate, advertised string, err error) {
	parsed, err := registry.ParseReference(ref)
	if err != nil {
		return nil, "", err
	}
	result := ServiceUpdate{Running: parsed.Tag}

	if _, versionShaped := imageref.ParseShape(parsed.Tag); versionShaped {
		tags, err := c.cfg.Registry.Tags(ctx, ref)
		if err != nil {
			return nil, "", err
		}
		if latest := imageref.NewerTag(parsed.Tag, tags); latest != "" {
			result.Latest = latest
			return &result, "tag:" + latest, nil
		}
	}

	local, ok, err := c.localDigests(ctx, ref, parsed)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		// No local digest (locally built, or no Outputter): no truthful claim.
		return nil, "", nil
	}
	upstream, err := c.cfg.Registry.ManifestDigest(ctx, ref)
	if err != nil {
		return nil, "", err
	}
	if !slices.Contains(local, upstream) {
		result.Rebuilt = true
		return &result, "digest:" + upstream, nil
	}
	return nil, "", nil
}

// localDigests returns the reference's own digest, else RepoDigests via inspect; ok=false when none exists.
func (c *Checker) localDigests(ctx context.Context, ref string, parsed registry.Reference) ([]string, bool, error) {
	if parsed.Digest != "" {
		return []string{parsed.Digest}, true, nil
	}
	if c.cfg.Outputter == nil {
		return nil, false, nil
	}
	// The running image's short id (ADR-0053), not its tag: a re-pulled tag already names the new image.
	image, id, hasID := strings.Cut(ref, "@")
	if hasID {
		image = id
	}
	out, err := c.cfg.Outputter.Output(ctx, "", "docker", "image", "inspect", "--format", "{{json .RepoDigests}}", image)
	if err != nil {
		return nil, false, err
	}
	var repoDigests []string
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &repoDigests); err != nil {
		return nil, false, err
	}
	var digests []string
	for _, rd := range repoDigests {
		if _, digest, ok := strings.Cut(rd, "@"); ok {
			digests = append(digests, digest)
		}
	}
	return digests, len(digests) > 0, nil
}

// runningEqual compares two stack→service→image maps by value.
func runningEqual(a, b map[string]map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for stack, services := range a {
		if !maps.Equal(services, b[stack]) {
			return false
		}
	}
	return true
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
