package deploy

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/metrics"
)

// depOutcome is a stack's result this run, for its dependents (ADR-0032); the zero value depReady is safe because orderStacks records dependencies first.
type depOutcome int

const (
	// depReady: at its desired state; dependents proceed.
	depReady depOutcome = iota
	// depQueued: deferred; dependents queue too.
	depQueued
	// depBlocked: failed or blocked; dependents block.
	depBlocked
)

// gateDecision is how a dependency constrains a stack; the zero value means none.
type gateDecision struct {
	outcome depOutcome // depReady = free to deploy; depQueued / depBlocked = forced by a dependency
	depName string     // the dependency that caused a queue/block, for the reason and error text
}

// orderStacks is a stable topological sort by config order (ADR-0032); a cycle cannot pass config load, but a remainder is appended rather than looped on.
func orderStacks(stacks []config.Stack) []config.Stack {
	inSet := make(map[string]bool, len(stacks))
	for _, s := range stacks {
		inSet[s.Name] = true
	}
	emitted := make(map[string]bool, len(stacks))
	ordered := make([]config.Stack, 0, len(stacks))

	for len(ordered) < len(stacks) {
		progressed := false
		for _, s := range stacks {
			if emitted[s.Name] || !dependenciesEmitted(s.DependsOn, inSet, emitted) {
				continue
			}
			ordered = append(ordered, s)
			emitted[s.Name] = true
			progressed = true
		}
		if !progressed {
			for _, s := range stacks {
				if !emitted[s.Name] {
					ordered = append(ordered, s)
					emitted[s.Name] = true
				}
			}
		}
	}
	return ordered
}

// dependenciesEmitted ignores a dependency outside the set (disabled or broken), which would never be emitted.
func dependenciesEmitted(deps []string, inSet, emitted map[string]bool) bool {
	for _, dep := range deps {
		if inSet[dep] && !emitted[dep] {
			return false
		}
	}
	return true
}

// depGate records outcomes and decides whether a dependency blocks or queues a stack (ADR-0032); single-threaded under the deploy mutex.
type depGate struct {
	outcome map[string]depOutcome
}

func newDepGate() *depGate {
	return &depGate{outcome: make(map[string]depOutcome)}
}

// record stores a stack's outcome; called in deploy order.
func (g *depGate) record(stack string, o depOutcome) {
	g.outcome[stack] = o
}

// decide returns block over queue over ready, naming the dependency that caused it.
func (g *depGate) decide(deps []string) gateDecision {
	queuedBy := ""
	for _, dep := range deps {
		switch g.outcome[dep] {
		case depBlocked:
			return gateDecision{outcome: depBlocked, depName: dep}
		case depQueued:
			if queuedBy == "" {
				queuedBy = dep
			}
		}
	}
	if queuedBy != "" {
		return gateDecision{outcome: depQueued, depName: queuedBy}
	}
	return gateDecision{}
}

// deployStackGated defers a changed stack a dependency constrains, else deploys it, and reports the outcome (ADR-0032).
func (d *Deployer) deployStackGated(ctx context.Context, stack config.Stack, baseDir, varsFile string, baseEnv []string, state *persistedState, gate gateDecision) depOutcome {
	if gate.outcome != depReady {
		// An unchanged stack is at its desired state, so it does not block its dependents.
		if changed, att, hashes := d.inspectChanges(ctx, stack, baseDir, varsFile, state); len(changed) > 0 {
			var current serviceImageByName
			if att.compose != nil {
				current = att.compose.images()
			}
			if err := d.upgradeHold(ctx, stack, baseDir, varsFile, hashes, state); err != nil {
				slog.Warn("could not compare a held change with its inputs", "stack", stack.Name, "err", err)
			}
			images := pendingImageChanges(current, state.imagesFor(stack.Name))
			return d.deferForDependency(ctx, stack, changed, att, state, gate, hashes.fingerprint(), images)
		}
	}
	err := d.deployStackIfChanged(ctx, stack, baseDir, varsFile, baseEnv, state)
	return d.classifyDeployOutcome(stack.Name, err)
}

