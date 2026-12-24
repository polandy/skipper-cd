// Package events defines deploy event types and a broadcaster fanning them out to SSE clients.
package events

import (
	"slices"
	"sync"
	"time"
)

// Status represents the current state of a deployment.
type Status string

// Only the terminal subset is notifiable (see the NotifyOn* values in internal/config).
const (
	StatusDeploying  Status = "deploying"
	StatusSuccess    Status = "success"
	StatusFailed     Status = "failed"
	StatusSkipped    Status = "skipped"
	StatusRolledBack Status = "rolled_back"
	// StatusRolledBackUnhealthy marks a rollback whose restored version also failed the health gate (ADR-0022).
	StatusRolledBackUnhealthy Status = "rolled_back_unhealthy"
	// StatusQueued marks a deploy deferred while autosync is paused.
	StatusQueued Status = "queued"
	// StatusHealed marks a self-heal corrective redeploy; no git change, so no files or diffs (ADR-0029).
	StatusHealed Status = "healed"
	// StatusHealExhausted marks a stack self-heal gave up on; emitted once per outage (ADR-0029).
	StatusHealExhausted Status = "heal_exhausted"
	// StatusBlocked marks a stack held back by a failed depends_on dependency; not notifiable, it recurs every tick (ADR-0032).
	StatusBlocked Status = "blocked"
	// StatusHeld marks a change that already failed after its new version started; live-only, never history/audit/notify (ADR-0062).
	StatusHeld Status = "held"
	// StatusRemoved marks a stack that left the deploy set; nothing is torn down, emitted once (ADR-0036).
	StatusRemoved Status = "removed"
)

// CommitInfo is one deployed commit shown above the diffs; fetched on demand like Diffs (ADR-0061).
type CommitInfo struct {
	SHA     string    `json:"sha" yaml:"sha"`
	Subject string    `json:"subject" yaml:"subject"`
	Author  string    `json:"author" yaml:"author"`
	Date    time.Time `json:"date" yaml:"date"`
}

// DriftedService names a service whose drift triggered a self-heal; small enough to ride SSE (ADR-0029).
type DriftedService struct {
	Name   string `json:"name" yaml:"name"`
	Status string `json:"status" yaml:"status"`
}

// ServiceImageChange is one service's image reference old → new; an empty side means added or removed.
type ServiceImageChange struct {
	Service string `json:"service" yaml:"service"`
	Old     string `json:"old,omitempty" yaml:"old,omitempty"`
	New     string `json:"new,omitempty" yaml:"new,omitempty"`
}

// Change kinds a FileChange carries.
const (
	ChangeKindCompose = "compose" // the stack's docker-compose.yml
	ChangeKindBuild   = "build"   // a Dockerfile of a build: service
	ChangeKindEnv     = "env"     // a stack env_files entry
	ChangeKindVars    = "vars"    // the global vars_file
	ChangeKindWatch   = "watch"   // a file under a watch_dirs entry
	ChangeKindConfig  = "config"  // the stack's deploy-shaping config
)

// FileChange attributes a changed file to services (ADR-0059); no services and not Wide means a comment-only edit.
type FileChange struct {
	File     string   `json:"file" yaml:"file"`
	Kind     string   `json:"kind" yaml:"kind"`
	Services []string `json:"services,omitempty" yaml:"services,omitempty"`
	// Wide: the file reaches every service (project-wide env, vars_file, watch_dirs) or could not be resolved.
	Wide bool `json:"wide,omitempty" yaml:"wide,omitempty"`
}

