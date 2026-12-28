// Held changes (ADR-0062, ADR-0064): a failed change waits in state.yaml for new inputs or an operator retry.

package deploy

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sort"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/metrics"
)

const (
	// preStartHoldAfter consecutive pre-start failures with the same inputs hold a change (ADR-0064).
	preStartHoldAfter = 3
	// preStartBackoffBase is the first pre-start backoff; each further failure doubles it.
	preStartBackoffBase = 5 * time.Minute
	// backoffTolerance lets a run slightly early still retry; ticks are as far apart as the base wait, so it would otherwise be chance.
	backoffTolerance = time.Minute
)

// ErrHeld marks a held change: no failure event, but changed dependents are blocked.
var ErrHeld = errors.New("change held: its new version failed after it started")

// ErrNothingHeld refuses a retry of a stack without a held change.
var ErrNothingHeld = errors.New("no held change to retry")

// ErrRetryPaused refuses a retry while autosync is paused: the run would only queue the change.
var ErrRetryPaused = errors.New("autosync is paused; resume it, then retry")

// heldChange is one stack's hold, as persisted in state.yaml.
type heldChange struct {
	// Fingerprint identifies the failed inputs; any change releases the hold.
	Fingerprint string `yaml:"fingerprint"`
	// Since is when the change failed and the hold began.
	Since time.Time `yaml:"since"`
	// Status is the failure's event status.
	Status events.Status `yaml:"status"`
	// Commit is the newest commit the failed change carried, when known.
	Commit string `yaml:"commit,omitempty"`
	// Attempts counts consecutive pre-start failures; 0 when the new version failed after start.
	Attempts int `yaml:"attempts,omitempty"`
	// RetryAt, when set, is a pre-start backoff's next attempt; zero holds until a push, retry, revert or removal.
	RetryAt time.Time `yaml:"retry_at,omitempty"`
}

// backingOff reports whether the hold lifts on its own at RetryAt.
func (h heldChange) backingOff() bool {
	return !h.RetryAt.IsZero()
}

// due reports whether a backing-off change may be attempted again at now.
func (h heldChange) due(now time.Time) bool {
	return h.backingOff() && !now.Add(backoffTolerance).Before(h.RetryAt)
}

// HeldStack is the out-of-run view of a held stack; a non-zero RetryAt marks a backoff (ADR-0064).
type HeldStack struct {
	Since    time.Time     `json:"since"`
	Status   events.Status `json:"status"`
	Commit   string        `json:"commit,omitempty"`
	Attempts int           `json:"attempts,omitempty"`
	RetryAt  time.Time     `json:"retry_at,omitzero"`
}