// deferForDependency emits blocked or queued for a held-back change and marks it pending, which pins the diff/rollback base; hashes stay unrecorded so it retries.
func (d *Deployer) deferForDependency(ctx context.Context, stack config.Stack, changed []string, att attribution, state *persistedState, gate gateDecision, fingerprint string, images []events.ServiceImageChange) depOutcome {
	d.takeRetryRequest(stack.Name) // must not deploy a held change once the dependency is ready
	base := state.baseCommitFor(stack.Name)
	cs := d.collectChange(ctx, changed, base, att.envFiles())
	cs.fileChanges = d.attributeChanges(ctx, att, changed, base)

	if gate.outcome == depBlocked {
		d.notePending(stack.Name, PendingBlocked, fingerprint, base, cs, images)
		d.markPending(stack.Name, changed, pendingBlockedPrefix+gate.depName)
		metrics.DeploysBlocked.WithLabelValues(stack.Name).Inc()
		d.emit(events.StatusBlocked, stack.Name, 0, blockedError(gate.depName), cs)
		slog.Warn("deploy blocked by failed dependency", "stack", stack.Name, "dependency", gate.depName, "changed_files", changed)
		return depBlocked
	}

	d.notePending(stack.Name, PendingWaiting, fingerprint, base, cs, images)
	level := d.markPending(stack.Name, changed, "waiting for dependency "+gate.depName)
	metrics.DeploysQueued.WithLabelValues(stack.Name).Inc()
	d.emit(events.StatusQueued, stack.Name, 0, "", cs)
	slog.Log(ctx, level, "deploy deferred: waiting for queued dependency", "stack", stack.Name, "dependency", gate.depName, "changed_files", changed)
	return depQueued
}

// classifyDeployOutcome: a failure blocks dependents, a pending entry queues them, else free; the registry is the source of truth for deferral.
func (d *Deployer) classifyDeployOutcome(stack string, err error) depOutcome {
	switch {
	case err != nil:
		return depBlocked
	case d.queue != nil && d.queue.Has(stack):
		return depQueued
	default:
		return depReady
	}
}

// markPending adds a deferred entry with the given reason and returns the level to log it at: a deferral recurs every tick, so only news is Info; nil-safe.
func (d *Deployer) markPending(stack string, changed []string, reason string) slog.Level {
	if d.queue == nil || d.queue.Mark(stack, changed, reason) {
		return slog.LevelInfo
	}
	return slog.LevelDebug
}

// pendingChanges returns the stack's changed files, as deployStackIfChanged detects them; a hash error yields none, the deploy surfaces it.
func (d *Deployer) pendingChanges(ctx context.Context, stack config.Stack, baseDir, varsFile string, state *persistedState) ([]string, attribution, bool) {
	changed, att, _ := d.inspectChanges(ctx, stack, baseDir, varsFile, state)
	return changed, att, len(changed) > 0
}

// inspectChanges is pendingChanges with the input hashes.
func (d *Deployer) inspectChanges(ctx context.Context, stack config.Stack, baseDir, varsFile string, state *persistedState) ([]string, attribution, stackFileHashes) {
	repoDir := filepath.Join(baseDir, stack.Name)
	composePath := filepath.Join(repoDir, compose.FileName)

	// Parse error dropped: prepareStackRun reports it once per deploy, and this runs for every stack every tick.
	cf, _ := parseComposeFile(composePath)

	// So a deferred stack's change is attributed to services like a deploying one.
	att := attribution{
		composePath:   composePath,
		compose:       cf,
		stack:         stack,
		varsFile:      varsFile,
		stacksBaseDir: baseDir,
	}

	currentHashes, effective, _, err := d.hashStackInputs(ctx, stack, baseDir, repoDir, varsFile, cf)
	if err != nil {
		return nil, att, nil
	}
	att.compose = effective
	changed := changedFiles(currentHashes, state.hashesFor(stack.Name))
	att.dropped = droppedInputs(currentHashes, state.hashesFor(stack.Name))
	return changed, att, currentHashes
}

// The blocked event's error is blockedPrefix, the dependency, blockedSuffix.
const (
	blockedPrefix = "dependency "
	blockedSuffix = " failed this run"
)

// pendingBlockedPrefix starts the queue reason of a stack whose dependency failed; any other reason is a deferral.
const pendingBlockedPrefix = "blocked by "

// IsBlockedReason reports whether a queue entry's reason names a failed dependency.
func IsBlockedReason(reason string) bool { return strings.HasPrefix(reason, pendingBlockedPrefix) }

func blockedError(dep string) string { return blockedPrefix + dep + blockedSuffix }

// BlockedBy returns the dependency a blocked event's error names; false for any other error.
func BlockedBy(msg string) (string, bool) {
	dep, ok := strings.CutPrefix(msg, blockedPrefix)
	if !ok {
		return "", false
	}
	dep, ok = strings.CutSuffix(dep, blockedSuffix)
	return dep, ok && dep != ""
}