// DeployEvent represents a single deployment status change.
type DeployEvent struct {
	ID           int64             `json:"id" yaml:"id"`
	Timestamp    time.Time         `json:"timestamp" yaml:"timestamp"`
	Stack        string            `json:"stack" yaml:"stack"`
	Status       Status            `json:"status" yaml:"status"`
	DurationMs   int64             `json:"duration_ms,omitempty" yaml:"duration_ms,omitempty"`
	Error        string            `json:"error,omitempty" yaml:"error,omitempty"`
	ChangedFiles []string          `json:"changed_files,omitempty" yaml:"changed_files,omitempty"`
	Diffs        map[string]string `json:"diffs,omitempty" yaml:"diffs,omitempty"`
	Commits      []CommitInfo      `json:"commits,omitempty" yaml:"commits,omitempty"`
	HasDiffs     bool              `json:"has_diffs,omitempty" yaml:"-"`
	// Commit is the newest commit of the change, set on the stream payload only.
	Commit string `json:"commit,omitempty" yaml:"-"`
	// HealDrift lists the drifted services on a healed event.
	HealDrift []DriftedService `json:"heal_drift,omitempty" yaml:"heal_drift,omitempty"`
	// ImageChanges lists the services whose image reference changed in this deploy.
	ImageChanges []ServiceImageChange `json:"image_changes,omitempty" yaml:"image_changes,omitempty"`
	// FileChanges attributes each changed file to the services it reaches.
	FileChanges []FileChange `json:"file_changes,omitempty" yaml:"file_changes,omitempty"`
	// HealthGated marks a deploy run under an effective deploy_health_check (ADR-0046).
	HealthGated bool `json:"health_gated,omitempty" yaml:"health_gated,omitempty"`
	// FollowsRollback marks a success that retries a rolled-back change.
	FollowsRollback bool `json:"follows_rollback,omitempty" yaml:"follows_rollback,omitempty"`
	// RollbackEventID is the superseded rollback's event, 0 once evicted from history.
	RollbackEventID int64 `json:"rollback_event_id,omitempty" yaml:"rollback_event_id,omitempty"`
	// RepeatCount is >= 2 when identical failures collapsed into this event, else 0 (ADR-0056).
	RepeatCount int `json:"repeat_count,omitempty" yaml:"repeat_count,omitempty"`
	// FirstSeen is when the collapsed run started; zero unless RepeatCount is set.
	FirstSeen time.Time `json:"first_seen,omitzero" yaml:"first_seen,omitempty"`
	// SupersedesID names the event this one replaced in the history, so a UI can drop it.
	SupersedesID int64 `json:"supersedes_id,omitempty" yaml:"supersedes_id,omitempty"`
	// Run identifies the sync-and-deploy run that produced the event: its start in Unix milliseconds; 0 outside a run (a self-heal).
	Run int64 `json:"run,omitempty" yaml:"run,omitempty"`
	// Head is the deploy repo's commit the run worked on; empty outside a run.
	Head string `json:"head,omitempty" yaml:"head,omitempty"`
}

// Progress statuses are excluded: two successes are two deploys, not one seen twice (ADR-0056).
var repeatableStatuses = map[Status]bool{
	StatusFailed:              true,
	StatusRolledBack:          true,
	StatusRolledBackUnhealthy: true,
	StatusHealExhausted:       true,
}

// inFlightStatuses are the phases a repeat comparison must look past.
var inFlightStatuses = map[Status]bool{
	StatusDeploying: true,
	StatusSkipped:   true,
	StatusQueued:    true,
	StatusBlocked:   true,
	StatusHeld:      true,
}

// Terminal reports whether a status is a deploy outcome rather than a phase.
func Terminal(s Status) bool { return !inFlightStatuses[s] }

// Repeatable reports whether a status may collapse when it repeats verbatim (ADR-0056).
func Repeatable(s Status) bool { return repeatableStatuses[s] }

// RepeatsOf reports whether e repeats prev's stack, repeatable status and error.
func (e DeployEvent) RepeatsOf(prev DeployEvent) bool {
	return repeatableStatuses[e.Status] &&
		e.Stack == prev.Stack &&
		e.Status == prev.Status &&
		e.Error == prev.Error
}

// absorb returns e carrying prev's repeat bookkeeping and replacing prev.
func (e DeployEvent) absorb(prev DeployEvent) DeployEvent {
	s := e.span().AbsorbInto(prev.span())
	e.RepeatCount, e.FirstSeen, e.Timestamp = s.Count, s.FirstSeen, s.Latest
	return e.replaces(prev)
}

// replaces returns e standing in for prev; for the same change it keeps prev's run and head, so a retry stays with the push that brought the change.
func (e DeployEvent) replaces(prev DeployEvent) DeployEvent {
	e.SupersedesID = prev.ID
	if e.sameChange(prev) {
		e.Run, e.Head = prev.Run, prev.Head
	}
	return e
}

// sameChange reports whether both events are about the same files at the same newest commit.
func (e DeployEvent) sameChange(prev DeployEvent) bool {
	return e.newestCommit() == prev.newestCommit() && slices.Equal(slices.Sorted(slices.Values(e.ChangedFiles)), slices.Sorted(slices.Values(prev.ChangedFiles)))
}

