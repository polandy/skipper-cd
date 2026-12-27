// Package updatecheck reports available image updates, read-only: acting on one stays a git commit (ADR-0054).
package updatecheck

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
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
	// ReleaseNotes is the release page of the offered tag, when the running image names a known forge.
	ReleaseNotes string `json:"release_notes,omitempty"`
}

// Snapshot is one completed run: per stack, only the services with an update (ADR-0054).
type Snapshot struct {
	Stacks    map[string]map[string]ServiceUpdate `json:"stacks,omitempty"`
	CheckedAt time.Time                           `json:"checked_at"`
	// Failed lists, per stack, the services whose last check errored, with the time of their last good one (nil: none).
	Failed map[string]map[string]*time.Time `json:"failed,omitempty"`
	// Hidden lists, per stack and service, the newer tag a rule removed from the comparison.
	Hidden map[string]map[string]HiddenUpdate `json:"hidden,omitempty"`
}

// HiddenUpdate is a newer tag the check would offer without the stack's update_check rules.
type HiddenUpdate struct {
	Tag string `json:"tag"`
	// Rule is the update_check key that removed it.
	Rule string `json:"rule"`
	// Limit is the rule's value when it has one.
	Limit string `json:"limit,omitempty"`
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

// addHidden records what a rule removed for a service.
func (s *Snapshot) addHidden(stack, service string, h HiddenUpdate) {
	if s.Hidden == nil {
		s.Hidden = map[string]map[string]HiddenUpdate{}
	}
	if s.Hidden[stack] == nil {
		s.Hidden[stack] = map[string]HiddenUpdate{}
	}
	s.Hidden[stack][service] = h
}

// lastCheck is what was last published for a service's reference.
type lastCheck struct {
	ref    string
	goodAt *time.Time // nil: no check of ref ever succeeded
	upd    *ServiceUpdate
}

// answered is what one half of a failed check still said; nil fields were not answered.
type answered struct {
	tags    *ServiceUpdate // the listing, without the rebuild
	rebuilt *bool          // the digest, when the tag list is too long to read
}

// despite returns what to publish when a check errored.
func (l lastCheck) despite(a answered) *ServiceUpdate {
	var merged ServiceUpdate
	switch {
	case a.tags != nil:
		merged = *a.tags
		merged.Rebuilt = l.upd != nil && l.upd.Rebuilt
	case l.upd != nil:
		merged = *l.upd
	}
	if a.rebuilt != nil {
		merged.Rebuilt = *a.rebuilt && merged.InMajor == ""
	}
	if merged.Latest == "" && !merged.Rebuilt {
		return nil
	}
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
	Image   string // the running reference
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
	// Pending reports that the stack set is not known yet, when a check would drop every record; nil means it always is.
	Pending func() bool
	// Include reports whether a stack takes part; an error fails the check of all its services. Nil includes all.
	Include func(stack string) (bool, error)
	// Candidates drops tags that must not count as an update for a service; nil keeps all.
	Candidates func(stack, service string, tags []string) []string
	// HiddenBy names the rule that removed tag for a service and the rule's value, if it has one; nil or an empty rule reports nothing.
	HiddenBy func(stack, service, tag string) (rule, limit string)
	// ReleaseNotes returns the release page of newTag for the image a service runs, "" when none can be built; nil switches it off. It must not pull.
	ReleaseNotes func(ctx context.Context, runningRef, newTag string) string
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

	// last holds each service's lastCheck, by "stack/service"; in memory only.
	last map[string]lastCheck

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

// Run checks now unless Pending, then every Interval until ctx ends; headless so notifications fire with no UI open.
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
	return c.RunOnce(ctx)
}

// RunOnce checks every included stack, then maintains dedup, publishes and calls OnChange; false while the stack set is pending.
func (c *Checker) RunOnce(ctx context.Context) bool {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	if c.cfg.Pending != nil && c.cfg.Pending() {
		return false
	}
	snap := &Snapshot{Stacks: map[string]map[string]ServiceUpdate{}, CheckedAt: c.cfg.Now()}
	failed := map[string]bool{} // "stack/service" whose check errored — its dedup records stay
	last := map[string]lastCheck{}
	standing := map[string]bool{} // dedup keys this check confirmed
	changed := false

	running := c.cfg.Running()
	c.rememberRunning(running)
	for _, stack := range sortedKeys(running) {
		included, stackErr := c.include(stack)
		if !included && stackErr == nil {
			continue
		}
		for _, service := range sortedKeys(running[stack]) {
			ref := running[stack][service]
			key := stack + "/" + service
			upd, hidden, digest, said, err := c.checkReadable(ctx, stackErr, stack, service, ref)
			if err != nil {
				// The dedup record survives, so an outage does not re-page on recovery.
				slog.Warn("update check failed", "stack", stack, "service", service, "image", ref, "err", err)
				failed[key] = true
				prev := c.last[key]
				if prev.ref != ref { // another image's result says nothing
					prev = lastCheck{ref: ref}
				}
				if prev.upd == nil && said.rebuilt != nil {
					prev.upd = upd // nothing kept: the rebuild alone, if the digest moved
				}
				prev.upd = prev.despite(said)
				// A rebuild hidden by a kept newer tag is not announced.
				if said.rebuilt != nil && (prev.upd == nil || !prev.upd.Rebuilt) {
					upd = nil
				}
				if said.tags != nil { // a fresh listing has no link yet
					c.linkReleaseNotes(ctx, ref, prev.upd)
				}
				last[key] = prev
				snap.addFailed(stack, service, prev.goodAt)
			} else {
				c.linkReleaseNotes(ctx, ref, upd)
				last[key] = lastCheck{ref: ref, goodAt: &snap.CheckedAt, upd: upd}
				if hidden != nil {
					snap.addHidden(stack, service, *hidden)
				}
			}
			if published := last[key].upd; published != nil {
				snap.addUpdate(stack, service, *published)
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
					c.cfg.Notify(Alert{Stack: stack, Service: service, Image: ref, Running: upd.Running, Latest: f.latest, Rebuilt: f.latest == ""})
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
	c.last = last
	c.snapshot.Store(snap)
	if c.cfg.OnChange != nil {
		c.cfg.OnChange()
	}
	return true
}

// rememberRunning copies, so the comparison never depends on Running() sharing its map.
func (c *Checker) rememberRunning(running map[string]map[string]string) {
	c.lastRunning = make(map[string]map[string]string, len(running))
	for stack, services := range running {
		c.lastRunning[stack] = maps.Clone(services)
	}
}

func (c *Checker) include(stack string) (bool, error) {
	if c.cfg.Include == nil {
		return true, nil
	}
	return c.cfg.Include(stack)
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

// checkReadable is checkService, failed without a request by an error of the whole stack.
func (c *Checker) checkReadable(ctx context.Context, stackErr error, stack, service, ref string) (*ServiceUpdate, *HiddenUpdate, string, answered, error) {
	if stackErr != nil {
		return nil, nil, "", answered{}, stackErr
	}
	return c.checkService(ctx, stack, service, ref)
}

// checkService looks for newer tags, else a moved digest; nil means nothing found, and a find stands beside an error.
func (c *Checker) checkService(ctx context.Context, stack, service, ref string) (upd *ServiceUpdate, hidden *HiddenUpdate, digest string, said answered, err error) {
	parsed, err := registry.ParseReference(ref)
	if err != nil {
		return nil, nil, "", answered{}, err
	}
	result := ServiceUpdate{Running: parsed.Tag}

	if _, versionShaped := imageref.ParseShape(parsed.Tag); versionShaped {
		available, err := c.cfg.Registry.Tags(ctx, ref)
		if errors.Is(err, registry.ErrTooManyTagPages) {
			return c.checkUnlisted(ctx, ref, parsed, err)
		}
		if err != nil {
			return nil, nil, "", answered{}, err
		}
		if c.cfg.Candidates != nil {
			all := available
			available = c.cfg.Candidates(stack, service, all)
			hidden = c.hiddenUpdate(stack, service, parsed.Tag, all, available)
		}
		result.Latest = imageref.NewerTag(parsed.Tag, available)
		result.InMajor = imageref.NewerTagInMajor(parsed.Tag, available)
		if result.InMajor != "" {
			result.Level = imageref.TagLevel(parsed.Tag, result.InMajor).String()
			return &result, hidden, "", answered{tags: &result}, nil
		}
		if result.Latest != "" {
			result.Level = imageref.LevelMajor.String()
			upd = &result // a major version does not answer whether the running tag was rebuilt
		}
		listing := result // copied: a rebuild answer changes result
		said.tags = &listing
	}

	upstream, moved, _, err := c.movedDigest(ctx, ref, parsed)
	if err != nil {
		return upd, nil, "", said, err
	}
	if moved {
		result.Rebuilt = true
		return &result, hidden, upstream, said, nil
	}
	return upd, hidden, "", said, nil
}

// checkUnlisted asks only for a rebuild; the check still fails, as the newest tag stays unknown.
func (c *Checker) checkUnlisted(ctx context.Context, ref string, parsed registry.Reference, listErr error) (*ServiceUpdate, *HiddenUpdate, string, answered, error) {
	upstream, moved, known, err := c.movedDigest(ctx, ref, parsed)
	if err != nil {
		return nil, nil, "", answered{}, errors.Join(listErr, err)
	}
	if !known {
		return nil, nil, "", answered{}, listErr
	}
	var upd *ServiceUpdate
	if moved {
		upd = &ServiceUpdate{Running: parsed.Tag, Rebuilt: true}
	}
	return upd, nil, upstream, answered{rebuilt: &moved}, listErr
}

// movedDigest reports whether the tag now points elsewhere upstream; known=false without a local digest.
func (c *Checker) movedDigest(ctx context.Context, ref string, parsed registry.Reference) (upstream string, moved, known bool, err error) {
	local, known, err := c.localDigests(ctx, ref, parsed)
	// No local digest (locally built, or no Outputter): no truthful claim about a rebuild.
	if err != nil || !known {
		return "", false, false, err
	}
	upstream, err = c.cfg.Registry.ManifestDigest(ctx, ref)
	if err != nil {
		return "", false, false, err
	}
	return upstream, !slices.Contains(local, upstream), true, nil
}

// hiddenUpdate returns the tag the check would offer without the stack's rules but does not offer with them; nil when no rule removed one.
func (c *Checker) hiddenUpdate(stack, service, running string, all, kept []string) *HiddenUpdate {
	if c.cfg.HiddenBy == nil {
		return nil
	}
	for _, tag := range []string{imageref.NewerTag(running, all), imageref.NewerTagInMajor(running, all)} {
		if tag == "" || slices.Contains(kept, tag) {
			continue
		}
		if rule, limit := c.cfg.HiddenBy(stack, service, tag); rule != "" {
			return &HiddenUpdate{Tag: tag, Rule: rule, Limit: limit}
		}
	}
	return nil
}

// linkReleaseNotes sets the release page of the tag upd offers first; a rebuild alone has none.
func (c *Checker) linkReleaseNotes(ctx context.Context, ref string, upd *ServiceUpdate) {
	if c.cfg.ReleaseNotes == nil || upd == nil {
		return
	}
	if tag := cmp.Or(upd.InMajor, upd.Latest); tag != "" {
		upd.ReleaseNotes = c.cfg.ReleaseNotes(ctx, ref, tag)
	}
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
