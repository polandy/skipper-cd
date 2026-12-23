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

// ServiceUpdate is one service's updates: Latest beyond InMajor is a major version, and Rebuilt stands only without InMajor.
type ServiceUpdate struct {
	// Running is the tag the service currently runs.
	Running string `json:"running"`
	// Latest is the newest same-shape tag upstream, when newer than Running.
	Latest string `json:"latest,omitempty"`
	// InMajor is the newest same-shape tag with Running's first component, when newer than Running.
	InMajor string `json:"in_major,omitempty"`
	// Level is the step to InMajor (patch or minor), or major when only Latest is set.
	Level string `json:"level,omitempty"`
	// Rebuilt reports the running tag points at a different digest upstream.
	Rebuilt bool `json:"rebuilt,omitempty"`
}

// Snapshot is one completed run: per stack, only the services with an update (ADR-0054).
type Snapshot struct {
	Stacks    map[string]map[string]ServiceUpdate `json:"stacks,omitempty"`
	CheckedAt time.Time                           `json:"checked_at"`
	// Failed lists, per stack, the services whose last check errored, with the time of their last good one (nil: none).
	Failed map[string]map[string]*time.Time `json:"failed,omitempty"`
}

// addUpdate records a service's update.
func (s *Snapshot) addUpdate(stack, service string, upd ServiceUpdate) {
	if s.Stacks[stack] == nil {
		s.Stacks[stack] = map[string]ServiceUpdate{}
	}
	s.Stacks[stack][service] = upd
}

// addFailed records a service whose check errored.
func (s *Snapshot) addFailed(stack, service string, lastGood *time.Time) {
	if s.Failed == nil {
		s.Failed = map[string]map[string]*time.Time{}
	}
	if s.Failed[stack] == nil {
		s.Failed[stack] = map[string]*time.Time{}
	}
	s.Failed[stack][service] = lastGood
}

// goodCheck is a service's last check that did not error; upd is nil when it found nothing.
type goodCheck struct {
	ref string
	at  time.Time
	upd *ServiceUpdate
}

// despite returns what to publish when a later check errored; partial is what that check still found, or nil.
func (g goodCheck) despite(partial *ServiceUpdate) *ServiceUpdate {
	if partial == nil {
		return g.upd
	}
	merged := *partial
	merged.Rebuilt = g.upd != nil && g.upd.Rebuilt
	return &merged
}

// major returns the newest tag beyond the running major version, or "".
func (u ServiceUpdate) major() string {
	if u.Latest == u.InMajor {
		return ""
	}
	return u.Latest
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

	// lastGood holds each service's last good check, by "stack/service"; in memory only.
	lastGood map[string]goodCheck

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
	failed := map[string]bool{} // "stack/service" whose check errored — its dedup records stay
	good := map[string]goodCheck{}
	standing := map[string]bool{} // dedup keys this check confirmed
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
			upd, digest, err := c.checkService(ctx, ref)
			if err != nil {
				// The dedup record survives, so an outage does not re-page on recovery.
				slog.Warn("update check failed", "stack", stack, "service", service, "image", ref, "err", err)
				failed[key] = true
				var lastAt *time.Time
				published := upd
				if last, ok := c.lastGood[key]; ok && last.ref == ref { // another image's result says nothing
					good[key] = last
					lastAt, published = &last.at, last.despite(upd)
				}
				snap.addFailed(stack, service, lastAt)
				if published != nil {
					snap.addUpdate(stack, service, *published)
				}
			} else {
				good[key] = goodCheck{ref: ref, at: snap.CheckedAt, upd: upd}
				if upd != nil {
					snap.addUpdate(stack, service, *upd)
				}
			}
			// Only what this check found is announced; a kept result never is.
			if upd == nil {
				continue
			}
			facts := upd.facts(key, digest)
			if c.adoptMajor(key, facts) {
				changed = true
			}
			for _, f := range facts {
				standing[f.key] = true
				if c.notified[f.key] == f.advertised {
					continue
				}
				c.notified[f.key] = f.advertised
				changed = true
				if c.cfg.Notify != nil {
					c.cfg.Notify(Alert{Stack: stack, Service: service, Running: upd.Running, Latest: f.latest, Rebuilt: f.latest == ""})
				}
			}
		}
	}

	// A record without a standing update is done; an errored check keeps it, or every outage would re-page.
	for key := range c.notified {
		if !standing[key] && !failed[strings.TrimSuffix(key, majorKeySuffix)] {
			delete(c.notified, key)
			changed = true
		}
	}

	if changed {
		saveNotified(c.cfg.StatePath, c.notified)
	}
	c.lastGood = good
	c.snapshot.Store(snap)
	if c.cfg.OnChange != nil {
		c.cfg.OnChange()
	}
}

// majorKeySuffix marks the dedup key of a service's major version beside its applicable update.
const majorKeySuffix = "#major"

// fact is one separately notified statement of a ServiceUpdate; latest is "" for a rebuilt tag.
type fact struct {
	key, advertised, latest string
}

// facts lists what u states for the service key: the applicable update first, then the major version.
func (u ServiceUpdate) facts(key, digest string) []fact {
	var out []fact
	switch {
	case u.InMajor != "":
		out = append(out, fact{key: key, advertised: "tag:" + u.InMajor, latest: u.InMajor})
	case u.Rebuilt:
		out = append(out, fact{key: key, advertised: "digest:" + digest})
	}
	if m := u.major(); m != "" {
		out = append(out, fact{key: key + majorKeySuffix, advertised: "tag:" + m, latest: m})
	}
	return out
}

// adoptMajor moves a major version recorded under the plain service key to its own key, so an upgrade does not send it again.
func (c *Checker) adoptMajor(service string, facts []fact) bool {
	for _, f := range facts {
		if f.key != service && c.notified[service] == f.advertised {
			delete(c.notified, service)
			c.notified[f.key] = f.advertised
			return true
		}
	}
	return false
}

// checkService looks for newer tags, else a moved digest; nil means nothing found, and a major found stands beside an error.
func (c *Checker) checkService(ctx context.Context, ref string) (upd *ServiceUpdate, digest string, err error) {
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
		result.Latest = imageref.NewerTag(parsed.Tag, tags)
		result.InMajor = imageref.NewerTagInMajor(parsed.Tag, tags)
		if result.InMajor != "" {
			result.Level = imageref.TagLevel(parsed.Tag, result.InMajor).String()
			return &result, "", nil
		}
		if result.Latest != "" {
			result.Level = imageref.LevelMajor.String()
			upd = &result // a major version does not answer whether the running tag was rebuilt
		}
	}

	local, ok, err := c.localDigests(ctx, ref, parsed)
	if err != nil {
		return upd, "", err
	}
	if !ok {
		// No local digest (locally built, or no Outputter): no truthful claim about a rebuild.
		return upd, "", nil
	}
	upstream, err := c.cfg.Registry.ManifestDigest(ctx, ref)
	if err != nil {
		return upd, "", err
	}
	if !slices.Contains(local, upstream) {
		result.Rebuilt = true
		return &result, upstream, nil
	}
	return upd, "", nil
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
