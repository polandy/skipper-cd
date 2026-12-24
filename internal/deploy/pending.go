// Pending changes (ADR-0080): the record of a change that is in Git and not applied.

package deploy

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/fsatomic"
)

const pendingFileName = "pending.yaml"

// Kinds of a pending change: why it waits.
const (
	PendingPaused   = "paused"   // autosync is off
	PendingBlocked  = "blocked"  // a dependency failed
	PendingWaiting  = "waiting"  // a dependency is queued
	PendingHeld     = "held"     // ADR-0062
	PendingRetrying = "retrying" // backoff, ADR-0064
)

// PendingChange is a stack's change that is in Git and not applied.
type PendingChange struct {
	Kind         string                      `json:"kind" yaml:"kind"`
	Commit       string                      `json:"commit,omitempty" yaml:"commit,omitempty"`
	Base         string                      `json:"base,omitempty" yaml:"base,omitempty"`
	Since        time.Time                   `json:"since" yaml:"since"`
	ImageChanges []events.ServiceImageChange `json:"image_changes,omitempty" yaml:"image_changes,omitempty"`
	FileChanges  []events.FileChange         `json:"file_changes,omitempty" yaml:"file_changes,omitempty"`
	Diffs        map[string]string           `json:"diffs,omitempty" yaml:"diffs,omitempty"`
	Commits      []events.CommitInfo         `json:"commits,omitempty" yaml:"commits,omitempty"`
	Fingerprint  string                      `json:"-" yaml:"fingerprint"`
	Incomplete   bool                        `json:"-" yaml:"incomplete,omitempty"` // a git read failed
}

// pendingFile is the persisted form; the next runs rebuild a lost one.
type pendingFile struct {
	Stacks map[string]PendingChange `yaml:"stacks"`
}

// CurrentPending returns a copy of the pending changes by stack; concurrent-safe.
func (d *Deployer) CurrentPending() map[string]PendingChange {
	p := d.pendingNow.Load()
	if p == nil {
		return map[string]PendingChange{}
	}
	return maps.Clone(*p)
}

// notePending records why a stack's change waits; Since stays while the inputs do. Called under the deploy mutex.
func (d *Deployer) notePending(stack, kind, fingerprint, base string, cs changeSet, images []events.ServiceImageChange) {
	next := d.CurrentPending()
	prev, known := next[stack]
	since := d.now()
	if known && prev.Fingerprint == fingerprint {
		since = prev.Since
	}
	record := PendingChange{
		Kind:         kind,
		Commit:       newestCommit(cs),
		Base:         base,
		Since:        since,
		ImageChanges: images,
		FileChanges:  cs.fileChanges,
		Diffs:        d.publishedDiffs(cs.diffs),
		Commits:      cs.commits,
		Fingerprint:  fingerprint,
		Incomplete:   cs.readFailed,
	}
	if known && reflect.DeepEqual(prev, record) {
		return
	}
	next[stack] = record
	d.publishPending(next)
}

// clearPending drops a stack's record, if any. Called under the deploy mutex.
func (d *Deployer) clearPending(stack string) {
	next := d.CurrentPending()
	if _, ok := next[stack]; !ok {
		return
	}
	delete(next, stack)
	d.publishPending(next)
}

// prunePending drops the records of stacks this run does not deploy: removed, disabled or misconfigured.
func (d *Deployer) prunePending(deployable []config.Stack) {
	keep := make(map[string]bool, len(deployable))
	for _, s := range deployable {
		keep[s.Name] = true
	}
	for stack := range d.CurrentPending() {
		if !keep[stack] {
			d.clearPending(stack)
		}
	}
}

// publishPending swaps in a new map, which readers never see change.
func (d *Deployer) publishPending(next map[string]PendingChange) {
	d.pendingNow.Store(&next)
	d.pendingDirty = true
}

// heldKind names a hold: backing off, or held until something changes.
func heldKind(h heldChange) string {
	if h.backingOff() {
		return PendingRetrying
	}
	return PendingHeld
}

// noteHeld records a held or backing-off change, reading git only when the record does not have it yet.
func (d *Deployer) noteHeld(ctx context.Context, att attribution, changed []string, fingerprint string, current serviceImageByName, state *persistedState) {
	name := att.stack.Name
	h, _ := state.heldFor(name)
	kind := heldKind(h)
	if p, ok := d.CurrentPending()[name]; ok && !p.Incomplete && p.Kind == kind && p.Fingerprint == fingerprint {
		return
	}
	base := state.baseCommitFor(name)
	cs := d.collectChange(ctx, changed, base, att.envFiles())
	cs.fileChanges = d.attributeChanges(ctx, att, changed, base)
	// A read cut short by shutdown must not be cached.
	if ctx.Err() == nil {
		d.notePending(name, kind, fingerprint, base, cs, pendingImageChanges(current, state.imagesFor(name)))
	}
}

// loadPending seeds the records from the state directory; a missing or broken file is an empty map.
func (d *Deployer) loadPending() {
	path := filepath.Join(d.stateDir, pendingFileName)
	var f pendingFile
	data, err := os.ReadFile(path)
	if err == nil {
		err = yaml.Unmarshal(data, &f)
	}
	if err != nil {
		slog.Warn("could not read pending changes, starting without them", "path", path, "err", err)
		return
	}
	if f.Stacks != nil {
		d.pendingNow.Store(&f.Stacks)
	}
}

// savePending writes the records when a run changed them; a failed write is retried by the next run.
func (d *Deployer) savePending() {
	if !d.pendingDirty {
		return
	}
	path := filepath.Join(d.stateDir, pendingFileName)
	data, err := yaml.Marshal(pendingFile{Stacks: d.CurrentPending()})
	if err == nil {
		err = fsatomic.WriteFile(path, data, fsatomic.PrivateFileMode)
	}
	if err != nil {
		slog.Error("could not save pending changes", "path", path, "err", err)
		return
	}
	d.pendingDirty = false
}

// pendingImageChanges lists the services whose desired image differs from the recorded one; nil without a parse.
func pendingImageChanges(current, recorded serviceImageByName) []events.ServiceImageChange {
	if current == nil {
		return nil
	}
	return imageChanges(current, recorded)
}