// fingerprint condenses the tracked-file hashes into one value, independent of map order.
func (h stackFileHashes) fingerprint() string {
	paths := make([]string, 0, len(h))
	for p := range h {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	sum := sha256.New()
	for _, p := range paths {
		sum.Write([]byte(p))
		sum.Write([]byte{0})
		sum.Write([]byte(h[p]))
		sum.Write([]byte{'\n'})
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// hold records that a stack's change failed after it started.
func (s *persistedState) hold(stack string, h heldChange) {
	if s.Held == nil {
		s.Held = map[string]heldChange{}
	}
	s.Held[stack] = h
}

// preStartBackoff is the base, doubled for each failure after the first.
func preStartBackoff(attempts int) time.Duration {
	return preStartBackoffBase << (attempts - 1)
}

// recordPreStartFailure counts a pre-start failure for the same inputs; below preStartHoldAfter it backs off from the attempt's start, at it the change is held.
func (s *persistedState) recordPreStartFailure(stack, fingerprint string, started, failed time.Time, commit string) heldChange {
	attempts := 1
	if prev, ok := s.heldFor(stack); ok && prev.Fingerprint == fingerprint {
		attempts = prev.Attempts + 1
	}
	h := heldChange{Fingerprint: fingerprint, Since: failed, Status: events.StatusFailed, Commit: commit, Attempts: attempts}
	if attempts < preStartHoldAfter {
		h.RetryAt = started.Add(preStartBackoff(attempts))
	}
	s.hold(stack, h)
	return h
}

// release drops a stack's hold, if any.
func (s *persistedState) release(stack string) {
	delete(s.Held, stack)
}

// heldFor returns a stack's hold, if any.
func (s *persistedState) heldFor(stack string) (heldChange, bool) {
	h, ok := s.Held[stack]
	return h, ok
}

// heldView returns the holds in their out-of-run form. Never nil.
func (s *persistedState) heldView() map[string]HeldStack {
	out := make(map[string]HeldStack, len(s.Held))
	for stack, h := range s.Held {
		out[stack] = HeldStack{Since: h.Since, Status: h.Status, Commit: h.Commit, Attempts: h.Attempts, RetryAt: h.RetryAt}
	}
	return out
}

// newestCommit is the newest commit's SHA (commits are newest first), or "".
func newestCommit(cs changeSet) string {
	if len(cs.commits) == 0 {
		return ""
	}
	return cs.commits[0].SHA
}

// HeldStacks returns a copy of the stacks held as of the last run; concurrent-safe.
func (d *Deployer) HeldStacks() map[string]HeldStack {
	p := d.heldNow.Load()
	if p == nil {
		return map[string]HeldStack{}
	}
	return maps.Clone(*p)
}

// RequestRetry asks the next run to retry a held stack once, or says why it cannot. The caller triggers the run.
func (d *Deployer) RequestRetry(stack string) error {
	if _, ok := d.HeldStacks()[stack]; !ok {
		return fmt.Errorf("stack %s: %w", stack, ErrNothingHeld)
	}
	if d.isPaused(stack) {
		return fmt.Errorf("stack %s: %w", stack, ErrRetryPaused)
	}
	d.requeueRetry(stack)
	return nil
}

// requeueRetry records a request newer than the running run's, so that run's end does not drop it.
func (d *Deployer) requeueRetry(stack string) {
	d.retryMu.Lock()
	defer d.retryMu.Unlock()
	if d.retryRequests == nil {
		d.retryRequests = map[string]uint64{}
	}
	d.retrySeq++
	d.retryRequests[stack] = d.retrySeq
}

// takeRetryRequest reports and consumes a retry request: one request, one attempt.
func (d *Deployer) takeRetryRequest(stack string) bool {
	d.retryMu.Lock()
	defer d.retryMu.Unlock()
	_, requested := d.retryRequests[stack]
	delete(d.retryRequests, stack)
	return requested
}

// newestRetry numbers the last request accepted so far; a run takes it when it starts.
func (d *Deployer) newestRetry() uint64 {
	d.retryMu.Lock()
	defer d.retryMu.Unlock()
	return d.retrySeq
}

// dropUnusedRetries ends a run's requests it never used; later ones belong to the follow-up run (ADR-0062).
func (d *Deployer) dropUnusedRetries(upTo uint64) {
	d.retryMu.Lock()
	defer d.retryMu.Unlock()
	for stack, seq := range d.retryRequests {
		if seq <= upTo {
			delete(d.retryRequests, stack)
			slog.Warn("retry dropped: the run ended before it reached the stack, retry again", "stack", stack)
		}
	}
}

// publishHeld publishes the holds; the gauge is set only for a hold without backoff, since a backoff ends on its own.
func (d *Deployer) publishHeld(state *persistedState) {
	held := state.heldView()
	if prev := d.heldNow.Load(); prev != nil {
		for stack := range *prev {
			if h, still := held[stack]; !still || !h.RetryAt.IsZero() {
				metrics.StackHeld.DeleteLabelValues(stack)
			}
		}
	}
	for stack, h := range held {
		if h.RetryAt.IsZero() {
			metrics.StackHeld.WithLabelValues(stack).Set(1)
		}
	}
	d.heldNow.Store(&held)
}

// isHeld reports whether the change is held now; a hold for other inputs is released, a retry or due backoff keeps the record so attempts count on.
func (d *Deployer) isHeld(stack, fingerprint string, state *persistedState, now time.Time) bool {
	retry := d.takeRetryRequest(stack)
	h, ok := state.heldFor(stack)
	if !ok {
		return false
	}
	if h.Fingerprint != fingerprint {
		state.release(stack)
		return false
	}
	return !retry && !h.due(now)
}

// logHeld says why a run passes over a held stack; Debug, since it recurs every tick.
func logHeld(stack string, state *persistedState) {
	h, _ := state.heldFor(stack)
	if h.backingOff() {
		slog.Debug("deploy backing off: this change failed before it started, retrying later", "stack", stack, "attempts", h.Attempts, "retry_at", h.RetryAt)
		return
	}
	slog.Debug("deploy held: this change failed, waiting for a new commit or a retry", "stack", stack)
}

// logPreStartFailure logs the next attempt, or the hold once attempts are used up.
func logPreStartFailure(stack string, h heldChange) {
	if h.backingOff() {
		slog.Info("change failed before it started, retrying it later", "stack", stack, "attempts", h.Attempts, "retry_at", h.RetryAt)
		return
	}
	slog.Warn("change failed before it started too often, holding it until a new commit or a retry", "stack", stack, "attempts", h.Attempts)
}