// newestCommit is the SHA of the change's newest commit, "" without one.
func (e DeployEvent) newestCommit() string {
	if len(e.Commits) == 0 {
		return ""
	}
	return e.Commits[0].SHA
}

// defersAgain reports whether e only repeats that prev's change still waits: queued and blocked recur on every run.
func (e DeployEvent) defersAgain(prev DeployEvent) bool {
	return (e.Status == StatusQueued || e.Status == StatusBlocked) &&
		e.Stack == prev.Stack && e.Status == prev.Status && e.Error == prev.Error && e.sameChange(prev)
}

// span reads the event's collapsed-run bookkeeping.
func (e DeployEvent) span() Span {
	return Span{Count: e.RepeatCount, FirstSeen: e.FirstSeen, Latest: e.Timestamp}
}

// SSEPayload strips diffs and commits (fetched on demand) and sets HasDiffs and Commit.
func (e DeployEvent) SSEPayload() DeployEvent {
	e.HasDiffs = len(e.Diffs) > 0
	e.Diffs = nil
	if len(e.Commits) > 0 {
		e.Commit = e.Commits[0].SHA
	}
	e.Commits = nil
	return e
}

// StateEvent is a non-deploy SSE message on the /api/events stream.
type StateEvent struct {
	Name string // SSE event name, one of the State* constants below
	Data any    // JSON-serializable payload
}

// StateEvent.Name values, published on change and in the initial snapshot.
const (
	StateAutosync    = "autosync"
	StateQueue       = "queue"
	StateStacks      = "stacks"
	StateUpcoming    = "upcoming"
	StateHealth      = "health"
	StateHealthWatch = "healthwatch"
	StateOrphans     = "orphans"
	StateAppLinks    = "app_links"
	// StateHookRun is the hook a deploy is executing, zero when none (ADR-0038).
	StateHookRun = "hookrun"
	// StateRolloutRun is the service a rollout is cutting over, zero when none (ADR-0040).
	StateRolloutRun = "rolloutrun"
	// StatePeers is the merged multi-host read model, present only with peers (ADR-0048).
	StatePeers = "peers"
)

// AllStateNames is every state-event name a snapshot may carry.
var AllStateNames = []string{
	StateAutosync, StateQueue, StateStacks, StateUpcoming, StateHookRun, StateRolloutRun,
	StateHealth, StateHealthWatch, StateOrphans, StateAppLinks, StatePeers,
}

// Broadcaster fans out values; a subscriber a full buffer behind is closed so it resyncs instead of missing values.
type Broadcaster[T any] struct {
	mu   sync.Mutex
	subs map[uint64]chan T
	next uint64
}

// subscriberBuffer is the per-subscriber channel buffer.
const subscriberBuffer = 16

// NewBroadcaster creates a ready-to-use deploy-event Broadcaster.
func NewBroadcaster() *Broadcaster[DeployEvent] { return newBroadcaster[DeployEvent]() }

// NewStateBroadcaster creates a ready-to-use Broadcaster for StateEvents.
func NewStateBroadcaster() *Broadcaster[StateEvent] { return newBroadcaster[StateEvent]() }

func newBroadcaster[T any]() *Broadcaster[T] {
	return &Broadcaster[T]{subs: make(map[uint64]chan T)}
}

// Subscribe returns a buffered channel, closed when its reader lets it fill, and an unsubscribe func.
func (b *Broadcaster[T]) Subscribe() (<-chan T, func()) {
	ch := make(chan T, subscriberBuffer)
	b.mu.Lock()
	id := b.next
	b.next++
	b.subs[id] = ch
	b.mu.Unlock()

	return ch, func() {
		b.mu.Lock()
		delete(b.subs, id)
		b.mu.Unlock()
	}
}

// HasSubscribers reports whether any subscriber is connected, so producers can idle (ADR-0027).
func (b *Broadcaster[T]) HasSubscribers() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs) > 0
}

// Publish sends to all subscribers without blocking, closing any whose buffer is full.
func (b *Broadcaster[T]) Publish(event T) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, ch := range b.subs {
		select {
		case ch <- event:
		default:
			close(ch)
			delete(b.subs, id)
		}
	}
}
